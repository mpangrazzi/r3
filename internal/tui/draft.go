package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// DraftComment is an unsent inline comment. Side is LEFT or RIGHT; Start is
// the first line of a range and 0 for a single line. Suggestion is an
// optional replacement for the commented lines (delivery: ticket 16).
type DraftComment struct {
	Path       string `json:"path"`
	Side       string `json:"side"`
	Start      int    `json:"start,omitempty"`
	Line       int    `json:"line"`
	Body       string `json:"body"`
	Suggestion string `json:"suggestion,omitempty"`
}

// Draft is the pending review of one PR.
type Draft struct {
	Comments []DraftComment `json:"comments"`
}

// draftPath is where a PR's Draft lives: in the State root, which is never
// auto-deleted, unlike the cache.
func draftPath(owner, name string, n int) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "r3", "drafts", owner, name, fmt.Sprintf("%d.json", n)), nil
}

func loadDraft(path string) (Draft, error) {
	var d Draft
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return d, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &d)
	}
	return d, err
}

// saveDraft writes d atomically (temp file, then rename) so a crash never
// leaves half a file; an empty Draft removes the file.
func saveDraft(path string, d Draft) error {
	if len(d.Comments) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(path, b)
}

// writeAtomic writes b to path via a temp file in the same directory and a
// rename, creating the directory.
func writeAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // no-op after a successful rename
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
