package analysis

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Visible is text as r3 shows it: nothing in it is hidden, moves the cursor or
// changes the order it is read in, so what the Reviewer sees is what the file
// holds. A tab is four spaces and every other rune keeps one place: a control
// character is its picture (␛), an invisible or bidirectional one is ␦. The
// joiners and marks real text needs (ZWJ, ZWNJ, LRM, RLM) stay outside ASCII
// words, as does \n.
// The \r of a CRLF line is dropped, unless words, spans of text, say that it
// changed. The returned spans are words moved to match. It is for display
// only: IDs and Suggestions keep Line.Text.
func Visible(text string, words []Span) (string, []Span) {
	if plain(text) {
		return text, words
	}
	crChanged := len(words) > 0 && words[len(words)-1].End == len(text)
	var b strings.Builder
	b.Grow(len(text) + 16)
	at := make([]int, len(text)+1) // where each byte of text went
	prev := rune(0)
	for i, r := range text {
		was := prev
		prev = r
		at[i] = b.Len()
		switch {
		case r == '\t':
			b.WriteString("    ")
		case r == '\r' && (i+1 == len(text) && !crChanged || strings.HasPrefix(text[i+1:], "\n")):
		case r < ' ' && r != '\n':
			b.WriteRune('␀' + r)
		case r == 0x7f:
			b.WriteRune('␡')
		case r != '\n' && hidden(was, r):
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

// plain reports whether Visible has nothing to replace in text.
func plain(text string) bool {
	prev := rune(0)
	for _, r := range text {
		if hidden(prev, r) {
			return false
		}
		prev = r
	}
	return utf8.ValidString(text)
}

// hides reports whether line holds a character that would not show, but for
// those plain files are full of: tabs, form feeds, a CRLF ending, a BOM first.
func hides(line string) bool {
	prev := rune(0)
	for i, r := range strings.TrimSuffix(line, "\r") {
		if r != '\t' && r != '\f' && !(r == 0xfeff && i == 0) && hidden(prev, r) {
			return true
		}
		prev = r
	}
	return false
}

// hidden reports whether Visible replaces r, which follows prev.
func hidden(prev, r rune) bool {
	switch {
	case ' ' <= r && r < 0x7f:
		return false
	case 0x200c <= r && r <= 0x200f: // joiners and marks: no use inside an ASCII word
		return prev == '_' || prev < 0x80 && identKind(byte(prev)) != notIdent
	case r == 0xfe0e || r == 0xfe0f: // emoji's two: no use after a letter (ℹ is one)
		return unicode.IsLetter(prev) && prev != 'ℹ'
	case r < ' ', 0x7f <= r && r <= 0x9f, // controls
		r == 0xad, r == 0x34f, r == 0x61c, r == 0x200b, r == 0xfeff, // soft hyphen, grapheme joiner, Arabic mark, zero-width space, BOM
		r == 0x17b4, r == 0x17b5, 0x180b <= r && r <= 0x180f, // Khmer and Mongolian ones
		0x2028 <= r && r <= 0x202e, 0x2060 <= r && r <= 0x206f, // line separators, bidi, invisible operators
		r == 0x115f, r == 0x1160, r == 0x3164, r == 0xffa0, // Hangul fillers: blank, yet valid in identifiers
		0xfe00 <= r && r <= 0xfe0d, 0xfff9 <= r && r <= 0xfffb, // variation selectors, but for emoji's two
		0xe0000 <= r && r <= 0xe0fff: // tags and more selectors, which can carry a whole hidden text
		return true
	}
	return false
}
