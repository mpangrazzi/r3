package app_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
)

func TestParseRemotePR(t *testing.T) {
	for _, tc := range []struct {
		arg         string
		owner, name string
		num         int
		ok          bool
	}{
		{"https://github.com/acme/widgets/pull/7", "acme", "widgets", 7, true},
		{"https://github.com/acme/widgets.git/pull/7", "acme", "widgets", 7, true},
		{"https://github.com/acme/widgets/pull/7/", "acme", "widgets", 7, true},
		{"https://github.com/acme/widgets/pull/7/files", "acme", "widgets", 7, true},
		{"https://github.com/acme/widgets/pull/7/commits", "acme", "widgets", 7, true},
		{"https://github.com/acme/widgets/pull/7?tab=files", "acme", "widgets", 7, true},
		{"https://github.com/acme/widgets/pull/7#discussion_r123", "acme", "widgets", 7, true},
		{"https://github.com/acme-org/my_repo.js/pull/42", "acme-org", "my_repo.js", 42, true},
		{"acme/widgets#7", "acme", "widgets", 7, true},
		{"acme-org/my_repo.js#42", "acme-org", "my_repo.js", 42, true},
		{"../etc/repo#1", "", "", 0, false},
		{"acme/../repo#1", "", "", 0, false},
		{"./repo#1", "", "", 0, false},
		{"acme/.#1", "", "", 0, false},
		{"-bad/repo#1", "", "", 0, false},
		{"acme/-bad#1", "", "", 0, false},
		{"a/b/c#1", "", "", 0, false},
		{"acme/widgets#0", "", "", 0, false},
		{"acme/widgets#-1", "", "", 0, false},
		{"acme/widgets#abc", "", "", 0, false},
		{"acme/wi dgets#1", "", "", 0, false},
		{"acme/widgets#1\n", "", "", 0, false},
		{"https://github.com/a/b/issues/1", "", "", 0, false},
		{"https://github.com/a/b/pull/0", "", "", 0, false},
		{"https://github.com/a/b/pull/1abc", "", "", 0, false},
		{"https://github.com/acme/.git/pull/7", "", "", 0, false},
		{"https://github.com/../b/pull/1", "", "", 0, false},
		{"https://github.com/-a/b/pull/1", "", "", 0, false},
		{"https://gitlab.com/a/b/pull/1", "", "", 0, false},
		{"http://github.com/a/b/pull/1", "", "", 0, false},
		{"7", "", "", 0, false},
		{"", "", "", 0, false},
	} {
		owner, name, num, ok := app.ParseRemotePR(tc.arg)
		if owner != tc.owner || name != tc.name || num != tc.num || ok != tc.ok {
			t.Errorf("ParseRemotePR(%q) = (%q, %q, %d, %v), want (%q, %q, %d, %v)",
				tc.arg, owner, name, num, ok, tc.owner, tc.name, tc.num, tc.ok)
		}
	}
}

func TestOpenCachedRejectsInvalidNames(t *testing.T) {
	for _, tc := range [][2]string{
		{"../etc", "widgets"},
		{"acme", ".."},
		{"-bad", "widgets"},
		{"acme", "a/b"},
		{".", "widgets"},
		{"acme", ""},
	} {
		if _, err := repo.OpenCached(tc[0], tc[1]); err == nil {
			t.Errorf("OpenCached(%q, %q) succeeded, want error", tc[0], tc[1])
		}
	}
}

