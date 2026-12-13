// Package agent owns `claude -p`. Every job runs isolated from the PR's own
// Claude config (ADR 0003): user settings only, no project MCP servers, a
// tool allowlist fixed by the job's kind, and the worktree as working dir.
package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// Kind is what a job is for. It fixes the tools the agent may use.
type Kind int

const (
	Overview Kind = iota // Goal and Themes from a digest
	Insight              // Findings for a selection
	Edit                 // changes made in a temporary worktree
	Message              // a commit message for Edits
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
	Edit:     {tools: "Read,Grep,Glob,Edit,Write", maxTurns: 40, maxBudget: "3.00", flags: []string{"--permission-mode", "acceptEdits", "--disallowedTools", "Bash"}},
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
}

// Model is the claude model every job runs on: flag (--model), else
// $R3_MODEL, else sonnet.
func Model(flag string) string { return cmp.Or(flag, os.Getenv("R3_MODEL"), "sonnet") }

// ErrNoClaude means the claude CLI is not on PATH.
var ErrNoClaude = errors.New("claude is not installed")

// Error is a run that ended without valid structured output.
type Error struct {
	Subtype string // claude's result subtype, e.g. error_max_turns
	Detail  string
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return "claude: " + e.Subtype
	}
	return "claude: " + e.Subtype + ": " + e.Detail
}

// Run runs j and decodes its structured output into out. Cancelling ctx
// kills the run.
func Run(ctx context.Context, j Job, out any) error {
	if _, err := exec.LookPath("claude"); err != nil {
		return ErrNoClaude
	}
	k := kinds[j.Kind]
	args := append([]string{"-p", j.Prompt, "--model", j.Model, "--output-format", "json",
		"--setting-sources", "user", "--strict-mcp-config", "--allowedTools", k.tools, "--max-turns", strconv.Itoa(k.maxTurns), "--max-budget-usd", k.maxBudget},
		k.flags...)
	cmd := exec.CommandContext(ctx, "claude", append(args, "--json-schema", j.Schema)...)
	cmd.Dir = j.Dir // stdin stays nil: the null device
	stdout, runErr := cmd.Output()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var res struct {
		Subtype          string          `json:"subtype"`
		Result           string          `json:"result"`
		Errors           []string        `json:"errors"`
		StructuredOutput json.RawMessage `json:"structured_output"`
	}
	if err := json.Unmarshal(stdout, &res); err != nil || res.Subtype == "" {
		detail := fmt.Sprint(runErr)
		if ee, ok := runErr.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			detail = firstLine(string(ee.Stderr))
		}
		return &Error{Subtype: "no_result", Detail: detail}
	}
	if res.Subtype != "success" {
		return &Error{Subtype: res.Subtype, Detail: firstLine(strings.Join(res.Errors, "; "))}
	}
	if len(res.StructuredOutput) == 0 || string(res.StructuredOutput) == "null" {
		return &Error{Subtype: "no_structured_output", Detail: firstLine(res.Result)}
	}
	if err := json.Unmarshal(res.StructuredOutput, out); err != nil {
		return &Error{Subtype: "invalid_output", Detail: err.Error()}
	}
	return nil
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}
