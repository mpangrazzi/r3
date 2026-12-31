package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/apptest"
	"github.com/mpangrazzi/r3/internal/store"
)

func TestValidateLoopbackAddr(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:0", "127.0.0.1:8080", "localhost:3000", "[::1]:0", "[::1]:9999"} {
		if err := ValidateLoopbackAddr(ok); err != nil {
			t.Errorf("ValidateLoopbackAddr(%q) unexpected error: %v", ok, err)
		}
	}
	for _, bad := range []string{"0.0.0.0:8080", "example.com:8080", ":8080", "[::]:8080", "192.168.1.5:8080", "127.0.0.1:99999", "notanaddr"} {
		if err := ValidateLoopbackAddr(bad); err == nil {
			t.Errorf("ValidateLoopbackAddr(%q) succeeded, want error", bad)
		}
	}
}

func TestHighlightLineEscapesAndShiftsTabs(t *testing.T) {
	hl := newHighlighter()
	got := highlightLine(hl.lexerFor("main.go"), analysis.Line{
		Kind:  '+',
		New:   1,
		Text:  "\tfmt.Println(\"<script>alert(1)</script>\")",
		Words: []analysis.Span{{Start: 14, End: 22}},
	})
	if strings.Contains(got, "<script>") {
		t.Fatalf("raw script tag leaked into highlighted HTML: %s", got)
	}
	if !strings.Contains(got, "&lt;script&gt;") {
		t.Fatalf("expected escaped script tag in %s", got)
	}
	if !strings.Contains(got, `<mark class="wd">`) {
		t.Fatalf("expected intraline word mark in %s", got)
	}
	if !strings.Contains(got, `class="tok-`) {
		t.Fatalf("expected chroma token span class in %s", got)
	}
	if !strings.Contains(got, `<mark class="wd"><span class="tok-str">&lt;script&gt;</span></mark>`) {
		t.Fatalf("expected tab-shifted word mark on script text, got: %s", got)
	}
}

func TestHighlightLineCRLF(t *testing.T) {
	hl := newHighlighter()
	for _, raw := range []string{"fmt.Println(\"hi\")\r", "x := 1\r\n", "\r", "\treturn x\r"} {
		got := highlightLine(hl.lexerFor("main.go"), analysis.Line{
			Kind:  '+',
			New:   1,
			Text:  raw,
			Words: []analysis.Span{{Start: 0, End: len(raw)}},
		})
		if strings.ContainsAny(got, "\r\n") {
			t.Fatalf("HighlightLine(%q) emitted newline/CR in %q", raw, got)
		}
	}
}

func TestHighlightLineShowsHiddenCharacters(t *testing.T) {
	hl := newHighlighter()
	raw := "\ta = \"user\u202e\x1b[2J\u2066\" // new\r"
	at := strings.Index(raw, "new")
	got := highlightLine(hl.lexerFor("main.go"), analysis.Line{Kind: '+', New: 1, Text: raw, Words: []analysis.Span{{Start: at, End: at + 3}}})
	if strings.ContainsAny(got, "\u202e\u2066\x1b\r\t") || !strings.Contains(got, "user␦␛[2J␦") {
		t.Errorf("hidden characters: %q", got)
	}
	if !strings.Contains(got, `<mark class="wd"><span class="tok-cmt">new</span></mark>`) {
		t.Errorf("the word mark moved: %q", got)
	}
}

func TestHighlighterExtensionCacheAndHighlightLines(t *testing.T) {
	hl := newHighlighter()
	for i := range maxCachedLexers + 100 {
		_ = hl.HighlightLines("pkg/file"+strconv.Itoa(i)+".go", []analysis.Line{{Text: "var x = 1"}})[0]
	}
	_ = hl.HighlightLines("pkg/UPPER.GO", []analysis.Line{{Text: "var y = 2"}})[0]
	_ = hl.HighlightLines("a/Makefile", []analysis.Line{{Text: "all:"}})[0]
	_ = hl.HighlightLines("b/Makefile", []analysis.Line{{Text: "test:"}})[0]
	_ = hl.HighlightLines("Dockerfile", []analysis.Line{{Text: "FROM scratch"}})[0]
	_ = hl.HighlightLines(".gitignore", []analysis.Line{{Text: "*.log"}})[0]

	hl.mu.Lock()
	gotKeys := len(hl.lexers)
	hl.mu.Unlock()
	if gotKeys != 4 {
		t.Fatalf("expected 4 cached lexer keys (.go, Makefile, Dockerfile, .gitignore), got %d", gotKeys)
	}

	if got := hl.HighlightLines("main.go", nil); got != nil {
		t.Fatalf("HighlightLines(nil) = %#v, want nil", got)
	}
	lines := []analysis.Line{
		{Text: ""},
		{Text: "\tfmt.Println(\"<script>&'\\\"</script>\")", Words: []analysis.Span{{Start: 14, End: 22}}},
		{Text: "if a < b && c > d { return 'x' }", Words: []analysis.Span{{Start: 3, End: 8}}},
	}
	batch := hl.HighlightLines("main.go", lines)
	if len(batch) != len(lines) {
		t.Fatalf("len(HighlightLines) = %d, want %d", len(batch), len(lines))
	}
	for i, l := range lines {
		want := hl.HighlightLines("main.go", []analysis.Line{l})[0]
		if batch[i] != want {
			t.Errorf("line %d mismatch:\n got: %q\nwant: %q", i, batch[i], want)
		}
	}
	for _, esc := range []string{"&lt;", "&gt;", "&amp;", "&#39;", "&#34;"} {
		if !strings.Contains(batch[1], esc) {
			t.Errorf("expected %q in escaped output %q", esc, batch[1])
		}
	}
}

func TestBuildSplitRowsAndDraftLineLookup(t *testing.T) {
	lines := []lineDTO{
		{Index: 0, Kind: " ", Old: 1, New: 1, HTML: "ctx"},
		{Index: 1, Kind: "-", Old: 2, New: 0, HTML: "old"},
		{Index: 2, Kind: "+", Old: 0, New: 2, HTML: "new"},
	}
	rows := buildSplitRows(lines)
	if len(rows) != 2 {
		t.Fatalf("len(rows) = %d, want 2", len(rows))
	}
	if rows[0].Left != &lines[0] || rows[0].Right != &lines[0] {
		t.Fatalf("context row did not reuse &lines[0]: left=%p right=%p want=%p", rows[0].Left, rows[0].Right, &lines[0])
	}
	if rows[1].Left == nil || rows[1].Left.HTML != "old" || rows[1].Right == nil || rows[1].Right.HTML != "new" {
		t.Fatalf("unexpected diff split row: %#v", rows[1])
	}

	srv, err := New(t.TempDir(), "", app.Options{NoLLM: true})
	if err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	srv.screen = screenPR
	srv.review = &analysis.Review{
		Themes: []analysis.Theme{{Title: "t", ChangeIDs: []string{"c1"}}},
		Changes: map[string]*analysis.Change{
			"c1": {
				ID:   "c1",
				File: "a.go",
				Lines: []analysis.Line{
					{Kind: '+', New: 10, Text: "first"},
					{Kind: '+', New: 10, Text: "duplicate"},
					{Kind: '-', Old: 4, Text: "removed"},
				},
			},
		},
	}
	srv.draft = app.Draft{
		Comments: []app.DraftComment{
			{Path: "other.go", Side: "RIGHT", Line: 10, Body: "ignore"},
			{Path: "a.go", Side: "RIGHT", Line: 10, Body: "first-match"},
			{Path: "a.go", Side: "LEFT", Line: 4, Body: "left-match"},
			{Path: "a.go", Side: "RIGHT", Line: 99, Body: "missing"},
		},
	}
	srv.mu.Unlock()

	baseURL, client := newTestServer(t, srv)
	req, _ := http.NewRequest("GET", baseURL+"/api/change?id=c1", nil)
	req.Header.Set("X-R3-Token", srv.Token())
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/change = %d, want 200", resp.StatusCode)
	}
	var detail changeDetailDTO
	if err := json.NewDecoder(resp.Body).Decode(&detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Drafts) != 2 {
		t.Fatalf("got %d drafts, want 2: %#v", len(detail.Drafts), detail.Drafts)
	}
	if detail.Drafts[0].Index != 1 || detail.Drafts[0].LineIndex != 0 {
		t.Errorf("first draft = %#v, want index=1 line_index=0", detail.Drafts[0])
	}
	if detail.Drafts[1].Index != 2 || detail.Drafts[1].LineIndex != 2 {
		t.Errorf("second draft = %#v, want index=2 line_index=2", detail.Drafts[1])
	}
}

