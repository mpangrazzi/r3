// Package web serves r3's local-first, embedded browser UI over internal/app.
package web

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
)

//go:embed static/*
var staticFS embed.FS

const (
	maxBodyBytes = 1 << 20
	pingInterval = 15 * time.Second
	cspHeader    = "default-src 'self'; style-src 'self' 'unsafe-inline'; script-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'"
)

type screenMode string

const (
	screenInbox screenMode = "inbox"
	screenPR    screenMode = "pr"
)

// Server holds the active repository/PR state, security token, and SSE hub.
type Server struct {
	dir     string
	opts    app.Options
	token   string
	hl      *Highlighter
	static  fs.FS
	done    chan struct{}
	closeMu sync.Once

	mu             sync.RWMutex
	bg             sync.WaitGroup
	closed         bool
	port           int
	version        uint64
	gen            uint64
	screen         screenMode
	repo           *repo.Repo
	pr             github.PR
	wt             repo.Worktree
	review         *analysis.Review
	parsing        bool
	overviewStatus string
	overviewAsk    bool
	overviewReady  bool
	overviewNotice string
	overviewCancel context.CancelFunc
	overviewRun    uint64
	reviewedPath   string
	reviewed       app.Marks
	reviewedDisk   app.Marks       // what the file held when last read or written, as draftDisk is for draft
	changed        map[string]bool // Changes that changed since they were Reviewed; replaced, never written to
	draftPath      string
	draft          app.Draft // its Comments are never changed in place
	draftDisk      app.Draft
	submitting     bool
	threads        []github.Thread
	gs             github.Status
	everywhere     bool   // the Inbox is of every repository: r3 serve started outside a clone
	wtMaking       string // the head whose worktree is being made, or ""
	wtErr          string // why wt has no Path
	errText        string
	subs           map[chan uint64]struct{}
}

// ValidateLoopbackAddr permits only 127.0.0.1, ::1, or localhost with a valid port.
func ValidateLoopbackAddr(addr string) error {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid --addr %q: %w", addr, err)
	}
	if !isLoopbackHost(host) {
		return fmt.Errorf("refusing non-loopback --addr host %q (allowed: 127.0.0.1, localhost, ::1)", host)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 0 || port > 65535 {
		return fmt.Errorf("invalid --addr port %q (expected 0-65535)", portStr)
	}
	return nil
}

func isLoopbackHost(host string) bool {
	return strings.EqualFold(host, "localhost") || host == "127.0.0.1" || host == "::1"
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// New creates a Server rooted at dir. If target is non-empty, it opens that PR
// or commit immediately; otherwise it opens Inbox mode (or a clean landing state
// when dir is outside any git clone).
func New(dir, target string, opts app.Options) (*Server, error) {
	tok, err := newToken()
	if err != nil {
		return nil, err
	}
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		return nil, err
	}
	s := &Server{
		dir:      dir,
		opts:     opts,
		token:    tok,
		hl:       newHighlighter(),
		static:   sub,
		done:     make(chan struct{}),
		screen:   screenInbox,
		reviewed: app.Marks{},
		subs:     map[chan uint64]struct{}{},
	}
	r, err := app.OpenRepo(dir)
	s.everywhere = err != nil
	if target != "" {
		if err := s.openTarget(target); err != nil {
			return nil, err
		}
		return s, nil
	}
	if !s.everywhere {
		s.repo = r
		s.goBG(func() { app.Prune(r, 0) })
	}
	return s, nil
}

// Token returns the server's random session token.
func (s *Server) Token() string { return s.token }

// Listen validates addr, binds the TCP socket, records the bound port for DNS
// rebinding checks, and returns the listener and authenticated launch URL.
func (s *Server) Listen(addr string) (net.Listener, string, error) {
	if err := ValidateLoopbackAddr(addr); err != nil {
		return nil, "", err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, "", err
	}
	tcpAddr := ln.Addr().(*net.TCPAddr)
	s.mu.Lock()
	s.port = tcpAddr.Port
	s.mu.Unlock()
	host := "127.0.0.1"
	if ip := tcpAddr.IP; ip != nil && ip.To4() == nil {
		host = "::1"
	}
	launchURL := fmt.Sprintf("http://%s/?token=%s", net.JoinHostPort(host, strconv.Itoa(tcpAddr.Port)), s.token)
	return ln, launchURL, nil
}

// SetPort pins the expected loopback port when serving through an externally
// created listener (such as httptest.NewServer).
func (s *Server) SetPort(port int) {
	s.mu.Lock()
	s.port = port
	s.mu.Unlock()
}

// Close cancels in-flight Overview runs, closes active SSE streams, and waits
// for background tasks to finish.
func (s *Server) Close() {
	s.closeMu.Do(func() {
		close(s.done)
		s.mu.Lock()
		s.closed = true
		s.overviewRun++
		if s.overviewCancel != nil {
			s.overviewCancel()
			s.overviewCancel = nil
		}
		for ch := range s.subs {
			close(ch)
			delete(s.subs, ch)
		}
		s.mu.Unlock()
		s.bg.Wait()
	})
}

func (s *Server) goBG(fn func()) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.bg.Add(1)
	s.mu.Unlock()
	go func() {
		defer s.bg.Done()
		fn()
	}()
}

func (s *Server) modelSpec() string {
	return agent.ResolveModel(s.opts.Provider, s.opts.Model)
}

func (s *Server) bumpLocked() uint64 {
	s.version++
	v := s.version
	for ch := range s.subs {
		select {
		case ch <- v:
		default:
		}
	}
	return v
}

func (s *Server) openTarget(target string) error {
	var (
		r      *repo.Repo
		pr     github.PR
		wt     repo.Worktree
		cached bool
		err    error
	)
	s.mu.RLock()
	activeRepo := s.repo
	s.mu.RUnlock()

	r, pr, wt, cached, err = app.OpenPR(s.dir, target)
	if err != nil && activeRepo != nil {
		if n, perr := app.ParsePRArg(activeRepo, target); perr == nil {
			if pr2, wt2, c2, oerr := app.OpenPRNumber(activeRepo, n); oerr == nil {
				r, pr, wt, cached, err = activeRepo, pr2, wt2, c2, nil
			} else {
				err = oerr
			}
		} else if !activeRepo.Bare {
			if pr2, wt2, cerr := app.OpenCommitTarget(activeRepo, target); cerr == nil {
				r, pr, wt, cached, err = activeRepo, pr2, wt2, true, nil
			}
		}
	}
	if err != nil {
		return err
	}

	s.mu.Lock()
	s.overviewRun++
	if s.overviewCancel != nil {
		s.overviewCancel()
		s.overviewCancel = nil
	}
	s.gen++
	gen := s.gen
	s.screen = screenPR
	s.repo = r
	s.pr = pr
	s.wt = wt
	s.review = nil
	s.parsing = true
	s.overviewStatus = ""
	s.overviewAsk = false
	s.overviewReady = false
	s.overviewNotice = ""
	s.reviewed, s.changed = app.Marks{}, nil
	s.reviewedPath = ""
	s.draft, s.draftDisk = app.Draft{}, app.Draft{}
	s.draftPath = ""
	s.threads = nil
	s.gs = github.Status{}
	s.wtMaking, s.wtErr = "", ""
	s.errText = ""
	if !app.IsCommit(pr) {
		if dp, derr := app.DraftPath(r.Owner, r.Name, pr.Number); derr == nil {
			s.draftPath = dp
			if d, lerr := app.LoadDraft(dp); lerr == nil {
				s.draft, s.draftDisk = d.WrittenOn(wt), d
			}
		}
	}
	s.bumpLocked()
	s.mu.Unlock()

	if !app.IsCommit(pr) {
		s.goBG(func() { app.Prune(r, pr.Number) })
		s.goBG(func() { s.fetchThreadsAsync(gen, r.Owner, r.Name, pr.Number) })
		s.goBG(func() { s.fetchStatus(gen, r.Owner, r.Name, pr.Number) })
	}
	if wt.Path == "" {
		s.goBG(func() { s.checkoutAndLoad(gen, r, pr) })
		return nil
	}
	s.loadReviewFor(gen, r, pr, wt)
	if cached && !app.IsCommit(pr) {
		s.goBG(func() { s.refreshAsync(gen, r, pr, wt) })
	}
	return nil
}

