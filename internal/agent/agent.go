// Package agent runs structured LLM jobs via the claude, codex or agy CLI, or HTTP API providers.
// Claude CLI jobs run isolated from the PR's own Claude config (ADR 0003): no
// project settings or MCP servers, a fixed set of tools that reach only the
// worktree, and the worktree as working dir.
package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Kind is what a job is for. It fixes the tools the agent may use.
type Kind int

const (
	Overview        Kind = iota // Goal and Themes from a digest
	Insight                     // Findings for a selection
	Edit                        // changes made in a temporary worktree
	Message                     // a commit message for Edits
	Question                    // Findings for the Reviewer's own question, or by a skill they name
	SessionFindings             // the Findings of an Agent Session, from a fork of it
	Learn                       // changes to the Review Skill, from the Reviewer's past comments
)

// kinds is the only place tools, turn caps and cost caps are set. A run has no
// tool but these (--tools), and Skill when the prompt needs it (Job.Skills),
// whatever the user's own settings allow, and
// --restricted keeps the file tools inside the worktree. acceptEdits lets touch,
// mv and cp run, hence the second ban on Bash for Edits. The caps bound a run that wanders: reading answers need a few
// lookups, an Edit reads, writes and rereads. A run over its cap fails as
// error_max_turns or error_max_budget_usd.
var kinds = [...]struct {
	tools     string
	maxTurns  int
	maxBudget string // US dollars
	flags     []string
}{
	Overview: {tools: "Read,Grep,Glob", maxTurns: 8, maxBudget: "1.00"},
	Insight:  {tools: "Read,Grep,Glob", maxTurns: 12, maxBudget: "1.00"},
	Message:  {tools: "Read,Grep,Glob", maxTurns: 4, maxBudget: "0.25"},
	Question: {tools: "Read,Grep,Glob", maxTurns: 20, maxBudget: "2.00"},
	// SessionFindings resumes a whole Agent Session, so its context is large.
	SessionFindings: {tools: "Read,Grep,Glob,Skill", maxTurns: 12, maxBudget: "5.00"},
	// Learn reads a long prompt and nothing else: what it writes becomes
	// instructions, so no tool, and no copy of the comments in claude's own history.
	Learn: {maxTurns: 4, maxBudget: "2.00", flags: []string{"--no-session-persistence"}},
	Edit:  {tools: "Read,Grep,Glob,Edit,Write", maxTurns: 40, maxBudget: "3.00", flags: []string{"--permission-mode", "acceptEdits", "--disallowedTools", "Bash"}},
}

// Job is one `claude -p` run.
type Job struct {
	Kind   Kind
	Prompt string
	// Schema is the JSON Schema the output must match; every job's output is
	// structured.
	Schema string
	Dir    string // the worktree the agent works in
	Model  string
	Effort string // claude's --effort; "" keeps claude's default
	// Resume is a claude session ID to fork and continue (--resume
	// --fork-session): the job sees that session's conversation. Model and
	// Effort are then the session's own, and the job always runs on claude.
	Resume string
	// AddDirs are other directories the agent may read (--add-dir). Run never
	// gives them to an Edit, which could write there too.
	AddDirs []string
	// Skills are the names the Reviewer's prompt gives as /name that r3 finds
	// no skill on disk for: claude's own skills, or no skill at all. claude
	// gets the Skill tool for them.
	Skills []string
	err    error // why the job must not run, set by what built it
}

const (
	// maxAsk caps what the Reviewer asks of a run, the skills it names included,
	// so the PR's Changes still fit next to it.
	maxAsk = 64 << 10
	// maxArg is a little under the 128 KiB Linux allows one argument.
	maxArg = 127 << 10
)

// checkArgs is an error when one of args is longer than a command can take.
func checkArgs(args ...string) error {
	for _, a := range args {
		if len(a) > maxArg {
			return fmt.Errorf("the prompt is too long: %d KiB, %d KiB at most. Shorten its instructions or the skills they name", (len(a)+1023)>>10, maxArg>>10)
		}
	}
	return nil
}

// ErrNoClaude means the claude CLI is not on PATH.
var ErrNoClaude = errors.New("claude is not installed")

// ErrNotLoggedIn and its codex and agy kin mean the CLI ran but has no
// account to run on.
var (
	ErrNotLoggedIn      = errors.New("claude is not logged in. Fix: claude auth login")
	errOldClaude        = errors.New("this claude is too old for r3. Fix: claude update")
	errNotTrusted       = errors.New("Claude Code does not trust this clone yet. Fix: run claude in it once, and say yes")
	errCodexNotLoggedIn = errors.New("codex is not logged in. Fix: codex login (r3 does not use your ~/.codex/config.toml, so a provider set up only there does not count)")
	errAgyNotLoggedIn   = errors.New("agy is not logged in. Fix: agy login")
)

