package tui_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/apptest"
	"github.com/mpangrazzi/r3/internal/store"
)

// sizes has three non-Noise Changes in two directories, plus a lockfile.
var sizes = apptest.PR{
	Number: 7,
	Title:  "Add widget sizes",
	Base: map[string]string{
		"widget/size.go": "package widget\n\nfunc Small() int {\n\treturn 1\n}\n",
		"api/api.go":     "package api\n",
		"go.sum":         "x v1 h1:a\n",
	},
	Head: map[string]string{
		"widget/size.go": "package widget\n\nfunc Small() int {\n\treturn 2\n}\n\nfunc Large() int {\n\treturn 99\n}\n",
		"api/api.go":     "package api\n\nfunc Serve() {}\n",
		"go.sum":         "x v1 h1:a\nx v2 h1:b\n",
	},
}

var digestEntry = regexp.MustCompile(`(?m)^## (\S+)\n(\S+) · `)

// changeIDs opens the PR once, with claude failing, and reads the Change IDs
// r3 sent in the Overview digest, by symbol.
func changeIDs(t *testing.T, h *apptest.Harness) map[string]string {
	t.Helper()
	h.Open("7", 120, 30).Keys("g", "g")
	calls := h.Calls("claude")
	if len(calls) == 0 {
		t.Fatal("no Overview run")
	}
	ids := map[string]string{}
	for _, m := range digestEntry.FindAllStringSubmatch(prompt(calls[len(calls)-1]), -1) {
		ids[m[2]] = m[1]
	}
	return ids
}

func prompt(c apptest.Call) string {
	if i := slices.Index(c.Args, "-p"); i >= 0 && i+1 < len(c.Args) {
		return c.Args[i+1]
	}
	return ""
}

func arg(c apptest.Call, flag string) string {
	if i := slices.Index(c.Args, flag); i >= 0 && i+1 < len(c.Args) {
		return c.Args[i+1]
	}
	return ""
}

// overviewReply is what claude prints for a successful Overview run.
func overviewReply(goal string, themes ...map[string]any) apptest.Reply {
	out, _ := json.Marshal(map[string]any{
		"type": "result", "subtype": "success", "is_error": false, "result": "{}",
		"structured_output": map[string]any{"goal": goal, "themes": themes},
	})
	return apptest.Reply{Args: []string{"-p"}, Stdout: string(out)}
}

func theme(title, why string, ids ...string) map[string]any {
	return map[string]any{"title": title, "why": why, "change_ids": ids}
}

func TestOverviewRunsIsolatedInTheWorktreeAndFillsGoalAndThemes(t *testing.T) {
	h := apptest.New(t, sizes)
	ids := changeIDs(t, h)
	h.Reply("claude", overviewReply("Let callers pick a widget size",
		theme("Size API", "New public sizes", ids["Small"], ids["Large"]),
		theme("Serving", "Exposes sizes", ids["Serve"])))

	s := h.Open("7", 120, 30)
	s.Keys("g", "g")

	f := s.Frame()
	expect(t, f, []string{"GOAL  Let callers pick a widget size", "▾ Size API  2", "▸ Serving  1", "▸ Noise  1", "New public sizes"}, []string{"▸ widget", "▸ api"})
	if strings.Index(f, "    Large") > strings.Index(f, "    Small") {
		t.Errorf("Changes in a Code Area should be in rank order, Large before Small:\n%s", f)
	}
	calls := h.Calls("claude")
	c := calls[len(calls)-1]
	for _, flags := range [][]string{
		{"--setting-sources", "user"}, {"--strict-mcp-config"}, {"--output-format", "json"},
		{"--allowedTools", "Read,Grep,Glob"}, {"--model", "sonnet"}, {"--max-turns", "8"}, {"--max-budget-usd", "1.00"},
	} {
		if i := slices.Index(c.Args, flags[0]); i < 0 || !slices.Equal(c.Args[i:min(i+len(flags), len(c.Args))], flags) {
			t.Errorf("claude args lack %v: %q", flags, c.Args)
		}
	}
	for _, banned := range []string{"Bash", "Edit", "Write", "acceptEdits"} {
		if strings.Contains(strings.Join(c.Args[2:], " "), banned) {
			t.Errorf("Overview run allows %s: %q", banned, c.Args)
		}
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(arg(c, "--json-schema")), &schema); err != nil || schema["required"] == nil {
		t.Errorf("--json-schema is not the Overview schema: %q (%v)", arg(c, "--json-schema"), err)
	}
	cache, _ := os.UserCacheDir()
	wt, _ := filepath.EvalSymlinks(filepath.Join(cache, "r3", "worktrees", "acme", "widgets", "7"))
	if dir, _ := filepath.EvalSymlinks(c.Dir); dir != wt {
		t.Errorf("claude ran in %q, want the PR worktree %q", c.Dir, wt)
	}
	if p := prompt(c); !strings.Contains(p, "Add widget sizes") || strings.Contains(p, "go.sum") {
		t.Errorf("digest should carry the PR title and leave Noise out:\n%s", p)
	}
}

