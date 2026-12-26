package app_test

import (
	"reflect"
	"testing"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
)

func TestPlaceThreadsMatchesPlaceAllThreads(t *testing.T) {
	c1 := &analysis.Change{
		ID:   "c1",
		File: "pkg/a.go",
		Lines: []analysis.Line{
			{Kind: ' ', Old: 10, New: 10},
			{Kind: '+', New: 11},
		},
	}
	c2 := &analysis.Change{
		ID:   "c2",
		File: "pkg/a.go",
		Lines: []analysis.Line{
			{Kind: '-', Old: 15},
			{Kind: '+', New: 15},
		},
	}
	cOther := &analysis.Change{
		ID:   "c3",
		File: "pkg/b.go",
		Lines: []analysis.Line{
			{Kind: '+', New: 1},
		},
	}
	cAbsent := &analysis.Change{
		ID:   "c-absent",
		File: "pkg/a.go",
		Lines: []analysis.Line{
			{Kind: '+', New: 13},
		},
	}
	r := &analysis.Review{
		Themes: []analysis.Theme{
			{Title: "b", ChangeIDs: []string{"c3"}},
			{Title: "a", ChangeIDs: []string{"c2", "c1"}},
		},
		Changes: map[string]*analysis.Change{
			"c1": c1,
			"c2": c2,
			"c3": cOther,
		},
	}
	threads := []github.Thread{
		{ID: "exact-c1", Path: "pkg/a.go", Side: "RIGHT", Line: 11},
		{ID: "exact-c2-left", Path: "pkg/a.go", Side: "LEFT", Line: 15},
		// Distance 2 from both c1 (New 11) and c2 (New 15); c1 wins by ID.
		{ID: "tie-elsewhere", Path: "pkg/a.go", Side: "RIGHT", Line: 13},
		{ID: "far-c2", Path: "pkg/a.go", Side: "RIGHT", Line: 40},
		{ID: "other-file", Path: "pkg/b.go", Side: "RIGHT", Line: 1},
		{ID: "unmatched-file", Path: "pkg/none.go", Side: "RIGHT", Line: 1},
	}

	all := app.PlaceAllThreads(r, threads)
	for _, c := range []*analysis.Change{c1, c2, cOther, cAbsent} {
		got := app.PlaceThreads(r, threads, c)
		want := all[c.ID]
		if !reflect.DeepEqual(got, want) {
			t.Errorf("PlaceThreads(%s) = %#v, want %#v", c.ID, got, want)
		}
	}

	if got := app.PlaceThreads(nil, threads, c1); got.Count() != 0 {
		t.Errorf("nil review returned %#v", got)
	}
	if got := app.PlaceThreads(r, threads, nil); got.Count() != 0 {
		t.Errorf("nil change returned %#v", got)
	}
	if got := app.PlaceThreads(r, nil, c1); got.Count() != 0 {
		t.Errorf("empty threads returned %#v", got)
	}
}
