package analysis_test

import (
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/analysis"
)

// A file that becomes executable is something to read, whatever else its diff
// holds: git shows it in the header alone.
func TestAModeChangeShowsAndIsNeverNoise(t *testing.T) {
	const oid = "1111111111111111111111111111111111111111..2222222222222222222222222222222222222222"
	mode := "old mode 100644\nnew mode 100755\n"
	for name, tc := range map[string]struct{ diff, kind string }{
		"alone":            {"diff --git a/h.sh b/h.sh\n" + mode, "modified, mode 644 → 755"},
		"with an edit":     {"diff --git a/h.sh b/h.sh\n" + mode + "index " + oid + "\n--- a/h.sh\n+++ b/h.sh\n@@ -1,2 +1,2 @@\n a\n-b\n+c\n", "modified, mode 644 → 755"},
		"with a rename":    {"diff --git a/a.sh b/h.sh\n" + mode + "similarity index 100%\nrename from a.sh\nrename to h.sh\n", "renamed, mode 644 → 755"},
		"with spacing":     {"diff --git a/h.go b/h.go\n" + mode + "index " + oid + "\n--- a/h.go\n+++ b/h.go\n@@ -1,2 +1,2 @@\n a\n-b\n+ b\n", "modified, mode 644 → 755"},
		"no longer":        {"diff --git a/h.sh b/h.sh\nold mode 100755\nnew mode 100644\n", "modified, mode 755 → 644"},
		"mode as it was":   {"diff --git a/h.sh b/h.sh\nindex " + oid + " 100755\n--- a/h.sh\n+++ b/h.sh\n@@ -1,2 +1,2 @@\n a\n-b\n+c\n", "modified"},
		"new, executable":  {"diff --git a/h.sh b/h.sh\nnew file mode 100755\nindex " + oid + "\n--- /dev/null\n+++ b/h.sh\n@@ -0,0 +1 @@\n+c\n", "added, executable"},
		"new, not special": {"diff --git a/h.sh b/h.sh\nnew file mode 100644\nindex " + oid + "\n--- /dev/null\n+++ b/h.sh\n@@ -0,0 +1 @@\n+c\n", "added"},
	} {
		r, err := analysis.Analyze(tc.diff, analysis.Input{})
		if err != nil || len(r.Changes) != 1 {
			t.Fatalf("%s: %v, %d Changes", name, err, len(r.Changes))
		}
		for _, c := range r.Changes {
			if c.What() != tc.kind {
				t.Errorf("%s: kind = %q, want %q", name, c.What(), tc.kind)
			}
			if strings.Contains(tc.kind, "mode") && c.Noise != "" {
				t.Errorf("%s: it is %s Noise", name, c.Noise)
			}
		}
	}
}
