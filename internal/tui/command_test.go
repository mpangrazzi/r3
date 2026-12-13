package tui_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

// sizesWithTests is sizes plus a test file that exercises Large only.
func sizesWithTests(fork bool) apptest.PR {
	pr := sizes
	pr.Fork = fork
	pr.Base = map[string]string{}
	for k, v := range sizes.Base {
		pr.Base[k] = v
	}
	pr.Base["widget/size_test.go"] = "package widget\n\nimport \"testing\"\n\nfunc TestSmall(t *testing.T) { _ = Small() }\n\nfunc TestLargeIsBig(t *testing.T) {\n\tif Large() < 10 {\n\t\tt.Fatal(\"small\")\n\t}\n}\n"
	return pr
}

// golangciJSON has a finding on the added line 8 and one on the untouched line 1.
const golangciJSON = `{"Issues":[` +
	`{"FromLinter":"prealloc","Text":"slice growth in Large","Pos":{"Filename":"widget/size.go","Line":8}},` +
	`{"FromLinter":"perfsprint","Text":"pre-existing problem","Pos":{"Filename":"widget/size.go","Line":1}}]}`

const (
	perf  = "4"
	style = "5"
	tests = "6"
)

func TestNoLinterRunsBeforeConsentThenFindingsAreFilteredToChangedLines(t *testing.T) {
	h := apptest.New(t, sizesWithTests(false))
	h.Fake("golangci-lint")
	h.Reply("golangci-lint", apptest.Reply{Stdout: golangciJSON})
	s := onLarge(t, h)

	s.Keys(" ", perf)

	if n := len(h.Calls("golangci-lint")); n != 0 {
		t.Fatalf("golangci-lint ran %d times before consent", n)
	}
	expect(t, s.Frame(), []string{"Allow?"}, []string{"FORK"})

	s.Keys("y")

	cs := h.Calls("golangci-lint")
	if len(cs) != 1 || !slices.Contains(cs[0].Args, "prealloc,perfsprint") || !slices.Contains(cs[0].Args, "--enable-only") {
		t.Fatalf("want one performance-rules run, got %q", cs)
	}
	expect(t, s.Frame(), []string{"Perf", "slice growth in Large", "widget/size.go:8"}, []string{"pre-existing problem", "Allow?"})

	s.Keys("]") // the finding is a normal Finding: it can be stepped to
}

func TestAnsweringNoRunsNothing(t *testing.T) {
	h := apptest.New(t, sizesWithTests(false))
	h.Fake("golangci-lint")
	h.Reply("golangci-lint", apptest.Reply{Stdout: golangciJSON})
	s := onLarge(t, h)

	s.Keys(" ", perf, "n")

	if n := len(h.Calls("golangci-lint")); n != 0 {
		t.Fatalf("golangci-lint ran %d times after refusal", n)
	}
	expect(t, s.Frame(), []string{"consent refused"}, []string{"slice growth"})
}

func TestConsentIsPerHeadSHA(t *testing.T) {
	h := apptest.New(t, sizesWithTests(false))
	h.Fake("golangci-lint")
	h.Reply("golangci-lint", apptest.Reply{Stdout: golangciJSON})
	s := onLarge(t, h)
	s.Keys(" ", perf, "y")
	s.Keys(style)
	if strings.Contains(s.Frame(), "Allow?") {
		t.Fatalf("asked twice for the same head:\n%s", s.Frame())
	}

	h.MoveHead(map[string]string{"widget/size.go": sizes.Head["widget/size.go"] + "\n// pushed\n"})
	s2 := onLarge(t, h)
	s2.Keys(" ", perf)

	expect(t, s2.Frame(), []string{"Allow?"}, nil)
	if n := len(h.Calls("golangci-lint")); n != 2 {
		t.Errorf("a new head SHA ran a linter before asking: %d calls, want 2 (Perf, Style on the first head)", n)
	}
}

func TestForkPRGetsALouderPrompt(t *testing.T) {
	h := apptest.New(t, sizesWithTests(true))
	h.Fake("golangci-lint")
	s := onLarge(t, h)

	s.Keys(" ", perf)

	expect(t, s.Frame(), []string{"FORK PR", "another repository"}, nil)
	if n := len(h.Calls("golangci-lint")); n != 0 {
		t.Errorf("ran %d times before consent", n)
	}
}

func TestMissingLinterIsReportedNotAnError(t *testing.T) {
	h := apptest.New(t, sizesWithTests(false))
	s := onLarge(t, h)

	s.Keys(" ", perf)

	expect(t, s.Frame(), []string{"golangci-lint not installed"}, []string{"Allow?", "Perf failed", "panic"})
}

func TestTestsInsightRunsMatchingTestsAfterConsentAndStreamsOutput(t *testing.T) {
	h := apptest.New(t, sizesWithTests(false))
	h.Fake("go")
	h.Reply("go", apptest.Reply{Stdout: "=== RUN   TestLargeIsBig\n--- PASS: TestLargeIsBig (0.00s)\nPASS\n"})
	s := onLarge(t, h)

	s.Keys(" ", tests)

	if n := len(h.Calls("go")); n != 0 {
		t.Fatalf("go test ran before consent")
	}
	expect(t, s.Frame(), []string{"Allow?"}, nil)

	s.Keys("y")

	cs := h.Calls("go")
	if len(cs) != 1 {
		t.Fatalf("want one go test run, got %q", cs)
	}
	j, _ := json.Marshal(cs[0].Args)
	if !strings.Contains(string(j), `"^(TestLargeIsBig)$"`) || strings.Contains(string(j), "TestSmall") {
		t.Errorf("wrong tests selected: %s", j)
	}
	if !strings.Contains(cs[0].Dir, "r3") || strings.Contains(cs[0].Dir, "clone") {
		t.Errorf("tests must run in the PR worktree, ran in %s", cs[0].Dir)
	}
	expect(t, s.Frame(), []string{"Tests finished", "--- PASS: TestLargeIsBig"}, nil)
}

func TestTestsInsightSaysWhenThereAreNoTests(t *testing.T) {
	h := apptest.New(t, sizes)
	h.Fake("go")
	s := onLarge(t, h)

	s.Keys(" ", tests)

	expect(t, s.Frame(), []string{"no tests found"}, []string{"Allow?"})
	if n := len(h.Calls("go")); n != 0 {
		t.Errorf("go ran with no tests to run")
	}
}

func TestCommandInsightsStillRunWithoutClaude(t *testing.T) {
	h := apptest.New(t, sizesWithTests(false))
	h.Remove("claude")
	h.Fake("go")
	h.Reply("go", apptest.Reply{Stdout: "--- PASS: TestLargeIsBig (0.00s)\nPASS\n"})
	s := onLarge(t, h)

	s.Keys(" ", "1")
	expect(t, s.Frame(), []string{"claude is not installed"}, nil)

	s.Keys(tests, "y")
	if n := len(h.Calls("go")); n != 1 {
		t.Fatalf("the Tests Insight needs no claude, but go test ran %d times", n)
	}
	expect(t, s.Frame(), []string{"--- PASS: TestLargeIsBig"}, nil)
}
