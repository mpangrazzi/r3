package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/apptest"
)

// serve opens the fixture's PR 7 and returns the server and a call to its API,
// which decodes the answer into out and returns its status.
func serve(t *testing.T, h *apptest.Harness) (*Server, func(method, path string, body, out any) int) {
	t.Helper()
	srv, err := New(h.Clone, "7", app.Options{NoLLM: true})
	if err != nil {
		t.Fatal(err)
	}
	baseURL, client := newTestServer(t, srv)
	call := func(method, path string, body, out any) int {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequest(method, baseURL+path, bytes.NewReader(b))
		req.Header.Set("X-R3-Token", srv.Token())
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if out != nil {
			if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
				t.Fatalf("%s %s: %v", method, path, err)
			}
		}
		return resp.StatusCode
	}
	return srv, call
}

// parsed waits for the symbol pass and returns the state.
func parsed(t *testing.T, srv *Server) stateDTO {
	t.Helper()
	srv.bg.Wait()
	st := srv.snapshotState()
	if st.Parsing || st.Error != "" {
		t.Fatalf("PR not ready: %+v", st)
	}
	return st
}

func TestServeClearsAMarkWhenTheEditMovesAndSaysSo(t *testing.T) {
	body := func(before, after string) map[string]string {
		return map[string]string{"d.go": "package p\n\nfunc Delete() {\n\tlog()\n" + before + "\tdrop()\n" + after + "}\n"}
	}
	h := apptest.New(t, apptest.PR{Number: 7, Base: body("", ""), Head: body("\tcheck()\n", "")})
	srv, call := serve(t, h)
	st := parsed(t, srv)
	id := st.Areas[0].ChangeIDs[0]
	call("POST", "/api/pr/reviewed", map[string]any{"change_id": id, "reviewed": true}, &st)
	if c := st.Changes[id]; !c.Reviewed || c.Changed || st.Progress.Done != 1 {
		t.Fatalf("not marked: %+v", c)
	}
	h.MoveHead(body("", "\tcheck()\n"))
	call("POST", "/api/pr/refresh", nil, nil)
	st = parsed(t, srv)
	if c := st.Changes[id]; c.Reviewed || !c.Changed || st.Progress.Done != 0 {
		t.Errorf("a moved check still counts as Reviewed, or does not say it changed: %+v", c)
	}
}

