package analysis

import (
	"testing"
)

func TestBuildGraphFindsCallsAndTestsAcrossThemes(t *testing.T) {
	r := &Review{
		Themes: []Theme{
			{Title: "api", ChangeIDs: []string{"c_api"}},
			{Title: "core", ChangeIDs: []string{"c_core"}},
			{Title: "tests", ChangeIDs: []string{"c_test"}},
		},
		Changes: map[string]*Change{
			"c_api": {
				ID:     "c_api",
				Symbol: "HandleRequest",
				File:   "api/handler.go",
				Lines:  []Line{{Kind: '+', New: 10, Text: "\treturn ComputeScore(req)"}},
			},
			"c_core": {
				ID:     "c_core",
				Symbol: "ComputeScore",
				File:   "core/score.go",
				Lines:  []Line{{Kind: '+', New: 5, Text: "func ComputeScore(r Req) int { return 1 }"}},
			},
			"c_test": {
				ID:     "c_test",
				Symbol: "TestComputeScore",
				File:   "core/score_test.go",
				Lines:  []Line{{Kind: '+', New: 8, Text: "\tif ComputeScore(nil) != 1 { t.Fatal() }"}},
			},
		},
	}

	BuildGraph(r)

	in, out := r.RelatedChanges("c_core")
	if len(in) != 2 || len(out) != 0 {
		t.Fatalf("expected 2 incoming and 0 outgoing on c_core, got in=%+v out=%+v", in, out)
	}

	tIn, tOut := r.RelatedThemes(1)
	if len(tIn) != 2 || len(tOut) != 0 {
		t.Fatalf("expected 2 incoming theme edges to core, got in=%+v out=%+v", tIn, tOut)
	}
	if tIn[0].Label != "calls ComputeScore" {
		t.Errorf("got label %q, want %q", tIn[0].Label, "calls ComputeScore")
	}
	if tIn[1].Label != "tests ComputeScore" {
		t.Errorf("got label %q, want %q", tIn[1].Label, "tests ComputeScore")
	}
}

func TestRebuildThemeEdgesMergesSemanticConnections(t *testing.T) {
	r := &Review{
		Themes: []Theme{
			{Title: "A", ChangeIDs: []string{"c1"}},
			{Title: "B", ChangeIDs: []string{"c2"}},
		},
		Changes: map[string]*Change{
			"c1": {ID: "c1", Symbol: "Caller", File: "a/a.go", Lines: []Line{{Kind: '+', New: 1, Text: "Callee()"}}},
			"c2": {ID: "c2", Symbol: "Callee", File: "b/b.go", Lines: []Line{{Kind: '+', New: 1, Text: "func Callee() {}"}}},
		},
	}
	BuildGraph(r)
	RebuildThemeEdges(r, []ThemeEdge{{From: 0, To: 1, Label: "validates input before calling"}})
	if len(r.ThemeEdges) != 1 {
		t.Fatalf("expected 1 merged theme edge, got %+v", r.ThemeEdges)
	}
	e := r.ThemeEdges[0]
	if !e.Semantic || e.Label != "validates input before calling" || len(e.Symbols) != 1 || e.Symbols[0] != "Callee" {
		t.Errorf("unexpected merged edge: %+v", e)
	}
}

func TestBuildGraphUpgradesReferencesToCallsAndSkipsDeletedQuota(t *testing.T) {
	lines := make([]Line, 0, 90)
	for range 85 {
		lines = append(lines, Line{Kind: '-', Old: 1, Text: "old line"})
	}
	lines = append(lines,
		Line{Kind: '+', New: 1, Text: "// mentions Helper first"},
		Line{Kind: '+', New: 2, Text: "Helper()"},
	)
	r := &Review{
		Themes: []Theme{
			{Title: "a", ChangeIDs: []string{"c1"}},
			{Title: "b", ChangeIDs: []string{"c2"}},
		},
		Changes: map[string]*Change{
			"c1": {ID: "c1", Symbol: "Caller", File: "a/a.go", Lines: lines},
			"c2": {ID: "c2", Symbol: "Helper", File: "b/b.go", Lines: []Line{{Kind: '+', New: 1, Text: "func Helper() {}"}}},
		},
	}
	BuildGraph(r)
	if len(r.ChangeEdges) != 1 || r.ChangeEdges[0].Kind != "calls" {
		t.Fatalf("expected 1 upgraded calls edge past 85 deleted lines, got %+v", r.ChangeEdges)
	}
}
