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
