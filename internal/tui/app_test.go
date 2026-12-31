package tui_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/apptest"
)

var widgets = apptest.PR{
	Number: 7,
	Title:  "Add widget sizes",
	Author: "octocat",
	Base: map[string]string{
		"widget/size.go": "package widget\n\nfunc Small() int {\n\treturn 1\n}\n",
		"README.md":      "# widgets\n",
	},
	Head: map[string]string{
		"widget/size.go": "package widget\n\nfunc Small() int {\n\treturn 1\n}\n\nfunc Large() int {\n\treturn 99\n}\n",
		"README.md":      "# widgets\n\nNow with sizes.\n",
	},
}

func TestMetadataShowsWhileHeadIsFetched(t *testing.T) {
	h := apptest.New(t, widgets)

	s, err := h.Start("7", 100, 30)
	if err != nil {
		t.Fatal(err)
	}

	f := s.Frame()
	for _, want := range []string{"#7 Add widget sizes", "@octocat", "+6 -0", "2 files", "Fetching pull/7/head"} {
		if !strings.Contains(f, want) {
			t.Errorf("loading frame lacks %q:\n%s", want, f)
		}
	}
	if !calledPrefix(h.Calls("gh"), apptest.MetaArgs(7)...) {
		t.Errorf("no PR metadata call; gh calls: %v", h.Calls("gh"))
	}
}

func TestNavigateThemesAndChangesByKeys(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 100, 30)

	expect(t, s.Frame(), []string{"▾ widget", "Large", "▸ (root)"}, []string{"README.md:1"})

	s.Keys("l", "l")
	expect(t, s.Frame(), []string{"▾ widget", "Large", "▌+ func Large() int {", "▌+     return 99", "widget/size.go · added"}, nil)

	s.Keys("j", "j")
	expect(t, s.Frame(), []string{"│      Large", "▌+ func Large() int {", "▶"}, nil)

	s.Keys("h", "h", "h")
	expect(t, s.Frame(), []string{"▸ widget"}, []string{"│      Large"})

	gh := h.Calls("gh")
	if len(gh) != 2 || !calledPrefix(gh, apptest.MetaArgs(7)...) {
		t.Errorf("want exactly one PR query (metadata, push access, stack) and the thread fetch, got %v", gh)
	}
}

func TestHeadIsCheckedOutInACachedWorktreeAndReused(t *testing.T) {
	h := apptest.New(t, widgets)
	userHead := h.Git(h.Clone, "rev-parse", "HEAD")

	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	headFile := filepath.Join(cache, "r3", "worktrees", "acme", "widgets", "7", "widget", "size.go")
	for range 2 {
		h.Open("7", 100, 30)
		got, err := os.ReadFile(headFile)
		if err != nil || string(got) != widgets.Head["widget/size.go"] {
			t.Errorf("worktree does not hold the PR head: %q, %v", got, err)
		}
	}
	if n := strings.Count(h.Git(h.Clone, "worktree", "list", "--porcelain"), "worktree "); n != 2 {
		t.Errorf("want the clone plus one PR worktree, got %d worktrees", n)
	}
	if b := h.Git(h.Clone, "branch", "--show-current"); b != "main" {
		t.Errorf("user's branch changed to %q", b)
	}
	if st := h.Git(h.Clone, "status", "--porcelain"); st != "" {
		t.Errorf("user's working tree changed:\n%s", st)
	}
	if hd := h.Git(h.Clone, "rev-parse", "HEAD"); hd != userHead {
		t.Errorf("user's HEAD moved from %s to %s", userHead, hd)
	}
}

func TestSplitLayoutFillsTheTerminalExactly(t *testing.T) {
	pr := widgets
	pr.Head = map[string]string{
		"widget/size.go": widgets.Head["widget/size.go"] + "\n\t\t// " + strings.Repeat("a very long comment ", 20) + "\n\tvar ünïcode = \"日本語\"\n",
	}
	for _, size := range [][2]int{{100, 30}, {160, 45}} {
		h := apptest.New(t, pr)
		w, ht := size[0], size[1]
		s, err := h.Start("7", w, ht)
		if err != nil {
			t.Fatal(err)
		}
		checkSize(t, "loading", s.Frame(), w, ht)
		s.Settle()
		checkSize(t, "map", s.Frame(), w, ht)
		s.Keys("tab")
		checkSize(t, "tree", s.Frame(), w, ht)
		s.Keys("l", "j", "l")
		checkSize(t, "code", s.Frame(), w, ht)
		expect(t, s.Frame(), []string{"日本語", "a very long comment"}, nil)
	}
}

func TestOpensAPRByURL(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("https://github.com/acme/widgets/pull/7", 100, 30)
	expect(t, s.Frame(), []string{"#7 Add widget sizes", "Large"}, nil)
}

