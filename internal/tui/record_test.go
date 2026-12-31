package tui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/apptest"
)

// canSubmit has GitHub take Reviews on the fixture PR, as id 55.
func canSubmit(h *apptest.Harness) {
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST"}, Stdout: `{"id":55}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/55/events"}})
}

func submit(s *apptest.Screen, summary string) {
	s.Keys("P", "s", "c")
	typeText(s, summary)
	s.Keys("enter")
}

// lastRecord is the newest of the n Reviews on record.
func lastRecord(t *testing.T, n int) app.ReviewRecord {
	t.Helper()
	rs, err := app.ReviewRecords()
	if err != nil || len(rs) != n {
		t.Fatalf("want %d Reviews on record, got %d, %v", n, len(rs), err)
	}
	return rs[n-1]
}

// became checks what the record says of each Finding, by its proposed text.
func became(t *testing.T, r app.ReviewRecord, want map[string]string) {
	t.Helper()
	got := map[string]string{}
	for _, f := range r.Findings {
		got[f.Text] = f.Did
	}
	for text, did := range want {
		if got[text] != did {
			t.Errorf("%q is recorded as %q, want %q", text, got[text], did)
		}
	}
	if len(r.Findings) != len(want) {
		t.Errorf("want %d Findings on record, got %+v", len(want), r.Findings)
	}
}

func TestTheRecordSaysWhatBecameOfEachInsightFinding(t *testing.T) {
	h := apptest.New(t, sizes)
	canSubmit(h)
	s := onLarge(t, h)
	h.Reply("claude", findings(finding(sizeGo, 8, "<risk>Never</risk> selected"), finding(sizeGo, 8, "As is"),
		finding(sizeGo, 8, "To reword"), finding(sizeGo, 8, "Only selected")))
	s.Keys(" ", "1", "]", "C", "enter", "]", "C")
	typeText(s, ", mine")
	s.Keys("enter", "]")
	s.Keys("c") // the Reviewer's own comment
	typeText(s, "My words")
	s.Keys("enter")
	submit(s, "ok")

	r := lastRecord(t, 1)
	head := h.Git(h.HeadRepo, "rev-parse", apptest.HeadRef)
	if r.ReviewID != 55 || r.Verdict != "COMMENT" || r.HeadSHA != head || r.Time.IsZero() || len(r.Comments) != 3 {
		t.Errorf("record: %+v", r)
	}
	became(t, r, map[string]string{"Never selected": app.Unseen, "As is": app.Commented, "To reword": app.Edited, "Only selected": app.Skipped})
	records := []app.ReviewRecord{r}
	if !app.BeganInR3(records, 55, sizeGo, "To reword, mine") || app.BeganInR3(records, 55, sizeGo, "My words") || app.BeganInR3(records, 55, "", "ok") {
		t.Errorf("the record cannot tell r3's comments from the Reviewer's: %+v", r.Comments)
	}
}

// Nothing is on record before a Review is submitted. After a restart, a Draft
// Comment still has its origin; the Findings not sent are forgotten.
func TestOnlyASubmitRecordsAndADraftKeepsItsOriginOverARestart(t *testing.T) {
	h := apptest.New(t, sizes)
	canSubmit(h)
	s := onLarge(t, h)
	h.Reply("claude", findings(finding(sizeGo, 8, "Unseen"), finding(sizeGo, 8, "Kept"), finding(sizeGo, 8, "Seen")))
	s.Keys(" ", "w", "1", "]", "C", "enter", "]") // a Code Area's Findings are not cached
	s.Close()
	if _, err := os.Stat(stateFile("record")); !os.IsNotExist(err) {
		t.Errorf("a record without a submitted Review: %v", err)
	}

	s = h.Open("7", 120, 40)
	s.Keys("Y", "Y")
	expect(t, s.Frame(), []string{"Approved #7"}, []string{"could not record"})
	became(t, lastRecord(t, 1), map[string]string{"Kept": app.Commented})
}

func TestTheRecordSaysWhatBecameOfAgentSessionFindings(t *testing.T) {
	h := apptest.New(t, widgets)
	canSubmit(h)
	s, _ := sessionFindings(t, h)
	s.Keys("enter", "e")
	typeText(s, " Please.")
	s.Keys("enter", "c", "c", "S", "esc", "M")
	expect(t, s.Frame(), []string{"Overall the change is small.", "read it, then s submits it"}, nil)
	s.Keys("s", "a", "enter")
	expect(t, s.Frame(), []string{"Review submitted"}, []string{"could not record"})

	r := lastRecord(t, 1)
	became(t, r, map[string]string{"This matters: 99 is a magic number. Name it.": app.Edited, "Package doc is missing.": app.Commented})
	if o := r.Comments[0].Origin; o == nil || o.Insight != "Agent Session abc12345" || o.Preset != "deep" || o.Line != 8 {
		t.Errorf("origin: %+v", o)
	}
	if !app.BeganInR3([]app.ReviewRecord{r}, 55, "", "Overall the change is small.") {
		t.Error("the session's part of the summary is not on record")
	}
}

