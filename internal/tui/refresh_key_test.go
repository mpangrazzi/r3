package tui_test

import (
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

func TestCtrlRBringsInANewHead(t *testing.T) {
	h, s := onDangerous(t)
	comment(s, "do not call this")
	s.Keys("ctrl+r")
	expect(t, s.Frame(), []string{"Up to date with GitHub", "✎ draft: do not call this"}, nil)
	h.MoveHead(calls("setup", "one", "two", "dangerous", "three", "four"))
	s.Keys("ctrl+r")
	expect(t, s.Frame(), []string{"The PR's head moved to", "setup()", "✎ draft: do not call this"}, []string{"Up to date"})
	s.Keys("Y", "Y")
	if cs := posted(t, h); len(cs) != 1 || cs[0]["line"] != 7.0 {
		t.Errorf("posted %+v", cs)
	}
}

func TestCtrlRWhileACommentIsTyped(t *testing.T) {
	for name, tt := range map[string]struct {
		head []string
		line any
		want string
	}{
		"its line moves":   {[]string{"setup", "one", "two", "dangerous", "three", "four"}, 7.0, "✎ draft: do not call this"},
		"its line changes": {[]string{"one", "two", "safer", "three", "four"}, nil, "[lost in a push]"},
	} {
		h, s := onDangerous(t)
		h.MoveHead(calls(tt.head...))
		s.Press("ctrl+r") // GitHub answers once the Reviewer is typing
		s.Keys("c")
		typeText(s, "do not call ")
		s.Settle()
		if tt.line == nil {
			expect(t, s.Frame(), []string{"P holds what you wrote"}, nil)
			s.Keys("P")
			expect(t, s.Frame(), []string{tt.want, "do not call", "was on:", "dangerous()"}, nil)
			continue
		}
		expect(t, s.Frame(), []string{"setup()", "✎ ↳ do not call"}, nil)
		s.Keys("ctrl+r") // is no key of the comment
		typeText(s, "this")
		s.Keys("enter")
		expect(t, s.Frame(), []string{tt.want}, nil)
		s.Keys("Y", "Y")
		if cs := posted(t, h); len(cs) != 1 || cs[0]["line"] != tt.line {
			t.Errorf("%s: posted %+v", name, cs)
		}
	}
}

func TestCtrlRKeepsNoCommentWithNothingInIt(t *testing.T) {
	for _, key := range []string{"c", "S"} {
		h, s := onDangerous(t)
		h.MoveHead(calls("one", "two", "safer", "three", "four"))
		s.Press("ctrl+r")
		s.Keys(key)
		s.Settle()
		expect(t, s.Frame(), []string{"The line you were writing on changed"}, []string{"P holds"})
		s.Keys("P")
		expect(t, s.Frame(), []string{"0 Draft Comments"}, nil)
	}
}

func TestCtrlRWaitsForWhatUsesThePRWorktree(t *testing.T) {
	h := apptest.New(t, widgets)
	s := onReturn99(h)
	acceptEdit(h, s, "make it 100", largeReturns("100"))
	h.MoveHead(largeReturns("7"))
	s.Keys("ctrl+r")
	expect(t, s.Frame(), []string{"Refresh once you deliver or discard the accepted Edits (D)"}, nil)
	if got := prFile(t); got != largeReturns("100")[sizeGo] {
		t.Errorf("the PR worktree changed under the Edit:\n%s", got)
	}

	s = onReturn99(apptest.New(t, widgets))
	s.Keys("e")
	typeText(s, "make it 100")
	s.Press("enter")
	s.Keys("ctrl+r")
	expect(t, s.Frame(), []string{"Refresh once the Edits have run"}, nil)

	s = onReturn99(apptest.New(t, widgets))
	s.Press("Y", "Y")
	s.Keys("ctrl+r")
	expect(t, s.Frame(), []string{"Refresh once what r3 is sending has arrived"}, nil)

	s = onReturn99(apptest.New(t, widgets))
	s.Press("1")
	s.Keys("ctrl+r")
	expect(t, s.Frame(), []string{"Refresh once the Insights have run"}, nil)
}

// The answer about the PR the Reviewer left must not change the one they went to.
func TestARefreshThatEndsOnAnotherPRChangesNothingThere(t *testing.T) {
	s := stacked(t).OpenMap("11", 120, 32)
	s.Press("ctrl+r")
	s.Keys("{")
	expect(t, s.Frame(), []string{"STACK 1/3", "#10 Part 1: Base"}, nil)
	before := s.Frame()
	s.Settle()
	if after := s.Frame(); after != before {
		t.Errorf("#11's refresh changed #10:\n%s\nwas\n%s", after, before)
	}
}
