package tui_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/apptest"
)

func TestTreeIsNavigableWhileSymbolsParse(t *testing.T) {
	pr := apptest.PR{Number: 7, Base: map[string]string{}, Head: map[string]string{}}
	for i := range 200 {
		f := fmt.Sprintf("pkg/f%03d.go", i)
		pr.Base[f] = fmt.Sprintf("package pkg\n\nfunc F%03d() int {\n\treturn 1\n}\n", i)
		pr.Head[f] = strings.Replace(pr.Base[f], "return 1", "return 2", 1)
	}
	h := apptest.New(t, pr)
	s, err := h.Start("7", 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	for !strings.Contains(s.Frame(), "PR Map · ") {
		if !s.Step() {
			t.Fatalf("the map never appeared:\n%s", s.Frame())
		}
	}
	s.Keys("tab")
	expect(t, s.Frame(), []string{"parsing symbols"}, []string{"F000"})

	s.Keys("j", "j")
	expect(t, s.Frame(), []string{"pkg/f001.go · modified", "parsing symbols"}, []string{"F001  pkg"})

	s.Settle()
	expect(t, s.Frame(), []string{"F000", "F001  pkg/f001.go · modified"}, []string{"parsing symbols", "f000.go:"})
}

func TestCodePaneHighlightsTheChangedWords(t *testing.T) {
	pr := widgets
	pr.Head = map[string]string{"widget/size.go": "package widget\n\nfunc Small() int {\n\treturn 2\n}\n"}
	h := apptest.New(t, pr)
	s := h.Open("7", 100, 30)
	s.Keys("j", "l")
	expect(t, s.Frame(), []string{"Small  widget/size.go · modified", "▌-     return 1", "▌+     return 2"}, nil)

	words := regexp.MustCompile(`\x1b\[48;5;\d+m((?:\x1b\[[\d;]*m|[^\x1b])*?)\x1b\[49m`).FindAllStringSubmatch(s.Styled(), -1)
	var got []string
	for _, w := range words {
		got = append(got, ansi.Strip(w[1]))
	}
	if strings.Join(got, ",") != "1,2" {
		t.Errorf("highlighted words: got %q, want the 1 and the 2", got)
	}
}

func TestHeaderPreservesOSC8HyperlinkInsideBackground(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 120, 30)
	firstLine, _, _ := strings.Cut(s.Styled(), "\n")
	if !strings.Contains(firstLine, "\x1b]8;;https://github.com/") || !strings.Contains(ansi.Strip(firstLine), "#7") {
		t.Errorf("header OSC 8 hyperlink corrupted: %q", firstLine)
	}
}
