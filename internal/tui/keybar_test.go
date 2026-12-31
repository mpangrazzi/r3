package tui_test

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mpangrazzi/r3/internal/apptest"
)

// textualDarkAccentBG is the accent colour as a background, which marks a
// main action's key in the key bar.
const textualDarkAccentBG = "48;2;131;148;255"

// hot reports whether key's keycap in the styled frame wears the accent.
func hot(styled, key string) bool {
	return regexp.MustCompile(`\x1b\[[\d;]*` + textualDarkAccentBG + `[\d;]*m ` + regexp.QuoteMeta(key) + ` `).MatchString(styled)
}

func TestTheKeyBarShowsAndHighlightsTheMainActions(t *testing.T) {
	h := apptest.New(t, sizes)
	h.Reply("claude", overviewReply("Sizes widgets for the API"))
	s := h.OpenMap("7", 200, 40)

	bar := lastLine(s.Frame())
	for _, want := range []string{"g g  Overview", "Y Y  Approve", "M M  Merge"} {
		if !strings.Contains(bar, want) {
			t.Errorf("Map key bar lacks %q: %q", want, bar)
		}
	}
	for key, want := range map[string]bool{"enter": true, "g g": true, "Y Y": true, "j/k": false, "q": false} {
		if hot(s.Styled(), key) != want {
			t.Errorf("Map: %q highlighted = %v, want %v", key, !want, want)
		}
	}

	s.Keys("g", "g")
	if bar := lastLine(s.Frame()); strings.Contains(bar, "g g") {
		t.Errorf("g g still offered with the Goal written: %q", bar)
	}

	s.Keys("tab", "l")
	for key, want := range map[string]bool{"x": true, "n": true, "l": false} {
		if hot(s.Styled(), key) != want {
			t.Errorf("Diff: %q highlighted = %v, want %v", key, !want, want)
		}
	}
	s.Keys("l", "l")
	if !hot(s.Styled(), "c") || hot(s.Styled(), "z") {
		t.Errorf("in code, c should be the highlighted key:\n%s", lastLine(s.Frame()))
	}
}

func TestOnYourOwnPRTheKeyBarOffersMergeNotApprove(t *testing.T) {
	pr := sizes
	pr.Mine = true
	s := apptest.New(t, pr).OpenMap("7", 200, 40)
	if bar := lastLine(s.Frame()); strings.Contains(bar, "Y Y") || !strings.Contains(bar, "M M  Merge") {
		t.Errorf("own PR key bar: %q", bar)
	}
}

func TestThePendingReviewAndTheInboxHighlightTheirMainAction(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 120, 40)
	s.Keys("P")
	if !hot(s.Styled(), "s") || hot(s.Styled(), "x") {
		t.Errorf("Pending Review: s Submit should be the highlighted key:\n%s", lastLine(s.Frame()))
	}

	a := prJSONAt(7, "Add widget sizes", "octocat", time.Hour)
	inboxReplies(h, []string{a}, nil, nil, a)
	in := h.StartInbox(120, 30)
	in.Settle()
	if !hot(in.Styled(), "enter") || hot(in.Styled(), "esc") {
		t.Errorf("Inbox: enter Open should be the highlighted key:\n%s", lastLine(in.Frame()))
	}
}

// A Code Area has no Reviewed mark of its own: x there says so.
func TestXIsOfferedOnAChangeOnly(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 120, 40)
	if s.Keys("h", "h"); hot(s.Styled(), "x") || !hot(s.Styled(), "n") {
		t.Errorf("on a Code Area: %q", lastLine(s.Frame()))
	}
	s.Keys("x")
	expect(t, s.Frame(), []string{"x marks one Change, not a whole Code Area", "0/2 reviewed"}, nil)
	s.Keys("n")
	if !hot(s.Styled(), "x") {
		t.Errorf("on a Change: %q", lastLine(s.Frame()))
	}
	s.Keys("x")
	expect(t, s.Frame(), []string{"1/2 reviewed"}, nil)
}

func TestHelpListsTheKeysOfTheViewFirst(t *testing.T) {
	h := apptest.New(t, widgets)
	for _, tc := range []struct {
		view  string
		keys  []string
		first string
	}{
		{"On the Map", nil, "the model writes the Overview"},
		{"On a Code Area", []string{"h", "h"}, "next unreviewed Change"},
		{"On a Change", []string{"n"}, "toggle the Reviewed mark"},
		{"In code", []string{"n", "l"}, "add or edit a Draft Comment"},
	} {
		s := h.Open("7", 120, 100)
		if tc.keys == nil {
			s = h.OpenMap("7", 120, 100)
		}
		s.Keys(append(tc.keys, "?")...)
		here, others, ok := strings.Cut(s.Frame(), "Other keys")
		if !ok || !strings.Contains(here, tc.view) || !strings.Contains(here, tc.first) || strings.Contains(others, tc.first) {
			t.Errorf("%s: %q is not among the first keys:\n%s", tc.view, tc.first, s.Frame())
		}
		if !strings.Contains(others, "cycle the color palette") {
			t.Errorf("%s: the other keys are gone:\n%s", tc.view, others)
		}
	}
}