func TestRemotePROpensCachesAndIsolatesRepos(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	bin := filepath.Join(root, "bin")
	ghLog := filepath.Join(root, "gh.log")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	gitconfig := filepath.Join(root, "gitconfig")
	if err := os.WriteFile(gitconfig, []byte("[url \"file://"+root+"/\"]\n\tinsteadOf = https://github.com/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ghScript := fmt.Sprintf(`#!/bin/sh
printf '%%s\n' "$*" >> %q
if echo "$*" | grep -q 'number=7'; then
  printf '%%s\n' '{"data":{"repository":{"viewerPermission":"READ","pullRequest":{"number":7,"title":"Add Large","body":"","author":{"login":"octocat"},"additions":3,"deletions":0,"changedFiles":1,"baseRefName":"main","headRefName":"feat","headRefOid":"HEAD","isCrossRepository":false,"headRepository":{"nameWithOwner":"acme/widgets","owner":{"__typename":"User"}}},"pullRequests":{"nodes":[]}}}}'
  exit 0
fi
if echo "$*" | grep -q 'number=9'; then
  printf '%%s\n' '{"data":{"repository":{"viewerPermission":"READ","pullRequest":{"number":9,"title":"Add Thing","body":"","author":{"login":"octocat"},"additions":3,"deletions":0,"changedFiles":1,"baseRefName":"main","headRefName":"feat","headRefOid":"HEAD","isCrossRepository":false,"headRepository":{"nameWithOwner":"other/thing","owner":{"__typename":"User"}}},"pullRequests":{"nodes":[]}}}}'
  exit 0
fi
exit 1
`, ghLog)
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(ghScript), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", gitconfig)
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	gitRun := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	initOrigin := func(owner, name, file, base, head string, prNum, extraMain int) string {
		origin := filepath.Join(root, owner, name+".git")
		src := filepath.Join(root, owner+"-"+name+"-src")
		gitRun(root, "init", "-q", "--bare", "-b", "main", origin)
		gitRun(root, "init", "-q", "-b", "main", src)
		if err := os.WriteFile(filepath.Join(src, file), []byte(base), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRun(src, "add", "-A")
		gitRun(src, "commit", "-q", "-m", "base")
		gitRun(src, "checkout", "-q", "-b", "feat")
		if err := os.WriteFile(filepath.Join(src, file), []byte(head), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRun(src, "add", "-A")
		gitRun(src, "commit", "-q", "-m", "feat")
		gitRun(src, "push", "-q", origin, fmt.Sprintf("HEAD:refs/pull/%d/head", prNum))
		gitRun(src, "checkout", "-q", "main")
		for i := range extraMain {
			gitRun(src, "commit", "-q", "--allow-empty", "-m", fmt.Sprintf("main %d", i))
		}
		gitRun(src, "push", "-q", origin, "main")
		return origin
	}

	widgetsOrigin := initOrigin("acme", "widgets", "widget.go",
		"package widget\n\nfunc Small() int { return 1 }\n",
		"package widget\n\nfunc Small() int { return 1 }\n\nfunc Large() int { return 99 }\n",
		7, 0)
	initOrigin("other", "thing", "thing.go",
		"package thing\n\nfunc A() int { return 1 }\n",
		"package thing\n\nfunc A() int { return 1 }\n\nfunc B() int { return 2 }\n",
		9, 55)

	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}

	r, pr, _, cached, err := app.OpenPR(t.TempDir(), "https://github.com/acme/widgets/pull/7")
	if err != nil {
		t.Fatalf("OpenPR URL outside clone: %v", err)
	}
	if cached {
		t.Fatal("first open unexpectedly hit cache")
	}
	wantWidgetsBare := filepath.Join(cache, "r3", "clones", "acme", "widgets.git")
	if !r.Bare || r.Dir != wantWidgetsBare {
		t.Fatalf("got Bare=%v Dir=%q, want Bare=true Dir=%q", r.Bare, r.Dir, wantWidgetsBare)
	}
	cmd := exec.Command("git", "config", "--local", "--get-all", "credential.https://github.com.helper")
	cmd.Dir = r.Dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git config --get-all: %v\n%s", err, out)
	}
	wantHelpers := []string{"", "!gh auth git-credential"}
	if got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n"); !reflect.DeepEqual(got, wantHelpers) {
		t.Fatalf("credential helpers = %q, want %q", got, wantHelpers)
	}
	wt, err := app.CheckoutPR(r, pr)
	if err != nil {
		t.Fatalf("CheckoutPR bare: %v", err)
	}
	if body, err := os.ReadFile(filepath.Join(wt.Path, "widget.go")); err != nil || !strings.Contains(string(body), "func Large()") {
		t.Fatalf("worktree missing PR head: %q, %v", body, err)
	}
	_, pass, err := app.LoadReview(r, wt)
	if err != nil {
		t.Fatalf("LoadReview: %v", err)
	}
	rev := pass()
	if rev == nil || len(rev.Changes) == 0 {
		t.Fatalf("expected non-empty Review, got %+v", rev)
	}

	if err := os.Remove(ghLog); err != nil {
		t.Fatal(err)
	}
	r2, pr2, wt2, cached2, err := app.OpenPR(t.TempDir(), "acme/widgets#7")
	if err != nil {
		t.Fatalf("OpenPR shorthand reopen: %v", err)
	}
	if !cached2 || !r2.Bare || pr2.Number != 7 || wt2.Path != wt.Path {
		t.Fatalf("reopen got cached=%v bare=%v pr=%d wt=%q, want cached=true bare=true pr=7 wt=%q",
			cached2, r2.Bare, pr2.Number, wt2.Path, wt.Path)
	}
	if _, err := os.Stat(ghLog); !os.IsNotExist(err) {
		b, _ := os.ReadFile(ghLog)
		t.Fatalf("cached reopen invoked gh:\n%s", b)
	}

	widgetsClone := filepath.Join(root, "clone-widgets")
	gitRun(root, "clone", "-q", widgetsOrigin, widgetsClone)
	gitRun(widgetsClone, "remote", "set-url", "origin", "https://github.com/acme/widgets.git")
	widgetsHead := gitRun(widgetsClone, "rev-parse", "HEAD")

	rOther, prOther, _, cachedOther, err := app.OpenPR(widgetsClone, "other/thing#9")
	if err != nil {
		t.Fatalf("OpenPR other/thing inside widgets clone: %v", err)
	}
	wantOtherBare := filepath.Join(cache, "r3", "clones", "other", "thing.git")
	if cachedOther || !rOther.Bare || rOther.Dir != wantOtherBare {
		t.Fatalf("got cached=%v Bare=%v Dir=%q, want false true %q", cachedOther, rOther.Bare, rOther.Dir, wantOtherBare)
	}
	wtOther, err := app.CheckoutPR(rOther, prOther)
	if err != nil {
		t.Fatalf("CheckoutPR other/thing (merge-base older than depth 50): %v", err)
	}
	if !strings.Contains(wtOther.Note, "deepened history") {
		t.Fatalf("expected shallow deepen note, got %q", wtOther.Note)
	}
	if body, err := os.ReadFile(filepath.Join(wtOther.Path, "thing.go")); err != nil || !strings.Contains(string(body), "func B()") {
		t.Fatalf("other/thing worktree missing PR head: %q, %v", body, err)
	}
	if n := strings.Count(gitRun(widgetsClone, "worktree", "list", "--porcelain"), "worktree "); n != 1 {
		t.Fatalf("widgets clone gained worktrees: %d", n)
	}
	if got := gitRun(widgetsClone, "rev-parse", "HEAD"); got != widgetsHead {
		t.Fatalf("widgets clone HEAD moved from %s to %s", widgetsHead, got)
	}

	rLocal, _, _, _, err := app.OpenPR(widgetsClone, "https://github.com/acme/widgets/pull/7")
	if err != nil {
		t.Fatalf("OpenPR matching local clone URL: %v", err)
	}
	if rLocal.Bare {
		t.Fatalf("expected matching local clone fast path, got bare repo %q", rLocal.Dir)
	}

	if err := os.Remove(ghLog); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if _, _, _, _, err := app.OpenPR(widgetsClone, "https://github.com/acme/widgets/issues/7"); err == nil || !strings.Contains(err.Error(), "invalid GitHub PR URL") {
		t.Fatalf("malformed GitHub URL got err=%v, want invalid GitHub PR URL", err)
	}
	if _, err := os.Stat(ghLog); !os.IsNotExist(err) {
		t.Fatalf("malformed GitHub URL invoked gh")
	}
}

func TestBareRepoSecondPRPreservesFirstMergeBase(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	gitconfig := filepath.Join(root, "gitconfig")
	if err := os.WriteFile(gitconfig, []byte("[url \"file://"+root+"/\"]\n\tinsteadOf = https://github.com/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", gitconfig)
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")

	gitRun := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	origin := filepath.Join(root, "acme", "deep.git")
	src := filepath.Join(root, "src")
	gitRun(root, "init", "-q", "--bare", "-b", "main", origin)
	gitRun(root, "init", "-q", "-b", "main", src)
	if err := os.WriteFile(filepath.Join(src, "f.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(src, "add", "-A")
	gitRun(src, "commit", "-q", "-m", "base")
	gitRun(src, "checkout", "-q", "-b", "pr1")
	if err := os.WriteFile(filepath.Join(src, "f.txt"), []byte("pr1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(src, "add", "-A")
	gitRun(src, "commit", "-q", "-m", "pr1")
	gitRun(src, "push", "-q", origin, "HEAD:refs/pull/1/head")
	gitRun(src, "checkout", "-q", "main")
	for i := range 55 {
		gitRun(src, "commit", "-q", "--allow-empty", "-m", fmt.Sprintf("main %d", i))
	}
	gitRun(src, "checkout", "-q", "-b", "pr2")
	gitRun(src, "commit", "-q", "--allow-empty", "-m", "pr2")
	gitRun(src, "push", "-q", origin, "HEAD:refs/pull/2/head")
	gitRun(src, "checkout", "-q", "main")
	gitRun(src, "push", "-q", origin, "main")

	bare, err := repo.OpenCached("acme", "deep")
	if err != nil {
		t.Fatal(err)
	}
	wt1, err := app.CheckoutPR(bare, github.PR{Number: 1, BaseRef: "main"})
	if err != nil {
		t.Fatalf("CheckoutPR #1: %v", err)
	}
	if !strings.Contains(wt1.Note, "deepened history") {
		t.Fatalf("expected PR #1 deepen note, got %q", wt1.Note)
	}
	if _, err := app.CheckoutPR(bare, github.PR{Number: 2, BaseRef: "main"}); err != nil {
		t.Fatalf("CheckoutPR #2: %v", err)
	}
	if got := gitRun(bare.Dir, "merge-base", "refs/r3/pull/1/base", "refs/r3/pull/1/head"); got != wt1.Base {
		t.Fatalf("PR #1 merge-base after PR #2 checkout = %q, want %q", got, wt1.Base)
	}
}
