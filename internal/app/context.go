package app

import (
	"cmp"
	"os"
	"path/filepath"
	"strings"

	"github.com/mpangrazzi/r3/internal/analysis"
)

// ExpandFallbackLines is the number of context lines shown around a Change
// when it has no enclosing symbol (no grammar or outside every symbol).
const ExpandFallbackLines = 25

// ContextSpans returns the unchanged head-side file lines an expanded Change
// shows around and between c's own lines: fill[i] goes before c.Lines[i], and
// fill[len(c.Lines)] after the last of them.
func ContextSpans(wtPath string, c *analysis.Change, level int) (fill [][]analysis.Line) {
	if c == nil || level == 0 || wtPath == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(wtPath, c.File))
	if err != nil {
		return nil
	}
	text := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	return ContextSpansFromLines(text, c, level)
}

// ContextSpansFromLines computes the same spans as ContextSpans using pre-read
// head-side file lines, avoiding repeated disk reads while scrolling.
func ContextSpansFromLines(text []string, c *analysis.Change, level int) (fill [][]analysis.Line) {
	if c == nil || level == 0 || len(text) == 0 {
		return nil
	}
	first, last := 0, 0
	for _, l := range c.Lines {
		if l.New > 0 {
			first = cmp.Or(first, l.New)
			last = l.New
		}
	}
	if first == 0 {
		return nil
	}
	fill = make([][]analysis.Line, len(c.Lines)+1)
	span := func(lo, hi int) []analysis.Line {
		lo, hi = max(1, lo), min(hi, len(text))
		if lo > hi {
			return nil
		}
		out := make([]analysis.Line, 0, hi-lo+1)
		for n := lo; n <= hi; n++ {
			out = append(out, analysis.Line{Kind: ' ', New: n, Text: text[n-1]})
		}
		return out
	}
	lo, hi := 1, len(text)
	switch {
	case level == 1 && c.End > 0:
		lo, hi = c.Start, c.End
	case level == 1:
		lo, hi = first-ExpandFallbackLines, last+ExpandFallbackLines
	}
	prev := lo - 1
	for i, l := range c.Lines {
		if l.New > 0 {
			fill[i] = span(prev+1, l.New-1)
			prev = l.New
		}
	}
	fill[len(c.Lines)] = span(last+1, hi)
	return fill
}

// SearchHit is one search match in a Review. Line < 0 selects the Change itself.
type SearchHit struct{ Theme, Change, Line int }

// FindHits lists, in tree order, Changes whose symbol or path contains q and
// each diff line whose text does (case-insensitive).
func FindHits(r *analysis.Review, q string) []SearchHit {
	if r == nil || q == "" {
		return nil
	}
	q = strings.ToLower(q)
	var hs []SearchHit
	for ti, t := range r.Themes {
		for ci, id := range t.ChangeIDs {
			c := r.Changes[id]
			if c == nil {
				continue
			}
			if strings.Contains(strings.ToLower(c.Symbol+" "+c.File), q) {
				hs = append(hs, SearchHit{ti, ci, -1})
			}
			if c.Noise != "" {
				continue
			}
			for i, l := range c.Lines {
				if strings.Contains(strings.ToLower(l.Text), q) {
					hs = append(hs, SearchHit{ti, ci, i})
				}
			}
		}
	}
	return hs
}

type NoiseFile struct {
	File, Noise, Kind string
	Add, Del          int
}

// NoiseFiles groups a Noise Theme's Changes by file, summing their line counts.
func NoiseFiles(r *analysis.Review, t analysis.Theme) []NoiseFile {
	if r == nil {
		return nil
	}
	var out []NoiseFile
	idx := make(map[string]int, len(t.ChangeIDs))
	for _, id := range t.ChangeIDs {
		c := r.Changes[id]
		if c == nil {
			continue
		}
		add, del := c.Stat()
		if i, ok := idx[c.File]; ok {
			out[i].Add += add
			out[i].Del += del
			continue
		}
		idx[c.File] = len(out)
		out = append(out, NoiseFile{File: c.File, Noise: c.Noise, Kind: c.Kind, Add: add, Del: del})
	}
	return out
}

// ThemeRaisedSignals counts how many Signals in t were raised over threshold.
func ThemeRaisedSignals(r *analysis.Review, t analysis.Theme) int {
	if t.Noise || r == nil {
		return 0
	}
	n := 0
	for _, id := range t.ChangeIDs {
		c := r.Changes[id]
		if c == nil {
			continue
		}
		for _, s := range c.Signals {
			if s.Raised() {
				n++
			}
		}
	}
	return n
}
