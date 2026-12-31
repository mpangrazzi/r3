package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
)

type symbolsMsg struct {
	hunks, review *analysis.Review
}

// symbolsLoaded swaps the hunk-level Review for the symbol-level one, if the
// Reviewer is still looking at the Review it was parsed from, keeping the
// cursor at the same place in the tree, then loads a cached Overview.
func (m *Model) symbolsLoaded(msg symbolsMsg) tea.Cmd {
	if m.review != msg.hunks || msg.review == nil {
		return nil
	}
	m.parsing = false
	m.replaceReview(msg.review)
	saveCmd := m.loadReviewed()
	if len(m.review.Themes) == 0 {
		return saveCmd
	}
	return tea.Batch(saveCmd, m.startOverview(false, false))
}

const noWords = "\x1b[49m"

// highlightLine is highlight plus a background on the words that changed.
func (m *Model) highlightLine(file string, l analysis.Line) string {
	text, spans := analysis.Visible(l.Text, l.Words)
	code := m.highlight(file, text)
	if len(spans) > 0 {
		bg := currentPalette.addWordBG
		if l.Kind == '-' {
			bg = currentPalette.delWordBG
		}
		code = paintWords(code, spans, bg)
	}
	if q := m.activeSearchQuery(); q != "" {
		code = highlightSearch(code, q)
	}
	if splitsEmoji(code, text) {
		return text // ponytail: without colours; move the escapes out of the emoji if it matters
	}
	return code
}

// splitsEmoji reports whether styled, text with colours, has one inside an
// emoji of several runes: its parts are wider or narrower than the whole, so
// the line would not wrap where wrappedRowCount says.
func splitsEmoji(styled, text string) bool {
	if isASCII(text) {
		return false
	}
	for rest := text; rest != ""; {
		c, w := ansi.FirstGraphemeCluster(rest, ansi.GraphemeWidth)
		rest = rest[len(c):]
		for _, r := range c {
			w -= ansi.StringWidth(string(r))
		}
		if w != 0 && strings.Count(styled, c) != strings.Count(text, c) {
			return true
		}
	}
	return false
}

// visible is s with nothing hidden in it, for text r3 did not write: file
// names, comments, Findings, a command's output.
func visible(s string) string {
	s, _ = analysis.Visible(s, nil)
	return s
}

func (m *Model) activeSearchQuery() string {
	if m.ov == searchOverlay || m.sr.kept {
		return m.sr.q.text
	}
	return ""
}

// ansiSeqEnd returns the exclusive end index of the ANSI escape sequence
// starting at s[i] == '\x1b', handling both CSI (including SGR) and OSC
// (including OSC 8 hyperlinks). Returns len(s) if unterminated.
func ansiSeqEnd(s string, i int) (end int, isSGR bool) {
	if i+1 >= len(s) {
		return len(s), false
	}
	switch s[i+1] {
	case '[': // CSI: ESC [ params final(0x40-0x7E)
		for j := i + 2; j < len(s); j++ {
			if s[j] >= 0x40 && s[j] <= 0x7e {
				return j + 1, s[j] == 'm'
			}
		}
		return len(s), false
	case ']': // OSC: terminated by BEL (\x07) or ST (ESC \)
		for j := i + 2; j < len(s); j++ {
			if s[j] == '\x07' {
				return j + 1, false
			}
			if s[j] == '\x1b' && j+1 < len(s) && s[j+1] == '\\' {
				return j + 2, false
			}
		}
		return len(s), false
	default:
		return min(len(s), i+2), false
	}
}

