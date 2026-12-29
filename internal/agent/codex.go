package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// runCodex runs j through `codex exec`. codex starts a repository's own
// .codex/config.toml MCP servers even when the project is untrusted, so it
// never runs in the worktree: its working directory is an empty temporary
// directory and the worktree is named in the prompt (ADR 0009). Analysis runs
// in the read-only sandbox; an Edit gets workspace-write on the worktree alone,
// with no network. The user's own codex config and command rules stay out: the
// rules run commands outside the sandbox, and MCP servers, apps and web search
// reach the network under the user's logins.
func runCodex(ctx context.Context, model string, j Job, out any) error {
	if _, err := exec.LookPath("codex"); err != nil {
		return &Error{Subtype: "not_installed", Detail: "codex is not installed"}
	}
	tmp, err := os.MkdirTemp("", "r3-codex-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	cwd, schema, last := filepath.Join(tmp, "cwd"), filepath.Join(tmp, "schema.json"), filepath.Join(tmp, "last.json")
	if err := os.Mkdir(cwd, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(schema, []byte(j.Schema), 0o600); err != nil {
		return err
	}

	sandbox, note := "read-only", "Read it with read-only shell commands such as cat, rg and ls. You cannot change files."
	if j.Kind == Edit {
		sandbox, note = "workspace-write", "Read it with shell commands such as cat, rg and ls, and change files only inside it. You have no network."
	}
	prompt := fmt.Sprintf("Where this prompt says your working directory, it means the PR checkout at %s. %s\n\n%s", j.Dir, note, j.Prompt)
	args := []string{"exec", "--skip-git-repo-check", "--ephemeral", "-c", "project_doc_max_bytes=0",
		"--ignore-user-config", "-c", `cli_auth_credentials_store="auto"`, "--ignore-rules", "--disable", "apps", "--disable", "plugins", "--disable", "browser_use",
		"--disable", "computer_use", "--disable", "image_generation", "-c", `web_search="disabled"`,
		"--sandbox", sandbox, "--output-schema", schema, "-o", last}
	if j.Kind == Edit {
		args = append(args, "--add-dir", j.Dir)
	}
	if model != "default" {
		args = append(args, "--model", model)
	}
	if j.Effort != "" {
		args = append(args, "-c", fmt.Sprintf("model_reasoning_effort=%q", codexEffort(j.Effort)))
	}
	cmd := exec.CommandContext(ctx, "codex", append(args, prompt)...)
	cmd.Dir = cwd // stdin and stdout stay nil: the null device
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	setProcessGroup(cmd)
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	data, readErr := os.ReadFile(last)
	if runErr != nil || readErr != nil || len(bytes.TrimSpace(data)) == 0 {
		detail := fmt.Sprint(firstErr(runErr, readErr))
		if stderr.Len() > 0 {
			detail = codexError(stderr.String())
		}
		// What the API answers a codex with no login, after codex's retries.
		if strings.Contains(detail, "401 Unauthorized: Missing bearer or basic authentication") {
			return errCodexNotLoggedIn
		}
		return &Error{Subtype: "no_result", Detail: detail, Err: firstErr(runErr, readErr)}
	}
	if err := json.Unmarshal(data, out); err != nil {
		return &Error{Subtype: "invalid_output", Detail: err.Error(), Err: err}
	}
	return nil
}

// codexEffort maps r3's effort names onto codex's model_reasoning_effort,
// which stops at xhigh.
func codexEffort(e string) string {
	if e == "max" {
		return "xhigh"
	}
	return e
}

// codexError is the last ERROR line codex printed, or its last line.
func codexError(stderr string) string {
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	for _, line := range slices.Backward(lines) {
		if s, ok := strings.CutPrefix(strings.TrimSpace(line), "ERROR: "); ok {
			return truncateRunes(s, 200)
		}
	}
	return truncateRunes(lines[len(lines)-1], 200)
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return errors.New("empty answer")
}
