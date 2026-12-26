package app

import (
	"fmt"
	"strings"

	"github.com/mpangrazzi/r3/internal/analysis"
)

// ThemeLink is a resolved connection to another Theme in the PR.
type ThemeLink struct {
	ThemeIdx int
	Title    string
	Label    string
	Symbols  []string
	Semantic bool
}

// ChangeLink is a resolved static link to another Change in the PR.
type ChangeLink struct {
	ThemeIdx  int
	ChangeIdx int
	ChangeID  string
	Symbol    string
	File      string
	Kind      string // "calls" | "references" | "tests"
}

const maxSummarySymRunes = 48

var richTagReplacer = strings.NewReplacer(
	"<good>", "", "</good>", "",
	"<warn>", "", "</warn>", "",
	"<risk>", "", "</risk>", "",
)

func formatSymbol(raw string) string {
	s := strings.Join(strings.Fields(raw), " ")
	for {
		next := richTagReplacer.Replace(s)
		next = strings.ReplaceAll(next, "**", "")
		if next == s {
			break
		}
		s = next
	}
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Trim(s, "*")
	if s == "" {
		return ""
	}
	if runes := []rune(s); len(runes) > maxSummarySymRunes {
		s = strings.TrimSpace(string(runes[:maxSummarySymRunes-1])) + "…"
	}
	return s
}

func joinSymbols(syms []string, total int) string {
	msg := strings.Join(syms, ", ")
	if extra := total - len(syms); extra > 0 {
		msg += fmt.Sprintf(" and %d more", extra)
	}
	return msg
}

// ThemeSummary returns t's rich summary if authored by the Overview LLM,
// otherwise a highlighted factual fallback naming its size and leading symbols.
func ThemeSummary(r *analysis.Review, ti int) string {
	if r == nil || ti < 0 || ti >= len(r.Themes) {
		return ""
	}
	t := r.Themes[ti]
	if t.Summary != "" {
		return t.Summary
	}
	files := map[string]bool{}
	seenSym := map[string]bool{}
	var syms []string
	for _, id := range t.ChangeIDs {
		c := r.Changes[id]
		if c == nil {
			continue
		}
		files[c.File] = true
		if !t.Noise && len(syms) < 3 {
			if sym := formatSymbol(c.Symbol); sym != "" && !seenSym[sym] {
				seenSym[sym] = true
				syms = append(syms, "**"+sym+"**")
			}
		}
	}
	add, del := r.ThemeStat(t)
	noun := "changes"
	if len(t.ChangeIDs) == 1 {
		noun = "change"
	}
	fileNoun := "files"
	if len(files) == 1 {
		fileNoun = "file"
	}
	var delta string
	switch {
	case add > 0 && del > 0:
		delta = fmt.Sprintf("<good>+%d</good> <risk>-%d</risk>", add, del)
	case add > 0:
		delta = fmt.Sprintf("<good>+%d</good>", add)
	case del > 0:
		delta = fmt.Sprintf("<risk>-%d</risk>", del)
	default:
		delta = "+0 -0"
	}
	base := fmt.Sprintf("**%d %s** across **%d %s** (%s)", len(t.ChangeIDs), noun, len(files), fileNoun, delta)
	if len(syms) > 0 {
		return base + ", led by " + strings.Join(syms, ", ") + "."
	}
	return base + "."
}

