// Package analysis turns a PR's diff into the deterministic Review model.
// It is pure: no git, no gh, no filesystem.
package analysis

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/bluekeyes/go-gitdiff/gitdiff"
)

// Line is one diff line of a Change.
type Line struct {
	Kind byte // ' ' context, '+' added, '-' deleted
	// Old and New are line numbers in the base and head file; 0 where the
	// line does not exist on that side.
	Old, New int
	Text     string
}

type Change struct {
	// ID is a content hash of the file and the added and deleted lines, so it
	// survives line moves and changes when the content does (ADR 0005).
	ID     string
	Symbol string
	File   string
	Kind   string // added | modified | deleted | renamed
	Noise  string // category (lockfile, generated, …) when the Change is Noise, else ""
	Lines  []Line
}

type Theme struct {
	Title, Why string
	Noise      bool
	ChangeIDs  []string
}

type Review struct {
	Goal    string
	Themes  []Theme
	Changes map[string]*Change
}

// Analyze builds a Review from a git patch. For now each diff hunk is a
// Change and each directory a Theme; a file with no hunks (binary, mode-only,
// pure rename) is one Change with no lines, so that nothing goes unlisted.
func Analyze(diff string, in ...Input) (*Review, error) {
	files, _, err := gitdiff.Parse(strings.NewReader(diff))
	if err != nil {
		return nil, fmt.Errorf("parsing diff: %w", err)
	}
	r := &Review{Changes: map[string]*Change{}}
	byDir := map[string]*Theme{}
	add := func(c *Change) {
		c.ID = uniqueID(r.Changes, c)
		r.Changes[c.ID] = c
		dir := path.Dir(c.File)
		if dir == "." {
			dir = "(root)"
		}
		t := byDir[dir]
		if t == nil {
			t = &Theme{Title: dir}
			byDir[dir] = t
		}
		t.ChangeIDs = append(t.ChangeIDs, c.ID)
	}
	for _, f := range files {
		file, kind := f.NewName, "modified"
		switch {
		case f.IsNew:
			kind = "added"
		case f.IsDelete:
			file, kind = f.OldName, "deleted"
		case f.IsRename:
			kind = "renamed"
		}
		if len(f.TextFragments) == 0 {
			add(&Change{Symbol: path.Base(file), File: file, Kind: kind})
			continue
		}
		for _, frag := range f.TextFragments {
			start := frag.NewPosition
			if f.IsDelete {
				start = frag.OldPosition
			}
			sym := fmt.Sprintf("%s:%d", path.Base(file), start)
			if frag.Comment != "" {
				sym += " " + frag.Comment
			}
			add(&Change{Symbol: sym, File: file, Kind: kind, Lines: lines(frag)})
		}
	}
	for _, t := range byDir {
		r.Themes = append(r.Themes, *t)
	}
	sort.Slice(r.Themes, func(i, j int) bool { return r.Themes[i].Title < r.Themes[j].Title })
	if len(in) > 0 {
		applyNoise(r, in[0])
	}
	return r, nil
}

func lines(frag *gitdiff.TextFragment) []Line {
	out := make([]Line, 0, len(frag.Lines))
	o, n := int(frag.OldPosition), int(frag.NewPosition)
	for _, l := range frag.Lines {
		text := strings.TrimSuffix(l.Line, "\n")
		switch l.Op {
		case gitdiff.OpAdd:
			out = append(out, Line{Kind: '+', New: n, Text: text})
			n++
		case gitdiff.OpDelete:
			out = append(out, Line{Kind: '-', Old: o, Text: text})
			o++
		default:
			out = append(out, Line{Kind: ' ', Old: o, New: n, Text: text})
			o, n = o+1, n+1
		}
	}
	return out
}

// uniqueID hashes c's content; identical content elsewhere in the same file
// gets a numeric suffix so both Changes stay listed.
func uniqueID(seen map[string]*Change, c *Change) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00", c.File, c.Kind)
	for _, l := range c.Lines {
		if l.Kind != ' ' {
			fmt.Fprintf(h, "%c%s\n", l.Kind, l.Text)
		}
	}
	id := hex.EncodeToString(h.Sum(nil))[:16]
	for i, base := 2, id; seen[id] != nil; i++ {
		id = fmt.Sprintf("%s-%d", base, i)
	}
	return id
}
