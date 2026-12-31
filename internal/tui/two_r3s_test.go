package tui_test

import (
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/apptest"
)

// comment writes a Draft Comment on the line at the cursor.
func comment(s *apptest.Screen, text string) {
	s.Keys("c")
	typeText(s, text)
	s.Keys("enter")
}

func TestTwoR3sOnOnePRKeepEachOthersDraftComments(t *testing.T) {
	h := apptest.New(t, widgets)
	canSubmit(h)
	a, b := inSizeGo(h), inSizeGo(h)
	comment(a, "from a")
	comment(b, "from b")
	b.Keys("P")
	expect(t, b.Frame(), []string{"2 Draft Comments", "from a", "from b"}, nil)

	// b deletes a's comment. a hears of it on Y: what its first press
	// announced is not what a second one would send, so it asks again.
	a.Keys("Y")
	expect(t, a.Frame(), []string{"with 2 Draft Comments"}, nil)
	b.Keys("j", "x", "x")
	b.Keys("esc")
	a.Keys("Y")
	expect(t, a.Frame(), []string{"Y again approves #7 with 1 Draft Comment"}, []string{"from a"})
	if n := len(reviewCalls(h)); n != 0 {
		t.Fatalf("submitted what the Reviewer had not seen: %d calls", n)
	}
	a.Keys("Y")
	expect(t, a.Frame(), []string{"Approved #7"}, nil)

	// b still shows its comment, but must not post it a second time.
	b.Keys("Y", "Y", "Y")
	var posted int
	for _, c := range reviewCalls(h) {
		posted += strings.Count(c.Stdin, "from b")
	}
	if posted != 1 {
		t.Errorf("posted %d times: %+v", posted, reviewCalls(h))
	}
}

func TestAnotherR3sCommentIsReadBeforeItIsSubmitted(t *testing.T) {
	h := apptest.New(t, widgets)
	canSubmit(h)
	a, b := inSizeGo(h), inSizeGo(h)
	comment(a, "from a")
	a.Keys("P", "s", "c")
	typeText(a, "Summed up")
	comment(b, "from b")
	a.Keys("enter")
	expect(t, a.Frame(), []string{"Another r3 changed this pending Review", "from b", "Summed up"}, nil)
	if n := len(reviewCalls(h)); n != 0 {
		t.Fatalf("submitted anyway: %d calls", n)
	}
	a.Keys("s", "c", "enter")
	expect(t, a.Frame(), []string{"Review submitted."}, []string{"✎ draft"})
	if d, err := app.LoadDraft(draftFile(h)); err != nil || len(d.Comments) != 0 || d.Summary != "" {
		t.Errorf("left on disk: %+v, %v", d, err)
	}
}

func TestTwoR3sOnOnePRKeepEachOthersMarks(t *testing.T) {
	h := apptest.New(t, fourFuncs)
	a, b := h.Open("7", 100, 30), h.Open("7", 100, 30)
	a.Keys("n", "x")
	b.Keys("n", "n", "x")
	expect(t, b.Frame(), []string{"2/4 reviewed"}, nil)
	b.Keys("x") // un-marks its own
	expect(t, b.Frame(), []string{"1/4 reviewed"}, nil)
	a.Keys("n", "n", "x")
	expect(t, a.Frame(), []string{"2/4 reviewed"}, nil)
	expect(t, h.Open("7", 100, 30).Frame(), []string{"2/4 reviewed"}, nil)
}
