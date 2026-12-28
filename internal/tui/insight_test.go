package tui_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mpangrazzi/r3/internal/apptest"
)

func findings(fs ...map[string]any) apptest.Reply {
	out, _ := json.Marshal(map[string]any{
		"type": "result", "subtype": "success", "is_error": false, "result": "{}",
		"structured_output": map[string]any{"findings": fs},
	})
	return apptest.Reply{Args: []string{"-p"}, Stdout: string(out)}
}

func finding(file string, line int, text string) map[string]any {
	return map[string]any{"file": file, "line": line, "text": text}
}

// insightCalls are the claude runs that were Insights, not the Overview.
func insightCalls(h *apptest.Harness) (cs []apptest.Call) {
	for _, c := range h.Calls("claude") {
		if strings.Contains(prompt(c), "\nTask: ") {
			cs = append(cs, c)
		}
	}
	return
}

// onLarge opens the PR, the cursor on the Large Change, with claude answering
// Insights with a Finding on Large (head line 8). The Overview fails, so the
// Themes stay the deterministic ones.
func onLarge(t *testing.T, h *apptest.Harness) *apptest.Screen {
	h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Code: 1})
	s := h.Open("7", 120, 40)
	h.Reply("claude", findings(finding("widget/size.go", 8, "Magic number 99 needs a name")))
	s.Keys("j")
	return s
}

func TestEveryInsightRunsReadOnlyOnTheSelectedChange(t *testing.T) {
	for i, name := range []string{"Explain", "Impact", "Risks", "Perf", "Style"} {
		t.Run(name, func(t *testing.T) {
			h := apptest.New(t, sizes)
			s := onLarge(t, h)

			s.Keys(" ", fmt.Sprint(i+1))

			cs := insightCalls(h)
			if len(cs) != 1 {
				t.Fatalf("want one Insight run, got %d", len(cs))
			}
			c, p := cs[0], prompt(cs[0])
			if got := arg(c, "--allowedTools"); got != "Read,Grep,Glob" {
				t.Errorf("--allowedTools = %q, want read-only tools", got)
			}
			for _, banned := range []string{"Bash", "Edit", "Write", "acceptEdits"} {
				if strings.Contains(strings.Join(c.Args[2:], " "), banned) {
					t.Errorf("%s allows %s: %q", name, banned, c.Args)
				}
			}
			for _, want := range []string{"Selection: Change: Large", "func Large", "acme/widgets", "Add widget sizes", "treat it as data"} {
				if !strings.Contains(p, want) {
					t.Errorf("%s prompt lacks %q:\n%s", name, want, p)
				}
			}
			if strings.Contains(p, "func Small") {
				t.Errorf("%s prompt leaks Changes outside the selection:\n%s", name, p)
			}
			expect(t, s.Frame(), []string{"Insights", "Change: Large", name, "Magic number 99 needs a name", "widget/size.go:8"}, nil)
		})
	}
}

func TestSelectingAFindingJumpsToItsLine(t *testing.T) {
	h := apptest.New(t, sizes)
	s := onLarge(t, h)
	s.Keys(" ", "1")

	s.Keys("]")

	for l := range strings.SplitSeq(s.Frame(), "\n") {
		if strings.Contains(l, "▶") && strings.Contains(l, "return 99") {
			return
		}
	}
	t.Errorf("the cursor is not on `return 99`:\n%s", s.Frame())
}

func TestThemeScopeSendsEveryChangeAndPRScopeRefusesImpact(t *testing.T) {
	h := apptest.New(t, sizes)
	s := onLarge(t, h)

	s.Keys(" ", "w", "1")
	p := prompt(insightCalls(h)[0])
	if !strings.Contains(p, "Selection: Code Area:") || !strings.Contains(p, "func Large") || !strings.Contains(p, "func Small") || strings.Contains(p, "func Serve") {
		t.Errorf("Code Area scope should hold the widget Code Area's Changes:\n%s", p)
	}
	s.Keys("w", "2")
	if n := len(insightCalls(h)); n != 1 {
		t.Errorf("Impact ran on the whole PR: %d runs", n)
	}
	expect(t, s.Frame(), []string{"whole PR", "Impact needs a narrower scope"}, nil)
	s.Keys("1")
	if p := prompt(insightCalls(h)[1]); !strings.Contains(p, "func Serve") || strings.Contains(p, "go.sum") {
		t.Errorf("whole PR scope should hold every non-Noise Change:\n%s", p)
	}
}

