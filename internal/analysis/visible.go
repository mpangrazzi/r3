package analysis

import (
	"strings"
	"unicode/utf8"
)

// Visible is text as r3 shows it: nothing in it is hidden, moves the cursor or
// changes the order it is read in, so what the Reviewer sees is what the file
// holds. A tab is four spaces and every other rune keeps one place: a control
// character is its picture (␛), an invisible or bidirectional one is ␦. The
// joiners and marks real text needs (ZWJ, ZWNJ, LRM, RLM) stay, as does \n.
// The \r of a CRLF line is dropped, unless words, spans of text, say that it
// changed. The returned spans are words moved to match. It is for display
// only: IDs and Suggestions keep Line.Text.
func Visible(text string, words []Span) (string, []Span) {
	i := strings.IndexFunc(text, hidden)
	if i < 0 && utf8.ValidString(text) {
		return text, words
	}
	crChanged := len(words) > 0 && words[len(words)-1].End == len(text)
	var b strings.Builder
	b.Grow(len(text) + 16)
	at := make([]int, len(text)+1) // where each byte of text went
	for i, r := range text {
		at[i] = b.Len()
		switch {
		case r == '\t':
			b.WriteString("    ")
		case r == '\r' && (i+1 == len(text) && !crChanged || strings.HasPrefix(text[i+1:], "\n")):
		case r < ' ' && r != '\n':
			b.WriteRune('␀' + r)
		case r == 0x7f:
			b.WriteRune('␡')
		case hidden(r) && r != '\n':
			b.WriteRune('␦')
		default:
			b.WriteRune(r) // a byte that is not UTF-8 is U+FFFD
		}
	}
	at[len(text)] = b.Len()
	var out []Span
	for _, w := range words {
		out = append(out, Span{at[w.Start], at[w.End]})
	}
	return b.String(), out
}

// hidden reports whether Visible replaces r.
func hidden(r rune) bool {
	switch {
	case r < ' ', 0x7f <= r && r <= 0x9f, // controls
		r == 0xad, r == 0x180e, r == 0x200b, r == 0xfeff, // soft hyphen, zero-width spaces, BOM
		0x2028 <= r && r <= 0x202e, 0x2060 <= r && r <= 0x206f, // line separators, bidi, invisible operators
		r == 0x115f, r == 0x1160, r == 0x3164, r == 0xffa0, // Hangul fillers: blank, yet valid in identifiers
		0xfe00 <= r && r <= 0xfe0d, 0xfff9 <= r && r <= 0xfffb, // variation selectors, but for emoji's two
		0xe0000 <= r && r <= 0xe0fff: // tags and more selectors, which can carry a whole hidden text
		return true
	}
	return false
}
