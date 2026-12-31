package tui_test

import (
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

func TestReopenPaintsFromTheCacheThenReloadsWhenTheHeadMoved(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Open("7", 120, 30)
	h.MoveHead(map[string]string{"widget/size.go": strings.Replace(widgets.Head["widget/size.go"], "99", "100", 1)})
	gh, fetches := len(h.Calls("gh")), countPrefix(h.GitCalls(), "fetch")

	s, err := h.Start("7", 120, 30)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Calls("gh")) != gh || countPrefix(h.GitCalls(), "fetch") != fetches {
		t.Errorf("opening a cached PR called the network: gh %v", h.Calls("gh")[gh:])
	}
	expect(t, s.Frame(), []string{"#7 Add widget sizes", "@octocat"}, nil)

	s.Settle()
	expect(t, s.Frame(), []string{"The PR's head moved to", "reloaded"}, nil)
	s.Keys("tab", "l", "l")
	expect(t, s.Frame(), []string{"▌+     return 100"}, []string{"return 99"})
}

func TestReopenWithGhLoggedOutShowsTheCachedPRAndSaysWhy(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Open("7", 120, 30)
	h.Reply("gh", apptest.Reply{Args: []string{"auth", "status"}, Code: 1})
	h.Reply("gh", apptest.Reply{Args: apptest.MetaArgs(7), Code: 1})

	s := h.Open("7", 120, 30)
	expect(t, s.Frame(), []string{"Large", "Showing the PR as last opened", "Fix: gh auth login"}, nil)
}

func countPrefix(ss []string, p string) (n int) {
	for _, s := range ss {
		if strings.HasPrefix(s, p) {
			n++
		}
	}
	return
}

func TestReopenWithAnUnchangedHeadFetchesNothing(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Open("7", 120, 30)
	fetches := countPrefix(h.GitCalls(), "fetch")

	s := h.Open("7", 120, 30)
	s.Settle()
	if n := countPrefix(h.GitCalls(), "fetch"); n != fetches {
		t.Errorf("the refresh fetched %d times although GitHub reports the same head", n-fetches)
	}
	expect(t, s.Frame(), []string{"Large"}, []string{"Showing the PR as last opened", "moved"})
}

func TestAPRWhoseBaseBranchIsGoneOpens(t *testing.T) {
	h := apptest.New(t, widgets)
	h.DropBase()
	s := h.Open("7", 120, 30)
	expect(t, s.Frame(), []string{"Large"}, []string{"Could not open"})
}
