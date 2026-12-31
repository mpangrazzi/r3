package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/repo"
)

// The PR opens on its diff, and its worktree comes after: checking out a big
// repository takes longer than fetching and reading the PR. Until then m.wt
// has no Path, and what runs or reads files there waits (see noWorktree).

// worktreeMsg says the worktree of the PR named by key (see prKey) is ready,
// at wt, or why it is not.
type worktreeMsg struct {
	key string
	wt  repo.Worktree
	err error
}

// addWorktree makes the PR's worktree, unless it is there or on its way.
func (m *Model) addWorktree() tea.Cmd {
	if m.wt.Path != "" || m.wt.Head == m.wtMaking {
		return nil
	}
	m.wtMaking, m.wtErr = m.wt.Head, nil
	r, pr, wt, key := m.repo, m.pr, m.wt, m.prKey()
	return func() tea.Msg {
		wt, err := app.AddWorktree(r, pr, wt)
		return worktreeMsg{key, wt, err}
	}
}

func (m *Model) worktreeAdded(msg worktreeMsg) tea.Cmd {
	if msg.key != m.prKey() || msg.wt.Head != m.wt.Head {
		return nil
	}
	m.wtMaking, m.wtErr = "", msg.err
	if msg.err != nil {
		m.note = m.noWorktree()
		return nil
	}
	m.wt = msg.wt
	clear(m.fileLines)
	m.codeCache.valid = false
	if m.ag.p.pr.Number == m.pr.Number {
		m.ag.p.wt = msg.wt
	}
	return m.leftovers(msg.wt)
}

// noWorktree is why nothing can run in the PR's worktree now, or "".
func (m *Model) noWorktree() string {
	switch {
	case m.wt.Path != "":
		return ""
	case m.wtErr != nil:
		return "r3 could not make the PR's worktree, so only reading and reviewing work: " + m.wtErr.Error()
	}
	return "the PR's worktree is not ready yet"
}

// modelNeedsWorktree is noWorktree for a model that reads the repository:
// the others see only the prompt.
func (m *Model) modelNeedsWorktree() string {
	if !agent.Provider(m.modelSpec()).Repo {
		return ""
	}
	return m.noWorktree()
}

// worktreeTag is the worktree in the header, while it is not there.
func (m *Model) worktreeTag() string {
	switch {
	case m.wtErr != nil:
		return warn.Render(" · no worktree")
	case m.wtMaking != "":
		return dim.Render(" · " + m.spinFrame() + " making the worktree…")
	}
	return ""
}
