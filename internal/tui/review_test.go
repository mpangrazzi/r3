package tui_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/apptest"
)

func typeText(s *apptest.Screen, text string) {
	for _, r := range text {
		s.Keys(string(r))
	}
}

// reviewCalls are the gh calls that touch /reviews.
func reviewCalls(h *apptest.Harness) (out []apptest.Call) {
	for _, c := range h.Calls("gh") {
		if len(c.Args) > 1 && strings.Contains(c.Args[1], "/reviews") {
			out = append(out, c)
		}
	}
	return
}

func draftFile(_ *apptest.Harness) string {
	return stateFile("drafts", "acme", "widgets", "7.json")
}

// stateFile is a path under r3's State dir, which apptest points at its own HOME.
func stateFile(parts ...string) string {
	cfg, _ := os.UserConfigDir()
	return filepath.Join(append([]string{cfg, "r3"}, parts...)...)
}

func stdinJSON(t *testing.T, c apptest.Call) map[string]any {
	var m map[string]any
	if err := json.Unmarshal([]byte(c.Stdin), &m); err != nil {
		t.Fatalf("stdin %q: %v", c.Stdin, err)
	}
	return m
}

// twoDrafts writes a single-line comment and a three-line range comment.
func twoDrafts(s *apptest.Screen) {
	s.Keys("c") // cursor starts on the first line, 6
	typeText(s, "one")
	s.Keys("enter")
	s.Keys("j", "j", "v", "j", "j", "c") // past the draft row, then lines 7..9
	typeText(s, "range")
	s.Keys("enter")
}

func TestDraftsSubmitAsOneReview(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST"}, Stdout: `{"id":55}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/55/events"}})
	s := inSizeGo(h)
	twoDrafts(s)
	expect(t, s.Frame(), []string{"✎ draft: range"}, nil)

	s.Keys("P")
	expect(t, s.Frame(), []string{"Pending review · 2 Draft Comments", "one", "range"}, nil)
	s.Keys("s", "a", "enter")

	calls := reviewCalls(h)
	if len(calls) != 2 {
		t.Fatalf("want create + submit, got %v", calls)
	}
	create := stdinJSON(t, calls[0])
	if _, has := create["event"]; has {
		t.Errorf("pending review must not carry an event: %v", create)
	}
	cs := create["comments"].([]any)
	if len(cs) != 2 {
		t.Fatalf("comments: %v", cs)
	}
	one, rng := cs[0].(map[string]any), cs[1].(map[string]any)
	if one["path"] != "widget/size.go" || one["side"] != "RIGHT" || one["body"] != "one" || one["start_line"] != nil {
		t.Errorf("single-line comment: %v", one)
	}
	if rng["body"] != "range" || rng["start_line"].(float64) >= rng["line"].(float64) || rng["start_side"] != "RIGHT" {
		t.Errorf("range comment: %v", rng)
	}
	if strings.Join(calls[1].Args[:2], " ") != "api repos/acme/widgets/pulls/7/reviews/55/events" {
		t.Errorf("submit call: %v", calls[1].Args)
	}
	if sub := stdinJSON(t, calls[1]); sub["event"] != "APPROVE" {
		t.Errorf("submit body: %v", sub)
	}
	if _, err := os.Stat(draftFile(h)); err == nil {
		t.Error("drafts were not cleared after a successful submit")
	}
	expect(t, s.Frame(), []string{"Review submitted"}, []string{"✎ draft"})
}

func TestDraftsSurviveARestartAndAFailedSubmit(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews"}, Stderr: "boom", Code: 1})
	s := inSizeGo(h)
	twoDrafts(s)

	s2 := inSizeGo(h) // a fresh process reads the same State root
	expect(t, s2.Frame(), []string{"✎ draft: range"}, nil)

	s2.Keys("P", "s", "c")
	typeText(s2, "ok")
	s2.Keys("enter")
	expect(t, s2.Frame(), []string{"boom", "Pending review · 2 Draft Comments"}, nil)
	if _, err := os.Stat(draftFile(h)); err != nil {
		t.Errorf("drafts lost after a failed submit: %v", err)
	}
}