type handlerTransport struct {
	handler http.Handler
}

func (tr handlerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	if req.Body == nil {
		req.Body = http.NoBody
	}
	if req.Host == "" {
		req.Host = req.URL.Host
	}
	tr.handler.ServeHTTP(rec, req)
	resp := rec.Result()
	resp.Request = req
	return resp, nil
}

func newTestServer(t *testing.T, srv *Server) (string, *http.Client) {
	t.Helper()
	t.Cleanup(srv.Close)
	srv.SetPort(43210)
	client := &http.Client{Transport: handlerTransport{handler: srv.Handler()}}
	return "http://127.0.0.1:43210", client
}

func TestSecurityGuards(t *testing.T) {
	srv, err := New(t.TempDir(), "", app.Options{NoLLM: true})
	if err != nil {
		t.Fatal(err)
	}
	baseURL, client := newTestServer(t, srv)
	noRedirect := &http.Client{
		Transport:     client.Transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	req, _ := http.NewRequest("GET", baseURL+"/", nil)
	resp, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET / without token = %d, want 401", resp.StatusCode)
	}

	resp, err = client.Get(baseURL + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /api/state without token = %d, want 401", resp.StatusCode)
	}

	resp, err = client.Get(baseURL + "/assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /assets/app.js without token = %d, want 401", resp.StatusCode)
	}

	resp, err = noRedirect.Get(baseURL + "/?token=" + srv.Token())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/" {
		t.Fatalf("GET /?token= = %d Location=%q, want 302 /", resp.StatusCode, resp.Header.Get("Location"))
	}
	var authCookie *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == srv.cookieName() {
			authCookie = c
		}
	}
	if authCookie == nil || authCookie.Name != "r3_token_43210" || !authCookie.HttpOnly || authCookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("unexpected cookie: %#v", authCookie)
	}

	req, _ = http.NewRequest("GET", baseURL+"/", nil)
	req.AddCookie(authCookie)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "r3 review") {
		t.Fatalf("GET / with cookie = %d", resp.StatusCode)
	}
	if resp.Header.Get("Cache-Control") != "no-store" || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "script-src 'self'") {
		t.Fatalf("missing security headers: cache=%q csp=%q", resp.Header.Get("Cache-Control"), resp.Header.Get("Content-Security-Policy"))
	}

	for _, asset := range []struct {
		path string
		want string
	}{
		{"/assets/app.css", "--surface-canvas"},
		{"/assets/app.css", "--space-m"},
		{"/assets/app.js", "initColorMode"},
	} {
		req, _ = http.NewRequest("GET", baseURL+asset.path, nil)
		req.AddCookie(authCookie)
		resp, err = client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		assetBody, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(assetBody), asset.want) {
			t.Fatalf("GET %s = %d (contains %q: %v)", asset.path, resp.StatusCode, asset.want, strings.Contains(string(assetBody), asset.want))
		}
	}

	req, _ = http.NewRequest("GET", baseURL+"/assets/vira-foundation.css", nil)
	req.AddCookie(authCookie)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("GET /assets/vira-foundation.css = %d, want 404", resp.StatusCode)
	}

	req, _ = http.NewRequest("GET", baseURL+"/api/state", nil)
	req.Host = "evil.com:12345"
	req.Header.Set("X-R3-Token", srv.Token())
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("bad Host status = %d, want 403", resp.StatusCode)
	}

	req, _ = http.NewRequest("GET", baseURL+"/api/state", nil)
	req.Host = "127.0.0.1:65534"
	req.Header.Set("X-R3-Token", srv.Token())
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong port Host status = %d, want 403", resp.StatusCode)
	}

	req, _ = http.NewRequest("POST", baseURL+"/api/inbox/show", strings.NewReader(`{}`))
	req.Header.Set("X-R3-Token", srv.Token())
	req.Header.Set("Origin", "https://evil.com")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin POST status = %d, want 403", resp.StatusCode)
	}

	req, _ = http.NewRequest("POST", baseURL+"/api/inbox/show", strings.NewReader(`{}`))
	req.Header.Set("X-R3-Token", srv.Token())
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site Sec-Fetch-Site status = %d, want 403", resp.StatusCode)
	}

	req, _ = http.NewRequest("GET", baseURL+"/api/inbox", nil)
	req.Header.Set("X-R3-Token", srv.Token())
	req.Header.Set("Sec-Fetch-Site", "same-site")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("same-site GET /api/inbox status = %d, want 403", resp.StatusCode)
	}
	req, _ = http.NewRequest("GET", baseURL+"/api/inbox", nil)
	req.Header.Set("X-R3-Token", srv.Token())
	req.Header.Set("Origin", "http://127.0.0.1:9999")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin GET /api/inbox status = %d, want 403", resp.StatusCode)
	}

	huge := `{"target":"` + strings.Repeat("a", maxBodyBytes+10) + `"}`
	req, _ = http.NewRequest("POST", baseURL+"/api/open", strings.NewReader(huge))
	req.Header.Set("X-R3-Token", srv.Token())
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized POST status = %d, want 413", resp.StatusCode)
	}
}

