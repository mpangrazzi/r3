package analysis

import "unicode/utf8"

// Span is a byte range [Start, End) of a Line's Text.
type Span struct{ Start, End int }

// markWords sets Words on each deleted line paired with an added one: within
// a hunk, the i-th line of a run of deletions pairs with the i-th line of
// the additions that follow it.
func markWords(ls []Line) {
	for i := 0; i < len(ls); {
		d := i
		for i < len(ls) && ls[i].Kind == '-' {
			i++
		}
		a := i
		for i < len(ls) && ls[i].Kind == '+' {
			i++
		}
		for k := 0; k < a-d && k < i-a; k++ {
			ls[d+k].Words, ls[a+k].Words = wordDiff(ls[d+k].Text, ls[a+k].Text)
		}
		if i == d {
			i++
		}
	}
}

func isWordByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

func isSpaceByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

// tokenize splits s into tokens matching RE2 `\w+|\s+|[^\w\s]` without regex overhead.
func tokenize(s string) []Span {
	out := make([]Span, 0, len(s)/4+1)
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case isWordByte(c):
			j := i + 1
			for j < len(s) && isWordByte(s[j]) {
				j++
			}
			out = append(out, Span{i, j})
			i = j
		case isSpaceByte(c):
			j := i + 1
			for j < len(s) && isSpaceByte(s[j]) {
				j++
			}
			out = append(out, Span{i, j})
			i = j
		case c < utf8.RuneSelf:
			out = append(out, Span{i, i + 1})
			i++
		default:
			_, sz := utf8.DecodeRuneInString(s[i:])
			out = append(out, Span{i, i + sz})
			i += sz
		}
	}
	return out
}

// wordDiff returns the spans of del and add that are not in their longest
// common subsequence of tokens. Lines with no word in common (only spaces
// or punctuation) get no spans: highlighting all of both says nothing the
// line colour doesn't.
func wordDiff(del, add string) (dw, aw []Span) {
	if del == add {
		return nil, nil
	}
	a, b := tokenize(del), tokenize(add)
	// ponytail: O(n·m) LCS per line pair; skip very long (minified) lines rather than diff them.
	if len(a)*len(b) > 250_000 {
		return nil, nil
	}

	// Trim common prefix and suffix tokens to shrink the DP table on typical edits.
	common := false
	pre := 0
	for pre < len(a) && pre < len(b) && del[a[pre].Start:a[pre].End] == add[b[pre].Start:b[pre].End] {
		if isWordByte(del[a[pre].Start]) {
			common = true
		}
		pre++
	}
	suf := 0
	for pre+suf < len(a) && pre+suf < len(b) {
		ta, tb := a[len(a)-1-suf], b[len(b)-1-suf]
		if del[ta.Start:ta.End] != add[tb.Start:tb.End] {
			break
		}
		if isWordByte(del[ta.Start]) {
			common = true
		}
		suf++
	}
	am, bm := a[pre:len(a)-suf], b[pre:len(b)-suf]
	na, nb := len(am), len(bm)
	stride := nb + 1
	lcs := make([]int, (na+1)*stride)
	for i := na - 1; i >= 0; i-- {
		sa := del[am[i].Start:am[i].End]
		row := i * stride
		nextRow := row + stride
		for j := nb - 1; j >= 0; j-- {
			if sa == add[bm[j].Start:bm[j].End] {
				lcs[row+j] = lcs[nextRow+j+1] + 1
			} else {
				lcs[row+j] = max(lcs[nextRow+j], lcs[row+j+1])
			}
		}
	}
	mark := func(spans []Span, t Span) []Span {
		if n := len(spans); n > 0 && spans[n-1].End == t.Start {
			spans[n-1].End = t.End
			return spans
		}
		return append(spans, t)
	}
	i, j := 0, 0
	for i < na || j < nb {
		switch {
		case i < na && j < nb && del[am[i].Start:am[i].End] == add[bm[j].Start:bm[j].End]:
			if !common && isWordByte(del[am[i].Start]) {
				common = true
			}
			i, j = i+1, j+1
		case j == nb || i < na && lcs[(i+1)*stride+j] >= lcs[i*stride+j+1]:
			dw = mark(dw, am[i])
			i++
		default:
			aw = mark(aw, bm[j])
			j++
		}
	}
	if !common {
		return nil, nil
	}
	return dw, aw
}