func TestServeKeepsWhatAnotherR3DidToTheDraftAndMarks(t *testing.T) {
	h := apptest.New(t, apptest.PR{Number: 7,
		Base: map[string]string{"w.go": "package w\n"}, Head: map[string]string{"w.go": "package w\n\nvar X = 1\n\nfunc Y() {}\n"}})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST"}, Stdout: `{"id":42}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/42/events"}})
	srv, call := serve(t, h)
	st := parsed(t, srv)
	path, _ := app.DraftPath(apptest.Owner, apptest.Repo, 7)
	// other is what another r3 does to the file.
	other := func(f func(*app.Draft)) {
		t.Helper()
		if _, err := app.UpdateDraft(path, func(d app.Draft) app.Draft { f(&d); return d }); err != nil {
			t.Fatal(err)
		}
	}
	add := func(body string) func(*app.Draft) {
		return func(d *app.Draft) {
			d.Comments = append(d.Comments, app.DraftComment{Path: "w.go", Side: "RIGHT", Line: 3, Body: body})
		}
	}
	var d app.Draft
	bodies := func(want ...string) {
		t.Helper()
		disk, err := app.LoadDraft(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, got := range []app.Draft{d, disk} {
			var bs []string
			for _, c := range got.Comments {
				bs = append(bs, c.Body)
			}
			if !slices.Equal(bs, want) {
				t.Errorf("got %q, want %q", bs, want)
			}
		}
	}
	post := func(i int, body string, was any) int {
		return call("POST", "/api/pr/draft/comment", map[string]any{"index": i, "path": "w.go", "side": "RIGHT", "line": 3, "body": body, "was": was}, &d)
	}

	other(add("theirs"))
	post(-1, "mine", nil)
	bodies("theirs", "mine")
	// The browser's index is from before another r3 deleted the one above.
	other(func(d *app.Draft) { d.Comments = d.Comments[1:] })
	post(1, "mine, edited", "mine")
	bodies("mine, edited")
	other(func(d *app.Draft) { d.Comments = nil })
	post(0, "kept", "mine, edited")
	bodies("kept")
	other(func(d *app.Draft) {
		d.Comments = append([]app.DraftComment{{Path: "w.go", Side: "RIGHT", Line: 3, Body: "first"}}, d.Comments...)
	})
	if code := call("DELETE", "/api/pr/draft/comment?index=0&path=w.go&was=kept", nil, &d); code != http.StatusOK {
		t.Errorf("DELETE = %d", code)
	}
	bodies("first")

	// Alike but for their lines: the browser means the one it shows.
	other(func(d *app.Draft) {
		d.Comments = nil
		for _, line := range []int{2, 3} {
			d.Comments = append(d.Comments, app.DraftComment{Path: "w.go", Side: "RIGHT", Line: line, Body: "nit"})
		}
	})
	if code := call("DELETE", "/api/pr/draft/comment?index=0&path=w.go&was=nit&side=RIGHT&start=0&line=3", nil, &d); code != http.StatusOK || len(d.Comments) != 1 || d.Comments[0].Line != 2 {
		t.Errorf("deleted the wrong one: %d %+v", code, d.Comments)
	}
	other(func(d *app.Draft) { d.Comments = append(d.Comments, d.Comments[0]) })
	if code := post(0, "edited", "nit"); code != http.StatusConflict { // they are on line 2, and post says 3
		t.Errorf("edited one of two that read alike: %d", code)
	}
	other(func(d *app.Draft) { d.Comments = nil; add("first")(d) })

	// Another r3 adds to the summary while the Reviewer types in the box.
	put := func(was, summary, want string) {
		t.Helper()
		d = app.Draft{} // an empty summary is left out of the answer
		if code := call("PUT", "/api/pr/draft/summary", map[string]any{"was": was, "summary": summary}, &d); code != http.StatusOK || d.Summary != want {
			t.Errorf("summary = %q (%d), want %q", d.Summary, code, want)
		}
	}
	put("", "mine", "mine")
	other(func(d *app.Draft) { d.Summary += "\n\nmoved" })
	put("mine", "mine, more", "mine, more\n\nmoved")
	put("mine, more", "mine, more yet", "mine, more yet\n\nmoved")
	if code := call("POST", "/api/pr/review/submit", map[string]any{"head_sha": st.HeadSHA, "event": "COMMENT", "summary": "mine, more yet"}, nil); code != http.StatusConflict {
		t.Errorf("submitted without the summary another r3 wrote: %d", code)
	}
	put("mine, more yet\n\nmoved", "", "")

	other(add("late"))
	submit := map[string]any{"head_sha": st.HeadSHA, "event": "COMMENT", "summary": "ok"}
	if code := call("POST", "/api/pr/review/submit", submit, nil); code != http.StatusConflict {
		t.Errorf("submitted a comment the Reviewer had not seen: %d", code)
	}
	call("GET", "/api/pr/draft", nil, &d)
	bodies("first", "late")
	if code := call("POST", "/api/pr/review/submit", submit, nil); code != http.StatusOK {
		t.Errorf("submit = %d", code)
	}
	call("GET", "/api/pr/draft", nil, &d)
	bodies()

	marks, _ := app.ReviewedPath(apptest.Owner, apptest.Repo, 7)
	x, y := st.Areas[0].ChangeIDs[0], st.Areas[0].ChangeIDs[1]
	if _, err := app.SyncMarks(marks, nil, app.Marks{x: app.MarkOf(srv.review.Changes[x])}, srv.review); err != nil {
		t.Fatal(err)
	}
	call("POST", "/api/pr/reviewed", map[string]any{"change_id": y, "reviewed": true}, &st)
	if st.Progress.Done != 2 {
		t.Errorf("another r3's mark is lost: %+v", st.Progress)
	}
}

