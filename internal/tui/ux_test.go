package tui_test

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/apptest"
	"github.com/mpangrazzi/r3/internal/tui"
)

func TestLongDiffLineWrapsWithoutTruncationAndHasDiffTint(t *testing.T) {
	longLine := "\treturn fmt.Sprintf(\"very long diagnostic message with tailTokenEnd999: %d\", value)"
	pr := widgets
	pr.Head = map[string]string{
		"widget/size.go": "package widget\n\nfunc Small() int {\n" + longLine + "\n}\n",
	}
	h := apptest.New(t, pr)
	s := h.Open("7", 100, 30)
	s.Keys("j", "l")
	fr := s.Frame()
	checkSize(t, "wrapped-diff", fr, 100, 30)
	expect(t, fr, []string{"very long diagnostic", "tailTokenEnd999", "┆"}, nil)

	styled := s.Styled()
	if !strings.Contains(styled, "\x1b[48;2;22;58;36m") || !strings.Contains(styled, "\x1b[48;2;68;24;30m") {
		t.Errorf("expected full-line added and removed diff background tints in styled output")
	}
}

func TestZoomTogglesFullWidthDiffPane(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 100, 30)
	s.Keys("l", "l")
	expect(t, s.Frame(), []string{"▾ widget", "▌+ func Large() int {"}, nil)
	s.Keys("z")
	fr := s.Frame()
	checkSize(t, "zoomed", fr, 100, 30)
	expect(t, fr, []string{"▌+ func Large() int {"}, []string{"▾ widget"})
	s.Keys("z")
	expect(t, s.Frame(), []string{"▾ widget", "▌+ func Large() int {"}, nil)
}

func TestLongGoalWrapsWithoutTruncation(t *testing.T) {
	pr := widgets
	pr.Title = "Refactor the widget sizing pipeline so that every single caller handles overflow cleanly and preserves tailGoalMarker42"
	h := apptest.New(t, pr)
	s := h.Open("7", 100, 30)
	fr := s.Frame()
	checkSize(t, "wrapped-goal", fr, 100, 30)
	expect(t, fr, []string{"GOAL", "tailGoalMarker42"}, nil)
}

func TestNewOnlyEmptyFilterDoesNotPanicAndShowsMessage(t *testing.T) {
	pr := apptest.PR{
		Number: 7,
		Title:  "Tiny PR",
		Author: "alice",
		Base:   map[string]string{"a.go": "package a\n\nfunc One() int { return 1 }\n"},
		Head:   map[string]string{"a.go": "package a\n\nfunc One() int { return 2 }\n"},
	}
	h := apptest.New(t, pr)
	s := h.Open("7", 100, 30)
	s.Keys("j", "x", "u")
	s.Keys("j", "k")
	fr := s.Frame()
	checkSize(t, "empty-new-only", fr, 100, 30)
	expect(t, fr, []string{"All changes reviewed", "press u to", "show all"}, nil)
}

func TestLongInputPansHorizontallyKeepingCursorVisible(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 100, 30)
	s.Keys("l", "l", "c")
	longComment := strings.Repeat("word ", 25) + "TAILEND"
	for _, r := range longComment {
		s.Keys(string(r))
	}
	fr := s.Frame()
	checkSize(t, "panned-input", fr, 100, 30)
	expect(t, fr, []string{"TAILEND▏"}, nil)
}

func TestDesignSystemConsistencyColorThemesAndPurposeHero(t *testing.T) {
	h := apptest.New(t, widgets)
	// Inbox uses the unified Design System panel and shows a loading spinner before settling.
	in := h.StartInbox(120, 30)
	checkSize(t, "inbox-loading", in.Frame(), 120, 30)
	expect(t, in.Frame(), []string{"Pull Requests", "⠋ Loading"}, nil)

	// The Map shows the Goal card.
	s := h.OpenMap("7", 120, 32)
	fr := s.Frame()
	checkSize(t, "purpose-hero", fr, 120, 32)
	expect(t, fr, []string{"GOAL", "Add widget sizes"}, nil)

	// The Diff's tree is titled with the glossary term, and T cycles the color palette.
	s.Keys("tab")
	expect(t, s.Frame(), []string{"Code Areas"}, []string{"Themes"})
	s.Keys("T")
	fr2 := s.Frame()
	checkSize(t, "theme-switched", fr2, 120, 32)
	expect(t, fr2, []string{"Colors: Tokyo Night"}, nil)
}

func TestCommandPaletteEmptyMatchesDoesNotPanic(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 100, 30)
	s.Keys(":")
	for _, r := range "zzzznohit" {
		s.Keys(string(r))
	}
	s.Keys("down", "enter")
	checkSize(t, "palette-empty", s.Frame(), 100, 30)
}

func TestGoalHeroHasComfortableMargins(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.OpenMap("7", 120, 32)
	fr := s.Frame()
	checkSize(t, "map-hero-margins", fr, 120, 32)
	// Map Hero has a 2-space left margin before the ┃ rail and a breathing spacer line above PR Map.
	expect(t, fr, []string{"  ┃   GOAL ", "  ┃   Add widget sizes"}, nil)

	s.Keys("tab")
	frDiff := s.Frame()
	checkSize(t, "diff-hero-margins", frDiff, 120, 32)
	expect(t, frDiff, []string{"  ┃  GOAL  Add widget sizes"}, nil)
}

func TestPaletteSwitchesChangeTerminalDefaults(t *testing.T) {
	h := apptest.New(t, widgets)
	in, err := tui.OpenInbox(h.Clone, tui.Options{Theme: "textual-dark"})
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	in.Update(tea.WindowSizeMsg{Width: 100, Height: 25})
	seen := map[color.RGBA]bool{}
	for range 5 {
		v := in.View()
		if v.BackgroundColor == nil || v.ForegroundColor == nil {
			t.Fatal("terminal colors missing")
		}
		bg := color.RGBAModel.Convert(v.BackgroundColor).(color.RGBA)
		seen[bg] = true
		in.Update(tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
	}
	if len(seen) != 5 || !seen[color.RGBA{255, 255, 255, 255}] {
		t.Errorf("expected five backgrounds including GitHub Light, got %v", seen)
	}
}
