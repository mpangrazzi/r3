// Package analysis turns a PR's diff into the deterministic Review model.
// It is pure: no git, no gh, no filesystem.
package analysis

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/bluekeyes/go-gitdiff/gitdiff"
)

// Line is one diff line of a Change.
type Line struct {
	Kind byte // ' ' context, '+' added, '-' deleted
	// Old and New are line numbers in the base and head file; 0 where the
	// line does not exist on that side.
	Old, New int
	Text     string
	// Words are the spans of Text that differ from the line it replaced, or
	// that replaced it; set only on paired deleted and added lines.
	Words []Span
}

type Change struct {
	// ID is a content hash of the file, symbol and the added and deleted
	// lines, so it survives line moves and changes when the content does
	// (ADR 0005).
	ID     string
	Symbol string
	File   string
	Kind   string // added | modified | deleted | renamed
	Noise  string // category (lockfile, generated, …) when the Change is Noise, else ""
	// Public is set when an edit touches the signature of an exported symbol.
	Public bool
	// Risk names the sensitive area the Change touches (see riskRules), or "".
	Risk string
	// Start..End are the head lines of the symbol, its doc comment included;
	// 0 for a Change that is not a symbol of the head.
	Start, End int
	Lines      []Line
	// Signals are the function's metrics before and after; none for a
	// deleted symbol or for anything that is not a function.
	Signals []Signal
	// Role is a one-line explanation of what this Change contributes to its
	// Theme, filled by the Overview LLM when available.
	Role string
}

// Stat counts c's added and deleted lines.
func (c *Change) Stat() (add, del int) {
	for _, l := range c.Lines {
		switch l.Kind {
		case '+':
			add++
		case '-':
			del++
		}
	}
	return
}

// ThemeStat counts t's added and deleted lines.
func (r *Review) ThemeStat(t Theme) (add, del int) {
	for _, id := range t.ChangeIDs {
		if c := r.Changes[id]; c != nil {
			a, d := c.Stat()
			add, del = add+a, del+d
		}
	}
	return add, del
}

type Theme struct {
	Title, Summary, Why string
	Noise               bool
	ChangeIDs           []string
}

type Review struct {
	Goal        string
	Themes      []Theme
	Changes     map[string]*Change
	ChangeEdges []ChangeEdge
	ThemeEdges  []ThemeEdge
}

// Side is one side of the PR: its base or its head.
type Side int

const (
	Base Side = iota
	Head
)

// Input is the repo data Analyze cannot read itself (it is pure).
type Input struct {
	// Attributes is the head's root .gitattributes.
	Attributes string
	// Heads maps a file to the first lines of its head blob.
	Heads map[string]string
	// Blob returns a file's content on one side, or nil if it is unavailable.
	// A nil Blob makes every hunk a Change, without parsing anything.
	Blob func(side Side, path string) []byte
}

// Analyze builds a Review from a git patch. Each Change is a symbol the diff
// touches, or a hunk where none encloses the edit, and each directory is a
// Theme. A file with no hunks (binary, mode-only, pure rename) is one Change
// with no lines, so that nothing goes unlisted. Files are parsed in parallel.
func Analyze(diff string, in Input) (*Review, error) {
	files, _, err := gitdiff.Parse(strings.NewReader(diff))
	if err != nil {
		return nil, fmt.Errorf("parsing diff: %w", err)
	}
	r := &Review{Changes: map[string]*Change{}}
	byDir := map[string]*Theme{}
	add := func(c *Change) {
		// Identical content elsewhere in the same file gets a numeric suffix,
		// so that both Changes stay listed.
		for i, base := 2, c.ID; r.Changes[c.ID] != nil; i++ {
			c.ID = fmt.Sprintf("%s-%d", base, i)
		}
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
	perFile := make([][]*Change, len(files))
	var wg sync.WaitGroup
	workers := make(chan struct{}, runtime.GOMAXPROCS(0))
	for i, f := range files {
		wg.Go(func() {
			workers <- struct{}{}
			perFile[i] = fileChanges(f, in.Blob)
			<-workers
		})
	}
	wg.Wait()
	for _, cs := range perFile {
		for _, c := range cs {
			add(c)
		}
	}
	for _, t := range byDir {
		r.Themes = append(r.Themes, *t)
	}
	sort.Slice(r.Themes, func(i, j int) bool { return r.Themes[i].Title < r.Themes[j].Title })
	applyNoise(r, in)
	applyRisk(r)
	GroupSimilarThemes(r)
	Order(r)
	BuildGraph(r)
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
	markWords(out)
	return out
}

// contentID hashes the file, kind, identity (a symbol name, or "" for a hunk)
// and edited lines of c. Line numbers are left out, so the ID survives moves.
func contentID(c *Change, identity string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00", c.File, c.Kind, identity)
	for _, l := range c.Lines {
		if l.Kind != ' ' {
			fmt.Fprintf(h, "%c%s\n", l.Kind, l.Text)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
