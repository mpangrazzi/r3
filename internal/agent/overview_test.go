package agent_test

import (
	"fmt"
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

	p := agent.OverviewJob(r, "Big refactor", strings.Repeat("why ", 50000), "/wt", "sonnet").Prompt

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