func TestPRLifecyclePersistenceAndThreads(t *testing.T) {
	baseGo := "package w\n\nfunc Render(x string) string {\n\treturn x\n}\n"
	headGo := "package w\n\nfunc Render(x string) string {\n\treturn \"<script>\" + x + \"</script>\"\n}\n\nfunc Helper() string {\n\t_ = \"SELECT 1\"\n\treturn Render(\"ok\")\n}\n"
	h := apptest.New(t, apptest.PR{
		Number: 7,
		Title:  "Render widget HTML",
		Base:   map[string]string{"w.go": baseGo},
		Head:   map[string]string{"w.go": headGo, "go.sum": "x v1 h1:a\n"},
	})
	h.Reply("gh", apptest.Reply{
		Args:   []string{"api", "graphql", "-f", "owner=" + apptest.Owner, "-f", "repo=" + apptest.Repo, "-F", "number=7"},
		Stdout: `{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[{"id":"T1","path":"w.go","diffSide":"RIGHT","isResolved":false,"isOutdated":false,"line":4,"comments":{"nodes":[{"author":{"login":"reviewer"},"body":"Escape this"}]}}]}}}}}`,
	})
	h.Reply("gh", apptest.Reply{
		Args:   []string{"api", "repos/" + apptest.Owner + "/" + apptest.Repo + "/pulls/7/reviews", "-X", "POST"},
		Stdout: `{"id":42}`,
	})
	h.Reply("gh", apptest.Reply{
		Args:   []string{"api", "repos/" + apptest.Owner + "/" + apptest.Repo + "/pulls/7/reviews/42/events", "-X", "POST"},
		Stdout: `{}`,
	})
	h.Reply("gh", apptest.Reply{
		Args:   []string{"api", "graphql", "-f", "threadId=T1"},
		Stdout: `{"data":{"resolveReviewThread":{"thread":{"id":"T1"}}}}`,
	})
	h.Reply("gh", apptest.Reply{
		Args:   []string{"api", "graphql", "-f", "threadId=T1", "-f", "body=Done"},
		Stdout: `{"data":{"addPullRequestReviewThreadReply":{"comment":{"id":"C2"}}}}`,
	})

	srv, err := New(h.Clone, "7", app.Options{NoLLM: true})
	if err != nil {
		t.Fatal(err)
	}
	baseURL, client := newTestServer(t, srv)

	doJSON := func(method, path string, in, out any) int {
		t.Helper()
		var r io.Reader
		if in != nil {
			b, err := json.Marshal(in)
			if err != nil {
				t.Fatal(err)
			}
			r = bytes.NewReader(b)
		}
		req, err := http.NewRequest(method, baseURL+path, r)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-R3-Token", srv.Token())
		if in != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		if out != nil && len(data) > 0 {
			if err := json.Unmarshal(data, out); err != nil {
				t.Fatalf("%s %s decode (%d): %v\n%s", method, path, resp.StatusCode, err, string(data))
			}
		}
		return resp.StatusCode
	}

	var st stateDTO
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if code := doJSON("GET", "/api/state", nil, &st); code != http.StatusOK {
			t.Fatalf("GET /api/state = %d", code)
		}
		if !st.Parsing && len(st.Areas) > 0 && st.ThreadsCount == 1 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if st.Parsing || len(st.Areas) == 0 || st.ThreadsCount != 1 {
		t.Fatalf("state did not settle: parsing=%v areas=%d threads=%d err=%q", st.Parsing, len(st.Areas), st.ThreadsCount, st.Error)
	}
	if st.NoiseUnread != 1 || st.Progress.Total != 2 {
		t.Errorf("Noise unread = %d and %d other Changes, want 1 and 2", st.NoiseUnread, st.Progress.Total)
	}
	if st.Goal == "" || st.HeadSHA == "" || st.LLMEnabled {
		t.Fatalf("unexpected state metadata: goal=%q head=%q llm=%v", st.Goal, st.HeadSHA, st.LLMEnabled)
	}
	if !strings.Contains(st.Areas[0].Summary, "**2 changes**") || !strings.Contains(st.Areas[0].Summary, "**Render**") {
		t.Fatalf("unexpected area summary: %q", st.Areas[0].Summary)
	}
	if !strings.Contains(st.Areas[0].Why, "<risk>sql</risk>") || !strings.Contains(st.Areas[0].Why, "**Helper**") {
		t.Fatalf("unexpected area why: %q", st.Areas[0].Why)
	}

	var renderID, helperID string
	for id, c := range st.Changes {
		if strings.Contains(c.Symbol, "Render") {
			renderID = id
		}
		if strings.Contains(c.Symbol, "Helper") {
			helperID = id
		}
	}
	if renderID == "" || helperID == "" {
		t.Fatalf("Render/Helper change missing from %#v", st.Changes)
	}
	var detail changeDetailDTO
	if code := doJSON("GET", "/api/change?id="+url.QueryEscape(renderID), nil, &detail); code != http.StatusOK {
		t.Fatalf("GET /api/change = %d", code)
	}
	if len(detail.RelatedIn) != 1 || detail.RelatedIn[0].ChangeID != helperID || !strings.Contains(detail.RelatedIn[0].Symbol, "Helper") {
		t.Fatalf("expected Render.RelatedIn to contain Helper, got %#v", detail.RelatedIn)
	}
	var helperDetail changeDetailDTO
	if code := doJSON("GET", "/api/change?id="+url.QueryEscape(helperID), nil, &helperDetail); code != http.StatusOK {
		t.Fatalf("GET /api/change helper = %d", code)
	}
	if len(helperDetail.RelatedOut) != 1 || helperDetail.RelatedOut[0].ChangeID != renderID || !strings.Contains(helperDetail.RelatedOut[0].Symbol, "Render") {
		t.Fatalf("expected Helper.RelatedOut to contain Render, got %#v", helperDetail.RelatedOut)
	}
	if len(detail.Lines) == 0 || len(detail.SplitRows) == 0 {
		t.Fatalf("expected diff lines and split rows")
	}
	foundEscaped := false
	for _, l := range detail.Lines {
		if strings.Contains(l.HTML, "<script>") {
			t.Fatalf("unescaped script tag in change HTML: %s", l.HTML)
		}
		if strings.Contains(l.HTML, "&lt;script&gt;") {
			foundEscaped = true
		}
	}
	if !foundEscaped {
		t.Fatalf("expected escaped script HTML in change lines: %#v", detail.Lines)
	}
	if len(detail.Threads) != 1 || detail.Threads[0].ID != "T1" {
		t.Fatalf("expected thread T1 on Render, got %#v", detail.Threads)
	}

	if code := doJSON("POST", "/api/pr/reviewed", map[string]any{"change_id": renderID, "reviewed": true}, &st); code != http.StatusOK {
		t.Fatalf("POST /api/pr/reviewed = %d", code)
	}
	revPath, err := app.ReviewedPath(apptest.Owner, apptest.Repo, 7)
	if err != nil {
		t.Fatal(err)
	}
	var rf app.ReviewedFile
	if err := store.ReadJSON(revPath, &rf); err != nil {
		t.Fatalf("reading persisted reviewed file: %v", err)
	}
	if len(rf.IDs) != 1 || rf.IDs[0] != renderID {
		t.Fatalf("persisted reviewed IDs = %v, want [%s]", rf.IDs, renderID)
	}

	var draft app.Draft
	if code := doJSON("POST", "/api/pr/draft/comment", map[string]any{
		"index": -1, "path": "w.go", "side": "RIGHT", "line": 4, "body": "Initial note",
	}, &draft); code != http.StatusOK || len(draft.Comments) != 1 {
		t.Fatalf("add draft = %d %#v", code, draft)
	}
	if code := doJSON("POST", "/api/pr/draft/comment", map[string]any{
		"index": 0, "path": "w.go", "side": "RIGHT", "start": 4, "line": 4, "body": "Edited note",
	}, &draft); code != http.StatusOK || draft.Comments[0].Body != "Edited note" || draft.Comments[0].Start != 0 {
		t.Fatalf("edit draft (start==line normalized) = %d %#v", code, draft)
	}
	if code := doJSON("POST", "/api/pr/draft/comment", map[string]any{
		"index": -1, "path": "w.go", "side": "RIGHT", "start": 5, "line": 4, "body": "Bad range",
	}, nil); code != http.StatusBadRequest {
		t.Fatalf("invalid start>line draft = %d, want 400", code)
	}
	if code := doJSON("POST", "/api/pr/draft/comment", map[string]any{
		"index": -1, "path": "w.go", "side": "RIGHT", "line": 4, "body": "Delete me",
	}, &draft); code != http.StatusOK || len(draft.Comments) != 2 {
		t.Fatalf("add second draft = %d %#v", code, draft)
	}
	if code := doJSON("DELETE", "/api/pr/draft/comment?index=1", nil, &draft); code != http.StatusOK || len(draft.Comments) != 1 {
		t.Fatalf("delete draft = %d %#v", code, draft)
	}
	if code := doJSON("PUT", "/api/pr/draft/summary", map[string]any{"summary": "Looks close"}, &draft); code != http.StatusOK || draft.Summary != "Looks close" {
		t.Fatalf("save summary = %d %#v", code, draft)
	}
	draftPath, _ := app.DraftPath(apptest.Owner, apptest.Repo, 7)
	persisted, err := app.LoadDraft(draftPath)
	if err != nil || len(persisted.Comments) != 1 || persisted.Summary != "Looks close" {
		t.Fatalf("persisted draft mismatch: %#v err=%v", persisted, err)
	}

	if code := doJSON("POST", "/api/pr/approve", map[string]any{"head_sha": "stale000"}, nil); code != http.StatusConflict {
		t.Fatalf("stale approve = %d, want 409", code)
	}
	if code := doJSON("POST", "/api/pr/review/submit", map[string]any{
		"head_sha": "stale000", "event": "COMMENT", "summary": "hi",
	}, nil); code != http.StatusConflict {
		t.Fatalf("stale submit = %d, want 409", code)
	}

	if code := doJSON("POST", "/api/pr/threads/reply", map[string]any{"thread_id": "OTHER", "body": "Nope"}, nil); code != http.StatusNotFound {
		t.Fatalf("unknown thread reply = %d, want 404", code)
	}
	if code := doJSON("POST", "/api/pr/threads/resolve", map[string]any{"thread_id": "OTHER", "resolved": true}, nil); code != http.StatusNotFound {
		t.Fatalf("unknown thread resolve = %d, want 404", code)
	}

	extDraft := app.Draft{
		Comments: []app.DraftComment{{Path: "w.go", Side: "RIGHT", Line: 4, Body: "Edited note"}},
		Summary:  "From TUI",
	}
	if err := app.SaveDraft(draftPath, extDraft); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteJSON(revPath, app.ReviewedFile{}); err != nil {
		t.Fatal(err)
	}
	if code := doJSON("POST", "/api/pr/refresh", map[string]any{}, &st); code != http.StatusOK {
		t.Fatalf("POST /api/pr/refresh = %d", code)
	}
	if st.Progress.Done != 0 {
		t.Fatalf("expected refresh to reload external reviewed state, got %#v", st.Progress)
	}
	if code := doJSON("GET", "/api/pr/draft", nil, &draft); code != http.StatusOK || draft.Summary != "From TUI" {
		t.Fatalf("expected refresh to reload external draft summary, got %d %#v", code, draft)
	}

	if code := doJSON("POST", "/api/pr/threads/reply", map[string]any{"thread_id": "T1", "body": "Done"}, nil); code != http.StatusOK {
		t.Fatalf("reply thread = %d", code)
	}
	if code := doJSON("POST", "/api/pr/threads/resolve", map[string]any{"thread_id": "T1", "resolved": true}, nil); code != http.StatusOK {
		t.Fatalf("resolve thread = %d", code)
	}

	var submitResp struct {
		OK    bool     `json:"ok"`
		State stateDTO `json:"state"`
	}
	doJSON("PUT", "/api/pr/draft/summary", map[string]any{"was": "From TUI", "summary": "Please escape output"}, nil)
	if code := doJSON("POST", "/api/pr/review/submit", map[string]any{
		"head_sha": st.HeadSHA, "event": "COMMENT", "summary": "Please escape output",
	}, &submitResp); code != http.StatusOK || !submitResp.OK || submitResp.State.DraftCount != 0 {
		t.Fatalf("submit review = %d %#v", code, submitResp)
	}
	if _, err := os.Stat(draftPath); !os.IsNotExist(err) {
		t.Fatalf("expected draft file removed after submit, stat err=%v", err)
	}

	var sawCreate, sawEvent, sawReply, sawResolve bool
	for _, call := range h.Calls("gh") {
		joined := strings.Join(call.Args, " ")
		if strings.Contains(joined, "pulls/7/reviews -X POST") && strings.Contains(call.Stdin, "Edited note") {
			sawCreate = true
		}
		if strings.Contains(joined, "pulls/7/reviews/42/events -X POST") && strings.Contains(call.Stdin, "Please escape output") {
			sawEvent = true
		}
		if strings.Contains(call.Stdin, "") && strings.Contains(joined, "threadId=T1") && strings.Contains(joined, "addPullRequestReviewThreadReply") {
			sawReply = true
		}
		if strings.Contains(joined, "threadId=T1") && strings.Contains(joined, "resolveReviewThread") {
			sawResolve = true
		}
	}
	if !sawCreate || !sawEvent || !sawReply || !sawResolve {
		t.Fatalf("missing fake gh calls: create=%v event=%v reply=%v resolve=%v", sawCreate, sawEvent, sawReply, sawResolve)
	}
}

