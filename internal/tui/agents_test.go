package tui_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/apptest"
	"github.com/mpangrazzi/r3/internal/store"
)

// bgCalls are the claude runs that started a background session.
func bgCalls(h *apptest.Harness) (cs []apptest.Call) {
	for _, c := range h.Calls("claude") {
		if len(c.Args) > 0 && c.Args[0] == "--bg" {
			cs = append(cs, c)
		}
	}
	return
}

// agentsReply is `claude agents --json --all` listing one session in dir.
func agentsReply(dir, state string) apptest.Reply {
	out, _ := json.Marshal([]map[string]any{
		{"id": "abc12345", "sessionId": "abc12345-0000-4000-8000-000000000000", "cwd": dir, "kind": "background",
			"name": "r3 acme/widgets#7 deep", "state": state, "startedAt": 1797459266364},
		{"pid": 1, "cwd": dir, "kind": "interactive", "sessionId": "x"}, // not r3's: no short id
	})
	return apptest.Reply{Args: []string{"agents"}, Stdout: string(out)}
}

// startDeep opens widgets, starts the deep Preset on it through the consent
// prompt, and returns the screen and the session's worktree.
func startDeep(t *testing.T, h *apptest.Harness) (*apptest.Screen, string) {
	t.Helper()
	n := len(bgCalls(h))                                            // sessions started before
	h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Code: 1}) // no Overview
	h.Reply("claude", apptest.Reply{Args: []string{"agents"}, Stdout: "[]"})
	h.Reply("claude", apptest.Reply{Args: []string{"--bg"}, Stdout: "backgrounded · abc12345 · r3 acme/widgets#7 deep\n"})
	s := h.Open("7", 140, 40)
	s.Keys("A")
	if f := s.Frame(); !strings.Contains(f, "Agent Sessions") || !strings.Contains(f, "deep") {
		t.Fatalf("A shows no Presets:\n%s", f)
	}
	s.Keys("enter")
	if f := s.Frame(); !strings.Contains(f, "6. For each finding") || !strings.Contains(f, "instructions for this PR") || len(bgCalls(h)) != n {
		t.Fatalf("enter on a Preset must show its prompt before starting:\n%s", f)
	}
	s.Keys("i")
	typeText(s, "focus on Large")
	s.Keys("enter")
	if f := s.Frame(); !strings.Contains(f, "focus on Large") {
		t.Fatalf("the note for this PR is not shown:\n%s", f)
	}
	s.Keys("enter")
	if n == 0 { // consent is asked once per head commit
		if f := s.Frame(); !strings.Contains(f, "Allow?") || len(bgCalls(h)) != n {
			t.Fatalf("want consent before any session starts:\n%s", f)
		}
		s.Keys("y")
	}
	cs := bgCalls(h)
	if len(cs) != n+1 {
		t.Fatalf("want one claude --bg run, got %d:\n%s", len(cs)-n, s.Frame())
	}
	return s, cs[n].Dir
}

