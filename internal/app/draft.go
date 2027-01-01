package app

import (
	"cmp"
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
//
// The lines are those of the PR at Head and Base, and Text is what they say.
// Reanchor moves them along with the PR. Lost means it could not: the lines
// changed, or left the diff, and the comment cannot go to GitHub like this.
type DraftComment struct {
	Path       string  `json:"path"`
	Side       string  `json:"side"`
	Start      int     `json:"start,omitempty"`
	Line       int     `json:"line"`
	Body       string  `json:"body"`
	Suggestion *string `json:"suggestion,omitempty"`
	Origin     *Origin `json:"origin,omitempty"`

	Head string   `json:"head,omitempty"` // "" from an older r3
	Base string   `json:"base,omitempty"`
	Text []string `json:"text,omitempty"`
	Lost bool     `json:"lost,omitempty"`
	// LostOn is the version it was found Lost on, so as not to look again there.
	LostOn string `json:"lostOn,omitempty"`
	// WrittenIn is the Path it was written on, once a push renamed that file.
	WrittenIn string `json:"writtenIn,omitempty"`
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
	d.Comments = minus(d.Comments, sent.Comments, SameComment)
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
// differs from it, on either side, is a change to keep. Its comments are on the
// lines of wt, the version of the PR on screen (see Reanchor). On an error it
// returns mine, and base stays what it was.
func SyncDraft(r *repo.Repo, wt repo.Worktree, path string, base, mine Draft) (Draft, error) {
	mine, _ = Reanchor(r, wt, mine) // on an error Ready keeps them from GitHub
	if path == "" {
		return mine, nil
	}
	// All three on the same lines, so that comments that read alike stay apart.
	base, _ = Reanchor(r, wt, base)
	d, err := UpdateDraft(path, func(theirs Draft) Draft {
		theirs, _ = Reanchor(r, wt, theirs)
		return Draft{
			Comments:    merge3(base.Comments, mine.Comments, theirs.Comments, SameComment),
			Summary:     MergeText(base.Summary, mine.Summary, theirs.Summary),
			SummaryFrom: merge3(base.SummaryFrom, mine.SummaryFrom, theirs.SummaryFrom, sameOrigin),
		}
	})
	if err != nil {
		return mine, err
	}
	return d, nil
}

// SameComment reports whether a and b are one Draft Comment, perhaps on two
// versions of the PR. An older r3 writes no Text.
func SameComment(a, b DraftComment) bool {
	for _, c := range []*DraftComment{&a, &b} {
		c.Path, c.WrittenIn = cmp.Or(c.WrittenIn, c.Path), ""
		c.Head, c.Base, c.Start, c.Line, c.Lost, c.LostOn = "", "", 0, 0, false, ""
	}
	if a.Text == nil || b.Text == nil {
		a.Text, b.Text = nil, nil
	}
	return reflect.DeepEqual(a, b)
}

func sameOrigin(a, b Origin) bool { return a == b }

// Same reports whether d and o say the same, perhaps on two versions of the PR.
func (d Draft) Same(o Draft) bool {
	return d.Summary == o.Summary && len(d.Comments) == len(o.Comments) && len(minus(d.Comments, o.Comments, SameComment)) == 0
}

// merge3 is mine, less what theirs removed from base, with what theirs added
// to it. An item changed on both sides stays in both versions.
func merge3[T any](base, mine, theirs []T, same func(a, b T) bool) []T {
	removed, added := minus(base, theirs, same), minus(theirs, base, same)
	return append(minus(mine, removed, same), minus(added, minus(mine, base, same), same)...)
}

// minus is a copy of a with one item less for each item of b: the equal one if
// there is one, else one that is the same.
func minus[T any](a, b []T, same func(a, b T) bool) []T {
	a, b = slices.Clone(a), slices.Clone(b)
	for _, is := range []func(a, b T) bool{func(a, b T) bool { return reflect.DeepEqual(a, b) }, same} {
		b = slices.DeleteFunc(b, func(x T) bool {
			i := slices.IndexFunc(a, func(y T) bool { return is(x, y) })
			if i >= 0 {
				a = slices.Delete(a, i, i+1)
			}
			return i >= 0
		})
	}
	return a
}

// MergeText is mine and theirs, two edits of base, in one text. What only one
// side added goes after the other side's text.
func MergeText(base, mine, theirs string) string {
	myMore, iAdded := strings.CutPrefix(mine, base)
	theirMore, theyAdded := strings.CutPrefix(theirs, base)
	switch {
	case theirs == base:
		return mine
	case mine == base || strings.Contains(theirs, mine):
		return theirs
	case theirs != "" && strings.Contains(mine, theirs):
		return mine
	case base != "" && strings.HasSuffix(theirs, base): // added above
		return strings.TrimSuffix(theirs, base) + mine
	case theyAdded:
		return mine + "\n\n" + strings.TrimSpace(theirMore)
	case iAdded: // theirs is "" when what mine added to is gone: sent, or deleted
		return strings.TrimSpace(theirs + "\n\n" + strings.TrimSpace(myMore))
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

// TargetFor builds the comment target for lines lo..hi of c. They must follow
// each other in the file: GitHub refuses a range over two hunks.
func TargetFor(c *analysis.Change, lo, hi int) (DraftComment, bool) {
	if c == nil || lo < 0 || hi < lo || hi >= len(c.Lines) {
		return DraftComment{}, false
	}
	side, end := LineSide(c.Lines[hi])
	if end == 0 {
		return DraftComment{}, false
	}
	d, last := DraftComment{Path: c.File, Side: side, Line: end}, 0
	for _, l := range c.Lines[lo : hi+1] {
		if n := NumOn(l, side); n != 0 {
			if last != 0 && n != last+1 {
				return DraftComment{}, false
			}
			last = n
			if d.Start == 0 && n != end {
				d.Start = n
			}
			d.Text = append(d.Text, l.Text)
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
		} else if l.New != end+1 {
			return DraftComment{}, "", "a range cannot cross a hunk break"
		}
		end = l.New
		code = append(code, l.Text)
	}
	d := DraftComment{Path: c.File, Side: "RIGHT", Line: end, Text: code}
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
	if len(d.Comments) == 0 && strings.TrimSpace(d.Summary) == "" && approvedHere(r, pr) {
		approved = true
	} else if !pr.ViewerDidAuthor {
		if note, err = Submit(r, pr, "APPROVE", d.Summary, d, had); err != nil {
			return false, "", err
		}
		approved = true
	}
	return approved, note, github.MergePR(r.Owner, r.Name, pr.Number, pr.HeadSHA, pr.MergeMethod)
}
