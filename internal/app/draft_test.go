package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/analysis"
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

func TestTargetForRejectsInvalidRangeAndSaveReviewedSkipsFalse(t *testing.T) {
	c := &analysis.Change{File: "a.go", Lines: []analysis.Line{{Kind: '+', New: 1, Text: "x"}}}
	if _, ok := TargetFor(c, -1, 0); ok {
		t.Error("TargetFor accepted negative lo")
	}
	if _, ok := TargetFor(c, 1, 0); ok {
		t.Error("TargetFor accepted lo > hi")
	}
	p := filepath.Join(t.TempDir(), "rev.json")
	if err := SaveReviewedFile(p, map[string]bool{"kept": true, "dropped": false}, Progress{Done: 1, Total: 2}); err != nil {
		t.Fatal(err)
	}
	var got ReviewedFile
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.IDs) != 1 || got.IDs[0] != "kept" {
		t.Errorf("SaveReviewedFile wrote %+v, want only kept", got.IDs)
	}
}
