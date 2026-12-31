package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/store"
)

// Progress is how many of a PR's Changes, Noise left out, are Reviewed.
type Progress struct{ Done, Total int }

// ReviewedFile is a PR's Reviewed marks, with the progress they made when
// last saved, which the Inbox shows without opening the PR.
type ReviewedFile struct {
	IDs []string `json:"ids"`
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

func SaveReviewedFile(path string, set map[string]bool, prog Progress) error {
	f := ReviewedFile{IDs: make([]string, 0, len(set)), Progress: prog}
	for id, v := range set {
		if v {
			f.IDs = append(f.IDs, id)
		}
	}
	slices.Sort(f.IDs)
	return store.WriteJSON(path, f)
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

// ThemeProgress counts how many Changes in ids are marked Reviewed.
func ThemeProgress(set map[string]bool, ids []string) (done, total int) {
	for _, id := range ids {
		total++
		if set[id] {
			done++
		}
	}
	return done, total
}

// NoiseUnread counts the Noise Changes of r not marked Reviewed: progress
// leaves them out, so they are counted apart.
func NoiseUnread(set map[string]bool, r *analysis.Review) (n int) {
	if r == nil {
		return 0
	}
	for _, t := range r.Themes {
		if t.Noise {
			done, total := ThemeProgress(set, t.ChangeIDs)
			n += total - done
		}
	}
	return n
}

// OverallProgress counts non-Noise Reviewed Changes across r.
func OverallProgress(set map[string]bool, r *analysis.Review) Progress {
	var p Progress
	if r == nil {
		return p
	}
	for _, t := range r.Themes {
		if t.Noise {
			continue
		}
		d, n := ThemeProgress(set, t.ChangeIDs)
		p.Done, p.Total = p.Done+d, p.Total+n
	}
	return p
}
