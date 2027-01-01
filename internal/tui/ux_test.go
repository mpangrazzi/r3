package tui_test

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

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
	for range 7 {
		v := in.View()
		if v.BackgroundColor == nil || v.ForegroundColor == nil {
			t.Fatal("terminal colors missing")
		}
		bg := color.RGBAModel.Convert(v.BackgroundColor).(color.RGBA)
		seen[bg] = true
		in.Update(tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
	}
	if len(seen) != 7 || !seen[color.RGBA{255, 255, 255, 255}] {
		t.Errorf("expected seven backgrounds including GitHub Light, got %v", seen)
	}
}

func TestYApprovalPromptNotMaskedByStaleReviewError(t *testing.T) {
	pr := widgets
	pr.Base = map[string]string{"widget/size.go": "package widget\n\nfunc Old() int { return 1 }\n"}
	pr.Head = map[string]string{"widget/size.go": "package widget\n\nfunc New() int { return 2 }\n"}
	h := apptest.New(t, pr)
	s := h.Open("7", 100, 30)
	s.Keys("j", "l", "S")
	expect(t, s.Frame(), []string{"RIGHT"}, nil)
	s.Keys("Y")
	expect(t, s.Frame(), []string{"Y again approves #7"}, []string{"RIGHT"})
}

func TestEditAndDeliverModalsSwallowHiddenChangeKeys(t *testing.T) {
	h := apptest.New(t, widgets)
	s := onReturn99(h)
	h.Reply("claude", editReply(largeReturns("100")))
	runEdit(s, "make it 100")

	s.Keys("E")
	expect(t, s.Frame(), []string{"Edit 1"}, nil)
	s.Keys("x", "c", "S", "d", "P", "n")
	expect(t, s.Frame(), []string{"Edit 1"}, []string{"Pending review", "Save comment", "suggest replacement", "1/2 reviewed"})
	s.Keys("a")
	s.Keys("D")
	expect(t, s.Frame(), []string{"Deliver 1 accepted Edit"}, nil)
	s.Keys("x", "c", "S", "d", "s", "n")
	expect(t, s.Frame(), []string{"Deliver 1 accepted Edit"}, []string{"Save comment", "suggest replacement", "1/2 reviewed"})
	s.Keys("?")
	expect(t, s.Frame(), []string{"Keys"}, nil)
	s.Keys("esc", "q")
	expect(t, s.Frame(), []string{"return 99"}, []string{"Deliver 1 accepted Edit"})
}

func TestSummaryEscPreservesDraftSummary(t *testing.T) {
	h := apptest.New(t, widgets)
	s := inSizeGo(h)
	s.Keys("P", "s", "r")
	typeText(s, "needs tests")
	s.Keys("esc", "r")
	expect(t, s.Frame(), []string{"needs tests"}, nil)
}

func TestMultiLineDraftSupportsNewlineAndPansCursor(t *testing.T) {
	h := apptest.New(t, widgets)
	s := inSizeGo(h)
	s.Keys("c")
	typeText(s, "first line")
	s.Keys("ctrl+j")
	typeText(s, strings.Repeat("abcde ", 20)+"ENDMARK")
	expect(t, s.Frame(), []string{"first line", "ENDMARK▏"}, nil)
	s.Keys("enter")
	expect(t, s.Frame(), []string{"first line", "ENDMARK"}, nil)
}

func TestNarrowKeybarKeepsHelpAndQuitAndOverlaysHideGoal(t *testing.T) {
	h := apptest.New(t, widgets)
	for _, w := range []int{80, 100} {
		s := h.Open("7", w, 24)
		bar := lastLine(s.Frame())
		if !strings.Contains(bar, "?  Help") || !strings.Contains(bar, "q  Quit") {
			t.Errorf("width %d dropped Help/Quit from keybar: %q", w, bar)
		}
		s.Keys("?")
		fr := s.Frame()
		checkSize(t, "overlay", fr, w, 24)
		if strings.Contains(fr, " GOAL ") {
			t.Errorf("width %d help overlay should hide GOAL bar:\n%s", w, fr)
		}
		if !strings.Contains(lastLine(fr), "esc  Close") {
			t.Errorf("width %d help overlay footer should show esc Close: %q", w, lastLine(fr))
		}
	}
}

func TestTreeStickyScrollDoesNotPinCursorToBottomOnUpwardMove(t *testing.T) {
	pr := apptest.PR{Number: 7, Base: map[string]string{}, Head: map[string]string{}}
	for i := range 20 {
		f := strings.Repeat("a", 1) + string(rune('a'+i)) + "/f.go"
		pr.Base[f] = "package p\nfunc F() int { return 1 }\n"
		pr.Head[f] = "package p\nfunc F() int { return 2 }\n"
	}
	h := apptest.New(t, pr)
	s := h.Open("7", 100, 16)
	for range 12 {
		s.Keys("j")
	}
	rowIndex := func(frame, needle string) int {
		for i, line := range strings.Split(frame, "\n") {
			if strings.Contains(line, needle) {
				return i
			}
		}
		return -1
	}
	before := rowIndex(s.Frame(), "▶")
	s.Keys("k")
	after := rowIndex(s.Frame(), "▶")
	if after != before-1 {
		t.Errorf("expected cursor row to move up from %d to %d inside viewport, got %d", before, before-1, after)
	}
}

func TestInboxFooterShowsNoteInsteadOfHeaderClip(t *testing.T) {
	h := apptest.New(t, widgets)
	inboxReplies(h, []string{prJSON(7, "Add widget sizes", "octocat")}, nil, nil)
	h.Options.NoLLM = true
	s := h.StartInbox(80, 24)
	s.Settle()
	s.Keys("ctrl+a")
	if !strings.Contains(lastLine(s.Frame()), "Agent Sessions are off with --no-llm") {
		t.Errorf("expected Inbox footer to display m.note, got %q", lastLine(s.Frame()))
	}
}

func TestOverlayMouseWheelScrollsHelp(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 100, 18)
	s.Keys("?")
	before := s.Frame()
	s.Send(tea.MouseWheelMsg{X: 50, Y: 10, Button: tea.MouseWheelDown})
	after := s.Frame()
	if before == after {
		t.Errorf("expected mouse wheel over help overlay to scroll")
	}
}

// The number's tile ends the row's bold, so the title needs its own. T reaches
// both paper palettes, and r3 opens with the last one chosen.
func TestPaperPaletteInTheTree(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 120, 32)
	s.Keys("h", "T", "T", "T", "T", "T")
	expect(t, s.Frame(), []string{"Colors: Paper"}, []string{"Paper Night"})
	title := func(s *apptest.Screen) string {
		for l := range strings.SplitSeq(s.Styled(), "\n") {
			if strings.Contains(ansi.Strip(l), "▶ ▸ 1 ") {
				l, _, _ = strings.Cut(l, "reviewed") // the tree's half of the row
				return l
			}
		}
		t.Fatalf("no selected Code Area:\n%s", s.Frame())
		return ""
	}
	if l := title(s); !strings.Contains(l, "\x1b[1mwidget") {
		t.Errorf("selected Code Area is not bold: %q", l)
	}
	s.Keys("T")
	expect(t, s.Frame(), []string{"Colors: Paper Night"}, nil)
	s.Close()
	s = h.Open("7", 120, 32)
	s.Keys("T") // the first palette comes after the last
	expect(t, s.Frame(), []string{"Colors: Textual Dark"}, nil)
}
