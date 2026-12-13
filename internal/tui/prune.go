package tui

import (
	"os"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
)

// prune removes, off the UI loop and best effort, the cached worktrees of
// merged and closed PRs, and what r3 kept of their last open, at every
// launch (story 70). keep, the PR on screen, is never pruned. State is not
// touched.
func prune(r *repo.Repo, keep int) tea.Cmd {
	return func() tea.Msg {
		nums, err := r.Cached()
		nums = slices.DeleteFunc(nums, func(n int) bool { return n == keep })
		if err != nil || len(nums) == 0 {
			return nil
		}
		closed, err := github.NotOpen(r.Owner, r.Name, nums)
		if err != nil {
			return nil
		}
		r.Prune(closed)
		for _, n := range closed {
			if p, err := lastOpenPath(r, n); err == nil {
				os.Remove(p)
			}
		}
		return nil
	}
}