// ThemeWhy returns t's LLM-authored verification note when present, otherwise
// a deterministic highlighted note when the Code Area carries risk tags or
// Signals over threshold.
func ThemeWhy(r *analysis.Review, ti int) string {
	if r == nil || ti < 0 || ti >= len(r.Themes) {
		return ""
	}
	t := r.Themes[ti]
	if t.Why != "" {
		return t.Why
	}
	if t.Noise {
		return ""
	}
	var risks []string
	seenRisk := map[string]bool{}
	var riskSyms []string
	seenRiskSym := map[string]bool{}
	var sigSyms []string
	seenSigSym := map[string]bool{}
	raised := 0
	for _, id := range t.ChangeIDs {
		c := r.Changes[id]
		if c == nil {
			continue
		}
		sym := formatSymbol(c.Symbol)
		if c.Risk != "" {
			if !seenRisk[c.Risk] && len(risks) < 3 {
				seenRisk[c.Risk] = true
				risks = append(risks, c.Risk)
			}
			if sym != "" && !seenRiskSym[sym] {
				seenRiskSym[sym] = true
				if len(riskSyms) < 2 {
					riskSyms = append(riskSyms, "**"+sym+"**")
				}
			}
		}
		cRaised := 0
		for _, sig := range c.Signals {
			if sig.Raised() {
				cRaised++
			}
		}
		if cRaised > 0 {
			raised += cRaised
			if sym != "" && !seenSigSym[sym] {
				seenSigSym[sym] = true
				if len(sigSyms) < 2 {
					sigSyms = append(sigSyms, "**"+sym+"**")
				}
			}
		}
	}
	var parts []string
	if len(risks) > 0 {
		msg := "Check <risk>" + strings.Join(risks, ", ") + "</risk>"
		if len(riskSyms) > 0 {
			msg += " in " + joinSymbols(riskSyms, len(seenRiskSym))
		}
		parts = append(parts, msg)
	}
	if raised > 0 {
		noun := "signals"
		if raised == 1 {
			noun = "signal"
		}
		msg := fmt.Sprintf("<warn>%d %s over threshold</warn>", raised, noun)
		if len(sigSyms) > 0 {
			msg += " in " + joinSymbols(sigSyms, len(seenSigSym))
		}
		parts = append(parts, msg)
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "; ") + "."
}

// RelatedThemeLinks resolves incoming and outgoing Theme connections for ti.
func RelatedThemeLinks(r *analysis.Review, ti int) (incoming, outgoing []ThemeLink) {
	if r == nil || ti < 0 || ti >= len(r.Themes) {
		return nil, nil
	}
	in, out := r.RelatedThemes(ti)
	if len(in) > 0 {
		incoming = make([]ThemeLink, 0, len(in))
	}
	if len(out) > 0 {
		outgoing = make([]ThemeLink, 0, len(out))
	}
	for _, e := range in {
		if e.From >= 0 && e.From < len(r.Themes) {
			incoming = append(incoming, ThemeLink{
				ThemeIdx: e.From,
				Title:    r.Themes[e.From].Title,
				Label:    e.Label,
				Symbols:  e.Symbols,
				Semantic: e.Semantic,
			})
		}
	}
	for _, e := range out {
		if e.To >= 0 && e.To < len(r.Themes) {
			outgoing = append(outgoing, ThemeLink{
				ThemeIdx: e.To,
				Title:    r.Themes[e.To].Title,
				Label:    e.Label,
				Symbols:  e.Symbols,
				Semantic: e.Semantic,
			})
		}
	}
	return incoming, outgoing
}

// RelatedChangeLinks resolves incoming and outgoing Change links for changeID.
func RelatedChangeLinks(r *analysis.Review, changeID string) (incoming, outgoing []ChangeLink) {
	if r == nil || changeID == "" {
		return nil, nil
	}
	in, out := r.RelatedChanges(changeID)
	if len(in) == 0 && len(out) == 0 {
		return nil, nil
	}
	need := make(map[string]struct{}, len(in)+len(out))
	for _, e := range in {
		need[e.From] = struct{}{}
	}
	for _, e := range out {
		need[e.To] = struct{}{}
	}
	loc := make(map[string][2]int, len(need))
	for ti, t := range r.Themes {
		for ci, id := range t.ChangeIDs {
			if _, ok := need[id]; ok {
				loc[id] = [2]int{ti, ci}
				if len(loc) == len(need) {
					break
				}
			}
		}
		if len(loc) == len(need) {
			break
		}
	}
	if len(in) > 0 {
		incoming = make([]ChangeLink, 0, len(in))
	}
	if len(out) > 0 {
		outgoing = make([]ChangeLink, 0, len(out))
	}
	for _, e := range in {
		if c := r.Changes[e.From]; c != nil {
			if pos, ok := loc[e.From]; ok {
				incoming = append(incoming, ChangeLink{
					ThemeIdx:  pos[0],
					ChangeIdx: pos[1],
					ChangeID:  c.ID,
					Symbol:    c.Symbol,
					File:      c.File,
					Kind:      e.Kind,
				})
			}
		}
	}
	for _, e := range out {
		if c := r.Changes[e.To]; c != nil {
			if pos, ok := loc[e.To]; ok {
				outgoing = append(outgoing, ChangeLink{
					ThemeIdx:  pos[0],
					ChangeIdx: pos[1],
					ChangeID:  c.ID,
					Symbol:    c.Symbol,
					File:      c.File,
					Kind:      e.Kind,
				})
			}
		}
	}
	return incoming, outgoing
}
