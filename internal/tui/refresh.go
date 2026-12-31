package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
)

// refreshedMsg is GitHub's view of a PR painted from the cache.
type refreshedMsg struct {
	pr  github.PR
	wt  repo.Worktree
	err error
}

// refresh checks gh, rereads the PR's metadata and fetches its head, all at
// once, after a PR was painted from the cache.
func (m *Model) refresh() tea.Cmd {
	r, pr, wt := m.repo, m.pr, m.wt
	return func() tea.Msg {
		nextPR, wt, err := app.RefreshPR(r, pr, wt)
		return refreshedMsg{pr: nextPR, wt: wt, err: err}
	}
}

// refreshed takes GitHub's view in. When the head moved, the Review is
// reloaded in place, keeping the cursor where it can.
func (m *Model) refreshed(msg refreshedMsg) tea.Cmd {
	m.disarm()
	if msg.err != nil {
		m.note = "Showing the PR as last opened: " + msg.err.Error()
		return nil
	}
	m.pr = msg.pr
	if msg.wt.Head == m.wt.Head && msg.wt.Base == m.wt.Base {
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