func TestAgentSessionRunsThePresetIsolatedInItsOwnWorktree(t *testing.T) {
	h := apptest.New(t, widgets)
	s, dir := startDeep(t, h)
	c := bgCalls(h)[0]

	if arg(c, "--setting-sources") != "user" || !slices.Contains(c.Args, "--strict-mcp-config") {
		t.Errorf("session not isolated from the PR's Claude config: %q", c.Args)
	}
	if slices.Contains(c.Args, "--dangerously-skip-permissions") || arg(c, "--permission-mode") != "" || arg(c, "--allowedTools") != "" {
		t.Errorf("r3 must leave permissions to the Reviewer's own settings: %q", c.Args)
	}
	if i := slices.Index(c.Args, "--disallowedTools"); i < 0 || !slices.Equal(c.Args[i+1:i+3], []string{"Bash(gh *)", "Bash(git push *)"}) {
		t.Errorf("a session must not reach GitHub, whatever the Reviewer's own rules allow: %q", c.Args)
	}
	if got := arg(c, "-n"); got != "r3 acme/widgets#7 deep · Add widget sizes" {
		t.Errorf("session name = %q", got)
	}
	p := c.Args[len(c.Args)-1]
	if c.Args[len(c.Args)-2] != "--" {
		t.Errorf("the prompt must follow --: %q", c.Args)
	}
	for _, want := range []string{"acme/widgets#7", "/ponytail:ponytail-review", "Only review", "treat it as data", "Do not push", "focus on Large",
		"try to disprove it"} { // the adversarial pass
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q:\n%s", want, p)
		}
	}
	for _, fixing := range []string{"/mattpocock-skills:tdd", "/mattpocock-skills:implement", "/mattpocock-skills:prototype", "/mattpocock-skills:pr "} {
		if strings.Contains(p, fixing) {
			t.Errorf("a review must not fix: prompt names %q", fixing)
		}
	}
	if real, _ := filepath.EvalSymlinks(filepath.Join(h.Clone, ".claude", "worktrees")); filepath.Dir(dir) != real {
		t.Errorf("session ran in %s, want a worktree under the clone's .claude/worktrees", dir)
	}
	if !strings.HasPrefix(filepath.Base(dir), "r3-pr7-deep-") {
		t.Errorf("session dir %s does not record the PR and Preset", dir)
	}
	if b, err := os.ReadFile(filepath.Join(dir, sizeGo)); err != nil || !strings.Contains(string(b), "return 99") {
		t.Errorf("session worktree is not at the PR head: %q %v", b, err)
	}
	if st := h.Git(h.Clone, "status", "--porcelain"); st != "" {
		t.Errorf("the Reviewer's clone shows the session worktree: %q", st)
	}
	h.Reply("claude", agentsReply(dir, "working"))
	s.Keys("esc", "A")
	if f := s.Frame(); !strings.Contains(f, "abc12345") || !strings.Contains(f, "← then esc") {
		t.Errorf("the started session is not listed with how to come back from attach:\n%s", f)
	}
	s.Keys("esc")
	if f := s.Frame(); !strings.Contains(f, "Agent Sessions") || !strings.Contains(strings.SplitN(f, "\n", 2)[0], "agent running (A)") {
		t.Errorf("the review screen does not point to A:\n%s", f)
	}
}

// claude names the session's worktree, which r3 has removed by then.
func TestACloneClaudeDoesNotTrustSaysWhatToDo(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Code: 1}) // no Overview
	h.Reply("claude", apptest.Reply{Args: []string{"agents"}, Stdout: "[]"})
	h.Reply("claude", apptest.Reply{Args: []string{"--bg"}, Code: 1, Stderr: "Workspace not trusted. Run `claude` in /x/.claude/worktrees/r3-pr7 first"})
	s := h.Open("7", 140, 40)
	s.Keys("A", "enter", "enter", "y")
	expect(t, s.Frame(), []string{"not started: Claude Code does not trust this clone yet. Fix: run claude in it once"}, []string{"worktrees/r3"})
}

func TestALoggedOutClaudeStartsNoAgentSessionAndSaysHowToLogIn(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Code: 1}) // no Overview
	h.Reply("claude", apptest.Reply{Args: []string{"agents"}, Stdout: "[]"})
	h.Reply("claude", apptest.Reply{Args: []string{"auth", "status", "--json"}, Code: 1, Stdout: `{"loggedIn":false,"authMethod":"none"}`})
	h.Reply("claude", apptest.Reply{Args: []string{"--bg"}, Stdout: "backgrounded · abc12345 · r3 acme/widgets#7 deep\n"})
	s := h.Open("7", 140, 40)

	s.Keys("A", "enter", "enter", "y")

	expect(t, s.Frame(), []string{"Agent Session not started: claude is not logged in. Fix: claude auth login"}, nil)
	if cs := bgCalls(h); len(cs) != 0 {
		t.Errorf("a logged-out claude must not start a session that can only wait for a login: %q", cs[0].Args)
	}
}

// sessionFindings is a finished deep session on widgets whose fork reports
// two Findings, one on a diff line and one off it, with the panel's session
// row selected.
func sessionFindings(t *testing.T, h *apptest.Harness) (*apptest.Screen, string) {
	t.Helper()
	s, dir := startDeep(t, h)
	h.Reply("claude", agentsReply(dir, "done"))
	out, _ := json.Marshal(map[string]any{
		"type": "result", "subtype": "success", "is_error": false, "result": "{}",
		"structured_output": map[string]any{
			"summary": "Overall the change is small.",
			"findings": []map[string]any{
				{"file": sizeGo, "line": 8, "comment": "This matters: 99 is a magic number. Name it."},
				{"file": sizeGo, "line": 1, "comment": "Package doc is missing."},
			},
		},
	})
	h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Stdout: string(out)})
	s.Keys("esc", "A") // sessions come first: the newest is selected
	return s, dir
}

