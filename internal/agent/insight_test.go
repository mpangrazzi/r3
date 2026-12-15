package agent_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mpangrazzi/r3/internal/agent"
)

// Models echo what the prompt shows around a path: a line suffix, a symbol, a
// leading "./", the worktree's absolute path.
func TestAnchorKeepsOnlyFilesAndLinesThatExistInTheWorktree(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "examples/table"), 0o755)
	os.WriteFile(filepath.Join(dir, "examples/table/main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	for _, tc := range []struct {
		file     string
		line     int
		wantFile string
		wantLine int
	}{
		{"examples/table/main.go", 3, "examples/table/main.go", 3},
		{" examples/table/main.go ", 3, "examples/table/main.go", 3},
		{"./examples/table/main.go", 3, "examples/table/main.go", 3},
		{"examples/table/main.go:2", 0, "examples/table/main.go", 2},
		{"examples/table/main.go:2:7", 0, "examples/table/main.go", 2},
		{"examples/table/main.go (model.Update)", 1, "examples/table/main.go", 1},
		{filepath.Join(dir, "examples/table/main.go"), 1, "examples/table/main.go", 1},
		{"examples/table/main.go", 99, "examples/table/main.go", 0},
		{"examples/table/main.go", -4, "examples/table/main.go", 0},
		{"examples/table/gone.go", 3, "", 0},
		{"examples/table", 3, "", 0},
		{"../outside.go", 3, "", 0},
		{"", 3, "", 0},
	} {
		got := agent.Anchor(dir, []agent.Finding{{File: tc.file, Line: tc.line, Text: "t"}})
		if len(got) != 1 || got[0].File != tc.wantFile || got[0].Line != tc.wantLine || got[0].Text != "t" {
			t.Errorf("Anchor(%q, %d) = %+v, want %q:%d", tc.file, tc.line, got, tc.wantFile, tc.wantLine)
		}
	}

	in := []agent.Finding{{File: "./examples/table/main.go:2", Line: 0, Text: "t"}}
	got := agent.Anchor(dir, in)
	if in[0].File != "./examples/table/main.go:2" || in[0].Line != 0 {
		t.Errorf("Anchor mutated caller slice: %+v", in[0])
	}
	if got[0].File != "examples/table/main.go" || got[0].Line != 2 {
		t.Errorf("Anchor returned %+v", got[0])
	}
}
