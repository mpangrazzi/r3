package tui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

// diffBeforeWorktree opens PR 7 for the first time and stops as soon as its
// diff shows, by file, with the worktree still to be made.
func diffBeforeWorktree(t *testing.T, h *apptest.Harness) *apptest.Screen {
	t.Helper()
	s, err := h.Start("7", 160, 40)
	if err != nil {
		t.Fatal(err)
	}
	for !strings.Contains(s.Frame(), "2 Code Areas") {
		if !s.Step() {
			t.Fatalf("the diff never showed:\n%s", s.Frame())
		}
		if made := worktrees(t, h); len(made) > 0 {
			t.Fatalf("the worktree %v came before the diff:\n%s", made, s.Frame())
		}
	}
	return s
}

func worktrees(t *testing.T, h *apptest.Harness) []string {
	t.Helper()
	made, err := filepath.Glob(filepath.Join(h.Home, "Library/Caches/r3/worktrees/acme/widgets/*"))
	if err != nil {
		t.Fatal(err)
	}
	linux, _ := filepath.Glob(filepath.Join(h.Home, ".cache/r3/worktrees/acme/widgets/*"))
	return append(made, linux...)
}

func TestTheDiffShowsBeforeTheWorktreeAndNothingRunsUntilItIsThere(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Fake("golangci-lint")
	h.Fake("go")
	h.Reply("claude", apptest.Reply{Stdout: `{"subtype":"success","structured_output":{"findings":[]}}`})
	// Without the guards these would find the linter's config and the tests of
	// the Reviewer's own checkout.
	t.Chdir(h.Clone)
	for name, body := range map[string]string{".golangci.yml": "", "widget/size_test.go": "package widget\n\nfunc TestLarge(t *testing.T) { Large() }\n"} {
		if err := os.WriteFile(filepath.Join(h.Clone, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := diffBeforeWorktree(t, h)
	expect(t, s.Frame(), []string{"making the worktree…"}, nil)

	quiet := func(key string) {
		t.Helper()
		for _, tool := range []string{"claude", "golangci-lint", "go"} {
			for _, c := range h.Calls(tool) {
				if tool != "claude" || c.Args[0] == "-p" {
					t.Fatalf("%s ran %s %q in %s without a worktree", key, tool, c.Args, c.Dir)
				}
			}
		}
	}
	s.Keys("tab", "l")
	for _, k := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "e"} {
		s.Keys(k)
		expect(t, s.Frame(), []string{"worktree is not ready yet"}, nil)
		quiet(k)
	}
	s.Keys("g", "g")
	expect(t, s.Frame(), []string{"worktree is not ready yet"}, []string{"is writing the Overview"})
	quiet("g g")

	s.Settle()
	expect(t, s.Frame(), nil, []string{"making the worktree"})
	s.Keys("1")
	calls := h.Calls("claude")
	made := worktrees(t, h)
	if len(calls) == 0 || len(made) != 1 || !strings.HasSuffix(calls[len(calls)-1].Dir, strings.TrimPrefix(made[0], "/private")) {
		t.Errorf("Explain did not run in the worktree %v: %+v", made, calls)
	}
}

func TestAWorktreeThatCannotBeMadeLeavesTheReview(t *testing.T) {
	h := apptest.New(t, widgets)
	h.FailWorktree(true)
	s := h.Open("7", 200, 40)
	expect(t, s.Frame(), []string{"Large", "no worktree", "r3 could not make the PR's worktree", "No space left on device"}, []string{"Could not open"})
	s.Keys("l", "x", "1")
	expect(t, s.Frame(), []string{"1/2", "No space left on device"}, nil)

	// The next time, r3 tries again.
	h.FailWorktree(false)
	s = h.Open("7", 200, 40)
	expect(t, s.Frame(), []string{"Large"}, []string{"worktree"})
}
