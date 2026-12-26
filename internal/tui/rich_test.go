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
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"**a*b**", "a*b"},
		{"**2*n**", "2*n"},
		{"**a*)**, (**(*S)**)", "a*), ((*S))"},
		{"**a****b**", "ab"},
		{"***foo***", "*foo*"},
		{"*****", "*****"},
		{"**x**", "x"},
		{"**a **", "**a **"},
		{"** a**", "** a**"},
	} {
		got := ansi.Strip(rich(tc.in, lipgloss.NewStyle()))
		if got != tc.want {
			t.Errorf("rich(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"**a*b**", "**a*b**"},
		{"**2*n**", "**2*n**"},
		{"**a*)**, (**(*S)**)", "**a*)**, (**(*S)**)"},
		{"**a****b**", "**a****b**"},
		{"***foo***", "***foo***"},
		{"*****", "*****"},
		{"**x**", "**x**"},
		{"**a **", "**a **"},
		{"** a**", "** a**"},
	} {
		if got := plainMarkup(tc.in); got != tc.want {
			t.Errorf("plainMarkup(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := rich("***foo***", lipgloss.NewStyle()); got != "*"+lipgloss.NewStyle().Bold(true).Render("foo")+"*" {
		t.Errorf("expected ***foo*** to bold only foo, got %q", got)
	}
	if got := rich("*****", lipgloss.NewStyle()); strings.Contains(got, "\x1b[1m") {
		t.Errorf("expected ***** to have no bold styling, got %q", got)
	}
}