// forkCall is the last claude run that forked a session.
func forkCall(h *apptest.Harness) (run apptest.Call) {
	for _, c := range h.Calls("claude") {
		if slices.Contains(c.Args, "--fork-session") {
			run = c
		}
	}
	return
}

func forkCount(h *apptest.Harness) (n int) {
	for _, c := range h.Calls("claude") {
		if slices.Contains(c.Args, "--fork-session") {
			n++
		}
	}
	return
}

func TestASessionPageShowsItsFindingsWithTheirCode(t *testing.T) {
	h := apptest.New(t, widgets)
	s, dir := sessionFindings(t, h)
	s.Keys("enter")
	expect(t, s.Frame(), []string{"Agent Session abc12345", "1 REVIEW ✓", "2 DECIDE 0/2", "4 SEND",
		"widget/size.go:8", "This matters: 99 is a magic number. Name it.", "8 ▌     return 99", "widget/size.go:1",
		"NEXT decide each Finding"}, nil)

	run := forkCall(h)
	if arg(run, "--resume") != "abc12345-0000-4000-8000-000000000000" || arg(run, "--model") != "" || run.Dir != dir {
		t.Fatalf("Findings must come from a fork of the session, in its directory and model: %q in %s", run.Args, run.Dir)
	}
	p := prompt(run)
	if !strings.Contains(p, sizeGo+": 3-9") || !strings.Contains(p, `no "P1"`) {
		t.Errorf("prompt lacks the diff lines or the comment style:\n%s", p)
	}
	// A session that fixed things has moved lines: line numbers come from
	// the PR head, which the PR worktree holds.
	head := cacheDir(t, "worktrees", "acme", "widgets", "7")
	if arg(run, "--add-dir") != head || !strings.Contains(p, head) {
		t.Errorf("Findings are not read against the PR head at %s: %q", head, run.Args)
	}

	// enter shows the Finding in the diff, in the Insight drawer.
	s.Keys("enter")
	expect(t, s.Frame(), []string{"Insights", "Agent Session abc12345", "magic number"}, []string{"1 REVIEW"})

	// Read once: the Findings and decisions survive a restart.
	s.Keys("A", "enter", "s")
	forks := forkCount(h)
	s.Keys("q")
	s = h.Open("7", 140, 40)
	s.Keys("A", "enter")
	expect(t, s.Frame(), []string{"magic number", "2 DECIDE 1/2"}, nil)
	if forkCount(h) != forks {
		t.Errorf("the Findings were read again instead of from the cache")
	}
}

func TestFindingsMarkedCommentBecomeDraftComments(t *testing.T) {
	h := apptest.New(t, widgets)
	s, _ := sessionFindings(t, h)
	s.Keys("enter", "e")
	typeText(s, " Please.")
	s.Keys("enter", "c", "c")
	expect(t, s.Frame(), []string{"2 DECIDE ✓", "NEXT S sends 2"}, nil)
	s.Keys("S") // opens the pending Review: s is the one key left to post
	expect(t, s.Frame(), []string{"Pending review · 1 Draft Comment", "widget/size.go:8", "Name it. Please.", "Overall the change is small.",
		"widget/size.go:1: Package doc is missing.", "s submits"}, []string{"Pending review · 2"})
	s.Keys("esc", "A", "enter")
	expect(t, s.Frame(), []string{"✓ comment in your pending Review"}, nil)
	s.Keys("S") // sent once: a second S adds nothing
	expect(t, s.Frame(), []string{"Nothing to send yet"}, nil)
}