func TestOpensAPRByURLAndShorthandWithoutLocalClone(t *testing.T) {
	h := apptest.New(t, widgets)
	gitconfig := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(gitconfig, []byte("[url \"file://"+filepath.Dir(h.Clone)+"/\"]\n\tinsteadOf = https://github.com/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", gitconfig)

	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	bareHEAD := filepath.Join(cache, "r3", "clones", "acme", "widgets.git", "HEAD")

	for _, arg := range []string{"https://github.com/acme/widgets/pull/7", "acme/widgets#7"} {
		s, err := h.StartIn(t.TempDir(), arg, 100, 30)
		if err != nil {
			t.Fatalf("r3 %s outside clone: %v", arg, err)
		}
		s.Settle()
		s.Keys("tab")
		expect(t, s.Frame(), []string{"#7 Add widget sizes", "Large"}, nil)
		if _, err := os.Stat(bareHEAD); err != nil {
			t.Fatalf("cached bare clone missing for %s: %v", arg, err)
		}
	}
	if n := strings.Count(h.Git(h.Clone, "worktree", "list", "--porcelain"), "worktree "); n != 1 {
		t.Errorf("local clone should be untouched, got %d worktrees", n)
	}
}

func TestRefusesToOpen(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(h *apptest.Harness) (dir, arg string)
		want  string
	}{
		{"outside a clone", func(h *apptest.Harness) (string, string) { return t.TempDir(), "7" }, "not inside a git clone"},
		{"a malformed GitHub URL", func(h *apptest.Harness) (string, string) {
			return h.Clone, "https://github.com/acme/widgets/issues/7"
		}, "invalid GitHub PR URL"},
		{"without git", func(h *apptest.Harness) (string, string) { h.Remove("git"); return h.Clone, "7" }, "git is not installed. Fix: "},
		{"without gh", func(h *apptest.Harness) (string, string) { h.Remove("gh"); return h.Clone, "7" }, "gh is not installed. Fix: "},
		{"with gh logged out", func(h *apptest.Harness) (string, string) {
			h.Reply("gh", apptest.Reply{Args: []string{"auth", "status"}, Code: 1, Stderr: "You are not logged into any GitHub hosts."})
			h.Reply("gh", apptest.Reply{Args: apptest.MetaArgs(7), Code: 1})
			return h.Clone, "7"
		}, "Fix: gh auth login"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := apptest.New(t, widgets)
			dir, arg := tc.setup(h)
			_, err := h.StartIn(dir, arg, 100, 30)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("want an error containing %q, got %v", tc.want, err)
			}
			if tc.name != "with gh logged out" && calledPrefix(h.Calls("gh"), apptest.MetaArgs(7)...) {
				t.Error("fetched PR metadata despite refusing to open")
			}
		})
	}
}

func checkSize(t *testing.T, name, frame string, w, h int) {
	t.Helper()
	lines := strings.Split(frame, "\n")
	if len(lines) != h {
		t.Errorf("%s frame at %dx%d has %d lines:\n%s", name, w, h, len(lines), frame)
	}
	for i, l := range lines {
		if got := ansi.StringWidth(l); got != w {
			t.Errorf("%s frame at %dx%d: line %d is %d cells wide: %q", name, w, h, i, got, l)
		}
	}
}

func expect(t *testing.T, frame string, want, notWant []string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(frame, w) {
			t.Errorf("frame lacks %q:\n%s", w, frame)
		}
	}
	for _, w := range notWant {
		if strings.Contains(frame, w) {
			t.Errorf("frame has %q:\n%s", w, frame)
		}
	}
}

func calledPrefix(calls []apptest.Call, prefix ...string) bool {
	return slices.ContainsFunc(calls, func(c apptest.Call) bool {
		return len(c.Args) >= len(prefix) && slices.Equal(c.Args[:len(prefix)], prefix)
	})
}

// The Author of a PR writes its .gitattributes, so only the base's counts.
func TestAPRCannotFileItsOwnChangesAsNoise(t *testing.T) {
	h := apptest.New(t, apptest.PR{Number: 8,
		Base: map[string]string{"pay.txt": "limit 10\n", ".gitattributes": "*.lock linguist-generated\n"},
		Head: map[string]string{"pay.txt": "limit 10000\n", ".gitattributes": "*.lock linguist-generated\n*.txt linguist-generated\npay.txt linguist-vendored\n"},
	})
	s := h.Open("8", 100, 30)
	expect(t, s.Frame(), []string{"0/2 reviewed"}, []string{"Noise"})
}

func TestNoiseIsLastCollapsedWithSummaryAndFullDiffOnOneKey(t *testing.T) {
	h := apptest.New(t, apptest.PR{
		Number: 8, Title: "Bump",
		Base: map[string]string{"a/a.go": "package a\n", "go.sum": "x v1 h1:a\n", "gen.txt": "old\n", ".gitattributes": "gen.txt linguist-generated\n"},
		Head: map[string]string{
			"a/a.go":  "package a\n\nvar A = 1\n",
			"go.sum":  "x v1 h1:a\nx v2 h1:b\n",
			"gen.txt": "new\n",
		},
	})
	s := h.Open("8", 100, 30)

	expect(t, s.Frame(), []string{"▾ a", "▸ Noise  2", "0/1 reviewed · 2 Noise unread"}, nil)

	s.Keys("j", "j", "j", "l")
	expect(t, s.Frame(), []string{"▾ Noise", "go.sum · lockfile · modified +1 -0", "gen.txt · generated · modified +1 -1"}, []string{"▌+ new"})
	s.Keys("l", "l")
	expect(t, s.Frame(), []string{"press d for the full diff"}, []string{"▌+ new"})
	s.Keys("d")
	expect(t, s.Frame(), []string{"▌+ new"}, []string{"press d"})
	s.Keys("x")
	expect(t, s.Frame(), []string{"0/1 reviewed · 1 Noise unread"}, nil)
}
