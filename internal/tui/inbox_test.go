package tui_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mpangrazzi/r3/internal/apptest"
)

func prJSONAt(n int, title, author string, ago time.Duration) string {
	return fmt.Sprintf(`{"number":%d,"title":%q,"author":{"login":%q},"createdAt":%q,"additions":10,"deletions":2}`,
		n, title, author, time.Now().Add(-ago).Format(time.RFC3339))
}

func prJSON(n int, title, author string) string {
	return prJSONAt(n, title, author, 72*time.Hour)
}

// inboxArgs starts r3's one Inbox query.
var inboxArgs = []string{"api", "graphql", "-f", "direct=repo:acme/widgets is:pr is:open user-review-requested:@me"}

// inboxReplies fakes the Inbox query's four lists (direct, team, mine, all open).
func inboxReplies(h *apptest.Harness, direct, teamOrDirect, mine []string, all ...string) {
	l := func(items []string) string { return `{"nodes":[` + strings.Join(items, ",") + `]}` }
	h.Reply("gh", apptest.Reply{Args: inboxArgs, Stdout: fmt.Sprintf(`{"data":{"direct":%s,"team":%s,"mine":%s,"repository":{"pullRequests":%s}}}`,
		l(direct), l(teamOrDirect), l(mine), l(all))})
}

func TestInboxSectionsAndDedup(t *testing.T) {
	h := apptest.New(t, widgets)
	a := prJSONAt(7, "Add widget sizes", "octocat", 72*time.Hour)
	b := prJSONAt(8, "Fix gadget leak", "hubot", 48*time.Hour)
	c := prJSONAt(9, "My own change", "me", 24*time.Hour)
	d := prJSONAt(10, "Community cleanup", "alice", 2*time.Hour)
	inboxReplies(h, []string{a}, []string{a, b}, []string{c}, a, b, c, d)

	s := h.StartInbox(120, 30)
	if f := s.Frame(); !strings.Contains(f, "Loading") {
		t.Errorf("first frame is not a loading state:\n%s", f)
	}
	s.Settle()
	f := s.Frame()
	expect(t, f, []string{"★ Requested from you  1", "[review] #7 Add widget sizes", "Requested from your teams  1", "Your PRs  1", "Other open PRs  1",
		"@octocat", "3d", "+10 -2", "#8 Fix gadget leak", "#10 Community cleanup", "#9 My own change"}, nil)
	if r := rowOf(f, "#7"); strings.Index(r, "3d") > strings.Index(r, "#7") || strings.Count(r, "3d") != 1 {
		t.Errorf("expected the age once, on the left of #7, got %q", r)
	}
	if n := strings.Count(f, "#7 Add widget sizes"); n != 1 {
		t.Errorf("PR 7 appears %d times, want once (direct only):\n%s", n, f)
	}
	if i, j := strings.Index(f, "#7 "), strings.Index(f, "Requested from your teams"); i > j {
		t.Errorf("PR 7 is not under Requested from you:\n%s", f)
	}
	// Your PRs come before the other open PRs, even older ones.
	if i, j := strings.Index(f, "#9 "), strings.Index(f, "#10 "); i < 0 || j < 0 || i > j {
		t.Errorf("Your PRs are not above the other open PRs:\n%s", f)
	}
	if n := strings.Count(f, "\n") + 1; n != 30 {
		t.Errorf("inbox frame has %d lines, want 30", n)
	}
}

func TestInboxFilterMatchesTitleAuthorAndNumber(t *testing.T) {
	h := apptest.New(t, widgets)
	inboxReplies(h, []string{prJSONAt(7, "Add widget sizes", "octocat", time.Hour), prJSONAt(8, "Fix gadget leak", "hubot", 2*time.Hour)}, nil, nil)
	s := h.StartInbox(120, 30)
	s.Settle()
	for _, tc := range []struct{ typed, want, notWant string }{
		{"gdgt", "#8 Fix gadget leak", "#7 Add"},
		{"hub", "#8 Fix gadget leak", "#7 Add"},
		{"7", "#7 Add widget sizes", "#8 Fix"},
	} {
		s.Keys("esc")
		s.Keys(strings.Split(tc.typed, "")...)
		expect(t, s.Frame(), []string{tc.want}, []string{tc.notWant})
	}
}

func TestInboxEnterOpensReviewAndQReturns(t *testing.T) {
	h := apptest.New(t, widgets)
	inboxReplies(h, []string{prJSON(7, "Add widget sizes", "octocat")}, nil, nil)
	s := h.StartInbox(120, 30)
	s.Settle()

	s.Keys("enter")
	expect(t, s.Frame(), []string{"#7 Add widget sizes", "1. widget"}, []string{"Requested from you"})

	s.Keys("tab", "l", "l", "+")
	expect(t, s.Frame(), []string{"func Large() int {"}, nil)

	s.Keys("q")
	expect(t, s.Frame(), []string{"Requested from you  1"}, []string{"Large"})
}

