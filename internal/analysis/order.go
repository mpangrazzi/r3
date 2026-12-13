package analysis

import (
	"path"
	"slices"
	"strings"
)

// Class orders Changes by review importance; lower is read first.
type Class int

const (
	ClassAPI Class = iota // a public API or exported signature
	ClassLogic
	ClassTest
	ClassDocs // config and docs
	ClassNoise
)

// Rank is what Changes and Themes are ordered by: Class, then bigger Size first.
type Rank struct {
	Class Class
	Size  int // added plus deleted lines
}

func (a Rank) Less(b Rank) bool {
	if a.Class != b.Class {
		return a.Class < b.Class
	}
	return a.Size > b.Size
}

var docExts = map[string]bool{
	".md": true, ".txt": true, ".rst": true, ".adoc": true, ".yml": true, ".yaml": true,
	".json": true, ".toml": true, ".ini": true, ".cfg": true, ".env": true, ".mod": true,
}

func isTest(file string) bool {
	b := path.Base(file)
	return strings.Contains(b, "_test.") || strings.HasPrefix(b, "test_") ||
		strings.Contains(b, ".test.") || strings.Contains(b, ".spec.") ||
		slices.ContainsFunc(strings.Split(path.Dir(file), "/"), func(d string) bool {
			return d == "test" || d == "tests" || d == "__tests__"
		})
}

// RankOf is the deterministic rank of c. It is pure, so the LLM overlay can
// use it as the fallback and the in-Theme order.
func RankOf(c *Change) Rank {
	r := Rank{Size: len(c.Lines)}
	for _, l := range c.Lines {
		if l.Kind == ' ' {
			r.Size--
		}
	}
	switch ext := path.Ext(c.File); {
	case c.Noise != "":
		r.Class = ClassNoise
	case isTest(c.File):
		r.Class = ClassTest
	case docExts[ext] || path.Base(c.File) == "Dockerfile" || path.Base(c.File) == "Makefile":
		r.Class = ClassDocs
	case c.Public:
		r.Class = ClassAPI
	default:
		r.Class = ClassLogic
	}
	return r
}

// ThemeRank is the rank of t's best Change.
func (r *Review) ThemeRank(t Theme) Rank {
	best := Rank{Class: ClassNoise + 1}
	for _, id := range t.ChangeIDs {
		if k := RankOf(r.Changes[id]); k.Less(best) {
			best = k
		}
	}
	return best
}

// Risky reports whether any Change of t carries a risk marker.
func (r *Review) Risky(t Theme) bool {
	return slices.ContainsFunc(t.ChangeIDs, func(id string) bool { return r.Changes[id].Risk != "" })
}

// Order sorts the Changes in each Theme, then the Themes, by rank. Ties keep
// their order. Risk does not matter here.
func Order(r *Review) {
	for _, t := range r.Themes {
		slices.SortStableFunc(t.ChangeIDs, func(a, b string) int { return CompareRank(RankOf(r.Changes[a]), RankOf(r.Changes[b])) })
	}
	slices.SortStableFunc(r.Themes, func(a, b Theme) int { return CompareRank(r.ThemeRank(a), r.ThemeRank(b)) })
}

// CompareRank orders a before b when a is read first.
func CompareRank(a, b Rank) int {
	switch {
	case a.Less(b):
		return -1
	case b.Less(a):
		return 1
	}
	return 0
}

// riskRules is the table: a path segment glob or a symbol substring (any case)
// → label. The first match wins.
var riskRules = []struct{ label, glob, symbol string }{
	{"auth", "auth*", "auth"},
	{"auth", "oauth*", ""},
	{"permissions", "*permission*", "permission"},
	{"crypto", "*crypto*", "crypt"},
	{"secrets", "*secret*", "secret"},
	{"secrets", "", "password"},
	{"secrets", "", "token"},
	{"migration", "migration*", "migrat"},
	{"sql", "*.sql", "sql"},
	{"concurrency", "", "mutex"},
	{"concurrency", "", "atomic"},
	{"concurrency", "", "semaphore"},
}

func riskOf(c *Change) string {
	segs := strings.Split(strings.ToLower(c.File), "/")
	sym := strings.ToLower(c.Symbol)
	for _, r := range riskRules {
		if r.glob != "" && slices.ContainsFunc(segs, func(s string) bool { ok, _ := path.Match(r.glob, s); return ok }) ||
			r.symbol != "" && strings.Contains(sym, r.symbol) {
			return r.label
		}
	}
	return ""
}

func applyRisk(r *Review) {
	for _, c := range r.Changes {
		if c.Noise == "" {
			c.Risk = riskOf(c)
		}
	}
}
