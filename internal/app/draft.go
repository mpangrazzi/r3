package app

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/store"
)

// DraftComment is an unsent inline comment. Side is LEFT or RIGHT; Start is
// the first line of a range and 0 for a single line. Suggestion, when set,
// replaces the commented lines; "" deletes them.
type DraftComment struct {
	Path       string  `json:"path"`
	Side       string  `json:"side"`
	Start      int     `json:"start,omitempty"`
	Line       int     `json:"line"`
	Body       string  `json:"body"`
	Suggestion *string `json:"suggestion,omitempty"`
}

// Draft is the pending review of one PR. Summary prefills the Review's
// summary: what an Agent Session found off the diff's lines.
type Draft struct {
	Comments []DraftComment `json:"comments"`
	Summary  string         `json:"summary,omitempty"`
}

// Add appends ds and summary, as an Agent Session drafted them.
func (d *Draft) Add(ds []DraftComment, summary string) {
	d.Comments = append(d.Comments, ds...)
	if summary != "" {
		d.Summary = strings.TrimSpace(d.Summary + "\n\n" + summary)
	}
}

// DraftPath is where a PR's Draft lives in the State root.
func DraftPath(owner, name string, n int) (string, error) {
	return store.State("drafts", owner, name, fmt.Sprintf("%d.json", n))
}

func LoadDraft(path string) (Draft, error) {
	var d Draft
	if err := store.ReadJSON(path, &d); !errors.Is(err, os.ErrNotExist) {
		return d, err
	}
	return d, nil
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

// DraftsAt lists the indices into d.Comments anchored to line i of c.
func DraftsAt(d Draft, c *analysis.Change, i int) (idx []int) {
	if c == nil || i < 0 || i >= len(c.Lines) {
		return nil
	}
	for k, dc := range d.Comments {
		if dc.Path == c.File && NumOn(c.Lines[i], dc.Side) == dc.Line {
			idx = append(idx, k)
		}
	}
	return idx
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

// Approve submits d, the pending Review of pr, as an approval: its Draft
// Comments, and its summary as the Review's body.
func Approve(owner, name string, pr github.PR, d Draft) error {
	return github.SubmitReview(owner, name, pr.Number, pr.HeadSHA, "APPROVE", d.Summary, d.ToReview())
}

// Merge approves pr with d, unless the Reviewer wrote it, then merges it by
// the Reviewer's default method, only if its head is still the one they saw.
// approved says d reached GitHub, even when the merge then failed.
func Merge(owner, name string, pr github.PR, d Draft) (approved bool, err error) {
	if !pr.ViewerDidAuthor {
		if err := Approve(owner, name, pr, d); err != nil {
			return false, err
		}
		approved = true
	}
	return approved, github.MergePR(owner, name, pr.Number, pr.HeadSHA, pr.MergeMethod)
}
