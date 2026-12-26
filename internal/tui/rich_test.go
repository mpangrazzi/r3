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
	for _, s := range []string{
		"a <risk>dangling",                // unclosed tag
		"<good>mismatched</risk>",         // tags must pair
		"f(**kwargs) calls g(**opts) too", // code, not bold
	} {
		if got := ansi.Strip(rich(s, lipgloss.NewStyle())); got != s {
			t.Errorf("rich(%q) = %q, want it unchanged", s, got)
		}
		if got := plainMarkup(s); got != s {
			t.Errorf("plainMarkup(%q) = %q, want it unchanged", s, got)
		}
	}
	if got := ansi.Strip(rich("see (**note**) and <warn>**x**</warn>", lipgloss.NewStyle())); got != "see (note) and x" {
		t.Errorf("nested and parenthesised bold = %q", got)
	}
	if got := ansi.Strip(rich("led by **(*Server).Handler** and **(*Highlighter).HighlightLine**", lipgloss.NewStyle())); got != "led by (*Server).Handler and (*Highlighter).HighlightLine" {
		t.Errorf("pointer receiver bold = %q", got)
	}
}