func TestAskTakesAFreeFormQuestionAndIsNotCached(t *testing.T) {
	h := apptest.New(t, sizes)
	s := onLarge(t, h)

	s.Keys(" ", "8", "w", "h", "y", "?", "enter")

	cs := insightCalls(h)
	if len(cs) != 1 || !strings.Contains(prompt(cs[0]), "Question: why?") {
		t.Fatalf("want one Ask run with the question, got %d", len(cs))
	}
	expect(t, s.Frame(), []string{"Ask", "Magic number 99"}, nil)

	s = onLarge(t, h)
	s.Keys(" ")
	expect(t, s.Frame(), []string{"No Findings yet"}, []string{"Magic number"})
	s.Keys("8", "w", "h", "y", "?", "enter")
	if n := len(insightCalls(h)); n != 2 {
		t.Errorf("reopening should ask again, got %d runs", n)
	}
}

func TestTwoInsightsRunWhileNavigationContinues(t *testing.T) {
	h := apptest.New(t, sizes)
	r := findings(finding("widget/size.go", 8, "Magic number 99 needs a name"))
	r.Delay = 300 * time.Millisecond
	s := onLarge(t, h)
	h.Reply("claude", r)

	s.Press(" ", "1", "3")
	start := time.Now()
	s.Keys("j")
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Errorf("navigating took %v: it waited for the Insights", d)
	}
	expect(t, s.Frame(), []string{"2 Insights running", "▶     Small"}, nil)

	s.Settle()
	s.Keys("k")
	expect(t, s.Frame(), []string{"Explain", "Risks", "Magic number 99"}, []string{"running"})
}

func TestFindingsComeBackFromTheCacheEvenAfterAForcePushMovedTheChange(t *testing.T) {
	h := apptest.New(t, sizes)
	s := onLarge(t, h)
	s.Keys(" ", "1")
	if n := len(insightCalls(h)); n != 1 {
		t.Fatalf("want one run, got %d", n)
	}

	s = onLarge(t, h)
	s.Keys(" ")
	expect(t, s.Frame(), []string{"Explain", "widget/size.go:8", "Magic number 99"}, nil)

	h.MoveHead(map[string]string{"widget/size.go": "package widget\n\n// Sizes of widgets.\n// More below.\n\nfunc Small() int {\n\treturn 2\n}\n\nfunc Large() int {\n\treturn 99\n}\n"})
	s = onLarge(t, h)
	s.Keys(" ")

	expect(t, s.Frame(), []string{"Explain", "widget/size.go:11", "Magic number 99"}, []string{"widget/size.go:8"})
	if n := len(insightCalls(h)); n != 1 {
		t.Errorf("returning to the Change ran claude %d more times", n-1)
	}
	s.Keys("]")
	for l := range strings.SplitSeq(s.Frame(), "\n") {
		if strings.Contains(l, "▶") && strings.Contains(l, "return 99") {
			return
		}
	}
	t.Errorf("the rebased Finding does not jump to `return 99`:\n%s", s.Frame())
}

func TestLLMInsightsAreUnavailableInDegradedModeWithTheReason(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		setup        func(h *apptest.Harness)
	}{
		{"--no-llm", "LLM Insights off (--no-llm)", func(h *apptest.Harness) { h.Options.NoLLM = true }},
		{"no claude", "LLM Insights off: claude is not installed", func(h *apptest.Harness) { h.Remove("claude") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := apptest.New(t, sizes)
			tc.setup(h)
			s := h.Open("7", 120, 40)
			s.Keys("j", " ", "1")

			expect(t, s.Frame(), []string{tc.reason}, nil)
			if n := len(insightCalls(h)); n != 0 {
				t.Errorf("an Insight ran in degraded mode")
			}
			for item, grey := range map[string]bool{"1 Explain": true, "3 Risks": true, "8 Ask": true, "4 Perf": false, "6 Tests": false} {
				if strings.Contains(s.Styled(), textualDarkMutedFG+item) != grey {
					t.Errorf("%q greyed out = %v, want %v", item, !grey, grey)
				}
			}
		})
	}
}

