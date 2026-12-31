package analysis

import (
	"fmt"
	"path"
	"slices"
	"strings"
)

// ChangeEdge is a directed static relationship between two Changes in the PR.
type ChangeEdge struct {
	From   string // source Change ID
	To     string // target Change ID
	Kind   string // "calls" | "references" | "tests"
	Symbol string // matched symbol name on To
}

// ThemeEdge is a directed connection between two Themes in the PR.
type ThemeEdge struct {
	From     int      // source Theme index
	To       int      // target Theme index
	Label    string   // human-readable connection reason
	Symbols  []string // underlying symbols when derived statically
	Semantic bool     // true when authored by the Overview LLM
}

// BuildGraph extracts deterministic Change-to-Change edges from symbol
// references in the diff and aggregates them into Theme-to-Theme edges.
func BuildGraph(r *Review) {
	if r == nil || len(r.Changes) == 0 {
		return
	}
	// Map Change ID -> Theme index.
	themeOf := changeThemeIndex(r)

	// Index candidate target symbols deterministically in Theme/Change order.
	bySym := make(map[string][]*Change, len(r.Changes))
	for _, t := range r.Themes {
		if t.Noise {
			continue
		}
		for _, id := range t.ChangeIDs {
			c := r.Changes[id]
			if c == nil || c.Noise != "" {
				continue
			}
			sym := cleanSymbol(c.Symbol)
			if len(sym) < 3 {
				continue
			}
			bySym[sym] = append(bySym[sym], c)
		}
	}
	if len(bySym) == 0 {
		r.ChangeEdges, r.ThemeEdges = nil, nil
		return
	}

	type edgeKey struct{ from, to string }
	edgeIdx := make(map[edgeKey]int)
	var cEdges []ChangeEdge

	// Scan each non-Noise Change's lines for references to other modified symbols.
	// Cap scanned non-deleted lines per Change so giant 50k-line PRs stay fast.
	const maxScanLines = 80
	for _, t := range r.Themes {
		if t.Noise {
			continue
		}
		for _, id := range t.ChangeIDs {
			src := r.Changes[id]
			if src == nil || src.Noise != "" {
				continue
			}
			srcSym := cleanSymbol(src.Symbol)
			srcIsTest := isTest(src.File)
			srcIsDoc := docExts[path.Ext(src.File)]
			scanned := 0
			for _, l := range src.Lines {
				if l.Kind == '-' {
					continue
				}
				if scanned >= maxScanLines {
					break
				}
				scanned++
				scanTokens(l.Text, func(tok string, isCall bool) {
					if tok == srcSym || len(tok) < 3 {
						return
					}
					targets := bySym[tok]
					for _, dst := range targets {
						if dst.ID == src.ID || !srcIsTest && isTest(dst.File) {
							continue
						}
						kind := "references"
						if srcIsTest {
							kind = "tests"
						} else if isCall && !srcIsDoc {
							kind = "calls"
						}
						k := edgeKey{src.ID, dst.ID}
						if idx, exists := edgeIdx[k]; exists {
							if kind == "calls" && cEdges[idx].Kind == "references" {
								cEdges[idx].Kind = "calls"
							}
							continue
						}
						edgeIdx[k] = len(cEdges)
						cEdges = append(cEdges, ChangeEdge{
							From:   src.ID,
							To:     dst.ID,
							Kind:   kind,
							Symbol: tok,
						})
					}
				})
			}
		}
	}
	r.ChangeEdges = cEdges
	r.ThemeEdges = aggregateThemeEdges(r, themeOf, cEdges)
}

// RebuildThemeEdges re-aggregates deterministic ThemeEdges after Themes are
// regrouped (e.g. by the Overview LLM) and merges any semantic ThemeEdges.
func RebuildThemeEdges(r *Review, semantic []ThemeEdge) {
	if r == nil {
		return
	}
	themeOf := changeThemeIndex(r)
	det := aggregateThemeEdges(r, themeOf, r.ChangeEdges)
	type pair struct{ from, to int }
	byPair := map[pair]ThemeEdge{}
	for _, e := range det {
		byPair[pair{e.From, e.To}] = e
	}
	for _, e := range semantic {
		if e.From < 0 || e.From >= len(r.Themes) || e.To < 0 || e.To >= len(r.Themes) || e.From == e.To {
			continue
		}
		if prev, ok := byPair[pair{e.From, e.To}]; ok {
			e.Symbols = prev.Symbols
		}
		e.Semantic = true
		byPair[pair{e.From, e.To}] = e
	}
	out := make([]ThemeEdge, 0, len(byPair))
	for _, e := range byPair {
		out = append(out, e)
	}
	sortThemeEdges(out)
	r.ThemeEdges = out
}