// Opening a session's page shows its first Finding without the Reviewer
// choosing it, and skipping that one moves on to the second.
func TestAFindingThePageMovedOnToIsNotLookedAt(t *testing.T) {
	h := apptest.New(t, widgets)
	canSubmit(h)
	s, _ := sessionFindings(t, h)
	s.Keys("enter", "s", "esc", "esc")
	submit(s, "ok")
	became(t, lastRecord(t, 1), map[string]string{"This matters: 99 is a magic number. Name it.": app.Skipped, "Package doc is missing.": app.Unseen})
}

// Marking a Finding is not sending it: it is neither fixed nor skipped.
func TestASessionFindingOnlyMarkedIsNotFixed(t *testing.T) {
	h := apptest.New(t, widgets)
	canSubmit(h)
	s, _ := sessionFindings(t, h)
	s.Keys("enter", "f", "c", "esc", "esc")
	submit(s, "ok")
	became(t, lastRecord(t, 1), map[string]string{"This matters: 99 is a magic number. Name it.": app.Marked, "Package doc is missing.": app.Marked})
}

func TestReadingOnInALongFindingIsLookingAtIt(t *testing.T) {
	h := apptest.New(t, sizes)
	canSubmit(h)
	s := onLarge(t, h)
	long := strings.TrimSpace(strings.Repeat("long text ", 300))
	h.Reply("claude", findings(finding(sizeGo, 8, long), finding(sizeGo, 8, "Below it")))
	s.Keys(" ", "1")
	expect(t, s.Frame(), []string{"PgUp/PgDn"}, nil)
	s.Keys("pgdown")
	submit(s, "ok")
	became(t, lastRecord(t, 1), map[string]string{long: app.Skipped, "Below it": app.Unseen})
}

func TestASessionsFixSentAsASuggestionIsFixed(t *testing.T) {
	h := apptest.New(t, widgets)
	canSubmit(h)
	h.Reply("claude", apptest.Reply{Args: []string{"stop"}})
	s, dir := sessionFindings(t, h)
	s.Keys("enter", "f", "s", "F")
	if err := os.WriteFile(filepath.Join(dir, sizeGo), []byte(largeReturns("100")[sizeGo]), 0o644); err != nil {
		t.Fatal(err)
	}
	h.Git(dir, "commit", "-qam", "Fix 1: Use 100")
	s.Keys("esc", "enter", "S", "tab", "enter")
	expect(t, s.Frame(), []string{"1 Suggestion added"}, nil)
	submit(s, "ok")
	r := lastRecord(t, 1)
	became(t, r, map[string]string{"This matters: 99 is a magic number. Name it.": app.Fixed, "Package doc is missing.": app.Skipped})
	if o := r.Comments[0].Origin; o == nil || o.Preset != "deep" || r.Comments[0].Suggestion == nil {
		t.Errorf("the Suggestion lost its origin: %+v", r.Comments[0])
	}
}

func TestAnEditFromAFindingIsFixedUnlessItIsDiscarded(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys []string
		did  string
	}{
		{"Suggestion", []string{"D", "enter", "esc"}, app.Fixed},
		{"Suggestion deleted before submitting", []string{"D", "enter", "P", "x", "x", "esc", "esc"}, app.Skipped},
		{"Commit", []string{"D", "tab", "enter", "enter", "esc"}, app.Fixed},
		{"discarded", []string{"D", "X", "X", "esc"}, app.Skipped},
		{"not accepted yet", nil, app.Marked},
		{"discarded before accepting", []string{"X", "X"}, app.Skipped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := apptest.New(t, widgets)
			canSubmit(h)
			s := onReturn99(h)
			h.Reply("claude", findings(finding(sizeGo, 8, "Use 100")))
			s.Keys(" ", "1", "f")
			h.Reply("claude", editReply(largeReturns("100")))
			s.Keys("enter", "E")
			if len(tc.keys) > 0 && tc.keys[0] == "D" {
				s.Keys("a")
			}
			h.Reply("claude", messageReply("Use 100"))
			s.Keys(tc.keys...)
			s.Keys("esc") // off the Edit on show
			submit(s, "ok")
			became(t, lastRecord(t, 1), map[string]string{"Use 100": tc.did})
		})
	}
}

// An Edit the Reviewer asked for has no Finding, but its text is the agent's.
func TestASuggestionFromAnEditIsNotTheReviewersOwnWords(t *testing.T) {
	h := apptest.New(t, widgets)
	canSubmit(h)
	s := onReturn99(h)
	acceptEdit(h, s, "make it 100", largeReturns("100"))
	s.Keys("D", "enter")
	submit(s, "ok")
	r := lastRecord(t, 1)
	became(t, r, nil)
	if !app.BeganInR3([]app.ReviewRecord{r}, 55, sizeGo, "done\r\n\r\n```suggestion\r\n\treturn 100\r\n```") {
		t.Errorf("record: %+v", r.Comments)
	}
}

func TestAReviewThatCannotBeRecordedIsStillSubmitted(t *testing.T) {
	h := apptest.New(t, widgets)
	canSubmit(h)
	s := inSizeGo(h)
	twoDrafts(s)
	if err := os.MkdirAll(filepath.Dir(stateFile("record")), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stateFile("record"), nil, 0o644); err != nil { // a file where the folder goes
		t.Fatal(err)
	}
	submit(s, "ok")
	expect(t, s.Frame(), []string{"Review submitted. · r3 could not record this Review"}, []string{"✎ draft"})
	if _, err := os.Stat(draftFile(h)); err == nil {
		t.Error("the submitted Draft Comments are still pending")
	}
}
