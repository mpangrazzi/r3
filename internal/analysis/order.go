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

// GroupSimilarThemes coalesces multiple purely-test Code Areas into a single
// "Tests" Theme. A single test area, or any area mixing production code with
// tests, is left untouched. Returns a map from any merged original lowercase
// title to the new Theme index in r.Themes.
func GroupSimilarThemes(r *Review) map[string]int {
	if r == nil || len(r.Themes) < 2 {
		return nil
	}
	isPureTest := func(t Theme) bool {
		if t.Noise || len(t.ChangeIDs) == 0 {
			return false
		}
		for _, id := range t.ChangeIDs {
			if RankOf(r.Changes[id]).Class != ClassTest {
				return false
			}
		}
		return true
	}

	testCount := 0
	pure := make([]bool, len(r.Themes))
	for i, t := range r.Themes {
		if isPureTest(t) {
			pure[i] = true
			testCount++
		}
	}
	if testCount < 2 {
		return nil
	}

	testsIdx := -1
	remapped := map[string]int{}
	var out []Theme
	appendUnique := func(base, add, sep string) string {
		add = strings.TrimSpace(add)
		if add == "" || strings.Contains(base, add) {
			return base
		}
		if base == "" {
			return add
		}
		return base + sep + add
	}
	for i, t := range r.Themes {
		if !pure[i] {
			out = append(out, t)
			continue
		}
		if testsIdx < 0 {
			testsIdx = len(out)
			out = append(out, Theme{Title: "Tests"})
		}
		remapped[strings.ToLower(strings.TrimSpace(t.Title))] = testsIdx
		out[testsIdx].ChangeIDs = append(out[testsIdx].ChangeIDs, t.ChangeIDs...)
		out[testsIdx].Summary = appendUnique(out[testsIdx].Summary, t.Summary, " ")
		out[testsIdx].Why = appendUnique(out[testsIdx].Why, t.Why, "; ")
	}
	if testsIdx >= 0 {
		slices.SortStableFunc(out[testsIdx].ChangeIDs, func(a, b string) int {
			return CompareRank(RankOf(r.Changes[a]), RankOf(r.Changes[b]))
		})
	}
	r.Themes = out
	return remapped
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

// riskRules is the table: a path segment glob, a symbol substring (any case)
// or a substring of an added line → label. The first match wins. Content
// is matched with substrings, not regexps, to keep a 50k-line PR's first
// paint in budget.
var riskRules = []struct {
	label, glob, symbol string
	content             []string
}{
	{label: "auth", glob: "auth*", symbol: "auth"},
	{label: "auth", glob: "oauth*"},
	{label: "permissions", glob: "*permission*", symbol: "permission"},
	{label: "crypto", glob: "*crypto*", symbol: "crypt"},
	{label: "secrets", glob: "*secret*", symbol: "secret"},
	{label: "secrets", symbol: "password"},
	{label: "secrets", symbol: "token"},
	{label: "migration", glob: "migration*", symbol: "migrat"},
	{label: "sql", glob: "*.sql", symbol: "sql"},
	{label: "concurrency", symbol: "mutex"},
	{label: "concurrency", symbol: "atomic"},
	{label: "concurrency", symbol: "semaphore"},
	{label: "concurrency", content: []string{".Lock()", ".RLock()", "sync.", "go func", "make(chan", " chan ", "<-chan", "chan<-", "threading."}},
	{label: "sql", content: quoted("SELECT ", "INSERT INTO", "UPDATE ", "DELETE FROM")},
	{label: "exec", content: []string{"exec.Command", "os/exec", "subprocess.", "child_process"}},
	{label: "crypto", content: []string{"crypto/"}},
}

// quoted is each word at the start of a string literal.
func quoted(words ...string) (out []string) {
	for _, w := range words {
		for _, q := range []string{`"`, "'", "`"} {
			out = append(out, q+w)
		}
	}
	return
}

func riskOf(c *Change) string {
	segs := strings.Split(strings.ToLower(c.File), "/")
	sym := strings.ToLower(c.Symbol)
	for _, r := range riskRules {
		if r.glob != "" && slices.ContainsFunc(segs, func(s string) bool { ok, _ := path.Match(r.glob, s); return ok }) ||
			r.symbol != "" && strings.Contains(sym, r.symbol) ||
			len(r.content) > 0 && slices.ContainsFunc(c.Lines, func(l Line) bool {
				return l.Kind == '+' && slices.ContainsFunc(r.content, func(s string) bool { return strings.Contains(l.Text, s) })
			}) {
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