// CheckClaude fails with the exact fix command when claude is missing or
// logged out.
func CheckClaude() error {
	if _, err := exec.LookPath("claude"); err != nil {
		return ErrNoClaude
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if in, err := LoggedIn(ctx); err == nil && !in {
		return ErrNotLoggedIn
	}
	return nil
}

// LoggedIn asks claude, without a model call, whether it has an account to
// run on. An error means claude could not say.
func LoggedIn(ctx context.Context) (bool, error) {
	cmd := exec.CommandContext(ctx, "claude", "auth", "status", "--json")
	setProcessGroup(cmd)
	out, err := cmd.Output()
	var st struct {
		LoggedIn *bool `json:"loggedIn"`
	}
	if json.Unmarshal(out, &st) != nil || st.LoggedIn == nil {
		return false, cmp.Or(err, errors.New("no loggedIn in its output"))
	}
	return *st.LoggedIn, nil
}

// ClaudeTooOld reports whether claude lacks a flag every run needs. It is
// false when claude does not say.
func ClaudeTooOld(ctx context.Context) bool {
	cmd := exec.CommandContext(ctx, "claude", "--help")
	setProcessGroup(cmd)
	out, err := cmd.Output()
	return err == nil && len(out) > 0 && !bytes.Contains(out, []byte("--restricted"))
}

// Error is a run that ended without valid structured output.
type Error struct {
	Subtype string // claude's result subtype, e.g. error_max_turns
	Detail  string
	Err     error

	provider string // who failed, set by Run; claude if empty
}

func (e *Error) Error() string {
	s := cmp.Or(e.provider, "claude") + ": " + e.Subtype
	if e.Detail != "" {
		s += ": " + e.Detail
	}
	return s
}

func (e *Error) Unwrap() error { return e.Err }

// errNoDir stops what would run in r3's own folder, the Reviewer's, because
// the PR's worktree is not there yet.
var errNoDir = errors.New("the PR's worktree is not ready")

// runIn sets the folder cmd runs in. Without one cmd does not start.
func runIn(cmd *exec.Cmd, dir string) {
	if cmd.Dir = dir; dir == "" {
		cmd.Err = errNoDir
	}
}

// setProcessGroup puts cmd in its own process group so ctx cancellation kills
// the command and every child process it spawned.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
}

// Run runs j and decodes its structured output into out. Cancelling ctx
// kills the run. Dispatches to the claude CLI or HTTP API providers based on j.Model.
func Run(ctx context.Context, j Job, out any) (err error) {
	if j.Kind < 0 || int(j.Kind) >= len(kinds) {
		return &Error{Subtype: "config", Detail: fmt.Sprintf("unknown job kind: %d", j.Kind)}
	}
	if j.err != nil {
		return j.err
	}
	if j.Kind == Edit {
		j.AddDirs = nil
	}
	prov, model := SplitProviderModel(j.Model)
	if j.Resume != "" {
		prov = "claude"
	}
	defer func() {
		if e, ok := err.(*Error); ok {
			e.provider = prov
		}
	}()
	if err := checkArgs(j.Prompt, j.Schema); err != nil {
		return err
	}
	if j.Dir == "" && Provider(j.Model).Repo {
		return errNoDir
	}
	if prov != "claude" {
		if err := claudeSkill(ctx, j.Skills); err != nil {
			return err
		}
		spec, _ := lookupProvider(prov)
		switch spec.Wire {
		case "agy-cli":
			return runAgy(ctx, model, j, out)
		case "codex-cli":
			return runCodex(ctx, model, j, out)
		}
		return runHTTPProvider(ctx, spec, model, j, out)
	}
	if _, err := exec.LookPath("claude"); err != nil {
		return ErrNoClaude
	}
	k := kinds[j.Kind]
	if len(j.Skills) > 0 && !strings.Contains(k.tools, "Skill") {
		k.tools += ",Skill"
	}
	args := append([]string{"-p", j.Prompt, "--output-format", "json",
		"--restricted", "--setting-sources", "user", "--strict-mcp-config", "--tools", k.tools, "--allowedTools", k.tools, "--max-turns", strconv.Itoa(k.maxTurns), "--max-budget-usd", k.maxBudget},
		k.flags...)
	if j.Resume != "" {
		args = append(args, "--resume", j.Resume, "--fork-session")
	} else {
		args = append(args, "--model", model)
	}
	for _, d := range j.AddDirs {
		args = append(args, "--add-dir", d)
	}
	settings, err := keptSettings(strings.Contains(k.tools, "Skill"))
	if err != nil {
		return err
	}
	if settings != "" {
		defer os.Remove(settings)
		args = append(args, "--settings", settings)
	}
	if j.Effort != "" && j.Resume == "" {
		args = append(args, "--effort", j.Effort)
	}
	cmd := exec.CommandContext(ctx, "claude", append(args, "--json-schema", j.Schema)...)
	runIn(cmd, j.Dir) // stdin stays nil: the null device
	setProcessGroup(cmd)
	stdout, runErr := cmd.Output()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var res struct {
		Subtype          string          `json:"subtype"`
		IsError          bool            `json:"is_error"`
		Result           string          `json:"result"`
		APIError         string          `json:"api_error"`
		Errors           []string        `json:"errors"`
		StructuredOutput json.RawMessage `json:"structured_output"`
	}
	if err := json.Unmarshal(stdout, &res); err != nil || res.Subtype == "" {
		detail := ""
		if runErr != nil {
			detail = runErr.Error()
		}
		if ee, ok := errors.AsType[*exec.ExitError](runErr); ok && len(ee.Stderr) > 0 {
			detail = firstLine(string(ee.Stderr))
		}
		if detail == "" {
			detail = cmp.Or(firstLine(string(stdout)), "empty or non-JSON output")
		}
		return claudeErr("no_result", detail, runErr)
	}
	if res.APIError == "no_credential" {
		return ErrNotLoggedIn
	}
	if res.Subtype != "success" {
		return claudeErr(res.Subtype, firstLine(strings.Join(res.Errors, "; ")), nil)
	}
	if len(res.StructuredOutput) == 0 || string(res.StructuredOutput) == "null" {
		if !res.IsError { // result is the model's reply, which may say anything
			return &Error{Subtype: "no_structured_output", Detail: firstLine(res.Result)}
		}
		return claudeErr("no_structured_output", firstLine(res.Result), nil)
	}
	if err := json.Unmarshal(res.StructuredOutput, out); err != nil {
		return &Error{Subtype: "invalid_output", Detail: err.Error(), Err: err}
	}
	return nil
}

