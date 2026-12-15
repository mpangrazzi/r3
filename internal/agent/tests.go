package agent

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/mpangrazzi/r3/internal/analysis"
)

// TestCmd is one test command that exercises the Changes.
type TestCmd struct {
	Tool string
	Args []string
}

func (t TestCmd) String() string { return t.Tool + " " + strings.Join(t.Args, " ") }

var (
	goTest  = regexp.MustCompile(`(?m)^func (Test\w+)\(`)
	pyTest  = regexp.MustCompile(`(?m)^\s*def (test_\w+)\(`)
	goFunc  = regexp.MustCompile(`(?m)^func `)
	pyScope = regexp.MustCompile(`(?m)^\s*(def|class) `)
)

// FindTests finds the tests in dir that mention a changed symbol: Go test
// functions in the same package, Python tests in the same directory or a
// tests/ one beside it. Matching is by name in the test body, not by
// coverage.
func FindTests(dir string, cs []*analysis.Change) []TestCmd {
	goNames := map[string][]string{} // package dir -> test names
	var pyNames, pyFiles []string
	for _, c := range cs {
		if c.Kind == "deleted" || c.Symbol == "" {
			continue
		}
		sym := regexp.MustCompile(`\b` + regexp.QuoteMeta(c.Symbol[strings.LastIndex(c.Symbol, ".")+1:]) + `\b`)
		d := filepath.Dir(c.File)
		switch filepath.Ext(c.File) {
		case ".go":
			for _, f := range siblings(dir, d, "*_test.go") {
				goNames[d] = appendNew(goNames[d], mentions(f, goTest, goFunc, sym)...)
			}
		case ".py":
			for _, f := range append(siblings(dir, d, "test_*.py"), append(siblings(dir, d, "*_test.py"), siblings(dir, filepath.Join(d, "tests"), "test_*.py")...)...) {
				if ns := mentions(f, pyTest, pyScope, sym); len(ns) > 0 {
					pyNames, pyFiles = appendNew(pyNames, ns...), appendNew(pyFiles, rel(dir, f))
				}
			}
		}
	}
	var goPkgs []string
	for d, ns := range goNames {
		if len(ns) > 0 {
			goPkgs = append(goPkgs, d)
		}
	}
	slices.Sort(goPkgs)
	var out []TestCmd
	for _, d := range goPkgs {
		ns := goNames[d]
		out = append(out, TestCmd{"go", []string{"test", "-v", "-run", "^(" + strings.Join(ns, "|") + ")$", "./" + filepath.ToSlash(d)}})
	}
	if len(pyNames) > 0 {
		out = append(out, TestCmd{"pytest", append([]string{"-v", "-k", strings.Join(pyNames, " or ")}, pyFiles...)})
	}
	return out
}

func rel(dir, f string) string { r, _ := filepath.Rel(dir, f); return r }

func siblings(dir, d, pat string) []string {
	m, _ := filepath.Glob(filepath.Join(dir, d, pat))
	return m
}

func appendNew(xs []string, ys ...string) []string {
	for _, y := range ys {
		if !slices.Contains(xs, y) {
			xs = append(xs, y)
		}
	}
	return xs
}

// mentions is the names of the tests (matched by test) in file whose text,
// up to the next top-level declaration (matched by end), mentions sym.
func mentions(file string, test, end, sym *regexp.Regexp) (names []string) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	s := string(b)
	for _, m := range test.FindAllStringSubmatchIndex(s, -1) {
		body := s[m[1]:]
		if e := end.FindStringIndex(body); e != nil {
			body = body[:e[0]]
		}
		if sym.MatchString(body) {
			names = append(names, s[m[2]:m[3]])
		}
	}
	return
}

// RunTests runs cmds in dir one after another and streams their output, a
// line at a time, until the channel closes. A missing tool is a line, not an
// error.
func RunTests(ctx context.Context, dir string, cmds []TestCmd) <-chan string {
	ch := make(chan string)
	go func() {
		defer close(ch)
		send := func(l string) {
			select {
			case ch <- l:
			case <-ctx.Done():
			}
		}
		for _, t := range cmds {
			send("$ " + t.String())
			if _, err := exec.LookPath(t.Tool); err != nil {
				send(t.Tool + " not installed")
				continue
			}
			cmd := exec.CommandContext(ctx, t.Tool, t.Args...)
			cmd.Dir = dir
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
			cmd.WaitDelay = time.Second
			pr, pw := io.Pipe()
			cmd.Stdout, cmd.Stderr = pw, pw
			go func() { pw.CloseWithError(cmd.Run()) }()
			sc := bufio.NewScanner(pr)
			sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
			for sc.Scan() {
				send(sc.Text())
			}
			if err := sc.Err(); err != nil && ctx.Err() == nil {
				send(fmt.Sprintf("-- FAILED: %v", err))
			} else if ctx.Err() == nil {
				send("-- ok")
			}
		}
	}()
	return ch
}
