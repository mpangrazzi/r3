// Package proc runs the external tools r3 drives (git, gh) and words their
// failures one way: the command, then what it printed on stderr.
package proc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

type exitError struct {
	msg string
	err error
}

func (e *exitError) Error() string { return e.msg }
func (e *exitError) Unwrap() error { return e.err }

// Run runs name with args in dir ("" for the current one, which git refuses),
// with stdin as its input (nil for none), and returns its stdout.
func Run(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
	return RunContext(context.Background(), dir, stdin, name, args...)
}

// RunContext is Run bounded by ctx.
func RunContext(ctx context.Context, dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Stdin = dir, stdin
	if name == "git" {
		if dir == "" { // a PR without its worktree yet: never the Reviewer's own folder
			return nil, errors.New("git: no folder to run in")
		}
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	}
	out, err := cmd.Output()
	if err == nil {
		return out, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// The subcommand names the failure; a GraphQL query, a refspec list or a
	// commit message would push stderr, which explains it, off the screen.
	sub := strings.Join(args[:min(len(args), 2)], " ")
	if ee, ok := errors.AsType[*exec.ExitError](err); ok {
		if stderr := strings.TrimSpace(string(ee.Stderr)); stderr != "" {
			return nil, &exitError{msg: fmt.Sprintf("%s %s: %s", name, sub, stderr), err: ee}
		}
	}
	return nil, fmt.Errorf("%s %s: %w", name, sub, err)
}