func TestVerdictNeedsASummaryExceptApprove(t *testing.T) {
	h := apptest.New(t, widgets)
	s := inSizeGo(h)
	twoDrafts(s)
	s.Keys("P", "s", "r", "enter")
	expect(t, s.Frame(), []string{"requires a summary"}, nil)
	if n := len(reviewCalls(h)); n != 0 {
		t.Errorf("sent %d review calls without a summary", n)
	}
}

func TestPendingScreenEditsAndDeletes(t *testing.T) {
	h := apptest.New(t, widgets)
	s := inSizeGo(h)
	twoDrafts(s)
	s.Keys("P", "e", "!", "enter")
	expect(t, s.Frame(), []string{"one!"}, nil)
	s.Keys("x", "x")
	f := s.Frame()
	expect(t, f, []string{"1 Draft Comment", "range"}, []string{"1 Draft Comments", "1 drafts", "one!"})
	b, _ := os.ReadFile(draftFile(h))
	if strings.Contains(string(b), "one!") || !strings.Contains(string(b), "range") {
		t.Errorf("file not updated: %s", b)
	}
}

func TestManualSuggestionAuthoringAndSubmit(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST"}, Stdout: `{"id":88}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/88/events"}})
	s := inSizeGo(h)

	// Press S on the first added line ("func Large() int {") to open the suggestion editor pre-filled.
	s.Keys("S")
	expect(t, s.Frame(), []string{"suggest replacement", "func Large() int {"}, nil)
	s.Keys("ctrl+u")
	typeText(s, "func ExtraLarge() int {")
	s.Keys("enter")
	typeText(s, "clearer name")
	s.Keys("enter")

	// Inline diff shows both the note and the green replacement preview.
	expect(t, s.Frame(), []string{"✎ suggestion: clearer name", "+ func ExtraLarge() int {"}, nil)

	// Pending Review shows the [suggestion] badge and replacement code.
	s.Keys("P")
	expect(t, s.Frame(), []string{"[suggestion]", "clearer name", "+ func ExtraLarge() int {"}, nil)

	// Submit sends a fenced ```suggestion block to GitHub.
	s.Keys("s", "a", "enter")
	calls := reviewCalls(h)
	if len(calls) != 2 {
		t.Fatalf("want create + submit, got %v", calls)
	}
	create := stdinJSON(t, calls[0])
	cs := create["comments"].([]any)
	body := cs[0].(map[string]any)["body"].(string)
	want := "clearer name\n\n```suggestion\nfunc ExtraLarge() int {\n```"
	if body != want {
		t.Errorf("submitted suggestion body = %q, want %q", body, want)
	}
}

func TestManualSuggestionRejectsDeletedLine(t *testing.T) {
	pr := widgets
	pr.Base = map[string]string{"widget/size.go": "package widget\n\nfunc Old() int { return 1 }\n"}
	pr.Head = map[string]string{"widget/size.go": "package widget\n\nfunc New() int { return 2 }\n"}
	h := apptest.New(t, pr)
	s := h.Open("7", 120, 32)
	s.Keys("j", "l", "S")
	expect(t, s.Frame(), []string{"RIGHT"}, nil)
}

func TestInlineDraftEditAndDelete(t *testing.T) {
	h := apptest.New(t, widgets)
	s := inSizeGo(h)
	s.Keys("c")
	typeText(s, "initial")
	s.Keys("enter")
	expect(t, s.Frame(), []string{"✎ draft: initial"}, nil)

	// Move cursor onto the draft row and press c to edit inline.
	s.Keys("j", "c")
	typeText(s, " edited")
	s.Keys("enter")
	expect(t, s.Frame(), []string{"✎ draft: initial edited"}, nil)

	s.Keys("X")
	expect(t, s.Frame(), []string{"X again deletes this Draft Comment", "initial edited"}, nil)
	s.Keys("X")
	expect(t, s.Frame(), []string{"Draft deleted"}, []string{"initial edited"})
}

