package repo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionDirRefusesBareRepo(t *testing.T) {
	dir := t.TempDir()
	if _, err := git(dir, "init", "--bare", "--quiet"); err != nil {
		t.Fatal(err)
	}
	excludePath := filepath.Join(dir, "info", "exclude")
	before, beforeErr := os.ReadFile(excludePath)

	r := &Repo{Dir: dir, Owner: "acme", Name: "widgets", Bare: true}
	if got, err := r.SessionDir(7, "deep"); err == nil || got != "" || !strings.Contains(err.Error(), "local clone") {
		t.Fatalf("SessionDir on bare repo = (%q, %v), want error mentioning local clone", got, err)
	}
	if _, err := os.Stat(r.SessionsDir()); !os.IsNotExist(err) {
		t.Errorf("expected no %s directory on bare repo, stat err=%v", r.SessionsDir(), err)
	}
	after, afterErr := os.ReadFile(excludePath)
	if (beforeErr == nil) != (afterErr == nil) || string(before) != string(after) {
		t.Errorf("bare SessionDir modified info/exclude: (%q, %v) -> (%q, %v)", before, beforeErr, after, afterErr)
	}
}

// One PR open from two clones shares one worktree folder: a head only the
// second clone has still gets there.
func TestAWorktreeOfAnotherCloneMovesToANewHead(t *testing.T) {
	home := t.TempDir()
	for k, v := range map[string]string{"HOME": home, "XDG_CACHE_HOME": "", "GIT_CONFIG_NOSYSTEM": "1", "GIT_AUTHOR_NAME": "f", "GIT_AUTHOR_EMAIL": "f@f", "GIT_COMMITTER_NAME": "f", "GIT_COMMITTER_EMAIL": "f@f"} {
		t.Setenv(k, v)
	}
	run := func(dir string, args ...string) string {
		t.Helper()
		out, err := git(dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	one, two := filepath.Join(home, "one"), filepath.Join(home, "two")
	run(home, "init", "-q", one)
	add := func(dir string) Worktree {
		run(dir, "commit", "-q", "--allow-empty", "-m", "c")
		run(dir, "update-ref", "refs/r3/pull/7/head", "HEAD")
		return Worktree{Head: run(dir, "rev-parse", "HEAD")}
	}
	w := add(one)
	run(home, "clone", "-q", one, two)
	if _, err := (&Repo{Dir: one, Owner: "acme", Name: "widgets"}).AddWorktree(7, w); err != nil {
		t.Fatal(err)
	}
	w = add(two)
	got, err := (&Repo{Dir: two, Owner: "acme", Name: "widgets"}).AddWorktree(7, w)
	if err != nil {
		t.Fatal(err)
	}
	if head := run(got.Path, "rev-parse", "HEAD"); head != w.Head {
		t.Errorf("the worktree is at %s, want %s", head, w.Head)
	}

	// Two r3s opening one PR at the same moment both get the worktree.
	errs, head := make(chan error), run(one, "rev-parse", "HEAD")
	for _, dir := range []string{one, two} {
		go func() {
			errs <- (&Repo{Dir: dir}).checkoutDetached(filepath.Join(home, "both"), head)
		}()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}
