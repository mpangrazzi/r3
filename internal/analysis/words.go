package analysis

import "regexp"

// Span is a byte range [Start, End) of a Line's Text.
type Span struct{ Start, End int }

var (
	wordRe = regexp.MustCompile(`\w+|\s+|[^\w\s]`)
	isWord = regexp.MustCompile(`^\w`)
)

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

// wordDiff returns the spans of del and add that are not in their longest
// common subsequence of tokens. Lines with no word in common (only spaces
// or punctuation) get no spans: highlighting all of both says nothing the
// line colour doesn't.
func wordDiff(del, add string) (dw, aw []Span) {
	a, b := wordRe.FindAllStringIndex(del, -1), wordRe.FindAllStringIndex(add, -1)
	// ponytail: O(n·m) LCS per line pair; skip very long (minified) lines rather than diff them.
	if len(a)*len(b) > 250_000 {
		return nil, nil
	}
	word := func(s string, t []int) string { return s[t[0]:t[1]] }
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if word(del, a[i]) == word(add, b[j]) {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	mark := func(spans []Span, t []int) []Span {
		if n := len(spans); n > 0 && spans[n-1].End == t[0] {
			spans[n-1].End = t[1]
			return spans
		}
		return append(spans, Span{t[0], t[1]})
	}
	i, j, common := 0, 0, false
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && word(del, a[i]) == word(add, b[j]):
			common = common || isWord.MatchString(word(del, a[i]))
			i, j = i+1, j+1
		case j == len(b) || i < len(a) && lcs[i+1][j] >= lcs[i][j+1]:
			dw = mark(dw, a[i])
			i++
		default:
			aw = mark(aw, b[j])
			j++
		}
	}
	if !common {
		return nil, nil
	}
	return dw, aw
}
