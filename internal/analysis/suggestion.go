package analysis

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/bluekeyes/go-gitdiff/gitdiff"
)

// Suggestion is an Edit as a GitHub suggestion: Text replaces head lines
// Start..Line of Path (Start is 0 for one line) on the RIGHT side.
type Suggestion struct {
	Path        string
	Start, Line int
	Text        string
}

// SuggestionFor turns an Edit's diff into the Suggestion that delivers it,
// or says why it cannot be one. The rule is the spec's Suggestion
// eligibility: one file, its changed lines contiguous, and the whole replaced
// range inside a single hunk of the PR diff on the RIGHT side. Spike 03
// (docs/research/2026-12-13-suggestion-placement-spike.md) found the API
// laxer (ranges across hunks, LEFT); r3 stays stricter until applying those
// is verified.
//
// The Edit's lines must also read as the PR head does there: an Edit made on
// top of another accepted Edit numbers its lines by a file GitHub never saw.
// ponytail: an Edit on shifted, identical-looking lines (a run of `}`) passes
// this check; tracking each Edit's starting tree would close that gap.
func SuggestionFor(prDiff, editDiff string) (Suggestion, string) {
	files, _, err := gitdiff.Parse(strings.NewReader(editDiff))
	if err != nil {
		return Suggestion{}, "its diff does not parse"
	}
	if len(files) != 1 {
		return Suggestion{}, fmt.Sprintf("it changes %d files", len(files))
	}
	f := files[0]
	switch {
	case f.IsNew:
		return Suggestion{}, "it creates " + f.NewName
	case f.IsDelete:
		return Suggestion{}, "it deletes " + f.OldName
	case f.IsRename || f.IsBinary:
		return Suggestion{}, "it renames or rewrites a whole file"
	case len(f.TextFragments) != 1:
		return Suggestion{}, "its changes are not contiguous"
	}
	frag := f.TextFragments[0]
	ls := rawLines(frag)
	first, last := -1, -1
	for i, l := range ls {
		if l.Kind != ' ' {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return Suggestion{}, "it changes nothing"
	}
	var s Suggestion
	var text strings.Builder
	lo, hi := 0, 0
	for _, l := range ls[first : last+1] {
		switch l.Kind {
		case ' ':
			return Suggestion{}, "its changes are not contiguous"
		case '-':
			lo, hi = cmp.Or(lo, l.Old), l.Old
		case '+':
			text.WriteString(l.Text)
			text.WriteByte('\n')
		}
	}
	s.Text = text.String()
	if lo == 0 { // a pure insertion replaces a neighbour with itself plus the new lines
		switch {
		case first > 0:
			n := ls[first-1]
			lo, hi, s.Text = n.Old, n.Old, n.Text+"\n"+s.Text
		case last+1 < len(ls):
			n := ls[last+1]
			lo, hi, s.Text = n.Old, n.Old, s.Text+n.Text+"\n"
		default:
			return Suggestion{}, "it has no line of " + f.OldName + " to anchor on"
		}
	}
	head, ok := hunkAround(prDiff, f.OldName, lo, hi)
	if !ok {
		where := fmt.Sprintf("line %d", lo)
		if hi != lo {
			where = fmt.Sprintf("lines %d-%d", lo, hi)
		}
		return Suggestion{}, fmt.Sprintf("%s of %s is outside the PR's diff", where, f.OldName)
	}
	for _, l := range ls {
		if t, in := head[l.Old]; l.Kind != '+' && in && t != l.Text {
			return Suggestion{}, "it builds on another accepted Edit to " + f.OldName
		}
	}
	s.Path, s.Line = f.OldName, hi
	if lo != hi {
		s.Start = lo
	}
	return s, ""
}

// hunkAround is the head text, by line number, of the PR diff's hunk of path
// whose RIGHT side holds lines lo..hi.
func hunkAround(prDiff, path string, lo, hi int) (map[int]string, bool) {
	files, _, err := gitdiff.Parse(strings.NewReader(prDiff))
	if err != nil {
		return nil, false
	}
	for _, f := range files {
		if f.NewName != path {
			continue
		}
		for _, frag := range f.TextFragments {
			start := int(frag.NewPosition)
			if lo < start || hi >= start+int(frag.NewLines) {
				continue
			}
			head := make(map[int]string, len(frag.Lines))
			for _, l := range rawLines(frag) {
				if l.Kind != '-' {
					head[l.New] = l.Text
				}
			}
			return head, true
		}
	}
	return nil, false
}
