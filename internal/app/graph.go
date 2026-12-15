package app

import (
	"fmt"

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

// ThemeSummary returns t's rich summary if authored by the Overview LLM,
// otherwise a concise factual fallback describing its files and diff size.
func ThemeSummary(r *analysis.Review, ti int) string {
	if r == nil || ti < 0 || ti >= len(r.Themes) {
		return ""
	}
	t := r.Themes[ti]
	if t.Summary != "" {
		return t.Summary
	}
	files := map[string]bool{}
	for _, id := range t.ChangeIDs {
		if c := r.Changes[id]; c != nil {
			files[c.File] = true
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
	return fmt.Sprintf("%d %s across %d %s (+%d -%d).", len(t.ChangeIDs), noun, len(files), fileNoun, add, del)
}

// RelatedThemeLinks resolves incoming and outgoing Theme connections for ti.
func RelatedThemeLinks(r *analysis.Review, ti int) (incoming, outgoing []ThemeLink) {
	if r == nil || ti < 0 || ti >= len(r.Themes) {
		return nil, nil
	}
	in, out := r.RelatedThemes(ti)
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
	loc := map[string][2]int{}
	for ti, t := range r.Themes {
		for ci, id := range t.ChangeIDs {
			loc[id] = [2]int{ti, ci}
		}
	}
	in, out := r.RelatedChanges(changeID)
	for _, e := range in {
		if c := r.Changes[e.From]; c != nil {
			pos := loc[e.From]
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
	for _, e := range out {
		if c := r.Changes[e.To]; c != nil {
			pos := loc[e.To]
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
	return incoming, outgoing
}
