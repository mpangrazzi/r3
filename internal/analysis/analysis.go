// Package analysis turns a PR's diff into the deterministic Review model.
// It is pure: no git, no gh, no filesystem.
package analysis

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/bluekeyes/go-gitdiff/gitdiff"
	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Line is one diff line of a Change.
type Line struct {
	Kind byte // ' ' context, '+' added, '-' deleted
	// Old and New are line numbers in the base and head file; 0 where the
	// line does not exist on that side.
	Old, New int
	Text     string // the file's bytes; Visible is how they are shown
	// Words are the spans of Text that differ from the line it replaced, or
	// that replaced it; set only on paired deleted and added lines.
	Words []Span
}

type Change struct {
	// ID is a content hash of the file, symbol and the added and deleted
	// lines, so it survives line moves and changes when the content does
	// (ADR 0005).
	ID string
	// Place is a hash of what the edited lines sit between, which the ID leaves
	// out: the same lines at another place are not what the Reviewer read.
	Place  string
	Symbol string
	File   string
	Kind   string // added | modified | deleted | renamed
	// Mode says how the file's permissions changed, or that a new file is
	// executable: git shows it in the header alone.
	Mode  string
	Noise string // category (lockfile, generated, …) when the Change is Noise, else ""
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
	// Unnamed is set when Symbol names no code: the file name, or a hunk
	// outside the symbols a grammar found, where git's header is the code
	// above the edit rather than around it. Symbol risk rules skip it. A hunk
	// with no grammar is not Unnamed: its header is the best name there is.
	Unnamed bool
}

// newMode is how the Mode of a permission change begins.
const newMode = "mode "

// What is c's Kind, with its Mode if there is something to say.
func (c *Change) What() string {
	if c.Mode == "" {
		return c.Kind
	}
	return c.Kind + ", " + c.Mode
}

// fileMode is the Mode of f's Changes.
func fileMode(f *gitdiff.File) string {
	switch {
	case f.IsNew && f.NewMode&0o111 != 0:
		return "executable"
	case f.IsNew || f.IsDelete || f.NewMode == 0 || f.NewMode == f.OldMode:
		return ""
	}
	return fmt.Sprintf(newMode+"%o → %o", f.OldMode&0o777, f.NewMode&0o777)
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
	// Attributes is the base's root .gitattributes: what a PR writes in its
	// own copy must not hide its Changes.
	Attributes string
	// Heads maps a file to the first lines of its head blob.
	Heads map[string]string
	// Blob returns a file's content on one side, or nil if it is unavailable.
	// A nil Blob makes every hunk a Change, without parsing anything.
	// Blob is called concurrently from Analyze's worker goroutines and must be safe for concurrent use.
	Blob func(side Side, path string) []byte
}

// ParsedDiff caches gitdiff parsing and per-fragment word diffs so a
// two-pass review (hunks then symbols) does both once.
type ParsedDiff struct {
	files []*gitdiff.File
	lines [][][]Line
}

// ParseDiff parses a git patch once for reuse across hunk and symbol passes.
func ParseDiff(diff string) (*ParsedDiff, error) {
	files, _, err := gitdiff.Parse(strings.NewReader(diff))
	if err != nil {
		return nil, fmt.Errorf("parsing diff: %w", err)
	}
	return &ParsedDiff{
		files: files,
		lines: make([][][]Line, len(files)),
	}, nil
}

// HeadFiles returns the non-deleted paths whose head blob NoiseInputFor must
// inspect, plus the first 5 lines of newly added text files read straight
// from the parsed diff.
func (d *ParsedDiff) HeadFiles() (fetch []string, added map[string]string) {
	added = map[string]string{}
	for _, f := range d.files {
		if f.IsDelete {
			continue
		}
		if f.IsNew {
			if len(f.TextFragments) > 0 && f.TextFragments[0].NewPosition == 1 {
				var b strings.Builder
				n := 0
				for _, l := range f.TextFragments[0].Lines {
					if l.Op != gitdiff.OpAdd {
						continue
					}
					if n > 0 {
						b.WriteByte('\n')
					}
					b.WriteString(strings.TrimSuffix(l.Line, "\n"))
					n++
					if n == 5 {
						break
					}
				}
				added[f.NewName] = b.String()
			}
			continue
		}
		fetch = append(fetch, f.NewName)
	}
	return fetch, added
}

// SymbolPaths returns the base and head paths for which Analyze will request
// blobs when computing symbols (files with hunks and a tree-sitter grammar, or
// strings of several lines to look for on the head side).
func (d *ParsedDiff) SymbolPaths() (base, head []string) {
	for _, f := range d.files {
		if len(f.TextFragments) == 0 {
			continue
		}
		if !f.IsNew && grammars[path.Ext(f.OldName)] != nil {
			base = append(base, f.OldName)
		}
		if !f.IsDelete && (grammars[path.Ext(f.NewName)] != nil || !f.IsNew && !f.IsRename && spacing[path.Ext(f.NewName)] != "") {
			head = append(head, f.NewName)
		}
	}
	return base, head
}

// Analyze builds a Review from a git patch. Each Change is a symbol the diff
// touches, or a hunk where none encloses the edit, and each directory is a
// Theme. A file with no hunks (binary, mode-only, pure rename) is one Change
// with no lines, so that nothing goes unlisted. Files are parsed in parallel.
func Analyze(diff string, in Input) (*Review, error) {
	d, err := ParseDiff(diff)
	if err != nil {
		return nil, err
	}
	return d.Analyze(in), nil
}

