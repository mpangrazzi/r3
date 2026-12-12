package tui_test

import (
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

func TestThemeRowTruncatesTheTitleNotTheCounts(t *testing.T) {
	h := apptest.New(t, sizes)
	ids := changeIDs(t, h)
	long := "A very long Theme title that cannot possibly fit in the tree pane at all"
	h.Reply("claude", overviewReply("g", theme(long, "w", ids["Small"], ids["Large"]), theme("Serving", "w", ids["Serve"])))
	s := h.Open("7", 120, 30)
	s.Keys("l", "x") // first Change of the first Theme: reviewed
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