// mergeCall is the gh pr merge run, if any.
func mergeCall(h *apptest.Harness) (apptest.Call, bool) {
	for _, c := range h.Calls("gh") {
		if len(c.Args) > 1 && c.Args[0] == "pr" && c.Args[1] == "merge" {
			return c, true
		}
	}
	return apptest.Call{}, false
}

// Y twice approves: the pending Review goes to GitHub as an approval, its
// Draft Comments with it.
func TestYTwiceApprovesWithThePendingDraft(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST"}, Stdout: `{"id":55}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/55/events"}})
	s := inSizeGo(h)
	twoDrafts(s)
	s.Keys("esc", "Y")
	expect(t, s.Frame(), []string{"Y again approves #7 with 2 Draft Comments"}, nil)
	if len(reviewCalls(h)) != 0 {
		t.Fatal("one Y went to GitHub")
	}
	s.Keys("Y")
	calls := reviewCalls(h)
	if len(calls) != 2 || len(stdinJSON(t, calls[0])["comments"].([]any)) != 2 || stdinJSON(t, calls[1])["event"] != "APPROVE" {
		t.Fatalf("want one approving Review with both Draft Comments, got %v", calls)
	}
	expect(t, s.Frame(), []string{"Approved #7"}, []string{"✎ draft"})
	if _, ok := mergeCall(h); ok {
		t.Error("Y merged")
	}
}

// M twice approves and merges, by the Reviewer's default method, and only
// the head the Reviewer saw.
func TestMTwiceApprovesAndMerges(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST"}, Stdout: `{"id":55}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/55/events"}})
	h.Reply("gh", apptest.Reply{Args: []string{"pr", "merge"}})
	s := h.Open("7", 120, 40)
	s.Keys("M")
	expect(t, s.Frame(), []string{"M again approves and merges #7"}, nil)
	if _, ok := mergeCall(h); ok {
		t.Fatal("one M merged")
	}
	s.Keys("M")
	calls := reviewCalls(h)
	if len(calls) != 2 || stdinJSON(t, calls[1])["event"] != "APPROVE" {
		t.Errorf("M must approve first: %v", calls)
	}
	c, ok := mergeCall(h)
	if !ok || !slices.Contains(c.Args, "7") || !slices.Contains(c.Args, "--merge") || arg(c, "--match-head-commit") == "" || arg(c, "-R") != "acme/widgets" {
		t.Fatalf("want gh pr merge 7 -R acme/widgets --merge --match-head-commit <head>, got %v", c.Args)
	}
	expect(t, s.Frame(), []string{"Merged #7"}, nil)
}

// GitHub refuses an approval from the PR's author: on your own PR, M merges
// without one.
func TestMTwiceOnYourOwnPRMergesWithoutApproving(t *testing.T) {
	pr := widgets
	pr.Mine = true
	h := apptest.New(t, pr)
	h.Reply("gh", apptest.Reply{Args: []string{"pr", "merge"}})
	s := h.Open("7", 120, 40)
	s.Keys("M")
	expect(t, s.Frame(), []string{"M again merges #7"}, nil)
	s.Keys("M")
	if len(reviewCalls(h)) != 0 {
		t.Errorf("approved your own PR: %v", reviewCalls(h))
	}
	if _, ok := mergeCall(h); !ok {
		t.Error("did not merge")
	}
}

