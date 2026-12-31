package tui_test

import (
	"os"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/apptest"
)

// calls is a.go with one call a line in its only function.
func calls(names ...string) map[string]string {
	return map[string]string{"a.go": "package p\n\nfunc A() {\n\t" + strings.Join(names, "()\n\t") + "()\n}\n"}
}

// onDangerous is a PR that adds dangerous() at line 6, with the cursor there.
func onDangerous(t *testing.T) (*apptest.Harness, *apptest.Screen) {
	t.Helper()
	h := apptest.New(t, apptest.PR{Number: 7, Base: calls("one", "two", "three", "four"), Head: calls("one", "two", "dangerous", "three", "four")})
	canSubmit(h)
	s := h.Open("7", 120, 30)
	s.Keys("n", "l", "j", "j", "j")
	return h, s
}

// posted are the comments of the Reviews sent to GitHub.
func posted(t *testing.T, h *apptest.Harness) (out []map[string]any) {
	t.Helper()
	for _, c := range reviewCalls(h) {
		cs, _ := stdinJSON(t, c)["comments"].([]any)
		for _, c := range cs {
			out = append(out, c.(map[string]any))
		}
	}
	return out
}

func TestADraftCommentFollowsItsLineThroughAPush(t *testing.T) {
	h, s := onDangerous(t)
	comment(s, "do not call this")
	s.Keys("j", "j", "S") // three(), past the draft row
	s.Keys("ctrl+u")
	typeText(s, "safe()")
	s.Keys("enter", "enter")

	h.MoveHead(calls("setup", "setup2", "one", "two", "dangerous", "three", "four"))
	s = h.Open("7", 120, 30)
	s.Keys("Y")
	expect(t, s.Frame(), []string{"with 2 Draft Comments"}, []string{"lost"})
	s.Keys("Y")
	cs := posted(t, h)
	if len(cs) != 2 || cs[0]["line"] != 8.0 || cs[1]["line"] != 9.0 {
		t.Errorf("posted %+v", cs)
	}
	for _, c := range reviewCalls(h) {
		if id, ok := stdinJSON(t, c)["commit_id"]; ok && id != h.Git(h.Clone, "rev-parse", "refs/r3/pull/7/head") {
			t.Errorf("posted on commit %v", id)
		}
	}
	if r := lastRecord(t, 1); len(r.Comments) != 2 || r.Comments[0].Line != 8 || r.Comments[0].Text != nil {
		t.Errorf("recorded %+v", r.Comments)
	}
}

func TestADraftCommentWhoseLineChangedIsNotSentAsOne(t *testing.T) {
	h, s := onDangerous(t)
	comment(s, "do not call this")
	h.MoveHead(calls("one", "two", "safer", "three", "four"))
	s = h.Open("7", 120, 30)
	expect(t, s.Frame(), []string{"1 Draft Comment lost in the push: see P"}, nil)
	s.Keys("n", "l")
	expect(t, s.Frame(), []string{"safer()"}, []string{"do not call this"})
	s.Keys("Y")
	expect(t, s.Frame(), []string{"1 Draft Comment lost its line"}, []string{"Y again"})
	s.Keys("Y", "Y", "P")
	expect(t, s.Frame(), []string{"[lost in a push]", "was on:", "dangerous()", "do not call this", "To summary"}, nil)
	s.Keys("s")
	expect(t, s.Frame(), []string{"1 Draft Comment lost its line"}, []string{"Verdict"})
	if n := len(reviewCalls(h)); n != 0 {
		t.Fatalf("sent anyway: %d calls", n)
	}
	s.Keys("m")
	expect(t, s.Frame(), []string{"0 Draft Comments", "a.go:6: do not call this"}, []string{"lost"})
	s.Keys("s", "c", "enter")
	expect(t, s.Frame(), []string{"Review submitted."}, nil)
	if cs := posted(t, h); len(cs) != 0 {
		t.Errorf("posted %+v", cs)
	}
	if cs := reviewCalls(h); !strings.Contains(cs[len(cs)-1].Stdin, "a.go:6: do not call this") {
		t.Errorf("not in the summary: %+v", cs)
	}
}

// A Draft from before r3 kept the head is on the lines of the PR as last seen,
// which is what a reopen paints first.
func TestADraftFromAnOlderR3FollowsItsLineToo(t *testing.T) {
	h, s := onDangerous(t)
	comment(s, "do not call this")
	if err := os.WriteFile(draftFile(h), []byte(`{"comments":[{"path":"a.go","side":"RIGHT","line":6,"body":"do not call this"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	h.MoveHead(calls("setup", "one", "two", "dangerous", "three", "four"))
	s = h.Open("7", 120, 30)
	s.Keys("Y", "Y")
	if cs := posted(t, h); len(cs) != 1 || cs[0]["line"] != 7.0 {
		t.Errorf("posted %+v", cs)
	}
}

func TestAnAgentSessionsFindingsFollowTheirLinesThroughAPush(t *testing.T) {
	h := apptest.New(t, widgets)
	s, _ := sessionFindings(t, h)
	s.Keys("enter") // reads the Findings
	h.MoveHead(map[string]string{sizeGo: strings.Replace(widgets.Head[sizeGo], "package widget\n", "package widget\n\nvar added = 1\n", 1)})
	s = h.Open("7", 120, 40)
	s.Keys("A", "enter", "c", "S")
	d, err := app.LoadDraft(draftFile(h))
	if err != nil || len(d.Comments) != 1 || d.Comments[0].Line != 10 || !strings.Contains(strings.Join(d.Comments[0].Text, ""), "99") {
		t.Errorf("drafted %+v, %v\n%s", d, err, s.Frame())
	}
}