// loginSettings and pluginSettings are the keys of the user's settings.json
// that a run still needs under --restricted, which ignores the file: how claude
// logs in and reaches its API, the language it answers in, and where its plugins' skills come from (those
// plugins' hooks come along). Permissions and the file's own hooks stay behind.
var (
	loginSettings  = []string{"env", "apiKeyHelper", "awsAuthRefresh", "awsCredentialExport", "gcpAuthRefresh", "proxyAuthHelper", "modelOverrides", "language"}
	pluginSettings = []string{"enabledPlugins", "extraKnownMarketplaces"}
)

const keptPattern = "r3-claude-*.json"

// keptSettings copies those keys to a temporary file for --settings and
// returns its path, or "" when the user has none of them. A file, not an
// argument, because env may hold secrets and ps shows arguments.
func keptSettings(plugins bool) (string, error) {
	// A run r3 was quit in the middle of leaves its copy behind.
	old, _ := filepath.Glob(filepath.Join(os.TempDir(), keptPattern))
	for _, p := range old {
		if fi, err := os.Stat(p); err == nil && time.Since(fi.ModTime()) > time.Hour {
			os.Remove(p)
		}
	}
	dir, err := claudeDir()
	if err != nil {
		return "", err
	}
	raw, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	raw = bytes.TrimSpace(bytes.TrimPrefix(raw, []byte("\ufeff")))
	if len(raw) == 0 {
		return "", nil
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		return "", fmt.Errorf("%s: %w", filepath.Join(dir, "settings.json"), err)
	}
	keys := loginSettings
	if plugins {
		keys = slices.Concat(keys, pluginSettings)
	}
	maps.DeleteFunc(all, func(k string, _ json.RawMessage) bool { return !slices.Contains(keys, k) })
	if len(all) == 0 {
		return "", nil
	}
	b, err := json.Marshal(all)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", keptPattern) // mode 0600
	if err != nil {
		return "", err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// claudeDir is Claude Code's own folder.
func claudeDir() (string, error) {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".claude"), err
}

// claudeErr is a failed claude run, with detail in claude's own words. Claude
// reports a missing login as an ordinary result ("Not logged in · Please run
// /login"), so it is matched by text.
func claudeErr(subtype, detail string, err error) error {
	if strings.Contains(detail, "Not logged in") {
		return ErrNotLoggedIn
	}
	if strings.Contains(detail, "unknown option") {
		return errOldClaude
	}
	return &Error{Subtype: subtype, Detail: detail, Err: err}
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return truncateRunes(s, 200)
}

// cutBytes is the start of s in at most n bytes, whole runes only.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:max(0, n)], "")
}

func truncateRunes(s string, maxRunes int) string {
	if len(s) <= maxRunes {
		return s
	}
	n := 0
	for i := range s {
		if n == maxRunes {
			return s[:i] + "…"
		}
		n++
	}
	return s
}
