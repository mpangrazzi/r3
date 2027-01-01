package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
	"github.com/mpangrazzi/r3/internal/store"
)

// Origin is where a Draft Comment r3 proposed came from: the Finding, its
// text as r3 proposed it, and the Preset when an Agent Session found it.
type Origin struct {
	agent.Finding
	Preset string `json:"preset,omitempty"`
}

// editInsight marks the Origin of an Edit no Finding led to: the agent wrote
// its text, though r3 has no Finding to account for.
const editInsight = "Edit"

// EditOrigin is the Origin of the Suggestion c, made by an Edit the Reviewer
// asked for directly.
func EditOrigin(c DraftComment) *Origin {
	return &Origin{Finding: agent.Finding{Insight: editInsight, File: c.Path, Line: c.Line, Text: c.Body}}
}

// What became of a Finding.
const (
	Unseen    = "not looked at"    // the Reviewer never selected, opened or decided on it
	Skipped   = "skipped"          // looked at, and neither marked nor sent
	Marked    = "marked, not sent" // chosen for a comment or a fix that is not made or sent on yet
	Commented = "commented"
	Edited    = "edited" // sent with a changed text
	Fixed     = "fixed"  // the Reviewer had it fixed, by an Edit or by its Agent Session
)

// outcomeRank orders what can become of a Finding: a later one replaces an
// earlier one.
var outcomeRank = []string{Unseen, Skipped, Marked, Commented, Edited, Fixed}

// FindingOutcome is a Finding the Reviewer had, and what became of it.
type FindingOutcome struct {
	Origin
	Did string `json:"did"`
}

// ReviewRecord is one Review r3 submitted: the comments sent, with the Origin
// of those r3 proposed, and what became of each Finding the Reviewer had. A
// Finding is in a later record of the PR only when more became of it since.
type ReviewRecord struct {
	Time        time.Time        `json:"time"`
	ReviewID    int              `json:"reviewId"` // GitHub's
	HeadSHA     string           `json:"headSha"`
	Verdict     string           `json:"verdict"`
	Comments    []DraftComment   `json:"comments,omitempty"`
	SummaryFrom []Origin         `json:"summaryFrom,omitempty"` // as in Draft
	Findings    []FindingOutcome `json:"findings,omitempty"`
}

// prRecord is a PR's record file.
type prRecord struct {
	Reviews []ReviewRecord `json:"reviews"`
}

// Submit sends d to GitHub as one Review, with body as its summary, removes
// the PR's draft file so that nothing posts it twice, then records the Review.
// had is what the caller knows of the PR's Findings; Submit adds its Agent
// Sessions'. When err is nil the Review is on GitHub, and note is "" or
// why it could not be recorded, to add to a status line.
func Submit(r *repo.Repo, pr github.PR, event, body string, d Draft, had []FindingOutcome) (note string, err error) {
	if err := d.Ready(pr.HeadSHA); err != nil {
		return "", err
	}
	// Until GitHub answers, another r3 still has the same comments to send.
	if path, err := store.State("submitting", r.Owner, r.Name, strconv.Itoa(pr.Number), "lock"); err == nil {
		unlock, err := store.TryLock(path)
		if errors.Is(err, store.ErrLocked) {
			return "", errors.New("another r3 is submitting a Review of this PR: wait for it, then look at what is left to send")
		} else if err == nil {
			defer unlock()
		}
	}
	id, err := github.SubmitReview(r.Owner, r.Name, pr.Number, pr.HeadSHA, event, body, d.ToReview())
	if err != nil {
		return "", err
	}
	if path, err := DraftPath(r.Owner, r.Name, pr.Number); err == nil {
		_, _ = UpdateDraft(path, func(now Draft) Draft { return now.Without(d) })
	}
	for _, rv := range CachedReviews(r, pr.Number) {
		had = append(had, rv.outcomes()...)
	}
	rr := ReviewRecord{Time: time.Now().UTC(), ReviewID: id, HeadSHA: pr.HeadSHA, Verdict: event, Comments: slices.Clone(d.Comments)}
	for i := range rr.Comments {
		rr.Comments[i].Text = nil // the Author's code, which nothing reads there
	}
	if body != "" {
		rr.SummaryFrom = d.SummaryFrom
	}
	if err := updateRecord(r, pr.Number, func(p *prRecord) { p.add(rr, body, had) }); err != nil {
		return " · r3 could not record this Review: " + err.Error(), nil
	}
	return "", nil
}