func TestInboxPrunesClosedPRsAndKeepsOpenOnesAndState(t *testing.T) {
	h := apptest.New(t, widgets)
	cache, _ := os.UserCacheDir()
	cfg, _ := os.UserConfigDir()
	stateFile := filepath.Join(cfg, "r3", "marks.json")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Dir(stateFile), 0o755))
	must(os.WriteFile(stateFile, []byte("{}"), 0o644))

	h.Open("7", 100, 30) // caches the worktree and refs of PR 7
	wt7 := filepath.Join(cache, "r3", "worktrees", "acme", "widgets", "7")
	wt8 := filepath.Join(cache, "r3", "worktrees", "acme", "widgets", "8")
	h.Git(h.Clone, "worktree", "add", "--quiet", "--detach", wt8, "HEAD")
	h.Git(h.Clone, "update-ref", "refs/r3/pull/8/head", "HEAD")

	inboxReplies(h, nil, nil, nil)
	h.PRStates(map[int]string{7: "MERGED", 8: "OPEN"})
	h.StartInbox(120, 30).Settle()

	if q := pruneQueries(h); len(q) != 1 || !strings.Contains(q[0], "pullRequest(number:7)") || !strings.Contains(q[0], "pullRequest(number:8)") || strings.Count(q[0], "pullRequest(") != 2 {
		t.Errorf("want one question about exactly the cached PRs 7 and 8, got %q", q)
	}

	if _, err := os.Stat(wt7); !os.IsNotExist(err) {
		t.Errorf("worktree of merged PR 7 survives: %v", err)
	}
	if refs := h.Git(h.Clone, "for-each-ref", "refs/r3/pull/7/"); refs != "" {
		t.Errorf("refs of PR 7 survive:\n%s", refs)
	}
	if _, err := os.Stat(wt8); err != nil {
		t.Errorf("worktree of open PR 8 was removed: %v", err)
	}
	if h.Git(h.Clone, "for-each-ref", "refs/r3/pull/8/") == "" {
		t.Error("refs of open PR 8 were removed")
	}
	if _, err := os.Stat(stateFile); err != nil {
		t.Errorf("State was touched: %v", err)
	}
}

func TestInboxShowsTheFixWhenGhIsLoggedOut(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", apptest.Reply{Args: []string{"auth", "status"}, Code: 1})
	h.Reply("gh", apptest.Reply{Args: inboxArgs, Code: 1})
	s := h.StartInbox(120, 30)
	s.Settle()
	expect(t, s.Frame(), []string{"Fix: gh auth login"}, nil)
}

func TestOpeningAPRPrunesClosedPRsButNeverTheOneOnScreen(t *testing.T) {
	h := apptest.New(t, widgets)
	cache, _ := os.UserCacheDir()
	wt7 := filepath.Join(cache, "r3", "worktrees", "acme", "widgets", "7")
	wt8 := filepath.Join(cache, "r3", "worktrees", "acme", "widgets", "8")
	h.Git(h.Clone, "worktree", "add", "--quiet", "--detach", wt8, "HEAD")
	h.PRStates(map[int]string{7: "MERGED", 8: "CLOSED"})

	s := h.Open("7", 100, 30)

	if _, err := os.Stat(wt8); !os.IsNotExist(err) {
		t.Errorf("worktree of closed PR 8 survives: %v", err)
	}
	if _, err := os.Stat(wt7); err != nil {
		t.Errorf("worktree of PR 7, on screen, was pruned: %v", err)
	}
	if q := pruneQueries(h); len(q) != 1 || strings.Contains(q[0], "number:7") {
		t.Errorf("want one question about PR 8 only, got %q", q)
	}
	expect(t, s.Frame(), []string{"Large"}, nil)
}

// pruneQueries are the GraphQL queries asking for PR states.
func pruneQueries(h *apptest.Harness) (qs []string) {
	for _, c := range h.Calls("gh") {
		if q := c.Args[len(c.Args)-1]; len(c.Args) > 2 && c.Args[1] == "graphql" && strings.Contains(q, "){state}") {
			qs = append(qs, q)
		}
	}
	return
}

