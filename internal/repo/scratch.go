package repo

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrConflict means a patch no longer applies to the PR worktree.
var ErrConflict = errors.New("the Edit no longer applies to the PR worktree")

// Scratch is a temporary worktree an Edit runs in (ADR 0006). Base is the
// tree it started from, so its diff holds only what the Edit changed.
type Scratch struct{ Path, Base string }

// ScratchDir makes a new, empty directory for an Edit of PR number, in the
// cache next to the PR worktrees.
func (r *Repo) ScratchDir(number int) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(cache, "r3", "edits", r.Owner, r.Name, strconv.Itoa(number))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return os.MkdirTemp(dir, "edit-")
}

// AddScratch checks the PR worktree's HEAD (w's head, or a Commit r3 pushed
// on top) out, detached, at path (from ScratchDir) and applies the given
// patches, the Edits accepted so far, so that the Edit starts from what the
// PR worktree holds.
func (r *Repo) AddScratch(path string, w Worktree, patches []string) (Scratch, error) {
	head, err := git(w.Path, "rev-parse", "HEAD")
	if err != nil {
		return Scratch{}, err
	}
	if _, err := git(r.Dir, "worktree", "add", "--quiet", "--detach", path, head); err != nil {
		return Scratch{}, err
	}
	for _, p := range patches {
		if _, err := gitIn(path, p, "apply", "--binary", "-"); err != nil {
			return Scratch{}, err
		}
	}
	base, err := stageAll(path)
	return Scratch{Path: path, Base: base}, err
}

// ScratchDiff is everything changed in s since it was added, new files
// included, as a patch for Apply.
func (r *Repo) ScratchDiff(s Scratch) (string, error) {
	if _, err := stageAll(s.Path); err != nil {
		return "", err
	}
	return gitRaw(s.Path, "diff", "--cached", "--binary", "--no-color", "--no-ext-diff",
		"--src-prefix=a/", "--dst-prefix=b/", s.Base)
}

// stageAll stages every file in dir and returns the staged tree.
func stageAll(dir string) (string, error) {
	if _, err := git(dir, "add", "-A"); err != nil {
		return "", err
	}
	return git(dir, "write-tree")
}

// Apply applies patch, an accepted Edit, to the PR worktree w: to its files
// and to its index, which so holds every accepted Edit not yet delivered
// (Pending) and nothing else, such as files a test run left. It changes
// nothing and returns ErrConflict when any part does not apply.
func (r *Repo) Apply(w Worktree, patch string) error {
	return applyBoth(w.Path, patch)
}

// Revert takes an accepted Edit back out of the PR worktree, files and index.
func (r *Repo) Revert(w Worktree, patch string) error {
	return applyBoth(w.Path, patch, "-R")
}

func applyBoth(dir, patch string, flags ...string) error {
	run := func(extra ...string) error {
		_, err := gitIn(dir, patch, append(append([]string{"apply", "--binary"}, flags...), extra...)...)
		return err
	}
	if run("--check") != nil || run("--check", "--cached") != nil {
		return ErrConflict
	}
	if err := run(); err != nil {
		return err
	}
	return run("--cached")
}

// Pending is every accepted Edit the PR worktree holds and no Commit has
// taken yet, as one patch: after a restart, what an earlier session left.
func (r *Repo) Pending(w Worktree) (string, error) {
	return gitRaw(w.Path, "diff", "--cached", "--binary", "--no-color", "--no-ext-diff",
		"--src-prefix=a/", "--dst-prefix=b/", "HEAD")
}

// RemoveScratch removes an Edit's worktree. It is safe to call again, and on
// a directory git has not made a worktree yet.
func (r *Repo) RemoveScratch(path string) error {
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	if _, err := git(r.Dir, "worktree", "remove", "--force", path); err == nil {
		return nil
	}
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	_, err := git(r.Dir, "worktree", "prune")
	return err
}

// gitIn is git with stdin.
func gitIn(dir, stdin string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(string(out)))
	}
	return string(out), nil
}
