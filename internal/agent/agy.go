package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
)

// agyNoTools denies agy every shell command and every file. Headless agy also denies
// write_file, since it cannot prompt. The user's own allow list (which may hold
// gh or git push) would otherwise apply to a prompt that carries the PR's diff.
const agyNoTools = `{"permissions":{"allow":[],"deny":["command(*)","read_file(*)"]}}`

// runAgy runs j through the Antigravity CLI. agy loads a workspace's
// .agents/mcp_config.json and AGENTS.md even when the workspace is untrusted,
// so it never runs in the worktree: it gets an empty temporary directory and
// the prompt alone, like an HTTP provider (ADR 0009).
func runAgy(ctx context.Context, model string, j Job, out any) error {
	if j.Kind == Edit {
		return &Error{Subtype: "unsupported", Detail: "provider \"agy\" supports Overview, Insights, and Commit Messages; file Edits require --provider claude or codex"}
	}
	if _, err := exec.LookPath("agy"); err != nil {
		return &Error{Subtype: "not_installed", Detail: "agy is not installed"}
	}
	dir, err := os.MkdirTemp("", "r3-agy-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	args := []string{"-p", j.Prompt, "--output-format", "json", "--json-schema", j.Schema, "--settings", agyNoTools}
	if model != "default" {
		args = append(args, "--model", model)
	}
	if j.Effort != "" {
		args = append(args, "--effort", j.Effort)
	}
	cmd := exec.CommandContext(ctx, "agy", args...)
	cmd.Dir = dir // stdin stays nil: the null device
	setProcessGroup(cmd)
	stdout, runErr := cmd.Output()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var res struct {
		Status           string          `json:"status"`
		Response         string          `json:"response"`
		Error            string          `json:"error"`
		StructuredOutput json.RawMessage `json:"structured_output"`
	}
	if err := json.Unmarshal(stdout, &res); err != nil || res.Status == "" {
		detail := ""
		if runErr != nil {
			detail = runErr.Error()
		}
		if len(stdout) > 0 {
			detail = firstLine(string(stdout))
		}
		if ee, ok := errors.AsType[*exec.ExitError](runErr); ok && len(ee.Stderr) > 0 {
			detail = firstLine(string(ee.Stderr))
		}
		detail = cmp.Or(detail, "empty or non-JSON output")
		return &Error{Subtype: "no_result", Detail: detail, Err: runErr}
	}
	if res.Error == "authentication failed or timed out" { // with no login, after agy waits for a browser sign-in
		return errAgyNotLoggedIn
	}
	if res.Status != "SUCCESS" {
		return &Error{Subtype: res.Status, Detail: firstLine(res.Response)}
	}
	if len(res.StructuredOutput) == 0 || string(res.StructuredOutput) == "null" {
		return &Error{Subtype: "no_structured_output", Detail: firstLine(res.Response)}
	}
	if err := json.Unmarshal(res.StructuredOutput, out); err != nil {
		return &Error{Subtype: "invalid_output", Detail: err.Error(), Err: err}
	}
	return nil
}