// add appends rr, with what became of the Findings in had.
func (p *prRecord) add(rr ReviewRecord, body string, had []FindingOutcome) {
	var sent []FindingOutcome
	for _, c := range rr.Comments {
		if c.Origin == nil || c.Origin.Insight == editInsight {
			continue
		}
		did := Edited
		switch {
		case c.Suggestion != nil:
			did = Fixed
		case plainText(c.Body) == plainText(c.Origin.Text):
			did = Commented
		}
		sent = append(sent, FindingOutcome{*c.Origin, did})
	}
	for _, o := range rr.SummaryFrom {
		switch {
		case o.File == "" && !slices.ContainsFunc(had, func(f FindingOutcome) bool { return f.Origin == o }): // a session's own summary
		case strings.Contains(plainText(body), plainText(o.Text)):
			sent = append(sent, FindingOutcome{o, Commented})
		case strings.Contains(body, summaryAnchor(o.Finding)):
			sent = append(sent, FindingOutcome{o, Edited})
		}
	}
	for _, o := range mergeOutcomes(had, sent) {
		if p.news(o) || slices.ContainsFunc(sent, func(s FindingOutcome) bool { return s.Origin == o.Origin }) {
			rr.Findings = append(rr.Findings, o)
		}
	}
	p.Reviews = append(p.Reviews, rr)
}

// news reports whether no Review of p says as much of o's Finding already.
func (p *prRecord) news(o FindingOutcome) bool {
	for _, rr := range p.Reviews {
		for _, f := range rr.Findings {
			if f.Origin == o.Origin && slices.Index(outcomeRank, f.Did) >= slices.Index(outcomeRank, o.Did) {
				return false
			}
		}
	}
	return true
}

// mergeOutcomes is a and b with each Finding once, as what most became of it.
func mergeOutcomes(a, b []FindingOutcome) []FindingOutcome {
	var out []FindingOutcome
	for _, o := range slices.Concat(a, b) {
		i := slices.IndexFunc(out, func(f FindingOutcome) bool { return f.Origin == o.Origin })
		switch {
		case i < 0:
			out = append(out, o)
		case slices.Index(outcomeRank, o.Did) > slices.Index(outcomeRank, out[i].Did):
			out[i] = o
		}
	}
	return out
}

// ReviewRecords are the Reviews r3 submitted, in every repository: GitHub's
// Review ids are unique, and a repository may have had another name. It fails
// when any record cannot be read: without it, comments that began in r3 would
// pass for the Reviewer's own.
func ReviewRecords() ([]ReviewRecord, error) {
	dir, err := store.State("record")
	if err != nil {
		return nil, err
	}
	var out []ReviewRecord
	err = filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			if path == dir && errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if e.IsDir() || filepath.Ext(path) != ".json" { // else a write in progress
			return nil
		}
		var p prRecord
		if err := store.ReadJSON(path, &p); err != nil {
			return fmt.Errorf("reading the record %s: %w", path, err)
		}
		out = append(out, p.Reviews...)
		return nil
	})
	return out, err
}

// BeganInR3 reports whether a comment on GitHub began as text r3 proposed,
// from records (see ReviewRecords). reviewID is the Review it belongs to, path
// its file and body its text, as GitHub returns them. A Review's own summary
// has path "": it counts whenever r3 put something into it, whatever the
// Reviewer then changed.
func BeganInR3(records []ReviewRecord, reviewID int, path, body string) bool {
	for _, rr := range records {
		if rr.ReviewID != reviewID {
			continue
		}
		if path == "" {
			return len(rr.SummaryFrom) > 0
		}
		return slices.ContainsFunc(rr.Comments, func(c DraftComment) bool {
			return c.Origin != nil && c.Path == path && plainText(c.Body+SuggestionBlock(c)) == plainText(body)
		})
	}
	return false
}

// plainText is s without what GitHub may change in a comment: line endings
// and trailing space.
func plainText(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// approvedHere reports whether the Reviewer's last Review from r3 approved pr
// at its head and still stands, so that a merge need not approve it again.
func approvedHere(r *repo.Repo, pr github.PR) bool {
	path, err := store.State("record", r.Owner, r.Name, strconv.Itoa(pr.Number)+".json")
	var p prRecord
	if err != nil || store.ReadJSON(path, &p) != nil || len(p.Reviews) == 0 {
		return false
	}
	last := p.Reviews[len(p.Reviews)-1]
	if last.Verdict != "APPROVE" || last.HeadSHA != pr.HeadSHA {
		return false
	}
	state, err := github.ReviewState(r.Owner, r.Name, pr.Number, last.ReviewID)
	return err == nil && state == "APPROVED"
}

// updateRecord changes PR n's record file with f, under a lock, so that two r3
// processes do not lose each other's Reviews. It leaves a file it cannot read
// alone.
func updateRecord(r *repo.Repo, n int, f func(*prRecord)) error {
	path, err := store.State("record", r.Owner, r.Name, strconv.Itoa(n)+".json")
	if err != nil {
		return err
	}
	unlock, err := store.Lock(path)
	if err != nil {
		return err
	}
	defer unlock()
	var p prRecord
	if err := store.ReadJSON(path, &p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f(&p)
	return store.WriteJSON(path, p)
}
