package tui

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
)

// Off-screen lines take their row count from wrappedRowCount and visible ones
// from the wrapped text: if the two differ, scrolling jumps.
func TestWrappedRowCountMatchesTheRenderedRows(t *testing.T) {
	pieces := []string{"a", "func ", "x := 1 ", "\"s\"", "\t", "\x1b[31m", "\x1b]0;", "\x07", "\r", "\u202e", "\u200b", "\ufeff", "\u3164",
		"日本", "è", "e\u0301", "👩\u200d💻", "❤\ufe0f", "\x9b", "\xff", "\x7f", "// ", "'", "  ", "\u200f"}
	m := &Model{hl: map[string]string{}}
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		var b strings.Builder
		for range rnd.IntN(40) {
			b.WriteString(pieces[rnd.IntN(len(pieces))])
		}
		l := analysis.Line{Kind: '+', Text: b.String()}
		if n := len(l.Text); n > 0 && rnd.IntN(2) == 0 {
			l.Words = []analysis.Span{{Start: 0, End: n}}
		}
		w := 16 + rnd.IntN(30)
		for _, file := range []string{"a.go", "a.txt"} {
			rows := wrapCodeLine(m.highlightLine(file, l), w)
			if got := wrappedRowCount(l, w); got != len(rows) {
				t.Fatalf("%s: %q at %d cells: counted %d rows, rendered %d: %q", file, l.Text, w, got, len(rows), rows)
			}
			if s := ansi.Strip(strings.Join(rows, "")); strings.ContainsAny(s, "\x1b\r\x07\u202e\u200b") {
				t.Fatalf("%q renders hidden characters: %q", l.Text, s)
			}
		}
	}
}
