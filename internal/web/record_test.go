package web

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/apptest"
	"github.com/mpangrazzi/r3/internal/store"
)

// A Draft Comment a Finding became in the TUI keeps its origin when the
// Reviewer edits it here, and both ways to submit record the Review.
func TestServeKeepsOriginsAndRecordsReviews(t *testing.T) {
	h := apptest.New(t, apptest.PR{Number: 7,
		Base: map[string]string{"w.go": "package w\n"}, Head: map[string]string{"w.go": "package w\n\nvar X = 1\n"}})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST"}, Stdout: `{"id":42}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/42/events"}})
	o := app.Origin{Finding: agent.Finding{Insight: "Risks", File: "w.go", Line: 3, Text: "Name X"}}
	path, _ := app.DraftPath(apptest.Owner, apptest.Repo, 7)
	if err := app.SaveDraft(path, app.Draft{Comments: []app.DraftComment{{Path: "w.go", Side: "RIGHT", Line: 3, Body: "Name X", Origin: &o}}}); err != nil {
		t.Fatal(err)
	}

	srv, err := New(h.Clone, "7", app.Options{NoLLM: true})
	if err != nil {
		t.Fatal(err)
	}
	srv.bg.Wait() // the diff the comments are on
	baseURL, client := newTestServer(t, srv)
	post := func(path, body string) (out struct{ Note string }) {
		t.Helper()
		req, _ := http.NewRequest("POST", baseURL+path, strings.NewReader(body))
		req.Header.Set("X-R3-Token", srv.Token())
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("POST %s = %d", path, resp.StatusCode)
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	post("/api/pr/draft/comment", `{"index":0,"path":"w.go","side":"RIGHT","line":3,"body":"Name X, please"}`)
	post("/api/pr/draft/comment", `{"index":-1,"path":"w.go","side":"RIGHT","line":3,"body":"My words"}`)
	head := srv.headSHALocked()
	if out := post("/api/pr/review/submit", `{"head_sha":"`+head+`","event":"COMMENT","summary":"ok"}`); out.Note != "" {
		t.Errorf("note = %q", out.Note)
	}
	rs, err := app.ReviewRecords()
	if err != nil || len(rs) != 1 {
		t.Fatalf("records: %+v, %v", rs, err)
	}
	if r := rs[0]; r.ReviewID != 42 || r.HeadSHA != head || len(r.Findings) != 1 || r.Findings[0] != (app.FindingOutcome{Origin: o, Did: app.Edited}) ||
		!app.BeganInR3(rs, 42, "w.go", "Name X, please") || app.BeganInR3(rs, 42, "w.go", "My words") {
		t.Errorf("record: %+v", r)
	}

	// The approval goes through even when its record cannot be written.
	rec, _ := store.State("record", apptest.Owner, apptest.Repo, "7.json")
	if err := os.WriteFile(rec, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := post("/api/pr/approve", `{"head_sha":"`+head+`"}`); !strings.Contains(out.Note, "could not record") {
		t.Errorf("note = %q", out.Note)
	}
}
