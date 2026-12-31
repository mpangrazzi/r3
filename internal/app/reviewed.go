package app

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/store"
)

// Progress is how many of a PR's Changes, Noise left out, are Reviewed.
type Progress struct{ Done, Total int }

// Mark is a Reviewed mark, kept by the ID of its Change: where that Change was
// (see analysis.Change.Place), and its file and symbol, by which r3 knows a
// later version of it.
type Mark struct {
	Place  string `json:"place,omitempty"`
	File   string `json:"file,omitempty"`
	Symbol string `json:"symbol,omitempty"`
}

// Marks are a PR's Reviewed marks, by Change ID.
type Marks map[string]Mark

// MarkOf is the Reviewed mark for c.
func MarkOf(c *analysis.Change) Mark { return Mark{c.Place, c.File, c.Symbol} }

// Has reports whether c is Reviewed: it has a mark, made at the same place.
func (ms Marks) Has(c *analysis.Change) bool {
	if c == nil {
		return false
	}
	mk, ok := ms[c.ID]
	return ok && mk.Place == c.Place
}

// Changed are the IDs of the Changes of r that changed since they were
// Reviewed: another version of them, or the same at another place, has a mark.
func (ms Marks) Changed(r *analysis.Review) map[string]bool {
	out := map[string]bool{}
	if r == nil {
		return out
	}
	earlier := map[[2]string]bool{}
	for id, mk := range ms {
		switch c := r.Changes[id]; {
		case c == nil:
			earlier[[2]string{mk.File, mk.Symbol}] = true
		case !ms.Has(c):
			out[id] = true
		}
	}
	for id, c := range r.Changes {
		// A hunk's name holds its line number, so it names no other version.
		hunk := strings.HasPrefix(c.Symbol, path.Base(c.File)+":")
		if !hunk && !ms.Has(c) && earlier[[2]string{c.File, c.Symbol}] {
			out[id] = true
		}
	}
	return out
}

// ReviewedFile is a PR's Reviewed marks, with the progress they made when
// last saved, which the Inbox shows without opening the PR. IDs is all that an
// r3 from before Marks reads and writes.
type ReviewedFile struct {
	IDs   []string `json:"ids"`
	Marks Marks    `json:"marks,omitempty"`
	Progress
}

func ReviewedPath(owner, name string, n int) (string, error) {
	return store.State("reviewed", owner, name, fmt.Sprintf("%d.json", n))
}

// ReviewedPathFor returns the state file path for either a PR or a single commit.
func ReviewedPathFor(owner, name string, pr github.PR) (string, error) {
	if IsCommit(pr) {
		return store.State("reviewed", owner, name, "commit-"+pr.HeadSHA+".json")
	}
	return ReviewedPath(owner, name, pr.Number)
}

// SyncMarks brings mine and the marks at path together, as SyncDraft does, and
// returns what both now hold. One without a Place, from an older r3, is trusted
// and takes that of its Change in r. The file also gets the progress the marks
// make in r, so that the Inbox counts every PR r3 has opened.
func SyncMarks(path string, base, mine Marks, r *analysis.Review) (Marks, error) {
	if path == "" {
		return mine, nil
	}
	unlock, err := store.Lock(path)
	if err != nil {
		return mine, err
	}
	defer unlock()
	var f ReviewedFile
	if err := store.ReadJSON(path, &f); err != nil && !errors.Is(err, os.ErrNotExist) {
		return mine, fmt.Errorf("reading the marks in %s: %w", path, err)
	}
	out := Marks{}
	for _, id := range f.IDs {
		out[id] = f.Marks[id]
	}
	for _, id := range slices.Concat(slices.Collect(maps.Keys(base)), slices.Collect(maps.Keys(mine))) {
		b, inBase := base[id]
		switch mk, ok := mine[id]; {
		case ok == inBase && mk == b: // not changed here
		case ok:
			out[id] = mk
		default:
			delete(out, id)
		}
	}
	for id, mk := range out {
		if c := r.Changes[id]; c != nil && mk.Place == "" {
			out[id] = MarkOf(c)
		}
	}
	now := ReviewedFile{IDs: slices.Sorted(maps.Keys(out)), Marks: out, Progress: OverallProgress(out, r)}
	if now.Progress == f.Progress && slices.Equal(now.IDs, f.IDs) && maps.Equal(now.Marks, f.Marks) {
		return out, nil
	}
	if err := store.WriteJSON(path, now); err != nil {
		return mine, err
	}
	return out, nil
}

// SavedProgress reads, for each PR r3 has opened, its progress as last saved.
func SavedProgress(owner, name string, nums []int) map[int]Progress {
	out := map[int]Progress{}
	dir, err := store.State("reviewed", owner, name)
	if err != nil {
		return out
	}
	for _, n := range nums {
		if _, seen := out[n]; seen {
			continue
		}
		var f ReviewedFile
		if store.ReadJSON(filepath.Join(dir, strconv.Itoa(n)+".json"), &f) == nil {
			out[n] = f.Progress
		}
	}
	return out
}

// NoiseUnread counts the Noise Changes of r not marked Reviewed: progress
// leaves them out, so they are counted apart.
func NoiseUnread(ms Marks, r *analysis.Review) (n int) {
	if r == nil {
		return 0
	}
	for _, t := range r.Themes {
		if !t.Noise {
			continue
		}
		for _, id := range t.ChangeIDs {
			if !ms.Has(r.Changes[id]) {
				n++
			}
		}
	}
	return n
}

// OverallProgress counts the Reviewed Changes of r, Noise left out.
func OverallProgress(ms Marks, r *analysis.Review) Progress {
	var p Progress
	if r == nil {
		return p
	}
	for _, t := range r.Themes {
		if t.Noise {
			continue
		}
		for _, id := range t.ChangeIDs {
			if c := r.Changes[id]; c != nil && c.Noise == "" {
				p.Total++
				if ms.Has(c) {
					p.Done++
				}
			}
		}
	}
	return p
}
