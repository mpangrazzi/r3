package agent_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/analysis"
)

func TestDigestOfAThousandChangesStaysUnderTheCapAndSaysItIsTruncated(t *testing.T) {
	r := &analysis.Review{Changes: map[string]*analysis.Change{}}
	for ti := range 10 {
		th := analysis.Theme{Title: fmt.Sprintf("pkg%d", ti)}
		for ci := range 100 {
			c := &analysis.Change{ID: fmt.Sprintf("id%03d-%02d", ti, ci), Symbol: fmt.Sprintf("F%d_%d", ti, ci), File: fmt.Sprintf("pkg%d/f.go", ti), Kind: "modified"}
			for l := range 40 {
				c.Lines = append(c.Lines, analysis.Line{Kind: '+', New: l + 1, Text: strings.Repeat("x := compute(y) ", 8)})
			}
			r.Changes[c.ID] = c
			th.ChangeIDs = append(th.ChangeIDs, c.ID)
		}
		r.Themes = append(r.Themes, th)
	}
	r.Themes = append(r.Themes, analysis.Theme{Title: "Noise", Noise: true, ChangeIDs: []string{"lockfile"}})
	r.Changes["lockfile"] = &analysis.Change{ID: "lockfile", File: "go.sum", Kind: "modified"}
	r.Changes["id000-00"].Signals = []analysis.Signal{{Metric: "cyclomatic", Before: 8, After: 17, Threshold: 15}, {Metric: "params", After: 2, Threshold: 8}}

	j, _, _ := agent.OverviewJob(r, "Big refactor", strings.Repeat("why ", 50000), "/wt", "sonnet")
	p := j.Prompt

	if tokens := len(p) / 4; tokens > agent.MaxDigestTokens {
		t.Errorf("digest is about %d tokens, over the cap of %d", tokens, agent.MaxDigestTokens)
	}
	if !strings.Contains(p, "truncated") {
		t.Error("digest does not say it was truncated")
	}
	if !strings.Contains(p, "## id000-00 F0_0") || strings.Contains(p, "id009-99") || strings.Contains(p, "lockfile") {
		t.Error("want the highest-ranked Changes kept, the lowest dropped and Noise left out")
	}
	if !strings.Contains(p, "signals: cyclomatic 8→17 (over 15), params 0→2 (limit 8)") {
		t.Error("digest lacks the Change's Signals")
	}
}

func TestDigestJobReportsHowManyChangesDidNotFit(t *testing.T) {
	r := &analysis.Review{Changes: map[string]*analysis.Change{}}
	th := analysis.Theme{Title: "pkg"}
	for i := range 500 {
		c := &analysis.Change{ID: fmt.Sprintf("id%03d", i), Symbol: "F", File: "p/f.go", Kind: "modified"}
		for l := range 30 {
			c.Lines = append(c.Lines, analysis.Line{Kind: '+', New: l + 1, Text: strings.Repeat("x := compute(y) ", 8)})
		}
		r.Changes[c.ID] = c
		th.ChangeIDs = append(th.ChangeIDs, c.ID)
	}
	r.Themes = []analysis.Theme{th}
	_, omitted, total := agent.OverviewJob(r, "t", "", "/wt", "sonnet")
	if total != 500 || omitted == 0 || omitted >= 500 {
		t.Errorf("total, omitted = %d, %d", total, omitted)
	}
	if _, omitted, _ := agent.OverviewJob(&analysis.Review{Changes: map[string]*analysis.Change{}}, "t", "", "/wt", "sonnet"); omitted != 0 {
		t.Errorf("empty digest omits %d", omitted)
	}
}

func TestApplyPutsUnplacedChangesWithTheirDirectorySiblings(t *testing.T) {
	mk := func(id, file string) *analysis.Change {
		return &analysis.Change{ID: id, Symbol: id, File: file, Kind: "modified"}
	}
	r := &analysis.Review{Changes: map[string]*analysis.Change{}}
	th := analysis.Theme{Title: "all"}
	for _, c := range []*analysis.Change{mk("a1", "x/a.go"), mk("a2", "x/b.go"), mk("b1", "y/a.go"), mk("a3", "x/c.go"), mk("z1", "z/z.go")} {
		r.Changes[c.ID] = c
		th.ChangeIDs = append(th.ChangeIDs, c.ID)
	}
	r.Themes = []analysis.Theme{th}
	var g agent.OverviewResult
	g.Themes = append(g.Themes, struct {
		Title     string   `json:"title"`
		Why       string   `json:"why"`
		ChangeIDs []string `json:"change_ids"`
	}{"X side", "w", []string{"a1", "a2"}}, struct {
		Title     string   `json:"title"`
		Why       string   `json:"why"`
		ChangeIDs []string `json:"change_ids"`
	}{"Y side", "w", []string{"b1"}})

	out := g.Apply(r)
	got := map[string][]string{}
	for _, t := range out.Themes {
		got[t.Title] = t.ChangeIDs
	}
	if !slices.Contains(got["X side"], "a3") {
		t.Errorf("a3 should join its directory siblings: %v", got)
	}
	if !slices.Equal(got["Other"], []string{"z1"}) {
		t.Errorf("only the Change with no placed sibling is Other: %v", got)
	}
}