func (s *Server) checkoutAndLoad(gen uint64, r *repo.Repo, pr github.PR) {
	wt, err := r.Fetch(pr.Number, pr.BaseRef, pr.BaseSHA)
	s.mu.Lock()
	if s.gen != gen {
		s.mu.Unlock()
		return
	}
	if err != nil {
		s.parsing = false
		s.errText = err.Error()
		s.bumpLocked()
		s.mu.Unlock()
		return
	}
	s.wt = wt
	s.bumpLocked()
	s.mu.Unlock()
	s.addWorktree(gen, r, pr)
	s.loadReviewFor(gen, r, pr, wt)
}

// addWorktree makes the PR's worktree in the background, unless it is there or
// on its way. The PR shows meanwhile: only a model that reads the repository
// waits for it.
func (s *Server) addWorktree(gen uint64, r *repo.Repo, pr github.PR) {
	s.mu.Lock()
	wt := s.wt
	if s.gen != gen || wt.Path != "" || wt.Head == s.wtMaking {
		s.mu.Unlock()
		return
	}
	s.wtMaking, s.wtErr = wt.Head, ""
	s.bumpLocked()
	s.mu.Unlock()
	s.goBG(func() {
		wt, err := app.AddWorktree(r, pr, wt)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.repo != r || s.pr.Number != pr.Number || s.wt.Head != wt.Head {
			return
		}
		if s.wtMaking = ""; err != nil {
			s.wtErr = err.Error()
		} else {
			s.wt = wt
		}
		s.bumpLocked()
	})
}

func (s *Server) loadReviewFor(gen uint64, r *repo.Repo, pr github.PR, wt repo.Worktree) {
	rev, pass, err := app.LoadReview(r, wt)
	s.mu.Lock()
	if s.gen != gen {
		s.mu.Unlock()
		if pass != nil {
			_ = pass()
		}
		return
	}
	if err != nil {
		s.parsing = false
		s.errText = err.Error()
		s.bumpLocked()
		s.mu.Unlock()
		return
	}
	s.review = rev
	s.errText = ""
	s.reloadDraftLocked()
	if pass == nil {
		s.parsing = false
		s.loadReviewedLocked(r, pr)
		s.bumpLocked()
		s.mu.Unlock()
		s.startOverviewAsync(gen, rev, pr, wt, r.Owner, r.Name, false)
		return
	}
	s.parsing = true
	s.bumpLocked()
	s.mu.Unlock()

	s.goBG(func() {
		full := pass()
		s.mu.Lock()
		if s.gen != gen || s.review != rev || full == nil {
			s.mu.Unlock()
			return
		}
		s.review = full
		s.parsing = false
		s.loadReviewedLocked(r, pr)
		s.bumpLocked()
		s.mu.Unlock()
		s.startOverviewAsync(gen, full, pr, wt, r.Owner, r.Name, false)
	})
}

func (s *Server) loadReviewedLocked(r *repo.Repo, pr github.PR) {
	s.reviewed, s.reviewedDisk = app.Marks{}, nil
	s.reviewedPath, _ = app.ReviewedPathFor(r.Owner, r.Name, pr)
	_ = s.syncMarksLocked()
}

// syncMarksLocked writes the marks, with those another r3 made on the same PR.
func (s *Server) syncMarksLocked() error {
	set, err := app.SyncMarks(s.reviewedPath, s.reviewedDisk, s.reviewed, s.review)
	if err == nil {
		s.reviewed, s.reviewedDisk = set, maps.Clone(set)
	}
	s.changed = s.reviewed.Changed(s.review)
	return err
}

// syncDraftLocked writes the Draft, with what another r3 on the same PR did to
// it, on the lines of the Review on show, and reports whether that changed
// what it says.
func (s *Server) syncDraftLocked() (changed bool, err error) {
	var wt repo.Worktree
	if s.review != nil { // else s.wt is ahead of what the browser shows
		wt = s.wt
	}
	d, err := app.SyncDraft(s.repo, wt, s.draftPath, s.draftDisk, s.draft)
	if err != nil {
		return false, err
	}
	changed = !d.Same(s.draft)
	s.draft, s.draftDisk = d, d
	return changed, nil
}

func (s *Server) reloadDraftLocked() {
	if !s.submitting {
		if changed, _ := s.syncDraftLocked(); changed {
			s.bumpLocked()
		}
	}
}

func (s *Server) reloadDiskStateLocked(r *repo.Repo, pr github.PR) {
	s.reloadDraftLocked()
	if s.review != nil && !s.parsing {
		s.loadReviewedLocked(r, pr)
	}
}

func (s *Server) fetchThreadsAsync(gen uint64, owner, name string, number int) {
	ts, err := github.FetchThreads(owner, name, number)
	if err != nil {
		return
	}
	s.mu.Lock()
	if s.gen != gen {
		s.mu.Unlock()
		return
	}
	s.threads = ts
	s.bumpLocked()
	s.mu.Unlock()
}

// fetchStatus reads GitHub's Status of the PR. A failure says nothing: r3
// then knows no more than it did.
func (s *Server) fetchStatus(gen uint64, owner, name string, number int) {
	st, err := github.FetchStatus(owner, name, number)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gen == gen {
		s.gs = st
		s.bumpLocked()
	}
}

func (s *Server) applyRefreshLocked(gen uint64, r *repo.Repo, nextPR github.PR, nextWT repo.Worktree) (headMoved bool, nextGen uint64, stale bool) {
	if s.gen != gen {
		return false, 0, true
	}
	headMoved = nextWT.Head != s.wt.Head || nextWT.Base != s.wt.Base
	s.pr = nextPR
	if !headMoved {
		s.reloadDiskStateLocked(r, nextPR)
		s.bumpLocked()
		return false, gen, false
	}
	s.reloadDraftLocked()
	s.overviewRun++
	if s.overviewCancel != nil {
		s.overviewCancel()
		s.overviewCancel = nil
	}
	s.gen++
	nextGen = s.gen
	s.wt = nextWT
	s.review = nil
	s.parsing = true
	s.overviewStatus = ""
	s.overviewAsk = false
	s.overviewReady = false
	s.overviewNotice = ""
	s.bumpLocked()
	return true, nextGen, false
}

func (s *Server) refreshAsync(gen uint64, r *repo.Repo, pr github.PR, wt repo.Worktree) {
	nextPR, nextWT, err := app.RefreshPR(r, pr, wt)
	if err != nil {
		return
	}
	s.mu.Lock()
	headMoved, nextGen, stale := s.applyRefreshLocked(gen, r, nextPR, nextWT)
	s.mu.Unlock()
	if stale || !headMoved {
		s.addWorktree(gen, r, nextPR)
		return
	}

	s.addWorktree(nextGen, r, nextPR)
	s.goBG(func() { s.fetchThreadsAsync(nextGen, r.Owner, r.Name, nextPR.Number) })
	s.goBG(func() { s.fetchStatus(nextGen, r.Owner, r.Name, nextPR.Number) })
	s.loadReviewFor(nextGen, r, nextPR, nextWT)
}

