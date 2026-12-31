package app

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/repo"
	"github.com/mpangrazzi/r3/internal/store"
)

func TestSuggestionTarget(t *testing.T) {
	c := &analysis.Change{
		File: "widget/size.go",
		Lines: []analysis.Line{
			{Kind: '-', Old: 4, Text: "old line"},
			{Kind: '+', New: 4, Text: "new line 1"},
			{Kind: '+', New: 5, Text: "new line 2"},
		},
	}

	d, orig, msg := SuggestionTarget(c, 1, 1)
	if msg != "" {
		t.Fatalf("unexpected error: %s", msg)
	}
	if d.Path != "widget/size.go" || d.Side != "RIGHT" || d.Line != 4 || d.Start != 0 || orig != "new line 1" {
		t.Errorf("single-line suggestion target = %+v orig=%q", d, orig)
	}

	d, orig, msg = SuggestionTarget(c, 1, 2)
	if msg != "" {
		t.Fatalf("unexpected error: %s", msg)
	}
	if d.Start != 4 || d.Line != 5 || orig != "new line 1\nnew line 2" {
		t.Errorf("range suggestion target = %+v orig=%q", d, orig)
	}

	_, _, msg = SuggestionTarget(c, 0, 1)
	if !strings.Contains(msg, "RIGHT") {
		t.Errorf("expected RIGHT-side rejection for deleted line, got %q", msg)
	}
}

func TestSuggestionBlockFormatting(t *testing.T) {
	code := "return 42"
	d := DraftComment{Body: "Use 42", Suggestion: &code}
	got := SuggestionBlock(d)
	want := "\n\n```suggestion\nreturn 42\n```"
	if got != want {
		t.Errorf("SuggestionBlock with body = %q, want %q", got, want)
	}

	dNoBody := DraftComment{Body: "", Suggestion: &code}
	if got := SuggestionBlock(dNoBody); got != "```suggestion\nreturn 42\n```" {
		t.Errorf("SuggestionBlock without body = %q", got)
	}

	fenced := "fmt.Println(\"```\")\n"
	dFence := DraftComment{Body: "keep fence", Suggestion: &fenced}
	if got := SuggestionBlock(dFence); !strings.Contains(got, "````suggestion\n") {
		t.Errorf("expected 4-backtick fence escape, got %q", got)
	}
}

func TestSaveAndLoadDraft(t *testing.T) {
	path := filepath.Join(t.TempDir(), "draft.json")
	code := "x := 2"
	d := Draft{Comments: []DraftComment{{Path: "a.go", Side: "RIGHT", Line: 10, Body: "use 2", Suggestion: &code}}}
	if err := SaveDraft(path, d); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	loaded, err := LoadDraft(path)
	if err != nil {
		t.Fatalf("LoadDraft: %v", err)
	}
	if len(loaded.Comments) != 1 || loaded.Comments[0].Suggestion == nil || *loaded.Comments[0].Suggestion != "x := 2" {
		t.Fatalf("loaded draft mismatch: %+v", loaded)
	}
	if err := SaveDraft(path, Draft{}); err != nil {
		t.Fatalf("SaveDraft empty: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected empty draft to remove file, stat err = %v", err)
	}
}

func TestDefaultGoalUsesPRDescription(t *testing.T) {
	body := "<!-- Please fill out this template -->\n## Summary\nFixes a deadlock when two workers flush concurrently.\n\n## Checklist\n- [ ] Tests added\n"
	got := DefaultGoal("Fix worker flush", body)
	want := "Fix worker flush · Fixes a deadlock when two workers flush concurrently."
	if got != want {
		t.Errorf("DefaultGoal = %q, want %q", got, want)
	}
	if got := DefaultGoal("Fix worker flush", "<!-- empty -->\n## Summary\n- [ ] todo\n"); got != "Fix worker flush" {
		t.Errorf("DefaultGoal with template-only body = %q, want title only", got)
	}
}

func TestTargetForRejectsInvalidRange(t *testing.T) {
	c := &analysis.Change{File: "a.go", Lines: []analysis.Line{{Kind: '+', New: 1, Text: "x"}}}
	if _, ok := TargetFor(c, -1, 0); ok {
		t.Error("TargetFor accepted negative lo")
	}
	if _, ok := TargetFor(c, 1, 0); ok {
		t.Error("TargetFor accepted lo > hi")
	}
}