// A merge GitHub refuses after the approval keeps the error on screen and
// drops the Draft Comments the approval took, so M again cannot post them twice.
func TestAFailedMergeAfterTheApprovalDropsTheSentDraft(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST"}, Stdout: `{"id":55}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/55/events"}})
	h.Reply("gh", apptest.Reply{Args: []string{"pr", "merge"}, Code: 1, Stderr: "Pull request is not mergeable: required status checks"})
	s := inSizeGo(h)
	twoDrafts(s)
	s.Keys("esc", "M", "M")
	expect(t, s.Frame(), []string{"Approved #7, but not merged", "required status checks"}, []string{"Merged #7"})
	if _, err := os.Stat(draftFile(h)); err == nil {
		t.Error("the approved Draft Comments are still pending")
	}
}

// GitHub takes no approval from the author, so M on your own PR would leave
// the pending Review behind: it asks for P first.
func TestMOnYourOwnPRWithDraftCommentsAsksToSubmitThemFirst(t *testing.T) {
	pr := widgets
	pr.Mine = true
	h := apptest.New(t, pr)
	h.Reply("gh", apptest.Reply{Args: []string{"pr", "merge"}})
	s := inSizeGo(h)
	twoDrafts(s)
	s.Keys("esc", "M", "M")
	if _, ok := mergeCall(h); ok {
		t.Fatal("merged with the Draft Comments still pending")
	}
	expect(t, s.Frame(), []string{"submit your 2 Draft Comments with P first"}, nil)
}

// While GitHub answers a Y, the Reviewer goes on: writes, goes to the inbox,
// comes back. Nothing goes out twice, and nothing written is lost.
func TestAnApprovalOutlivesATripToTheInbox(t *testing.T) {
	for name, fails := range map[string]bool{"approved": false, "failed": true} {
		h := apptest.New(t, widgets)
		inboxReplies(h, []string{prJSON(7, "Add widget sizes", "octocat")}, nil, nil)
		post := apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST"}, Stdout: `{"id":55}`}
		if fails {
			post = apptest.Reply{Args: post.Args, Stderr: "HTTP 502: bad gateway", Code: 1}
		}
		h.Reply("gh", post)
		h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/55/events"}})
		s := h.StartInbox(120, 40)
		s.Settle()
		s.Keys("enter", "tab", "l", "l", "c")
		typeText(s, "sent")
		s.Keys("enter")
		s.Press("Y", "Y") // GitHub is answering
		expect(t, s.Frame(), []string{"Approving #7…", "Large"}, []string{"Pending review"})
		s.Keys("j", "j", "c")
		typeText(s, "written meanwhile")
		s.Keys("enter", "q")
		s.Keys("esc")
		expect(t, s.Frame(), []string{"esc again quits before GitHub has answered"}, nil)
		s.Keys("enter", "Y", "Y", "M", "M")
		expect(t, s.Frame(), []string{"Approving #7: wait for GitHub's answer first"}, nil)
		if n := len(reviewCalls(h)); n != 0 {
			t.Fatalf("%s: a second approval went out", name)
		}
		s.Keys("q")
		s.Settle()
		posts := 0
		for _, c := range reviewCalls(h) {
			if strings.HasSuffix(c.Args[1], "/reviews") {
				posts++
			}
		}
		left, _ := os.ReadFile(draftFile(h))
		if posts != 1 || !strings.Contains(string(left), "written meanwhile") || strings.Contains(string(left), `"sent"`) == !fails {
			t.Errorf("%s: %d Reviews sent, draft left: %s", name, posts, left)
		}
		want := "Approved #7"
		if fails {
			want = "acme/widgets#7: "
		}
		expect(t, s.Frame(), []string{want, "Requested from you"}, nil)
	}
}