func TestApproveRefusesSelfAuthoredPR(t *testing.T) {
	h := apptest.New(t, apptest.PR{
		Number: 9,
		Mine:   true,
		Base:   map[string]string{"a.go": "package a\n"},
		Head:   map[string]string{"a.go": "package a\nfunc A() {}\n"},
	})
	srv, err := New(h.Clone, "9", app.Options{NoLLM: true})
	if err != nil {
		t.Fatal(err)
	}
	baseURL, client := newTestServer(t, srv)
	req, _ := http.NewRequest("POST", baseURL+"/api/pr/approve", strings.NewReader(`{"head_sha":"`+srv.headSHALocked()+`"}`))
	req.Header.Set("X-R3-Token", srv.Token())
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("self-approve = %d, want 400", resp.StatusCode)
	}
}

func TestInboxAndZeroCloneOpen(t *testing.T) {
	h := apptest.New(t, apptest.PR{
		Number: 7,
		Title:  "Tiered inbox PR",
		Base:   map[string]string{"a.go": "package a\n"},
		Head:   map[string]string{"a.go": "package a\nfunc A() {}\n"},
	})
	now := time.Now().UTC().Format(time.RFC3339)
	inboxReply := `{"data":{` +
		`"direct":{"nodes":[{"number":7,"title":"Direct review","author":{"login":"alice","__typename":"User"},"createdAt":"` + now + `","additions":3,"deletions":1,"state":"OPEN","isDraft":false,"reviewDecision":"","latestReviews":{"totalCount":0}}]},` +
		`"team":{"nodes":[]},` +
		`"mine":{"nodes":[{"number":8,"title":"My PR","author":{"login":"me","__typename":"User"},"createdAt":"` + now + `","additions":2,"deletions":0,"state":"OPEN","isDraft":false,"reviewDecision":"","latestReviews":{"totalCount":0}}]},` +
		`"repository":{"pullRequests":{"nodes":[{"number":9,"title":"Other PR","author":{"login":"bob","__typename":"User"},"createdAt":"` + now + `","additions":1,"deletions":1,"state":"OPEN","isDraft":true,"reviewDecision":"","latestReviews":{"totalCount":0}}]}}}}`
	h.Reply("gh", apptest.Reply{
		Args:   []string{"api", "graphql", "-f", "direct=repo:" + apptest.Owner + "/" + apptest.Repo + " is:pr is:open user-review-requested:@me"},
		Stdout: inboxReply,
	})

	srv, err := New(h.Clone, "", app.Options{NoLLM: true})
	if err != nil {
		t.Fatal(err)
	}
	baseURL, client := newTestServer(t, srv)

	req, _ := http.NewRequest("GET", baseURL+"/api/inbox", nil)
	req.Header.Set("X-R3-Token", srv.Token())
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var inbox inboxDTO
	err = json.NewDecoder(resp.Body).Decode(&inbox)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/inbox = %d err=%v", resp.StatusCode, err)
	}
	if !inbox.HasRepo || len(inbox.Sections) != 3 {
		t.Fatalf("expected 3 tiered inbox sections, got %#v", inbox.Sections)
	}
	if inbox.Sections[0].Title != "Requested from you" || !inbox.Sections[0].Highlight {
		t.Fatalf("unexpected first section: %#v", inbox.Sections[0])
	}
	if len(inbox.Commits) == 0 {
		t.Fatalf("expected recent commits from non-bare clone")
	}

	remoteSrv, err := New(t.TempDir(), "", app.Options{NoLLM: true})
	if err != nil {
		t.Fatal(err)
	}
	rBaseURL, rclient := newTestServer(t, remoteSrv)
	req, _ = http.NewRequest("POST", rBaseURL+"/api/open", strings.NewReader(`{"target":"https://github.com/acme/widgets/pull/7"}`))
	req.Header.Set("X-R3-Token", remoteSrv.Token())
	resp, err = rclient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var opened stateDTO
	err = json.NewDecoder(resp.Body).Decode(&opened)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/open remote URL = %d err=%v", resp.StatusCode, err)
	}
	if opened.Screen != "pr" || opened.Repo != "acme/widgets" || opened.PR == nil || opened.PR.Number != 7 {
		t.Fatalf("unexpected opened state: %#v", opened)
	}
}

