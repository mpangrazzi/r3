package web

import (
	"html"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"

	"github.com/mpangrazzi/r3/internal/analysis"
)

const maxCachedLexers = 512

// Highlighter emits safe, HTML-escaped Chroma token spans with optional
// intraline word highlights.
type Highlighter struct {
	mu     sync.Mutex
	lexers map[string]chroma.Lexer
}

func newHighlighter() *Highlighter {
	return &Highlighter{lexers: map[string]chroma.Lexer{}}
}

func (h *Highlighter) lexerFor(file string) chroma.Lexer {
	h.mu.Lock()
	defer h.mu.Unlock()
	if lx, ok := h.lexers[file]; ok {
		return lx
	}
	if len(h.lexers) >= maxCachedLexers {
		clear(h.lexers)
	}
	lx := lexers.Match(file)
	if lx == nil {
		lx = lexers.Fallback
	}
	lx = chroma.Coalesce(lx)
	h.lexers[file] = lx
	return lx
}

// HighlightLine expands tabs to 4 spaces (shifting intraline word spans to
// match), applies Chroma token spans, wraps word-diff ranges in <mark class="wd">,
// and HTML-escapes every emitted text segment.
func (h *Highlighter) HighlightLine(file string, line analysis.Line) string {
	text := strings.TrimRight(line.Text, "\r\n")
	words := line.Words
	if strings.ContainsRune(text, '\t') {
		if len(words) > 0 {
			shifted := make([]analysis.Span, len(words))
			for i, w := range words {
				s := clampIdx(w.Start, len(text))
				e := clampIdx(w.End, len(text))
				shifted[i] = analysis.Span{
					Start: s + 3*strings.Count(text[:s], "\t"),
					End:   e + 3*strings.Count(text[:e], "\t"),
				}
			}
			words = shifted
		}
		text = strings.ReplaceAll(text, "\t", "    ")
	}
	words = normalizeSpans(words, len(text))
	if text == "" {
		return ""
	}
	lx := h.lexerFor(file)
	it, err := lx.Tokenise(text)
	if err != nil {
		return renderSegments(text, "", words, 0)
	}
	var b strings.Builder
	b.Grow(len(text) + 32)
	pos := 0
	for tok := range it {
		val := tok.Value
		if pos+len(val) > len(text) {
			val = strings.TrimRight(val, "\r\n")
		}
		if val == "" {
			continue
		}
		b.WriteString(renderSegments(val, tokenClass(tok.Type), words, pos))
		pos += len(val)
	}
	if pos == 0 {
		return renderSegments(text, "", words, 0)
	}
	if pos < len(text) {
		b.WriteString(renderSegments(text[pos:], "", words, pos))
	}
	return b.String()
}

func renderSegments(val, cls string, words []analysis.Span, basePos int) string {
	endPos := basePos + len(val)
	if len(words) == 0 {
		return wrapToken(val, cls, false)
	}
	var b strings.Builder
	b.Grow(len(val) + 16)
	cur := basePos
	for _, w := range words {
		if w.End <= cur {
			continue
		}
		if w.Start >= endPos {
			break
		}
		if w.Start > cur {
			b.WriteString(wrapToken(val[cur-basePos:w.Start-basePos], cls, false))
			cur = w.Start
		}
		hi := min(w.End, endPos)
		if hi > cur {
			b.WriteString(wrapToken(val[cur-basePos:hi-basePos], cls, true))
			cur = hi
		}
	}
	if cur < endPos {
		b.WriteString(wrapToken(val[cur-basePos:], cls, false))
	}
	return b.String()
}

func wrapToken(raw, cls string, marked bool) string {
	if raw == "" {
		return ""
	}
	esc := html.EscapeString(raw)
	if cls != "" {
		esc = `<span class="` + cls + `">` + esc + `</span>`
	}
	if marked {
		esc = `<mark class="wd">` + esc + `</mark>`
	}
	return esc
}

func tokenClass(t chroma.TokenType) string {
	switch {
	case t == chroma.KeywordType || t.InCategory(chroma.NameClass) || t.InCategory(chroma.NameNamespace) || t == chroma.NameException:
		return "tok-typ"
	case t.InCategory(chroma.Keyword) || t == chroma.NameTag:
		return "tok-kw"
	case t.InCategory(chroma.Comment):
		return "tok-cmt"
	case t.InCategory(chroma.LiteralString):
		return "tok-str"
	case t.InCategory(chroma.LiteralNumber):
		return "tok-num"
	case t.InCategory(chroma.NameFunction) || t == chroma.NameDecorator || t == chroma.NameBuiltin:
		return "tok-fn"
	case t.InCategory(chroma.Operator) || t.InCategory(chroma.Punctuation):
		return "tok-op"
	case t.InCategory(chroma.NameVariable) || t == chroma.NameAttribute || t == chroma.NameConstant || t == chroma.NameProperty:
		return "tok-var"
	default:
		return ""
	}
}

func normalizeSpans(spans []analysis.Span, maxLen int) []analysis.Span {
	if len(spans) == 0 {
		return nil
	}
	out := make([]analysis.Span, 0, len(spans))
	for _, s := range spans {
		lo, hi := clampIdx(s.Start, maxLen), clampIdx(s.End, maxLen)
		if hi > lo {
			out = append(out, analysis.Span{Start: lo, End: hi})
		}
	}
	return out
}

func clampIdx(i, n int) int {
	if i < 0 {
		return 0
	}
	if i > n {
		return n
	}
	return i
}
