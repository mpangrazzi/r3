package web

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/apptest"
)

var sized = apptest.PR{
	Number: 7,
	Base:   map[string]string{"w.go": "package w\n\nfunc Small() int {\n\treturn 1\n}\n"},
	Head: map[string]string{"w.go": "package w\n\nfunc Small() int {\n\treturn 2\n}\n",
		"go.sum": "example.com/a v1 h1:x\n"},
}

// page is the browser's side of a Server.
type page struct {
	t      *testing.T
	srv    *Server
	base   string
	client *http.Client
}

func openPage(t *testing.T, dir, target string) page {
	t.Helper()
	srv, err := New(dir, target, app.Options{NoLLM: true})
	if err != nil {
		t.Fatal(err)
	}
	base, client := newTestServer(t, srv)
	return page{t, srv, base, client}
}

func (p page) call(method, path, body string, out any) int {
	p.t.Helper()
	req, _ := http.NewRequest(method, p.base+path, strings.NewReader(body))
	req.Header.Set("X-R3-Token", p.srv.Token())
	resp, err := p.client.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		p.t.Fatalf("%s %s: %v", method, path, err)
	}
	return resp.StatusCode
}

// wait polls the state until ok.
func (p page) wait(what string, ok func(stateDTO) bool) (st stateDTO) {
	p.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		st = stateDTO{}
		if p.call("GET", "/api/state", "", &st); ok(st) {
			return st
		}
	}
	p.t.Fatalf("timed out waiting for %s: %+v", what, st)
	return st
}

func TestStateCarriesTheStatusAndWhatIsUnread(t *testing.T) {
	h := apptest.New(t, sized)
	h.Status("FAILURE", "CONFLICTING", "")
	p := openPage(t, h.Clone, "7")
	st := p.wait("the status", func(st stateDTO) bool { return !st.Parsing && len(st.Status) > 0 })
	if want := []app.StatusFlag{{Text: "checks failing", Against: true}, {Text: "conflicts with main", Against: true}}; !slices.Equal(st.Status, want) {
		t.Errorf("status = %+v", st.Status)
	}
	if st.Unread != 2 || st.UnreadNoise != 1 {
		t.Errorf("unread = %d, Noise %d; want 2 and 1", st.Unread, st.UnreadNoise)
	}

	// About to approve, the page asks again.
	h.MoveHead(map[string]string{"n.go": "package w\n"})
	h.Status("SUCCESS", "MERGEABLE", "")
	p.call("POST", "/api/pr/status", "{}", &st)
	if want := []app.StatusFlag{{Text: "new commits: Refresh", Against: true}}; !slices.Equal(st.Status, want) {
		t.Errorf("status after a push = %+v", st.Status)
	}

	// Not knowing says nothing, and is no error.
	h.Reply("gh", apptest.Reply{Args: []string{"api", "graphql"}, Has: "statusCheckRollup", Code: 1, Stderr: "not accessible"})
	q := openPage(t, h.Clone, "7")
	st = q.wait("the PR", func(st stateDTO) bool { return !st.Parsing && len(st.Areas) > 0 })
	if code := q.call("POST", "/api/pr/status", "{}", &st); code != http.StatusOK || len(st.Status) != 0 || st.Error != "" {
		t.Errorf("a failed status query: %d %+v %q", code, st.Status, st.Error)
	}
}