// paintWords sets background bg under the spans of the visible text of
// styled, re-applying it after every escape sequence that would reset it.
func paintWords(styled string, spans []analysis.Span, bg string) string {
	var b strings.Builder
	b.Grow(len(styled) + len(spans)*16)
	pos, si, on := 0, 0, false
	for i := 0; i < len(styled); {
		if styled[i] == '\x1b' {
			j, isSGR := ansiSeqEnd(styled, i)
			b.WriteString(styled[i:j])
			if on && isSGR {
				b.WriteString(bg)
			}
			i = j
			continue
		}
		for si < len(spans) && pos >= spans[si].End {
			si++
		}
		if want := si < len(spans) && pos >= spans[si].Start; want != on {
			on = want
			if on {
				b.WriteString(bg)
			} else {
				b.WriteString(noWords)
			}
		}
		b.WriteByte(styled[i])
		pos, i = pos+1, i+1
	}
	if on {
		b.WriteString(noWords)
	}
	return b.String()
}

// highlightSearch highlights case-insensitive matches of q in styled text.
func highlightSearch(styled, q string) string {
	plain := ansi.Strip(styled)
	lowPlain := strings.ToLower(plain)
	lowQ := strings.ToLower(q)
	if !strings.Contains(lowPlain, lowQ) {
		return styled
	}
	var spans []analysis.Span
	for off := 0; off < len(lowPlain); {
		idx := strings.Index(lowPlain[off:], lowQ)
		if idx < 0 {
			break
		}
		spans = append(spans, analysis.Span{Start: off + idx, End: off + idx + len(lowQ)})
		off += idx + len(lowQ)
	}
	if len(spans) == 0 {
		return styled
	}
	return paintWords(styled, spans, currentPalette.searchBG)
}

// tintLine applies a subtle full-line background tint across styled and pads to
// width cells inside that tint, without clobbering 256-color word highlights.
func tintLine(styled, lineBG string, width int) string {
	if lineBG == "" {
		return styled
	}
	return applyBackground(styled, lineBG, width)
}

// applyBackground paints bg behind unstyled text and trailing padding up to
// width cells, re-applying bg after SGR resets while preserving 256-color
// intraline word highlights and OSC hyperlinks.
func applyBackground(s, bg string, width int) string {
	if !strings.ContainsRune(s, '\x1b') && isASCII(s) {
		pad := max(0, width-len(s))
		var b strings.Builder
		b.Grow(len(bg) + len(s) + pad + len(noWords))
		b.WriteString(bg)
		b.WriteString(s)
		if pad > 0 {
			b.WriteString(strings.Repeat(" ", pad))
		}
		b.WriteString(noWords)
		return b.String()
	}
	pad := max(0, width-ansi.StringWidth(s))
	var b strings.Builder
	b.Grow(len(s) + pad + 24)
	b.WriteString(bg)
	for i := 0; i < len(s); {
		if s[i] == '\x1b' {
			j, isSGR := ansiSeqEnd(s, i)
			seq := s[i:j]
			b.WriteString(seq)
			if isSGR && (seq == "\x1b[0m" || seq == "\x1b[m" || seq == noWords) {
				b.WriteString(bg)
			}
			i = j
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	if pad > 0 {
		b.WriteString(strings.Repeat(" ", pad))
	}
	b.WriteString(noWords)
	return b.String()
}

// wrapCodeLine soft-wraps a syntax-highlighted code line to width w,
// preserving ANSI escape sequences and leading indentation.
func wrapCodeLine(styled string, w int) []string {
	if w < 16 || ansi.StringWidth(styled) <= w {
		return []string{styled}
	}
	return strings.Split(ansi.Hardwrap(styled, w, true), "\n")
}

// wrappedRowCount is the number of rows l takes, as Visible shows it, when
// wrapped to w cells, fast enough to run on off-screen lines of 50,000-line diffs.
func wrappedRowCount(l analysis.Line, w int) int {
	if w < 16 {
		return 1
	}
	// Fast ASCII path with tab expansion: every other byte is at most a cell.
	n := len(l.Text) + 3*strings.Count(l.Text, "\t")
	if n <= w {
		return 1
	}
	if isASCII(l.Text) && !strings.HasSuffix(l.Text, "\r") {
		return (n + w - 1) / w
	}
	shown, _ := analysis.Visible(l.Text, l.Words)
	return len(wrapCodeLine(shown, w))
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
