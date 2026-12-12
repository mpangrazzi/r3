package tui_test

import (
	"os"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

func draftJSON(t *testing.T, path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCommentGoesOnTheCursorLineNotTheTopRow(t *testing.T) {
	h := apptest.New(t, widgets)
	s := inSizeGo(h)
	s.Keys("j", "j", "j", "j", "j") // 5 lines down: new line 8, "return 99"
	expect(t, s.Frame(), []string{"▶"}, nil)
	s.Keys("c")
	typeText(s, "why")
	s.Keys("enter")
	if b := draftJSON(t, draftFile(h)); !strings.Contains(b, `"line": 8`) || strings.Contains(b, `"start"`) {
		t.Errorf("want one comment on line 8, got %s", b)
	}
}

func TestRangeStartsAndEndsAtTheCursor(t *testing.T) {
	h := apptest.New(t, widgets)
	s := inSizeGo(h)
	s.Keys("j", "j", "j", "v", "j", "j", "c") // lines 6..8
	typeText(s, "r")
	s.Keys("enter")
	if b := draftJSON(t, draftFile(h)); !strings.Contains(b, `"start": 6`) || !strings.Contains(b, `"line": 8`) {
		t.Errorf("want range 6..8, got %s", b)
	}
}

func TestReplyTargetsTheThreadUnderTheCursorAndMarksIt(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", threads(node("T1", "widget/size.go", "RIGHT", 8, false, false, "why 99?")))
	s := inSizeGo(h)
	s.Keys("j", "j", "j", "j", "j")
	expect(t, s.Frame(), nil, []string{"▎"}) // on the line, not in the thread
	s.Keys("r")
	expect(t, s.Frame(), nil, []string{"↳"})
	s.Keys("j", "j") // into the thread block
	expect(t, s.Frame(), []string{"▎", "r reply"}, nil)
	s.Keys("r")
	expect(t, s.Frame(), []string{"↳"}, nil)
}

func TestCursorSurvivesLeavingTheCodeAndAThreadRefetch(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", threads(node("T1", "widget/size.go", "RIGHT", 8, false, false, "why 99?", "second")))
	s := inSizeGo(h)
	s.Keys("j", "j", "j", "j", "j", "j", "j", "h", "l") // into the thread, out and back in
	h.Reply("gh", threads(node("T1", "widget/size.go", "RIGHT", 8, true, false, "why 99?", "second")))
	s.Keys("R") // resolve: the block collapses to one row on refetch
	expect(t, s.Frame(), []string{"▸ resolved"}, nil)
	s.Keys("c")
	typeText(s, "x")
	s.Keys("enter")
	if b := draftJSON(t, draftFile(h)); !strings.Contains(b, `"line": 8`) {
		t.Errorf("cursor moved off line 8: %s", b)
	}
}
