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

func TestThemeSummaryAndWhyEdgeCasesAndSanitization(t *testing.T) {
	if got := ThemeSummary(nil, 0); got != "" {
		t.Errorf("ThemeSummary(nil, 0) = %q, want empty", got)
	}
	if got := ThemeWhy(nil, 0); got != "" {
		t.Errorf("ThemeWhy(nil, 0) = %q, want empty", got)
	}

	longSym := "func handleVeryLongRawGitHunkHeaderNameWithTrailingComments // extra commentary here"
	rev := &analysis.Review{
		Themes: []analysis.Theme{
			{Title: "AddOnly", ChangeIDs: []string{"add", "missing"}},
			{Title: "DelOnly", ChangeIDs: []string{"del"}},
			{Title: "Zero", ChangeIDs: []string{"zero"}},
			{Title: "Dirty", ChangeIDs: []string{"ws", "markup", "long"}},
			{Title: "Noisy", Noise: true, ChangeIDs: []string{"add"}},
			{Title: "Many", ChangeIDs: []string{"m1", "m2", "m3", "m4"}},
		},
		Changes: map[string]*analysis.Change{
			"add": {
				ID:     "add",
				Symbol: "AddFn",
				File:   "a.go",
				Lines:  []analysis.Line{{Kind: '+', Text: "x"}},
			},
			"del": {
				ID:     "del",
				Symbol: "DelFn",
				File:   "d.go",
				Lines:  []analysis.Line{{Kind: '-', Text: "x"}},
			},
			"zero": {
				ID:     "zero",
				Symbol: "ZeroFn",
				File:   "z.go",
				Lines:  []analysis.Line{{Kind: ' ', Text: "x"}},
			},
			"ws": {
				ID:     "ws",
				Symbol: "   \t  ",
				File:   "w.go",
				Risk:   "auth",
				Lines:  []analysis.Line{{Kind: '+', Text: "x"}},
			},
			"markup": {
				ID:     "markup",
				Symbol: "  call(**kwargs) <risk>boom</risk> <good>ok</good> <warn>hi</warn>  ",
				File:   "m.go",
				Risk:   "auth",
				Lines:  []analysis.Line{{Kind: '+', Text: "x"}},
				Signals: []analysis.Signal{
					{Metric: "cognitive", Before: 1, After: 20, Threshold: 15},
				},
			},
			"long": {
				ID:     "long",
				Symbol: longSym,
				File:   "l.go",
				Lines:  []analysis.Line{{Kind: '+', Text: "x"}},
			},
			"m1": {
				ID: "m1", Symbol: "One", File: "1.go", Risk: "auth",
				Signals: []analysis.Signal{{Metric: "cognitive", Before: 1, After: 20, Threshold: 15}},
			},
			"m2": {
				ID: "m2", Symbol: "Two", File: "2.go", Risk: "auth",
				Signals: []analysis.Signal{{Metric: "cognitive", Before: 1, After: 20, Threshold: 15}},
			},
			"m3": {
				ID: "m3", Symbol: "Three", File: "3.go", Risk: "sql",
				Signals: []analysis.Signal{{Metric: "length", Before: 10, After: 100, Threshold: 50}},
			},
			"m4": {
				ID: "m4", Symbol: "Four", File: "4.go", Risk: "auth",
				Signals: []analysis.Signal{{Metric: "nesting", Before: 1, After: 6, Threshold: 4}},
			},
		},
	}

	for _, idx := range []int{-1, len(rev.Themes)} {
		if got := ThemeSummary(rev, idx); got != "" {
			t.Errorf("ThemeSummary(rev, %d) = %q, want empty", idx, got)
		}
		if got := ThemeWhy(rev, idx); got != "" {
			t.Errorf("ThemeWhy(rev, %d) = %q, want empty", idx, got)
		}
	}

	addSum := ThemeSummary(rev, 0)
	if !strings.Contains(addSum, "<good>+1</good>") || strings.Contains(addSum, "<risk>") || !strings.Contains(addSum, "**AddFn**") {
		t.Errorf("ThemeSummary(AddOnly) = %q", addSum)
	}
	delSum := ThemeSummary(rev, 1)
	if !strings.Contains(delSum, "<risk>-1</risk>") || strings.Contains(delSum, "<good>") {
		t.Errorf("ThemeSummary(DelOnly) = %q", delSum)
	}
	zeroSum := ThemeSummary(rev, 2)
	if !strings.Contains(zeroSum, "+0 -0") {
		t.Errorf("ThemeSummary(Zero) = %q", zeroSum)
	}

	dirtySum := ThemeSummary(rev, 3)
	for _, bad := range []string{"****", "**kwargs", "<risk>", "</risk>", "<warn>", "</warn>", "<good>ok", "</good> ", "// extra commentary"} {
		if strings.Contains(dirtySum, bad) {
			t.Errorf("ThemeSummary(Dirty) leaked %q in %q", bad, dirtySum)
		}
	}
	if strings.Count(dirtySum, "<good>") != 1 || strings.Count(dirtySum, "</good>") != 1 {
		t.Errorf("ThemeSummary(Dirty) unexpected <good> tag count in %q", dirtySum)
	}
	if !strings.Contains(dirtySum, "…") {
		t.Errorf("ThemeSummary(Dirty) expected truncated long symbol in %q", dirtySum)
	}
	if !strings.Contains(dirtySum, "led by **call(kwargs) boom ok hi**, **func handleVeryLongRawGitHunkHeaderNameWithTrai…**.") {
		t.Errorf("ThemeSummary(Dirty) unexpected sanitized symbols in %q", dirtySum)
	}

	dirtyWhy := ThemeWhy(rev, 3)
	for _, bad := range []string{"****", "**kwargs", "<good>", "</good>", "<risk>boom", "<warn>hi"} {
		if strings.Contains(dirtyWhy, bad) {
			t.Errorf("ThemeWhy(Dirty) leaked %q in %q", bad, dirtyWhy)
		}
	}
	if strings.Count(dirtyWhy, "<risk>") != 1 || strings.Count(dirtyWhy, "</risk>") != 1 || strings.Count(dirtyWhy, "<warn>") != 1 || strings.Count(dirtyWhy, "</warn>") != 1 {
		t.Errorf("ThemeWhy(Dirty) unexpected tag count in %q", dirtyWhy)
	}
	if !strings.Contains(dirtyWhy, "in **call(kwargs) boom ok hi**") {
		t.Errorf("ThemeWhy(Dirty) unexpected sanitized symbol in %q", dirtyWhy)
	}

	noiseSum := ThemeSummary(rev, 4)
	if strings.Contains(noiseSum, "led by") || strings.Contains(noiseSum, "AddFn") {
		t.Errorf("ThemeSummary(Noisy) should omit symbols, got %q", noiseSum)
	}

	manyWhy := ThemeWhy(rev, 5)
	if !strings.Contains(manyWhy, "**One**, **Two** and 2 more") {
		t.Errorf("ThemeWhy(Many) missing overflow count in %q", manyWhy)
	}
	if strings.Count(manyWhy, "and 2 more") != 2 {
		t.Errorf("ThemeWhy(Many) expected overflow count for both risk and signals in %q", manyWhy)
	}
}
