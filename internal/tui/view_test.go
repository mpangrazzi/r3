package tui_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mpangrazzi/r3/internal/apptest"
)

// inLarge opens the PR and enters the code of widget/size.go's Change.
func inLarge(h *apptest.Harness, w int) *apptest.Screen {
	s := h.Open("7", w, 40)
	s.Keys("l", "l")
	return s
}

func TestHelpListsEveryKeyAtBothWidths(t *testing.T) {
	for _, w := range []int{100, 180} {
		s := apptest.New(t, widgets)
		sc := s.Open("7", w, 100)
		sc.Keys("?")
		fr := sc.Frame()
		checkSize(t, "help", fr, w, 100)
		expect(t, fr, []string{"Keys", "side-by-side", "open the current line in $EDITOR", "search symbols", "command palette", "expand"}, []string{"Add widget sizes\n"})
		sc.Keys("esc")
		expect(t, sc.Frame(), []string{"▾ widget"}, []string{"Keys"})
	}
}

func TestPaletteFuzzyRunsACommand(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 100, 30)
	s.Keys(":")
	expect(t, s.Frame(), []string{": ▏", "search", "help"}, nil)
	s.Keys("h", "l")
	f := s.Frame()
	expect(t, f, []string{"help"}, []string{"side-by-side"})
	s.Keys("enter")
	expect(t, s.Frame(), []string{"Keys"}, nil)
}

func TestSideBySideNeedsWidth(t *testing.T) {
	h := apptest.New(t, widgets)
	s := inLarge(h, 100)
	s.Keys("s")
	expect(t, s.Frame(), []string{"side-by-side needs 160+ columns; this terminal has 100"}, []string{"│ ▌"})

	h = apptest.New(t, widgets)
	s = inLarge(h, 180)
	s.Keys("s")
	f := s.Frame()
	checkSize(t, "side", f, 180, 40)
	if !strings.Contains(f, "│") || strings.Contains(f, "▌+") {
		t.Errorf("not side by side:\n%s", f)
	}
	s.Keys("s")
	expect(t, s.Frame(), []string{"▌+     return 99"}, nil)
}

func TestSearchFindsSymbolPathAndDiffTextAndEscReturns(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 120, 30)
	before := s.Frame()
	for _, c := range []struct{ q, want string }{
		{"large", "▌+ func Large() int {"}, // symbol/diff text
		{"README", "README.md · modified"}, // path
		{"now with", "▌+ Now with sizes."}, // diff text
	} {
		s.Keys("/")
		for _, r := range c.q {
			s.Keys(string(r))
		}
		expect(t, s.Frame(), []string{"/" + c.q + "▏", c.want}, nil)
		s.Keys("esc")
		if s.Frame() != before {
			t.Errorf("esc after %q did not restore the prior position:\n%s", c.q, s.Frame())
		}
	}
}

func TestSearchNStepsThroughMatches(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 120, 30)
	s.Keys("/", "i", "z", "e", "enter")
	expect(t, s.Frame(), []string{"1/", "n/N next/prev"}, nil)
	expect(t, s.Frame(), []string{"widget/size.go · added"}, nil)
	s.Keys("n")
	expect(t, s.Frame(), []string{"2/2", "Now with sizes."}, nil)
	s.Keys("N")
	expect(t, s.Frame(), []string{"1/2", "widget/size.go · added"}, nil)
}

func fakeEditorCmd(t *testing.T, name, envVar, flags string) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "log")
	script := fmt.Sprintf("#!/bin/sh\necho \"$PWD $@\" > %s\n", log)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	val := name
	if flags != "" {
		val += " " + flags
	}
	t.Setenv("EDITOR", "")
	t.Setenv("VISUAL", "")
	t.Setenv(envVar, val)
	return log
}

func fakeEditor(t *testing.T) (log string) {
	return fakeEditorCmd(t, "fakeed", "EDITOR", "-w")
}