func TestServeMovesDraftCommentsWithTheirLines(t *testing.T) {
	body := func(calls ...string) map[string]string {
		return map[string]string{"a.go": "package p\n\nfunc A() {\n\t" + strings.Join(calls, "()\n\t") + "()\n}\n"}
	}
	h := apptest.New(t, apptest.PR{Number: 7, Base: body("one", "two", "three"), Head: body("one", "two", "dangerous", "three")})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST"}, Stdout: `{"id":42}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/42/events"}})
	srv, call := serve(t, h)
	st := parsed(t, srv)
	var detail changeDetailDTO
	call("GET", "/api/change?id="+st.Areas[0].ChangeIDs[0], nil, &detail)
	var d app.Draft
	add := func(line int, text string) int {
		return call("POST", "/api/pr/draft/comment", map[string]any{"index": -1, "path": "a.go", "side": "RIGHT", "line": line, "body": text,
			"head": detail.HeadSHA, "base": detail.BaseSHA}, &d)
	}
	push := func(calls ...string) {
		t.Helper()
		h.MoveHead(body(calls...))
		call("POST", "/api/pr/refresh", nil, nil)
		st = parsed(t, srv)
	}
	add(6, "early")
	push("setup", "one", "two", "dangerous", "three")
	add(6, "typed on the old version") // the composer was open when the refresh landed
	if len(d.Comments) != 2 || d.Comments[0].Line != 7 || d.Comments[1].Line != 7 || d.Comments[1].Head != st.HeadSHA || d.Comments[1].Text[0] != "\tdangerous()" {
		t.Errorf("not on the line they are about: %+v", d.Comments)
	}
	if code := call("POST", "/api/pr/draft/comment", map[string]any{"index": -1, "path": "a.go", "side": "RIGHT", "line": 6, "body": "x", "head": "--output=/tmp/x"}, nil); code != http.StatusBadRequest {
		t.Errorf("a head that is no commit = %d", code)
	}

	push("setup", "one", "two", "safer", "three")
	call("GET", "/api/pr/draft", nil, &d)
	if d.Lost() != 2 {
		t.Fatalf("not lost: %+v", d.Comments)
	}
	call("GET", "/api/change?id="+st.Areas[0].ChangeIDs[0], nil, &detail)
	if len(detail.Drafts) != 0 {
		t.Errorf("shown on a line they are not about: %+v", detail.Drafts)
	}
	submit := map[string]any{"head_sha": st.HeadSHA, "event": "COMMENT", "summary": "ok"}
	for _, path := range []string{"/api/pr/review/submit", "/api/pr/approve"} {
		if code := call("POST", path, submit, nil); code != http.StatusConflict {
			t.Errorf("%s with lost comments = %d", path, code)
		}
	}
	d = app.Draft{}
	call("DELETE", "/api/pr/draft/comment?index=0&path=a.go&was=early&to=summary", nil, &d)
	if len(d.Comments) != 1 || d.Summary != "a.go:7: early" {
		t.Errorf("moved to the summary: %+v", d)
	}
	call("DELETE", "/api/pr/draft/comment?index=0", nil, nil)
	if code := call("POST", "/api/pr/review/submit", submit, nil); code != http.StatusConflict {
		t.Errorf("submitted without the comment moved to the summary: %d", code)
	}
	submit["summary"] = d.Summary
	if code := call("POST", "/api/pr/review/submit", submit, nil); code != http.StatusOK {
		t.Errorf("submit = %d", code)
	}
}

// The Approve button shows no summary, so it must not post one.
func TestApproveRefusesASummaryItDidNotShow(t *testing.T) {
	h := apptest.New(t, apptest.PR{Number: 7,
		Base: map[string]string{"w.go": "package w\n"}, Head: map[string]string{"w.go": "package w\n\nvar X = 1\n"}})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST"}, Stdout: `{"id":42}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/42/events"}})
	srv, call := serve(t, h)
	st := parsed(t, srv)
	call("PUT", "/api/pr/draft/summary", map[string]any{"summary": "do not merge this"}, nil)
	if code := call("POST", "/api/pr/approve", map[string]any{"head_sha": st.HeadSHA}, nil); code != http.StatusConflict {
		t.Errorf("approve with an unshown summary = %d, want 409", code)
	}
	for _, c := range h.Calls("gh") {
		if strings.Contains(strings.Join(c.Args, " "), "/reviews") && strings.Contains(strings.Join(c.Args, " "), "POST") {
			t.Errorf("it reached GitHub: %v %s", c.Args, c.Stdin)
		}
	}
}