func TestSyncDraftKeepsWhatEachR3Did(t *testing.T) {
	c := func(body string) DraftComment { return DraftComment{Path: "a.go", Side: "RIGHT", Line: 1, Body: body} }
	draft := func(summary string, bodies ...string) Draft {
		d := Draft{Summary: summary}
		for _, b := range bodies {
			d.Comments = append(d.Comments, c(b))
		}
		return d
	}
	for name, tt := range map[string]struct{ base, mine, theirs, want Draft }{
		"both add":                          {draft("", "a"), draft("", "a", "mine"), draft("", "a", "theirs"), draft("", "a", "mine", "theirs")},
		"I delete":                          {draft("", "a", "b"), draft("", "b"), draft("", "a", "b"), draft("", "b")},
		"they delete":                       {draft("", "a", "b"), draft("", "a", "b"), draft("", "b"), draft("", "b")},
		"they delete one of two alike":      {draft("", "a", "a"), draft("", "a", "a"), draft("", "a"), draft("", "a")},
		"they submit, I add":                {draft("", "a"), draft("", "a", "late"), Draft{}, draft("", "late")},
		"both edit one":                     {draft("", "a"), draft("", "a1"), draft("", "a2"), draft("", "a1", "a2")},
		"both edit one alike":               {draft("", "a"), draft("", "a1"), draft("", "a1"), draft("", "a1")},
		"I edit, they delete":               {draft("", "a"), draft("", "a1"), Draft{}, draft("", "a1")},
		"I write the summary":               {draft(""), draft("mine"), draft(""), draft("mine")},
		"they write the summary":            {draft("s"), draft("s"), draft("theirs"), draft("theirs")},
		"both write the summary":            {draft(""), draft("mine"), draft("theirs"), draft("mine\n\ntheirs")},
		"I delete the summary":              {draft("s"), draft(""), draft("s"), draft("")},
		"they submit, I add to the summary": {draft("s"), draft("s\n\nmore"), Draft{}, draft("more")},
	} {
		path := filepath.Join(t.TempDir(), "7.json")
		if err := SaveDraft(path, tt.theirs); err != nil {
			t.Fatal(err)
		}
		got, err := SyncDraft(nil, repo.Worktree{}, path, tt.base, tt.mine)
		disk, derr := LoadDraft(path)
		if err != nil || derr != nil || !reflect.DeepEqual(got.ToReview(), tt.want.ToReview()) || got.Summary != tt.want.Summary {
			t.Errorf("%s: got %+v, %v, %v", name, got, err, derr)
		}
		if !reflect.DeepEqual(got.ToReview(), disk.ToReview()) || got.Summary != disk.Summary {
			t.Errorf("%s: on disk %+v, returned %+v", name, disk, got)
		}
	}

	path := filepath.Join(t.TempDir(), "7.json")
	if err := os.WriteFile(path, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := SyncDraft(nil, repo.Worktree{}, path, Draft{}, draft("", "a")); err == nil || len(got.Comments) != 1 {
		t.Errorf("an unreadable file: %+v, %v", got, err)
	}
	if b, _ := os.ReadFile(path); string(b) != "{broken" {
		t.Errorf("overwrote it: %s", b)
	}
}

func TestSyncMarksKeepsWhatEachR3Did(t *testing.T) {
	r := &analysis.Review{Changes: map[string]*analysis.Change{"a": {ID: "a", Place: "p"}}}
	path := filepath.Join(t.TempDir(), "7.json")
	at := func(place string) Mark { return Mark{Place: place, File: "a.go"} }
	theirs := Marks{"kept": at("1"), "I unmark": at("1"), "they add": at("1"), "they re-mark": at("2"), "a": {}}
	if err := store.WriteJSON(path, ReviewedFile{IDs: slices.Sorted(maps.Keys(theirs)), Marks: theirs}); err != nil {
		t.Fatal(err)
	}
	base := Marks{"kept": at("1"), "I unmark": at("1"), "they unmark": at("1"), "they re-mark": at("1")}
	mine := Marks{"kept": at("1"), "they unmark": at("1"), "they re-mark": at("1"), "I add": at("1")}
	want := Marks{"kept": at("1"), "they add": at("1"), "they re-mark": at("2"), "I add": at("1"), "a": {Place: "p"}}
	got, err := SyncMarks(path, base, mine, r)
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
	if again, err := SyncMarks(path, nil, nil, r); err != nil || !maps.Equal(again, want) {
		t.Errorf("on disk %+v, %v", again, err)
	}
}

func TestMergeText(t *testing.T) {
	for _, tt := range []struct{ base, mine, theirs, want string }{
		{"a", "a", "a\n\nb", "a\n\nb"},
		{"a", "ax", "a", "ax"},
		{"a", "ax", "a\n\nb", "ax\n\nb"}, // typed here while another r3 moved a comment in
		{"a", "z", "a\n\nb", "z\n\nb"},
		{"a", "ax", "b\n\na", "b\n\nax"}, // the sentence goes on where it was
		{"a", "a\n\nb", "z", "z\n\nb"},
		{"a", "a\n\nb", "", "b"}, // a was sent
		{"", "x", "y", "x\n\ny"},
		{"a", "x", "y", "x\n\ny"},
	} {
		if got := MergeText(tt.base, tt.mine, tt.theirs); got != tt.want {
			t.Errorf("MergeText(%q, %q, %q) = %q, want %q", tt.base, tt.mine, tt.theirs, got, tt.want)
		}
	}
}

// GitHub refuses a comment on a range over two hunks, and the whole Review with it.
func TestARangeCannotCrossAHunkBreak(t *testing.T) {
	c := &analysis.Change{File: "a.go", Lines: []analysis.Line{{Kind: '+', New: 3}, {Kind: ' ', Old: 3, New: 4}, {Kind: '+', New: 26}}}
	if _, ok := TargetFor(c, 0, 2); ok {
		t.Error("TargetFor took it")
	}
	if _, _, msg := SuggestionTarget(c, 0, 2); msg == "" {
		t.Error("SuggestionTarget took it")
	}
	if d, ok := TargetFor(c, 0, 1); !ok || d.Start != 3 || d.Line != 4 {
		t.Errorf("TargetFor = %+v, %v", d, ok)
	}
}
