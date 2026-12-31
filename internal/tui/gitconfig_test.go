package tui_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

// GitHub takes a comment only on the lines its own diff shows, so the
// Reviewer's git settings must not change r3's.
func TestTheReviewersGitSettingsDoNotChangeTheDiff(t *testing.T) {
	var b strings.Builder
	for i := range 30 {
		fmt.Fprintf(&b, "line %d\n", i+1)
	}
	h := apptest.New(t, apptest.PR{Number: 7, Base: map[string]string{"a.txt": b.String()},
		Head: map[string]string{"a.txt": strings.Replace(b.String(), "line 15\n", "line fifteen\n", 1)}})
	h.Git(h.Clone, "config", "diff.context", "10")
	h.Git(h.Clone, "config", "diff.shout.textconv", "echo CONVERTED")
	mine := filepath.Join(t.TempDir(), "attributes")
	if err := os.WriteFile(mine, []byte("*.txt -diff\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.Git(h.Clone, "config", "core.attributesFile", mine)
	h.Git(h.Clone, "config", "core.bigFileThreshold", "10")
	if err := os.WriteFile(filepath.Join(h.Clone, ".gitattributes"), []byte("*.txt binary\n"), 0o644); err != nil { // as a checked out PR can hold
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.Clone, ".git", "info", "attributes"), []byte("*.txt diff=shout\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := h.Open("7", 120, 40)
	s.Keys("l", "l")
	expect(t, s.Frame(), []string{"line 12", "line fifteen", "line 18"}, []string{" 11   11 ", " 19   19 ", "CONVERTED"})
}

func TestAnEditAppliesWhateverTheReviewersGitSettings(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Git(h.Clone, "config", "diff.context", "0")
	h.Git(h.Clone, "config", "diff.shout.textconv", "echo CONVERTED")
	if err := os.WriteFile(filepath.Join(h.Clone, ".git", "info", "attributes"), []byte("*.go diff=shout\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := onReturn99(h)
	acceptEdit(h, s, "make it 100", largeReturns("100"))
	expect(t, s.Frame(), []string{"Edit 1 accepted"}, []string{"conflict"})
}
