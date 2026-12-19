package tui_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

// acceptEdit runs an Edit whose agent writes files, and accepts it.
func acceptEdit(h *apptest.Harness, s *apptest.Screen, instruction string, files map[string]string) {
	h.Reply("claude", editReply(files))
	runEdit(s, instruction)
	s.Keys("E", "a")
}

// messageReply is claude drafting a commit message.
func messageReply(msg string) apptest.Reply {
	out, _ := json.Marshal(map[string]any{
		"type": "result", "subtype": "success", "result": "{}",
		"structured_output": map[string]any{"message": msg},
	})
	return apptest.Reply{Args: []string{"-p"}, Stdout: string(out)}
}

func TestAnEligibleEditBecomesOneSuggestionInTheSubmittedReview(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST"}, Stdout: `{"id":55}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/55/events"}})
	s := onReturn99(h)
	acceptEdit(h, s, "make it 100", largeReturns("100"))

	s.Keys("D")
	expect(t, s.Frame(), []string{"Deliver 1 accepted Edit", "Edit 1 · Suggestion · make it 100"}, nil)
	s.Keys("enter")
	expect(t, s.Frame(), []string{"1 Suggestion added to the pending review"}, nil)
	if f := prFile(t); !strings.Contains(f, "return 99") {
		t.Errorf("a Suggestion must leave the PR worktree, so no Commit takes it too:\n%s", f)
	}

	s.Keys("P", "s", "c")
	typeText(s, "see suggestion")
	s.Keys("enter")
	calls := reviewCalls(h)
	if len(calls) != 2 {
		t.Fatalf("want create and submit, got %d review calls", len(calls))
	}
	cs := stdinJSON(t, calls[0])["comments"].([]any)
	if len(cs) != 1 {
		t.Fatalf("want one comment, got %v", cs)
	}
	c := cs[0].(map[string]any)
	if c["path"] != sizeGo || c["line"] != 8.0 || c["side"] != "RIGHT" || c["start_line"] != nil {
		t.Errorf("comment anchored wrong: %v", c)
	}
	if body := c["body"].(string); !strings.HasSuffix(body, "```suggestion\n\treturn 100\n```") {
		t.Errorf("body lacks the suggestion block:\n%s", body)
	}
}

func TestAnEditOnTwoFilesIsCommitOnlyAndPushesOneCommitWithoutForce(t *testing.T) {
	h := apptest.New(t, widgets)
	s := onReturn99(h)
	head := h.Git(h.HeadRepo, "rev-parse", apptest.HeadRef)
	files := largeReturns("100")
	files["README.md"] = "# widgets\n\nNow with sizes, large too.\n"
	acceptEdit(h, s, "large is 100", files)

	s.Keys("D")
	expect(t, s.Frame(), []string{"Edit 1 · Commit · large is 100", "no Suggestion: it changes 2 files"}, nil)
	s.Keys("tab")
	expect(t, s.Frame(), []string{"Edit 1 · Commit", "can only be a Commit: it changes 2 files"}, nil)

	h.Reply("claude", messageReply("Make Large 100"))
	s.Keys("enter")
	expect(t, s.Frame(), []string{"Commit message", "Make Large 100▏"}, nil)
	if got := h.Git(h.HeadRepo, "rev-parse", apptest.HeadRef); got != head {
		t.Fatalf("pushed before the message was confirmed")
	}
	typeText(s, " everywhere")
	s.Keys("enter")

	expect(t, s.Frame(), []string{"Pushed", "feature"}, nil)
	if got := h.Git(h.HeadRepo, "log", "-1", "--format=%s", apptest.HeadRef); got != "Make Large 100 everywhere" {
		t.Errorf("pushed commit message = %q", got)
	}
	if got := h.Git(h.HeadRepo, "rev-parse", apptest.HeadRef+"^"); got != head {
		t.Errorf("the commit is not on top of the PR head")
	}
	if got := h.Git(h.HeadRepo, "show", apptest.HeadRef+":README.md"); !strings.Contains(got, "large too") {
		t.Errorf("README change not pushed: %q", got)
	}
	noForcePush(t, h, 1)

	h.Reply("claude", editReply(map[string]string{"README.md": "# widgets\n"}))
	runEdit(s, "after the push")
	cs := editCalls(h)
	if got, pushed := h.Git(cs[len(cs)-1].Dir, "rev-parse", "HEAD"), h.Git(h.HeadRepo, "rev-parse", apptest.HeadRef); got != pushed {
		t.Errorf("an Edit after the push started from %s, not the pushed commit %s", got, pushed)
	}
}

// noForcePush checks that r3 pushed n times, never forced. Fetch refspecs
// (+refs/pull/...) and `worktree remove --force` are not pushes.
func noForcePush(t *testing.T, h *apptest.Harness, n int) {
	t.Helper()
	var pushes [][]string
	for _, c := range h.GitCalls() {
		if args := strings.Fields(c); slices.Contains(args, "push") {
			pushes = append(pushes, args)
		}
	}
	if len(pushes) != n {
		t.Fatalf("want %d pushes, got %q", n, pushes)
	}
	for _, args := range pushes {
		for _, a := range args {
			if a == "-f" || strings.HasPrefix(a, "--force") || strings.HasPrefix(a, "+") || strings.Contains(a, ":+") {
				t.Errorf("forced push: %q", args)
			}
		}
	}
}

