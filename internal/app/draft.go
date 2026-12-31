package app

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
	"github.com/mpangrazzi/r3/internal/store"
)

// DraftComment is an unsent inline comment. Side is LEFT or RIGHT; Start is
// the first line of a range and 0 for a single line. Suggestion, when set,
// replaces the commented lines; "" deletes them. Origin is set when r3
// proposed the comment, and stays when the Reviewer changes it.
type DraftComment struct {
	Path       string  `json:"path"`
	Side       string  `json:"side"`
	Start      int     `json:"start,omitempty"`
	Line       int     `json:"line"`
	Body       string  `json:"body"`
	Suggestion *string `json:"suggestion,omitempty"`
	Origin     *Origin `json:"origin,omitempty"`
}

// Draft is the pending review of one PR. Summary prefills the Review's
// summary: what an Agent Session found off the diff's lines. SummaryFrom is
// what r3 put there: those Findings, and the session's own summary.
type Draft struct {
	Comments    []DraftComment `json:"comments"`
	Summary     string         `json:"summary,omitempty"`
	SummaryFrom []Origin       `json:"summaryFrom,omitempty"`
}

// Add appends what an Agent Session drafted.
func (d *Draft) Add(s Sent) {
	d.Comments = append(d.Comments, s.Comments...)
	if s.Summary != "" {
		d.Summary = strings.TrimSpace(d.Summary + "\n\n" + s.Summary)
		d.SummaryFrom = append(d.SummaryFrom, s.SummaryFrom...)
	}
}

// Without is d less what sent took to GitHub: what the Reviewer or an Agent
// Session wrote after it left stays.
func (d Draft) Without(sent Draft) Draft {
	d.Comments = slices.DeleteFunc(slices.Clone(d.Comments), func(c DraftComment) bool {
		return slices.ContainsFunc(sent.Comments, func(s DraftComment) bool { return reflect.DeepEqual(s, c) })
	})
	if rest, ok := strings.CutPrefix(d.Summary, sent.Summary); ok {
		d.Summary = strings.TrimSpace(rest)
	}
	d.SummaryFrom = slices.DeleteFunc(slices.Clone(d.SummaryFrom), func(o Origin) bool { return slices.Contains(sent.SummaryFrom, o) })
	return d
}

// DraftPath is where a PR's Draft lives in the State root.
func DraftPath(owner, name string, n int) (string, error) {
	return store.State("drafts", owner, name, fmt.Sprintf("%d.json", n))
}

func LoadDraft(path string) (Draft, error) {
	var d Draft
	if err := store.ReadJSON(path, &d); err != nil && !errors.Is(err, os.ErrNotExist) {
		return d, fmt.Errorf("reading the pending Review in %s: %w", path, err)
	}
	return d, nil
}

// UpdateDraft changes the Draft at path with f and returns it. It holds a lock,
// so that another r3 on the same PR loses nothing, and leaves a file it cannot
// read alone.
func UpdateDraft(path string, f func(Draft) Draft) (Draft, error) {
	unlock, err := store.Lock(path)
	if err != nil {
		return Draft{}, err
	}
	defer unlock()
	was, err := LoadDraft(path)
	if err != nil {
		return Draft{}, err
	}
	d := f(was)
	if reflect.DeepEqual(d, was) {
		return d, nil
	}
	return d, SaveDraft(path, d)
}

// SyncDraft brings mine and the file at path together, and returns what both
// now hold. base is what this process last knew the file to hold: whatever
// differs from it, on either side, is a change to keep. With no path, or on an
// error, it returns mine, and base stays what it was.
func SyncDraft(path string, base, mine Draft) (Draft, error) {
	if path == "" {
		return mine, nil
	}
	d, err := UpdateDraft(path, func(theirs Draft) Draft {
		return Draft{
			Comments:    merge3(base.Comments, mine.Comments, theirs.Comments),
			Summary:     mergeText(base.Summary, mine.Summary, theirs.Summary),
			SummaryFrom: merge3(base.SummaryFrom, mine.SummaryFrom, theirs.SummaryFrom),
		}
	})
	if err != nil {
		return mine, err
	}
	return d, nil
}

// merge3 is mine, less what theirs removed from base, with what theirs added
// to it. An item changed on both sides stays in both versions.
func merge3[T any](base, mine, theirs []T) []T {
	return append(minus(mine, minus(base, theirs)), minus(minus(theirs, base), minus(mine, base))...)
}

// minus is a copy of a with one item less for each item of b.
func minus[T any](a, b []T) []T {
	a = slices.Clone(a)
	for _, x := range b {
		if i := slices.IndexFunc(a, func(y T) bool { return reflect.DeepEqual(x, y) }); i >= 0 {
			a = slices.Delete(a, i, i+1)
		}
	}
	return a
}