func (s *Server) startOverviewAsync(gen uint64, rev *analysis.Review, pr github.PR, wt repo.Worktree, owner, name string, run bool) (started bool, err error) {
	if s.opts.NoLLM {
		s.mu.Lock()
		if !s.closed && s.gen == gen && s.review == rev {
			s.overviewStatus = "AI off (--no-llm)"
			s.overviewAsk = false
			s.overviewReady = false
			s.bumpLocked()
		}
		s.mu.Unlock()
		if run {
			return false, errors.New("Overview is disabled (--no-llm)")
		}
		return false, nil
	}
	if rev == nil || len(rev.Themes) == 0 {
		return false, nil
	}
	model := s.modelSpec()
	effort := s.opts.Effort
	ctx := context.Background()

	var runID uint64
	s.mu.Lock()
	if s.closed || s.gen != gen || s.review != rev {
		s.mu.Unlock()
		if run {
			return false, errors.New("PR analysis changed")
		}
		return false, nil
	}
	if run {
		if s.overviewReady || s.overviewCancel != nil {
			s.mu.Unlock()
			return false, nil
		}
		s.overviewRun++
		runID = s.overviewRun
		prov, _ := agent.SplitProviderModel(model)
		s.overviewStatus = prov + " is mapping Goal, Code Areas, and Change roles..."
		s.overviewAsk = false
		s.overviewReady = false
		s.overviewNotice = ""
		ctx, s.overviewCancel = context.WithCancel(ctx)
		s.bumpLocked()
	} else {
		if s.overviewCancel != nil || s.overviewReady {
			s.mu.Unlock()
			return false, nil
		}
		s.overviewRun++
		runID = s.overviewRun
	}
	s.mu.Unlock()

	s.goBG(func() {
		out, err := app.RunOverview(ctx, rev, pr, wt, owner, name, model, effort, run)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed || s.gen != gen || s.review != rev || s.overviewRun != runID {
			return
		}
		if run && s.overviewCancel != nil {
			s.overviewCancel()
			s.overviewCancel = nil
		}
		switch {
		case errors.Is(err, app.ErrNotCached):
			s.overviewStatus = ""
			s.overviewAsk = true
			s.overviewReady = false
		case errors.Is(err, agent.ErrNoClaude):
			s.overviewStatus = "AI off: claude is not installed"
			s.overviewAsk = false
			s.overviewReady = false
		case errors.Is(err, context.Canceled):
			s.overviewStatus = ""
			s.overviewAsk = true
			s.overviewReady = false
		case err != nil:
			s.overviewStatus = "Overview failed: " + err.Error()
			s.overviewAsk = false
			s.overviewReady = false
		default:
			s.review = out.Result.Apply(rev)
			s.overviewStatus = ""
			s.overviewAsk = false
			s.overviewReady = true
			s.overviewNotice = ""
			if out.Omitted > 0 {
				s.overviewNotice = fmt.Sprintf("AI mapped %d of %d Changes; the rest stay grouped by directory", out.Total-out.Omitted, out.Total)
			}
		}
		s.bumpLocked()
	})
	return true, nil
}