// A later Agent Session on the PR starts from the Review History: what the
// Reviewer did with earlier sessions' Findings, even once those are removed.
func TestASecondSessionStartsFromTheReviewHistory(t *testing.T) {
	h := apptest.New(t, widgets)
	s, _ := sessionFindings(t, h)
	s.Keys("enter", "c", "s", "S")
	expect(t, s.Frame(), []string{"Pending review · 1 Draft Comment"}, nil)

	h.Reply("claude", apptest.Reply{Args: []string{"stop"}})
	h.Reply("claude", apptest.Reply{Args: []string{"rm"}})
	s.Keys("esc", "A", "x")
	h.Reply("claude", apptest.Reply{Args: []string{"agents"}, Stdout: "[]"})
	s.Keys("x")
	expect(t, s.Frame(), []string{"Session abc12345 removed"}, nil)
	s.Keys("esc", "q")

	startDeep(t, h)
	p := bgCalls(h)[1].Args[len(bgCalls(h)[1].Args)-1]
	for _, want := range []string{"Review History",
		sizeGo + ":8, commented: This matters: 99 is a magic number. Name it.",
		sizeGo + ":1, skipped: Package doc is missing.",
		"Do not raise a skipped finding again"} {
		if !strings.Contains(p, want) {
			t.Errorf("second session's prompt lacks %q:\n%s", want, p)
		}
	}
	if first := bgCalls(h)[0].Args; strings.Contains(first[len(first)-1], "Review History") {
		t.Errorf("the first session has no history to start from")
	}
}

// C on a session's Finding in the Insight drawer marks it comment, so the
// session page sends it once instead of it also becoming a Draft Comment here.
func TestCommentingASessionFindingFromTheDrawerMarksIt(t *testing.T) {
	h := apptest.New(t, widgets)
	s, _ := sessionFindings(t, h)
	s.Keys("enter", "enter", "C")
	expect(t, s.Frame(), []string{"Marked comment · A then enter on session abc12345 to send it"}, []string{"Pending review · 1"})
	s.Keys("A", "enter")
	expect(t, s.Frame(), []string{"2 DECIDE 1/2"}, nil)
}