func mergeText(base, mine, theirs string) string {
	more, added := strings.CutPrefix(mine, base)
	switch {
	case theirs == base:
		return mine
	case mine == base || strings.Contains(theirs, mine):
		return theirs
	case added && theirs == "": // what mine added to is gone: sent, or deleted
		return strings.TrimSpace(more)
	case strings.Contains(mine, theirs):
		return mine
	}
	return mine + "\n\n" + theirs
}

// SaveDraft writes d; an empty Draft removes the file.
func SaveDraft(path string, d Draft) error {
	if len(d.Comments) == 0 && d.Summary == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return store.WriteJSON(path, d)
}

// LineSide is the side a diff line is on and its number there.
func LineSide(l analysis.Line) (string, int) {
	if l.Kind == '-' {
		return "LEFT", l.Old
	}
	return "RIGHT", l.New
}

// NumOn returns the line number of l on side ("LEFT" or "RIGHT").
func NumOn(l analysis.Line, side string) int {
	if side == "LEFT" {
		return l.Old
	}
	return l.New
}

// TargetFor builds the comment target for lines lo..hi of c.
func TargetFor(c *analysis.Change, lo, hi int) (DraftComment, bool) {
	if c == nil || lo < 0 || hi < lo || hi >= len(c.Lines) {
		return DraftComment{}, false
	}
	side, end := LineSide(c.Lines[hi])
	if end == 0 {
		return DraftComment{}, false
	}
	d := DraftComment{Path: c.File, Side: side, Line: end}
	for _, l := range c.Lines[lo:hi] {
		if n := NumOn(l, side); n != 0 {
			if n != end {
				d.Start = n
			}
			break
		}
	}
	return d, true
}

// SuggestionTarget builds a DraftComment anchor and extracts the original code
// for lines lo..hi of c. GitHub suggestions only apply to RIGHT-side lines
// (added or context); selecting a deleted line returns an explanatory error.
func SuggestionTarget(c *analysis.Change, lo, hi int) (DraftComment, string, string) {
	if c == nil || lo < 0 || hi < lo || hi >= len(c.Lines) {
		return DraftComment{}, "", "no line to suggest a change on here"
	}
	code := make([]string, 0, hi-lo+1)
	var start, end int
	for i := lo; i <= hi; i++ {
		l := c.Lines[i]
		if l.Kind == '-' || l.New == 0 {
			return DraftComment{}, "", "suggestions only apply to added or context (RIGHT) lines"
		}
		if start == 0 {
			start = l.New
		}
		end = l.New
		code = append(code, l.Text)
	}
	d := DraftComment{Path: c.File, Side: "RIGHT", Line: end}
	if start != end {
		d.Start = start
	}
	return d, strings.Join(code, "\n"), ""
}

// ToReview converts a Draft into GitHub ReviewComments.
func (d Draft) ToReview() []github.ReviewComment {
	cs := make([]github.ReviewComment, 0, len(d.Comments))
	for _, c := range d.Comments {
		r := github.ReviewComment{Path: c.Path, Body: c.Body + SuggestionBlock(c), Line: c.Line, Side: c.Side}
		if c.Start != 0 {
			r.StartLine, r.StartSide = c.Start, c.Side
		}
		cs = append(cs, r)
	}
	return cs
}

// SuggestionBlock is the fenced block GitHub turns into a suggestion, after
// the comment's text, or "" for a plain comment.
func SuggestionBlock(c DraftComment) string {
	if c.Suggestion == nil {
		return ""
	}
	body := *c.Suggestion
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	fence := "```"
	for strings.Contains(body, fence) {
		fence += "`"
	}
	if strings.TrimSpace(c.Body) == "" {
		return fence + "suggestion\n" + body + fence
	}
	return "\n\n" + fence + "suggestion\n" + body + fence
}

// Merge approves pr with d, unless the Reviewer wrote it, then merges it by
// the Reviewer's default method, only if its head is still the one they saw.
// approved says d reached GitHub, even when the merge then failed; note and
// had are as in Submit.
func Merge(r *repo.Repo, pr github.PR, d Draft, had []FindingOutcome) (approved bool, note string, err error) {
	if !pr.ViewerDidAuthor {
		if note, err = Submit(r, pr, "APPROVE", d.Summary, d, had); err != nil {
			return false, "", err
		}
		approved = true
	}
	return approved, note, github.MergePR(r.Owner, r.Name, pr.Number, pr.HeadSHA, pr.MergeMethod)
}
