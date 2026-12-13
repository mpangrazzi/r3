package tui

import (
	"errors"
	"fmt"
	"os"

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

// Draft is the pending review of one PR.
type Draft struct {
	Comments []DraftComment `json:"comments"`
}

// draftPath is where a PR's Draft lives: in the State root, which is never
// auto-deleted, unlike the cache.
func draftPath(owner, name string, n int) (string, error) {
	return store.State("drafts", owner, name, fmt.Sprintf("%d.json", n))
}

func loadDraft(path string) (Draft, error) {
	var d Draft
	if err := store.ReadJSON(path, &d); !errors.Is(err, os.ErrNotExist) {
		return d, err
	}
	return d, nil
}

// saveDraft writes d; an empty Draft removes the file.
func saveDraft(path string, d Draft) error {
	if len(d.Comments) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return store.WriteJSON(path, d)
}
