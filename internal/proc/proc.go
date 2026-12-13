// Package proc runs the external tools r3 drives (git, gh) and words their
// failures one way: the command, then what it printed on stderr.
package proc

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// Run runs name with args in dir ("" for the current one), with stdin as its
// input (nil for none), and returns its stdout.
func Run(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Stdin = dir, stdin
	out, err := cmd.Output()
	if err == nil {
		return out, nil
	}
	// The subcommand names the failure; a GraphQL query, a refspec list or a
	// commit message would push stderr, which explains it, off the screen.
	sub := strings.Join(args[:min(len(args), 2)], " ")
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return nil, fmt.Errorf("%s %s: %s", name, sub, strings.TrimSpace(string(ee.Stderr)))
	}
	return nil, fmt.Errorf("%s %s: %w", name, sub, err)
}