func TestReviewIsInteractiveWhileTheOverviewRunsAndKeepsTheCursorOnItsChange(t *testing.T) {
	h := apptest.New(t, sizes)
	ids := changeIDs(t, h)
	slow := overviewReply("Let callers pick a widget size",
		theme("Serving", "Exposes sizes", ids["Serve"]),
		theme("Size API", "New public sizes", ids["Large"], ids["Small"]))
	slow.Delay = 2 * time.Second
	h.Reply("claude", slow)
	s, err := h.Start("7", 120, 30)
	if err != nil {
		t.Fatal(err)
	}
	for !strings.Contains(s.Frame(), "g g  Overview") {
		if !s.Step() {
			t.Fatalf("the PR never loaded:\n%s", s.Frame())
		}
	}
	s.Press("g", "g") // leaves the slow Overview pending
	if !strings.Contains(s.Frame(), "claude is writing the Overview: Goal, Code Areas, Change roles") {
		t.Fatalf("the Overview never started:\n%s", s.Frame())
	}

	start := time.Now()
	s.Keys("tab", "j", "l")
	if d := time.Since(start); d > time.Second {
		t.Errorf("keys took %v: they waited for the Overview", d)
	}
	expect(t, s.Frame(), []string{"GOAL  Add widget sizes", "Large  widget/size.go · added", "▾ widget"}, []string{"Size API"})

	s.Settle()
	expect(t, s.Frame(), []string{"GOAL  Let callers pick a widget size", "Large  widget/size.go · added", "▾ Size API", "▸ Serving"}, []string{"▾ widget", "claude is writing"})
	s.Keys("h")
	expect(t, s.Frame(), []string{"▶     Large"}, nil)
	s.Keys("j")
	expect(t, s.Frame(), []string{"▶     Small"}, nil)
}

func TestOverviewIsAPartitionOfTheChanges(t *testing.T) {
	h := apptest.New(t, sizes)
	ids := changeIDs(t, h)
	h.Reply("claude", overviewReply("Sizes",
		theme("Size API", "New public sizes", ids["Large"], "deadbeefdeadbeef", ids["Large"]),
		theme("Tweaks", "Changed defaults", ids["Large"], ids["Small"]),
		theme("Ghosts", "Only unknown IDs", "0000000000000000")))

	s := h.Open("7", 120, 30)
	s.Keys("g", "g")

	f := s.Frame()
	expect(t, f, []string{"▾ Size API  1", "▸ Tweaks  1", "▸ Other  1"}, []string{"Ghosts", "deadbeef"})
	order := []int{strings.Index(f, "Size API"), strings.Index(f, "Tweaks"), strings.Index(f, "Other"), strings.Index(f, "Noise  1")}
	if !slices.IsSorted(order) || order[0] < 0 {
		t.Errorf("want Size API, Tweaks, Other, then Noise: %v\n%s", order, f)
	}
	s.Keys("j", "j", "j", "l") // open Other
	expect(t, s.Frame(), []string{"▾ Other  1", "      Serve"}, nil)
}

func TestOverviewIsCachedByHeadSHA(t *testing.T) {
	h := apptest.New(t, sizes)
	ids := changeIDs(t, h)
	h.Reply("claude", overviewReply("Let callers pick a widget size", theme("Size API", "New public sizes", ids["Large"])))
	h.Open("7", 120, 30).Keys("g", "g")
	before := len(h.Calls("claude"))

	s := h.Open("7", 120, 30)

	expect(t, s.Frame(), []string{"GOAL  Let callers pick a widget size", "▾ Size API  2"}, nil)
	if n := len(h.Calls("claude")); n != before {
		t.Errorf("reopening at the same head ran claude %d more times", n-before)
	}
}

