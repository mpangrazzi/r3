package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
)

// refreshedMsg is GitHub's view of PR n, painted from the cache.
type refreshedMsg struct {
	n   int
	pr  github.PR
	wt  repo.Worktree
	err error
}

// showing reports whether PR n is on screen: what was asked for a PR the
// Reviewer has left since must not change the one they see now.
func (m *Model) showing(n int) bool { return m.screen == reviewScreen && m.pr.Number == n }

// refresh checks gh, rereads the PR's metadata and fetches its head, all at
// once, after a PR was painted from the cache.
func (m *Model) refresh() tea.Cmd {
	r, pr, wt := m.repo, m.pr, m.wt
	return func() tea.Msg {
		nextPR, wt, err := app.RefreshPR(r, pr, wt)
		return refreshedMsg{n: pr.Number, pr: nextPR, wt: wt, err: err}
	}
}

// refreshed takes GitHub's view in. When the head moved, the Review is
// reloaded in place, keeping the cursor where it can.
func (m *Model) refreshed(msg refreshedMsg) tea.Cmd {
	if !m.showing(msg.n) {
		return nil
	}
	m.disarm()
	if msg.err != nil {
		m.note = "Showing the PR as last opened: " + msg.err.Error()
		return nil
	}
	m.pr = msg.pr
	if msg.wt.Head == m.wt.Head && msg.wt.Base == m.wt.Base {
		return m.loadThreads()
	}
	m.wt, m.note = msg.wt, fmt.Sprintf("The PR's head moved to %.7s: reloaded", msg.wt.Head)
	if m.ag.p.pr.Number == m.pr.Number {
		baseChanged := m.ag.p.wt.Base != msg.wt.Base
		m.ag.p.wt = msg.wt
		if baseChanged {
			m.invalidateAgentFiles()
		}
	}
	return tea.Batch(m.load(msg.wt), m.loadThreads())
}
