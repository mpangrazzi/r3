package analysis_test

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/analysis"
)

const twoDirs = `diff --git a/pkg/a.go b/pkg/a.go
index 1111111..2222222 100644
--- a/pkg/a.go
+++ b/pkg/a.go
@@ -2,3 +2,3 @@ package pkg
 func A() int {
-	return 1
+	return 2
 }
@@ -20,2 +20,3 @@ func B() {
 	x := 1
+	y := 2
 	_ = x
diff --git a/README.md b/README.md
new file mode 100644
index 0000000..3333333
--- /dev/null
+++ b/README.md
@@ -0,0 +1 @@
+hello
diff --git a/old/gone.txt b/old/gone.txt
deleted file mode 100644
index 4444444..0000000
--- a/old/gone.txt
+++ /dev/null
@@ -1 +0,0 @@
-bye
diff --git a/pkg/old.go b/pkg/new.go
similarity index 100%
rename from pkg/old.go
rename to pkg/new.go
diff --git a/img/logo.png b/img/logo.png
index 5555555..6666666 100644
Binary files a/img/logo.png and b/img/logo.png differ
`

type change struct{ Symbol, File, Kind string }

func TestEveryHunkIsAChangeInItsDirectorysTheme(t *testing.T) {
	r, err := analysis.Analyze(twoDirs, analysis.Input{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]change{}
	for _, th := range r.Themes {
		for _, id := range th.ChangeIDs {
			c := r.Changes[id]
			got[th.Title] = append(got[th.Title], change{c.Symbol, c.File, c.Kind})
		}
	}
	want := map[string][]change{
		"(root)": {{"README.md:1", "README.md", "added"}},
		"img":    {{"logo.png", "img/logo.png", "modified"}},
		"old":    {{"gone.txt:1", "old/gone.txt", "deleted"}},
		"pkg": {
			{"a.go:2 package pkg", "pkg/a.go", "modified"},
			{"a.go:20 func B() {", "pkg/a.go", "modified"},
		},
		"Noise": {{"new.go", "pkg/new.go", "renamed"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("themes:\n got %v\nwant %v", got, want)
	}
	var titles []string
	for _, th := range r.Themes {
		titles = append(titles, th.Title)
	}
	if strings.Join(titles, ",") != "pkg,img,(root),old,Noise" {
		t.Errorf("theme order %v", titles)
	}
	if len(r.Changes) != 6 {
		t.Errorf("want 6 Changes, got %d", len(r.Changes))
	}
}

func TestChangeLinesCarryBothLineNumbers(t *testing.T) {
	r, err := analysis.Analyze(twoDirs, analysis.Input{})
	if err != nil {
		t.Fatal(err)
	}
	c := r.Changes[r.Themes[0].ChangeIDs[1]]
	want := []analysis.Line{
		{Kind: ' ', Old: 20, New: 20, Text: "\tx := 1"},
		{Kind: '+', New: 21, Text: "\ty := 2"},
		{Kind: ' ', Old: 21, New: 22, Text: "\t_ = x"},
	}
	if !reflect.DeepEqual(c.Lines, want) {
		t.Errorf("lines:\n got %+v\nwant %+v", c.Lines, want)
	}
}

func hunk(at int, added string) string {
	return "diff --git a/f.go b/f.go\nindex 1111111..2222222 100644\n--- a/f.go\n+++ b/f.go\n" +
		"@@ -" + strconv.Itoa(at) + ",1 +" + strconv.Itoa(at) + ",2 @@\n ctx\n+" + added + "\n"
}

func TestChangeIDIsAContentHash(t *testing.T) {
	id := func(diff string) string {
		r, err := analysis.Analyze(diff, analysis.Input{})
		if err != nil {
			t.Fatal(err)
		}
		return r.Themes[0].ChangeIDs[0]
	}
	if id(hunk(1, "x")) != id(hunk(5, "x")) {
		t.Error("moving a hunk changed its ID")
	}
	if id(hunk(1, "x")) == id(hunk(1, "y")) {
		t.Error("editing a hunk kept its ID")
	}

	twice := hunk(1, "x") + "@@ -5,1 +6,2 @@\n ctx\n+x\n"
	r, err := analysis.Analyze(twice, analysis.Input{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Changes) != 2 || len(r.Themes[0].ChangeIDs) != 2 {
		t.Errorf("identical hunks must both be listed, got %d Changes", len(r.Changes))
	}
}

func TestDiffLinesAreTheLinesOfEachHunk(t *testing.T) {
	diff := "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,3 +1,4 @@\n x\n-y\n+y2\n+y3\n z\n" +
		"diff --git a/gone.go b/gone.go\ndeleted file mode 100644\n--- a/gone.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-bye\n" +
		"diff --git a/was.go b/is.go\nsimilarity index 90%\nrename from was.go\nrename to is.go\n--- a/was.go\n+++ b/is.go\n@@ -7 +7 @@\n-a\n+b\n"
	got, err := analysis.DiffLines(diff)
	if err != nil {
		t.Fatal(err)
	}
	set := func(ns ...int) map[int]bool {
		m := map[int]bool{}
		for _, n := range ns {
			m[n] = true
		}
		return m
	}
	want := map[string]analysis.FileLines{
		"a.go":    {Old: "a.go", Left: set(1, 2, 3), Right: set(1, 2, 3, 4)},
		"gone.go": {Old: "gone.go", Left: set(1), Right: set()},
		"is.go":   {Old: "was.go", Left: set(7), Right: set(7)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("DiffLines = %v, want %v", got, want)
	}
}

func TestLineMapFollowsLines(t *testing.T) {
	diff := "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -0,0 +1,2 @@\n+n\n+n\n@@ -3 +5 @@\n-c\n+C\n@@ -5,2 +6,0 @@\n-e\n-f\n@@ -8,0 +9 @@\n+n\n"
	at, err := analysis.LineMap(diff)
	if err != nil {
		t.Fatal(err)
	}
	for line, want := range map[int]int{1: 3, 2: 4, 3: 0, 4: 6, 5: 0, 6: 0, 7: 7, 8: 8, 9: 10} {
		if got := at(line); got != want {
			t.Errorf("line %d went to %d, want %d", line, got, want)
		}
	}
	if at, err = analysis.LineMap(""); err != nil || at(5) != 5 {
		t.Errorf("an unchanged file: %v", err)
	}
}