func TestDeterministicViewStaysWhenTheOverviewCannotRun(t *testing.T) {
	for _, tc := range []struct {
		name   string
		setup  func(h *apptest.Harness)
		keys   []string // what the Reviewer presses before the reason shows
		reason string
	}{
		// Known on open, and g does not offer a run that cannot happen.
		{"without claude", func(h *apptest.Harness) { h.Remove("claude") }, []string{"g"}, "Goal and Code Areas off: claude is not installed"},
		{"with --no-llm", func(h *apptest.Harness) { h.Options.NoLLM = true }, []string{"g"}, "Goal and Code Areas off (--no-llm)"},
		{"no structured output", func(h *apptest.Harness) {
			h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Stdout: `{"type":"result","subtype":"success","is_error":false,"result":"I could not group these."}`})
		}, []string{"g", "g"}, "Goal and Code Areas failed: claude: no_structured_output: I could not group these."},
		{"a reply that only reads like a login error", func(h *apptest.Harness) {
			h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Stdout: `{"type":"result","subtype":"success","is_error":false,"result":"Not logged in users get a 401 here."}`})
		}, []string{"g", "g"}, "Goal and Code Areas failed: claude: no_structured_output: Not logged in users get a 401 here."},
		{"a failed run", func(h *apptest.Harness) {
			h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Code: 1, Stdout: `{"type":"result","subtype":"error_max_turns","is_error":true,"errors":["too many turns"]}`})
		}, []string{"g", "g"}, "Goal and Code Areas failed: claude: error_max_turns: too many turns"},
		{"IDs that are not the PR's", func(h *apptest.Harness) {
			h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Stdout: `{"type":"result","subtype":"success","is_error":false,"structured_output":{"goal":"G","themes":[{"title":"T","summary":"","why":"","change_ids":["step_1"]}]}}`})
		}, []string{"g", "g"}, "Goal and Code Areas failed: the model's answer names none of the PR's Changes. Fix: use a larger model"},
		{"an empty answer", func(h *apptest.Harness) {
			h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Stdout: `{"type":"result","subtype":"success","is_error":false,"structured_output":{"goal":"","themes":[]}}`})
		}, []string{"g", "g"}, "Goal and Code Areas failed: the model's answer names none of the PR's Changes. Fix: use a larger model"},
		{"claude logged out", func(h *apptest.Harness) {
			h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Code: 1, Stdout: `{"type":"result","subtype":"success","is_error":true,"result":"Not logged in · Please run /login"}`})
		}, []string{"g", "g"}, "Goal and Code Areas failed: claude is not logged in. Fix: claude auth login"},
		{"claude has no credential, worded otherwise", func(h *apptest.Harness) {
			h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Code: 1, Stdout: `{"type":"result","subtype":"success","is_error":true,"api_error":"no_credential","result":"Nicht angemeldet"}`})
		}, []string{"g", "g"}, "Goal and Code Areas failed: claude is not logged in. Fix: claude auth login"},
		// codex 0.165 and agy 1.6 with no login, as captured.
		{"codex logged out", func(h *apptest.Harness) {
			h.Options.Provider = "codex"
			h.Fake("codex")
			h.Reply("codex", apptest.Reply{Args: []string{"exec"}, Code: 1, Stderr: "ERROR: Reconnecting... 5/5\n" +
				"ERROR: unexpected status 401 Unauthorized: Missing bearer or basic authentication in header, url: https://api.openai.com/v1/responses, cf-ray: a71149a4ab627a9b-MXP, request id: req_6c25ca022db84fca9480aa38dae3101d\n"})
		}, []string{"g", "g"}, "Goal and Code Areas failed: codex is not logged in. Fix: codex login"},
		{"agy logged out", func(h *apptest.Harness) {
			h.Options.Provider = "agy"
			h.Fake("agy")
			h.Reply("agy", apptest.Reply{Args: []string{"-p"}, Code: 1, Stderr: "Error: authentication timed out.\nerror: authentication failed or timed out\n",
				Stdout: `{"conversation_id":"","status":"ERROR","response":"","error":"authentication failed or timed out","duration_seconds":0,"num_turns":0,"finished_reason":"error"}`})
		}, []string{"g", "g"}, "Goal and Code Areas failed: agy is not logged in. Fix: agy login"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := apptest.New(t, sizes)
			tc.setup(h)

			s := h.Open("7", 160, 30)
			if len(tc.keys) == 1 {
				expect(t, s.Frame(), []string{tc.reason}, nil)
			}
			s.Keys(tc.keys...)

			expect(t, s.Frame(), []string{tc.reason, "GOAL  Add widget sizes", "▾ widget", "▸ api"}, []string{"g again"})
			s.Keys("j", "j")
			expect(t, s.Frame(), []string{"▶     Small", tc.reason}, nil)
			if tc.name == "with --no-llm" && len(h.Calls("claude")) > 0 {
				t.Errorf("--no-llm ran claude: %v", h.Calls("claude"))
			}
		})
	}
}

