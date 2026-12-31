package tui_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

var fetchArgs = []string{"api", "graphql", "-f", "owner=acme"}

func node(id, path, side string, line int, resolved, outdated bool, comments ...string) string {
	var cs []string
	for _, c := range comments {
		cs = append(cs, fmt.Sprintf(`{"author":{"login":"alice"},"body":%q}`, c))
	}
	return fmt.Sprintf(`{"id":%q,"path":%q,"diffSide":%q,"line":%d,"originalLine":null,"isResolved":%t,"isOutdated":%t,"comments":{"nodes":[%s]}}`,
		id, path, side, line, resolved, outdated, strings.Join(cs, ","))
}

func threads(nodes ...string) apptest.Reply {
	return apptest.Reply{Args: fetchArgs, Stdout: `{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[` + strings.Join(nodes, ",") + `]}}}}}`}
}

// inSizeGo opens the PR and enters widget/size.go's code pane.
func inSizeGo(h *apptest.Harness) *apptest.Screen {
	s := h.Open("7", 120, 40)
	s.Keys("l", "l")
	return s
}

func TestThreadsRenderUnderTheirLinesAndCountInTheTree(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", threads(
		node("T1", "widget/size.go", "LEFT", 8, false, false, "why 99?", "magic number"),
		node("T2", "widget/size.go", "RIGHT", 7, true, false, "naming nit"),
		node("T3", "widget/size.go", "RIGHT", 4, false, true, "stale thought"),
	))
	s := inSizeGo(h)
	f := s.Frame()
	expect(t, f, []string{"◆ 3", "▌+     return 99", "@alice", "why 99?", "magic number", "▸ resolved · @alice: naming nit", "(outdated)"}, nil)
	if i, j := strings.Index(f, "return 99"), strings.Index(f, "why 99?"); i > j {
		t.Errorf("thread renders above the line it is on:\n%s", f)
	}
}

func TestThreadsOffEveryChangeLineGoInElsewhere(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", threads(node("T1", "widget/size.go", "RIGHT", 1, false, false, "package name?")))
	s := inSizeGo(h)
	f := s.Frame()
	expect(t, f, []string{"elsewhere in widget/size.go", "package name?"}, nil)
	if i, j := strings.Index(f, "elsewhere"), strings.Index(f, "return 99"); i < j {
		t.Errorf("elsewhere block is above the code:\n%s", f)
	}
}

func TestReplySendsMutationAndRefetches(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", threads(node("T1", "widget/size.go", "RIGHT", 8, false, false, "why 99?")))
	s := inSizeGo(h)
	s.Keys("j", "j", "j", "j") // down to the thread
	before := len(h.Calls("gh"))

	s.Keys("r", "b", "q", " ", "o", "k")
	expect(t, s.Frame(), []string{"↳ bq ok▏"}, nil)
	h.Reply("gh", threads(node("T1", "widget/size.go", "RIGHT", 8, false, false, "why 99?", "bq ok")))
	s.Keys("enter")

	calls := h.Calls("gh")[before:]
	if len(calls) != 2 {
		t.Fatalf("want the mutation and a refetch, got %v", calls)
	}
	a := calls[0].Args
	if strings.Join(a[:6], " ") != "api graphql -f threadId=T1 -f body=bq ok" || !strings.Contains(a[7], "addPullRequestReviewThreadReply") {
		t.Errorf("unexpected reply call: %q", a)
	}
	expect(t, s.Frame(), []string{"bq ok"}, []string{"↳"})
}

func TestResolveAndUnresolveSendMutations(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", threads(node("T1", "widget/size.go", "RIGHT", 8, false, false, "why 99?")))
	s := inSizeGo(h)
	s.Keys("j", "j", "j", "j")
	before := len(h.Calls("gh"))

	h.Reply("gh", threads(node("T1", "widget/size.go", "RIGHT", 8, true, false, "why 99?")))
	s.Keys("R")
	expect(t, s.Frame(), []string{"▸ resolved"}, nil)
	s.Keys("R")

	calls := h.Calls("gh")[before:]
	if len(calls) != 4 {
		t.Fatalf("want resolve, refetch, unresolve, refetch; got %v", calls)
	}
	if a := calls[0].Args; strings.Join(a[:4], " ") != "api graphql -f threadId=T1" || !strings.Contains(a[5], "mutation Resolve(") {
		t.Errorf("unexpected resolve call: %q", a)
	}
	if a := calls[2].Args; !strings.Contains(a[5], "mutation Unresolve(") {
		t.Errorf("unexpected unresolve call: %q", a)
	}
}

