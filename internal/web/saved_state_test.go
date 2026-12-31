package web

import (
	"bytes"
	"encoding/json"
	"net/http"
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
