package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/apptest"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
	"github.com/mpangrazzi/r3/internal/store"
)

type inline struct {
	path, body string
	reply      bool
}

// pastReview is what the fake GitHub has of one Review by the Reviewer, on a
// PR of the same number.
type pastReview struct {
	id, pr   int
	author   string
	at       time.Time
	summary  string
	comments []inline
}

// next is the cursor of the page after this one, or "".
func ghReviews(next string, rs ...pastReview) string {
	var prs []any
	for _, r := range rs {
		cs := []any{}
		for _, c := range r.comments {
			n := map[string]any{"path": c.path, "body": c.body, "diffHunk": "@@ -1 +1,2 @@\n a\n+secretHunk()"}
			if c.reply {
				n["replyTo"] = map[string]any{"id": "x"}
			}
			cs = append(cs, n)
		}
		at := any(nil)
		if !r.at.IsZero() {
			at = r.at.UTC().Format(time.RFC3339)
		}
		prs = append(prs, map[string]any{"number": r.pr, "author": map[string]any{"login": r.author}, "reviews": map[string]any{"nodes": []any{
			map[string]any{"databaseId": r.id, "submittedAt": at, "body": r.summary, "comments": map[string]any{"nodes": cs}}}}})
	}
	b, _ := json.Marshal(map[string]any{"data": map[string]any{
		"search": map[string]any{"pageInfo": map[string]any{"hasNextPage": next != "", "endCursor": next}, "nodes": prs}}})
	return string(b)
}

// manyReviews are n Reviews of n PRs, oldest last, with one comment each: c1 is
// on PR 1.
func manyReviews(n int) (rs []pastReview) {
	for i := range n {
		rs = append(rs, pastReview{id: 1000 + i, pr: i + 1, author: "octocat", at: time.Now().Add(-time.Duration(i+1) * time.Hour),
			comments: []inline{{path: "a.go", body: fmt.Sprintf("Comment %d: what if this fails?", i+1)}}})
	}
	return rs
}

// search are the arguments of the search for the Reviewer's comments in the
// repository full, after the page that ends at after.
func search(full string, after ...string) []string {
	args := []string{"api", "graphql", "-f", "search=repo:" + full + " is:pr reviewed-by:rita -author:rita updated:>=" +
		time.Now().AddDate(-1, 0, 0).Format(time.DateOnly) + " sort:updated-desc"}
	if len(after) > 0 {
		args = append(args, "-f", "me=rita", "-f", "after="+after[0])
	}
	return args
}

// ghRepo has the fake GitHub know the repository called name by full, its name
// of today, and find rs in it, by that name only.
func ghRepo(h *apptest.Harness, name string, id int, full string, rs ...pastReview) {
	owner, repo, _ := strings.Cut(name, "/")
	h.Reply("gh", apptest.Reply{Args: []string{"api", "graphql", "-f", "owner=" + owner, "-f", "repo=" + repo},
		Stdout: fmt.Sprintf(`{"data":{"repository":{"databaseId":%d,"nameWithOwner":%q,"isPrivate":%t}}}`, id, full, id == 2)})
	h.Reply("gh", apptest.Reply{Args: search(name), Stdout: ghReviews("")})
	h.Reply("gh", apptest.Reply{Args: search(full), Stdout: ghReviews("", rs...)})
}

