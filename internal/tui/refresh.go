package tui

import (
	"cmp"
	"fmt"
	"os"
	"strconv"
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
	"github.com/mpangrazzi/r3/internal/store"
)

// lastOpen is a PR as r3 last opened it: its metadata and its worktree. It
// lets the next open paint at once, then refresh from GitHub (story 4).
type lastOpen struct {
	PR github.PR
	WT repo.Worktree
}

func lastOpenPath(r *repo.Repo, n int) (string, error) {
	return store.Cache("prs", r.Owner, r.Name, strconv.Itoa(n)+".json")
}

// loadLastOpen reads PR n as r3 last opened it, if its worktree is still there.
func loadLastOpen(r *repo.Repo, n int) (lastOpen, bool) {
	var lo lastOpen
	p, err := lastOpenPath(r, n)
	if err != nil || store.ReadJSON(p, &lo) != nil || lo.WT.Path == "" {
		return lo, false
	}
	_, err = os.Stat(lo.WT.Path)
	return lo, err == nil
}

// saveLastOpen records what was opened. The cache is an optimisation: a
// failed write costs a slower next open.
func saveLastOpen(r *repo.Repo, pr github.PR, wt repo.Worktree) {
	if p, err := lastOpenPath(r, pr.Number); err == nil {
		wt.Note = "" // said once, when it happened
		store.WriteJSON(p, lastOpen{pr, wt})
	}
}

// refreshedMsg is GitHub's view of a PR painted from the cache.
type refreshedMsg struct {
	pr  github.PR
	wt  repo.Worktree
	err error
}

// refresh checks gh, rereads the PR's metadata and fetches its head, all at
// once, after a PR was painted from the cache.
func (m *Model) refresh() tea.Cmd {
	r, pr := m.repo, m.pr
	return func() tea.Msg {
		var msg refreshedMsg
		var authErr, prErr, wtErr error
		var wg sync.WaitGroup
		wg.Go(func() { authErr = github.Check() })
		wg.Go(func() { msg.pr, prErr = github.FetchPR(r.Owner, r.Name, pr.Number) })
		wg.Go(func() { msg.wt, wtErr = r.Checkout(pr.Number, pr.BaseRef) })
		wg.Wait()
		// A logged-out gh explains a failed metadata call, so it comes first.
		if msg.err = cmp.Or(authErr, prErr, wtErr); msg.err == nil {
			saveLastOpen(r, msg.pr, msg.wt)
		}
		return msg
	}
}

// refreshed takes GitHub's view in. When the head moved, the Review is
// reloaded in place, keeping the cursor where it can.
func (m *Model) refreshed(msg refreshedMsg) tea.Cmd {
	if msg.err != nil {
		m.note = "Showing the PR as last opened: " + msg.err.Error()
		return nil
	}
	m.pr = msg.pr
	if msg.wt.Head == m.wt.Head && msg.wt.Base == m.wt.Base {
		return nil
	}
	m.wt, m.note = msg.wt, fmt.Sprintf("The PR's head moved to %.7s: reloaded", msg.wt.Head)
	return m.load(msg.wt)
}