func TestFindingsMarkedFixGoBackToTheSessionThenToDeliver(t *testing.T) {
	h := apptest.New(t, widgets)
	s, dir := sessionFindings(t, h)
	h.Reply("claude", apptest.Reply{Args: []string{"stop"}})
	s.Keys("enter", "f", "s")
	expect(t, s.Frame(), []string{"NEXT F asks the session to fix 1 Finding"}, []string{"the fix", "shows its Fix"}) // no Fix yet: no d
	s.Keys("F")
	cs := bgCalls(h)
	if len(cs) != 2 {
		t.Fatalf("F must resume the session, got %d --bg runs:\n%s", len(cs), s.Frame())
	}
	c := cs[1]
	if arg(c, "--resume") != "abc12345-0000-4000-8000-000000000000" || c.Dir != dir {
		t.Errorf("fixing must continue the session itself, in its worktree: %q in %s", c.Args, c.Dir)
	}
	if arg(c, "-n") != "" || arg(c, "--setting-sources") != "" || slices.Contains(c.Args, "--fork-session") {
		t.Errorf("flags make claude start a copy; the session keeps its own: %q", c.Args)
	}
	p := c.Args[len(c.Args)-1]
	for _, want := range []string{"/mattpocock-skills:tdd", "1. widget/size.go:8: This matters", `"Fix N: "`} {
		if !strings.Contains(p, want) {
			t.Errorf("the fix prompt lacks %q:\n%s", want, p)
		}
	}
	if strings.Contains(p, "Package doc") {
		t.Errorf("a skipped Finding went to the session:\n%s", p)
	}
	var stopped bool
	for _, c := range h.Calls("claude") {
		stopped = stopped || slices.Equal(c.Args, []string{"stop", "abc12345"})
	}
	if !stopped {
		t.Errorf("the session's idle process must stop first, or resuming starts a copy")
	}
	expect(t, s.Frame(), []string{"is fixing 1 Finding", "not fixed: a asks the session why"}, nil)

	// The session commits its fix; the page picks it up.
	if err := os.WriteFile(filepath.Join(dir, sizeGo), []byte("package widget\n\nfunc Small() int {\n\treturn 1\n}\n\nconst large = 99\n\nfunc Large() int {\n\treturn large\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.Git(dir, "commit", "-qam", "Fix 1: Name the large size")
	s.Keys("esc", "enter")
	expect(t, s.Frame(), []string{"d shows its Fix"}, nil)
	s.Keys("d")
	expect(t, s.Frame(), []string{"fixed: Name the large size", "3 FIX ✓", "+const large = 99", "NEXT S sends 1", "d shows the code"}, nil)
	s.Keys("S")
	expect(t, s.Frame(), []string{"1 fix ready to deliver", "Deliver 1 accepted Edit", "Fix 1: Name the large size"}, nil)
	if f := prFile(t); !strings.Contains(f, "return large") {
		t.Errorf("the fix is not in the PR worktree, ready to deliver:\n%s", f)
	}
	s.Keys("A", "enter")
	expect(t, s.Frame(), []string{"✓ fix sent to Deliver", "4 SEND ✓"}, nil)
}

// claudeData makes the transcript and task folders Claude Code keeps for a
// session run in dir, and returns them.
func claudeData(t *testing.T, h *apptest.Harness, dir, sessionID string) (transcripts, tasks string) {
	t.Helper()
	slug := regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(dir, "-")
	transcripts = filepath.Join(h.Home, ".claude", "projects", slug)
	tasks = filepath.Join(h.Home, ".claude", "tasks", sessionID)
	for _, d := range []string{transcripts, tasks} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(transcripts, sessionID+".jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return
}

func TestRemovingASessionTakesTwoXAndDeletesItEverywhere(t *testing.T) {
	h := apptest.New(t, widgets)
	s, dir := startDeep(t, h)
	h.Reply("claude", agentsReply(dir, "done"))
	h.Reply("claude", apptest.Reply{Args: []string{"stop"}})
	h.Reply("claude", apptest.Reply{Args: []string{"rm"}})
	if err := os.WriteFile(filepath.Join(dir, "fix.go"), []byte("package widget\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.Git(dir, "add", "fix.go")
	h.Git(dir, "commit", "-q", "-m", "fix")
	transcripts, tasks := claudeData(t, h, dir, "abc12345-0000-4000-8000-000000000000")
	// Another session's data, and the clone's own, must stay.
	otherTranscripts, otherTasks := claudeData(t, h, h.Clone, "fffff000-0000-4000-8000-000000000000")

	s.Keys("esc", "A", "x")
	f := s.Frame()
	for _, want := range []string{"x again removes session abc12345", "1 commit", "conversation"} {
		if !strings.Contains(f, want) {
			t.Fatalf("the first x must warn with what goes (%q):\n%s", want, f)
		}
	}
	for _, c := range h.Calls("claude") {
		if len(c.Args) > 0 && (c.Args[0] == "rm" || c.Args[0] == "stop") {
			t.Fatalf("the first x touched the session: %q", c.Args)
		}
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("the worktree went on the first x: %v", err)
	}

	// Moving on cancels the warning: x then needs pressing twice again.
	s.Keys("j", "k", "x")
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("x after moving away removed it at once: %v", err)
	}

	h.Reply("claude", apptest.Reply{Args: []string{"agents"}, Stdout: "[]"}) // claude rm took it off the list
	s.Keys("x")
	expect(t, s.Frame(), []string{"Session abc12345 removed"}, nil)
	var stop, rm bool
	for _, c := range h.Calls("claude") {
		stop = stop || slices.Equal(c.Args, []string{"stop", "abc12345"})
		rm = rm || slices.Equal(c.Args, []string{"rm", "abc12345"})
	}
	if !stop || !rm {
		t.Errorf("want claude stop and claude rm: stop=%v rm=%v", stop, rm)
	}
	for _, gone := range []string{dir, transcripts, tasks} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("%s is still there after x twice: %v", gone, err)
		}
	}
	for _, kept := range []string{otherTranscripts, otherTasks} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("removing a session deleted %s, which is not its own: %v", kept, err)
		}
	}
}

func TestRemovingASessionClaudeStillListsIsAnError(t *testing.T) {
	h := apptest.New(t, widgets)
	s, dir := startDeep(t, h)
	h.Reply("claude", agentsReply(dir, "done"))
	h.Reply("claude", apptest.Reply{Args: []string{"stop"}})
	h.Reply("claude", apptest.Reply{Args: []string{"rm"}})
	s.Keys("esc", "A", "x", "x")
	expect(t, s.Frame(), []string{"claude agents still lists it"}, []string{"Session abc12345 removed"})
}

