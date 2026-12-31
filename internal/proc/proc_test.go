package proc

import (
	"strings"
	"testing"
)

func TestRunCapturesStdoutAndStdin(t *testing.T) {
	out, err := Run("", strings.NewReader("hello world"), "cat")
	if err != nil {
		t.Fatalf("Run cat: %v", err)
	}
	if string(out) != "hello world" {
		t.Errorf("got %q, want %q", out, "hello world")
	}
}

func TestRunFormatsExitErrorWithStderr(t *testing.T) {
	_, err := Run("", nil, "sh", "-c", "echo boom >&2; exit 2")
	if err == nil {
		t.Fatal("expected error from failing command")
	}
	if !strings.Contains(err.Error(), "sh -c") || !strings.Contains(err.Error(), "boom") {
		t.Errorf("unexpected error format: %v", err)
	}
}

func TestRunMissingBinary(t *testing.T) {
	_, err := Run("", nil, "r3-nonexistent-binary-xyz", "arg1")
	if err == nil {
		t.Fatal("expected error for missing binary")
	}
	if !strings.Contains(err.Error(), "r3-nonexistent-binary-xyz arg1") {
		t.Errorf("unexpected error format: %v", err)
	}
}

func TestGitNeedsAFolder(t *testing.T) {
	if _, err := Run("", nil, "git", "--version"); err == nil {
		t.Error("git ran in r3's own folder")
	}
}
