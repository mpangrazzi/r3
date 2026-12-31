package tui

import (
	"fmt"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
)

// refreshedMsg is GitHub's view of the PR named by key (see prKey), painted from the cache.
type refreshedMsg struct {
	key string
	pr  github.PR
	wt  repo.Worktree
	err error
}

// showing reports whether the PR named by key is on screen: what was asked for a PR the
// Reviewer has left since must not change the one they see now.
func (m *Model) showing(key string) bool { return m.screen == reviewScreen && m.prKey() == key }

// refresh checks gh, rereads the PR's metadata and fetches its head, all at
// once, after a PR was painted from the cache.
func (m *Model) refresh() tea.Cmd {
	r, pr, wt, key := m.repo, m.pr, m.wt, m.prKey()
	return func() tea.Msg {
		nextPR, wt, err := app.RefreshPR(r, pr, wt)
		return refreshedMsg{key: key, pr: nextPR, wt: wt, err: err}
	}
}

const refreshing = "Refreshing from GitHub…"

// refreshKey is refresh on the Reviewer's demand. A new head replaces the files
// of the PR worktree, so it waits for whatever reads or changes them.
func (m *Model) refreshKey() tea.Cmd {
	why := ""
	switch {
	case m.IsCommit():
		m.note = "read-only commit view: there is nothing to refresh"
		return nil
	case m.parsing || m.wt.Head == "" || m.wtMaking != "":
		why = "the PR has loaded"
	case m.runningCount() > 0:
		why = "the Insights have run"
	case m.llm.cancel != nil:
		why = "the Overview is written"
	case slices.ContainsFunc(m.ed.list, func(e *edit) bool { return e.step == queued || e.step == editing }):
		why = "the Edits have run"
	case len(m.toDeliver()) > 0:
		why = "you deliver or discard the accepted Edits (D)"
	case m.ed.dl.busy != "" || len(m.ag.busy) > 0 || m.acting[m.rv.key] != "" || m.rv.phase == submitting:
		why = "what r3 is sending has arrived"
	}
	if why != "" {
		m.note = "Refresh once " + why
		return nil
	}
	m.note = refreshing
	return m.refresh()
}

// refreshed takes GitHub's view in. When the head moved, the Review is
// reloaded in place, keeping the cursor where it can.
func (m *Model) refreshed(msg refreshedMsg) tea.Cmd {
	if !m.showing(msg.key) {
		return nil
	}
	m.disarm()
	if msg.err != nil {
		m.note = "Showing the PR as last opened: " + msg.err.Error()
		return nil
	}
	m.pr = msg.pr
	if msg.wt.Head == m.wt.Head && msg.wt.Base == m.wt.Base {
		if m.note == refreshing {
			m.note = "Up to date with GitHub"
		}
		return tea.Batch(m.loadThreads(), m.loadStatus(), m.addWorktree())
	}
	m.wt, m.note = msg.wt, fmt.Sprintf("The PR's head moved to %.7s: reloaded", msg.wt.Head)
	if m.ag.p.pr.Number == m.pr.Number {
		baseChanged := m.ag.p.wt.Base != msg.wt.Base
		m.ag.p.wt = msg.wt
		if baseChanged {
			m.invalidateAgentFiles()
		}
	}
	return tea.Batch(m.load(msg.wt), m.loadThreads(), m.loadStatus(), m.addWorktree())
}