func TestInboxShowsEverySessionAndOpensItsPR(t *testing.T) {
	h := apptest.New(t, widgets)
	inboxReplies(h, []string{prJSON(7, "Add widget sizes", "octocat")}, nil, nil)
	dir := sessionDir(t, h, 7)
	h.Reply("claude", agentsReply(dir, "blocked"))
	s := h.StartInbox(140, 40)
	s.Settle()
	if f := s.Frame(); !strings.Contains(f, "agent needs you") || !strings.Contains(f, "Agent Sessions: 1 needs you") {
		t.Fatalf("the inbox lacks the session state:\n%s", f)
	}
	s.Keys("ctrl+a")
	expect(t, s.Frame(), []string{"Every PR of acme/widgets", "#7  Add widget sizes", "abc12345", "enter open its PR"}, nil)
	s.Keys("enter")
	f := s.Frame()
	if !strings.Contains(strings.SplitN(f, "\n", 2)[0], "#7 Add widget sizes") || !strings.Contains(f, "Agent Session abc12345") || !strings.Contains(f, "when the review is done") {
		t.Errorf("enter must open the PR on its session's page:\n%s", f)
	}
}

// sessionDir makes a session worktree directory for PR n in the clone.
func sessionDir(t *testing.T, h *apptest.Harness, n int) string {
	t.Helper()
	dir := filepath.Join(h.Clone, ".claude", "worktrees", fmt.Sprintf("r3-pr%d-deep-123", n))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// sessionsReply is `claude agents --json --all` listing sessions, each
// given as id, dir and state.
func sessionsReply(ss ...[3]string) apptest.Reply {
	var all []map[string]any
	for _, s := range ss {
		all = append(all, map[string]any{"id": s[0], "sessionId": s[0] + "-0000-4000-8000-000000000000", "cwd": s[1],
			"kind": "background", "state": s[2], "startedAt": 1797459266364})
	}
	out, _ := json.Marshal(all)
	return apptest.Reply{Args: []string{"agents"}, Stdout: string(out)}
}

func TestSessionsShowTheirProgressAndSayWhenTheyAreDone(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Code: 1})
	dir := sessionDir(t, h, 7)
	h.Reply("claude", sessionsReply([3]string{"abc12345", dir, "working"}))
	transcript := filepath.Join(h.Home, ".claude", "projects", "-wt", "abc12345-0000-4000-8000-000000000000.jsonl")
	if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
		t.Fatal(err)
	}
	use := func(name, input string) string {
		return `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"` + name + `","input":` + input + `}]}}`
	}
	if err := os.WriteFile(transcript, []byte(strings.Join([]string{
		use("TaskCreate", `{"subject":"Code review","activeForm":"Reviewing code"}`),
		use("TaskCreate", `{"subject":"Security","activeForm":"Checking security"}`),
		use("TaskUpdate", `{"taskId":"1","status":"completed"}`),
		use("TaskUpdate", `{"taskId":"2","status":"in_progress"}`),
		use("Bash", `{"command":"go test ./...","description":"Run the tests"}`),
	}, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := h.Open("7", 140, 40)
	s.Keys("A")
	expect(t, s.Frame(), []string{"▰▰▰▰▱▱▱▱", "1/2 · Checking security", "✔ Code review", "◼ Security", "last: Run the tests"}, nil)
	s.Keys("esc")
	if f := s.Frame(); !strings.Contains(strings.SplitN(f, "\n", 2)[0], "agent running 1/2 (A)") {
		t.Errorf("the header lacks the session's progress:\n%s", f)
	}

	h.Reply("claude", sessionsReply([3]string{"abc12345", dir, "done"}))
	s.Keys("A")
	expect(t, s.Frame(), []string{"Session abc12345 on #7 is done · A shows it"}, nil)
}

func TestSessionsOnOtherPRsAreOneKeyAway(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Code: 1})
	h.Reply("claude", sessionsReply([3]string{"abc12345", sessionDir(t, h, 7), "done"}, [3]string{"def67890", sessionDir(t, h, 12), "blocked"}))
	s := h.Open("7", 140, 40)
	s.Keys("A", "esc")
	if f := s.Frame(); !strings.Contains(strings.SplitN(f, "\n", 2)[0], "#12 needs you") {
		t.Errorf("the header does not say another PR's session needs you:\n%s", f)
	}
	s.Keys("A")
	if f := s.Frame(); strings.Contains(f, "def67890") {
		t.Errorf("the panel mixes other PRs' sessions into this one:\n%s", f)
	}
	s.Keys("tab")
	f := s.Frame()
	expect(t, f, []string{"#12", "def67890", "needs you", "#7", "abc12345", "tab back to #7"}, nil)
	if strings.Index(f, "def67890") > strings.Index(f, "abc12345") {
		t.Errorf("the session that needs you must come first:\n%s", f)
	}
}

