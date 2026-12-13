package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/analysis"
)

// Options are r3's command-line options.
type Options struct {
	Model string // --model; empty means $R3_MODEL, then sonnet
	NoLLM bool   // --no-llm: stay in the deterministic view
}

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
	res    agent.OverviewResult
	err    error
	// omitted of total Changes did not fit the digest.
	omitted, total int
}

// startOverview overlays the Goal and Themes on the symbol-level Review,
// from the cache when this head was seen before, else from claude.
func (m *Model) startOverview() tea.Cmd {
	m.stopOverview()
	if m.llm.opts.NoLLM {
		m.llm.status = "Goal and Themes off (--no-llm)"
		return nil
	}
	if m.review == nil || len(m.review.Themes) == 0 {
		return nil
	}
	m.llm.status = "claude is writing the Goal and Themes…"
	ctx, cancel := context.WithCancel(context.Background())
	m.llm.cancel = cancel
	r, pr, wt, owner, name := m.review, m.pr, m.wt, m.repo.Owner, m.repo.Name
	model := cmp.Or(m.llm.opts.Model, os.Getenv("R3_MODEL"), "sonnet")
	return func() tea.Msg {
		job := agent.OverviewJob(r, pr.Title, pr.Body, wt.Path, model)
		msg := overviewMsg{review: r, omitted: job.Omitted, total: job.Total}
		path, err := overviewPath(owner, name, wt.Head)
		if err != nil {
			msg.err = err
			return msg
		}
		if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &msg.res) == nil {
			return msg
		}
		if msg.err = agent.Run(ctx, job, &msg.res); msg.err == nil {
			// The cache is an optimisation: a failed write costs a rerun.
			b, _ := json.Marshal(msg.res)
			if os.MkdirAll(filepath.Dir(path), 0o755) == nil {
				os.WriteFile(path, b, 0o644)
			}
		}
		return msg
	}
}

func overviewPath(owner, name, head string) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "r3", "overview", owner, name, head+".json"), nil
}

// overviewLoaded replaces the Themes in place, keeping the cursor on the
// same Change. A Theme header has no counterpart in the new Themes, so a
// cursor on one moves to the top.
func (m *Model) overviewLoaded(msg overviewMsg) {
	if m.review != msg.review {
		return
	}
	switch {
	case errors.Is(msg.err, agent.ErrNoClaude):
		m.llm.status = "Goal and Themes off: claude is not installed"
		return
	case msg.err != nil:
		m.llm.status = "Goal and Themes failed: " + msg.err.Error()
		return
	}
	m.llm.status, m.llm.notice = "", ""
	if msg.omitted > 0 {
		m.llm.notice = fmt.Sprintf("Overview saw %d of %d Changes; the rest are grouped by directory", msg.total-msg.omitted, msg.total)
	}
	id := ""
	if m.nav.focus != onTheme {
		id = m.review.Themes[m.nav.theme].ChangeIDs[m.nav.change]
	}
	m.review = msg.res.Apply(m.review)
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
