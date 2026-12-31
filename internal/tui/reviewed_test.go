package tui_test

import (
	"os"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/apptest"
	"github.com/mpangrazzi/r3/internal/store"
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

func reviewedFile(_ *apptest.Harness) string {
	return stateFile("reviewed", "acme", "widgets", "7.json")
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
	if err := os.RemoveAll(cacheDir(t)); err != nil {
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

// A moved check is not what the Reviewer read, though its lines are the same.
func TestAReviewedMarkClearsWhenTheEditMoves(t *testing.T) {
	del := func(before, after string) map[string]string {
		return map[string]string{"d.go": "package p\n\nfunc Delete(u User, id string) error {\n\tlog(id)\n" + before + "\tif err := db.Drop(id); err != nil {\n\t\treturn err\n\t}\n" + after + "\treturn nil\n}\n"}
	}
	const check = "\tif !u.Admin { return errDenied }\n"
	for name, pr := range map[string]struct{ base, head, moved map[string]string }{
		"in code":     {del("", ""), del(check, ""), del("", check)},
		"in a binary": {map[string]string{"tool.wasm": "\x00base"}, map[string]string{"tool.wasm": "\x00good"}, map[string]string{"tool.wasm": "\x00evil"}},
	} {
		h := apptest.New(t, apptest.PR{Number: 7, Base: pr.base, Head: pr.head})
		s := h.Open("7", 120, 30)
		s.Keys("n", "x")
		expect(t, s.Frame(), []string{"1/1 reviewed", "✓"}, []string{"↻"})

		h.MoveHead(pr.moved)
		s = h.Open("7", 120, 30)
		s.Keys("n", "l")
		expect(t, s.Frame(), []string{"0/1 reviewed", "↻ changed since you reviewed it"}, []string{"✓"})
		s.Keys("h", "x")
		expect(t, s.Frame(), []string{"1/1 reviewed", "✓"}, []string{"↻"})
		if t.Failed() {
			t.Fatal(name)
		}
	}
}

func TestAChangeEditedSinceItWasReviewedSaysSo(t *testing.T) {
	h := apptest.New(t, fourFuncs)
	s := h.Open("7", 100, 30)
	s.Keys("n", "x") // A
	h.MoveHead(map[string]string{"a/a.go": "package p\n\nfunc A() int {\n\treturn 3\n}\n\nfunc B() int {\n\treturn 3\n}\n"})
	s = h.Open("7", 100, 30)
	expect(t, s.Frame(), []string{"0/4 reviewed", "A  ↻", "B "}, []string{"B  ↻", "✓"})
}

// Marks from an r3 that kept only IDs still count, and from then on follow
// where their Change is. That r3 can still read the file.
func TestMarksFromAnOlderR3AreTrustedAndGetAPlace(t *testing.T) {
	h := apptest.New(t, fourFuncs)
	s := h.Open("7", 100, 30)
	s.Keys("n", "x")
	var f app.ReviewedFile
	if err := store.ReadJSON(reviewedFile(h), &f); err != nil || len(f.IDs) != 1 || f.Marks[f.IDs[0]].Place == "" {
		t.Fatalf("marks on disk: %+v, %v", f, err)
	}
	place := f.Marks[f.IDs[0]]
	f.Marks = nil
	if err := store.WriteJSON(reviewedFile(h), f); err != nil {
		t.Fatal(err)
	}
	expect(t, h.Open("7", 100, 30).Frame(), []string{"1/4 reviewed", "✓"}, []string{"↻"})
	if err := store.ReadJSON(reviewedFile(h), &f); err != nil || f.Marks[f.IDs[0]] != place {
		t.Errorf("not stamped: %+v, %v", f, err)
	}
}
