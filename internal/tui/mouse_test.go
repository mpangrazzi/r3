package tui_test

import (
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/apptest"
)

func dragMouse(s *apptest.Screen, x0, y0, x1, y1 int) {
	s.Send(tea.MouseClickMsg{X: x0, Y: y0, Button: tea.MouseLeft})
	s.Send(tea.MouseMotionMsg{X: x1, Y: y1, Button: tea.MouseLeft})
	s.Send(tea.MouseReleaseMsg{X: x1, Y: y1, Button: tea.MouseNone})
}

func clickMouse(s *apptest.Screen, x, y int) {
	s.Send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	s.Send(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
}

func findText(t *testing.T, frame, needle string) (col, row int) {
	t.Helper()
	for r, line := range strings.Split(frame, "\n") {
		if idx := strings.Index(line, needle); idx >= 0 {
			return ansi.StringWidth(line[:idx]), r
		}
	}
	t.Fatalf("could not find %q in frame:\n%s", needle, frame)
	return 0, 0
}

func leftPanelWidth(t *testing.T, frame string) int {
	t.Helper()
	for _, line := range strings.Split(frame, "\n") {
		if idx := strings.Index(line, "╮╭"); idx >= 0 {
			return ansi.StringWidth(line[:idx]) + 1
		}
	}
	t.Fatalf("no split panel seam found in frame:\n%s", frame)
	return 0
}

func TestMouseResizeSplitPanels(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 100, 30)
	fr := s.Frame()
	checkSize(t, "initial", fr, 100, 30)

	initialW := leftPanelWidth(t, fr)
	if initialW != 36 {
		t.Fatalf("default leftW = %d, want 36", initialW)
	}

	_, seamY := findText(t, fr, "╮╭")
	dragMouse(s, initialW, seamY+2, 54, seamY+2)
	fr = s.Frame()
	checkSize(t, "widened", fr, 100, 30)
	if got := leftPanelWidth(t, fr); got != 54 {
		t.Errorf("widened leftW = %d, want 54", got)
	}

	dragMouse(s, 53, seamY+2, 4, seamY+2)
	fr = s.Frame()
	checkSize(t, "clamped-min", fr, 100, 30)
	if got := leftPanelWidth(t, fr); got != 18 {
		t.Errorf("min-clamped leftW = %d, want 18", got)
	}

	dragMouse(s, 18, seamY+2, 98, seamY+2)
	fr = s.Frame()
	checkSize(t, "clamped-max", fr, 100, 30)
	if got := leftPanelWidth(t, fr); got != 76 {
		t.Errorf("max-clamped leftW = %d, want 76", got)
	}

	s.Send(tea.MouseClickMsg{X: 76, Y: seamY + 2, Button: tea.MouseLeft})
	s.Send(tea.MouseReleaseMsg{X: 44, Y: seamY + 2, Button: tea.MouseNone})
	fr = s.Frame()
	checkSize(t, "fast-drag-no-motion", fr, 100, 30)
	if got := leftPanelWidth(t, fr); got != 44 {
		t.Errorf("fast drag leftW = %d, want 44", got)
	}
}

func TestMouseResizeInsightsDrawer(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 100, 30)
	s.Keys(" ")
	fr := s.Frame()
	checkSize(t, "drawer-initial", fr, 100, 30)

	_, drawerTop := findText(t, fr, "╭─ Insights ")
	if got := 29 - drawerTop; got != 10 {
		t.Fatalf("default drawerH = %d, want 10 (top=%d)", got, drawerTop)
	}

	dragMouse(s, 20, drawerTop, 20, drawerTop-5)
	fr = s.Frame()
	checkSize(t, "drawer-taller", fr, 100, 30)
	_, newTop := findText(t, fr, "╭─ Insights ")
	if got := 29 - newTop; got != 15 {
		t.Errorf("resized drawerH = %d, want 15", got)
	}

	dragMouse(s, 20, newTop, 20, 29)
	fr = s.Frame()
	checkSize(t, "drawer-min", fr, 100, 30)
	_, minTop := findText(t, fr, "╭─ Insights ")
	if got := 29 - minTop; got != 4 {
		t.Errorf("min drawerH = %d, want 4", got)
	}
}

