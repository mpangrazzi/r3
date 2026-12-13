package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/repo"
)

// The Bench Insight (Go): the benchmarks that mention the selection, run on
// the merge-base and on the head, compared by benchstat.

type benchMsg struct {
	r   *run
	out agent.BenchOutcome
	err error
}

const benchstatHint = "benchstat is not installed. Install it yourself: go install golang.org/x/perf/cmd/benchstat@latest"

// benchPlan is the benchmarks that cover sc; the drawer hides Bench when
// there are none.
func (m *Model) benchPlan(sc agent.Scope) []agent.BenchCmd {
	if m.wt.Path == "" {
		return nil
	}
	k := sc.Key()
	if p, ok := m.ins.benches[k]; ok {
		return p
	}
	if m.ins.benches == nil {
		m.ins.benches = map[string][]agent.BenchCmd{}
	}
	p := agent.FindBenches(m.wt.Path, sc.Changes)
	m.ins.benches[k] = p
	return p
}

// benchPath is the cache file for a comparison. It is keyed by the two SHAs,
// and by the benchmarks run, since a wider scope compares more of them.
func (m *Model) benchPath(plan []agent.BenchCmd) (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s-%s-%s.json", m.wt.Base, m.wt.Head, agent.BenchKey(plan))
	return filepath.Join(dir, "r3", "bench", m.repo.Owner, m.repo.Name, name), nil
}

func (m *Model) startBench(d agent.InsightDef, sc agent.Scope) tea.Cmd {
	plan := m.benchPlan(sc)
	if len(plan) == 0 {
		m.note = "no benchmark covers the selection"
		return nil
	}
	r := m.addCommandRun(d, sc, "bench")
	if r == nil {
		return nil
	}
	path, perr := m.benchPath(plan)
	if b, err := os.ReadFile(path); perr == nil && err == nil {
		if json.Unmarshal(b, &r.bench) == nil {
			r.state, r.note = done, "cached"
			return nil
		}
	}
	r.state = done
	if _, err := exec.LookPath("go"); err != nil {
		r.note = "go is not installed"
		return nil
	}
	if _, err := exec.LookPath("benchstat"); err != nil {
		r.note = benchstatHint
		return nil
	}
	r.state = running
	n := 0
	for _, b := range plan {
		n += len(b.Names)
	}
	est := agent.BenchEstimate(plan)
	r.out = []string{fmt.Sprintf("%d benchmark(s) × -count=%d × base and head, about %s (a rough guess: ~1s per benchmark per count)",
		n, agent.BenchCount, est.Round(time.Second))}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	rp, wt, num := m.repo, m.wt, m.pr.Number
	ask := &consentAsk{fork: m.pr.Fork, info: "Bench: " + r.out[0], ok: m.consented()}
	ask.then = func() tea.Cmd {
		return func() tea.Msg {
			dir, err := rp.ScratchDir(num) // reuses the Edit scratch worktree, checked out at the merge-base
			if err != nil {
				return benchMsg{r, agent.BenchOutcome{}, err}
			}
			defer rp.RemoveScratch(dir)
			base, err := rp.AddScratch(dir, repo.Worktree{Head: wt.Base}, nil)
			if err != nil {
				return benchMsg{r, agent.BenchOutcome{}, err}
			}
			out, err := agent.RunBench(ctx, base.Path, wt.Path, plan)
			if err == nil && perr == nil {
				// The cache is an optimisation: a failed write costs a rerun.
				b, _ := json.Marshal(out)
				if os.MkdirAll(filepath.Dir(path), 0o755) == nil {
					os.WriteFile(path, b, 0o644)
				}
			}
			return benchMsg{r, out, err}
		}
	}
	m.ins.consent = ask
	return nil
}

func (m *Model) benchDone(msg benchMsg) {
	r := msg.r
	switch {
	case errors.Is(msg.err, context.Canceled):
		r.state, r.note = done, "cancelled"
	case msg.err != nil:
		r.state, r.note = done, "failed: "+msg.err.Error()
	default:
		r.state, r.bench = done, msg.out
		if len(msg.out.Results) == 0 {
			r.note = "benchstat reported nothing"
		}
	}
}

// cancelInsights stops every run still going.
func (m *Model) cancelInsights() {
	m.stopInsights()
	waiting := m.ins.consent != nil // nothing started: no message will come back
	m.ins.consent = nil
	for _, r := range m.ins.runs {
		if waiting && r.state == running && r.kind == "bench" {
			r.state, r.note = done, "cancelled"
		}
	}
}

// benchLines renders a Bench run: the estimate while it runs, then the table
// with significant regressions highlighted.
func benchLines(r *run) []string {
	switch {
	case r.state == running:
		return []string{dim.Render("… Bench running: " + strings.Join(r.out, " "))}
	case r.note != "" && len(r.bench.Results) == 0:
		return []string{dim.Render("– Bench: " + r.note)}
	}
	head := "✓ Bench: base → head"
	if r.note != "" {
		head += " (" + r.note + ")"
	}
	lines := []string{dim.Render(head)}
	for _, b := range r.bench.Results {
		l := fmt.Sprintf("  %-34s %-8s %12s → %-12s %8s  p=%.3f n=%s", b.Name, b.Unit, b.Base, b.Head, b.Delta, b.P, b.N)
		switch {
		case b.Regression():
			l = warn.Render(l)
		case !b.Significant:
			l = dim.Render(l)
		}
		lines = append(lines, l)
	}
	for _, w := range r.bench.Warns {
		lines = append(lines, dim.Render("  ! "+w))
	}
	return lines
}
