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
