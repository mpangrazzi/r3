package repo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// SessionsDir is where Agent Session worktrees live: inside the clone,
// where Claude Code keeps its own worktrees, so they share the clone's
// workspace trust, which `claude --bg` requires (ADR 0010).
func (r *Repo) SessionsDir() string { return filepath.Join(r.Dir, ".claude", "worktrees") }

const sessionPrefix = "r3-pr"

// SessionDir makes a new, empty directory for an Agent Session running
// preset on PR number, and keeps it out of the clone's git status.
func (r *Repo) SessionDir(number int, preset string) (string, error) {
	if r.Bare {
		return "", errors.New("Agent Sessions need a local clone")
	}
	dir := r.SessionsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if _, err := git(r.Dir, "check-ignore", "-q", ".claude/worktrees/"+sessionPrefix); err != nil {
		if err := r.exclude("/.claude/worktrees/"); err != nil {
			return "", err
		}
	}
	return os.MkdirTemp(dir, fmt.Sprintf("%s%d-%s-", sessionPrefix, number, preset))
}

// SessionOf reads the PR number and Preset back from a session directory
// SessionDir made, or ok is false.
func (r *Repo) SessionOf(dir string) (number int, preset string, ok bool) {
	if !sameDir(filepath.Dir(dir), r.SessionsDir()) {
		return 0, "", false
	}
	rest, ok := strings.CutPrefix(filepath.Base(dir), sessionPrefix)
	if !ok {
		return 0, "", false
	}
	num, rest, _ := strings.Cut(rest, "-")
	i := strings.LastIndex(rest, "-")
	n, err := strconv.Atoi(num)
	if err != nil || i <= 0 {
		return 0, "", false
	}
	return n, rest[:i], true
}

// exclude appends pattern to the clone's .git/info/exclude; SessionDir
// calls it only when git does not ignore the path yet.
func (r *Repo) exclude(pattern string) error {
	path, err := git(r.Dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	path = filepath.Join(path, "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString("\n" + pattern + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// notShared limits git log and rev-list to commits no branch, tag or
// fetched PR head has: the ones made in a session worktree.
var notShared = []string{"HEAD", "--not", "--branches", "--remotes", "--tags", "--glob=refs/r3/*"}

// Fix is one commit an Agent Session made, as a patch for Apply.
type Fix struct{ Subject, Patch string }

// Fixes are the commits made in the session worktree at dir, oldest first.
func Fixes(dir string) ([]Fix, error) {
	const marker = "\x00R3FIX\x00"
	args := append([]string{
		"log", "-p", "--reverse", "--binary", "-U3", "--no-textconv", "--no-color", "--no-ext-diff",
		"--src-prefix=a/", "--dst-prefix=b/",
		"--format=%x00R3FIX%x00%s%x00",
	}, notShared...)
	raw, err := gitRaw(dir, args...)
	if err != nil || raw == "" {
		return nil, err
	}
	rest, ok := strings.CutPrefix(raw, marker)
	if !ok {
		return nil, nil
	}
	var out []Fix
	for entry := range strings.SplitSeq(rest, marker) {
		subject, patch, ok := strings.Cut(entry, "\x00")
		if !ok {
			continue
		}
		patch = strings.TrimPrefix(strings.TrimPrefix(patch, "\n"), "\n")
		out = append(out, Fix{Subject: subject, Patch: patch})
	}
	return out, nil
}

// LocalWork says what the session worktree at dir holds that no branch,
// tag or fetched PR head does: "" when nothing, else e.g. "2 commits and
// uncommitted changes".
func LocalWork(dir string) (string, error) {
	status, err := git(dir, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	count, err := git(dir, append([]string{"rev-list", "--count"}, notShared...)...)
	if err != nil {
		return "", err
	}
	var parts []string
	switch n, _ := strconv.Atoi(count); {
	case n == 1:
		parts = append(parts, "1 commit")
	case n > 1:
		parts = append(parts, fmt.Sprintf("%d commits", n))
	}
	if status != "" {
		parts = append(parts, "uncommitted changes")
	}
	return strings.Join(parts, " and "), nil
}

// sameDir compares two directories after resolving symlinks, as claude
// reports a session's cwd resolved (/var is /private/var on macOS).
func sameDir(a, b string) bool {
	if a == b {
		return true
	}
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && ra == rb
}
