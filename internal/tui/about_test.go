package tui_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

// conversation answers About's query.
func conversation(comments, reviews string, totalComments int) apptest.Reply {
	return apptest.Reply{Args: fetchArgs, Has: "comments(last:100)", Stdout: fmt.Sprintf(
		`{"data":{"repository":{"pullRequest":{"comments":{"totalCount":%d,"nodes":[%s]},"reviews":{"totalCount":3,"nodes":[%s]}}}}}`, totalComments, comments, reviews)}
}

func TestAboutShowsWhatTheDiffHasNoPlaceFor(t *testing.T) {
	pr := widgets
	pr.Body = "Makes widgets bigger.\n<!-- a template's hint -->\nSee the design for why."
	h := apptest.New(t, pr)
	ts := threads(
		node("T1", "widget/size.go", "RIGHT", 8, false, false, "in the diff"),
		node("T2", "docs/old.md", "RIGHT", 3, false, true, "this page is wrong now"),
		node("T3", "docs/ESC]0;PWNED.md", "RIGHT", 3, false, true, "a file name can hold anything"),
	)
	ts.Stdout = strings.Replace(ts.Stdout, "ESC", `\u001b`, 1)
	h.Reply("gh", ts)
	h.Reply("gh", conversation(
		`{"author":{"login":"bob"},"body":"Second, after the review.\u001b[31m","createdAt":"2026-01-03T00:00:00Z"}`,
		`{"author":{"login":"carol"},"body":"First, a summary.","state":"CHANGES_REQUESTED","submittedAt":"2026-01-02T00:00:00Z"},
		 {"author":{"login":"dave"},"body":"","state":"COMMENTED","submittedAt":"2026-01-02T00:00:00Z"},
		 {"author":null,"body":"","state":"APPROVED","submittedAt":"2026-01-04T00:00:00Z"}`, 5))
	s := h.Open("7", 120, 40)

	s.Keys(">")
	s.Keys("i")
	f := s.Frame()
	expect(t, f, []string{"About", "Makes widgets bigger.", "See the design for why.", "4 older not shown",
		"@carol requested changes", "First, a summary.", "@bob", "Second, after the review.␛[31m", "@ghost approved",
		"docs/old.md:3 · outdated", "docs/␛]0;PWNED.md:3", "this page is wrong now"},
		[]string{"template's hint", "@dave", "in the diff"})
	if strings.Index(f, "First, a summary.") > strings.Index(f, "Second, after the review.") {
		t.Errorf("the conversation is not in the order it was written:\n%s", f)
	}
	s.Keys("O") // which About names
	if !slices.ContainsFunc(h.Calls("gh"), func(c apptest.Call) bool { return slices.Contains(c.Args, "--web") }) {
		t.Error("O in About did not open the PR on GitHub")
	}
	s.Keys("i")
	expect(t, s.Frame(), nil, []string{"Makes widgets bigger.\n", "First, a summary."})
}

func TestAboutFailsAlone(t *testing.T) {
	pr := widgets
	pr.Body = "Makes widgets bigger."
	h := apptest.New(t, pr)
	h.Reply("gh", threads(node("T2", "docs/old.md", "RIGHT", 3, false, false, "wrong now")))
	h.Reply("gh", apptest.Reply{Args: fetchArgs, Has: "comments(last:100)", Code: 1, Stderr: "HTTP 502"})
	s := h.Open("7", 120, 40)
	s.Keys(">")
	expect(t, s.Frame(), []string{"no unresolved threads in the diff · 1 on files outside it: i"}, nil)
	s.Keys("i")
	expect(t, s.Frame(), []string{"Makes widgets bigger.", "Could not read it", "HTTP 502", "wrong now"}, nil)
}

func TestThreadsAreReadPageByPage(t *testing.T) {
	h := apptest.New(t, widgets)
	first := threads(node("T1", "widget/size.go", "RIGHT", 8, false, false, "on page one"))
	first.Stdout = strings.Replace(first.Stdout, `"reviewThreads":{`, `"reviewThreads":{"pageInfo":{"hasNextPage":true,"endCursor":"C1"},`, 1)
	second := threads(node("T2", "widget/size.go", "RIGHT", 8, false, false, "on page two"))
	second.Has = "after=C1"
	h.Reply("gh", first)
	h.Reply("gh", second)
	expect(t, inSizeGo(h).Frame(), []string{"on page one", "on page two"}, nil)
}