func TestAMovedBranchStopsThePushRefetchesAndShowsWhatIsNew(t *testing.T) {
	h := apptest.New(t, widgets)
	s := onReturn99(h)
	head := h.Git(h.HeadRepo, "rev-parse", apptest.HeadRef)
	files := largeReturns("100")
	files["README.md"] = "# widgets\n\nlarge too\n"
	acceptEdit(h, s, "large is 100", files)

	s.Keys("D", "enter") // claude fails: the plain default message
	expect(t, s.Frame(), []string{"Apply review Edits: large is 100▏"}, nil)
	h.MoveHead(map[string]string{"NOTES.md": "author's work\n"})
	moved := h.Git(h.HeadRepo, "rev-parse", apptest.HeadRef)
	s.Keys("enter")

	expect(t, s.Frame(), []string{"Nothing was pushed", "branch moved", moved[:7] + " push", "Reopen the PR"}, nil)
	if got := h.Git(h.HeadRepo, "rev-parse", apptest.HeadRef); got != moved {
		t.Errorf("the Author's push was overwritten")
	}
	wt := cacheDir(t, "worktrees", "acme", "widgets", "7")
	if got := h.Git(wt, "rev-parse", "HEAD"); got != head {
		t.Errorf("the refused commit was not undone: HEAD %s", got)
	}
	if !strings.Contains(prFile(t), "return 100") {
		t.Errorf("the Edit left the PR worktree")
	}
	if !strings.Contains(h.Git(wt, "diff", "--cached", "HEAD"), "large too") {
		t.Errorf("the Edit is no longer staged for the next Commit")
	}
	var fetched bool
	for _, c := range h.GitCalls() {
		fetched = fetched || strings.HasPrefix(c, "fetch ") && strings.Contains(c, " +refs/heads/feature:refs/r3/pull/7/branch")
	}
	if !fetched {
		t.Errorf("the branch was not re-fetched")
	}
	noForcePush(t, h, 1)
}

func TestForkPushRules(t *testing.T) {
	twoFiles := largeReturns("101")
	twoFiles["README.md"] = "# widgets\n\nlarge too\n"
	for _, c := range []struct {
		name string
		pr   apptest.PR
		why  string // "" when Commit is allowed
	}{
		{"user fork allowing maintainer edits", apptest.PR{Fork: true, MaintainerCanModify: true}, ""},
		{"organization fork", apptest.PR{Fork: true, OrgFork: true, MaintainerCanModify: true}, "an organization owns the PR's fork"},
		{"edits from maintainers off", apptest.PR{Fork: true}, "the author did not allow edits from maintainers"},
		{"same repository without push access", apptest.PR{NoPush: true}, "you have no push access to this repository"},
	} {
		t.Run(c.name, func(t *testing.T) {
			pr := widgets
			pr.Fork, pr.OrgFork, pr.MaintainerCanModify, pr.NoPush = c.pr.Fork, c.pr.OrgFork, c.pr.MaintainerCanModify, c.pr.NoPush
			h := apptest.New(t, pr)
			s := onReturn99(h)
			acceptEdit(h, s, "eligible", largeReturns("100"))
			s.Keys("D", "tab")
			if c.why != "" {
				expect(t, s.Frame(), []string{"You cannot push: " + c.why, "Edit 1 · Suggestion", "can only be a Suggestion"}, nil)
				s.Keys("esc")
				acceptEdit(h, s, "two files", twoFiles)
				s.Keys("D", "j")
				expect(t, s.Frame(), []string{"Edit 2 · Commit", "cannot be delivered: no Suggestion, it changes 2 files"}, nil)
				return
			}
			expect(t, s.Frame(), []string{"Edit 1 · Commit · eligible"}, []string{"cannot push"})
			h.Reply("claude", messageReply("Make Large 100"))
			s.Keys("enter", "enter")
			if got := h.Git(h.HeadRepo, "log", "-1", "--format=%s", apptest.HeadRef); got != "Make Large 100" {
				t.Errorf("the fork's branch head is %q", got)
			}
		})
	}
}

func TestEditsAcceptedInAnEarlierSessionCanBeDeliveredOrDiscardedAndNewEditsBuildOnThem(t *testing.T) {
	h := apptest.New(t, widgets)
	s := onReturn99(h)
	acceptEdit(h, s, "make it 100", largeReturns("100"))
	s.Close()

	s = h.Open("7", 120, 40)
	expect(t, s.Frame(), []string{"accepted in an earlier session, is still in the PR worktree", "1 Edit to deliver (D)"}, nil)
	s.Keys("l", "l")

	h.Reply("claude", editReply(map[string]string{"README.md": "# widgets\n"}))
	runEdit(s, "readme")
	cs := editCalls(h)
	if b, _ := os.ReadFile(filepath.Join(cs[len(cs)-1].Dir, sizeGo)); !strings.Contains(string(b), "return 100") {
		t.Errorf("a new Edit did not start from the PR worktree:\n%s", b)
	}

	s.Keys("D")
	expect(t, s.Frame(), []string{"Edit 1 · Suggestion · accepted in an earlier session"}, nil)
	s.Keys("X")
	expect(t, s.Frame(), []string{"X again discards Edit 1"}, nil)
	s.Keys("X")
	expect(t, s.Frame(), []string{"Edit 1 discarded", "Deliver 0 accepted Edits"}, nil)
	if f := prFile(t); !strings.Contains(f, "return 99") {
		t.Errorf("discarding left the change in the PR worktree:\n%s", f)
	}
	wt := cacheDir(t, "worktrees", "acme", "widgets", "7")
	if d := h.Git(wt, "diff", "--cached", "HEAD"); d != "" {
		t.Errorf("the discarded Edit is still staged:\n%s", d)
	}
}
