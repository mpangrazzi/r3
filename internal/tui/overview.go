package tui

import (
	"context"
	"errors"
	"fmt"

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
	// off is set when no Overview can run (--no-llm, no claude); status says why.
	off bool
	// ask is set when no Overview is cached: the key bar offers g g.
	ask    bool
	cancel context.CancelFunc
}

type overviewMsg struct {
	review *analysis.Review // the Review it was asked for
	out    app.OverviewOutput
	err    error
}

// startOverview overlays the Goal and Themes on the symbol-level Review,
// from the cache when this head was seen before, else, when run is set,
// from the model. Opening a PR does not run it: g twice does. A cached one
// written with other rules counts, unless sameRules is set.
func (m *Model) startOverview(run, sameRules bool) tea.Cmd {
	m.stopOverview()
	m.llm.off, m.llm.ask = false, false
	if m.llm.opts.NoLLM {
		m.llm.status, m.llm.off = "Goal and Code Areas off (--no-llm)", true
		return nil
	}
	if m.review == nil || len(m.review.Themes) == 0 {
		return nil
	}
	ctx := context.Background()
	if why := m.modelNeedsWorktree(); run && why != "" {
		m.note, run = why, false
	}
	if run {
		prov, _ := agent.SplitProviderModel(m.modelSpec())
		m.llm.status = prov + " is writing the Overview: Goal, Code Areas, Change roles…"
		ctx, m.llm.cancel = context.WithCancel(ctx)
	}
	r, pr, wt, owner, name, model, effort := m.review, m.pr, m.wt, m.repo.Owner, m.repo.Name, m.modelSpec(), m.llm.opts.Effort
	return func() tea.Msg {
		if run && !sameRules {
			if out, err := app.RunOverview(ctx, r, pr, wt, owner, name, model, effort, false); err == nil {
				return overviewMsg{review: r, out: out}
			}
		}
		out, err := app.RunOverview(ctx, r, pr, wt, owner, name, model, effort, run)
		return overviewMsg{review: r, out: out, err: err}
	}
}

// writeOverview has the model write the Overview, on g twice.
func (m *Model) writeOverview() tea.Cmd {
	if m.llm.off {
		return nil
	}
	if !m.twice("g", "has "+agent.ProviderLabel(m.modelSpec())+" write the Overview in 3 levels: the PR's Goal, its Code Areas and each Change's role") {
		return nil
	}
	return m.startOverview(true, true)
}

func (m *Model) modelSpec() string {
	return agent.ResolveModel(m.llm.opts.Provider, m.llm.opts.Model)
}

func (m *Model) overviewLoaded(msg overviewMsg) {
	if m.review != msg.review {
		return
	}
	if m.llm.cancel != nil {
		m.llm.cancel()
		m.llm.cancel = nil
	}
	switch {
	case errors.Is(msg.err, app.ErrNotCached):
		m.llm.ask = true
		return
	case errors.Is(msg.err, agent.ErrNoClaude):
		m.llm.status, m.llm.off = "Goal and Code Areas off: claude is not installed", true
		return
	case msg.err != nil:
		m.llm.status = "Goal and Code Areas failed: " + msg.err.Error()
		return
	}
	m.llm.status, m.llm.notice = "", ""
	if msg.out.Omitted > 0 {
		m.llm.notice = fmt.Sprintf("Overview saw %d of %d Changes; the rest are grouped by directory", msg.out.Total-msg.out.Omitted, msg.out.Total)
	}
	m.replaceReview(msg.out.Result.Apply(m.review))
}

// Close stops any agent run still going.
func (m *Model) Close() {
	m.stopInsights()
	m.stopOverview()
	m.stopEdits()
	app.DropDefaultPrompts() // ctrl+c quits past the settings panel's own
}

func (m *Model) stopOverview() {
	if m.llm.cancel != nil {
		m.llm.cancel()
	}
	m.llm.cancel, m.llm.status, m.llm.notice = nil, "", ""
}