// What GitHub took leaves the Draft, on screen and on disk; the rest stays.
func TestTheDraftAfterYAndM(t *testing.T) {
	for _, tc := range []struct {
		name, key                string
		approveFails, mergeFails bool
		want                     string
		kept                     bool
	}{
		{"Y fails", "Y", true, false, "502", true},
		{"M's approval fails", "M", true, false, "502", true},
		{"M approves, the merge fails", "M", false, true, "502", false},
		{"Y works", "Y", false, false, "Approved #7", false},
	} {
		h := apptest.New(t, widgets)
		reply := func(fails bool, out string, args ...string) {
			r := apptest.Reply{Args: args, Stdout: out}
			if fails {
				r = apptest.Reply{Args: args, Stderr: "HTTP 502: bad gateway", Code: 1}
			}
			h.Reply("gh", r)
		}
		reply(tc.approveFails, `{"id":55}`, "api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST")
		reply(false, "", "api", "repos/acme/widgets/pulls/7/reviews/55/events")
		reply(tc.mergeFails, "", "pr", "merge")
		s := inSizeGo(h)
		twoDrafts(s)
		s.Keys("esc", tc.key, tc.key)
		shown := []string{tc.want}
		if tc.kept {
			shown = append(shown, "range")
			expect(t, s.Frame(), shown, nil)
		} else {
			expect(t, s.Frame(), shown, []string{"✎ draft"})
		}
		if b, err := os.ReadFile(draftFile(h)); (err == nil && strings.Contains(string(b), "range")) != tc.kept {
			t.Errorf("%s: draft on disk = %s, %v", tc.name, b, err)
		}
	}
}

func TestQAsksBeforeItCutsAnApprovalShort(t *testing.T) {
	h := apptest.New(t, widgets)
	s := inSizeGo(h)
	s.Press("Y", "Y", "q")
	expect(t, s.Frame(), []string{"q again quits before GitHub has answered"}, nil)
}

func TestACommentWrittenDuringYDoesNotBringTheSentOnesBack(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST"}, Stdout: `{"id":55}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/55/events"}})
	s := inSizeGo(h)
	s.Keys("c")
	typeText(s, "sent")
	s.Keys("enter")
	s.Press("Y", "Y")
	s.Keys("j", "j", "c") // past the draft row, while GitHub has yet to answer
	typeText(s, "late")
	s.Keys("enter")
	if n := len(reviewCalls(h)); n != 0 {
		t.Fatalf("GitHub has answered already: %d calls", n)
	}
	s.Settle()
	expect(t, s.Frame(), []string{"Approved #7", "✎ draft: late"}, []string{"✎ draft: sent"})
	if d, err := app.LoadDraft(draftFile(h)); err != nil || len(d.Comments) != 1 || d.Comments[0].Body != "late" {
		t.Errorf("GitHub has the comment, and the Draft still does: %+v, %v", d, err)
	}
}

func TestLeavingTheSummarySavesIt(t *testing.T) {
	h := apptest.New(t, widgets)
	s := inSizeGo(h)
	s.Keys("P", "s", "c")
	typeText(s, "Two questions.")
	s.Keys("esc")
	if b, err := os.ReadFile(draftFile(h)); err != nil || !strings.Contains(string(b), "Two questions.") {
		t.Errorf("draft on disk = %s, %v", b, err)
	}
}

// Nothing goes to GitHub that r3 did not show first: a summary typed for
// another verdict and left there must not go out with a later approval.
func TestAnApprovalShowsAnUnsentSummaryFirst(t *testing.T) {
	for _, key := range []string{"Y", "M"} {
		t.Run(key, func(t *testing.T) {
			h := apptest.New(t, widgets)
			h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST"}, Stdout: `{"id":55}`})
			h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/55/events"}})
			s := inSizeGo(h)
			s.Keys("P", "s", "r")
			typeText(s, "do not merge this")
			s.Keys("esc", "esc", "esc")

			s.Keys(key)
			expect(t, s.Frame(), []string{"Pending review", "do not merge this", "This Review has a summary: read it, then s submits it"}, nil)
			s.Keys(key, key)

			if calls := reviewCalls(h); len(calls) != 0 {
				t.Fatalf("%s sent a Review the Reviewer did not see: %v", key, calls)
			}
		})
	}
}