func TestInboxRowsShowReviewedProgressOfOpenedPRs(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 120, 30)
	s.Keys("n", "x")
	expect(t, s.Frame(), []string{"1/2 reviewed"}, nil)

	inboxReplies(h, []string{prJSONAt(7, "Add widget sizes", "octocat", time.Hour), prJSONAt(8, "Fix gadget leak", "hubot", 2*time.Hour)}, nil, nil)
	in := h.StartInbox(120, 30)
	in.Settle()
	expect(t, rowOf(in.Frame(), "#7"), []string{"1/2 reviewed"}, nil)
	expect(t, rowOf(in.Frame(), "#8"), nil, []string{"reviewed"})

	in.Keys("enter", "n", "x", "q")
	expect(t, rowOf(in.Frame(), "#7"), []string{"2/2 reviewed"}, nil)
}

func rowOf(frame, s string) string {
	for l := range strings.SplitSeq(frame, "\n") {
		if strings.Contains(l, s) {
			return l
		}
	}
	return ""
}

func TestInboxShowsPRStateBadgesAndFiltersByState(t *testing.T) {
	h := apptest.New(t, widgets)
	ts := time.Now().Add(-2 * time.Hour).Format(time.RFC3339)
	mk := func(n int, title, extra string) string {
		return fmt.Sprintf(`{"number":%d,"title":%q,"author":{"login":"dev"},"createdAt":%q,"additions":4,"deletions":1,%s}`, n, title, ts, extra)
	}
	all := []string{
		mk(11, "Ready to ship", `"state":"OPEN","reviewDecision":"APPROVED"`),
		mk(12, "Needs fixes", `"state":"OPEN","reviewDecision":"CHANGES_REQUESTED"`),
		mk(13, "In merge queue", `"state":"OPEN","autoMergeRequest":{"enabledAt":"2026-12-14T10:00:00Z"}`),
		mk(14, "Has comments", `"state":"OPEN","latestReviews":{"totalCount":1}`),
		mk(15, "Already merged", `"state":"MERGED"`),
		mk(16, "Work in progress", `"state":"OPEN","isDraft":true`),
	}
	inboxReplies(h, nil, nil, nil, all...)
	s := h.StartInbox(120, 30)
	s.Settle()

	f := s.Frame()
	expect(t, f, []string{
		"[approved] #11 Ready to ship",
		"[changes req] #12 Needs fixes",
		"[queued] #13 In merge queue",
		"[reviewed] #14 Has comments",
		"[merged] #15 Already merged",
		"[draft] #16 Work in progress",
	}, nil)

	// Filtering by status label narrows the list.
	s.Keys(strings.Split("queued", "")...)
	expect(t, s.Frame(), []string{"#13 In merge queue"}, []string{"#11 Ready to ship", "#12 Needs fixes"})
}

func TestInboxHighlightsBotPRsAndFiltersByBot(t *testing.T) {
	h := apptest.New(t, widgets)
	ts := time.Now().Add(-time.Hour).Format(time.RFC3339)
	botPR := fmt.Sprintf(`{"number":20,"title":"Bump deps","author":{"login":"dependabot","__typename":"Bot"},"createdAt":%q,"additions":3,"deletions":3,"state":"OPEN"}`, ts)
	humanPR := prJSONAt(21, "Add feature", "alice", 2*time.Hour)
	inboxReplies(h, nil, nil, nil, botPR, humanPR)

	s := h.StartInbox(120, 30)
	s.Settle()
	expect(t, s.Frame(), []string{"[bot] #20 Bump deps", "#21 Add feature"}, []string{"[bot] #21"})

	s.Keys(strings.Split("bot", "")...)
	expect(t, s.Frame(), []string{"[bot] #20 Bump deps"}, []string{"#21 Add feature"})
}

func TestInboxRefreshUpdatesListAndPreservesSelection(t *testing.T) {
	h := apptest.New(t, widgets)
	pr1 := prJSONAt(7, "Add widget sizes", "octocat", 2*time.Hour)
	pr2 := prJSONAt(8, "Fix gadget leak", "hubot", 3*time.Hour)
	inboxReplies(h, nil, nil, nil, pr1, pr2)

	s := h.StartInbox(120, 30)
	s.Settle()
	// Select the second PR (#8).
	s.Keys("down")
	expect(t, s.Frame(), []string{"#7 Add widget sizes", "#8 Fix gadget leak"}, []string{"#9 Brand new PR"})

	// A newer PR (#9) arrives on GitHub; ctrl+r refreshes and keeps selection on #8.
	pr3 := prJSONAt(9, "Brand new PR", "alice", 5*time.Minute)
	inboxReplies(h, nil, nil, nil, pr3, pr1, pr2)
	s.Keys("ctrl+r")
	expect(t, s.Frame(), []string{"#9 Brand new PR", "#7 Add widget sizes", "#8 Fix gadget leak"}, nil)
	if !strings.Contains(rowOf(s.Frame(), "#8"), "▎") {
		t.Errorf("expected cursor to stay on #8 after refresh, got row:\n%s", rowOf(s.Frame(), "#8"))
	}
}
