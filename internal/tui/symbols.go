package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/analysis"
)

type symbolsMsg struct {
	hunks, review *analysis.Review
}

// symbolsLoaded swaps the hunk-level Review for the symbol-level one, if the
// Reviewer is still looking at the Review it was parsed from, keeping the
// cursor at the same place in the tree, then starts the Overview.
func (m *Model) symbolsLoaded(msg symbolsMsg) tea.Cmd {
	if m.review != msg.hunks || msg.review == nil {
		return nil
	}
	m.review, m.parsing = msg.review, false
	ts := m.review.Themes
	if len(ts) == 0 {
		m.nav.focus, m.nav.theme = onTheme, 0
		return nil
	}
	m.nav.theme = min(m.nav.theme, len(ts)-1)
	m.nav.change = min(m.nav.change, len(ts[m.nav.theme].ChangeIDs)-1)
	if m.nav.focus == inCode {
		m.nav.scroll = min(m.nav.scroll, len(m.codeLines(m.change()))-1)
	}
	return m.startOverview()
}

const (
	addWords = "\x1b[48;5;22m"
	delWords = "\x1b[48;5;52m"
	noWords  = "\x1b[49m"
)

// highlightLine is highlight plus a background on the words that changed.
func (m *Model) highlightLine(file string, l analysis.Line) string {
	code := m.highlight(file, l.Text)
	if len(l.Words) == 0 {
		return code
	}
	bg := addWords
	if l.Kind == '-' {
		bg = delWords
	}
	// highlight expands each tab to four spaces; shift the spans to match.
	spans := make([]analysis.Span, len(l.Words))
	for i, w := range l.Words {
		spans[i] = analysis.Span{
			Start: w.Start + 3*strings.Count(l.Text[:w.Start], "\t"),
			End:   w.End + 3*strings.Count(l.Text[:w.End], "\t"),
		}
	}
	return paintWords(code, spans, bg)
}

// paintWords sets background bg under the spans of the visible text of
// styled, re-applying it after every escape sequence that would reset it.
func paintWords(styled string, spans []analysis.Span, bg string) string {
	var b strings.Builder
	pos, si, on := 0, 0, false
	for i := 0; i < len(styled); {
		if styled[i] == '\x1b' {
			j := i + strings.IndexByte(styled[i:], 'm') + 1
			b.WriteString(styled[i:j])
			if on {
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