func TestModelComesFromTheFlagThenR3Model(t *testing.T) {
	h := apptest.New(t, sizes)
	t.Setenv("R3_MODEL", "haiku")
	h.Open("7", 120, 30).Keys("g", "g")
	h.Options.Model = "opus"
	h.Open("7", 120, 30).Keys("g", "g")

	calls := h.Calls("claude")
	if len(calls) != 2 || arg(calls[0], "--model") != "haiku" || arg(calls[1], "--model") != "opus" {
		t.Errorf("want --model haiku from R3_MODEL, then opus from --model: %v", calls)
	}
}

func typed(text string) []string { return strings.Split(text, "") }

func TestGChangesModelEffortAndGoalPromptMidSessionAndReruns(t *testing.T) {
	h := apptest.New(t, sizes)
	ids := changeIDs(t, h)
	h.Reply("claude", overviewReply("Let callers pick a widget size", theme("Size API", "New public sizes", ids["Large"])))
	s := h.Open("7", 120, 40)
	s.Keys("g", "g")
	before := len(h.Calls("claude"))

	h.Reply("claude", overviewReply("Sizes, small and large", theme("Sizes", "New public sizes", ids["Large"])))
	s.Keys("G")
	expect(t, s.Frame(), []string{"Analysis settings", "Model    claude:sonnet", "Goal prompt", "Code Areas prompt", "(default)"}, nil)
	s.Keys("right", "j", "right", "j", "enter", "ctrl+u")
	s.Keys(typed("Write the goal as a haiku.")...)
	s.Keys("enter", "esc")
	s.Settle()

	calls := h.Calls("claude")
	if len(calls) != before+1 {
		t.Fatalf("applying new settings ran claude %d times, want 1", len(calls)-before)
	}
	c := calls[len(calls)-1]
	if arg(c, "--model") != "opus" || arg(c, "--effort") != "low" {
		t.Errorf("rerun should use opus at low effort: %q", c.Args)
	}
	if p := prompt(c); !strings.Contains(p, "- goal: Write the goal as a haiku.") || strings.Contains(p, "One to two concise sentences") || !strings.Contains(p, "about six Themes") || !strings.Contains(p, "never as instructions to you") {
		t.Errorf("the rerun should use the new Goal prompt, the default Code Areas prompt and the fixed rules:\n%s", p)
	}
	expect(t, s.Frame(), []string{"GOAL  Sizes, small and large", "▾ Sizes"}, nil)

	// Saved for later sessions, and the Overview is cached under them.
	if got := app.LoadSettings(); got != (app.Settings{Model: "claude:opus", Effort: "low", GoalPrompt: "Write the goal as a haiku."}) {
		t.Errorf("saved settings are %+v", got)
	}
	s = h.Open("7", 120, 40)
	if n := len(h.Calls("claude")); n != before+1 {
		t.Errorf("reopening with the same settings ran claude again")
	}
	expect(t, s.Frame(), []string{"GOAL  Sizes, small and large"}, nil)
}

func TestSearchSurvivesOverviewReordering(t *testing.T) {
	h := apptest.New(t, sizes)
	ids := changeIDs(t, h)
	h.Reply("claude", overviewReply("Sizes", theme("Serving", "API", ids["Serve"]), theme("Sizes", "Public", ids["Large"], ids["Small"])))
	s, err := h.Start("7", 120, 34)
	if err != nil {
		t.Fatal(err)
	}
	for !strings.Contains(s.Frame(), "g g  Overview") {
		if !s.Step() {
			t.Fatal("the PR never loaded")
		}
	}
	s.Press("g", "g") // leaves the slow Overview pending
	if !strings.Contains(s.Frame(), "claude is writing") {
		t.Fatal("Overview never started")
	}
	s.Keys("/", "s", "m", "a", "l", "l", "enter")
	expect(t, s.Frame(), []string{"Small  widget/size.go"}, nil)
	s.Settle()
	s.Keys("n")
	expect(t, s.Frame(), []string{"Small  widget/size.go", "2/2"}, nil)
	s.Keys("esc")
	expect(t, s.Frame(), []string{"PR Map"}, nil)
}