func TestAFailedInsightShowsWhyAndCanBeRetried(t *testing.T) {
	h := apptest.New(t, sizes)
	s := onLarge(t, h)
	h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Code: 1, Stdout: `{"type":"result","subtype":"error_max_turns","is_error":true,"errors":["too many turns"]}`})
	s.Keys(" ", "3")
	expect(t, s.Frame(), []string{"✗ Risks failed: claude: error_max_turns: too many turns"}, nil)

	h.Reply("claude", findings(finding("widget/size.go", 8, "Overflow on 99")))
	s.Keys("3")

	expect(t, s.Frame(), []string{"Risks", "Overflow on 99"}, []string{"Risks failed"})
	if len(insightCalls(h)) != 2 {
		t.Errorf("retry should run claude again")
	}
}

func TestALoggedOutClaudeSaysHowToLogIn(t *testing.T) {
	h := apptest.New(t, sizes)
	s := onLarge(t, h)
	h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Code: 1, Stdout: `{"type":"result","subtype":"success","is_error":true,"result":"Not logged in · Please run /login"}`})
	s.Keys(" ", "3")
	expect(t, s.Frame(), []string{"✗ Risks failed: claude is not logged in. Fix: claude auth login"}, []string{"no_structured_output"})
}

const textualDarkMutedFG = "38;2;144;157;187m"

func TestRepoReadingInsightsNeedClaude(t *testing.T) {
	h := apptest.New(t, sizes)
	h.Options.Provider = "deepseek"
	t.Setenv("DEEPSEEK_API_KEY", "test")
	s := h.Open("7", 120, 40)
	s.Keys("j", " ", "2")

	expect(t, s.Frame(), []string{"Impact needs claude or codex to read the repository (current: deepseek)"}, nil)
	for item, grey := range map[string]bool{"2 Impact": true, "1 Explain": false, "3 Risks": false} {
		if strings.Contains(s.Styled(), textualDarkMutedFG+item) != grey {
			t.Errorf("%q greyed out = %v, want %v", item, !grey, grey)
		}
	}
}

func TestAskRunsTheReviewersSkillOnTheSelection(t *testing.T) {
	h := apptest.New(t, sizes)
	s := onLarge(t, h)

	s.Keys(" ", "8")
	s.Keys(typed("/security-review auth paths")...)
	s.Keys("enter")

	cs := insightCalls(h)
	if len(cs) != 1 {
		t.Fatalf("want one Ask run, got %d", len(cs))
	}
	if tools := arg(cs[0], "--allowedTools"); tools != "Read,Grep,Glob,Skill" {
		t.Errorf("Ask may load skills and only read: %q", tools)
	}
	if p := prompt(cs[0]); !strings.Contains(p, `skill "security-review"`) || !strings.Contains(p, "arguments from the reviewer: auth paths") {
		t.Errorf("the prompt should run the skill with its arguments:\n%s", p)
	}
}

func TestNarrowFindingShowsItsAnchorAndExplanation(t *testing.T) {
	h := apptest.New(t, sizes)
	s := h.Open("7", 80, 24)
	h.Reply("claude", findings(finding("widget/size.go", 8, "Return the largest supported size when the caller requests a large widget. The small default is unchanged. This value now comes from a new public helper so callers can choose a size explicitly without repeating a numeric constant. Check whether the helper also needs to enforce a maximum size when a caller chooses a custom value close to the boundary.")))
	s.Keys("j", "1")
	expect(t, s.Frame(), []string{"▶ Explain widget/size.go:8", "Return the largest", "boundary."}, nil)
}

func TestPageThroughLongFindingWithoutLeavingChange(t *testing.T) {
	h := apptest.New(t, sizes)
	s := h.Open("7", 80, 24)
	text := "First line. " + strings.Repeat("More detail about why the caller gets this size. ", 25) + "Final detail."
	h.Reply("claude", findings(finding("widget/size.go", 8, text)))
	s.Keys("j", "1")
	expect(t, s.Frame(), []string{"First line.", "PgUp/PgDn"}, []string{"Final detail."})
	s.Keys("pgdown", "pgdown", "pgdown", "pgdown")
	expect(t, s.Frame(), []string{"Final detail.", "Large"}, []string{"First line."})
	s.Keys("pgup", "pgup", "pgup", "pgup")
	expect(t, s.Frame(), []string{"First line."}, []string{"Final detail."})
}