func TestAboutHasTheConversationAndTheThreadsOutsideTheDiff(t *testing.T) {
	pr := sized
	pr.Body = "Why it is so.\n<!-- hint -->"
	h := apptest.New(t, pr)
	graphql := []string{"api", "graphql"}
	h.Reply("gh", apptest.Reply{Args: graphql, Has: "reviewThreads(", Stdout: `{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[
		{"id":"T1","path":"old.md","diffSide":"RIGHT","line":3,"comments":{"nodes":[{"author":{"login":"alice"},"body":"wrong now"}]}},
		{"id":"T2","path":"w.go","diffSide":"RIGHT","line":4,"comments":{"nodes":[{"author":{"login":"alice"},"body":"in the diff"}]}}]}}}}}`})
	h.Reply("gh", apptest.Reply{Args: graphql, Has: "comments(last:100)", Stdout: `{"data":{"repository":{"pullRequest":{
		"comments":{"totalCount":101,"nodes":[{"author":{"login":"bob"},"body":"Later.","createdAt":"2026-01-03T00:00:00Z"}]},
		"reviews":{"totalCount":1,"nodes":[{"author":{"login":"carol"},"body":"","state":"APPROVED","submittedAt":"2026-01-02T00:00:00Z"}]}}}}}`})
	p := openPage(t, h.Clone, "7")
	p.wait("the threads", func(st stateDTO) bool { return !st.Parsing && st.ThreadsCount == 2 })

	var a aboutDTO
	p.call("GET", "/api/pr/about", "", &a)
	if a.Description != "Why it is so." || a.Omitted != 100 || a.Error != "" {
		t.Errorf("about = %+v", a)
	}
	if len(a.Remarks) != 2 || a.Remarks[0].Author != "carol" || a.Remarks[0].Verdict != "approved" || a.Remarks[1].Body != "Later." {
		t.Errorf("remarks = %+v", a.Remarks)
	}
	if len(a.Threads) != 1 || a.Threads[0].Path != "old.md" || a.Threads[0].Comments[0].Body != "wrong now" {
		t.Errorf("threads = %+v", a.Threads)
	}

	h.Reply("gh", apptest.Reply{Args: graphql, Has: "comments(last:100)", Code: 1, Stderr: "HTTP 502"})
	a = aboutDTO{}
	if code := p.call("GET", "/api/pr/about", "", &a); code != http.StatusOK || !strings.Contains(a.Error, "HTTP 502") || len(a.Threads) != 1 {
		t.Errorf("a failed conversation hides the rest: %d %+v", code, a)
	}
}

func TestThePageShowsTheDiffWithoutAWorktree(t *testing.T) {
	h := apptest.New(t, sized)
	h.FailWorktree(true)
	srv, err := New(h.Clone, "7", app.Options{Provider: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	base, client := newTestServer(t, srv)
	p := page{t, srv, base, client}
	st := p.wait("the failed worktree", func(st stateDTO) bool { return !st.Parsing && st.WorktreeError != "" })
	if len(st.Areas) == 0 || st.Error != "" || st.MakingWorktree || !strings.Contains(st.WorktreeError, "No space left") {
		t.Errorf("state = %+v", st)
	}
	var out struct{ Error string }
	if code := p.call("POST", "/api/pr/overview", "{}", &out); code != http.StatusConflict || !strings.Contains(out.Error, "No space left") {
		t.Errorf("overview without a worktree: %d %q", code, out.Error)
	}
	for _, c := range h.Calls("claude") {
		if c.Args[0] == "-p" {
			t.Errorf("claude ran in %s without a worktree", c.Dir)
		}
	}

	h.FailWorktree(false)
	p.call("POST", "/api/pr/refresh", "{}", &st)
	st = p.wait("the worktree", func(st stateDTO) bool { return !st.MakingWorktree && st.WorktreeError == "" })
	if code := p.call("POST", "/api/pr/overview", "{}", &out); code != http.StatusAccepted {
		t.Errorf("overview with a worktree = %d", code)
	}
}

func TestOutsideACloneTheInboxListsEveryRepository(t *testing.T) {
	h := apptest.New(t, sized)
	h.Reachable()
	h.Reply("gh", apptest.Reply{Args: []string{"api", "graphql", "-f", "direct=is:pr is:open archived:false user-review-requested:@me"},
		Stdout: `{"data":{"direct":{"nodes":[{"number":7,"title":"Sizes","repository":{"nameWithOwner":"acme/widgets"}}]},"team":{"nodes":[]},"mine":{"nodes":[]}}}`})
	p := openPage(t, t.TempDir(), "")
	check := func() {
		t.Helper()
		var in inboxDTO
		p.call("GET", "/api/inbox", "", &in)
		if in.HasRepo || in.Error != "" || len(in.Sections) != 1 || in.Sections[0].Items[0].Repo != "acme/widgets" || in.Sections[0].Items[0].Number != 7 {
			t.Errorf("inbox = %+v", in)
		}
	}
	check()
	var st stateDTO
	if code := p.call("POST", "/api/open", `{"target":"acme/widgets#7"}`, &st); code != http.StatusOK || st.Repo != "acme/widgets" {
		t.Fatalf("open = %d %+v", code, st)
	}
	p.wait("the PR", func(st stateDTO) bool { return !st.Parsing && !st.MakingWorktree })
	p.call("POST", "/api/inbox/show", "{}", &st)
	check() // back to every repository, not the one of the PR opened last
}
