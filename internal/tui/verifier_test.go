package tui_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

func TestThemeRowTruncatesTheTitleNotTheCounts(t *testing.T) {
	h := apptest.New(t, sizes)
	ids := changeIDs(t, h)
	long := "A very long Code Area title that cannot possibly fit in the tree pane at all"
	h.Reply("claude", overviewReply("g", theme(long, "w", ids["Small"], ids["Large"]), theme("Serving", "w", ids["Serve"])))
	s := h.Open("7", 120, 30)
	s.Keys("g", "g", "l", "x") // first Change of the first Theme: reviewed
	f := s.Frame()
	expect(t, f, []string{"A very long", "…  2", "1/2 reviewed"}, []string{long})
}

func TestNoiseOverviewListsOneRowPerFile(t *testing.T) {
	h := apptest.New(t, apptest.PR{
		Number: 7,
		Base:   map[string]string{"go.sum": strings.Repeat("a\n", 40)},
		Head:   map[string]string{"go.sum": strings.Join([]string{"b", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "c"}, "\n") + "\n"},
	})
	f := h.Open("7", 120, 30).Frame()
	if n := strings.Count(f, "go.sum · lockfile"); n != 1 {
		t.Errorf("want one go.sum row, got %d:\n%s", n, f)
	}
}

func TestSideBySideShowsThreadsAndDrafts(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", threads(node("T1", "widget/size.go", "RIGHT", 8, false, false, "why 99?")))
	s := h.Open("7", 170, 40)
	s.Keys("l", "l", "c")
	typeText(s, "my draft")
	s.Keys("enter", "s")
	expect(t, s.Frame(), []string{"│", "why 99?", "✎ draft: my draft", "◆ 1"}, nil)
}

func lastLine(f string) string {
	ls := strings.Split(strings.TrimRight(f, "\n"), "\n")
	return ls[len(ls)-1]
}

func TestNewOnlyFilterShowsInHeaderAndStatus(t *testing.T) {
	h := apptest.New(t, fourFuncs)
	s := h.Open("7", 100, 30)
	s.Keys("u")
	f := s.Frame()
	if !strings.Contains(strings.SplitN(f, "\n", 2)[0], "new only") || !strings.Contains(lastLine(f), "new only") {
		t.Errorf("want new only in the header and the status line:\n%s", f)
	}
}

func TestComposingHintBeatsKeptSearchStatus(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 120, 40)
	s.Keys("/", "L", "a", "r", "g", "e", "enter", "l", "c")
	if got := lastLine(s.Frame()); !strings.Contains(got, "Save comment") || strings.Contains(got, "n/N") {
		t.Errorf("status = %q", got)
	}
}

func TestHelpListsEveryKey(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 120, 56)
	s.Keys("?")
	f := s.Frame()
	for _, row := range []string{"c ", "g ", "v ", "space ", "e ", "r/R ", "x ", "n ", "N ", "u ", "P ", "+ ", "d ", "o ", "s "} {
		if !strings.Contains(f, "│ "+row) && !strings.Contains(f, "│"+row) {
			t.Errorf("help lacks a row for %q:\n%s", row, f)
		}
	}
}

func TestBigPROverviewSaysItSawOnlyPartOfTheChanges(t *testing.T) {
	var base, head strings.Builder
	base.WriteString("package big\n")
	head.WriteString("package big\n")
	for i := range 80 {
		fmt.Fprintf(&base, "\nfunc F%d() {\n\t_ = 0\n}\n", i)
		fmt.Fprintf(&head, "\nfunc F%d() {\n", i)
		for l := range 20 {
			fmt.Fprintf(&head, "\t_ = %q // %d\n", strings.Repeat("x", 150), l)
		}
		head.WriteString("}\n")
	}
	h := apptest.New(t, apptest.PR{Number: 7, Base: map[string]string{"big/b.go": base.String()}, Head: map[string]string{"big/b.go": head.String()}})
	ids := changeIDs(t, h)
	h.Reply("claude", overviewReply("g", theme("Some", "w", ids["F0"])))
	s := h.Open("7", 200, 30)
	s.Keys("g", "g")
	f := s.Frame()
	expect(t, f, []string{"Overview saw", "Changes; the rest are grouped by directory"}, nil)
}
