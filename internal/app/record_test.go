package app

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/repo"
	"github.com/mpangrazzi/r3/internal/store"
)

func risk(line int, text string) Origin {
	return Origin{Finding: agent.Finding{Insight: "Risks", File: "a.go", Line: line, Text: text}}
}

func TestBeganInR3MatchesByReviewPathAndTextAsGitHubReturnsIt(t *testing.T) {
	code := "return 1"
	o := risk(3, "First line\nsecond")
	records := []ReviewRecord{
		{ReviewID: 55, SummaryFrom: []Origin{risk(1, "x")}, Comments: []DraftComment{
			{Path: "a.go", Line: 3, Body: "First line  \nreworded", Origin: &o},
			{Path: "a.go", Line: 4, Body: "Use 1", Suggestion: &code, Origin: &o},
			{Path: "a.go", Line: 9, Body: "My own words"},
		}},
		{ReviewID: 56},
	}
	for _, tc := range []struct {
		name string
		id   int
		path string
		body string
		want bool
	}{
		{"sent text, line endings and trailing space changed", 55, "a.go", "First line\r\nreworded \r\n", true},
		{"a Suggestion", 55, "a.go", "Use 1\r\n\r\n```suggestion\r\nreturn 1\r\n```", true},
		{"the Reviewer's own comment", 55, "a.go", "My own words", false},
		{"another file", 55, "b.go", "First line\nreworded", false},
		{"another Review", 56, "a.go", "First line\nreworded", false},
		{"an unknown Review", 57, "a.go", "First line\nreworded", false},
		{"a summary r3 wrote into", 55, "", "anything", true},
		{"the Reviewer's own summary", 56, "", "anything", false},
	} {
		if got := BeganInR3(records, tc.id, tc.path, tc.body); got != tc.want {
			t.Errorf("%s: BeganInR3 = %t, want %t", tc.name, got, tc.want)
		}
	}
}

func TestALaterRecordHoldsOnlyWhatIsNew(t *testing.T) {
	seen, unseen, late := risk(1, "seen"), risk(2, "unseen"), risk(3, "late")
	had := []FindingOutcome{{seen, Skipped}, {unseen, Unseen}, {late, Unseen}}
	var p prRecord
	p.add(ReviewRecord{ReviewID: 1}, "", had)
	if got := p.Reviews[0].Findings; len(got) != 3 || got[0].Did != Skipped || got[1].Did != Unseen {
		t.Fatalf("first record: %+v", got)
	}
	p.add(ReviewRecord{ReviewID: 2, Comments: []DraftComment{{Path: "a.go", Line: 1, Body: "seen", Origin: &seen}}}, "",
		append(had, FindingOutcome{late, Skipped}))
	got := p.Reviews[1].Findings
	if len(got) != 2 || got[0] != (FindingOutcome{seen, Commented}) || got[1] != (FindingOutcome{late, Skipped}) {
		t.Errorf("second record: %+v", got)
	}
}

func TestTheRecordKeepsEveryWriterAndLeavesAFileItCannotReadAlone(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	r := &repo.Repo{Owner: "acme", Name: "widgets"}
	if rs, err := ReviewRecords(); err != nil || len(rs) != 0 {
		t.Fatalf("no record yet: %v, %v", rs, err)
	}
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Go(func() {
			if err := updateRecord(r, 7+i%2, func(p *prRecord) { p.add(ReviewRecord{ReviewID: i + 1}, "", nil) }); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if rs, err := ReviewRecords(); err != nil || len(rs) != 6 {
		t.Fatalf("want all 6 Reviews over both PRs, got %d, %v", len(rs), err)
	}

	path, _ := store.State("record", "acme", "widgets", "7.json")
	if !strings.HasPrefix(path, home) {
		t.Fatalf("not in the temporary HOME: %s", path)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := updateRecord(r, 7, func(*prRecord) {}); err == nil {
		t.Error("overwrote a record it could not read")
	}
	if b, _ := os.ReadFile(path); string(b) != "{broken" {
		t.Errorf("record changed: %s", b)
	}
	if _, err := ReviewRecords(); err == nil || !strings.Contains(err.Error(), filepath.Base(path)) {
		t.Errorf("an unreadable record must be reported, got %v", err)
	}
}

func TestADraftKeepsWhatWasWrittenAfterItWasSent(t *testing.T) {
	code := "x"
	a, b := DraftComment{Path: "a.go", Line: 1, Body: "a", Suggestion: &code}, DraftComment{Path: "a.go", Line: 2, Body: "b"}
	same := "x"
	sent := Draft{Comments: []DraftComment{{Path: "a.go", Line: 1, Body: "a", Suggestion: &same}}, Summary: "One.", SummaryFrom: []Origin{{Preset: "deep"}}}
	now := Draft{Comments: []DraftComment{a, b}, Summary: "One.\n\nTwo.", SummaryFrom: []Origin{{Preset: "deep"}, {Preset: "mine"}}}
	got := now.Without(sent)
	if len(got.Comments) != 1 || got.Comments[0].Body != "b" || got.Summary != "Two." || len(got.SummaryFrom) != 1 || got.SummaryFrom[0].Preset != "mine" {
		t.Errorf("left %+v", got)
	}
	if got = now.Without(now); len(got.Comments)+len(got.SummaryFrom) > 0 || got.Summary != "" {
		t.Errorf("sent all, left %+v", got)
	}
}
