package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/agent"
)

// The command-backed Insights run the PR's own code: linters (Perf, Style)
// and tests (Tests). Nothing starts before the Reviewer consents for the head
// SHA (ADR 0007).

// consentAsk is the prompt on screen; then runs once the Reviewer says yes.
type consentAsk struct {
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

// consentPath is the record that the Reviewer allowed this head SHA to run.
func (m *Model) consentPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "r3", "consent", m.repo.Owner, m.repo.Name, m.pr.HeadSHA+".json"), nil
}

func (m *Model) consented() bool {
	p, err := m.consentPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

func (m *Model) grant() {
	p, err := m.consentPath()
	if err == nil {
		b, _ := json.Marshal(map[string]any{"fork": m.pr.Fork, "at": time.Now().UTC().Format(time.RFC3339)})
		err = writeAtomic(p, b)
	}
	if err != nil {
		m.note = "Consent not saved: " + err.Error() // asks again next time
	}
}

// guarded runs then now if the head SHA is consented to, else asks first.
func (m *Model) guarded(then func() tea.Cmd) tea.Cmd {
	if m.consented() {
		return then()
	}
	m.ins.consent = &consentAsk{fork: m.pr.Fork, then: then}
	return nil
}

// commandInsight starts the command-backed half of d, if it has one. llm
// says whether d also runs its LLM half.
func (m *Model) commandInsight(d agent.InsightDef, sc agent.Scope) (cmd tea.Cmd, llm bool) {
	switch d.Key {
	case "perf", "style":
		return m.startLint(d, sc), true
	case "tests":
		return m.startTests(d, sc), false
	case "bench":
		return m.startBench(d, sc), false
	}
	return nil, true
}

// addCommandRun adds a run of kind, replacing a finished one of the same kind.
func (m *Model) addCommandRun(d agent.InsightDef, sc agent.Scope, kind string) *run {
	for i, r := range m.ins.runs {
		if r.def.Name == d.Name && r.sc.Key() == sc.Key() && r.kind == kind {
			if r.state == running {
				m.note = d.Name + " is already running"
				return nil
			}
			m.ins.runs = append(m.ins.runs[:i], m.ins.runs[i+1:]...)
			break
		}
	}
	r := &run{def: d, sc: sc, kind: kind}
	m.ins.runs = append(m.ins.runs, r)
	m.ins.sel = 0
	return r
}

func (m *Model) startLint(d agent.InsightDef, sc agent.Scope) tea.Cmd {
	perf := d.Key == "perf"
	plan, notes := agent.LintPlan(m.wt.Path, perf, sc.Changes)
	r := m.addCommandRun(d, sc, "lint")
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
	return m.guarded(func() tea.Cmd {
		return func() tea.Msg {
			fs, more := agent.RunLinters(ctx, dir, perf, plan, sc.Changes)
			return lintMsg{r, fs, append(notes, more...)}
		}
	})
}

func (m *Model) startTests(d agent.InsightDef, sc agent.Scope) tea.Cmd {
	r := m.addCommandRun(d, sc, "tests")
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
	return m.guarded(func() tea.Cmd {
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
		r.state, r.fs, r.note = done, stamp(r.def, msg.fs), strings.Join(msg.notes, ", ")
		return nil, true
	case testLineMsg:
		if msg.end {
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
		m.ins.consent = nil
		if msg.String() == "y" {
			m.grant()
			return c.then(), true
		}
		for _, r := range m.ins.runs { // refused: nothing will run
			if r.state == running && r.kind != "" {
				r.state, r.note = done, "not run: consent refused"
			}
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
func commandLines(r *run) []string {
	if r.kind == "bench" {
		return benchLines(r)
	}
	name := r.def.Name
	if r.kind == "lint" {
		name += " lint"
	}
	switch {
	case r.state == running && r.kind == "lint":
		return []string{dim.Render("… " + name + " running")}
	case r.kind == "lint" && r.note != "" && len(r.fs) == 0:
		return []string{dim.Render("– " + name + ": " + r.note)}
	case r.kind == "lint" && len(r.fs) == 0:
		return []string{dim.Render("✓ " + name + ": nothing on the changed lines")}
	case r.kind == "lint":
		if r.note != "" {
			return []string{dim.Render("– " + name + ": " + r.note)}
		}
		return nil
	case r.note != "":
		return []string{dim.Render("– " + name + ": " + r.note)}
	}
	head := "… " + name + " running"
	if r.state == done {
		head = "✓ " + name + " finished"
	}
	lines := []string{dim.Render(head)}
	for _, l := range r.out[max(0, len(r.out)-4):] {
		lines = append(lines, dim.Render("  "+l))
	}
	return lines
}
