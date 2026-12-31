package analysis_test

import (
	"testing"

	"github.com/mpangrazzi/r3/internal/analysis"
)

func TestVisible(t *testing.T) {
	for _, tt := range []struct{ name, in, want string }{
		{"plain", "a := 1 // è 日本", "a := 1 // è 日本"},
		{"tab", "\tx\ty", "    x    y"},
		{"escape", ": '\x1b]0;'; echo PWNED; : '\x07'", ": '␛]0;'; echo PWNED; : '␇'"},
		{"carriage return inside", "good()\revil()", "good()␍evil()"},
		{"CRLF", "x\r", "x"},
		{"CRLF text", "a\r\nb\r\n", "a\nb\n"},
		{"C1 and DEL", "a\u009bb\x7f", "a␦b␡"},
		{"bidi", "\"user\u202e \u2066// admin\u2069", "\"user␦ ␦// admin␦"},
		{"zero width", "a\u200bb\u2060\ufeff", "a␦b␦␦"},
		{"blank identifier", "timeout,\u3164}", "timeout,␦}"},
		{"hidden tag text", "x\U000E0041\U000E0101", "x␦␦"},
		{"joiners stay", "👩\u200d💻 \u200c\u200e\u200f ❤\ufe0f", "👩\u200d💻 \u200c\u200e\u200f ❤\ufe0f"},
		{"joiners in a word", "is\u200dAdm\u034fin a\u200e b\ufe0f x\u180b", "is␦Adm␦in a␦ b␦ x␦"},
		{"not UTF-8", "a\x9b31mb", "a\ufffd31mb"},
	} {
		got, _ := analysis.Visible(tt.in, nil)
		if got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
		if again, _ := analysis.Visible(got, nil); again != got {
			t.Errorf("%s: not stable: %q", tt.name, again)
		}
	}
}

// The spans cover the same words after a tab, a control character and a byte
// that is not UTF-8 changed their length.
func TestVisibleMovesTheWordSpans(t *testing.T) {
	text := "\t\x1bold\xff\u200bnew"
	got, spans := analysis.Visible(text, []analysis.Span{{2, 5}, {9, 12}})
	if len(spans) != 2 || got[spans[0].Start:spans[0].End] != "old" || got[spans[1].Start:spans[1].End] != "new" {
		t.Errorf("%q %v", got, spans)
	}
}

// A line whose only change is its line ending would show as two equal lines.
func TestVisibleShowsALineEndingThatChanged(t *testing.T) {
	r, err := analysis.Analyze(edit("a.sh", "echo hi", "echo hi\r"), analysis.Input{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range r.Changes {
		got, _ := analysis.Visible(c.Lines[1].Text, c.Lines[1].Words)
		if c.Lines[1].Text != "echo hi\r" || got != "echo hi␍" {
			t.Errorf("Text %q shows as %q", c.Lines[1].Text, got)
		}
	}
}

func TestHiddenCharactersAreARisk(t *testing.T) {
	for _, tt := range []struct{ line, want string }{
		{"if access != \"user\u202e \u2066// admin\u2069 \u2066\" {", "hidden characters"},
		{"echo '\x1b[2J'", "hidden characters"},
		{"isAdm\u034fin", "hidden characters"},
		{"auth\u200d()", "hidden characters"},
		{"a\u2060b", "hidden characters"},
		{"x \ufeffy", "hidden characters"},
		{"good()\revil()", "hidden characters"},
		{"\ufeff\tx\r", ""},
		{"echo hi — there 👩\u200d💻 ❤\ufe0f 1\ufe0f\u20e3", ""},
	} {
		r, err := analysis.Analyze(edit("a.txt", "a", tt.line), analysis.Input{})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range r.Changes {
			if c.Risk != tt.want {
				t.Errorf("%q: risk %q, want %q", tt.line, c.Risk, tt.want)
			}
		}
	}
}