// Analyze builds a Review from d, populating and reusing cached fragment lines
// (including word diffs) across calls.
func (d *ParsedDiff) Analyze(in Input) *Review {
	files := d.files
	r := &Review{Changes: make(map[string]*Change, len(files))}
	byDir := make(map[string]*Theme)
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
			t = &Theme{}
			t.Title, _ = Visible(dir, nil)
			byDir[dir] = t
		}
		t.ChangeIDs = append(t.ChangeIDs, c.ID)
	}
	perFile := make([][]*Change, len(files))
	if nWorkers := min(len(files), runtime.GOMAXPROCS(0)); nWorkers > 0 {
		var next atomic.Int64
		var wg sync.WaitGroup
		for range nWorkers {
			wg.Go(func() {
				var p *sitter.Parser
				defer func() {
					if p != nil {
						p.Close()
					}
				}()
				for {
					i := int(next.Add(1) - 1)
					if i >= len(files) {
						return
					}
					cached := d.lines[i]
					if cached == nil && len(files[i].TextFragments) > 0 {
						cached = make([][]Line, len(files[i].TextFragments))
						d.lines[i] = cached
					}
					perFile[i] = fileChanges(files[i], cached, in.Blob, &p)
				}
			})
		}
		wg.Wait()
	}
	for _, cs := range perFile {
		for _, c := range cs {
			add(c)
		}
	}
	r.Themes = make([]Theme, 0, len(byDir))
	for _, t := range byDir {
		r.Themes = append(r.Themes, *t)
	}
	slices.SortFunc(r.Themes, func(a, b Theme) int { return cmp.Compare(a.Title, b.Title) })
	applyNoise(r, in)
	applyRisk(r)
	GroupSimilarThemes(r)
	Order(r)
	BuildGraph(r)
	return r
}

func rawLines(frag *gitdiff.TextFragment) []Line {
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

func lines(frag *gitdiff.TextFragment) []Line {
	out := rawLines(frag)
	markWords(out)
	return out
}

// contentID hashes the file, kind, identity (a symbol name, or "" for a hunk)
// and edited lines of c. Line numbers are left out, so the ID survives moves.
func contentID(c *Change, identity string) string {
	h := sha256.New()
	var buf []byte
	buf = append(buf, c.File...)
	buf = append(buf, 0)
	buf = append(buf, c.Kind...)
	buf = append(buf, 0)
	buf = append(buf, identity...)
	buf = append(buf, 0)
	h.Write(buf)
	for _, l := range c.Lines {
		if l.Kind != ' ' {
			buf = append(buf[:0], l.Kind)
			buf = append(buf, l.Text...)
			buf = append(buf, '\n')
			h.Write(buf)
		}
	}
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return hex.EncodeToString(sum[:8])
}

// placeOf hashes, for each run of c's edited lines, how long it is and the
// nearest non-blank unchanged lines above and below it. A rebase that does not
// touch those keeps the Place.
// ponytail: a move between two places that read the same is not seen.
func placeOf(c *Change) string {
	h := sha256.New()
	above, run := "", 0
	for _, l := range c.Lines {
		switch {
		case l.Kind != ' ':
			run++
		case strings.TrimSpace(l.Text) != "":
			if run > 0 {
				fmt.Fprintf(h, "%s\n%d\n%s\n", above, run, l.Text)
			}
			above, run = l.Text, 0
		}
	}
	if run > 0 {
		fmt.Fprintf(h, "%s\n%d\n", above, run)
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// filePlace is the Place of a file with no lines to show (binary, mode-only,
// pure rename): both its blobs, modes and names.
func filePlace(f *gitdiff.File) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s %s %o %o %s", f.OldOIDPrefix, f.NewOIDPrefix, f.OldMode, f.NewMode, f.OldName))
	return hex.EncodeToString(sum[:8])
}

// FileLines are the lines of one file a git patch shows on each side, changed
// and context lines: the ones GitHub takes a review comment on. Old is the
// file's name in the base.
type FileLines struct {
	Old         string
	Left, Right map[int]bool
}

// DiffLines is the FileLines of each file of a git patch, by the name the
// Changes in it have.
func DiffLines(diff string) (map[string]FileLines, error) {
	files, _, err := gitdiff.Parse(strings.NewReader(diff))
	if err != nil {
		return nil, fmt.Errorf("parsing diff: %w", err)
	}
	out := map[string]FileLines{}
	for _, f := range files {
		fl := FileLines{f.OldName, map[int]bool{}, map[int]bool{}}
		for _, frag := range f.TextFragments {
			for n := range frag.OldLines {
				fl.Left[int(frag.OldPosition+n)] = true
			}
			for n := range frag.NewLines {
				fl.Right[int(frag.NewPosition+n)] = true
			}
		}
		out[cmp.Or(f.NewName, f.OldName)] = fl
	}
	return out, nil
}

// LineMap says where each line of a file went, from the patch of that file
// alone with no context lines (git diff -U0): 0 when it was edited or deleted.
func LineMap(diff string) (func(line int) int, error) {
	files, _, err := gitdiff.Parse(strings.NewReader(diff))
	if err != nil {
		return nil, fmt.Errorf("parsing diff: %w", err)
	}
	return func(line int) int {
		moved := 0
		for _, f := range files {
			for _, frag := range f.TextFragments {
				first, n := int(frag.OldPosition), int(frag.OldLines)
				switch {
				case n > 0 && line >= first && line < first+n:
					return 0
				case n > 0 && line >= first, n == 0 && line > first: // git puts an insertion after first
					moved += int(frag.NewLines) - n
				}
			}
		}
		return line + moved
	}, nil
}