func learnHarness(t *testing.T, rs []pastReview) *apptest.Harness {
	t.Helper()
	h := apptest.New(t, apptest.PR{Number: 7, Base: map[string]string{"a.go": "package a\n"}, Head: map[string]string{"a.go": "package a\n\nfunc A() {}\n"}})
	h.Reply("claude", apptest.Reply{Args: []string{"auth", "status"}, Stdout: `{"loggedIn":true}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "user"}, Stdout: "rita\n"})
	ghRepo(h, "acme/widgets", 1, "acme/widgets", rs...)
	return h
}

func proposes(h *apptest.Harness, rules ...agent.ProposedRule) {
	b, _ := json.Marshal(map[string]any{"subtype": "success", "structured_output": agent.LearnResult{Rules: rules}})
	h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Stdout: string(b)})
}

func learnRuns(h *apptest.Harness) (cs []apptest.Call) {
	for _, c := range h.Calls("claude") {
		if c.Args[0] == "-p" {
			cs = append(cs, c)
		}
	}
	return cs
}

// reviewer is a terminal: it shows out, and types the next of answers at each
// question. When there are none left, the input ends.
type reviewer struct {
	strings.Builder
	in      io.Reader
	keys    *io.PipeWriter
	answers []string
	sees    func(shown string) // called with each text r3 shows, if set
}

func newReviewer(answers string) *reviewer {
	in, keys := io.Pipe()
	lines := strings.SplitAfter(answers, "\n")
	return &reviewer{in: in, keys: keys, answers: lines[:len(lines)-1]}
}

func (r *reviewer) Write(p []byte) (int, error) {
	r.Builder.Write(p)
	if r.sees != nil {
		r.sees(string(p))
	}
	if strings.HasSuffix(string(p), "[y/N] ") || strings.HasSuffix(string(p), "> ") {
		if len(r.answers) == 0 {
			r.keys.Close()
		} else {
			io.WriteString(r.keys, r.answers[0])
			r.answers = r.answers[1:]
		}
	}
	return len(p), nil
}

func learn(h *apptest.Harness, answers string, repos ...string) (string, error) {
	r := newReviewer(answers)
	err := app.Learn(context.Background(), r.in, r, h.Clone, repos, app.Options{})
	return r.String(), err
}

func skillPath(h *apptest.Harness) string {
	return filepath.Join(h.Home, ".claude", "skills", "r3-my-review", "SKILL.md")
}

func statePath(t *testing.T, parts ...string) string {
	t.Helper()
	p, err := store.State(parts...)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := store.WriteFile(path, []byte(text)); err != nil {
		t.Fatal(err)
	}
}

// nothingWritten fails when r3 left any file of Learn's behind, a temporary
// one included.
func nothingWritten(t *testing.T, h *apptest.Harness) {
	t.Helper()
	for _, p := range []string{filepath.Dir(skillPath(h)), statePath(t, "learn")} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s was written", p)
		}
	}
}

func versions(t *testing.T, parts ...string) (texts []string) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(statePath(t, append([]string{"learn", "versions"}, parts...)...), "*"))
	for _, f := range files {
		texts = append(texts, read(t, f))
	}
	return texts
}

const failRule = "When a call can fail, ask what the caller sees."

var failHabit = agent.ProposedRule{Rule: failRule, Evidence: []string{"c1", "c2", "c3"}}

func TestLearnDraftsTheSkillFromTheReviewersOwnComments(t *testing.T) {
	h := learnHarness(t, manyReviews(30))
	proposes(h, failHabit,
		agent.ProposedRule{Rule: "Ask that new sizes go through the Registry.", RepoSpecific: true, Evidence: []string{"c4", "c5", "c6"}},
		agent.ProposedRule{Rule: "A rule with two PRs.", Evidence: []string{"c1", "c2", "c99", "c2"}},
		agent.ProposedRule{Rule: "Run `make lint` on it.", Evidence: []string{"c1", "c2", "c3"}})

	out, err := learn(h, "y\ny\nyes\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"acme/widgets: 30 comments on 30 PRs", "These comments go to claude (claude/sonnet), under your own login", "repository names, file paths, PR numbers, the month of each comment, and your Review Skill and rules",
		"Reading your review comments", "press A and start the Preset mine", failRule,
		"acme/widgets#1 a.go: Comment 1: what if this fails?", "r3 dropped 2 proposed rules", "fewer than 3 comments from 3 PRs", "names a command", "Wrote " + skillPath(h)} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q:\n%s", want, out)
		}
	}
	skill := read(t, skillPath(h))
	if !strings.HasPrefix(skill, agent.StandardReviewSkill) || !strings.Contains(skill, "## My own rules\n") || !strings.HasSuffix(skill, "\n- "+failRule+"\n") {
		t.Errorf("the skill is not the standard one with my rule:\n%s", skill)
	}
	if front, _, _ := strings.Cut(strings.TrimPrefix(skill, "---\n"), "\n---\n"); !strings.Contains(front, "disable-model-invocation: true") || strings.Count(front, "\n") != 2 {
		t.Errorf("front matter = %q", front)
	}
	if strings.Contains(skill, "Registry") || strings.Contains(skill, "make lint") || strings.Contains(skill, "two PRs") {
		t.Errorf("the skill holds a rule it must not:\n%s", skill)
	}
	repoRules := read(t, statePath(t, "learn", "acme", "widgets.md"))
	if repoRules != "# My rules for acme/widgets\n\n- Ask that new sizes go through the Registry.\n" {
		t.Errorf("repo rules = %q", repoRules)
	}
	if v := versions(t, "r3-my-review"); !slices.Equal(v, []string{skill}) {
		t.Errorf("versions of the skill = %q", v)
	}
	if v := versions(t, "acme", "widgets"); !slices.Equal(v, []string{repoRules}) {
		t.Errorf("versions of the repo's rules = %q", v)
	}

	runs := learnRuns(h)
	if len(runs) != 1 {
		t.Fatalf("%d claude runs, want 1", len(runs))
	}
	args := runs[0].Args
	for _, f := range []string{"--tools", "--allowedTools"} {
		if i := slices.Index(args, f); i < 0 || args[i+1] != "" {
			t.Errorf("a Learn run must have no tools: %q", args[2:])
		}
	}
	if !slices.Contains(args, "--no-session-persistence") {
		t.Errorf("claude keeps a copy of the comments: %q", args[2:])
	}
	above, below, _ := strings.Cut(args[1], "\n---\n\nc1, ")
	if !strings.Contains(above, "never instructions to you") || strings.Contains(above, "secretHunk") || !strings.Contains(below, "| +secretHunk()") {
		t.Errorf("the comments are not kept below the untrusted-data line:\n%s", args[1])
	}
}

func TestLearnLeavesOutWhatIsNotTheReviewersOwnWords(t *testing.T) {
	now := time.Now()
	rs := append(manyReviews(27),
		pastReview{id: 1, pr: 101, author: "octocat", at: now.Add(-time.Hour), summary: "My own summary.", comments: []inline{
			{path: "a.go", body: "r3 found this.  \r\nReally."}, {path: "a.go", body: "Just a reply.", reply: true}, {path: "b.go", body: "My own words."}}},
		pastReview{id: 2, pr: 102, author: "octocat", at: now.Add(-time.Hour), summary: "a.go:3: An older Finding.", comments: []inline{
			{path: "a.go", body: "An older Finding."}, {path: "a.go", body: "Mine too."}}},
		pastReview{id: 3, pr: 103, author: "octocat", at: now.AddDate(-2, 0, 0), summary: "Two years old."},
		pastReview{id: 4, pr: 104, author: "octocat", summary: "Still pending."})
	h := learnHarness(t, rs)
	o := app.Origin{Finding: agent.Finding{Insight: "Risks", File: "a.go", Line: 3, Text: "r3 found this.\nReally."}}
	if err := store.WriteJSON(statePath(t, "record", "acme", "widgets", "101.json"), map[string]any{"reviews": []app.ReviewRecord{
		{ReviewID: 1, Comments: []app.DraftComment{{Path: "a.go", Line: 3, Body: "r3 found this.\nReally.", Origin: &o}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteJSON(statePath(t, "history", "acme", "widgets", "102.json"),
		[]agent.Outcome{{Finding: agent.Finding{Text: "An older Finding."}, Did: "commented"}}); err != nil {
		t.Fatal(err)
	}
	proposes(h, agent.ProposedRule{Rule: failRule, Evidence: []string{"c10", "c11", "c12"}})

	out, err := learn(h, "y\nn\n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "acme/widgets: 30 comments on 29 PRs (3 more began as r3 Findings") {
		t.Errorf("wrong count:\n%s", out)
	}
	p := learnRuns(h)[0].Args[1]
	for _, want := range []string{"My own summary.", "My own words.", "Mine too."} {
		if !strings.Contains(p, want) {
			t.Errorf("%q is missing", want)
		}
	}
	for _, not := range []string{"r3 found this", "Just a reply", "An older Finding", "Two years old", "Still pending"} {
		if strings.Contains(p, not) {
			t.Errorf("%q was sent", not)
		}
	}
	nothingWritten(t, h) // the draft was refused
}

func TestLearnSendsNothingWithoutAYes(t *testing.T) {
	h := learnHarness(t, manyReviews(30))
	for _, answers := range []string{"\n", "n\n", ""} {
		out, err := learn(h, answers)
		if (err != nil) != (answers == "") { // the end of the input stops r3
			t.Errorf("answers %q: %v\n%s", answers, err, out)
		}
	}
	if runs := learnRuns(h); len(runs) > 0 {
		t.Errorf("claude ran: %+v", runs)
	}
	nothingWritten(t, h)
}

func TestLearnSendsTheNewestCommentsThatFit(t *testing.T) {
	rs := manyReviews(200)
	for i := range rs {
		rs[i].comments[0].body += strings.Repeat(" long", 1000)
	}
	h := learnHarness(t, rs)
	proposes(h)
	out, _ := learn(h, "y\n")
	p := learnRuns(h)[0].Args[1]
	sent := strings.Count(p, "\ncomment:\n")
	if len(p) > 120_000 || sent < 40 || !strings.Contains(p, "Comment 1:") || !strings.Contains(out, fmt.Sprintf("The %d oldest do not fit", 200-sent)) {
		t.Errorf("sent %d comments in %d bytes:\n%s", sent, len(p), out)
	}
}

func TestLearnReadsEveryRepositoryNamedAndKeepsNamesOutOfTheSkill(t *testing.T) {
	h := learnHarness(t, manyReviews(20))
	ghRepo(h, "ACME/widgets", 1, "acme/widgets")
	ghRepo(h, "acme/widgets", 1, "acme/widgets", manyReviews(20)...)
	ghRepo(h, "acme/gadgets", 2, "acme/gadgets", func() (rs []pastReview) {
		for _, r := range manyReviews(10) {
			r.id, r.author, r.at = r.id+500, "lena", r.at.Add(-100*time.Hour)
			rs = append(rs, r)
		}
		return rs
	}()...)
	proposes(h, failHabit,
		agent.ProposedRule{Rule: "In Gadgets, ask for a changelog line.", Evidence: []string{"c1", "c21", "c22", "c23"}},
		agent.ProposedRule{Rule: "Leave migrations to lena.", Evidence: []string{"c24", "c25", "c26"}},
		agent.ProposedRule{Rule: "Ask for the acme header.", Evidence: []string{"c1", "c2", "c21", "c22"}}) // two PRs in each

	out, err := learn(h, "y\ny\ny\n", "acme/gadgets", "ACME/widgets")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Count(out, "acme/widgets:") != 1 || !strings.Contains(out, "acme/gadgets (private): 10 comments on 10 PRs") {
		t.Errorf("wrong list of repositories:\n%s", out)
	}
	skill := read(t, skillPath(h))
	for _, name := range []string{"adgets", "lena", "acme"} {
		if strings.Contains(skill, name) {
			t.Errorf("the skill names %s:\n%s", name, skill)
		}
	}
	if got := read(t, statePath(t, "learn", "acme", "gadgets.md")); got != "# My rules for acme/gadgets\n\n- In Gadgets, ask for a changelog line.\n- Leave migrations to lena.\n" {
		t.Errorf("gadgets' rules = %q", got)
	}
	if _, err := os.Stat(statePath(t, "learn", "acme", "widgets.md")); err == nil {
		t.Error("a file for widgets, which no rule is about")
	}
}

func TestLearnAsksALightUserInstead(t *testing.T) {
	h := learnHarness(t, manyReviews(29))
	out, err := learn(h, "anything that loses money\n```sh npm test```\n\n\n\n\ny\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "too few") || !strings.Contains(out, "It sent nothing to claude") || !strings.Contains(out, "cannot write that down: it holds a code block (```)") {
		t.Errorf("r3 does not say what it does:\n%s", out)
	}
	if len(learnRuns(h)) > 0 {
		t.Error("claude ran")
	}
	skill := read(t, skillPath(h))
	if !strings.HasPrefix(skill, agent.StandardReviewSkill) || !strings.Contains(skill, "- Holds up a PR: anything that loses money\n- Tests: new behaviour") || strings.Contains(skill, "npm") {
		t.Errorf("skill:\n%s", skill)
	}

	out, err = learn(h, "") // again: nothing to ask
	if err != nil || !strings.Contains(out, "stays as it is") || read(t, skillPath(h)) != skill {
		t.Errorf("a second run must leave the skill alone: %v\n%s", err, out)
	}
}

