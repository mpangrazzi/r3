package tui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

// fourFuncs has one Change per function: Theme a has A and B, Theme c has C and D.
var fourFuncs = apptest.PR{
	Number: 7,
	Base: map[string]string{
		"a/a.go": "package p\n\nfunc A() int {\n\treturn 1\n}\n\nfunc B() int {\n\treturn 1\n}\n",
		"c/c.go": "package p\n\nfunc C() int {\n\treturn 1\n}\n\nfunc D() int {\n\treturn 1\n}\n",
	},
	Head: map[string]string{
		"a/a.go": "package p\n\nfunc A() int {\n\treturn 2\n}\n\nfunc B() int {\n\treturn 2\n}\n",
		"c/c.go": "package p\n\nfunc C() int {\n\treturn 2\n}\n\nfunc D() int {\n\treturn 2\n}\n",
	},
}

func reviewedFile(h *apptest.Harness) string {
	return filepath.Join(h.Home, "Library", "Application Support", "r3", "reviewed", "acme", "widgets", "7.json")
}

func TestReviewedMarksSurviveForcePushOnlyForUnchangedChanges(t *testing.T) {
	h := apptest.New(t, fourFuncs)
	s := h.Open("7", 100, 30)
	s.Keys("n", "x", "n", "x", "n", "x") // marks A, B, C (tree order), D stays
	expect(t, s.Frame(), []string{"3/4 reviewed"}, nil)

	h.MoveHead(map[string]string{ // A unchanged; B and C edited; D unchanged
		"a/a.go": "package p\n\nfunc A() int {\n\treturn 2\n}\n\nfunc B() int {\n\treturn 3\n}\n",
		"c/c.go": "package p\n\nfunc C() int {\n\treturn 3\n}\n\nfunc D() int {\n\treturn 2\n}\n",
	})
	if err := os.RemoveAll(filepath.Join(h.Home, "Library", "Caches", "r3")); err != nil {
		t.Fatal(err)
	}
	s2 := h.Open("7", 100, 30)
	expect(t, s2.Frame(), []string{"1/4 reviewed"}, nil)
}

func TestReviewedMarksPersistAndNextWraps(t *testing.T) {
	h := apptest.New(t, fourFuncs)
	s := h.Open("7", 100, 30)
	s.Keys("n", "x")
	if b, err := os.ReadFile(reviewedFile(h)); err != nil || !strings.Contains(string(b), `"`) {
		t.Fatalf("no marks on disk: %v %q", err, b)
	}
	s2 := h.Open("7", 100, 30)
	expect(t, s2.Frame(), []string{"1/4 reviewed", "✓"}, nil)

	s2.Keys("n", "x", "n", "x", "n", "x", "n")
	expect(t, s2.Frame(), []string{"4/4 reviewed", "all reviewed"}, nil)
	s2.Keys("N") // everything reviewed: still reports it
	expect(t, s2.Frame(), []string{"all reviewed"}, nil)
}

func TestNextUnreviewedWrapsAroundAndKeepsSearchPrecedence(t *testing.T) {
	h := apptest.New(t, fourFuncs)
	s := h.Open("7", 100, 30)
	s.Keys("n", "n", "n", "n", "x") // on D, the last Change
	s.Keys("n")                     // wraps to A
	expect(t, s.Frame(), []string{"▶     A"}, nil)

	s.Keys("/", "D", "enter") // a kept search owns n
	s.Keys("n")
	expect(t, s.Frame(), []string{"/D · "}, nil)
}

func TestNewSinceLastReviewFilterHidesReviewedAndEmptyThemes(t *testing.T) {
	h := apptest.New(t, fourFuncs)
	s := h.Open("7", 100, 30)
	s.Keys("n", "x", "n", "x") // A and B: all of a.go
	s.Keys("u")
	expect(t, s.Frame(), []string{"new only", "c  2"}, []string{"▾ a", "    A ", "    B "})
	s.Keys("u")
	expect(t, s.Frame(), []string{"a  2"}, []string{"new only"})
}

func TestMarksWaitForSymbols(t *testing.T) {
	h := apptest.New(t, fourFuncs)
	s, err := h.Start("7", 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	for !strings.Contains(s.Frame(), "PR Map · ") {
		if !s.Step() {
			t.Fatal("map never appeared")
		}
	}
	s.Keys("tab", "j", "x")
	expect(t, s.Frame(), []string{"waiting for symbols"}, []string{"reviewed"})
	if _, err := os.Stat(reviewedFile(h)); err == nil {
		t.Error("a mark was written against a hunk-pass ID")
	}
}