func TestConcurrentSubmitAndDraftConflict(t *testing.T) {
	sleepBin, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatal(err)
	}
	h := apptest.New(t, apptest.PR{
		Number: 7,
		Title:  "Concurrent submit PR",
		Base:   map[string]string{"w.go": "package w\nfunc F() int { return 1 }\n"},
		Head:   map[string]string{"w.go": "package w\nfunc F() int { return 2 }\n"},
	})
	syncDir := t.TempDir()
	startedFile := filepath.Join(syncDir, "started")
	gateFile := filepath.Join(syncDir, "gate")
	wrapDir := filepath.Join(syncDir, "bin")
	if err := os.MkdirAll(wrapDir, 0o755); err != nil {
		t.Fatal(err)
	}
	origPath := os.Getenv("PATH")
	origGH, _, _ := strings.Cut(origPath, string(os.PathListSeparator))
	script := "#!/bin/sh\n" +
		"case \"$*\" in\n" +
		"  *pulls/7/reviews/99/events*)\n" +
		"    printf '{}'\n" +
		"    exit 0\n" +
		"    ;;\n" +
		"  *pulls/7/reviews*)\n" +
		"    printf '' > '" + startedFile + "'\n" +
		"    i=0\n" +
		"    while [ ! -f '" + gateFile + "' ] && [ $i -lt 500 ]; do '" + sleepBin + "' 0.01; i=$((i+1)); done\n" +
		"    printf '{\"id\":99}'\n" +
		"    exit 0\n" +
		"    ;;\n" +
		"  *reviewThreads*)\n" +
		"    if [ -f '" + gateFile + "' ]; then\n" +
		"      printf '{\"data\":{\"repository\":{\"pullRequest\":{\"reviewThreads\":{\"nodes\":[{\"id\":\"T9\",\"path\":\"w.go\",\"diffSide\":\"RIGHT\",\"isResolved\":false,\"isOutdated\":false,\"line\":2,\"comments\":{\"nodes\":[{\"author\":{\"login\":\"me\"},\"body\":\"Inline\"}]}}]}}}}}'\n" +
		"      exit 0\n" +
		"    fi\n" +
		"    ;;\n" +
		"esac\n" +
		"exec '" + filepath.Join(origGH, "gh") + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(wrapDir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", wrapDir+string(os.PathListSeparator)+origPath)

	srv, err := New(h.Clone, "7", app.Options{NoLLM: true})
	if err != nil {
		t.Fatal(err)
	}
	baseURL, client := newTestServer(t, srv)
	do := func(method, path string, body string) int {
		t.Helper()
		var r io.Reader
		if body != "" {
			r = strings.NewReader(body)
		}
		req, _ := http.NewRequest(method, baseURL+path, r)
		req.Header.Set("X-R3-Token", srv.Token())
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	srv.bg.Wait() // the diff the comment is on
	if code := do("POST", "/api/pr/draft/comment", `{"index":-1,"path":"w.go","side":"RIGHT","line":2,"body":"Inline"}`); code != http.StatusOK {
		t.Fatalf("seed draft = %d", code)
	}
	head := srv.headSHALocked()
	var wg sync.WaitGroup
	var submitCode int
	wg.Add(1)
	go func() {
		defer wg.Done()
		submitCode = do("POST", "/api/pr/review/submit", `{"head_sha":"`+head+`","event":"COMMENT","summary":"Ship check"}`)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(startedFile); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := os.Stat(startedFile); err != nil {
		t.Fatal("submitReview did not reach fake gh")
	}

	if code := do("POST", "/api/pr/draft/comment", `{"index":-1,"path":"w.go","side":"RIGHT","line":2,"body":"Race"}`); code != http.StatusConflict {
		t.Fatalf("concurrent add draft = %d, want 409", code)
	}
	if code := do("DELETE", "/api/pr/draft/comment?index=0", ""); code != http.StatusConflict {
		t.Fatalf("concurrent delete draft = %d, want 409", code)
	}
	if code := do("PUT", "/api/pr/draft/summary", `{"summary":"Race"}`); code != http.StatusConflict {
		t.Fatalf("concurrent summary = %d, want 409", code)
	}
	if code := do("POST", "/api/pr/review/submit", `{"head_sha":"`+head+`","event":"COMMENT","summary":"Dup"}`); code != http.StatusConflict {
		t.Fatalf("concurrent submit = %d, want 409", code)
	}

	if err := os.WriteFile(gateFile, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if submitCode != http.StatusOK {
		t.Fatalf("first submit = %d, want 200", submitCode)
	}
	draftPath, _ := app.DraftPath(apptest.Owner, apptest.Repo, 7)
	if _, err := os.Stat(draftPath); !os.IsNotExist(err) {
		t.Fatalf("expected draft cleared after submit, err=%v", err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if srv.snapshotState().ThreadsCount == 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if got := srv.snapshotState().ThreadsCount; got != 1 {
		t.Fatalf("expected threads refreshed after submit, got %d", got)
	}
}

func TestConcurrentDraftReadAndEdit(t *testing.T) {
	srv, err := New(t.TempDir(), "", app.Options{NoLLM: true})
	if err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	srv.screen = screenPR
	srv.draft = app.Draft{
		Comments: []app.DraftComment{
			{Path: "w.go", Side: "RIGHT", Line: 4, Body: "initial"},
		},
	}
	srv.mu.Unlock()

	baseURL, client := newTestServer(t, srv)
	const iters = 200
	var wg sync.WaitGroup
	errCh := make(chan error, 4)

	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range iters {
				req, _ := http.NewRequest("GET", baseURL+"/api/pr/draft", nil)
				req.Header.Set("X-R3-Token", srv.Token())
				resp, err := client.Do(req)
				if err != nil {
					errCh <- err
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
			}
		}()
	}

	for g := range 2 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range iters {
				body := `{"index":0,"path":"w.go","side":"RIGHT","line":4,"body":"edit-` + string(rune('a'+id)) + `"}`
				if i%2 == 0 {
					body = `{"index":0,"path":"w.go","side":"RIGHT","line":4,"body":"longer-edit-body-` + string(rune('a'+id)) + `"}`
				}
				req, _ := http.NewRequest("POST", baseURL+"/api/pr/draft/comment", strings.NewReader(body))
				req.Header.Set("X-R3-Token", srv.Token())
				resp, err := client.Do(req)
				if err != nil {
					errCh <- err
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
			}
		}(g)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
}

func TestOverviewReadyLifecycle(t *testing.T) {
	catBin, err := exec.LookPath("cat")
	if err != nil {
		t.Fatal(err)
	}
	h := apptest.New(t, apptest.PR{
		Number: 12,
		Title:  "Refactor auth middleware",
		Base: map[string]string{
			"auth.go": "package p\n\nfunc Check(tok string) bool {\n\treturn tok != \"\"\n}\n",
		},
		Head: map[string]string{
			"auth.go": "package p\n\nfunc Check(tok string) bool {\n\treturn len(tok) > 8\n}\n",
		},
	})
	h.Reply("gh", apptest.Reply{
		Args:   []string{"api", "graphql", "-f", "owner=" + apptest.Owner, "-f", "repo=" + apptest.Repo, "-F", "number=12"},
		Stdout: `{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[]}}}}}`,
	})

	fakeBin := t.TempDir()
	outFile := filepath.Join(fakeBin, "overview.json")
	script := "#!/bin/sh\n'" + catBin + "' '" + outFile + "'\n"
	if err := os.WriteFile(filepath.Join(fakeBin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))

	srv, err := New(h.Clone, "12", app.Options{Provider: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	baseURL, client := newTestServer(t, srv)

	getState := func() stateDTO {
		t.Helper()
		req, _ := http.NewRequest("GET", baseURL+"/api/state", nil)
		req.Header.Set("X-R3-Token", srv.Token())
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var st stateDTO
		if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
			t.Fatal(err)
		}
		return st
	}

	var st stateDTO
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st = getState()
		if !st.Parsing && !st.MakingWorktree && st.OverviewAsk {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !st.OverviewAsk || st.OverviewReady || st.OverviewRunning {
		t.Fatalf("expected deterministic state (ask=true, ready=false, running=false), got ask=%v ready=%v running=%v status=%q", st.OverviewAsk, st.OverviewReady, st.OverviewRunning, st.OverviewStatus)
	}
	if len(st.Changes) == 0 {
		t.Fatalf("expected at least one Change")
	}
	var changeID string
	for id := range st.Changes {
		changeID = id
		break
	}

	envelope := map[string]any{
		"subtype": "success",
		"structured_output": map[string]any{
			"goal": "Tighten **token length** validation in auth middleware.",
			"themes": []map[string]any{{
				"title":      "Token validation",
				"summary":    "Enforces a **minimum 9-char token** in **Check** so <good>short tokens fail closed</good>.",
				"why":        "Verify callers never rely on <warn>8-char tokens</warn>.",
				"change_ids": []string{changeID},
			}},
			"connections": []any{},
			"change_roles": []map[string]any{{
				"id":   changeID,
				"role": "Raises the **minimum token length** from 1 to 9.",
			}},
		},
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outFile, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	req, _ := http.NewRequest("POST", baseURL+"/api/pr/overview", strings.NewReader(`{}`))
	req.Header.Set("X-R3-Token", srv.Token())
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("POST /api/pr/overview = %d, want 202", resp.StatusCode)
	}

	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st = getState()
		if st.OverviewReady {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !st.OverviewReady || st.OverviewAsk || st.OverviewRunning || st.OverviewStatus != "" {
		t.Fatalf("expected overview ready, got ready=%v ask=%v running=%v status=%q", st.OverviewReady, st.OverviewAsk, st.OverviewRunning, st.OverviewStatus)
	}
	if len(st.Areas) != 1 || st.Areas[0].Title != "Token validation" {
		t.Fatalf("expected LLM Code Area, got %#v", st.Areas)
	}
	if st.Changes[changeID].Role == "" {
		t.Fatalf("expected LLM Change role on %s", changeID)
	}

	req, _ = http.NewRequest("POST", baseURL+"/api/inbox/show", strings.NewReader(`{}`))
	req.Header.Set("X-R3-Token", srv.Token())
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	st = getState()
	if st.OverviewReady || st.OverviewAsk || st.OverviewRunning {
		t.Fatalf("expected inbox switch to clear overview flags, got ready=%v ask=%v running=%v", st.OverviewReady, st.OverviewAsk, st.OverviewRunning)
	}
}

func TestConcurrentOverviewRequestsAndFailureWithWritingSubstring(t *testing.T) {
	catBin, err := exec.LookPath("cat")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("concurrent POST does not cancel active run", func(t *testing.T) {
		h := apptest.New(t, apptest.PR{
			Number: 13,
			Title:  "Guard concurrent Overview",
			Base: map[string]string{
				"auth.go": "package p\n\nfunc Check(tok string) bool {\n\treturn tok != \"\"\n}\n",
			},
			Head: map[string]string{
				"auth.go": "package p\n\nfunc Check(tok string) bool {\n\treturn len(tok) > 12\n}\n",
			},
		})
		h.Reply("gh", apptest.Reply{
			Args:   []string{"api", "graphql", "-f", "owner=" + apptest.Owner, "-f", "repo=" + apptest.Repo, "-F", "number=13"},
			Stdout: `{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[]}}}}}`,
		})

		fakeBin := t.TempDir()
		outFile := filepath.Join(fakeBin, "overview.json")
		startedFile := filepath.Join(fakeBin, "started")
		gateFile := filepath.Join(fakeBin, "gate")
		callsFile := filepath.Join(fakeBin, "calls")
		script := "#!/bin/sh\n" +
			"echo call >> '" + callsFile + "'\n" +
			"echo 1 > '" + startedFile + "'\n" +
			"while [ ! -f '" + gateFile + "' ]; do sleep 0.02; done\n" +
			"'" + catBin + "' '" + outFile + "'\n"
		if err := os.WriteFile(filepath.Join(fakeBin, "claude"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		srv, err := New(h.Clone, "13", app.Options{Provider: "claude"})
		if err != nil {
			t.Fatal(err)
		}
		baseURL, client := newTestServer(t, srv)

		getState := func() (stateDTO, map[string]any) {
			t.Helper()
			req, _ := http.NewRequest("GET", baseURL+"/api/state", nil)
			req.Header.Set("X-R3-Token", srv.Token())
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			var st stateDTO
			if err := json.Unmarshal(body, &st); err != nil {
				t.Fatal(err)
			}
			var raw map[string]any
			if err := json.Unmarshal(body, &raw); err != nil {
				t.Fatal(err)
			}
			return st, raw
		}
		postOverview := func() (int, stateDTO) {
			t.Helper()
			req, _ := http.NewRequest("POST", baseURL+"/api/pr/overview", strings.NewReader(`{}`))
			req.Header.Set("X-R3-Token", srv.Token())
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			var st stateDTO
			if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
				t.Fatal(err)
			}
			return resp.StatusCode, st
		}

		var st stateDTO
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			st, _ = getState()
			if !st.Parsing && !st.MakingWorktree && st.OverviewAsk {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !st.OverviewAsk || st.OverviewReady || st.OverviewRunning {
			t.Fatalf("expected deterministic state, got ask=%v ready=%v running=%v status=%q", st.OverviewAsk, st.OverviewReady, st.OverviewRunning, st.OverviewStatus)
		}
		var changeID string
		for id := range st.Changes {
			changeID = id
			break
		}
		envelope := map[string]any{
			"subtype": "success",
			"structured_output": map[string]any{
				"goal": "Tighten **token length** validation.",
				"themes": []map[string]any{{
					"title":      "Token validation",
					"summary":    "Enforces a **minimum 13-char token**.",
					"why":        "Verify callers pass long tokens.",
					"change_ids": []string{changeID},
				}},
				"connections": []any{},
				"change_roles": []map[string]any{{
					"id":   changeID,
					"role": "Raises the minimum length to 13.",
				}},
			},
		}
		rawEnv, err := json.Marshal(envelope)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(outFile, rawEnv, 0o644); err != nil {
			t.Fatal(err)
		}

		code, st1 := postOverview()
		if code != http.StatusAccepted {
			t.Fatalf("first POST /api/pr/overview = %d, want 202", code)
		}
		if !st1.OverviewRunning || st1.OverviewReady {
			t.Fatalf("expected first POST to mark overview running, got running=%v ready=%v status=%q", st1.OverviewRunning, st1.OverviewReady, st1.OverviewStatus)
		}

		deadline = time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(startedFile); err == nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if _, err := os.Stat(startedFile); err != nil {
			t.Fatalf("fake claude did not start in time: %v", err)
		}

		var rawState map[string]any
		st, rawState = getState()
		if !st.OverviewRunning || st.OverviewReady || rawState["overview_running"] != true {
			t.Fatalf("expected overview_running=true while gated, got running=%v ready=%v json=%v", st.OverviewRunning, st.OverviewReady, rawState["overview_running"])
		}

		code, st2 := postOverview()
		if code != http.StatusAccepted {
			t.Fatalf("second concurrent POST /api/pr/overview = %d, want 202", code)
		}
		if !st2.OverviewRunning || st2.OverviewReady {
			t.Fatalf("expected second POST to preserve running state, got running=%v ready=%v status=%q", st2.OverviewRunning, st2.OverviewReady, st2.OverviewStatus)
		}

		time.Sleep(100 * time.Millisecond)
		calls, err := os.ReadFile(callsFile)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(strings.Fields(string(calls))); n != 1 {
			t.Fatalf("expected exactly 1 claude invocation while running, got %d (%q)", n, string(calls))
		}

		if err := os.WriteFile(gateFile, []byte("go\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		deadline = time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			st, rawState = getState()
			if st.OverviewReady {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !st.OverviewReady || st.OverviewRunning || st.OverviewAsk || rawState["overview_running"] != false {
			t.Fatalf("expected run #1 to finish cleanly, got ready=%v running=%v ask=%v status=%q json=%v", st.OverviewReady, st.OverviewRunning, st.OverviewAsk, st.OverviewStatus, rawState["overview_running"])
		}

		code, st3 := postOverview()
		if code != http.StatusAccepted {
			t.Fatalf("post-ready POST /api/pr/overview = %d, want 202", code)
		}
		if !st3.OverviewReady || st3.OverviewRunning {
			t.Fatalf("expected post-ready POST to stay ready, got ready=%v running=%v", st3.OverviewReady, st3.OverviewRunning)
		}
		calls, err = os.ReadFile(callsFile)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(strings.Fields(string(calls))); n != 1 {
			t.Fatalf("expected exactly 1 total claude invocation, got %d (%q)", n, string(calls))
		}
	})

	t.Run("failure containing writing sets Overview failed", func(t *testing.T) {
		h := apptest.New(t, apptest.PR{
			Number: 14,
			Title:  "Handle Overview failure text",
			Base: map[string]string{
				"auth.go": "package p\n\nfunc Check(tok string) bool {\n\treturn tok != \"\"\n}\n",
			},
			Head: map[string]string{
				"auth.go": "package p\n\nfunc Check(tok string) bool {\n\treturn len(tok) > 16\n}\n",
			},
		})
		h.Reply("gh", apptest.Reply{
			Args:   []string{"api", "graphql", "-f", "owner=" + apptest.Owner, "-f", "repo=" + apptest.Repo, "-F", "number=14"},
			Stdout: `{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[]}}}}}`,
		})

		fakeBin := t.TempDir()
		script := "#!/bin/sh\necho 'error writing output' >&2\nexit 1\n"
		if err := os.WriteFile(filepath.Join(fakeBin, "claude"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))

		srv, err := New(h.Clone, "14", app.Options{Provider: "claude"})
		if err != nil {
			t.Fatal(err)
		}
		baseURL, client := newTestServer(t, srv)

		getState := func() stateDTO {
			t.Helper()
			req, _ := http.NewRequest("GET", baseURL+"/api/state", nil)
			req.Header.Set("X-R3-Token", srv.Token())
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			var st stateDTO
			if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
				t.Fatal(err)
			}
			return st
		}

		var st stateDTO
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			st = getState()
			if !st.Parsing && !st.MakingWorktree && st.OverviewAsk {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !st.OverviewAsk {
			t.Fatalf("expected overview_ask=true, got %#v", st)
		}

		req, _ := http.NewRequest("POST", baseURL+"/api/pr/overview", strings.NewReader(`{}`))
		req.Header.Set("X-R3-Token", srv.Token())
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusAccepted {
			t.Fatalf("POST /api/pr/overview = %d, want 202", resp.StatusCode)
		}

		deadline = time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			st = getState()
			if !st.OverviewRunning && strings.Contains(st.OverviewStatus, "Overview failed:") {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if st.OverviewRunning || st.OverviewReady {
			t.Fatalf("expected running=false ready=false after failure, got running=%v ready=%v status=%q", st.OverviewRunning, st.OverviewReady, st.OverviewStatus)
		}
		if !strings.Contains(st.OverviewStatus, "Overview failed:") {
			t.Fatalf("expected status to contain 'Overview failed:', got %q", st.OverviewStatus)
		}
		if !strings.Contains(st.OverviewStatus, "error writing output") {
			t.Fatalf("expected status to preserve error text, got %q", st.OverviewStatus)
		}
	})
}

func TestRefreshPicksUpOverviewCachedAfterLoad(t *testing.T) {
	catBin, err := exec.LookPath("cat")
	if err != nil {
		t.Fatal(err)
	}
	h := apptest.New(t, apptest.PR{
		Number: 12,
		Title:  "Refactor auth middleware",
		Base:   map[string]string{"auth.go": "package p\n\nfunc Check(tok string) bool {\n\treturn tok != \"\"\n}\n"},
		Head:   map[string]string{"auth.go": "package p\n\nfunc Check(tok string) bool {\n\treturn len(tok) > 8\n}\n"},
	})
	h.Reply("gh", apptest.Reply{
		Args:   []string{"api", "graphql", "-f", "owner=" + apptest.Owner, "-f", "repo=" + apptest.Repo, "-F", "number=12"},
		Stdout: `{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[]}}}}}`,
	})

	fakeBin := t.TempDir()
	outFile := filepath.Join(fakeBin, "overview.json")
	runs, args := filepath.Join(fakeBin, "runs"), filepath.Join(fakeBin, "args")
	script := "#!/bin/sh\necho run >> '" + runs + "'\nprintf '%s ' \"$@\" > '" + args + "'\n'" + catBin + "' '" + outFile + "'\n"
	if err := os.WriteFile(filepath.Join(fakeBin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))

	open := func() (*Server, func(method, path string) stateDTO) {
		srv, err := New(h.Clone, "12", app.Options{Provider: "claude"})
		if err != nil {
			t.Fatal(err)
		}
		baseURL, client := newTestServer(t, srv)
		return srv, func(method, path string) stateDTO {
			t.Helper()
			req, _ := http.NewRequest(method, baseURL+path, strings.NewReader(`{}`))
			req.Header.Set("X-R3-Token", srv.Token())
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			var st stateDTO
			_ = json.NewDecoder(resp.Body).Decode(&st)
			return st
		}
	}
	waitFor := func(call func(string, string) stateDTO, ok func(stateDTO) bool, what string) stateDTO {
		t.Helper()
		var st stateDTO
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
			if st = call("GET", "/api/state"); ok(st) {
				return st
			}
		}
		t.Fatalf("timed out waiting for %s: ready=%v ask=%v status=%q", what, st.OverviewReady, st.OverviewAsk, st.OverviewStatus)
		return st
	}

	_, web := open()
	st := waitFor(web, func(st stateDTO) bool { return !st.Parsing && !st.MakingWorktree && st.OverviewAsk }, "no cached Overview")
	var changeID string
	for id := range st.Changes {
		changeID = id
	}

	// serve asks with the Reviewer's rules, and shows the note they led to.
	rules, err := store.State("learn", apptest.Owner, apptest.Repo+".md")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile(rules, []byte("- Ask why a limit is that number.\n")); err != nil {
		t.Fatal(err)
	}
	why := "Short tokens now fail. Your rule: why 8 in Check?"
	raw, _ := json.Marshal(map[string]any{
		"subtype": "success",
		"structured_output": map[string]any{
			"goal":         "Tighten token length validation.",
			"themes":       []map[string]any{{"title": "Token validation", "summary": "s", "why": why, "change_ids": []string{changeID}}},
			"connections":  []any{},
			"change_roles": []map[string]any{{"id": changeID, "role": "Raises the minimum token length."}},
		},
	})
	if err := os.WriteFile(outFile, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	other, otherCall := open()
	waitFor(otherCall, func(st stateDTO) bool { return !st.Parsing && !st.MakingWorktree && st.OverviewAsk }, "second reviewer loaded")
	otherCall("POST", "/api/pr/overview")
	waitFor(otherCall, func(st stateDTO) bool { return st.OverviewReady }, "Overview written to cache")
	other.Close()

	web("POST", "/api/pr/refresh")
	st = waitFor(web, func(st stateDTO) bool { return st.OverviewReady }, "Refresh to pick up the cached Overview")
	if len(st.Areas) != 1 || st.Areas[0].Title != "Token validation" {
		t.Fatalf("expected cached Code Area after Refresh, got %#v", st.Areas)
	}
	if st.Areas[0].Why != why {
		t.Errorf("why = %q, want %q", st.Areas[0].Why, why)
	}
	if b, _ := os.ReadFile(args); !strings.Contains(string(b), "\n- Ask why a limit is that number.\n") {
		t.Errorf("serve's Overview was not told the rule: %s", b)
	}
	if b, _ := os.ReadFile(runs); strings.Count(string(b), "run") != 1 {
		t.Fatalf("Refresh ran a model: claude ran %d times, want 1", strings.Count(string(b), "run"))
	}
}

func TestRefreshAfterAFailedOverviewReturnsToTheAsk(t *testing.T) {
	h := apptest.New(t, apptest.PR{
		Number: 15,
		Title:  "Tighten token check",
		Base:   map[string]string{"auth.go": "package p\n\nfunc Check(tok string) bool {\n\treturn tok != \"\"\n}\n"},
		Head:   map[string]string{"auth.go": "package p\n\nfunc Check(tok string) bool {\n\treturn len(tok) > 8\n}\n"},
	})
	h.Reply("gh", apptest.Reply{
		Args:   []string{"api", "graphql", "-f", "owner=" + apptest.Owner, "-f", "repo=" + apptest.Repo, "-F", "number=15"},
		Stdout: `{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[]}}}}}`,
	})
	fakeBin := t.TempDir()
	if err := os.WriteFile(filepath.Join(fakeBin, "claude"), []byte("#!/bin/sh\necho 'model unavailable' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))

	srv, err := New(h.Clone, "15", app.Options{Provider: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	baseURL, client := newTestServer(t, srv)
	call := func(method, path string) stateDTO {
		t.Helper()
		req, _ := http.NewRequest(method, baseURL+path, strings.NewReader(`{}`))
		req.Header.Set("X-R3-Token", srv.Token())
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var st stateDTO
		_ = json.NewDecoder(resp.Body).Decode(&st)
		return st
	}
	waitFor := func(ok func(stateDTO) bool, what string) {
		t.Helper()
		var st stateDTO
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
			if st = call("GET", "/api/state"); ok(st) {
				return
			}
		}
		t.Fatalf("timed out waiting for %s: ask=%v running=%v status=%q", what, st.OverviewAsk, st.OverviewRunning, st.OverviewStatus)
	}

	waitFor(func(st stateDTO) bool { return !st.Parsing && !st.MakingWorktree && st.OverviewAsk }, "no cached Overview")
	call("POST", "/api/pr/overview")
	waitFor(func(st stateDTO) bool { return strings.HasPrefix(st.OverviewStatus, "Overview failed:") }, "the failed Overview")
	call("POST", "/api/pr/refresh")
	waitFor(func(st stateDTO) bool { return st.OverviewAsk && st.OverviewStatus == "" }, "Refresh to drop the stale failure")
}