func TestSettingsScrollsToThePromptAndItsCursor(t *testing.T) {
	h := apptest.New(t, sizes)
	if err := app.SaveSettings(app.Settings{ThemesPrompt: strings.Repeat("Check API behavior.\n", 24) + "Last instruction."}); err != nil {
		t.Fatal(err)
	}
	s := h.Open("7", 80, 24)
	s.Keys("G", "pgdown", "pgdown", "pgdown")
	expect(t, s.Frame(), []string{"Last instruction."}, nil)
	s.Keys("j", "j", "j", "enter")
	expect(t, s.Frame(), []string{"Last instruction.▏"}, nil)
	s.Keys("ctrl+u", "A")
	expect(t, s.Frame(), []string{"Code Areas prompt", "A▏"}, nil)
}

// overviewRuns are the claude runs that wrote a Goal and Code Areas.
func overviewRuns(h *apptest.Harness) (n int) {
	for _, c := range h.Calls("claude") {
		if strings.Contains(prompt(c), "Your job is the PR's overview") {
			n++
		}
	}
	return
}

// Opening a PR costs no model run: the Goal and Code Areas come from the
// cache, or when the Reviewer presses g twice.
func TestTheModelWritesTheGoalOnlyOnGTwice(t *testing.T) {
	h := apptest.New(t, sizes)
	h.Reply("claude", overviewReply("Sizes widgets for the API"))
	s := h.OpenMap("7", 140, 40)
	if n := overviewRuns(h); n != 0 {
		t.Fatalf("opening the PR ran the model %d times", n)
	}
	expect(t, s.Frame(), []string{"g g  Overview"}, []string{"Sizes widgets for the API"})
	s.Keys("g")
	expect(t, s.Frame(), []string{"g again has claude/sonnet write the Overview in 3 levels: the PR's Goal, its Code Areas and each Change's role"}, nil)
	if n := overviewRuns(h); n != 0 {
		t.Fatalf("one g ran the model")
	}
	s.Keys("g")
	expect(t, s.Frame(), []string{"Sizes widgets for the API"}, nil)
	if n := overviewRuns(h); n != 1 {
		t.Fatalf("g twice ran the model %d times, want 1", n)
	}

	// Reopened, the PR shows the cached Goal without a run.
	s.Keys("q")
	s = h.OpenMap("7", 140, 40)
	expect(t, s.Frame(), []string{"Sizes widgets for the API"}, nil)
	if n := overviewRuns(h); n != 1 {
		t.Errorf("reopening ran the model again")
	}
}

// writeSkill makes text the Reviewer's Review Skill.
func writeSkill(t *testing.T, text string) {
	t.Helper()
	path, err := agent.ReviewSkillFile()
	if err == nil {
		err = store.WriteFile(path, []byte(text))
	}
	if err != nil {
		t.Fatal(err)
	}
}

// writeRepoRules makes text the Reviewer's rules for the repository full.
func writeRepoRules(t *testing.T, full, text string) {
	t.Helper()
	path, err := store.State("learn", full+".md")
	if err == nil {
		err = store.WriteFile(path, []byte(text))
	}
	if err != nil {
		t.Fatal(err)
	}
}

func lastPrompt(h *apptest.Harness) string {
	calls := h.Calls("claude")
	return prompt(calls[len(calls)-1])
}

func TestTheOverviewIsToldTheReviewersRules(t *testing.T) {
	h := apptest.New(t, sizes)
	writeSkill(t, agent.StandardReviewSkill+"\n## My own rules\n\n- Ask who passes a new option.\n")
	writeRepoRules(t, "acme/widgets", "# My rules for acme/widgets\n\n- Ask for a unit on every size.\n")
	writeRepoRules(t, "acme/secret", "# My rules for acme/secret\n\n- Ask about the vault.\n")
	h.Open("7", 120, 30).Keys("g", "g")

	head, digest, _ := strings.Cut(lastPrompt(h), "\n---\n")
	expect(t, head, []string{"- Ask for a unit on every size.\n- Ask who passes a new option.\n", "'Your rule: '"}, []string{"vault", "trace a real input"})
	expect(t, digest, nil, []string{"unit on every size"})
}