func changeThemeIndex(r *Review) map[string]int {
	themeOf := make(map[string]int, len(r.Changes))
	for ti, t := range r.Themes {
		for _, id := range t.ChangeIDs {
			themeOf[id] = ti
		}
	}
	return themeOf
}

func sortThemeEdges(edges []ThemeEdge) {
	slices.SortFunc(edges, func(a, b ThemeEdge) int {
		if a.From != b.From {
			return a.From - b.From
		}
		return a.To - b.To
	})
}

func aggregateThemeEdges(r *Review, themeOf map[string]int, cEdges []ChangeEdge) []ThemeEdge {
	type pair struct{ from, to int }
	type acc struct {
		kind string
		syms []string
	}
	m := map[pair]*acc{}
	for _, e := range cEdges {
		ft, ok1 := themeOf[e.From]
		tt, ok2 := themeOf[e.To]
		if !ok1 || !ok2 || ft == tt {
			continue
		}
		if r.Themes[ft].Noise || r.Themes[tt].Noise {
			continue
		}
		p := pair{ft, tt}
		a := m[p]
		if a == nil {
			a = &acc{kind: e.Kind}
			m[p] = a
		}
		if e.Kind == "tests" {
			a.kind = "tests"
		} else if e.Kind == "calls" && a.kind == "references" {
			a.kind = "calls"
		}
		if !slices.Contains(a.syms, e.Symbol) {
			a.syms = append(a.syms, e.Symbol)
		}
	}
	out := make([]ThemeEdge, 0, len(m))
	for p, a := range m {
		slices.Sort(a.syms)
		label := formatEdgeLabel(a.kind, a.syms)
		out = append(out, ThemeEdge{
			From:    p.from,
			To:      p.to,
			Label:   label,
			Symbols: a.syms,
		})
	}
	sortThemeEdges(out)
	return out
}

func formatEdgeLabel(kind string, syms []string) string {
	if len(syms) == 0 {
		return kind
	}
	if len(syms) <= 2 {
		return kind + " " + strings.Join(syms, ", ")
	}
	return fmt.Sprintf("%s %s, %s +%d", kind, syms[0], syms[1], len(syms)-2)
}

// RelatedChanges returns incoming and outgoing static edges for changeID.
func (r *Review) RelatedChanges(changeID string) (incoming, outgoing []ChangeEdge) {
	if r == nil {
		return nil, nil
	}
	for _, e := range r.ChangeEdges {
		if e.To == changeID {
			incoming = append(incoming, e)
		}
		if e.From == changeID {
			outgoing = append(outgoing, e)
		}
	}
	return incoming, outgoing
}

// RelatedThemes returns incoming and outgoing ThemeEdges for themeIdx.
func (r *Review) RelatedThemes(themeIdx int) (incoming, outgoing []ThemeEdge) {
	if r == nil {
		return nil, nil
	}
	for _, e := range r.ThemeEdges {
		if e.To == themeIdx {
			incoming = append(incoming, e)
		}
		if e.From == themeIdx {
			outgoing = append(outgoing, e)
		}
	}
	return incoming, outgoing
}

// cleanSymbol extracts the bare identifier from a Change symbol label
// (e.g. "(*Model).Open" -> "Open", "foo.go:12" -> "").
func cleanSymbol(sym string) string {
	if sym == "" || strings.Contains(sym, ":") || strings.Contains(sym, "/") || strings.Contains(sym, " ") {
		return ""
	}
	return BaseName(sym)
}

// BaseName is what code calls the symbol: Move for (*Point).Move, and x for
// the setter and the deleter of a Python property, Box.x.setter.
func BaseName(sym string) string {
	sym = strings.TrimSuffix(strings.TrimSuffix(sym, ".setter"), ".deleter")
	return sym[strings.LastIndexByte(sym, '.')+1:]
}

// scanTokens yields each identifier in text and whether '(' immediately follows it.
func scanTokens(text string, fn func(tok string, isCall bool)) {
	n := len(text)
	for i := 0; i < n; {
		c := text[i]
		if isIdentStart(c) {
			j := i + 1
			for j < n && isIdentPart(text[j]) {
				j++
			}
			fn(text[i:j], j < n && text[j] == '(')
			i = j
			continue
		}
		i++
	}
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}