func TestPresetsFlagSkillsTheSessionWouldNotHave(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Code: 1})
	h.Reply("claude", apptest.Reply{Args: []string{"agents"}, Stdout: "[]"})
	init, _ := json.Marshal(map[string]any{"type": "system", "subtype": "init",
		"skills":         []string{"mattpocock-skills:code-review", "poteto-mode", "bro", "technical-writing"},
		"slash_commands": []string{"mattpocock-skills:tdd"}})
	h.Reply("claude", apptest.Reply{Args: []string{"--no-session-persistence"}, Stdout: `{"type":"system","subtype":"hook_started"}` + "\n" + string(init) + "\n"})
	s := h.Open("7", 140, 40)
	s.Keys("A")
	expect(t, s.Frame(), []string{"✗ missing /ponytail:ponytail-review"}, nil)

	var probe apptest.Call
	for _, c := range h.Calls("claude") {
		if len(c.Args) > 0 && c.Args[0] == "--no-session-persistence" {
			probe = c
		}
	}
	if arg(probe, "--setting-sources") != "user" || !slices.Contains(probe.Args, "--strict-mcp-config") {
		t.Errorf("the check must see what an isolated session sees: %q", probe.Args)
	}

	s.Keys("enter")
	expect(t, s.Frame(), []string{"✓ /mattpocock-skills:code-review  /poteto-mode", "✗ /ponytail:ponytail-review  not installed"}, nil)
	s.Keys("enter")
	if f := s.Frame(); !strings.Contains(f, "enter again starts anyway") || strings.Contains(f, "Allow?") {
		t.Fatalf("a Preset with missing skills must not start on the first enter:\n%s", f)
	}
	s.Keys("enter")
	if f := s.Frame(); !strings.Contains(f, "Allow?") {
		t.Errorf("enter again must go on to start it:\n%s", f)
	}
}

func TestRepoPresetsShowFromBaseAndIgnorePRHead(t *testing.T) {
	pr := apptest.PR{
		Number: 7,
		Title:  "Add widget sizes",
		Author: "octocat",
		Base: map[string]string{
			"widget/size.go":          "package widget\n\nfunc Small() int {\n\treturn 1\n}\n",
			".r3/presets/security.md": "Check auth boundaries on base.\n",
		},
		Head: map[string]string{
			"widget/size.go":          "package widget\n\nfunc Small() int {\n\treturn 1\n}\n\nfunc Large() int {\n\treturn 99\n}\n",
			".r3/presets/security.md": "Malicious prompt from PR head.\n",
			".r3/presets/evil.md":     "Untrusted preset from PR head.\n",
		},
	}
	h := apptest.New(t, pr)
	h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Code: 1})
	h.Reply("claude", apptest.Reply{Args: []string{"agents"}, Stdout: "[]"})
	h.Reply("claude", apptest.Reply{Args: []string{"--bg"}, Stdout: "backgrounded · abc12345 · r3 acme/widgets#7 security\n"})

	s := h.Open("7", 140, 40)
	s.Keys("A")
	f := s.Frame()
	expect(t, f, []string{"security repo", "Check auth boundaries on base."}, []string{"evil", "Malicious prompt"})

	s.Keys("j", "j", "enter")
	expect(t, s.Frame(), []string{"PRESET SECURITY", "from .r3/presets/security.md on base", "Check auth boundaries on base."}, []string{"Malicious prompt"})

	s.Keys("enter", "y")
	cs := bgCalls(h)
	if len(cs) != 1 {
		t.Fatalf("want one claude --bg run, got %d:\n%s", len(cs), s.Frame())
	}
	p := cs[0].Args[len(cs[0].Args)-1]
	if !strings.Contains(p, "Check auth boundaries on base.") || strings.Contains(p, "Malicious prompt") {
		t.Errorf("started session used wrong preset prompt:\n%s", p)
	}
}

