package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mpangrazzi/r3/internal/repo"
	"github.com/mpangrazzi/r3/internal/store"
)

func initTestRepo(t *testing.T, base, head map[string]string) (*repo.Repo, repo.Worktree) {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "HOME="+dir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(m map[string]string) {
		for name, body := range m {
			p := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	run("init", "-q")
	write(base)
	run("add", "-A")
	run("-c", "user.name=f", "-c", "user.email=f@f", "commit", "-q", "-m", "base")
	baseSHA := run("rev-parse", "HEAD")
	write(head)
	run("add", "-A")
	run("-c", "user.name=f", "-c", "user.email=f@f", "commit", "-q", "-m", "head")
	headSHA := run("rev-parse", "HEAD")
	return &repo.Repo{Dir: dir, Owner: "acme", Name: "widgets"}, repo.Worktree{Path: dir, Base: baseSHA, Head: headSHA}
}

func TestLoadReviewGobCacheRoundTripAndHit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)

	r, wt := initTestRepo(t,
		map[string]string{
			"auth/login.go": "package auth\n\nfunc Login(user string) bool {\n\treturn user != \"\"\n}\n",
			"pkg/call.go":   "package pkg\n\nfunc Run() bool {\n\treturn false\n}\n",
		},
		map[string]string{
			"auth/login.go": "package auth\n\nfunc Login(user, pass string) bool {\n\treturn user != \"\" && pass != \"\"\n}\n",
			"pkg/call.go":   "package pkg\n\nfunc Run() bool {\n\treturn Login(\"a\", \"b\")\n}\n",
		},
	)

	hunks, pass, err := LoadReview(r, wt)
	if err != nil {
		t.Fatalf("cold LoadReview: %v", err)
	}
	if hunks == nil || pass == nil {
		t.Fatalf("cold LoadReview returned hunks=%v pass=%v, want non-nil both", hunks, pass)
	}
	want := pass()
	if len(want.Changes) == 0 || len(want.Themes) == 0 {
		t.Fatalf("unexpected empty review: %+v", want)
	}

	path, err := reviewCachePath(r, wt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected cache file %s to exist: %v", path, err)
	}

	if err := os.RemoveAll(r.Dir); err != nil {
		t.Fatal(err)
	}
	got, pass2, err := LoadReview(r, wt)
	if err != nil {
		t.Fatalf("warm LoadReview: %v", err)
	}
	if pass2 != nil {
		t.Fatalf("warm LoadReview returned non-nil SymbolPass")
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("gob round-trip mismatch:\n got %+v\nwant %+v", got, want)
	}
}

func TestLoadReviewCacheVersionAndCorruptionFallback(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)

	r, wt := initTestRepo(t,
		map[string]string{"a.go": "package a\n\nfunc F() int { return 1 }\n"},
		map[string]string{"a.go": "package a\n\nfunc F() int { return 2 }\n"},
	)
	path, err := reviewCachePath(r, wt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, pass, err := LoadReview(r, wt)
	if err != nil || pass == nil {
		t.Fatalf("corrupt cache should fall back to cold load: pass=%v err=%v", pass, err)
	}
	_ = pass()

	if err := store.WriteGob(path, cachedReview{Version: reviewCacheVersion + 1, Review: nil}); err != nil {
		t.Fatal(err)
	}
	_, pass, err = LoadReview(r, wt)
	if err != nil || pass == nil {
		t.Fatalf("mismatched version should fall back to cold load: pass=%v err=%v", pass, err)
	}
	_ = pass()

	dir := filepath.Dir(path)
	oldSchema := filepath.Join(dir, "v0-old-hash.gob")
	oldFresh := filepath.Join(dir, "v1-expired-hash.gob")
	for _, p := range []string{oldSchema, oldFresh} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := time.Now().Add(-reviewCacheMaxAge - time.Hour)
	if err := os.Chtimes(oldFresh, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	pruneReviews(r, reviewCacheMaxAge)
	if _, err := os.Stat(oldSchema); !os.IsNotExist(err) {
		t.Errorf("expected old schema cache %s to be pruned", oldSchema)
	}
	if _, err := os.Stat(oldFresh); !os.IsNotExist(err) {
		t.Errorf("expected aged cache %s to be pruned", oldFresh)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("expected fresh current cache %s to remain: %v", path, err)
	}
}
