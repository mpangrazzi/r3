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

// LoadMarks reads the marks at path for r. One without a Place, from an older
// r3, is trusted and takes that of its Change. The file is saved when that or
// the progress made it out of date, so that the Inbox counts every PR r3 has
// opened. The marks can be used whatever the error.
func LoadMarks(path string, r *analysis.Review) (Marks, error) {
	var f ReviewedFile
	if err := store.ReadJSON(path, &f); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Marks{}, err
	}
	ms, stamped := Marks{}, false
	for _, id := range f.IDs {
		mk := f.Marks[id]
		if c := r.Changes[id]; c != nil && mk.Place == "" {
			mk, stamped = MarkOf(c), true
		}
		ms[id] = mk
	}
	if !stamped && OverallProgress(ms, r) == f.Progress {
		return ms, nil
	}
	return ms, SaveMarks(path, ms, r)
}

// SaveMarks writes ms to path, with the progress they make in r.
func SaveMarks(path string, ms Marks, r *analysis.Review) error {
	return store.WriteJSON(path, ReviewedFile{IDs: slices.Sorted(maps.Keys(ms)), Marks: ms, Progress: OverallProgress(ms, r)})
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