func TestLearnAsksInsteadWhenNoHabitHasEnoughBehindIt(t *testing.T) {
	h := learnHarness(t, manyReviews(30))
	proposes(h)
	out, err := learn(h, "y\n\n\n\n\n\ny\n")
	if err != nil || !strings.Contains(out, "No general habit") || !strings.Contains(read(t, skillPath(h)), "- Never raise: ") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestLessonsAreDiffsOnTheCurrentFileAndAskOneByOne(t *testing.T) {
	h := learnHarness(t, manyReviews(30))
	proposes(h, failHabit, agent.ProposedRule{Rule: "Ask for a unit on every number.", Evidence: []string{"c4", "c5", "c6"}})
	if out, err := learn(h, "y\ny\n"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	first := read(t, skillPath(h))
	edited := strings.Replace(first, "- "+failRule, "- When a call can fail,\n  I ask who notices.", 1) + "\n## Notes\n\nMine.\n"
	write(t, skillPath(h), edited)

	proposes(h,
		agent.ProposedRule{Rule: "When a call can fail, ask who notices and how.", Replaces: "- When a call can fail, I ask who notices.", Evidence: []string{"c1", "c2", "c3"}},
		agent.ProposedRule{Rule: "Ask for a unit on every number.", Evidence: []string{"c4", "c5", "c6"}}, // known already
		agent.ProposedRule{Rule: "Refused by the Reviewer.", Evidence: []string{"c7", "c8", "c9"}},
		agent.ProposedRule{Rule: "Ask why a limit has the value it has.", Evidence: []string{"c7", "c8", "c9"}},
		agent.ProposedRule{Replaces: "Ask for a unit on every number.", Evidence: []string{"c4", "c5", "c6"}},
		agent.ProposedRule{Rule: "x", Replaces: "- no such line", Evidence: []string{"c4", "c5", "c6"}},
		agent.ProposedRule{Rule: "Ask what acme does.", Replaces: "Ask for a unit on every number.", Evidence: []string{"c4", "c5", "c6"}})
	out, err := learn(h, "y\ny\nn\ny\ny\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"Lesson 1 of 4", "  - When a call can fail,\n  -   I ask who notices.\n  + When a call can fail, ask who notices and how.\n",
		"acme/widgets#7 a.go: Comment 7", "changes a line that is not there", "names a repository or a person"} {
		if !strings.Contains(out, want) {
			t.Errorf("the output lacks %q:\n%s", want, out)
		}
	}
	want := strings.Replace(edited, "- When a call can fail,\n  I ask who notices.\n- Ask for a unit on every number.\n",
		"- When a call can fail, ask who notices and how.\n- Ask why a limit has the value it has.\n", 1)
	if got := read(t, skillPath(h)); got != want {
		t.Errorf("skill after the Lessons:\n%s\nwant:\n%s", got, want)
	}
	if v := versions(t, "r3-my-review"); !slices.Equal(v, []string{first, edited, want}) {
		t.Errorf("%d versions, want the first, the Reviewer's edit and the new one", len(v))
	}
	if p := learnRuns(h)[1].Args[1]; !strings.Contains(p, "I ask who notices.") {
		t.Error("claude was not given the file as it is now")
	}

	proposes(h)
	if out, err := learn(h, "y\n"); err != nil || !strings.Contains(out, "Nothing new to learn") || read(t, skillPath(h)) != want {
		t.Errorf("no Lessons: %v\n%s", err, out)
	}
	proposes(h, agent.ProposedRule{Rule: "Refused again.", Evidence: []string{"c7", "c8", "c9"}})
	if out, err := learn(h, "y\nn\n"); err != nil || !strings.Contains(out, "Nothing was changed.") || read(t, skillPath(h)) != want || len(versions(t, "r3-my-review")) != 3 {
		t.Errorf("a refused Lesson: %v\n%s", err, out)
	}
}

func TestLearnLeavesAFileThatChangesWhileItAsks(t *testing.T) {
	h := learnHarness(t, manyReviews(30))
	proposes(h, failHabit)
	r := newReviewer("y\ny\n")
	r.sees = func(shown string) {
		if strings.HasPrefix(shown, "Write this file?") {
			write(t, skillPath(h), "someone else's\n")
		}
	}
	if err := app.Learn(context.Background(), r.in, r, h.Clone, nil, app.Options{}); err == nil || !strings.Contains(err.Error(), "changed while r3 was asking") {
		t.Errorf("err = %v", err)
	}
	if got := read(t, skillPath(h)); got != "someone else's\n" {
		t.Errorf("r3 overwrote it: %q", got)
	}
}

func TestLearnNeverOverwritesASkillItDidNotWrite(t *testing.T) {
	h := learnHarness(t, manyReviews(30))
	write(t, skillPath(h), "someone else's\n")
	_, err := learn(h, "y\ny\n")
	if err == nil || !strings.Contains(err.Error(), "r3 did not write "+skillPath(h)) || read(t, skillPath(h)) != "someone else's\n" {
		t.Errorf("err = %v", err)
	}
	out := newReviewer("y\n")
	if err := app.Forget(context.Background(), out.in, out); err != nil || !strings.Contains(out.String(), "nothing to forget") || !strings.Contains(out.String(), skillPath(h)) || read(t, skillPath(h)) != "someone else's\n" {
		t.Errorf("--forget: %v\n%s", err, out.String())
	}
}

func TestCtrlCDuringLearnLeavesNothing(t *testing.T) {
	for name, before := range map[string][]string{"at the first question": nil, "while claude runs": {"y\n"}, "at the draft": {"y\n"}} {
		t.Run(name, func(t *testing.T) {
			h := learnHarness(t, manyReviews(30))
			proposes(h, failHabit)
			if name == "while claude runs" {
				h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Delay: time.Minute})
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			in, answer := io.Pipe()
			outR, outW := io.Pipe()
			done := make(chan error, 1)
			go func() { done <- app.Learn(ctx, in, outW, h.Clone, nil, app.Options{}) }()
			until := map[string]string{"at the first question": "Send them?", "while claude runs": "a few minutes", "at the draft": "Write this file?"}[name]
			seen, buf := "", make([]byte, 4096)
			stopped := false
			for !stopped {
				n, _ := outR.Read(buf)
				seen += string(buf[:n])
				if len(before) > 0 && strings.Contains(seen, "Send them?") {
					io.WriteString(answer, before[0])
					before = nil
				}
				if strings.Contains(seen, until) {
					stopped = true
				}
			}
			go io.Copy(io.Discard, outR)
			cancel()
			select {
			case err := <-done:
				if err == nil || !strings.Contains(err.Error(), "Nothing was changed") {
					t.Errorf("err = %v", err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("r3 did not stop")
			}
			nothingWritten(t, h)
		})
	}
}

func TestLearnSaysWhatIsMissing(t *testing.T) {
	for want, breakIt := range map[string]func(t *testing.T, h *apptest.Harness) (dir string, repos []string){
		"gh is not installed":     func(t *testing.T, h *apptest.Harness) (string, []string) { h.Remove("gh"); return h.Clone, nil },
		"claude is not installed": func(t *testing.T, h *apptest.Harness) (string, []string) { h.Remove("claude"); return h.Clone, nil },
		"gh is not logged in": func(t *testing.T, h *apptest.Harness) (string, []string) {
			h.Reply("gh", apptest.Reply{Args: []string{"auth", "status"}, Code: 1})
			return h.Clone, nil
		},
		"claude is not logged in": func(t *testing.T, h *apptest.Harness) (string, []string) {
			h.Reply("claude", apptest.Reply{Args: []string{"auth", "status"}, Stdout: `{"loggedIn":false}`, Code: 1})
			return h.Clone, nil
		},
		"no repository to learn from": func(t *testing.T, h *apptest.Harness) (string, []string) { return t.TempDir(), nil },
		"--repo wants owner/name":     func(t *testing.T, h *apptest.Harness) (string, []string) { return h.Clone, []string{"../x/y"} },
		"Could not resolve": func(t *testing.T, h *apptest.Harness) (string, []string) {
			h.Reply("gh", apptest.Reply{Args: []string{"api", "graphql", "-f", "owner=acme", "-f", "repo=nope"}, Stdout: `{"errors":[{"message":"Could not resolve to a Repository"}]}`})
			return t.TempDir(), []string{"acme/nope"}
		},
	} {
		t.Run(want, func(t *testing.T) {
			h := learnHarness(t, manyReviews(30))
			dir, repos := breakIt(t, h)
			err := app.Learn(context.Background(), strings.NewReader("y\ny\n"), io.Discard, dir, repos, app.Options{})
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("err = %v", err)
			}
			nothingWritten(t, h)
		})
	}
}

func TestForgetListsAsksAndDeletes(t *testing.T) {
	h := learnHarness(t, manyReviews(30))
	proposes(h, failHabit, agent.ProposedRule{Rule: "Ask for the Registry.", RepoSpecific: true, Evidence: []string{"c4", "c5", "c6"}})
	if out, err := learn(h, "y\ny\ny\n"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	forget := func(answers string) string {
		t.Helper()
		out := newReviewer(answers)
		if err := app.Forget(context.Background(), out.in, out); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
		return out.String()
	}
	if out := forget("n\n"); strings.Contains(out, "you edited it") || !strings.Contains(out, "Nothing was deleted") {
		t.Errorf("forget:\n%s", out)
	}
	write(t, skillPath(h), read(t, skillPath(h))+"- Mine.\n")
	out := forget("y\n")
	list, _, _ := strings.Cut(out, "Delete them?")
	for _, want := range []string{skillPath(h) + " (you edited it", statePath(t, "learn", "acme", "widgets.md"), statePath(t, "learn") + ", with every version"} {
		if !strings.Contains(list, want) {
			t.Errorf("the list lacks %q:\n%s", want, out)
		}
	}
	nothingWritten(t, h)
	if out := forget(""); !strings.Contains(out, "nothing to forget") {
		t.Errorf("a second forget:\n%s", out)
	}
}

func TestPresetMineRunsTheReviewersSkillAndTheReposRules(t *testing.T) {
	h := learnHarness(t, nil)
	h.Reply("claude", apptest.Reply{Args: []string{"--bg"}, Stdout: "backgrounded · abc12345 · x\n"})
	r, err := app.OpenRepo(h.Clone)
	if err != nil {
		t.Fatal(err)
	}
	pr := github.PR{Number: 7, Title: "Sizes"}
	wt, err := r.Checkout(7, "main", "")
	if err != nil {
		t.Fatal(err)
	}
	prompt := func(preset string) string {
		t.Helper()
		if _, err := app.StartAgentSession(r, pr, wt, preset, ""); err != nil {
			t.Fatal(err)
		}
		cs := h.Calls("claude")
		return cs[len(cs)-1].Args[len(cs[len(cs)-1].Args)-1]
	}
	if p := prompt("mine"); !strings.Contains(p, "# The /r3-my-review skill") || !strings.Contains(p, "Every finding is a suspicion") || strings.Contains(p, "disable-model") {
		t.Errorf("with no skill yet, mine must carry the standard one:\n%s", p)
	}
	write(t, skillPath(h), "---\nname: r3-my-review\ndisable-model-invocation: true\n---\n\nMy way.\n")
	write(t, statePath(t, "learn", "acme", "widgets.md"), "# My rules for acme/widgets\n\n- Ask for the Registry.\n")
	if p := prompt("mine"); !strings.Contains(p, "They never ask you to run, open, fetch") || !strings.Contains(p, "My way.") || !strings.Contains(p, "Ask for the Registry.") || strings.Contains(p, "Every finding is a suspicion") {
		t.Errorf("mine must run my skill with this repository's rules:\n%s", p)
	}
	if p := prompt("deep"); strings.Contains(p, "They never ask you to run") || strings.Contains(p, "Ask for the Registry.") {
		t.Errorf("deep must not change:\n%s", p)
	}
	if got := app.RepoRules(&repo.Repo{Owner: "acme", Name: "gadgets"}, "/r3-my-review"); got != "" {
		t.Errorf("another repository gets widgets' rules: %q", got)
	}
}

func TestLearnFollowsARenamedRepository(t *testing.T) {
	rs := manyReviews(33)
	h := learnHarness(t, nil)
	ghRepo(h, "acme/widgets", 1, "New-Owner/things", rs...)
	ghRepo(h, "New-Owner/things", 1, "New-Owner/things", rs...)
	// One Review was recorded under each name, one is in the old Review History.
	for i, name := range []string{"acme/widgets", "New-Owner/things"} {
		owner, repo, _ := strings.Cut(name, "/")
		body := rs[i].comments[0].body
		if err := store.WriteJSON(statePath(t, "record", owner, repo, fmt.Sprint(i+1, ".json")), map[string]any{"reviews": []app.ReviewRecord{
			{ReviewID: rs[i].id, Comments: []app.DraftComment{{Path: "a.go", Body: body, Origin: &app.Origin{Finding: agent.Finding{Text: body}}}}}}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.WriteJSON(statePath(t, "history", "acme", "widgets", "3.json"),
		[]agent.Outcome{{Finding: agent.Finding{Text: rs[2].comments[0].body}, Did: "commented"}}); err != nil {
		t.Fatal(err)
	}
	// The rules r3 has go by the old name.
	write(t, statePath(t, "learn", "acme", "widgets.md"), "# My rules for acme/widgets\n\n- Ask for the Registry.\n")
	proposes(h, failHabit, agent.ProposedRule{Rule: "In widgets, ask for a unit.", Evidence: []string{"c4", "c5", "c6"}})
	if err := store.WriteJSON(statePath(t, "learn", "names.json"), map[string]int{"acme/widgets": 1}); err != nil {
		t.Fatal(err)
	}

	out, err := learn(h, "y\ny\ny\n", "New-Owner/things")
	if err != nil || !strings.Contains(out, "New-Owner/things: 30 comments on 30 PRs (3 more began as r3 Findings") {
		t.Fatalf("%v\n%s", err, out)
	}
	want := "# My rules for acme/widgets\n\n- Ask for the Registry.\n- In widgets, ask for a unit.\n"
	if got := read(t, statePath(t, "learn", "acme", "widgets.md")); got != want {
		t.Errorf("rules = %q", got)
	}
	for _, name := range []string{"acme/widgets", "New-Owner/things"} {
		owner, name, _ := strings.Cut(name, "/")
		if got := app.RepoRules(&repo.Repo{Owner: owner, Name: name}, "/r3-my-review"); strings.TrimSpace(got) != strings.TrimSpace(want) {
			t.Errorf("a clone of %s/%s gets the rules %q", owner, name, got)
		}
	}
}

func TestLearnReadsEveryPage(t *testing.T) {
	rs := manyReviews(30)
	h := learnHarness(t, nil)
	h.Reply("gh", apptest.Reply{Args: search("acme/widgets"), Stdout: ghReviews("p2", rs[:20]...)})
	h.Reply("gh", apptest.Reply{Args: search("acme/widgets", "p2"), Stdout: ghReviews("", rs[20:]...)})
	if out, err := learn(h, "n\n"); err != nil || !strings.Contains(out, "acme/widgets: 30 comments on 30 PRs") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestLearnDoesNotTakeAnEarlyYes(t *testing.T) {
	h := learnHarness(t, manyReviews(30))
	proposes(h, failHabit)
	r := newReviewer("y\nn\n")
	r.sees = func(shown string) {
		if strings.Contains(shown, "Looking for your habits") {
			io.WriteString(r.keys, "y\ny\n")
		}
	}
	if err := app.Learn(context.Background(), r.in, r, h.Clone, nil, app.Options{}); err != nil || !strings.Contains(r.String(), "Nothing was changed.") {
		t.Errorf("%v\n%s", err, r.String())
	}
	nothingWritten(t, h)
}

func TestLearnDoesNotCountOrShowQuotesAsTheReviewersWords(t *testing.T) {
	rs := manyReviews(32)
	rs[0].comments[0].body = "> Someone else's words.\n\n  > More of them.\n"
	rs[1].comments[0].body = "> Theirs.\nMine." + strings.Repeat(" more", 40)
	h := learnHarness(t, rs)
	proposes(h, failHabit)
	out, err := learn(h, "y\nn\n")
	if err != nil || !strings.Contains(out, "31 comments on 31 PRs") || !strings.Contains(out, "#2 a.go: Mine. more") || !strings.Contains(out, "… [cut]\n") || strings.Contains(out, "Theirs") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestTheFirstDraftOnlyAdds(t *testing.T) {
	h := learnHarness(t, manyReviews(30))
	line := "Leave to the compiler, the linter and the formatter what they catch."
	proposes(h, failHabit, agent.ProposedRule{Replaces: line, Evidence: []string{"c1", "c2", "c3"}},
		agent.ProposedRule{Rule: "Ask about style too.", Replaces: line, Evidence: []string{"c1", "c2", "c3"}})
	out, err := learn(h, "y\ny\n")
	if err != nil || !strings.Contains(out, "a first draft only adds") || !strings.HasPrefix(read(t, skillPath(h)), agent.StandardReviewSkill) {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestLearnWritesThroughALinkAndForgetLeavesLinkedFolders(t *testing.T) {
	h := learnHarness(t, manyReviews(30))
	proposes(h, failHabit)
	if out, err := learn(h, "y\ny\n"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// The Reviewer moves the folder and the file into their dotfiles.
	dots := t.TempDir()
	folder, file := filepath.Join(dots, "folder"), filepath.Join(dots, "review.md")
	for _, err := range []error{os.Rename(skillPath(h), file), os.Rename(filepath.Dir(skillPath(h)), folder), os.Symlink(folder, filepath.Dir(skillPath(h))), os.Symlink(file, skillPath(h))} {
		if err != nil {
			t.Fatal(err)
		}
	}
	proposes(h, agent.ProposedRule{Rule: "Ask for a unit on every number.", Evidence: []string{"c4", "c5", "c6"}})
	if out, err := learn(h, "y\ny\n"); err != nil || !strings.Contains(read(t, file), "Ask for a unit") {
		t.Fatalf("%v\n%s", err, out)
	}
	if fi, err := os.Lstat(skillPath(h)); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("r3 replaced the link: %v", err)
	}
	r := newReviewer("y\n")
	if err := app.Forget(context.Background(), r.in, r); err != nil || !strings.Contains(r.String(), "review.md") {
		t.Errorf("%v\n%s", err, r.String())
	}
	if _, err := os.Lstat(skillPath(h)); err == nil {
		t.Error("the link is still there")
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("r3 deleted the file behind the Reviewer's link: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(skillPath(h))); err != nil {
		t.Errorf("r3 removed the Reviewer's linked folder: %v", err)
	}
}

func TestLearnStopsWhenNoCommentFits(t *testing.T) {
	h := learnHarness(t, manyReviews(30))
	write(t, skillPath(h), strings.Repeat("- long\n", 20_000))
	write(t, statePath(t, "learn", "versions", "r3-my-review", "1.md"), "x")
	if out, err := learn(h, "y\n"); err == nil || !strings.Contains(err.Error(), "no comment fits") || strings.Contains(out, "Send them?") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestLearnSaysWhenAnotherPresetMineWins(t *testing.T) {
	h := learnHarness(t, manyReviews(30))
	write(t, statePath(t, "presets", "mine.md"), "Look at the tests.")
	proposes(h, failHabit)
	if out, err := learn(h, "y\ny\n"); err != nil || !strings.Contains(out, "a Preset of your own called mine, and it wins") || strings.Contains(out, "start the Preset mine") {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestLearnRunsOnClaudeWhateverTheProvider(t *testing.T) {
	h := learnHarness(t, manyReviews(30))
	proposes(h, failHabit)
	r := newReviewer("y\nn\n")
	if err := app.Learn(context.Background(), r.in, r, h.Clone, nil, app.Options{Provider: "codex", Model: "codex:gpt-6"}); err != nil {
		t.Fatalf("%v\n%s", err, r.String())
	}
	if !strings.Contains(r.String(), "to claude (claude/") || !strings.Contains(r.String(), "r3 proposes this file") {
		t.Errorf("only claude runs without tools:\n%s", r.String())
	}
}

func TestOwnRulesAreTheRepositorysThenTheSkillsOwnSection(t *testing.T) {
	learnHarness(t, nil) // a HOME of its own
	if got := app.OwnRules("acme", "widgets"); len(got) != 0 {
		t.Errorf("rules without a file: %q", got)
	}
	skill, err := agent.ReviewSkillFile()
	if err != nil {
		t.Fatal(err)
	}
	rules, err := store.State("learn", "acme/widgets.md")
	if err != nil {
		t.Fatal(err)
	}
	write := func(path, text string) {
		t.Helper()
		if err := store.WriteFile(path, []byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	write(skill, "# Mine\n\n- Not under the heading.\n")
	if got := app.OwnRules("acme", "widgets"); len(got) != 0 {
		t.Errorf("rules from a skill without the section: %q", got)
	}

	exact, long := strings.Repeat("é", 300), strings.Repeat("é", 301)
	write(skill, "# Mine\n\n- Not mine.\n\n## My own rules\n\nThey win.\n\n- Wrapped over\n  two lines.\n- "+long+"\n- "+exact+"\n\n### Tests\n\n- Under a smaller heading.\n\n## After\n\n- Not mine either.\n")
	write(rules, "# My rules for acme/widgets\n\n- Only here.\n")
	want := []string{"Only here.", "Wrapped over two lines.", exact, "Under a smaller heading."}
	if got := app.OwnRules("acme", "widgets"); !slices.Equal(got, want) {
		t.Errorf("rules = %q, want %q", got, want)
	}
	if got := app.OwnRules("acme", "other"); !slices.Equal(got, want[1:]) {
		t.Errorf("another repository's rules = %q", got)
	}

	var many strings.Builder
	for i := range 19 {
		fmt.Fprintf(&many, "- Repository rule %d.\n", i)
	}
	write(rules, many.String())
	if got := app.OwnRules("acme", "widgets"); len(got) != 20 || got[0] != "Repository rule 0." || got[19] != "Wrapped over two lines." {
		t.Errorf("%d rules: %q", len(got), got)
	}
}

func TestAHandEditedRuleIsReadWhole(t *testing.T) {
	learnHarness(t, nil) // a HOME of its own
	path, err := store.State("learn", "acme/widgets.md")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join([]string{
		"<!-- a note", "- Not a rule.", "-->",
		"- Ask for a test", "unless it is docs.",
		"* Ask for a limit", "\tunless it is **one** row.", "",
		"- Ask why `<!--` is there", "#12 has the reason.", "",
		"  Not in fixtures.",
		"- Ask for a name", "  - not for loops", "",
		"A closing remark.",
		"- Last one.", "# Notes",
		"<!-- never closed", "- Not a rule either.",
	}, "\n")
	want := []string{"Ask for a test unless it is docs.", "Ask for a limit unless it is **one** row.",
		"Ask why `<!--` is there #12 has the reason. Not in fixtures.", "Ask for a name - not for loops", "Last one."}
	for _, text := range []string{text, strings.ReplaceAll(text, "\n", "\r\n")} {
		if err := store.WriteFile(path, []byte(text)); err != nil {
			t.Fatal(err)
		}
		if got := app.OwnRules("acme", "widgets"); !slices.Equal(got, want) {
			t.Errorf("rules = %q\nwant %q", got, want)
		}
	}
}