func TestOOpensEditorAtWorktreeFileAndLineAndTUIResumes(t *testing.T) {
	h := apptest.New(t, widgets)
	log := fakeEditor(t)
	s := inLarge(h, 120)
	s.Keys("o")
	got, err := os.ReadFile(log)
	if err != nil {
		t.Fatal("editor did not run:", err)
	}
	cache, _ := os.UserCacheDir()
	wt := filepath.Join(cache, "r3", "worktrees", "acme", "widgets", "7")
	if want := wt + " -w +6 widget/size.go\n"; string(got) != want {
		t.Errorf("editor ran as %q, want %q", got, want)
	}
	s.Keys("j", "j", "j")
	s.Keys("o")
	got, _ = os.ReadFile(log)
	if !strings.Contains(string(got), " +9 ") {
		t.Errorf("o in code did not use the line under the cursor: %q", got)
	}
	expect(t, s.Frame(), []string{"▌+ func Large() int {"}, nil)
}

func TestOWithoutEditorSaysSo(t *testing.T) {
	h := apptest.New(t, widgets)
	t.Setenv("EDITOR", "")
	t.Setenv("VISUAL", "")
	s := inLarge(h, 120)
	s.Keys("o")
	expect(t, s.Frame(), []string{"set $EDITOR"}, nil)
}

func TestOFormatsArgsPerEditorAndWorksFromTreeAndReview(t *testing.T) {
	pr := apptest.PR{
		Number: 7,
		Title:  "Edit line 6",
		Author: "octocat",
		Base: map[string]string{
			"a.go": "package a\n\nfunc F() int {\n\tx := 1\n\ty := 2\n\tz := 3\n\treturn x + y + z\n}\n",
		},
		Head: map[string]string{
			"a.go": "package a\n\nfunc F() int {\n\tx := 1\n\ty := 2\n\tz := 42\n\treturn x + y + z\n}\n",
		},
	}

	h := apptest.New(t, pr)
	cache, _ := os.UserCacheDir()
	wt := filepath.Join(cache, "r3", "worktrees", "acme", "widgets", "7")
	absFile := filepath.Join(wt, "a.go")

	cases := []struct {
		name   string
		envVar string
		bin    string
		want   string
		note   string
	}{
		{"cursor-gui", "EDITOR", "cursor", wt + " --goto " + absFile + ":6\n", "Opened a.go:6 in cursor"},
		{"zed-gui", "EDITOR", "zed", wt + " " + absFile + ":6\n", "Opened a.go:6 in zed"},
		{"goland-gui", "EDITOR", "goland", wt + " --line 6 " + absFile + "\n", "Opened a.go:6 in goland"},
		{"hx-terminal", "VISUAL", "hx", wt + " a.go:6\n", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			log := fakeEditorCmd(t, tc.bin, tc.envVar, "")
			s := h.Open("7", 120, 30)
			s.Keys("o")
			got, err := os.ReadFile(log)
			if err != nil {
				t.Fatal("editor did not run:", err)
			}
			if string(got) != tc.want {
				t.Errorf("editor ran as %q, want %q", got, tc.want)
			}
			if tc.note != "" {
				expect(t, s.Frame(), []string{tc.note}, nil)
			}
		})
	}

	log := fakeEditorCmd(t, "cursor", "EDITOR", "")
	s := h.Open("7", 120, 30)
	s.Keys("l", "l", "j", "c", "n", "o", "t", "e", "enter", "P", "o")
	got, err := os.ReadFile(log)
	if err != nil {
		t.Fatal("editor did not run from Pending Review:", err)
	}
	if !strings.Contains(string(got), "--goto "+absFile+":") {
		t.Errorf("Pending Review o ran as %q, want --goto %s:<line>", got, absFile)
	}
}

func TestExpandReadsWorktreeFileAndIsFastOnBigFiles(t *testing.T) {
	var base, head strings.Builder
	for i := 1; i <= 5000; i++ {
		fmt.Fprintf(&base, "line %d\n", i)
		if i == 2500 {
			head.WriteString("line changed 2500\n")
		} else {
			fmt.Fprintf(&head, "line %d\n", i)
		}
	}
	pr := widgets
	pr.Base = map[string]string{"big.txt": base.String()}
	pr.Head = map[string]string{"big.txt": head.String()}
	h := apptest.New(t, pr)
	s := h.Open("7", 120, 40)
	s.Keys("j", "l")
	expect(t, s.Frame(), []string{"line changed 2500"}, []string{"line 2490"})
	s.Keys("+")
	expect(t, s.Frame(), []string{"line 2490", "line changed 2500"}, []string{"line 2400"})
	start := time.Now()
	s.Keys("+")
	f := s.Frame()
	if d := time.Since(start); d > 10*time.Millisecond {
		t.Errorf("expanding a 5000-line file took %v", d)
	} else {
		t.Logf("expand took %v", d)
	}
	expect(t, f, []string{"whole file"}, nil)
	s.Keys("l")
	for range 4000 {
		s.Keys("j")
		break
	}
	s.Keys("+")
	expect(t, s.Frame(), []string{"hunk only"}, nil)
}

