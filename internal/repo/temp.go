package repo

import (
	"os"
	"path/filepath"
)

// TempWorktree checks rev out, detached, in a throwaway worktree in r3's
// cache, and returns its path and the function that removes it.
// ponytail: the smallest helper Bench needs; fold into the shared temporary-worktree code if another ticket lands one.
func (r *Repo) TempWorktree(rev string) (string, func(), error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", nil, err
	}
	root := filepath.Join(cache, "r3", "tmp")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", nil, err
	}
	path, err := os.MkdirTemp(root, "wt-")
	if err != nil {
		return "", nil, err
	}
	if _, err := git(r.Dir, "worktree", "add", "--quiet", "--detach", path, rev); err != nil {
		os.RemoveAll(path)
		return "", nil, err
	}
	return path, func() {
		git(r.Dir, "worktree", "remove", "--force", path)
		os.RemoveAll(path)
	}, nil
}
