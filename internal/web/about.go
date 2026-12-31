package web

import (
	"net/http"
	"strings"
	"time"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
)

// aboutDTO is what About shows: the PR's description, its conversation and
// the threads the diff has no place for.
type aboutDTO struct {
	Description string           `json:"description"`
	Remarks     []remarkDTO      `json:"remarks"`
	Omitted     int              `json:"omitted"`
	Threads     []aboutThreadDTO `json:"threads"`
	// Error says why the conversation is missing; the rest is still there.
	Error string `json:"error,omitempty"`
}

type remarkDTO struct {
	Author  string    `json:"author"`
	Verdict string    `json:"verdict"`
	Body    string    `json:"body"`
	At      time.Time `json:"at"`
}

type aboutThreadDTO struct {
	Path string `json:"path"`
	threadDTO
}

func (s *Server) handleAbout(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	screen, rp, pr, rev, threads := s.screen, s.repo, s.pr, s.review, s.threads
	s.mu.RUnlock()
	if screen != screenPR || rp == nil {
		writeErr(w, http.StatusBadRequest, "no PR is open")
		return
	}
	shown := func(body string) string {
		return strings.TrimSpace(app.WithoutHTMLComments(strings.ReplaceAll(body, "\r", "")))
	}
	out := aboutDTO{Description: shown(pr.Body), Remarks: []remarkDTO{}, Threads: []aboutThreadDTO{}}
	if !app.IsCommit(pr) {
		c, err := github.FetchConversation(rp.Owner, rp.Name, pr.Number)
		if err != nil {
			out.Error = err.Error()
		}
		out.Omitted = c.Omitted
		for _, m := range c.Remarks {
			out.Remarks = append(out.Remarks, remarkDTO{m.Author, app.VerdictLabel(m.Verdict), shown(m.Body), m.At})
		}
		for _, t := range app.UnplacedThreads(rev, threads) {
			out.Threads = append(out.Threads, aboutThreadDTO{t.Path, toThreadDTO(&t, -1)})
		}
	}
	writeJSON(w, http.StatusOK, out)
}
