package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
)

// Options are r3's command-line options.
type Options = app.Options

// WithSettings fills o from the Reviewer's saved Settings.
var WithSettings = app.WithSettings

// llmState tracks the Overview of the PR on screen. status is shown in the
// status line while it runs and when it could not run.
type llmState struct {
	opts   Options
	status string
	// notice stays in the status line once the Overview is in, when the
	// digest left Changes out.
	notice string
	cancel context.CancelFunc
}

type overviewMsg struct {
	review *analysis.Review // the Review it was asked for
	out    app.OverviewOutput
	err    error
}

// startOverview overlays the Goal and Themes on the symbol-level Review,
// from the cache when this head was seen before, else from claude.
func (m *Model) startOverview() tea.Cmd {
	m.stopOverview()
	if m.llm.opts.NoLLM {
		m.llm.status = "Goal and Code Areas off (--no-llm)"
		return nil
	}
	if m.review == nil || len(m.review.Themes) == 0 {
		return nil
	}
	prov, _ := agent.SplitProviderModel(m.modelSpec())
	m.llm.status = prov + " is writing the Goal and Code Areas…"
	ctx, cancel := context.WithCancel(context.Background())
	m.llm.cancel = cancel
	r, pr, wt, owner, name, model, effort := m.review, m.pr, m.wt, m.repo.Owner, m.repo.Name, m.modelSpec(), m.llm.opts.Effort
	return func() tea.Msg {
		out, err := app.RunOverview(ctx, r, pr, wt, owner, name, model, effort)
		return overviewMsg{review: r, out: out, err: err}
	}
}

func (m *Model) modelSpec() string {
	return agent.ResolveModel(m.llm.opts.Provider, m.llm.opts.Model)
}

// overviewLoaded replaces the Themes in place, keeping the cursor on the
// same Change. A Theme header has no counterpart in the new Themes, so a
// cursor on one moves to the top.
func (m *Model) overviewLoaded(msg overviewMsg) {
	if m.review != msg.review {
		return
	}
	if m.llm.cancel != nil {
		m.llm.cancel()
		m.llm.cancel = nil
	}
	switch {
	case errors.Is(msg.err, agent.ErrNoClaude):
		m.llm.status = "Goal and Code Areas off: claude is not installed"
		return
	case msg.err != nil:
		m.llm.status = "Goal and Code Areas failed: " + msg.err.Error()
		return
	}
	m.llm.status, m.llm.notice = "", ""
	if msg.out.Omitted > 0 {
		m.llm.notice = fmt.Sprintf("Overview saw %d of %d Changes; the rest are grouped by directory", msg.out.Total-msg.out.Omitted, msg.out.Total)
	}
	id := ""
	if m.nav.focus != onTheme {
		id = m.review.Themes[m.nav.theme].ChangeIDs[m.nav.change]
	}
	m.review = msg.out.Result.Apply(m.review)
	m.mp.theme = clamp(m.mp.theme, 0, max(0, len(m.review.Themes)-1))
	m.mp.top = 0
	m.nav.theme, m.nav.change, m.nav.open = 0, 0, map[int]bool{0: true}
	if id == "" {
		m.nav.focus = onTheme
		return
	}
	for ti, t := range m.review.Themes {
		if ci := slices.Index(t.ChangeIDs, id); ci >= 0 {
			m.nav.theme, m.nav.change, m.nav.open = ti, ci, map[int]bool{ti: true}
		}
	}
}

// Close stops any agent run still going.
func (m *Model) Close() {
	m.stopInsights()
	m.stopOverview()
	m.stopEdits()
}

func (m *Model) stopOverview() {
	if m.llm.cancel != nil {
		m.llm.cancel()
	}
	m.llm.cancel, m.llm.status, m.llm.notice = nil, "", ""
}
