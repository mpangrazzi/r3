// Package store owns r3's two roots on disk. The Cache holds what r3 can
// recompute or refetch (PR worktrees, Overviews, Insight and Bench results)
// and may be deleted at any time. The State holds what only the Reviewer
// made (Reviewed marks, Draft Comments, consent records) and is deleted only
// when they ask.
package store

import (
	"bufio"
	"encoding/gob"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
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

func isCachePath(path string) bool {
	root, err := Cache()
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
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
// a file. Paths outside the Cache root are fsynced before rename.
func WriteJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(path, b)
}

// WriteFile is WriteJSON for a file that is not JSON.
func WriteFile(path string, b []byte) error {
	return writeAtomic(path, func(w io.Writer) error {
		_, err := w.Write(b)
		return err
	}, !isCachePath(path))
}

// ReadGob decodes a gob-encoded file at path into v. A missing file is an
// error that matches os.ErrNotExist.
func ReadGob(path string, v any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return gob.NewDecoder(bufio.NewReader(f)).Decode(v)
}

// WriteGob writes v to path atomically as gob. Paths outside the Cache root
// are fsynced before rename; cache paths skip fsync because they can be recomputed.
func WriteGob(path string, v any) error {
	return writeAtomic(path, func(w io.Writer) error {
		bw := bufio.NewWriter(w)
		if err := gob.NewEncoder(bw).Encode(v); err != nil {
			return err
		}
		return bw.Flush()
	}, !isCachePath(path))
}

// Lock keeps other r3 processes from changing the files in path's folder until
// unlock, so that one can read a file, change it and write it back. It gives up
// on a process that keeps the lock for a second. The kernel unlocks after a
// crash.
func Lock(path string) (unlock func(), err error) { return lock(path, 50) }

// ErrLocked says that another r3 process, or this one, holds a lock.
var ErrLocked = errors.New("another r3 is writing")

// TryLock is Lock without the wait.
func TryLock(path string) (unlock func(), err error) { return lock(path, 0) }

func lock(path string, tries int) (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	// Any other error means the file system has no locks: write without one.
	for try := 0; syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == syscall.EWOULDBLOCK; try++ {
		if try == tries {
			dir.Close()
			return nil, fmt.Errorf("%w %s", ErrLocked, path)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return func() { dir.Close() }, nil
}

func writeAtomic(path string, write func(io.Writer) error, sync bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // a no-op after the rename
	err = write(f)
	if err == nil && sync {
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
