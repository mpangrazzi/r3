package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/mpangrazzi/r3/internal/analysis"
)

// Linter is one row of the linter registry: how to run a language's linter
// in two modes, and how to read its JSON into Findings. Perf runs the
// performance rule sets; Style runs the repo's own configuration.
type Linter struct {
	Tool        string
	Exts        []string
	Perf, Style []string // nil: the linter has nothing for that Insight
	// Configured reports whether dir opts in to the linter; nil means always.
	Configured func(dir string) bool
	Parse      func(out []byte) []Finding
}

// Linters is the registry. Findings carry the path the linter printed.
var Linters = []Linter{
	{Tool: "golangci-lint", Exts: []string{".go"},
		Perf:  []string{"run", "--enable-only", "prealloc,perfsprint", "--output.text.path", "/dev/null", "--output.json.path", "stdout", "--issues-exit-code", "0"},
		Style: []string{"run", "--output.text.path", "/dev/null", "--output.json.path", "stdout", "--issues-exit-code", "0"},
		Parse: parseGolangci},
	{Tool: "ruff", Exts: []string{".py"},
		Perf:  []string{"check", "--select", "PERF", "--output-format", "json", "--exit-zero"},
		Style: []string{"check", "--output-format", "json", "--exit-zero"},
		Parse: parseRuff},
	{Tool: "eslint", Exts: []string{".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs"},
		Style:      []string{"-f", "json", "."},
		Configured: eslintConfigured, Parse: parseEslint},
}

func eslintConfigured(dir string) bool {
	for _, pat := range []string{"eslint.config.*", ".eslintrc*"} {
		if m, _ := filepath.Glob(filepath.Join(dir, pat)); len(m) > 0 {
			return true
		}
	}
	return false
}

func parseGolangci(out []byte) []Finding {
	var r struct {
		Issues []struct {
			FromLinter, Text string
			Pos              struct {
				Filename string
				Line     int
			}
		}
	}
	json.Unmarshal(out, &r)
	fs := make([]Finding, 0, len(r.Issues))
	for _, i := range r.Issues {
		fs = append(fs, Finding{File: i.Pos.Filename, Line: i.Pos.Line, Text: i.Text + " (" + i.FromLinter + ")"})
	}
	return fs
}

func parseRuff(out []byte) []Finding {
	var r []struct {
		Code, Message, Filename string
		Location                struct{ Row int }
	}
	json.Unmarshal(out, &r)
	fs := make([]Finding, 0, len(r))
	for _, i := range r {
		fs = append(fs, Finding{File: i.Filename, Line: i.Location.Row, Text: i.Message + " (" + i.Code + ")"})
	}
	return fs
}

func parseEslint(out []byte) []Finding {
	var r []struct {
		FilePath string
		Messages []struct {
			RuleID  string
			Message string
			Line    int
		}
	}
	json.Unmarshal(out, &r)
	var fs []Finding
	for _, f := range r {
		for _, m := range f.Messages {
			fs = append(fs, Finding{File: f.FilePath, Line: m.Line, Text: m.Message + " (" + m.RuleID + ")"})
		}
	}
	return fs
}

// FilterChanged keeps the Findings that sit on a line the Changes added.
// Linters report the whole codebase; the Reviewer only wants this PR's lines.
func FilterChanged(fs []Finding, cs []*analysis.Change) []Finding {
	added := map[string]map[int]bool{}
	for _, c := range cs {
		for _, l := range c.Lines {
			if l.Kind == '+' {
				if added[c.File] == nil {
					added[c.File] = map[int]bool{}
				}
				added[c.File][l.New] = true
			}
		}
	}
	var out []Finding
	for _, f := range fs {
		if added[f.File][f.Line] {
			out = append(out, f)
		}
	}
	return out
}

// LintPlan is the linters to run for cs, and the notes for those that cannot.
func LintPlan(dir string, perf bool, cs []*analysis.Change) (run []Linter, notes []string) {
	for _, l := range Linters {
		args := l.Style
		if perf {
			args = l.Perf
		}
		if args == nil || (l.Configured != nil && !l.Configured(dir)) || !touches(cs, l.Exts) {
			continue
		}
		if _, err := exec.LookPath(l.Tool); err != nil {
			notes = append(notes, l.Tool+" not installed")
			continue
		}
		run = append(run, l)
	}
	return
}

func touches(cs []*analysis.Change, exts []string) bool {
	for _, c := range cs {
		if slices.Contains(exts, filepath.Ext(c.File)) {
			return true
		}
	}
	return false
}

// RunLinters runs the planned linters in dir concurrently and returns their
// Findings on the changed lines.
func RunLinters(ctx context.Context, dir string, perf bool, run []Linter, cs []*analysis.Change) (fs []Finding, notes []string) {
	if len(run) == 0 || ctx.Err() != nil {
		return nil, nil
	}
	type result struct {
		fs   []Finding
		note string
	}
	results := make([]result, len(run))
	runOne := func(i int, l Linter) {
		if ctx.Err() != nil {
			return
		}
		args := l.Style
		if perf {
			args = l.Perf
		}
		cmd := exec.CommandContext(ctx, l.Tool, args...)
		runIn(cmd, dir)
		setProcessGroup(cmd)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if ctx.Err() != nil {
			return
		}
		got := l.Parse(out)
		if len(got) == 0 && err != nil && !json.Valid(out) {
			results[i].note = fmt.Sprintf("%s failed: %s", l.Tool, strings.TrimSpace(cmp.Or(strings.TrimSpace(stderr.String()), err.Error())))
			return
		}
		results[i].fs = FilterChanged(Anchor(dir, got), cs)
	}
	if len(run) == 1 {
		runOne(0, run[0])
	} else {
		var wg sync.WaitGroup
		for i, l := range run {
			wg.Go(func() { runOne(i, l) })
		}
		wg.Wait()
	}
	for _, r := range results {
		if r.note != "" {
			notes = append(notes, r.note)
		}
		fs = append(fs, r.fs...)
	}
	return fs, notes
}
