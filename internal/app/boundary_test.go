package app_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
)

// TestAppHasNoUIPackageImports guarantees internal/app stays UI-agnostic so a
// native frontend can drive it without pulling in terminal/TUI dependencies.
func TestAppHasNoUIPackageImports(t *testing.T) {
	forbidden := []string{
		"charm.land/",
		"github.com/charmbracelet/",
		"github.com/alecthomas/chroma",
		"github.com/mpangrazzi/r3/internal/tui",
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, e.Name(), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", e.Name(), err)
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			for _, bad := range forbidden {
				if strings.HasPrefix(p, bad) {
					t.Errorf("%s imports UI package %q", e.Name(), p)
				}
			}
		}
	}
}

func TestDraftToReviewFencesSuggestions(t *testing.T) {
	sug := "```go\nreturn 1\n```\n"
	d := app.Draft{Comments: []app.DraftComment{
		{Path: "a.go", Side: "RIGHT", Start: 2, Line: 4, Body: "use 1", Suggestion: &sug},
	}}
	cs := d.ToReview()
	if len(cs) != 1 {
		t.Fatalf("got %d comments, want 1", len(cs))
	}
	if cs[0].StartLine != 2 || cs[0].Line != 4 || cs[0].StartSide != "RIGHT" {
		t.Errorf("unexpected range: %+v", cs[0])
	}
	if !strings.Contains(cs[0].Body, "````suggestion\n"+sug+"````") {
		t.Errorf("fence did not outgrow inner backticks: %q", cs[0].Body)
	}
}

func TestPlaceThreadsAndFindHits(t *testing.T) {
	c := &analysis.Change{
		ID:     "c1",
		File:   "pkg/a.go",
		Symbol: "Alpha",
		Lines: []analysis.Line{
			{Kind: '+', New: 10, Text: "return needle"},
		},
	}
	r := &analysis.Review{
		Themes:  []analysis.Theme{{Title: "pkg", ChangeIDs: []string{"c1"}}},
		Changes: map[string]*analysis.Change{"c1": c},
	}
	pl := app.PlaceThreads(r, []github.Thread{
		{Path: "pkg/a.go", Side: "RIGHT", Line: 10},
		{Path: "pkg/a.go", Side: "RIGHT", Line: 99},
	}, c)
	if len(pl.At[0]) != 1 || len(pl.Elsewhere) != 1 || pl.Count() != 2 {
		t.Errorf("unexpected placement: %+v", pl)
	}
	hits := app.FindHits(r, "needle")
	if len(hits) != 1 || hits[0] != (app.SearchHit{Theme: 0, Change: 0, Line: 0}) {
		t.Errorf("unexpected hits: %+v", hits)
	}
}

func TestContextSpansReadsWorktree(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\nthree\nfour\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := &analysis.Change{
		File:  "a.txt",
		Lines: []analysis.Line{{Kind: '+', New: 3, Text: "three"}},
	}
	fill := app.ContextSpans(dir, c, 2)
	if len(fill) != 2 || len(fill[0]) != 2 || len(fill[1]) != 1 {
		t.Fatalf("unexpected context spans: %+v", fill)
	}
}
