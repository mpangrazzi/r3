package repo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/store"
)

const emptyTreeSHA = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

// CommitInfo is local git metadata for a single commit or commit range.
type CommitInfo struct {
	HeadSHA   string
	BaseSHA   string
	ShortSHA  string
	Subject   string
	Body      string
	Author    string
	Additions int
	Deletions int
	Files     int
}

// ResolveCommit resolves a single commit rev (e.g. HEAD, HEAD~1, abc1234) or a
// range (base..head) in r's local git object store without network access.
// For a merge commit, BaseSHA is its first parent (^1) so the diff shows the
// entire merged PR. For a root commit, BaseSHA is the empty tree.
func (r *Repo) ResolveCommit(spec string) (CommitInfo, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return CommitInfo{}, fmt.Errorf("empty commit ref")
	}
	var baseSHA, headSHA string
	if left, right, ok := strings.Cut(spec, ".."); ok {
		right, symmetric := strings.CutPrefix(right, ".")
		if left == "" {
			left = "HEAD"
		}
		if right == "" {
			right = "HEAD"
		}
		var err error
		headSHA, err = git(r.Dir, "rev-parse", "--verify", right+"^{commit}")
		if err != nil {
			return CommitInfo{}, fmt.Errorf("unknown commit %q", right)
		}
		baseSHA, err = git(r.Dir, "rev-parse", "--verify", left+"^{commit}")
		if err != nil {
			return CommitInfo{}, fmt.Errorf("unknown commit %q", left)
		}
		if symmetric { // base...head is what head added since it forked from base
			if baseSHA, err = git(r.Dir, "merge-base", baseSHA, headSHA); err != nil {
				return CommitInfo{}, fmt.Errorf("%s and %s share no history", left, right)
			}
		}
	} else {
		var err error
		headSHA, err = git(r.Dir, "rev-parse", "--verify", spec+"^{commit}")
		if err != nil {
			return CommitInfo{}, fmt.Errorf("unknown commit %q", spec)
		}
		baseSHA, err = git(r.Dir, "rev-parse", "--verify", headSHA+"^1")
		if err != nil {
			baseSHA = emptyTreeSHA
		}
	}

	meta, err := gitRaw(r.Dir, "log", "-1", "--format=%h%x00%an%x00%s%x00%b", headSHA)
	if err != nil {
		return CommitInfo{}, err
	}
	parts := strings.SplitN(meta, "\x00", 4)
	for i, p := range parts {
		parts[i], _ = analysis.Visible(p, nil)
	}
	info := CommitInfo{
		HeadSHA: headSHA,
		BaseSHA: baseSHA,
	}
	if len(parts) > 0 {
		info.ShortSHA = strings.TrimSpace(parts[0])
	}
	if len(parts) > 1 {
		info.Author = strings.TrimSpace(parts[1])
	}
	if len(parts) > 2 {
		info.Subject = strings.TrimSpace(parts[2])
	}
	if len(parts) > 3 {
		info.Body = strings.TrimSpace(parts[3])
	}
	if numstat, err := gitRaw(r.Dir, "diff", "--numstat", baseSHA, headSHA); err == nil {
		for line := range strings.SplitSeq(strings.TrimSpace(numstat), "\n") {
			if line == "" {
				continue
			}
			fields := strings.Split(line, "\t")
			if len(fields) >= 3 {
				info.Files++
				if a, err := strconv.Atoi(fields[0]); err == nil {
					info.Additions += a
				}
				if d, err := strconv.Atoi(fields[1]); err == nil {
					info.Deletions += d
				}
			}
		}
	}
	return info, nil
}

// CheckoutCommit checks out info.HeadSHA into a cached detached worktree without
// touching the user's own clone or working tree.
func (r *Repo) CheckoutCommit(info CommitInfo) (Worktree, error) {
	short := info.HeadSHA
	if len(short) > 12 {
		short = short[:12]
	}
	path, err := store.Cache("worktrees", r.Owner, r.Name, "commit-"+short)
	if err != nil {
		return Worktree{}, err
	}
	if err := r.checkoutDetached(path, info.HeadSHA); err != nil {
		return Worktree{}, err
	}
	now := time.Now()
	os.Chtimes(path, now, now) // PruneCommits ages commit worktrees by last open
	return Worktree{Path: path, Base: info.BaseSHA, Head: info.HeadSHA}, nil
}

// PruneCommits removes the commit-review worktrees not opened for maxAge.
// Commits have no merged or closed state to prune by, so age stands in.
func (r *Repo) PruneCommits(maxAge time.Duration) error {
	dir, err := store.Cache("worktrees", r.Owner, r.Name)
	if err != nil {
		return err
	}
	es, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var errs []error
	for _, e := range es {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "commit-") {
			continue
		}
		info, err := e.Info()
		if err != nil || time.Since(info.ModTime()) < maxAge {
			continue
		}
		if _, err := git(r.Dir, "worktree", "remove", "--force", filepath.Join(dir, e.Name())); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// RecentCommit is one entry from local git history for the Main screen's Commits tab.
type RecentCommit struct {
	SHA      string
	ShortSHA string
	Subject  string
	Author   string
	Date     time.Time
	Merge    bool
}

// RecentCommits returns up to limit recent commits from HEAD without network access.
func (r *Repo) RecentCommits(limit int) ([]RecentCommit, error) {
	if limit <= 0 {
		limit = 50
	}
	out, err := gitRaw(r.Dir, "log", fmt.Sprintf("-n%d", limit), "--format=%H%x1f%h%x1f%an%x1f%ct%x1f%P%x1f%s")
	if err != nil {
		return nil, err
	}
	commits := make([]RecentCommit, 0, limit)
	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x1f", 6)
		if len(parts) < 6 {
			continue
		}
		for i, p := range parts {
			parts[i], _ = analysis.Visible(p, nil)
		}
		unix, _ := strconv.ParseInt(parts[3], 10, 64)
		parents := strings.Fields(parts[4])
		commits = append(commits, RecentCommit{
			SHA:      parts[0],
			ShortSHA: parts[1],
			Author:   parts[2],
			Date:     time.Unix(unix, 0),
			Merge:    len(parents) > 1,
			Subject:  parts[5],
		})
	}
	return commits, nil
}