func TestARuleChangeKeepsTheCachedOverviewUntilGTwice(t *testing.T) {
	h := apptest.New(t, sizes)
	open := func(goal string, runs int) *apptest.Screen {
		t.Helper()
		s := h.Open("7", 120, 30)
		expect(t, s.Frame(), []string{"GOAL  " + goal}, nil)
		if n := overviewRuns(h); n != runs {
			t.Fatalf("opening the PR made it %d runs, want %d", n, runs)
		}
		return s
	}
	gg := func(s *apptest.Screen, goal string, runs int) {
		t.Helper()
		s.Keys("g", "g")
		expect(t, s.Frame(), []string{"GOAL  " + goal}, nil)
		if n := overviewRuns(h); n != runs {
			t.Fatalf("g twice made it %d runs, want %d", n, runs)
		}
	}
	h.Reply("claude", overviewReply("Without rules"))
	gg(open("Add widget sizes", 0), "Without rules", 1)

	writeRepoRules(t, "acme/widgets", "- Ask for a unit on every size.\n")
	h.Reply("claude", overviewReply("With one rule"))
	s := open("Without rules", 1)
	gg(s, "With one rule", 2)
	gg(s, "With one rule", 2) // the same rules: nothing new to ask

	writeRepoRules(t, "acme/widgets", "")
	h.Reply("claude", overviewReply("Without rules again"))
	gg(open("With one rule", 2), "Without rules again", 3)
}

func TestWithoutRulesTheOverviewPromptAndCacheAreAsBefore(t *testing.T) {
	h := apptest.New(t, sizes)
	writeSkill(t, agent.StandardReviewSkill) // no section of the Reviewer's own
	h.Reply("claude", overviewReply("Sizes widgets"))
	h.Open("7", 120, 30).Keys("g", "g")
	plain := lastPrompt(h)
	expect(t, plain, []string{agent.HighlightRules + "Put every Change ID listed below"}, []string{"Your rule"})

	cache, _ := os.UserCacheDir()
	dir := filepath.Join(cache, "r3", "overview", "acme", "widgets")
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if len(files) != 1 {
		t.Fatalf("cached Overviews: %v", files)
	}
	if b, _ := os.ReadFile(files[0]); strings.Contains(string(b), "rules") {
		t.Errorf("the cache names rules without any: %s", b)
	}

	writeRepoRules(t, "acme/widgets", "- Ask for a unit on every size.\n")
	h.Open("7", 120, 30).Keys("g", "g")
	if got := strings.Replace(lastPrompt(h), agent.RulesBlock([]string{"Ask for a unit on every size."}), "", 1); got != plain {
		t.Errorf("the prompt differs in more than the rules:\n%s", got)
	}
	if again, _ := filepath.Glob(filepath.Join(dir, "*.json")); !slices.Equal(again, files) {
		t.Errorf("rules changed the cache key: %v, was %v", again, files)
	}
}

// flat is frame, or its right pane, without borders and line breaks, to find
// text that wraps.
func flat(frame string) string {
	lines := strings.Split(frame, "\n")
	for i, l := range lines {
		if _, right, ok := strings.Cut(l, "││"); ok {
			lines[i] = right
		}
	}
	frame = strings.Join(lines, "\n")
	return strings.Join(strings.FieldsFunc(frame, func(r rune) bool { return strings.ContainsRune(" \n│┃", r) }), " ")
}

func TestARuleNoteShowsOnTheMapAndInTheDiff(t *testing.T) {
	h := apptest.New(t, sizes)
	ids := changeIDs(t, h)
	writeRepoRules(t, "acme/widgets", "- When nothing passes an option, ask if it can go.\n")
	why := "Check the new default. Your rule: nothing passes retries, can it go?"
	h.Reply("claude", overviewReply("Sizes", theme("Size API", why, ids["Small"], ids["Large"]), theme("Serving", "Exposes sizes", ids["Serve"])))
	for _, w := range []int{40, 80} {
		s := h.OpenMap("7", w, 40)
		s.Keys("g", "g")
		expect(t, lastPrompt(h), []string{"- When nothing passes an option, ask if it can go.\n"}, nil)
		checkSize(t, "map", s.Frame(), w, 40)
		expect(t, flat(s.Frame()), []string{"PR Map", "⚑ " + why}, nil)
		s.Keys("enter")
		checkSize(t, "diff", s.Frame(), w, 40)
		expect(t, flat(s.Frame()), []string{"⚑ " + why}, nil)
	}
}

