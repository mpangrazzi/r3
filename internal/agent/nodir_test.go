package agent

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/analysis"
)

// With no folder a command would run in r3's own, the Reviewer's checkout.
func TestNothingRunsWithoutAFolder(t *testing.T) {
	for _, model := range []string{"sonnet", "codex:default"} {
		if err := Run(t.Context(), Job{Kind: Insight, Prompt: "p", Schema: "{}", Model: model}, new(struct{})); !errors.Is(err, errNoDir) {
			t.Errorf("%s: %v", model, err)
		}
	}
	if _, err := runGroup(t.Context(), "", new(bytes.Buffer), "true"); !errors.Is(err, errNoDir) {
		t.Errorf("bench: %v", err)
	}
	var out []string
	for l := range RunTests(t.Context(), "", []TestCmd{{Tool: "echo", Args: []string{"ran"}}}) {
		out = append(out, l)
	}
	if s := strings.Join(out, "\n"); !strings.Contains(s, errNoDir.Error()) {
		t.Errorf("tests: %s", s)
	}
	_, notes := RunLinters(t.Context(), "", false, []Linter{{Tool: "echo", Style: []string{"ran"}, Parse: parseRuff}}, []*analysis.Change{})
	if s := strings.Join(notes, "\n"); !strings.Contains(s, errNoDir.Error()) {
		t.Errorf("linters: %s", s)
	}
}