func TestPerPaneSelectionAndCopyOnSelection(t *testing.T) {
	h := apptest.New(t, widgets)
	if runtime.GOOS == "darwin" {
		h.Fake("pbcopy")
	}
	s := h.Open("7", 100, 30)
	s.Keys("j", "l")
	fr := s.Frame()
	checkSize(t, "code-initial", fr, 100, 30)

	want := "func Large() int {"
	x, y := findText(t, fr, want)
	dragMouse(s, x, y, x+len(want)-1, y)

	frSel := s.Frame()
	checkSize(t, "code-selected", frSel, 100, 30)
	if got := s.Clipboard(); got != want {
		t.Errorf("OSC 52 clipboard = %q, want %q", got, want)
	}
	expect(t, frSel, []string{"Copied 18 chars"}, nil)
	if runtime.GOOS == "darwin" {
		calls := h.Calls("pbcopy")
		if len(calls) == 0 || calls[len(calls)-1].Stdin != want {
			t.Errorf("pbcopy calls = %+v, want stdin %q", calls, want)
		}
	}

	dragMouse(s, x+3, y, 2, y)
	if got := s.Clipboard(); strings.Contains(got, "│") || strings.Contains(got, "widget") {
		t.Errorf("selection leaked across pane boundary: %q", got)
	}
	if !strings.HasSuffix(s.Clipboard(), "func") {
		t.Errorf("right-pane clamped copy = %q, want suffix %q", s.Clipboard(), "func")
	}

	lx, ly := findText(t, s.Frame(), "▾ widget")
	dragMouse(s, lx, ly, 80, ly)
	if got := s.Clipboard(); !strings.Contains(got, "widget") || strings.Contains(got, "│") || strings.Contains(got, "func") {
		t.Errorf("left-pane clamped copy = %q, want only left-pane text", got)
	}

	fr = s.Frame()
	x1, y1 := findText(t, fr, "func Large() int {")
	x2, y2 := findText(t, fr, "return 99")
	dragMouse(s, x2+len("return 99")-1, y2, x1, y1)
	got := s.Clipboard()
	if !strings.Contains(got, "\n") || !strings.HasPrefix(got, "func Large() int {") || !strings.HasSuffix(got, "return 99") {
		t.Errorf("multi-line backward copy = %q", got)
	}
	for _, line := range strings.Split(got, "\n") {
		if strings.HasSuffix(line, " ") {
			t.Errorf("copied line has trailing padding spaces: %q", line)
		}
	}
	expect(t, s.Frame(), []string{"Copied 2 lines"}, nil)

	styledWithSel := s.Styled()
	s.Keys("j")
	checkSize(t, "after-key", s.Frame(), 100, 30)
	if s.Styled() == styledWithSel {
		t.Errorf("expected keypress to clear selection")
	}
}

func TestClickWithoutDragStillNavigates(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.OpenMap("7", 100, 30)
	fr := s.Frame()
	x, y := findText(t, fr, "1. widget")
	clickMouse(s, x, y)
	expect(t, s.Frame(), []string{"Code Areas"}, nil)
	if s.Clipboard() != "" {
		t.Errorf("plain click should not copy to clipboard, got %q", s.Clipboard())
	}

	cx, cy := findText(t, s.Frame(), "Large")
	clickMouse(s, cx, cy)
	expect(t, s.Frame(), []string{"func Large() int {"}, nil)
	if s.Clipboard() != "" {
		t.Errorf("plain tree click should not copy to clipboard, got %q", s.Clipboard())
	}
}

func TestSelectionInDrawerAndWideUnicodePreservesWidth(t *testing.T) {
	pr := widgets
	pr.Head = map[string]string{
		"widget/size.go": "package widget\n\nfunc Large() int {\n\t// 日本語コメント 🚀 wide\n\treturn 100\n}\n",
	}
	h := apptest.New(t, pr)
	s := h.Open("7", 100, 30)
	s.Keys("j", "l")
	fr := s.Frame()
	checkSize(t, "unicode-initial", fr, 100, 30)

	x, y := findText(t, fr, "日本語")
	for dx := range 6 {
		dragMouse(s, x+dx, y, x+dx+4, y)
		checkSize(t, "unicode-select", s.Frame(), 100, 30)
	}

	s.Keys(" ")
	fr = s.Frame()
	dx, dy := findText(t, fr, "No Findings yet.")
	dragMouse(s, dx, dy, dx+len("No Findings yet.")-1, dy)
	checkSize(t, "drawer-select", s.Frame(), 100, 30)
	if got := s.Clipboard(); got != "No Findings yet." {
		t.Errorf("drawer copy = %q, want %q", got, "No Findings yet.")
	}
}

func TestSelectionInInboxCopiesPanelText(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.StartInbox(100, 30)
	s.Keys("tab")
	s.Settle()
	fr := s.Frame()
	checkSize(t, "inbox-commits", fr, 100, 30)

	want := "base  Fixture"
	x, y := findText(t, fr, want)
	dragMouse(s, x, y, x+len(want)-1, y)
	checkSize(t, "inbox-selected", s.Frame(), 100, 30)
	if got := s.Clipboard(); got != want {
		t.Errorf("inbox copy = %q, want %q", got, want)
	}
	expect(t, s.Frame(), []string{"Copied 13 chars"}, nil)
}