func TestFailedReplyShowsErrorAndKeepsText(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", threads(node("T1", "widget/size.go", "RIGHT", 8, false, false, "why 99?")))
	s := inSizeGo(h)
	s.Keys("j", "j", "j", "j")
	h.Reply("gh", apptest.Reply{Args: []string{"api", "graphql", "-f", "threadId=T1"}, Code: 1, Stderr: "Resource not accessible"})

	s.Keys("r", "h", "i", "enter")
	expect(t, s.Frame(), []string{"Resource not accessible", "↳ hi▏"}, nil)

	h.Reply("gh", apptest.Reply{Args: []string{"api", "graphql", "-f", "threadId=T1"}, Stdout: "{}"})
	s.Keys("enter")
	expect(t, s.Frame(), nil, []string{"Resource not accessible", "↳"})
}

func TestThreadSideMatters(t *testing.T) {
	h := apptest.New(t, widgets)
	// Line 8 exists only on the head side, so a LEFT thread there matches no line.
	h.Reply("gh", threads(node("T1", "widget/size.go", "LEFT", 8, false, false, "base side")))
	expect(t, inSizeGo(h).Frame(), []string{"elsewhere in widget/size.go", "base side"}, nil)
}

func TestNextUnresolvedThreadJumpsToItAndWraps(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", threads(
		node("T1", "widget/size.go", "LEFT", 8, false, false, "why 99?"),
		node("T2", "widget/size.go", "RIGHT", 7, true, false, "naming nit"),
	))
	s := h.Open("7", 120, 40)
	s.Keys(">")
	expect(t, s.Frame(), []string{"unresolved thread 1/1", "why 99?"}, nil)
	s.Keys(">")
	expect(t, s.Frame(), []string{"unresolved thread 1/1"}, nil)
}

func TestNextUnresolvedThreadSaysSoWhenAllAreResolved(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", threads(node("T2", "widget/size.go", "RIGHT", 7, true, false, "naming nit")))
	s := h.Open("7", 120, 40)
	s.Keys(">")
	expect(t, s.Frame(), []string{"no unresolved threads"}, nil)
}

// Threads on one line, on another, and below the diff: > stops on each one, in
// order, and r answers the one it stopped on.
func TestNextThreadStopsOnEachThreadReadyToReply(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", threads(
		node("T1", "widget/size.go", "RIGHT", 8, false, false, "first"),
		node("T2", "widget/size.go", "RIGHT", 8, false, false, "second"),
		node("T3", "widget/size.go", "LEFT", 8, false, false, "below"),
	))
	s := h.Open("7", 120, 40)
	for i, id := range []string{"T1", "T2", "T3", "T1"} {
		s.Keys(">")
		expect(t, s.Frame(), []string{fmt.Sprintf("unresolved thread %d/3", i%3+1)}, nil)
		h.Reply("gh", apptest.Reply{Args: []string{"api", "graphql", "-f", "threadId=" + id}, Stdout: `{"data":{}}`})
		s.Keys("r", "e", "n", "d", "enter")
		calls := h.Calls("gh")
		if !slices.ContainsFunc(calls, func(c apptest.Call) bool {
			return slices.Contains(c.Args, "threadId="+id) && slices.Contains(c.Args, "body=end")
		}) {
			t.Errorf("no reply to %s", id)
		}
	}
	s.Keys("k", "k", "k", "k", "k", "k", "k", "k", "k", "k", "r")
	expect(t, s.Frame(), []string{"no thread here"}, nil)
}

func TestATypedReplyAsksBeforeItGoes(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", threads(node("T1", "widget/size.go", "RIGHT", 8, false, false, "first")))
	s := h.Open("7", 120, 40)
	s.Keys(">", "r")
	typeText(s, "precious")
	s.Keys("esc")
	expect(t, s.Frame(), []string{"esc again throws away what you typed", "precious"}, nil)
	s.Keys("esc")
	expect(t, s.Frame(), nil, []string{"precious"})
}
