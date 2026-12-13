// Package store owns r3's two roots on disk. The Cache holds what r3 can
// recompute or refetch (PR worktrees, Overviews, Insight and Bench results)
// and may be deleted at any time. The State holds what only the Reviewer
// made (Reviewed marks, Draft Comments, consent records) and is never
// deleted by r3.
package store

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Cache is the path of parts under the Cache root.
func Cache(parts ...string) (string, error) { return under(os.UserCacheDir, parts) }

// State is the path of parts under the State root.
func State(parts ...string) (string, error) { return under(os.UserConfigDir, parts) }

func under(root func() (string, error), parts []string) (string, error) {
	dir, err := root()
	if err != nil {
		return "", err
	}
	return filepath.Join(append([]string{dir, "r3"}, parts...)...), nil
}

// ReadJSON decodes the file at path into v. A missing file is an error that
// matches os.ErrNotExist.
func ReadJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// WriteJSON writes v to path atomically, through a temp file in the same
// directory and a rename, creating the directory: a crash never leaves half
// a file.
func WriteJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // a no-op after the rename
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
