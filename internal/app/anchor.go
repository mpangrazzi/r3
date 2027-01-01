package app

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/repo"
)

// Reanchor is d with each comment on the line of wt its code moved to, or Lost.
// One from an older r3, with no Head, is taken to be on wt's lines.
// On an error d is as it was, and Ready refuses what is on another version.
// ponytail: runs git while the UI waits, once per version of the PR, and only with comments
// to move; do it in the background if a huge diff makes that felt.
func Reanchor(r *repo.Repo, wt repo.Worktree, d Draft) (Draft, error) {
	if wt.Head == "" || !slices.ContainsFunc(d.Comments, func(c DraftComment) bool { return !c.on(wt) }) {
		return d, nil
	}
	d = d.WrittenOn(wt)
	diff, err := r.Diff(wt)
	if err != nil {
		return d, err
	}
	files, err := analysis.DiffLines(diff)
	if err != nil {
		return d, err
	}
	blobs, err := r.Blobs()
	if err != nil {
		return d, err
	}
	defer blobs.Close()
	renames := map[string]map[string]string{} // by the commit they start from
	for i, c := range d.Comments {
		if !c.on(wt) {
			was := c.Path
			if _, ok := files[was]; !ok && c.Head != wt.Head {
				if renames[c.Head] == nil { // on an error, none: the comment is lost
					renames[c.Head], _ = r.Renames(c.Head, wt.Head)
				}
				c.Path = cmp.Or(renames[c.Head][was], was)
			}
			d.Comments[i] = reanchor(r, wt, files, blobs, c, was)
		}
	}
	return d, nil
}

// WrittenOn is d with the comments an older r3 wrote, which have no Head, taken
// to be on the lines of wt: on opening a PR, the version it was last seen at.
func (d Draft) WrittenOn(wt repo.Worktree) Draft {
	d.Comments = slices.Clone(d.Comments)
	for i := range d.Comments {
		if c := &d.Comments[i]; c.Head == "" {
			c.Head, c.Base = wt.Head, wt.Base
		}
	}
	return d
}

// on reports whether c needs nothing to be on wt's lines.
func (c DraftComment) on(wt repo.Worktree) bool {
	if c.Lost {
		return c.LostOn == wt.Base+".."+wt.Head
	}
	return c.Head == wt.Head && c.Base == wt.Base && c.Text != nil
}

// reanchor is c on wt's lines, or Lost. Its Path is the file's name in wt, and
// was the name it had.
func reanchor(r *repo.Repo, wt repo.Worktree, files map[string]analysis.FileLines, blobs *repo.Blobs, c DraftComment, was string) DraftComment {
	f := files[c.Path]
	from, to, path, shown := c.Head, wt.Head, c.Path, f.Right
	oldPath := was
	if c.Side == "LEFT" {
		from, to, path, shown = c.Base, wt.Base, f.Old, f.Left
		oldPath = path
	}
	lost := c
	lost.Path = was
	lost.Lost, lost.LostOn = true, wt.Base+".."+wt.Head
	if len(shown) == 0 {
		return lost
	}
	first, n := cmp.Or(c.Start, c.Line), 1
	if c.Start != 0 {
		n = c.Line - c.Start + 1
	}
	text := strings.Split(string(blobs.Get(to, path)), "\n")
	at := func(line int) int { return line }
	if from != to {
		moved, err := r.LineDiff(from, to, oldPath, path)
		if err == nil {
			at, err = analysis.LineMap(moved)
		}
		if err != nil { // the old commit is gone
			line := onlyMatch(text, c.Text)
			if line == 0 || len(c.Text) != n {
				return lost
			}
			at = func(l int) int { return line + l - first }
		}
	}
	to1 := at(first)
	for i := range n {
		if l := at(first + i); l != to1+i || !shown[l] || l > len(text) {
			return lost
		}
	}
	c.Head, c.Base, c.Lost, c.LostOn, c.Line = wt.Head, wt.Base, false, "", to1+n-1
	if c.Start != 0 {
		c.Start = to1
	}
	if c.Path != was {
		c.WrittenIn = cmp.Or(c.WrittenIn, was)
	}
	c.Text = slices.Clone(text[to1-1 : to1-1+n])
	return c
}

// onlyMatch is the line of text where want starts, or 0 when it is there more
// than once or not at all.
func onlyMatch(text, want []string) (line int) {
	if len(want) == 0 {
		return 0
	}
	for i := 0; i+len(want) <= len(text); i++ {
		if slices.Equal(text[i:i+len(want)], want) {
			if line != 0 {
				return 0
			}
			line = i + 1
		}
	}
	return line
}

// Lost counts the comments that lost their line.
func (d Draft) Lost() (n int) {
	for _, c := range d.Comments {
		if c.Lost {
			n++
		}
	}
	return n
}

// Ready is why d cannot go to GitHub as comments on the PR at head, or nil.
func (d Draft) Ready(head string) error {
	n := d.Lost()
	if n == 1 {
		return fmt.Errorf("1 Draft Comment lost its line in a push: move it to the summary, or delete it")
	} else if n > 1 {
		return fmt.Errorf("%d Draft Comments lost their lines in a push: move them to the summary, or delete them", n)
	}
	for _, c := range d.Comments {
		if c.Head != head {
			return fmt.Errorf("the Draft Comment on %s:%d is on another version of the PR than the one shown: refresh it", c.Path, c.Line)
		}
	}
	return nil
}

// ToSummary moves comment i to the end of the Review's summary.
func (d Draft) ToSummary(i int) Draft {
	c := d.Comments[i]
	body := c.Body
	switch { // GitHub applies a suggestion only on a line
	case c.Suggestion != nil && *c.Suggestion == "":
		body = strings.TrimSpace(body + "\n\nI suggest deleting this.")
	case c.Suggestion != nil:
		body = strings.TrimSpace(body + strings.Replace(SuggestionBlock(c), "suggestion\n", "\n", 1))
	}
	s := Sent{Summary: summaryAnchor(agent.Finding{File: c.Path, Line: c.Line}) + body}
	if c.Origin != nil {
		s.SummaryFrom = []Origin{*c.Origin}
	}
	d.Comments = slices.Delete(slices.Clone(d.Comments), i, i+1)
	d.Add(s)
	return d
}