func TestHelpTallerThanTheTerminalScrolls(t *testing.T) {
	h := apptest.New(t, widgets)
	s := h.Open("7", 120, 20)
	s.Keys("?")
	first, last := "move down / up", "turn the selected Finding into a Draft Comment"
	expect(t, s.Frame(), []string{first, "more below"}, []string{last})
	checkSize(t, "help", s.Frame(), 120, 20)

	s.Keys("pgdown", "pgdown", "pgdown", "pgdown", "pgdown")
	expect(t, s.Frame(), []string{last}, []string{first, "more below"})
	s.Keys("pgup", "pgup", "pgup", "pgup", "pgup")
	expect(t, s.Frame(), []string{first, "more below"}, nil)

	for range 50 {
		s.Keys("j")
	}
	expect(t, s.Frame(), []string{last}, []string{"more below"})
	s.Keys("k")
	expect(t, s.Frame(), []string{"more below"}, nil)
	checkSize(t, "help", s.Frame(), 120, 20)
}

func TestExpandShowsTheEnclosingFunctionThenTheWholeFile(t *testing.T) {
	var body strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&body, "\tx += %d\n", i)
	}
	src := "package p\n\nfunc Before() {}\n\n// Long is long.\nfunc Long() int {\n\tx := 0\n" + body.String() + "\treturn x\n}\n\nfunc After() {}\n"
	pr := widgets
	pr.Base = map[string]string{"p/long.go": src}
	pr.Head = map[string]string{"p/long.go": strings.Replace(src, "\tx += 30\n", "\tx += 300\n", 1)}
	h := apptest.New(t, pr)
	s := h.Open("7", 120, 70)
	s.Keys("l", "l")
	expect(t, s.Frame(), []string{"x += 300"}, []string{"func Long() int {"})

	s.Keys("+")
	expect(t, s.Frame(), []string{"// Long is long.", "func Long() int {", "return x", "enclosing Long"}, []string{"func Before", "func After"})
	s.Keys("+")
	expect(t, s.Frame(), []string{"func Before", "func After", "whole file"}, nil)
}

// Two hunks in one function: the unchanged lines between them are elided in
// the hunk view and shown by every expansion.
func TestExpandFillsTheGapBetweenAChangesHunks(t *testing.T) {
	var body strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&body, "\tx += %d\n", i)
	}
	src := "package p\n\nfunc Before() {}\n\nfunc Long() int {\n\tx := 0\n" + body.String() + "\treturn x\n}\n\nfunc After() {}\n"
	head := strings.Replace(strings.Replace(src, "\tx += 5\n", "\tx += 500\n", 1), "\tx += 35\n", "\tx += 3500\n", 1)
	pr := widgets
	pr.Base = map[string]string{"p/long.go": src}
	pr.Head = map[string]string{"p/long.go": head}
	h := apptest.New(t, pr)
	s := h.Open("7", 120, 70)
	s.Keys("l", "l")
	expect(t, s.Frame(), []string{"x += 500", "x += 3500", "⋯ 23 lines"}, []string{"x += 20 "})

	s.Keys("+")
	f := s.Frame()
	expect(t, f, []string{"func Long() int {", "x += 20", "return x", "enclosing Long"}, []string{"func Before", "⋯"})
	if strings.Count(f, "x += 20") != 1 {
		t.Errorf("x += 20 should show once:\n%s", f)
	}
	s.Keys("+")
	expect(t, s.Frame(), []string{"func Before", "x += 20", "func After", "whole file"}, []string{"⋯"})
}

func TestPaletteBeforeReviewLoadsCannotRunInsight(t *testing.T) {
	h := apptest.New(t, sizes)
	s, err := h.Start("7", 100, 25)
	if err != nil {
		t.Fatal(err)
	}
	s.Keys(":", "e", "x", "p", "l", "a", "i", "n", "enter")
	expect(t, s.Frame(), []string{"Fetching"}, nil)
	s.Settle()
}
