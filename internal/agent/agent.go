// Package agent runs structured LLM jobs via the claude, codex or agy CLI, or HTTP API providers.
// Claude CLI jobs run isolated from the PR's own Claude config (ADR 0003): user
// settings only, no project MCP servers, a fixed tool allowlist, and the worktree
// as working dir.
package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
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
	Question                    // Findings for the Reviewer's own question, which may run a skill
	SessionFindings             // the Findings of an Agent Session, from a fork of it
)

// kinds is the only place tools, turn caps and cost caps are set. acceptEdits
// lets touch, mv and cp run without Bash, hence the explicit Bash ban for
// Edits. The caps bound a run that wanders: reading answers need a few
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
	Question: {tools: "Read,Grep,Glob,Skill", maxTurns: 20, maxBudget: "2.00"},
	// SessionFindings resumes a whole Agent Session, so its context is large.
	SessionFindings: {tools: "Read,Grep,Glob,Skill", maxTurns: 12, maxBudget: "5.00"},
	Edit:            {tools: "Read,Grep,Glob,Edit,Write", maxTurns: 40, maxBudget: "3.00", flags: []string{"--permission-mode", "acceptEdits", "--disallowedTools", "Bash"}},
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
	AddDir string // another directory the agent may read (--add-dir)
}

// ErrNoClaude means the claude CLI is not on PATH.
var ErrNoClaude = errors.New("claude is not installed")

// ErrNotLoggedIn and its codex and agy kin mean the CLI ran but has no
// account to run on.
var (
	ErrNotLoggedIn      = errors.New("claude is not logged in. Fix: claude auth login")
	errCodexNotLoggedIn = errors.New("codex is not logged in. Fix: codex login")
	errAgyNotLoggedIn   = errors.New("agy is not logged in. Fix: agy login")
)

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

// Error is a run that ended without valid structured output.
type Error struct {
	Subtype string // claude's result subtype, e.g. error_max_turns
	Detail  string
	Err     error
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return "claude: " + e.Subtype
	}
	return "claude: " + e.Subtype + ": " + e.Detail
}

func (e *Error) Unwrap() error { return e.Err }

// setProcessGroup puts cmd in its own process group so ctx cancellation kills
// the command and every child process it spawned.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
}

// Run runs j and decodes its structured output into out. Cancelling ctx
// kills the run. Dispatches to the claude CLI or HTTP API providers based on j.Model.
func Run(ctx context.Context, j Job, out any) error {
	if j.Kind < 0 || int(j.Kind) >= len(kinds) {
		return &Error{Subtype: "config", Detail: fmt.Sprintf("unknown job kind: %d", j.Kind)}
	}
	prov, model := SplitProviderModel(j.Model)
	if j.Resume != "" {
		prov = "claude"
	}
	if prov != "claude" {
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
	args := append([]string{"-p", j.Prompt, "--output-format", "json",
		"--setting-sources", "user", "--strict-mcp-config", "--allowedTools", k.tools, "--max-turns", strconv.Itoa(k.maxTurns), "--max-budget-usd", k.maxBudget},
		k.flags...)
	if j.Resume != "" {
		args = append(args, "--resume", j.Resume, "--fork-session")
	} else {
		args = append(args, "--model", model)
	}
	if j.AddDir != "" {
		args = append(args, "--add-dir", j.AddDir)
	}
	if j.Effort != "" && j.Resume == "" {
		args = append(args, "--effort", j.Effort)
	}
	cmd := exec.CommandContext(ctx, "claude", append(args, "--json-schema", j.Schema)...)
	cmd.Dir = j.Dir // stdin stays nil: the null device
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

// claudeErr is a failed claude run, with detail in claude's own words. Claude
// reports a missing login as an ordinary result ("Not logged in · Please run
// /login"), so it is matched by text.
func claudeErr(subtype, detail string, err error) error {
	if strings.Contains(detail, "Not logged in") {
		return ErrNotLoggedIn
	}
	return &Error{Subtype: subtype, Detail: detail, Err: err}
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return truncateRunes(s, 200)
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
