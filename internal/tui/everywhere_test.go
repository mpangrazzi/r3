package tui_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

func TestOutsideACloneTheInboxListsEveryRepository(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reachable()
	in := func(repo, pr string) string {
		return strings.TrimSuffix(pr, "}") + fmt.Sprintf(`,"repository":{"nameWithOwner":%q}}`, repo)
	}
	h.Reply("gh", apptest.Reply{Args: []string{"api", "graphql", "-f", "direct=is:pr is:open archived:false user-review-requested:@me"}, Stdout: fmt.Sprintf(
		`{"data":{"direct":{"nodes":[%s]},"team":{"nodes":[%s,%s]},"mine":{"nodes":[]}}}`,
		in("acme/widgets", prJSON(7, "Add widget sizes", "octocat")), in("acme/widgets", prJSON(7, "Add widget sizes", "octocat")), in("acme/gears", prJSON(7, "Oil the gears", "hubot")))})
	s := h.StartInboxIn(t.TempDir(), 140, 30)
	s.Settle()
	expect(t, s.Frame(), []string{"every repository", "2 PRs", "acme/widgets#7 Add widget sizes", "Requested from your teams  1", "acme/gears#7 Oil the gears"},
		[]string{"Commits", "ctrl+a", "Other open PRs"})
	s.Keys("tab", "ctrl+a")
	expect(t, s.Frame(), []string{"acme/gears#7", "need a local clone"}, []string{"Recent Commits"})

	// The same number in two repositories is two PRs.
	s.Keys("g", "e", "a", "r", "s")
	expect(t, s.Frame(), []string{"acme/gears#7"}, []string{"acme/widgets#7"})
	s.Keys("esc", "enter")
	expect(t, s.Frame(), []string{"#7 Add widget sizes", "1. widget"}, nil)
	s.Keys("q")
	expect(t, s.Frame(), []string{"every repository", "acme/gears#7 Oil the gears"}, []string{"Large"})
}
