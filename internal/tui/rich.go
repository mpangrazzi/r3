package tui

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
)

// richMark matches the highlight markup the Overview and Insight prompts ask
// for (agent.HighlightRules): <good>, <warn> and <risk> spans, and **bold**
// whose content neither starts nor ends with whitespace or * (single * inside
// symbols like (*Server).Handler or a*b is allowed).
var richMark = regexp.MustCompile(`<good>(.*?)</good>|<warn>(.*?)</warn>|<risk>(.*?)</risk>|\*\*([^\s*](?:(?:[^*]|\*[^*])*?\*?[^\s*])?)\*\*`)

// span is a run of s that is plain (kind 0), good, warn, risk or bold.
type span struct {
	kind int // 0 plain, 1 good, 2 warn, 3 risk, 4 bold
	text string
}

// spans splits s at its markup. A ** pair touching a word on its outside, as
// in f(**kwargs) or g(**opts), is code, not bold.
func spans(s string) []span {
	var out []span
	plain := 0
	for pos := 0; pos < len(s); {
		m := richMark.FindStringSubmatchIndex(s[pos:])
		if m == nil {
			break
		}
		start, end := pos+m[0], pos+m[1]
		kind := 1
		for kind < 4 && m[2*kind] < 0 {
			kind++
		}
		if kind == 4 && (wordBefore(s, start) || wordAfter(s, end)) {
			pos = start + 2
			continue
		}
		if plain < start {
			out = append(out, span{0, s[plain:start]})
		}
		out = append(out, span{kind, s[pos+m[2*kind] : pos+m[2*kind+1]]})
		plain, pos = end, end
	}
	if plain < len(s) {
		out = append(out, span{0, s[plain:]})
	}
	return out
}

func wordBefore(s string, i int) bool {
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return i > 0 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_')
}

func wordAfter(s string, i int) bool {
	r, _ := utf8.DecodeRuneInString(s[i:])
	return i < len(s) && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_')
}

// rich renders s's highlight markup on top of base: good green, warn yellow,
// risk red, ** bold. Wrap the result with lipgloss.Wrap, which carries a
// style across line breaks; ansi.Wrap does not.
func rich(s string, base lipgloss.Style) string {
	p := currentPalette
	var b strings.Builder
	for _, sp := range spans(visible(s)) {
		switch sp.kind {
		case 0:
			b.WriteString(base.Render(sp.text))
		case 1:
			b.WriteString(rich(sp.text, base.Foreground(p.addColor)))
		case 2:
			b.WriteString(rich(sp.text, base.Foreground(p.warnColor)))
		case 3:
			b.WriteString(rich(sp.text, base.Foreground(p.delColor)))
		default:
			b.WriteString(rich(sp.text, base.Bold(true)))
		}
	}
	return b.String()
}

// plainMarkup drops the colour tags and keeps **bold**, which GitHub renders:
// for a Finding that becomes a Draft Comment or an Edit instruction.
func plainMarkup(s string) string {
	var b strings.Builder
	for _, sp := range spans(s) {
		switch sp.kind {
		case 0:
			b.WriteString(sp.text)
		case 4:
			b.WriteString("**" + plainMarkup(sp.text) + "**")
		default:
			b.WriteString(plainMarkup(sp.text))
		}
	}
	return b.String()
}
