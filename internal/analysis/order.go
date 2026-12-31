package analysis

import (
	"math/bits"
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
	".md": true, ".mdx": true, ".txt": true, ".rst": true, ".adoc": true, ".yml": true, ".yaml": true,
	".json": true, ".toml": true, ".ini": true, ".cfg": true, ".env": true, ".mod": true,
}

func isTest(file string) bool {
	b := path.Base(file)
	if strings.Contains(b, "_test.") || strings.HasPrefix(b, "test_") ||
		strings.Contains(b, ".test.") || strings.Contains(b, ".spec.") {
		return true
	}
	for d := range strings.SplitSeq(path.Dir(file), "/") {
		if d == "test" || d == "tests" || d == "__tests__" {
			return true
		}
	}
	return false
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

// Risky reports whether any Change of t carries a risk marker.
func (r *Review) Risky(t Theme) bool {
	return slices.ContainsFunc(t.ChangeIDs, func(id string) bool {
		c := r.Changes[id]
		return c != nil && c.Risk != ""
	})
}

// Order sorts the Changes in each Theme, then the Themes, by rank. Ties keep
// their order. Risk does not matter here.
func Order(r *Review) {
	if r == nil {
		return
	}
	ranks := make(map[string]Rank, len(r.Changes))
	for id, c := range r.Changes {
		if c != nil {
			ranks[id] = RankOf(c)
		}
	}
	rankOf := func(id string) Rank {
		if rk, ok := ranks[id]; ok {
			return rk
		}
		return Rank{Class: ClassNoise + 1}
	}
	for _, t := range r.Themes {
		slices.SortStableFunc(t.ChangeIDs, func(a, b string) int { return CompareRank(rankOf(a), rankOf(b)) })
	}
	themeRank := func(t Theme) Rank {
		if len(t.ChangeIDs) == 0 {
			return Rank{Class: ClassNoise + 1}
		}
		return rankOf(t.ChangeIDs[0])
	}
	slices.SortStableFunc(r.Themes, func(a, b Theme) int { return CompareRank(themeRank(a), themeRank(b)) })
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
			c := r.Changes[id]
			if c == nil || RankOf(c).Class != ClassTest {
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
		ids := out[testsIdx].ChangeIDs
		ranks := make(map[string]Rank, len(ids))
		for _, id := range ids {
			if c := r.Changes[id]; c != nil {
				ranks[id] = RankOf(c)
			}
		}
		slices.SortStableFunc(ids, func(a, b string) int {
			return CompareRank(ranks[a], ranks[b])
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

// riskRule labels a Change by a path segment glob, a symbol identifier part
// or a substring of an added line. A symbol pattern matches a whole part of
// the name split at non-alphanumerics and camelCase ("get_token",
// "TokenSource"), with a trailing "*" any part it prefixes and with a
// leading "*" any part it ends, so "token" spares count_tokens and "*auth"
// takes basicauth but spares author. With both it matches anywhere in the
// name, across parts, so "*sql*" takes SQLiteStore. A symbol match also needs
// a with pattern to match, if the rule has any, and no unless pattern, so
// "tokens" with "revoke*" takes revoke_tokens and "token" unless "count*"
// spares token_count.
type riskRule struct {
	label, glob  string
	symbol       []string
	with, unless []string
	content      []string
}

// riskRules is the table. The first match wins. Content is matched with
// substrings, not regexps, to keep a 50k-line PR's first paint in budget.
var riskRules = []riskRule{
	{label: "auth", glob: "auth*", symbol: []string{"*auth", "authn", "authz", "authed", "oauth*", "authent*", "authoriz*", "authoris*", "unauthoriz*", "unauthoris*", "reauth*"}},
	{label: "auth", glob: "oauth*"},
	{label: "permissions", glob: "*permission*", symbol: []string{"permission*"}},
	{label: "crypto", glob: "*crypto*", symbol: []string{"crypt*", "encrypt*", "decrypt*", "bcrypt*", "scrypt*"}},
	{label: "secrets", glob: "*secret*", symbol: []string{"secret*"}},
	{label: "secrets", symbol: []string{"password*"}},
	{label: "secrets", symbol: []string{"tokens"}, with: []string{"access", "api", "bearer", "csrf", "jwt", "refresh", "revoke*", "session*"}, unless: textToken},
	{label: "secrets", symbol: []string{"token"}, unless: textToken},
	{label: "migration", glob: "migration*", symbol: []string{"migrat*"}},
	{label: "sql", glob: "*.sql", symbol: []string{"*sql*"}},
	{label: "concurrency", symbol: []string{"mutex*", "atomic*", "semaphore*"}},
	{label: "hidden characters", content: []string{"\x1b", "\u200b", "\u202a", "\u202b", "\u202c", "\u202d", "\u202e", "\u2066", "\u2067", "\u2068", "\u2069", "\u3164", "\uffa0"}},
	{label: "concurrency", content: []string{".Lock()", ".RLock()", "sync.", "go func", "make(chan", " chan ", "<-chan", "chan<-", "threading."}},
	{label: "sql", content: quoted("SELECT ", "INSERT INTO", "UPDATE ", "DELETE FROM")},
	{label: "exec", content: []string{"exec.Command", "os/exec", "subprocess.", "child_process"}},
	{label: "crypto", content: []string{"crypto/"}},
}

// textToken marks a token of text or of a lexer, not a credential.
var textToken = []string{"count*", "usage", "split*", "unit", "eos", "bos", "pad", "unk", "next", "peek", "prev", "lex*", "scan*"}

// quoted is each word at the start of a string literal.
func quoted(words ...string) (out []string) {
	for _, w := range words {
		for _, q := range []string{`"`, "'", "`"} {
			out = append(out, q+w)
		}
	}
	return
}

type contentNeedle struct {
	rule int
	sub  string
}

var (
	firstContentRule int
	contentRules     []riskRule
	contentNeedles   []contentNeedle
	contentFirstByte [256]uint64
	contentRuleMask  []uint64
)

func init() {
	for i, r := range riskRules {
		if len(r.content) > 0 {
			firstContentRule = i
			contentRules = riskRules[i:]
			break
		}
	}
	for ri, r := range contentRules {
		for _, sub := range r.content {
			idx := len(contentNeedles)
			if idx >= 64 {
				panic("riskRules content needles exceed uint64 bitmask")
			}
			contentNeedles = append(contentNeedles, contentNeedle{rule: ri, sub: sub})
			contentFirstByte[sub[0]] |= uint64(1) << idx
		}
	}
	contentRuleMask = make([]uint64, len(contentRules)+1)
	for r := range contentRuleMask {
		var mask uint64
		for i, nd := range contentNeedles {
			if nd.rule < r {
				mask |= uint64(1) << i
			}
		}
		contentRuleMask[r] = mask
	}
}

func firstGlobMatch(file string) int {
	segs := strings.Split(strings.ToLower(file), "/")
	for i := range firstContentRule {
		if g := riskRules[i].glob; g != "" {
			for _, seg := range segs {
				if ok, _ := path.Match(g, seg); ok {
					return i
				}
			}
		}
	}
	return len(riskRules)
}

const (
	notIdent = iota
	upperChar
	lowerChar
	digitChar
)

func identKind(c byte) int {
	switch {
	case 'A' <= c && c <= 'Z':
		return upperChar
	case 'a' <= c && c <= 'z':
		return lowerChar
	case '0' <= c && c <= '9':
		return digitChar
	}
	return notIdent
}

// identParts splits an identifier into lower-case parts at non-alphanumerics,
// letter-digit boundaries and camelCase boundaries, keeping acronyms whole:
// "parseJSONToken" is parse, json, token, and "OAuth2Client" is o, auth, 2,
// client.
func identParts(s string) []string {
	var parts []string
	start := -1
	for i := 0; i < len(s); i++ {
		k := identKind(s[i])
		if k == notIdent {
			if start >= 0 {
				parts = append(parts, strings.ToLower(s[start:i]))
				start = -1
			}
			continue
		}
		if start >= 0 {
			p := identKind(s[i-1])
			camel := k == upperChar && (p == lowerChar || p == upperChar && i+1 < len(s) && identKind(s[i+1]) == lowerChar)
			if camel || (p == digitChar) != (k == digitChar) {
				parts = append(parts, strings.ToLower(s[start:i]))
				start = i
			}
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		parts = append(parts, strings.ToLower(s[start:]))
	}
	return parts
}

// matchesAny reports whether any of patterns, described at riskRule, matches
// the lower-cased name or its parts.
func matchesAny(name string, parts, patterns []string) bool {
	for _, p := range patterns {
		prefix, isPrefix := strings.CutSuffix(p, "*")
		suffix, isSuffix := strings.CutPrefix(p, "*")
		if isPrefix && isSuffix {
			if strings.Contains(name, strings.Trim(p, "*")) {
				return true
			}
			continue
		}
		for _, part := range parts {
			if part == p || isPrefix && strings.HasPrefix(part, prefix) || isSuffix && strings.HasSuffix(part, suffix) {
				return true
			}
		}
	}
	return false
}

func riskOf(c *Change, globHit int) string {
	var name string
	var parts []string
	if !c.Unnamed {
		name = strings.TrimPrefix(c.Symbol, path.Base(c.File)+":")
		parts = identParts(name)
		name = strings.ToLower(name)
	}
	for i := range firstContentRule {
		r := riskRules[i]
		if matchesAny(name, parts, r.symbol) && (r.with == nil || matchesAny(name, parts, r.with)) && !matchesAny(name, parts, r.unless) {
			return r.label
		}
		if i == globHit {
			return r.label
		}
	}
	if len(contentRules) == 0 {
		return ""
	}
	best := len(contentRules)
	active := contentRuleMask[best]
	for _, l := range c.Lines {
		if l.Kind != '+' {
			continue
		}
		text := l.Text
		for i := range len(text) {
			m := contentFirstByte[text[i]] & active
			for m != 0 {
				idx := bits.TrailingZeros64(m)
				m &= m - 1
				nd := contentNeedles[idx]
				if nd.rule < best && strings.HasPrefix(text[i:], nd.sub) {
					best = nd.rule
					if best == 0 {
						return contentRules[0].label
					}
					active = contentRuleMask[best]
					m &= active
				}
			}
		}
	}
	if best < len(contentRules) {
		return contentRules[best].label
	}
	return ""
}

func applyRisk(r *Review) {
	globCache := make(map[string]int, len(r.Themes)*2)
	for _, c := range r.Changes {
		if c.Noise != "" {
			continue
		}
		hit, ok := globCache[c.File]
		if !ok {
			hit = firstGlobMatch(c.File)
			globCache[c.File] = hit
		}
		c.Risk = riskOf(c, hit)
	}
}
