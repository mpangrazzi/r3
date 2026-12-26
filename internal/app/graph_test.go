package app

import (
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/analysis"
)

func TestThemeSummaryAndWhyDeterministicHighlights(t *testing.T) {
	rev := &analysis.Review{
		Themes: []analysis.Theme{
			{
				Title:     "internal/web",
				ChangeIDs: []string{"c1", "c2"},
			},
			{
				Title:     "Noise",
				Noise:     true,
				ChangeIDs: []string{"c3"},
			},
			{
				Title:     "LLM Area",
				Summary:   "Custom <good>verified</good> summary.",
				Why:       "Custom <warn>edge case</warn> check.",
				ChangeIDs: []string{"c1"},
			},
		},
		Changes: map[string]*analysis.Change{
			"c1": {
				ID:     "c1",
				Symbol: "Handler",
				File:   "internal/web/server.go",
				Risk:   "auth",
				Lines: []analysis.Line{
					{Kind: '+', Text: "a"},
					{Kind: '+', Text: "b"},
					{Kind: '-', Text: "c"},
				},
				Signals: []analysis.Signal{
					{Metric: "cognitive", Before: 5, After: 20, Threshold: 15},
				},
			},
			"c2": {
				ID:     "c2",
				Symbol: "HighlightLine",
				File:   "internal/web/highlight.go",
				Lines: []analysis.Line{
					{Kind: '+', Text: "d"},
				},
			},
			"c3": {
				ID:     "c3",
				Symbol: "go.sum",
				File:   "go.sum",
				Noise:  "lockfile",
				Lines:  []analysis.Line{{Kind: '+', Text: "x"}},
			},
		},
	}

	gotSum := ThemeSummary(rev, 0)
	for _, want := range []string{"**2 changes**", "**2 files**", "<good>+3</good>", "<risk>-1</risk>", "**Handler**", "**HighlightLine**"} {
		if !strings.Contains(gotSum, want) {
			t.Errorf("ThemeSummary(0) = %q, missing %q", gotSum, want)
		}
	}

	gotWhy := ThemeWhy(rev, 0)
	for _, want := range []string{"<risk>auth</risk>", "**Handler**", "<warn>1 signal over threshold</warn>"} {
		if !strings.Contains(gotWhy, want) {
			t.Errorf("ThemeWhy(0) = %q, missing %q", gotWhy, want)
		}
	}

	if got := ThemeWhy(rev, 1); got != "" {
		t.Errorf("ThemeWhy(noise) = %q, want empty", got)
	}
	if got := ThemeSummary(rev, 2); got != "Custom <good>verified</good> summary." {
		t.Errorf("ThemeSummary(LLM) = %q", got)
	}
	if got := ThemeWhy(rev, 2); got != "Custom <warn>edge case</warn> check." {
		t.Errorf("ThemeWhy(LLM) = %q", got)
	}
}
