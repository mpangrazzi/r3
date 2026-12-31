package app_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/repo"
)

func TestFixesMatchesGitShowForTextEmptyAndBinaryCommits(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "HOME="+dir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	run("init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "a.txt")
	run("-c", "user.name=f", "-c", "user.email=f@f", "commit", "-q", "-m", "base")
	run("branch", "main")
	run("checkout", "-q", "--detach")

	if fs, err := repo.Fixes(dir); err != nil || len(fs) != 0 {
		t.Fatalf("no local commits: got %+v, err=%v", fs, err)
	}

	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "a.txt")
	run("-c", "user.name=f", "-c", "user.email=f@f", "commit", "-q", "-m", "Fix 1: update text")
	sha1 := strings.TrimSpace(run("rev-parse", "HEAD"))

	run("-c", "user.name=f", "-c", "user.email=f@f", "commit", "-q", "--allow-empty", "-m", "Fix 2: empty note")
	sha2 := strings.TrimSpace(run("rev-parse", "HEAD"))

	bin := make([]byte, 256)
	for i := range bin {
		bin[i] = byte(i)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.bin"), bin, 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "b.bin")
	run("-c", "user.name=f", "-c", "user.email=f@f", "commit", "-q", "-m", "Fix 3: add binary")
	sha3 := strings.TrimSpace(run("rev-parse", "HEAD"))

	want := []repo.Fix{
		{Subject: "Fix 1: update text", Patch: run("show", "--format=", "--binary", "-U3", "--no-textconv", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", sha1)},
		{Subject: "Fix 2: empty note", Patch: run("show", "--format=", "--binary", "-U3", "--no-textconv", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", sha2)},
		{Subject: "Fix 3: add binary", Patch: run("show", "--format=", "--binary", "-U3", "--no-textconv", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", sha3)},
	}
	got, err := repo.Fixes(dir)
	if err != nil {
		t.Fatalf("Fixes: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Fixes mismatch:\n got %+v\nwant %+v", got, want)
	}
}