// Handler returns the HTTP handler enforcing DNS rebinding, token auth, and CSRF guards.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.handleIndex)
	mux.HandleFunc("GET /assets/", s.handleAsset)
	mux.HandleFunc("GET /api/state", s.handleGetState)
	mux.HandleFunc("GET /api/change", s.handleGetChange)
	mux.HandleFunc("GET /api/inbox", s.handleGetInbox)
	mux.HandleFunc("POST /api/open", s.handleOpen)
	mux.HandleFunc("POST /api/inbox/show", s.handleShowInbox)
	mux.HandleFunc("POST /api/pr/refresh", s.handleRefresh)
	mux.HandleFunc("POST /api/pr/status", s.handleStatus)
	mux.HandleFunc("POST /api/pr/overview", s.handleOverview)
	mux.HandleFunc("POST /api/pr/reviewed", s.handleReviewed)
	mux.HandleFunc("GET /api/pr/draft", s.handleGetDraft)
	mux.HandleFunc("GET /api/pr/about", s.handleAbout)
	mux.HandleFunc("POST /api/pr/draft/comment", s.handleSaveDraftComment)
	mux.HandleFunc("DELETE /api/pr/draft/comment", s.handleDeleteDraftComment)
	mux.HandleFunc("PUT /api/pr/draft/summary", s.handleSaveDraftSummary)
	mux.HandleFunc("POST /api/pr/review/submit", s.handleSubmitReview)
	mux.HandleFunc("POST /api/pr/approve", s.handleApprove)
	mux.HandleFunc("POST /api/pr/threads/reply", s.handleThreadReply)
	mux.HandleFunc("POST /api/pr/threads/resolve", s.handleThreadResolve)
	mux.HandleFunc("GET /api/events", s.handleEvents)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.allowedHost(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
			if !s.authorizedRequest(r) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if !sameOriginRequest(r) {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func (s *Server) allowedHost(rawHost string) bool {
	host, portStr, err := net.SplitHostPort(rawHost)
	if err != nil {
		return false
	}
	if !isLoopbackHost(host) {
		return false
	}
	s.mu.RLock()
	wantPort := s.port
	s.mu.RUnlock()
	if wantPort > 0 {
		return portStr == strconv.Itoa(wantPort)
	}
	p, err := strconv.Atoi(portStr)
	return err == nil && p > 0 && p <= 65535
}

func sameOriginRequest(r *http.Request) bool {
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "http" && u.Scheme != "https" || !strings.EqualFold(u.Host, r.Host) {
			return false
		}
	}
	if sfs := r.Header.Get("Sec-Fetch-Site"); sfs != "" && sfs != "same-origin" && sfs != "none" {
		return false
	}
	return true
}

func (s *Server) validToken(cand string) bool {
	return len(cand) > 0 && subtle.ConstantTimeCompare([]byte(cand), []byte(s.token)) == 1
}

func (s *Server) cookieName() string {
	s.mu.RLock()
	p := s.port
	s.mu.RUnlock()
	if p > 0 {
		return fmt.Sprintf("r3_token_%d", p)
	}
	return "r3_token"
}

func (s *Server) validCookie(r *http.Request) bool {
	c, err := r.Cookie(s.cookieName())
	return err == nil && s.validToken(c.Value)
}

func (s *Server) authorizedRequest(r *http.Request) bool {
	if tok := r.Header.Get("X-R3-Token"); tok != "" {
		return s.validToken(tok)
	}
	return s.validCookie(r)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if q := r.URL.Query().Get("token"); q != "" {
		if !s.validToken(q) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     s.cookieName(),
			Value:    s.token,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
		})
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	if !s.validCookie(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	data, err := fs.ReadFile(s.static, "index.html")
	if err != nil {
		http.Error(w, "missing index", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", cspHeader)
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *Server) handleAsset(w http.ResponseWriter, r *http.Request) {
	if !s.authorizedRequest(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/assets/")
	var ct string
	switch name {
	case "app.css":
		ct = "text/css; charset=utf-8"
	case "app.js":
		ct = "application/javascript; charset=utf-8"
	case "logo.svg":
		ct = "image/svg+xml"
	default:
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(s.static, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", ct)
	_, _ = w.Write(data)
}

type progressDTO struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

type prDTO struct {
	Number          int    `json:"number"`
	Title           string `json:"title"`
	Author          string `json:"author"`
	Additions       int    `json:"additions"`
	Deletions       int    `json:"deletions"`
	Files           int    `json:"files"`
	BaseRef         string `json:"base_ref"`
	HeadRef         string `json:"head_ref"`
	ViewerDidAuthor bool   `json:"viewer_did_author"`
}

type areaDTO struct {
	Index         int      `json:"index"`
	Title         string   `json:"title"`
	Summary       string   `json:"summary"`
	Why           string   `json:"why"`
	Noise         bool     `json:"noise"`
	Risky         bool     `json:"risky"`
	RaisedSignals int      `json:"raised_signals"`
	Done          int      `json:"done"`
	Total         int      `json:"total"`
	ChangeIDs     []string `json:"change_ids"`
}

type changeSummaryDTO struct {
	ID              string `json:"id"`
	Symbol          string `json:"symbol"`
	File            string `json:"file"`
	Noise           string `json:"noise"`
	Risk            string `json:"risk"`
	Role            string `json:"role"`
	Reviewed        bool   `json:"reviewed"`
	Changed         bool   `json:"changed"` // since it was Reviewed
	Add             int    `json:"add"`
	Del             int    `json:"del"`
	RaisedSignals   int    `json:"raised_signals"`
	ThreadsCount    int    `json:"threads_count"`
	UnresolvedCount int    `json:"unresolved_count"`
}

type graphEdgeDTO struct {
	From     int    `json:"from"`
	To       int    `json:"to"`
	Count    int    `json:"count"`
	Kind     string `json:"kind"`
	Label    string `json:"label"`
	Semantic bool   `json:"semantic"`
}

type stateDTO struct {
	Version         uint64                      `json:"version"`
	Screen          screenMode                  `json:"screen"`
	Repo            string                      `json:"repo"`
	PR              *prDTO                      `json:"pr"`
	HeadSHA         string                      `json:"head_sha"`
	IsCommit        bool                        `json:"is_commit"`
	Goal            string                      `json:"goal"`
	Parsing         bool                        `json:"parsing"`
	LLMEnabled      bool                        `json:"llm_enabled"`
	OverviewStatus  string                      `json:"overview_status"`
	OverviewAsk     bool                        `json:"overview_ask"`
	OverviewReady   bool                        `json:"overview_ready"`
	OverviewRunning bool                        `json:"overview_running"`
	OverviewNotice  string                      `json:"overview_notice"`
	Progress        progressDTO                 `json:"progress"`
	NoiseUnread     int                         `json:"noise_unread"`
	Status          []app.StatusFlag            `json:"status"`
	Unread          int                         `json:"unread"` // Changes not Reviewed, Noise included
	MakingWorktree  bool                        `json:"making_worktree"`
	WorktreeError   string                      `json:"worktree_error,omitempty"`
	DraftCount      int                         `json:"draft_count"`
	Areas           []areaDTO                   `json:"areas"`
	Changes         map[string]changeSummaryDTO `json:"changes"`
	Graph           []graphEdgeDTO              `json:"graph"`
	ThreadsCount    int                         `json:"threads_count"`
	UnresolvedCount int                         `json:"unresolved_count"`
	Error           string                      `json:"error"`
}

func (s *Server) headSHALocked() string {
	if s.wt.Head != "" {
		return s.wt.Head
	}
	return s.pr.HeadSHA
}

func (s *Server) snapshotState() stateDTO {
	s.mu.RLock()
	repoLabel := ""
	if s.repo != nil {
		repoLabel = s.repo.Owner + "/" + s.repo.Name
	}
	version := s.version
	screen := s.screen
	pr := s.pr
	headSHA := s.headSHALocked()
	rev := s.review
	parsing := s.parsing
	overviewStatus := s.overviewStatus
	overviewAsk := s.overviewAsk
	overviewReady := s.overviewReady
	overviewRunning := s.overviewCancel != nil
	overviewNotice := s.overviewNotice
	draftCount := len(s.draft.Comments)
	errText := s.errText
	gs := s.gs
	making, wtErr := s.wtMaking != "", s.wtErr
	var threads []github.Thread
	var reviewed app.Marks
	var changed map[string]bool
	if screen == screenPR {
		threads = slices.Clone(s.threads)
		if !parsing && rev != nil {
			reviewed, changed = maps.Clone(s.reviewed), s.changed
		}
	}
	s.mu.RUnlock()

	st := stateDTO{
		Version:         version,
		Screen:          screen,
		Repo:            repoLabel,
		LLMEnabled:      !s.opts.NoLLM,
		OverviewStatus:  overviewStatus,
		OverviewAsk:     overviewAsk,
		OverviewReady:   overviewReady,
		OverviewRunning: overviewRunning,
		MakingWorktree:  making,
		WorktreeError:   wtErr,
		OverviewNotice:  overviewNotice,
		DraftCount:      draftCount,
		Areas:           []areaDTO{},
		Changes:         map[string]changeSummaryDTO{},
		Graph:           []graphEdgeDTO{},
		Status:          []app.StatusFlag{},
		Error:           errText,
	}
	if screen != screenPR {
		return st
	}
	st.HeadSHA = headSHA
	st.IsCommit = app.IsCommit(pr)
	st.Parsing = parsing
	st.Status = append(st.Status, app.StatusFlags(gs, headSHA, pr.BaseRef, "Refresh")...)
	st.PR = &prDTO{
		Number:          pr.Number,
		Title:           pr.Title,
		Author:          pr.Author,
		Additions:       pr.Additions,
		Deletions:       pr.Deletions,
		Files:           pr.Files,
		BaseRef:         pr.BaseRef,
		HeadRef:         pr.HeadRef,
		ViewerDidAuthor: pr.ViewerDidAuthor,
	}
	if rev != nil && rev.Goal != "" {
		st.Goal = rev.Goal
	} else {
		st.Goal = app.DefaultGoal(pr.Title, pr.Body)
	}
	st.ThreadsCount = len(threads)
	for _, t := range threads {
		if !t.Resolved {
			st.UnresolvedCount++
		}
	}
	if rev == nil {
		return st
	}
	placed := app.PlaceAllThreads(rev, threads)
	var totalDone, totalAll int
	for ti, t := range rev.Themes {
		ids := make([]string, 0, len(t.ChangeIDs))
		done, total := 0, 0
		raised := app.ThemeRaisedSignals(rev, t)
		for _, id := range t.ChangeIDs {
			c := rev.Changes[id]
			if c == nil {
				continue
			}
			ids = append(ids, id)
			add, del := c.Stat()
			cRaised := 0
			for _, sig := range c.Signals {
				if sig.Raised() {
					cRaised++
				}
			}
			tp := placed[id]
			tc, uc := threadCounts(tp)
			revd := !parsing && reviewed.Has(c)
			if !parsing && !revd {
				st.Unread++
			}
			if !t.Noise && c.Noise == "" {
				total++
				if revd {
					done++
				}
			}
			st.Changes[id] = changeSummaryDTO{
				ID:              c.ID,
				Symbol:          c.Symbol,
				File:            c.File,
				Noise:           c.Noise,
				Risk:            c.Risk,
				Role:            c.Role,
				Reviewed:        revd,
				Changed:         changed[id] && !revd,
				Add:             add,
				Del:             del,
				RaisedSignals:   cRaised,
				ThreadsCount:    tc,
				UnresolvedCount: uc,
			}
		}
		if !t.Noise {
			totalDone += done
			totalAll += total
		}
		st.Areas = append(st.Areas, areaDTO{
			Index:         ti,
			Title:         t.Title,
			Summary:       app.ThemeSummary(rev, ti),
			Why:           app.ThemeWhy(rev, ti),
			Noise:         t.Noise,
			Risky:         rev.Risky(t),
			RaisedSignals: raised,
			Done:          done,
			Total:         total,
			ChangeIDs:     ids,
		})
	}
	if !parsing {
		st.Progress = progressDTO{Done: totalDone, Total: totalAll}
		st.NoiseUnread = app.NoiseUnread(reviewed, rev)
	}
	for _, e := range rev.ThemeEdges {
		count := len(e.Symbols)
		if count == 0 {
			count = 1
		}
		st.Graph = append(st.Graph, graphEdgeDTO{
			From:     e.From,
			To:       e.To,
			Count:    count,
			Kind:     edgeKind(e),
			Label:    e.Label,
			Semantic: e.Semantic,
		})
	}
	return st
}

func threadCounts(tp app.ThreadPlacement) (total, unresolved int) {
	for _, ts := range tp.At {
		for _, t := range ts {
			total++
			if !t.Resolved {
				unresolved++
			}
		}
	}
	for _, t := range tp.Elsewhere {
		total++
		if !t.Resolved {
			unresolved++
		}
	}
	return total, unresolved
}

func edgeKind(e analysis.ThemeEdge) string {
	if e.Semantic {
		return "semantic"
	}
	kind, _, _ := strings.Cut(e.Label, " ")
	switch kind {
	case "calls", "references", "tests":
		return kind
	default:
		return "references"
	}
}

func (s *Server) handleGetState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.snapshotState())
}

type signalDTO struct {
	Metric    string `json:"metric"`
	Label     string `json:"label"`
	Before    int    `json:"before"`
	After     int    `json:"after"`
	Threshold int    `json:"threshold"`
	Over      bool   `json:"over"`
	Raised    bool   `json:"raised"`
	Tool      string `json:"tool"`
	How       string `json:"how"`
	Source    string `json:"source"`
}

type lineDTO struct {
	Index int    `json:"index"`
	Kind  string `json:"kind"`
	Old   int    `json:"old"`
	New   int    `json:"new"`
	HTML  string `json:"html"`
}

type splitRowDTO struct {
	Left  *lineDTO `json:"left"`
	Right *lineDTO `json:"right"`
}

type commentDTO struct {
	Author string `json:"author"`
	Body   string `json:"body"`
}

type threadDTO struct {
	ID        string       `json:"id"`
	Line      int          `json:"line"`
	Side      string       `json:"side"`
	Resolved  bool         `json:"resolved"`
	Outdated  bool         `json:"outdated"`
	LineIndex int          `json:"line_index"`
	Comments  []commentDTO `json:"comments"`
}

func toThreadDTO(t *github.Thread, lineIdx int) threadDTO {
	cs := make([]commentDTO, len(t.Comments))
	for i, cm := range t.Comments {
		cs[i] = commentDTO{Author: cm.Author, Body: cm.Body}
	}
	return threadDTO{
		ID:        t.ID,
		Line:      t.Line,
		Side:      t.Side,
		Resolved:  t.Resolved,
		Outdated:  t.Outdated,
		LineIndex: lineIdx,
		Comments:  cs,
	}
}

type draftItemDTO struct {
	Index      int     `json:"index"`
	Path       string  `json:"path"`
	Side       string  `json:"side"`
	Start      int     `json:"start"`
	Line       int     `json:"line"`
	LineIndex  int     `json:"line_index"`
	Body       string  `json:"body"`
	Suggestion *string `json:"suggestion,omitempty"`
}

type relatedChangeDTO struct {
	AreaIndex int    `json:"area_index"`
	ChangeID  string `json:"change_id"`
	Symbol    string `json:"symbol"`
	File      string `json:"file"`
	Kind      string `json:"kind"`
}

type changeDetailDTO struct {
	ID         string             `json:"id"`
	Symbol     string             `json:"symbol"`
	File       string             `json:"file"`
	Kind       string             `json:"kind"`
	Mode       string             `json:"mode"`
	Noise      string             `json:"noise"`
	Risk       string             `json:"risk"`
	Role       string             `json:"role"`
	Reviewed   bool               `json:"reviewed"`
	Add        int                `json:"add"`
	Del        int                `json:"del"`
	Signals    []signalDTO        `json:"signals"`
	RelatedIn  []relatedChangeDTO `json:"related_in"`
	RelatedOut []relatedChangeDTO `json:"related_out"`
	Lines      []lineDTO          `json:"lines"`
	SplitRows  []splitRowDTO      `json:"split_rows"`
	Threads    []threadDTO        `json:"threads"`
	Drafts     []draftItemDTO     `json:"drafts"`
	// The version of the PR the lines are of, which a Draft Comment on them keeps.
	HeadSHA string `json:"head_sha"`
	BaseSHA string `json:"base_sha"`
}

var metricShort = map[string]string{
	"cyclomatic": "cyc",
	"cognitive":  "cogn",
	"length":     "len",
	"statements": "stmts",
	"nesting":    "nest",
	"params":     "args",
}

func (s *Server) handleGetChange(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if id == "" {
		writeErr(w, http.StatusBadRequest, "missing change id")
		return
	}
	s.mu.RLock()
	rev := s.review
	parsing := s.parsing
	reviewed := !parsing && rev != nil && s.reviewed.Has(rev.Changes[id])
	threads, wt := slices.Clone(s.threads), s.wt
	draftComments := slices.Clone(s.draft.Comments)
	s.mu.RUnlock()

	if rev == nil || rev.Changes[id] == nil {
		writeErr(w, http.StatusNotFound, "change not found")
		return
	}
	c := rev.Changes[id]
	add, del := c.Stat()
	highlighted := s.hl.HighlightLines(c.File, c.Lines)
	lines := make([]lineDTO, len(c.Lines))
	for i, l := range c.Lines {
		lines[i] = lineDTO{
			Index: i,
			Kind:  string(l.Kind),
			Old:   l.Old,
			New:   l.New,
			HTML:  highlighted[i],
		}
	}
	signals := make([]signalDTO, 0, len(c.Signals))
	for _, sig := range c.Signals {
		row, _ := analysis.MetricFor(c.File, sig.Metric)
		label := metricShort[sig.Metric]
		if label == "" {
			label = sig.Metric
		}
		signals = append(signals, signalDTO{
			Metric:    sig.Metric,
			Label:     label,
			Before:    sig.Before,
			After:     sig.After,
			Threshold: sig.Threshold,
			Over:      sig.Over(),
			Raised:    sig.Raised(),
			Tool:      row.Tool,
			How:       row.How,
			Source:    row.Source,
		})
	}
	tp := app.PlaceThreads(rev, threads, c)
	outThreads := make([]threadDTO, 0, tp.Count())
	appendThread := func(lineIdx int, t *github.Thread) {
		outThreads = append(outThreads, toThreadDTO(t, lineIdx))
	}
	for i := range c.Lines {
		for _, t := range tp.At[i] {
			appendThread(i, t)
		}
	}
	for _, t := range tp.Elsewhere {
		appendThread(-1, t)
	}
	drafts := []draftItemDTO{}
	var leftIdx, rightIdx map[int]int
	for k, dc := range draftComments {
		if dc.Path != c.File || dc.Lost {
			continue
		}
		if leftIdx == nil {
			leftIdx = make(map[int]int, len(c.Lines))
			rightIdx = make(map[int]int, len(c.Lines))
			for i, l := range c.Lines {
				if _, exists := leftIdx[l.Old]; !exists {
					leftIdx[l.Old] = i
				}
				if _, exists := rightIdx[l.New]; !exists {
					rightIdx[l.New] = i
				}
			}
		}
		idxMap := rightIdx
		if dc.Side == "LEFT" {
			idxMap = leftIdx
		}
		if lineIdx, ok := idxMap[dc.Line]; ok {
			drafts = append(drafts, draftItemDTO{
				Index:      k,
				Path:       dc.Path,
				Side:       dc.Side,
				Start:      dc.Start,
				Line:       dc.Line,
				LineIndex:  lineIdx,
				Body:       dc.Body,
				Suggestion: dc.Suggestion,
			})
		}
	}
	inLinks, outLinks := app.RelatedChangeLinks(rev, c.ID)
	relIn := make([]relatedChangeDTO, 0, len(inLinks))
	for _, lk := range inLinks {
		relIn = append(relIn, relatedChangeDTO{
			AreaIndex: lk.ThemeIdx,
			ChangeID:  lk.ChangeID,
			Symbol:    lk.Symbol,
			File:      lk.File,
			Kind:      lk.Kind,
		})
	}
	relOut := make([]relatedChangeDTO, 0, len(outLinks))
	for _, lk := range outLinks {
		relOut = append(relOut, relatedChangeDTO{
			AreaIndex: lk.ThemeIdx,
			ChangeID:  lk.ChangeID,
			Symbol:    lk.Symbol,
			File:      lk.File,
			Kind:      lk.Kind,
		})
	}
	writeJSON(w, http.StatusOK, changeDetailDTO{
		ID:         c.ID,
		Symbol:     c.Symbol,
		File:       c.File,
		Kind:       c.Kind,
		Mode:       c.Mode,
		Noise:      c.Noise,
		Risk:       c.Risk,
		Role:       c.Role,
		Reviewed:   reviewed,
		Add:        add,
		Del:        del,
		Signals:    signals,
		RelatedIn:  relIn,
		RelatedOut: relOut,
		Lines:      lines,
		SplitRows:  buildSplitRows(lines),
		Threads:    outThreads,
		Drafts:     drafts,
		HeadSHA:    wt.Head,
		BaseSHA:    wt.Base,
	})
}

func buildSplitRows(lines []lineDTO) []splitRowDTO {
	rows := make([]splitRowDTO, 0, len(lines))
	for i := 0; i < len(lines); {
		if lines[i].Kind == " " {
			rows = append(rows, splitRowDTO{Left: &lines[i], Right: &lines[i]})
			i++
			continue
		}
		dStart := i
		for i < len(lines) && lines[i].Kind == "-" {
			i++
		}
		aStart := i
		for i < len(lines) && lines[i].Kind == "+" {
			i++
		}
		dCount := aStart - dStart
		aCount := i - aStart
		n := max(dCount, aCount)
		for k := range n {
			var row splitRowDTO
			if k < dCount {
				l := lines[dStart+k]
				row.Left = &l
			}
			if k < aCount {
				r := lines[aStart+k]
				row.Right = &r
			}
			rows = append(rows, row)
		}
		if i == dStart {
			i++
		}
	}
	return rows
}

type inboxItemDTO struct {
	Repo      string       `json:"repo"` // "" for the Inbox's own
	Number    int          `json:"number"`
	Title     string       `json:"title"`
	Author    string       `json:"author"`
	IsBot     bool         `json:"is_bot"`
	Created   string       `json:"created"`
	Additions int          `json:"additions"`
	Deletions int          `json:"deletions"`
	Status    string       `json:"status"`
	Progress  *progressDTO `json:"progress,omitempty"`
}

type inboxSectionDTO struct {
	Title     string         `json:"title"`
	Highlight bool           `json:"highlight"`
	Items     []inboxItemDTO `json:"items"`
}

type commitDTO struct {
	SHA      string `json:"sha"`
	ShortSHA string `json:"short_sha"`
	Subject  string `json:"subject"`
	Author   string `json:"author"`
	Date     string `json:"date"`
	Merge    bool   `json:"merge"`
}

type inboxDTO struct {
	HasRepo  bool              `json:"has_repo"`
	Bare     bool              `json:"bare"`
	Sections []inboxSectionDTO `json:"sections"`
	Commits  []commitDTO       `json:"commits"`
	Error    string            `json:"error,omitempty"`
}

func (s *Server) handleGetInbox(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	rp := s.repo
	s.mu.RUnlock()
	out := inboxDTO{
		HasRepo:  rp != nil,
		Bare:     rp == nil || rp.Bare,
		Sections: []inboxSectionDTO{},
		Commits:  []commitDTO{},
	}
	data := app.FetchInbox(rp)
	if data.Err != nil {
		out.Error = data.Err.Error()
	} else {
		for _, sec := range app.InboxSections(data.Inbox) {
			items := make([]inboxItemDTO, 0, len(sec.Items))
			for _, it := range sec.Items {
				dto := inboxItemDTO{
					Repo:      it.Repo,
					Number:    it.Number,
					Title:     it.Title,
					Author:    it.Author,
					IsBot:     it.IsBot,
					Created:   it.Created.Format(time.RFC3339),
					Additions: it.Additions,
					Deletions: it.Deletions,
					Status:    it.StatusLabel(),
				}
				if p, ok := data.Progress[it.Number]; ok && p.Total > 0 {
					dto.Progress = &progressDTO{Done: p.Done, Total: p.Total}
				}
				items = append(items, dto)
			}
			out.Sections = append(out.Sections, inboxSectionDTO{
				Title:     sec.Title,
				Highlight: sec.Highlight,
				Items:     items,
			})
		}
	}
	if !out.Bare {
		if commits, err := rp.RecentCommits(20); err == nil {
			for _, c := range commits {
				out.Commits = append(out.Commits, commitDTO{
					SHA:      c.SHA,
					ShortSHA: c.ShortSHA,
					Subject:  c.Subject,
					Author:   c.Author,
					Date:     c.Date.Format(time.RFC3339),
					Merge:    c.Merge,
				})
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleOpen(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target string `json:"target"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	target := strings.TrimSpace(body.Target)
	if target == "" {
		writeErr(w, http.StatusBadRequest, "missing PR URL, owner/repo#N, number, or commit")
		return
	}
	if err := s.openTarget(target); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.snapshotState())
}

func (s *Server) handleShowInbox(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.overviewRun++
	if s.overviewCancel != nil {
		s.overviewCancel()
		s.overviewCancel = nil
	}
	s.gen++
	s.screen = screenInbox
	if s.everywhere {
		s.repo = nil
	}
	s.pr = github.PR{}
	s.wt = repo.Worktree{}
	s.review = nil
	s.parsing = false
	s.overviewStatus = ""
	s.overviewAsk = false
	s.overviewReady = false
	s.overviewNotice = ""
	s.reviewed, s.changed = app.Marks{}, nil
	s.reviewedPath = ""
	s.draft, s.draftDisk = app.Draft{}, app.Draft{}
	s.draftPath = ""
	s.threads = nil
	s.gs = github.Status{}
	s.wtMaking, s.wtErr = "", ""
	s.errText = ""
	s.bumpLocked()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, s.snapshotState())
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	screen, rp, pr, wt, gen := s.screen, s.repo, s.pr, s.wt, s.gen
	s.mu.RUnlock()
	if screen != screenPR || rp == nil || app.IsCommit(pr) {
		writeJSON(w, http.StatusOK, s.snapshotState())
		return
	}
	nextPR, nextWT, err := app.RefreshPR(rp, pr, wt)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	s.mu.Lock()
	headMoved, nextGen, stale := s.applyRefreshLocked(gen, rp, nextPR, nextWT)
	rev, parsing := s.review, s.parsing
	s.mu.Unlock()
	if stale {
		writeJSON(w, http.StatusOK, s.snapshotState())
		return
	}
	if !headMoved {
		s.addWorktree(gen, rp, nextPR)
		s.goBG(func() { s.fetchThreadsAsync(gen, rp.Owner, rp.Name, nextPR.Number) })
		s.goBG(func() { s.fetchStatus(gen, rp.Owner, rp.Name, nextPR.Number) })
		if !parsing {
			// The TUI may have written the Overview since load; this only reads the cache.
			s.startOverviewAsync(gen, rev, nextPR, nextWT, rp.Owner, rp.Name, false)
		}
		writeJSON(w, http.StatusOK, s.snapshotState())
		return
	}

	s.addWorktree(nextGen, rp, nextPR)
	s.goBG(func() { s.fetchThreadsAsync(nextGen, rp.Owner, rp.Name, nextPR.Number) })
	s.goBG(func() { s.fetchStatus(nextGen, rp.Owner, rp.Name, nextPR.Number) })
	s.loadReviewFor(nextGen, rp, nextPR, nextWT)
	writeJSON(w, http.StatusOK, s.snapshotState())
}

// handleStatus asks GitHub again: the page calls it when the Reviewer is
// about to approve.
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	screen, rp, pr, gen := s.screen, s.repo, s.pr, s.gen
	s.mu.RUnlock()
	if screen == screenPR && rp != nil && !app.IsCommit(pr) {
		s.fetchStatus(gen, rp.Owner, rp.Name, pr.Number)
	}
	writeJSON(w, http.StatusOK, s.snapshotState())
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	if s.opts.NoLLM {
		writeErr(w, http.StatusBadRequest, "Overview is disabled (--no-llm)")
		return
	}
	s.mu.RLock()
	screen, gen, rev, pr, wt, rp, parsing, wtErr := s.screen, s.gen, s.review, s.pr, s.wt, s.repo, s.parsing, s.wtErr
	s.mu.RUnlock()
	if screen != screenPR || rp == nil || rev == nil || parsing || len(rev.Themes) == 0 {
		writeErr(w, http.StatusConflict, "PR analysis is not ready yet")
		return
	}
	if wt.Path == "" && agent.Provider(s.modelSpec()).Repo {
		msg := "the PR's worktree is not ready yet"
		if wtErr != "" {
			msg = "r3 could not make the PR's worktree: " + wtErr
		}
		writeErr(w, http.StatusConflict, msg)
		return
	}
	if _, err := s.startOverviewAsync(gen, rev, pr, wt, rp.Owner, rp.Name, true); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, s.snapshotState())
}

func (s *Server) handleReviewed(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ChangeID string `json:"change_id"`
		Reviewed bool   `json:"reviewed"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	s.mu.Lock()
	if s.screen != screenPR || s.review == nil {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "no active PR")
		return
	}
	if s.parsing {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "waiting for symbol analysis before Reviewed marks apply")
		return
	}
	c := s.review.Changes[body.ChangeID]
	if c == nil {
		s.mu.Unlock()
		writeErr(w, http.StatusNotFound, "change not found")
		return
	}
	if body.Reviewed {
		s.reviewed[c.ID] = app.MarkOf(c)
	} else {
		delete(s.reviewed, c.ID)
	}
	saveErr := s.syncMarksLocked()
	s.bumpLocked()
	s.mu.Unlock()
	if saveErr != nil {
		writeErr(w, http.StatusInternalServerError, saveErr.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.snapshotState())
}

// isSHA reports whether s is a full commit id, or "".
func isSHA(s string) bool {
	_, err := hex.DecodeString(s)
	return err == nil && (s == "" || len(s) == 40 || len(s) == 64)
}

func writeDraftJSON(w http.ResponseWriter, d app.Draft) {
	if d.Comments == nil {
		d.Comments = []app.DraftComment{}
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleGetDraft(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.reloadDraftLocked()
	d := s.draft
	s.mu.Unlock()
	writeDraftJSON(w, d)
}

// findDraftLocked is the Draft Comment the browser shows at i as the text was
// on at's lines, or -1 when it is gone, or on other lines and not the only one
// with that text: another r3 can have changed the list since.
func (s *Server) findDraftLocked(i int, at app.DraftComment, was *string) int {
	cs := s.draft.Comments
	if was == nil {
		if i < len(cs) {
			return i
		}
		return -1
	}
	reads := func(c app.DraftComment) bool { return c.Path == at.Path && c.Body == *was }
	is := func(c app.DraftComment) bool {
		return reads(c) && c.Side == at.Side && c.Start == at.Start && c.Line == at.Line
	}
	if i < len(cs) && is(cs[i]) {
		return i
	}
	if i := slices.IndexFunc(cs, is); i >= 0 {
		return i
	}
	first := slices.IndexFunc(cs, reads)
	if first >= 0 && slices.ContainsFunc(cs[first+1:], reads) {
		return -1
	}
	return first
}

func (s *Server) handleSaveDraftComment(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Index      *int    `json:"index"`
		Path       string  `json:"path"`
		Side       string  `json:"side"`
		Start      int     `json:"start"`
		Line       int     `json:"line"`
		Body       string  `json:"body"`
		Suggestion *string `json:"suggestion,omitempty"`
		Was        *string `json:"was"`  // the text of the comment at Index, before the edit
		Head       string  `json:"head"` // the version of the PR its lines are of; "" is the one on show
		Base       string  `json:"base"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if !isSHA(body.Head) || !isSHA(body.Base) { // git gets them as arguments
		writeErr(w, http.StatusBadRequest, "invalid commit")
		return
	}
	if body.Path == "" || (body.Side != "LEFT" && body.Side != "RIGHT") || body.Line <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid draft comment target")
		return
	}
	if body.Start == body.Line {
		body.Start = 0
	}
	if body.Start < 0 || (body.Start > 0 && body.Start > body.Line) {
		writeErr(w, http.StatusBadRequest, "invalid draft comment line range")
		return
	}
	if strings.TrimSpace(body.Body) == "" && body.Suggestion == nil {
		writeErr(w, http.StatusBadRequest, "comment body cannot be empty")
		return
	}
	if body.Suggestion != nil && body.Side != "RIGHT" {
		writeErr(w, http.StatusBadRequest, "suggestions only apply to added or context (RIGHT) lines")
		return
	}
	dc := app.DraftComment{
		Path:       body.Path,
		Side:       body.Side,
		Start:      body.Start,
		Line:       body.Line,
		Body:       body.Body,
		Suggestion: body.Suggestion,
		Head:       body.Head,
		Base:       body.Base,
	}
	s.mu.Lock()
	if s.submitting {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "Review submission is in progress")
		return
	}
	if s.screen != screenPR || app.IsCommit(s.pr) {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "Draft Comments apply to pull requests only")
		return
	}
	s.reloadDraftLocked()
	cs := slices.Clone(s.draft.Comments) // disk and a Review on its way share the old ones
	i := -1
	if body.Index != nil && *body.Index >= 0 {
		i = s.findDraftLocked(*body.Index, dc, body.Was)
	}
	switch {
	case i >= 0:
		cs[i].Body, cs[i].Suggestion = dc.Body, dc.Suggestion // it stays where it is
	case body.Index != nil && *body.Index >= 0 && body.Was == nil:
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "draft comment index out of range")
		return
	case body.Was != nil && slices.ContainsFunc(cs, func(c app.DraftComment) bool { return c.Path == dc.Path && c.Body == *body.Was }):
		s.mu.Unlock() // which of those that read alike is it?
		writeErr(w, http.StatusConflict, "Another r3 changed this pending Review: read it, then try again.")
		return
	default: // new, or edited here while another r3 deleted it
		cs = append(cs, dc)
	}
	s.draft.Comments = cs
	_, saveErr := s.syncDraftLocked()
	d := s.draft
	s.bumpLocked()
	s.mu.Unlock()
	if saveErr != nil {
		writeErr(w, http.StatusInternalServerError, saveErr.Error())
		return
	}
	writeDraftJSON(w, d)
}

func (s *Server) handleDeleteDraftComment(w http.ResponseWriter, r *http.Request) {
	idx, err := strconv.Atoi(r.URL.Query().Get("index"))
	if err != nil || idx < 0 {
		writeErr(w, http.StatusBadRequest, "invalid draft comment index")
		return
	}
	s.mu.Lock()
	if s.submitting {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "Review submission is in progress")
		return
	}
	if s.screen != screenPR || app.IsCommit(s.pr) {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "Draft Comments apply to pull requests only")
		return
	}
	s.reloadDraftLocked()
	var was *string
	q := r.URL.Query()
	if q.Has("was") {
		text := q.Get("was")
		was = &text
	}
	at := app.DraftComment{Path: q.Get("path"), Side: q.Get("side")}
	at.Start, _ = strconv.Atoi(q.Get("start"))
	at.Line, _ = strconv.Atoi(q.Get("line"))
	if i := s.findDraftLocked(idx, at, was); i >= 0 {
		if r.URL.Query().Get("to") == "summary" {
			s.draft = s.draft.ToSummary(i)
		} else {
			s.draft.Comments = slices.Delete(slices.Clone(s.draft.Comments), i, i+1)
		}
	} else if was != nil && slices.ContainsFunc(s.draft.Comments, func(c app.DraftComment) bool { return c.Path == at.Path && c.Body == *was }) {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "Another r3 changed this pending Review: read it, then try again.")
		return
	} else if was == nil { // else another r3 deleted it first
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "draft comment index out of range")
		return
	}
	_, saveErr := s.syncDraftLocked()
	d := s.draft
	s.bumpLocked()
	s.mu.Unlock()
	if saveErr != nil {
		writeErr(w, http.StatusInternalServerError, saveErr.Error())
		return
	}
	writeDraftJSON(w, d)
}

func (s *Server) handleSaveDraftSummary(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Summary string `json:"summary"`
		Was     string `json:"was"` // what the box held when it last agreed with r3
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	s.mu.Lock()
	if s.submitting {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "Review submission is in progress")
		return
	}
	if s.screen != screenPR || app.IsCommit(s.pr) {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "Draft summary applies to pull requests only")
		return
	}
	s.reloadDraftLocked()
	s.draft.Summary = app.MergeText(body.Was, body.Summary, s.draft.Summary)
	_, saveErr := s.syncDraftLocked()
	d := s.draft
	s.bumpLocked()
	s.mu.Unlock()
	if saveErr != nil {
		writeErr(w, http.StatusInternalServerError, saveErr.Error())
		return
	}
	writeDraftJSON(w, d)
}

func (s *Server) handleSubmitReview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		HeadSHA string `json:"head_sha"`
		Event   string `json:"event"`
		Summary string `json:"summary"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	event := strings.ToUpper(strings.TrimSpace(body.Event))
	if event != "APPROVE" && event != "REQUEST_CHANGES" && event != "COMMENT" {
		writeErr(w, http.StatusBadRequest, "event must be APPROVE, REQUEST_CHANGES, or COMMENT")
		return
	}
	summary := strings.TrimSpace(body.Summary)
	if summary == "" && event != "APPROVE" {
		writeErr(w, http.StatusBadRequest, "GitHub requires a summary to request changes or comment")
		return
	}
	s.submitReview(w, body.HeadSHA, event, summary, true)
}

func (s *Server) handleApprove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		HeadSHA string `json:"head_sha"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	s.submitReview(w, body.HeadSHA, "APPROVE", "", false)
}

func (s *Server) submitReview(w http.ResponseWriter, reqHeadSHA, event, summary string, useExplicitSummary bool) {
	s.mu.Lock()
	if s.submitting {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "Review submission is in progress")
		return
	}
	screen, gen, rp, pr := s.screen, s.gen, s.repo, s.pr
	if screen != screenPR || rp == nil || app.IsCommit(pr) {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "no active pull request to review")
		return
	}
	if event == "APPROVE" && pr.ViewerDidAuthor {
		s.mu.Unlock()
		writeErr(w, http.StatusBadRequest, "GitHub does not let the author approve their own PR")
		return
	}
	curHead := s.headSHALocked()
	if reqHeadSHA == "" || reqHeadSHA != curHead {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "PR head changed. Click Refresh in the top bar before you submit your Review.")
		return
	}
	// Another r3 may have posted some of these, or written others.
	switch changed, err := s.syncDraftLocked(); {
	case err != nil:
		s.mu.Unlock()
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	case changed:
		s.bumpLocked()
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "Another r3 changed this pending Review: read it, then submit it again.")
		return
	}
	d := s.draft
	if held := strings.TrimSpace(d.Summary); useExplicitSummary && held != "" && held != summary {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "The summary changed since you last saw it: read it, then submit again.")
		return
	}
	if !useExplicitSummary && strings.TrimSpace(d.Summary) != "" {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "This Review has a summary: read it in the Review drawer, then submit it there.")
		return
	}
	if err := d.Ready(curHead); err != nil {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, "Not submitted: "+err.Error())
		return
	}
	s.submitting = true
	s.mu.Unlock()

	pr.HeadSHA = curHead
	var sameGen bool
	var note string
	err := func() (err error) {
		defer func() {
			s.mu.Lock()
			s.submitting = false
			s.mu.Unlock()
		}()
		if note, err = app.Submit(rp, pr, event, summary, d, nil); err != nil {
			return err
		}
		s.mu.Lock()
		if s.gen == gen {
			s.draft = s.draft.Without(d)
			_, _ = s.syncDraftLocked()
			s.bumpLocked()
			sameGen = true
		}
		s.mu.Unlock()
		return nil
	}()
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if sameGen {
		s.goBG(func() { s.fetchThreadsAsync(gen, rp.Owner, rp.Name, pr.Number) })
		s.goBG(func() { s.fetchStatus(gen, rp.Owner, rp.Name, pr.Number) })
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "note": note, "state": s.snapshotState()})
}

func (s *Server) validateThread(w http.ResponseWriter, threadID string) bool {
	s.mu.RLock()
	screen, rp, pr, threads := s.screen, s.repo, s.pr, s.threads
	s.mu.RUnlock()
	if screen != screenPR || rp == nil || app.IsCommit(pr) {
		writeErr(w, http.StatusBadRequest, "no active pull request")
		return false
	}
	for _, t := range threads {
		if t.ID == threadID {
			return true
		}
	}
	writeErr(w, http.StatusNotFound, "thread not found in active pull request")
	return false
}

func (s *Server) handleThreadReply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ThreadID string `json:"thread_id"`
		Body     string `json:"body"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.ThreadID == "" || strings.TrimSpace(body.Body) == "" {
		writeErr(w, http.StatusBadRequest, "thread_id and body are required")
		return
	}
	if !s.validateThread(w, body.ThreadID) {
		return
	}
	if err := github.ReplyToThread(body.ThreadID, body.Body); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	s.refreshThreadsSync(w)
}

func (s *Server) handleThreadResolve(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ThreadID string `json:"thread_id"`
		Resolved bool   `json:"resolved"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if body.ThreadID == "" {
		writeErr(w, http.StatusBadRequest, "thread_id is required")
		return
	}
	if !s.validateThread(w, body.ThreadID) {
		return
	}
	if err := github.SetResolved(body.ThreadID, body.Resolved); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	s.refreshThreadsSync(w)
}

func (s *Server) refreshThreadsSync(w http.ResponseWriter) {
	s.mu.RLock()
	screen, gen, rp, pr := s.screen, s.gen, s.repo, s.pr
	s.mu.RUnlock()
	if screen == screenPR && rp != nil && !app.IsCommit(pr) {
		if ts, err := github.FetchThreads(rp.Owner, rp.Name, pr.Number); err == nil {
			s.mu.Lock()
			if s.gen == gen {
				s.threads = ts
				s.bumpLocked()
			}
			s.mu.Unlock()
		}
	}
	writeJSON(w, http.StatusOK, s.snapshotState())
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch := make(chan uint64, 8)
	s.mu.Lock()
	select {
	case <-s.done:
		s.mu.Unlock()
		return
	default:
	}
	s.subs[ch] = struct{}{}
	initial := s.version
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if _, exists := s.subs[ch]; exists {
			delete(s.subs, ch)
			close(ch)
		}
		s.mu.Unlock()
	}()

	fmt.Fprintf(w, "event: update\ndata: {\"version\":%d}\n\n", initial)
	flusher.Flush()

	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.done:
			return
		case v, open := <-ch:
			if !open {
				return
			}
			fmt.Fprintf(w, "event: update\ndata: {\"version\":%d}\n\n", v)
			flusher.Flush()
		case <-ticker.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, "empty request body")
			return false
		}
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeErr(w, http.StatusRequestEntityTooLarge, "request body too large")
			return false
		}
		writeErr(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