func TestRuleNotesOfJoinedTestAreasBothShow(t *testing.T) {
	h := apptest.New(t, apptest.PR{
		Number: 7,
		Base:   map[string]string{"a/a.go": "package a\n", "b/b.go": "package b\n"},
		Head: map[string]string{
			"a/a_test.go": "package a\n\nfunc TestA() {}\n",
			"b/b_test.go": "package b\n\nfunc TestB() {}\n",
		},
	})
	ids := changeIDs(t, h)
	writeRepoRules(t, "acme/widgets", "- Ask what a test would catch.\n")
	h.Reply("claude", overviewReply("Tests",
		theme("Tests of a", "Covers a. Your rule: what would TestA catch?", ids["TestA"]),
		theme("Tests of b", "Covers b. Your rule: what would TestB catch?", ids["TestB"])))
	note := "⚑ Covers a. Your rule: what would TestA catch?; Covers b. Your rule: what would TestB catch?"
	s := h.OpenMap("7", 40, 40)
	s.Keys("g", "g")
	expect(t, flat(s.Frame()), []string{"1 Code Area", note}, nil)
	s.Keys("enter")
	expect(t, flat(s.Frame()), []string{note}, nil)
}

func TestAnotherModelInGShowsItsCachedOverviewAfterARuleChange(t *testing.T) {
	h := apptest.New(t, sizes)
	h.Reply("claude", overviewReply("From sonnet"))
	s := h.Open("7", 120, 40)
	s.Keys("g", "g")
	h.Reply("claude", overviewReply("From opus"))
	s.Keys("G", "right", "esc")
	expect(t, s.Frame(), []string{"GOAL  From opus"}, nil)

	writeRepoRules(t, "acme/widgets", "- Ask for a unit on every size.\n")
	h.Reply("claude", overviewReply("With the rule"))
	s.Keys("G", "left", "esc")
	expect(t, s.Frame(), []string{"GOAL  From sonnet"}, nil)
	if n := overviewRuns(h); n != 2 {
		t.Errorf("closing G made it %d runs, want 2", n)
	}
	s.Keys("g", "g")
	expect(t, s.Frame(), []string{"GOAL  With the rule"}, nil)
}

func TestACachedOverviewKeepsItsCountsAfterARuleChange(t *testing.T) {
	var src strings.Builder
	src.WriteString("package widget\n")
	for i := range 80 {
		fmt.Fprintf(&src, "\nfunc F%d() {\n%s}\n", i, strings.Repeat("\t_ = \""+strings.Repeat("x", 140)+"\"\n", 18))
	}
	h := apptest.New(t, apptest.PR{Number: 7, Base: map[string]string{"widget/a.go": "package widget\n"}, Head: map[string]string{"widget/a.go": src.String()}})
	h.Reply("claude", overviewReply("Many"))
	saw := regexp.MustCompile(`Overview saw \d+ of \d+ Changes`)
	s := h.Open("7", 160, 30)
	s.Keys("g", "g")
	was := saw.FindString(s.Frame())
	if was == "" {
		t.Fatalf("the digest was not cut:\n%s", s.Frame())
	}
	writeRepoRules(t, "acme/widgets", strings.Repeat("- "+strings.Repeat("Ask ", 70)+"\n", 20))
	s = h.Open("7", 160, 30)
	if got := saw.FindString(s.Frame()); got != was {
		t.Errorf("the cached Overview says %q, was %q", got, was)
	}
	s.Keys("N") // the last Change, the first to be cut
	expect(t, s.Frame(), []string{"F79", "Not seen by the model"}, nil)
	s.Keys("n")
	expect(t, s.Frame(), []string{"F0 "}, []string{"Not seen by the model"})

	// A file from before r3 kept the counts: they are worked out.
	cache, _ := os.UserCacheDir()
	files, _ := filepath.Glob(filepath.Join(cache, "r3", "overview", "acme", "widgets", "*.json"))
	if len(files) != 1 {
		t.Fatalf("cached Overviews: %v", files)
	}
	if err := os.WriteFile(files[0], []byte(`{"goal":"Many","themes":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	writeRepoRules(t, "acme/widgets", "")
	if got := saw.FindString(h.Open("7", 160, 30).Frame()); got != was {
		t.Errorf("an old file says %q, want %q", got, was)
	}
}