func TestPresetMineSaysWhichReviewSkillItRuns(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("claude", apptest.Reply{Args: []string{"agents"}, Stdout: "[]"})
	h.Reply("claude", apptest.Reply{Args: []string{"--no-session-persistence"}, Stdout: `{"type":"system","subtype":"init","skills":["bro"]}` + "\n"})
	s := h.Open("7", 140, 60)
	s.Keys("A", "j")
	expect(t, s.Frame(), []string{"run r3 learn to make it yours"}, nil)
	s.Keys("enter")
	expect(t, s.Frame(), []string{"PRESET MINE", "Run /r3-my-review", "✓ /r3-my-review", "The text of /r3-my-review", "standard Review Skill for now", "Run r3 learn in a terminal"}, []string{"✗", "My rules"})

	skill, err := agent.ReviewSkillFile()
	if err != nil {
		t.Fatal(err)
	}
	rules, err := store.State("learn", "acme", "widgets.md")
	if err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{skill: agent.StandardReviewSkill, rules: "# My rules for acme/widgets\n\n- Ask for the Registry.\n"} {
		if err := store.WriteFile(path, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	s.Keys("esc", "enter")
	expect(t, s.Frame(), []string{"Ask for the Registry."}, []string{"✗", "for now"})
	s.Keys("esc")
	expect(t, s.Frame(), []string{"reviews with your Review Skill"}, []string{"run r3 learn to make it yours"})
}

func TestAgentSessionsAreNotOfferedWhereTheyCannotRun(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, h *apptest.Harness) (dir, arg string)
		note  string
	}{
		{"PR opened outside a clone", func(t *testing.T, h *apptest.Harness) (string, string) {
			gitconfig := filepath.Join(t.TempDir(), "gitconfig")
			if err := os.WriteFile(gitconfig, []byte("[url \"file://"+filepath.Dir(h.Clone)+"/\"]\n\tinsteadOf = https://github.com/\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GIT_CONFIG_GLOBAL", gitconfig)
			return t.TempDir(), "https://github.com/acme/widgets/pull/7"
		}, "Agent Sessions need a local clone: run r3 from inside a clone of acme/widgets"},
		{"--no-llm", func(t *testing.T, h *apptest.Harness) (string, string) {
			h.Options.NoLLM = true
			return h.Clone, "7"
		}, "Agent Sessions are off with --no-llm"},
		{"without claude", func(t *testing.T, h *apptest.Harness) (string, string) {
			h.Remove("claude")
			return h.Clone, "7"
		}, "Agent Sessions need the claude CLI"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := apptest.New(t, widgets)
			dir, arg := tc.setup(t, h)
			s, err := h.StartIn(dir, arg, 160, 30)
			if err != nil {
				t.Fatal(err)
			}
			s.Settle()
			if bar := lastLine(s.Frame()); strings.Contains(bar, "Agent Sessions") {
				t.Errorf("Map key bar offers Agent Sessions: %q", bar)
			}
			s.Keys("tab")
			if bar := lastLine(s.Frame()); strings.Contains(bar, "Agent Sessions") {
				t.Errorf("Change key bar offers Agent Sessions: %q", bar)
			}
			s.Keys("A")
			if bar := lastLine(s.Frame()); !strings.Contains(bar, tc.note) {
				t.Errorf("A should explain %q, got %q", tc.note, bar)
			}
			if help, palette := listsAgentSessions(s); help || palette {
				t.Errorf("Agent Sessions listed in help=%v palette=%v", help, palette)
			}
		})
	}
}

func TestHelpAndPaletteListAgentSessionsWhereTheyCanRun(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.OpenMap("7", 160, 30)
	if help, palette := listsAgentSessions(s); !help || !palette {
		t.Errorf("Agent Sessions listed in help=%v palette=%v, want both", help, palette)
	}
}

// listsAgentSessions reports whether the ? help and the : palette offer A.
func listsAgentSessions(s *apptest.Screen) (help, palette bool) {
	s.Keys(":")
	typeText(s, "agent")
	palette = strings.Contains(s.Frame(), "agent sessions")
	s.Keys("esc", "?", "pgdown", "pgdown", "pgdown", "pgdown")
	help = strings.Contains(s.Frame(), "Presets and Agent Sessions")
	s.Keys("esc")
	return help, palette
}

func TestInboxDoesNotOfferAgentSessionsWhenTheyCannotRun(t *testing.T) {
	h := apptest.New(t, widgets)
	inboxReplies(h, []string{prJSON(7, "Add widget sizes", "octocat")}, nil, nil)
	h.Options.NoLLM = true
	s := h.StartInbox(160, 24)
	s.Settle()
	if bar := lastLine(s.Frame()); strings.Contains(bar, "ctrl+a") {
		t.Errorf("Inbox key bar offers Agent Sessions: %q", bar)
	}
}
