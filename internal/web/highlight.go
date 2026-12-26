package web

import (
	"path"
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

func lexerCacheKey(file string) string {
	base := path.Base(file)
	ext := path.Ext(base)
	if ext == "" || ext == base {
		return base
	}
	return strings.ToLower(ext)
}

func (h *Highlighter) lexerFor(file string) chroma.Lexer {
	key := lexerCacheKey(file)
	h.mu.Lock()
	defer h.mu.Unlock()
	if lx, ok := h.lexers[key]; ok {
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
	h.lexers[key] = lx
	return lx
}

// HighlightLines highlights every line in lines using a single lexer lookup
// for file.
func (h *Highlighter) HighlightLines(file string, lines []analysis.Line) []string {
	if len(lines) == 0 {
		return nil
	}
	lx := h.lexerFor(file)
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = highlightLine(lx, l)
	}
	return out
}

// HighlightLine expands tabs to 4 spaces (shifting intraline word spans to
// match), applies Chroma token spans, wraps word-diff ranges in <mark class="wd">,
// and HTML-escapes every emitted text segment.
func (h *Highlighter) HighlightLine(file string, line analysis.Line) string {
	return highlightLine(h.lexerFor(file), line)
}

func highlightLine(lx chroma.Lexer, line analysis.Line) string {
	text := strings.TrimRight(line.Text, "\r\n")
	words := line.Words
	if strings.ContainsRune(text, '\t') {
		if len(words) > 0 {
			tabs := make([]int, len(text)+1)
			for i := range len(text) {
				tabs[i+1] = tabs[i]
				if text[i] == '\t' {
					tabs[i+1]++
				}
			}
			shifted := make([]analysis.Span, 0, len(words))
			for _, w := range words {
				s := clampIdx(w.Start, len(text))
				e := clampIdx(w.End, len(text))
				if e > s {
					shifted = append(shifted, analysis.Span{
						Start: s + 3*tabs[s],
						End:   e + 3*tabs[e],
					})
				}
			}
			words = shifted
		}
		text = strings.ReplaceAll(text, "\t", "    ")
	} else {
		words = normalizeSpans(words, len(text))
	}
	if text == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(text) + 32)
	it, err := lx.Tokenise(text)
	if err != nil {
		writeSegments(&b, text, "", words, 0)
		return b.String()
	}
	pos := 0
	for tok := range it {
		val := tok.Value
		if pos+len(val) > len(text) {
			val = strings.TrimRight(val, "\r\n")
		}
		if val == "" {
			continue
		}
		writeSegments(&b, val, tokenClass(tok.Type), words, pos)
		pos += len(val)
	}
	if pos == 0 {
		writeSegments(&b, text, "", words, 0)
		return b.String()
	}
	if pos < len(text) {
		writeSegments(&b, text[pos:], "", words, pos)
	}
	return b.String()
}

func writeSegments(b *strings.Builder, val, cls string, words []analysis.Span, basePos int) {
	if len(words) == 0 {
		writeToken(b, val, cls, false)
		return
	}
	endPos := basePos + len(val)
	cur := basePos
	for _, w := range words {
		if w.End <= cur {
			continue
		}
		if w.Start >= endPos {
			break
		}
		if w.Start > cur {
			writeToken(b, val[cur-basePos:w.Start-basePos], cls, false)
			cur = w.Start
		}
		hi := min(w.End, endPos)
		if hi > cur {
			writeToken(b, val[cur-basePos:hi-basePos], cls, true)
			cur = hi
		}
	}
	if cur < endPos {
		writeToken(b, val[cur-basePos:], cls, false)
	}
}

func writeToken(b *strings.Builder, raw, cls string, marked bool) {
	if raw == "" {
		return
	}
	if marked {
		b.WriteString(`<mark class="wd">`)
	}
	if cls != "" {
		b.WriteString(`<span class="`)
		b.WriteString(cls)
		b.WriteString(`">`)
	}
	writeEscaped(b, raw)
	if cls != "" {
		b.WriteString(`</span>`)
	}
	if marked {
		b.WriteString(`</mark>`)
	}
}

func writeEscaped(b *strings.Builder, s string) {
	last := 0
	for i := range len(s) {
		var esc string
		switch s[i] {
		case '&':
			esc = "&amp;"
		case '\'':
			esc = "&#39;"
		case '<':
			esc = "&lt;"
		case '>':
			esc = "&gt;"
		case '"':
			esc = "&#34;"
		default:
			continue
		}
		if i > last {
			b.WriteString(s[last:i])
		}
		b.WriteString(esc)
		last = i + 1
	}
	if last < len(s) {
		b.WriteString(s[last:])
	}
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
