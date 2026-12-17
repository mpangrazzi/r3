package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestRichMarkup(t *testing.T) {
	in := "Adds **cache** to <good>Load</good>; <risk>nil map</risk> on **kwargs and <warn>retries</warn>"
	out := rich(in, lipgloss.NewStyle())
	if got, want := ansi.Strip(out), "Adds cache to Load; nil map on **kwargs and retries"; got != want {
		t.Errorf("rendered text = %q, want %q", got, want)
	}
	if !strings.Contains(out, "\x1b[") {
		t.Error("no styling rendered")
	}
	if got, want := plainMarkup(in), "Adds **cache** to Load; nil map on **kwargs and retries"; got != want {
		t.Errorf("plainMarkup = %q, want %q", got, want)
	}
	if s := "a <risk>dangling"; ansi.Strip(rich(s, lipgloss.NewStyle())) != s || plainMarkup(s) != s {
		t.Error("unclosed tag must stay as text")
	}
}
