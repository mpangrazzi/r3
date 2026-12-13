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

func prJSON(n int, title, author string) string {
	return fmt.Sprintf(`{"number":%d,"title":%q,"author":{"login":%q},"createdAt":%q,"additions":10,"deletions":2}`,
		n, title, author, time.Now().Add(-72*time.Hour).Format(time.RFC3339))
}

// inboxReplies fakes the three searches.
func inboxReplies(h *apptest.Harness, direct, teamOrDirect, mine []string) {
	list := func(q ...string) []string { return append([]string{"pr", "list", "-R", "acme/widgets"}, q...) }
	arr := func(items []string) string { return "[" + strings.Join(items, ",") + "]" }
	h.Reply("gh", apptest.Reply{Args: list("--search", "user-review-requested:@me"), Stdout: arr(direct)})
	h.Reply("gh", apptest.Reply{Args: list("--search", "review-requested:@me"), Stdout: arr(teamOrDirect)})
	h.Reply("gh", apptest.Reply{Args: list("--author", "@me"), Stdout: arr(mine)})
}

func TestInboxSectionsAndDedup(t *testing.T) {
	h := apptest.New(t, widgets)
	a, b, c := prJSON(7, "Add widget sizes", "octocat"), prJSON(8, "Fix gadget leak", "hubot"), prJSON(9, "My own change", "me")
	inboxReplies(h, []string{a}, []string{a, b}, []string{c})

	s := h.StartInbox(120, 30)
	if f := s.Frame(); !strings.Contains(f, "Loading") {
		t.Errorf("first frame is not a loading state:\n%s", f)
	}
	s.Settle()
	f := s.Frame()
	expect(t, f, []string{"Requested from you  1", "Requested from your teams  1", "Your PRs  1",
		"#7 Add widget sizes", "@octocat", "3d", "+10 -2", "#8 Fix gadget leak", "#9 My own change"}, nil)
	if n := strings.Count(f, "#7 Add widget sizes"); n != 1 {
		t.Errorf("PR 7 appears %d times, want once (direct only):\n%s", n, f)
	}
	if i, j := strings.Index(f, "#7 "), strings.Index(f, "Requested from your teams"); i > j {
		t.Errorf("PR 7 is not under Requested from you:\n%s", f)
	}
	if n := strings.Count(f, "\n") + 1; n != 30 {
		t.Errorf("inbox frame has %d lines, want 30", n)
	}
}

func TestInboxFilterMatchesTitleAuthorAndNumber(t *testing.T) {
	h := apptest.New(t, widgets)
	inboxReplies(h, []string{prJSON(7, "Add widget sizes", "octocat"), prJSON(8, "Fix gadget leak", "hubot")}, nil, nil)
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
	expect(t, s.Frame(), []string{"#7 Add widget sizes", "Large"}, []string{"Requested from you"})

	s.Keys("l", "l", "+")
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
		if q := c.Args[len(c.Args)-1]; len(c.Args) > 2 && c.Args[1] == "graphql" && strings.Contains(q, "state") {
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

	inboxReplies(h, []string{prJSON(7, "Add widget sizes", "octocat"), prJSON(8, "Fix gadget leak", "hubot")}, nil, nil)
	in := h.StartInbox(120, 30)
	in.Settle()
	expect(t, rowOf(in.Frame(), "#7"), []string{"1/2 reviewed"}, nil)
	expect(t, rowOf(in.Frame(), "#8"), nil, []string{"reviewed"})

	in.Keys("enter", "n", "x", "q")
	expect(t, rowOf(in.Frame(), "#7"), []string{"2/2 reviewed"}, nil)
}

func rowOf(frame, s string) string {
	for _, l := range strings.Split(frame, "\n") {
		if strings.Contains(l, s) {
			return l
		}
	}
	return ""
}