// What the Reviewer typed goes only on a second press.
func TestTypedWordsAskBeforeTheyGo(t *testing.T) {
	const asks = "again throws away what you typed"
	for _, tc := range []struct {
		name string
		open []string
	}{
		{"comment", []string{"c"}},
		{"suggestion", []string{"S"}},
		{"summary", []string{"P", "s", "a"}},
	} {
		for _, k := range []string{"esc", "ctrl+c"} {
			if tc.name == "summary" && k == "esc" {
				continue // it saves the summary
			}
			t.Run(tc.name+" "+k, func(t *testing.T) {
				s := inSizeGo(apptest.New(t, widgets))
				s.Keys(tc.open...)
				typeText(s, "precious")
				s.Keys(k)
				expect(t, s.Frame(), []string{k + " " + asks, "precious"}, nil)
				typeText(s, " words") // any other key goes on typing
				s.Keys(k)
				expect(t, s.Frame(), []string{k + " " + asks, "precious words"}, nil)
			})
		}
	}

	s := inSizeGo(apptest.New(t, widgets))
	s.Keys("c", "esc")
	expect(t, s.Frame(), nil, []string{asks}) // nothing to lose
	s.Keys("c")
	typeText(s, "precious")
	s.Keys("esc", "esc")
	expect(t, s.Frame(), nil, []string{"precious", asks})
	s.Keys("S", "enter", "esc") // the new code is typed, its note is not
	expect(t, s.Frame(), []string{"esc " + asks}, nil)
}

func TestDeletingInThePendingReviewAsksFirst(t *testing.T) {
	h := apptest.New(t, widgets)
	s := inSizeGo(h)
	twoDrafts(s)
	s.Keys("P", "x")
	expect(t, s.Frame(), []string{"x again deletes this Draft Comment", "one", "range"}, nil)
	s.Keys("j", "x")
	expect(t, s.Frame(), []string{"2 Draft Comments", "range"}, nil)
	s.Keys("x")
	expect(t, s.Frame(), []string{"1 Draft Comment"}, []string{"range"})
}

func TestTheSummaryToReadIsOnScreen(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 120, 14)
	s.Keys("l", "l")
	for range 14 {
		s.Keys("c")
		typeText(s, "note")
		s.Keys("enter")
	}
	s.Keys("P", "s", "r")
	typeText(s, "do not merge this")
	s.Keys("esc", "esc")
	for range 14 {
		s.Keys("j")
	}
	s.Frame() // drawing is what scrolls
	s.Keys("esc", "Y")
	expect(t, s.Frame(), []string{"do not merge this", "read it, then s submits it"}, nil)
}

func TestAPasteAfterEscAsksAgain(t *testing.T) {
	s := inSizeGo(apptest.New(t, widgets))
	s.Keys("c", "a", "esc")
	s.Send(tea.PasteMsg{Content: "precious"})
	s.Keys("esc")
	expect(t, s.Frame(), []string{"precious", "esc again throws away what you typed"}, nil)
}

// An approval already on GitHub is not posted again to merge, and a merge whose
// answer got lost is asked about.
func TestMergeApprovesOnceAndAsksWhatBecameOfIt(t *testing.T) {
	for _, merged := range []bool{false, true} {
		h := apptest.New(t, widgets)
		canSubmit(h)
		h.Reply("gh", apptest.Reply{Args: []string{"pr", "merge"}, Code: 1, Stderr: "unexpected EOF"})
		h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/55"}, Stdout: `{"id":55,"state":"APPROVED"}`})
		h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7", "--jq", ".merged"}, Stdout: fmt.Sprintln(merged)})
		s := inSizeGo(h)
		s.Keys("M", "M")
		if merged {
			expect(t, s.Frame(), []string{"Merged #7"}, []string{"not merged"})
			continue
		}
		expect(t, s.Frame(), []string{"Approved #7, but not merged"}, nil)
		s.Keys("M", "M")
		n := 0
		for _, c := range reviewCalls(h) {
			if strings.HasSuffix(c.Args[1], "/events") {
				n++
			}
		}
		if n != 1 {
			t.Errorf("approved %d times, want once", n)
		}
	}
}
