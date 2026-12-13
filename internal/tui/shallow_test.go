package tui_test

import (
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

func fetchCalls(h *apptest.Harness, flag string) (n int) {
	for _, c := range h.GitCalls() {
		if strings.HasPrefix(c, "fetch ") && strings.Contains(c, flag) {
			n++
		}
	}
	return n
}

func TestShallowCloneDeepensBoundedly(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Shallow()
	s := h.Open("7", 100, 30)

	if f := s.Frame(); !strings.Contains(f, "▾ widget") || !strings.Contains(f, "deepened history by 50 commits") {
		t.Errorf("want the PR opened and the deepening announced:\n%s", f)
	}
	if fetchCalls(h, "--deepen=50") != 1 || fetchCalls(h, "--unshallow") != 0 {
		t.Errorf("want one bounded deepen, no unshallow; git calls: %v", h.GitCalls())
	}
}

func TestFullCloneMakesNoExtraFetch(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Open("7", 100, 30)

	if n := fetchCalls(h, "fetch"); n != 1 {
		t.Errorf("want exactly the one ordinary fetch, got %d: %v", n, h.GitCalls())
	}
}

func TestShallowCloneWithoutMergeBaseNamesUnshallow(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Shallow()
	// A PR head with no history in common with main can never be joined.
	h.Git(h.Clone, "checkout", "-q", "--orphan", "alien")
	h.Git(h.Clone, "commit", "-q", "--allow-empty", "-m", "alien")
	h.Git(h.Clone, "push", "-q", "-f", "origin", "HEAD:refs/pull/7/head")
	s := h.Open("7", 200, 30)

	// The error wraps in a narrow pane; compare with the box, spaces and line breaks removed.
	if f := s.Frame(); !strings.Contains(strings.NewReplacer("│", "", " ", "", "\n", "").Replace(f), "gitfetch--unshallow") {
		t.Errorf("want the error to name the fix:\n%s", f)
	}
	if fetchCalls(h, "--deepen=3200") != 1 || fetchCalls(h, "--deepen=6400") != 0 {
		t.Errorf("want deepening to stop at the cap; git calls: %v", h.GitCalls())
	}
}
