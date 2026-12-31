package tui_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mpangrazzi/r3/internal/apptest"
)

func TestSingleCommitDeepDiveWorksOfflineWithoutGH(t *testing.T) {
	h := apptest.New(t, widgets)
	// Make gh fail completely: single-commit deep dive must not touch GitHub at all.
	h.Reply("gh", apptest.Reply{Args: []string{"auth", "status"}, Code: 1})

	// Create a local commit in the clone.
	if err := os.WriteFile(filepath.Join(h.Clone, "widget/size.go"), []byte("package widget\n\nfunc Small() int {\n\treturn 42\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", "widget/size.go"},
		{"-c", "user.name=Alice", "-c", "user.email=alice@example.com", "commit", "-m", "Bump Small widget return value"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = h.Clone
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	s := h.OpenMap("HEAD", 120, 32)
	fr := s.Frame()
	checkSize(t, "commit-map", fr, 120, 32)
	expect(t, fr, []string{"commit ", "Bump Small widget return value", "PR Map", "1. widget"}, nil)
	if len(h.Calls("gh")) != 0 {
		t.Errorf("single commit review called gh: %+v", h.Calls("gh"))
	}

	// Switch to Diff and verify the commit's diff renders and PR-only writes are guarded.
	s.Keys("tab", "l", "l")
	fr2 := s.Frame()
	checkSize(t, "commit-diff", fr2, 120, 32)
	expect(t, fr2, []string{"▌+     return 42", "▌-     return 1"}, nil)

	s.Keys("P")
	expect(t, s.Frame(), []string{"read-only commit view"}, nil)
}

func TestMainScreenCommitsTabOpensLocalCommit(t *testing.T) {
	h := apptest.New(t, widgets)
	if err := os.WriteFile(filepath.Join(h.Clone, "widget/size.go"), []byte("package widget\n\nfunc Small() int {\n\treturn 77\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", "widget/size.go"},
		{"-c", "user.name=Alice", "-c", "user.email=alice@example.com", "commit", "-m", "Commit tab test subject"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = h.Clone
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	in := h.StartInbox(120, 30)
	in.Settle()
	in.Keys("tab")
	fr := in.Frame()
	checkSize(t, "commits-tab", fr, 120, 30)
	expect(t, fr, []string{"Recent Commits", "Commit tab test subject"}, nil)

	in.Keys("enter")
	in.Settle()
	expect(t, in.Frame(), []string{"commit ", "Commit tab test subject", "PR Map"}, nil)
}

// stacked is #11 on top of #10, both open.
func stacked(t *testing.T) *apptest.Harness {
	t.Helper()
	pr := widgets
	pr.Number = 11
	pr.Title = "Part 2: Add Large"
	h := apptest.New(t, pr)

	// #11 and #10 come with the open PRs that make up their stack.
	open := []map[string]any{
		{"number": 9, "title": "Fork main", "baseRefName": "main", "headRefName": "main", "isCrossRepository": true},
		{"number": 10, "title": "Part 1: Base", "baseRefName": "main", "headRefName": "feat/p1"},
		{"number": 11, "title": "Part 2: Add Large", "baseRefName": "feat/p1", "headRefName": "feat/p2"},
		{"number": 12, "title": "Part 3: Followup", "baseRefName": "feat/p2", "headRefName": "feat/p3"},
	}
	node := func(n int, title, base, head, sha string) map[string]any {
		return map[string]any{"number": n, "title": title, "author": map[string]any{"login": "octocat"}, "additions": 4, "changedFiles": 1,
			"baseRefName": base, "headRefName": head, "headRefOid": sha,
			"headRepository": map[string]any{"nameWithOwner": "acme/widgets", "owner": map[string]any{"__typename": "User"}}}
	}
	h.Reply("gh", apptest.Reply{Args: apptest.MetaArgs(11), Stdout: apptest.PRReply("WRITE", node(11, "Part 2: Add Large", "feat/p1", "feat/p2", "deadbeef"), open)})
	h.Reply("gh", apptest.Reply{Args: apptest.MetaArgs(10), Stdout: apptest.PRReply("WRITE", node(10, "Part 1: Base", "main", "feat/p1", "cafebabe"), open)})

	// Create refs/heads/feat/p1 and refs/pull/10/head in origin so Checkout succeeds for both PRs.
	for _, args := range [][]string{
		{"fetch", "origin", "refs/pull/11/head"},
		{"push", "origin", "HEAD:refs/heads/feat/p1", "FETCH_HEAD:refs/pull/10/head"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = h.Clone
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	return h
}

func TestStackedPRsShowStackBarAndSwitchWithBraces(t *testing.T) {
	s := stacked(t).OpenMap("11", 120, 32)
	fr := s.Frame()
	checkSize(t, "stack-map", fr, 120, 32)
	// #9 comes from a fork whose branch is also called main: it is not #10's parent.
	expect(t, fr, []string{"STACK 2/3", "#10 Part 1: Base", "#11 Part 2: Add Large", "#12 Part 3: Followup"}, []string{"Fork main"})

	// Switch down-stack to #10 with '{'.
	s.Keys("{")
	s.Settle()
	fr2 := s.Frame()
	checkSize(t, "stack-switched", fr2, 120, 32)
	expect(t, fr2, []string{"STACK 1/3", "#10 Part 1: Base"}, nil)
}

func TestStaleCommitWorktreesArePrunedAtLaunch(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.OpenMap("HEAD", 120, 32)
	s.Close()
	wts, err := filepath.Glob(cacheDir(t, "worktrees", "*", "*", "commit-*"))
	if err != nil || len(wts) != 1 {
		t.Fatalf("commit review made worktrees %v (%v), want one", wts, err)
	}

	in := h.StartInbox(120, 30)
	in.Settle()
	if _, err := os.Stat(wts[0]); err != nil {
		t.Fatalf("a commit worktree opened just now was pruned: %v", err)
	}
	in.Close()

	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(wts[0], old, old); err != nil {
		t.Fatal(err)
	}
	in = h.StartInbox(120, 30)
	in.Settle()
	if _, err := os.Stat(wts[0]); !os.IsNotExist(err) {
		t.Errorf("a commit worktree unopened for two days survived launch: %v", err)
	}
	if out := h.Git(h.Clone, "worktree", "list"); strings.Contains(out, "commit-") {
		t.Errorf("git still lists the pruned worktree:\n%s", out)
	}
}

func TestThreeDotRangeReviewsOnlyWhatTheBranchAdded(t *testing.T) {
	h := apptest.New(t, widgets)
	commit := func(file, body, msg string) {
		if err := os.WriteFile(filepath.Join(h.Clone, file), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		h.Git(h.Clone, "add", file)
		h.Git(h.Clone, "-c", "user.name=A", "-c", "user.email=a@x", "commit", "-qm", msg)
	}
	h.Git(h.Clone, "checkout", "-qb", "feature")
	commit("widget/size.go", "package widget\n\nfunc Small() int {\n\treturn 7\n}\n", "feature work")
	h.Git(h.Clone, "checkout", "-q", "-")
	commit("mainonly.go", "package main\n\nfunc MainOnly() {}\n", "main moved on")

	s := h.OpenMap("HEAD...feature", 120, 32)
	s.Keys("tab", "l", "l")
	expect(t, s.Frame(), []string{"▌+     return 7"}, []string{"mainonly.go", "MainOnly"})
}
