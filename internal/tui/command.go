package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/app"
)

// The command-backed Insights run the PR's own code: linters (Perf, Style)
// and tests (Tests). Nothing starts before the Reviewer consents for the head
// SHA (ADR 0007).

// consentAsk is the prompt on screen; then runs once the Reviewer says yes.
type consentAsk struct {
	run  *run // the pending command run waiting on this prompt
	fork bool
	info string // what is about to run and how long it takes
	ok   bool   // the head SHA is already consented to: only confirm
	then func() tea.Cmd
}

type lintMsg struct {
	r     *run
	fs    []agent.Finding
	notes []string
}

type testLineMsg struct {
	r    *run
	line string
	end  bool
	ch   <-chan string
}

func (m *Model) consented() bool {
	return app.HasConsent(m.repo.Owner, m.repo.Name, m.pr.HeadSHA)
}

func (m *Model) grant() {
	if err := app.GrantConsent(m.repo.Owner, m.repo.Name, m.pr.HeadSHA, m.pr.Fork); err != nil {
		m.note = "Consent not saved: " + err.Error() // asks again next time
	}
}

// guarded runs then now if the head SHA is consented to, else asks first.
func (m *Model) guarded(r *run, then func() tea.Cmd) tea.Cmd {
	if m.consented() {
		return then()
	}
	m.ins.consent = &consentAsk{run: r, fork: m.pr.Fork, then: then}
	return nil
}

// commandInsight starts the command-backed half of d, if it has one. llm
// says whether d also runs its LLM half.
func (m *Model) commandInsight(d agent.InsightDef, sc agent.Scope) (cmd tea.Cmd, llm bool) {
	switch d.Backend {
	case agent.StyleLint, agent.PerfLint:
		return m.startLint(d, sc), true
	case agent.Tests:
		return m.startTests(d, sc), false
	case agent.Bench:
		return m.startBench(d, sc), false
	}
	return nil, true
}

// addCommandRun adds the command run of d, replacing a finished one.
func (m *Model) addCommandRun(d agent.InsightDef, sc agent.Scope) *run {
	for i, r := range m.ins.runs {
		if r.def.Name == d.Name && r.sc.Key() == sc.Key() && r.kind == d.Backend {
			if r.state == running {
				m.note = d.Name + " is already running"
				return nil
			}
			m.ins.runs = append(m.ins.runs[:i], m.ins.runs[i+1:]...)
			break
		}
	}
	r := &run{def: d, sc: sc, kind: d.Backend}
	m.ins.runs = append(m.ins.runs, r)
	m.ins.sel = 0
	return r
}

func (m *Model) startLint(d agent.InsightDef, sc agent.Scope) tea.Cmd {
	perf := d.Backend == agent.PerfLint
	plan, notes := agent.LintPlan(m.wt.Path, perf, sc.Changes)
	r := m.addCommandRun(d, sc)
	if r == nil {
		return nil
	}
	r.state = done
	r.note = strings.Join(notes, ", ")
	if len(plan) == 0 {
		if r.note == "" {
			r.note = "no linter for these files"
		}
		return nil
	}
	r.state = running
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	dir := m.wt.Path
	return m.guarded(r, func() tea.Cmd {
		return func() tea.Msg {
			fs, more := agent.RunLinters(ctx, dir, perf, plan, sc.Changes)
			return lintMsg{r, fs, append(notes, more...)}
		}
	})
}

func (m *Model) startTests(d agent.InsightDef, sc agent.Scope) tea.Cmd {
	r := m.addCommandRun(d, sc)
	if r == nil {
		return nil
	}
	cmds := agent.FindTests(m.wt.Path, sc.Changes)
	if len(cmds) == 0 {
		r.state, r.note = done, "no tests found"
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	dir := m.wt.Path
	return m.guarded(r, func() tea.Cmd {
		ch := agent.RunTests(ctx, dir, cmds)
		return nextLine(r, ch)
	})
}

func nextLine(r *run, ch <-chan string) tea.Cmd {
	return func() tea.Msg {
		l, ok := <-ch
		return testLineMsg{r, l, !ok, ch}
	}
}

// commandUpdate is insightUpdate's hook for consent keys and command output.
func (m *Model) commandUpdate(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case lintMsg:
		r := msg.r
		if r.cancel != nil {
			r.cancel()
			r.cancel = nil
		}
		r.state, r.fs, r.note = done, stamp(r.def, msg.fs), strings.Join(msg.notes, ", ")
		return nil, true
	case testLineMsg:
		if msg.end {
			if msg.r.cancel != nil {
				msg.r.cancel()
				msg.r.cancel = nil
			}
			msg.r.state = done
			return nil, true
		}
		msg.r.out = append(msg.r.out, msg.line)
		return nextLine(msg.r, msg.ch), true
	case benchMsg:
		m.benchDone(msg)
		return nil, true
	case tea.KeyPressMsg:
		c := m.ins.consent
		if c == nil {
			return nil, false
		}
		if msg.String() == "ctrl+c" {
			return nil, false
		}
		m.ins.consent = nil
		if msg.String() == "y" {
			m.grant()
			return c.then(), true
		}
		if c.run != nil && c.run.state == running {
			if c.run.cancel != nil {
				c.run.cancel()
				c.run.cancel = nil
			}
			c.run.state, c.run.note = done, "not run: consent refused"
		}
		return nil, true
	}
	return nil, false
}

// consentLines is the prompt shown in the drawer.
func (m *Model) consentLines() []string {
	c := m.ins.consent
	if c.ok {
		return []string{c.info, "y start · any other key cancels"}
	}
	var ls []string
	if c.fork {
		ls = []string{
			warn.Render("!! FORK PR: this runs code written by someone else on your machine !!"),
			warn.Render(fmt.Sprintf("Head %.8s comes from another repository. Run its linters and tests?", m.pr.HeadSHA)),
			"y run it · any other key cancels",
		}
	} else {
		ls = []string{warn.Render(fmt.Sprintf("This runs the PR's linters and tests on your machine (head %.8s). Allow?", m.pr.HeadSHA)), "y allow · any other key cancels"}
	}
	if c.info != "" {
		ls = append([]string{c.info}, ls...)
	}
	return ls
}

// commandLines renders a command run: its status, and the tail of its output.
func commandLines(r *run, spin string) []string {
	if r.kind == agent.Bench {
		return benchLines(r, spin)
	}
	lint := r.kind.Lint()
	name := r.def.Name
	if lint {
		name += " lint"
	}
	switch {
	case r.state == running && lint:
		return []string{dim.Render(spin + " " + name + " running")}
	case lint && r.note != "" && len(r.fs) == 0:
		return []string{dim.Render("– " + name + ": " + r.note)}
	case lint && len(r.fs) == 0:
		return []string{dim.Render("✓ " + name + ": nothing on the changed lines")}
	case lint:
		if r.note != "" {
			return []string{dim.Render("– " + name + ": " + r.note)}
		}
		return nil
	case r.note != "":
		return []string{dim.Render("– " + name + ": " + r.note)}
	}
	head := spin + " " + name + " running"
	if r.state == done {
		head = "✓ " + name + " finished"
	}
	lines := []string{dim.Render(head)}
	for _, l := range r.out[max(0, len(r.out)-4):] {
		lines = append(lines, dim.Render("  "+visible(ansi.Strip(l))))
	}
	return lines
}
