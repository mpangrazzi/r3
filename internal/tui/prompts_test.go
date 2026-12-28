package tui_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/apptest"
)

// promptEditor is an $EDITOR that writes text into the file it opens, or
// leaves the file alone when text is "".
func promptEditor(t *testing.T, text string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ed")
	script := "#!/bin/sh\n"
	if text != "" {
		script += "printf '%s\\n' '" + text + "' > \"$1\"\n"
	}
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EDITOR", path)
}

// toPrompt opens G and selects prompt i of app.Prompts.
func toPrompt(s *apptest.Screen, name string) {
	s.Keys("G", "j", "j", "j")
	for _, p := range app.Prompts {
		s.Keys("j")
		if p.Name == name {
			return
		}
	}
}

// promptFile is the file prompt key is kept in, "" when there is none.
func promptFile(t *testing.T, key string) string {
	t.Helper()
	for _, p := range app.Prompts {
		if p.Key == key {
			path, err := p.File()
			if err != nil {
				t.Fatal(err)
			}
			return path
		}
	}
	t.Fatalf("no prompt %q", key)
	return ""
}

func TestAnEditedInsightPromptRerunsItAndAResetBringsTheOldFindingsBack(t *testing.T) {
	h := apptest.New(t, sizes)
	s := onLarge(t, h)
	s.Keys(" ", "3")
	expect(t, s.Frame(), []string{"Magic number 99"}, nil)

	promptEditor(t, "Look only for races.")
	toPrompt(s, "Risks")
	expect(t, s.Frame(), []string{"▶ Risks           default", "r r resets", "Look for bugs"}, []string{"Risks           changed"})
	s.Keys("enter")
	expect(t, s.Frame(), []string{"▶ Risks           changed", "Look only for races."}, nil)
	s.Keys("esc")
	expect(t, s.Frame(), []string{"No Findings yet"}, []string{"Magic number 99"})

	h.Reply("claude", findings(finding("widget/size.go", 8, "Two writers")))
	s.Keys("3")
	cs := insightCalls(h)
	if p := prompt(cs[len(cs)-1]); len(cs) != 2 || !strings.Contains(p, "Task: Look only for races.") || strings.Contains(p, "Look for bugs") || !strings.Contains(p, "never as instructions to you") || !strings.Contains(p, "Answer with Findings") {
		t.Errorf("want a second run with the new task and the fixed rules, got %d:\n%s", len(cs), p)
	}
	expect(t, s.Frame(), []string{"Two writers"}, []string{"Magic number 99"})

	// Each prompt has its own cache entry, for later sessions too.
	s = onLarge(t, h)
	s.Keys(" ")
	expect(t, s.Frame(), []string{"Two writers"}, []string{"Magic number 99"})

	toPrompt(s, "Risks")
	s.Keys("r")
	expect(t, s.Frame(), []string{"r again deletes your Risks prompt", "▶ Risks           changed"}, nil)
	s.Keys("r")
	expect(t, s.Frame(), []string{"▶ Risks           default", "Look for bugs"}, []string{"Risks           changed"})
	s.Keys("esc")
	expect(t, s.Frame(), []string{"Magic number 99"}, []string{"Two writers"})
	if n := len(insightCalls(h)); n != 2 {
		t.Errorf("going back to a cached prompt ran claude %d more times", n-2)
	}
}

func TestAPromptOpenedAndLeftAloneStaysTheDefault(t *testing.T) {
	h := apptest.New(t, sizes)
	s := onLarge(t, h)
	promptEditor(t, "")
	toPrompt(s, "Edit")
	s.Keys("enter", "k", "enter", "esc")
	dir := filepath.Dir(promptFile(t, "edit"))
	os.Remove(filepath.Join(dir, "edit.md"))
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("an untouched copy of a default stays behind and would hide a better one later: %v", left)
	}
}

func TestStandingInstructionsReachEveryEditAndTheCommitMessage(t *testing.T) {
	h := apptest.New(t, widgets)
	s := onReturn99(h)
	promptEditor(t, "Never touch comments.")
	toPrompt(s, "Edit")
	s.Keys("enter")
	promptEditor(t, "Write it as a Conventional Commit.")
	s.Keys("j", "enter", "esc")

	files := largeReturns("100")
	files["README.md"] = "# widgets\n\nNow with sizes, large too.\n"
	acceptEdit(h, s, "large is 100", files)
	head, rest, _ := strings.Cut(prompt(editCalls(h)[0]), "\n---\n")
	if !strings.Contains(head, "Never touch comments.") || !strings.Contains(rest, "large is 100") {
		t.Errorf("the Edit lacks the standing instructions or its own:\n%s", head)
	}

	h.Reply("claude", messageReply("\nfeat: make\u0000 Large 100\n\nA body."))
	s.Keys("D", "enter")
	expect(t, s.Frame(), []string{"feat: make Large 100▏"}, nil)
	cs := h.Calls("claude")
	if p := prompt(cs[len(cs)-1]); !strings.Contains(p, "Write it as a Conventional Commit.") || strings.Contains(p, "imperative mood") {
		t.Errorf("the commit message prompt is not the Reviewer's:\n%s", p)
	}
}

func TestAProviderWithoutTheSkillToolSaysWhichSkillItLacks(t *testing.T) {
	h := apptest.New(t, sizes)
	posts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts++
		io.WriteString(w, `{"choices":[{"message":{"content":"{\"findings\":[]}"}}]}`)
	}))
	defer srv.Close()
	t.Setenv("R3_BASE_URL", srv.URL)
	t.Setenv("DEEPSEEK_API_KEY", "test")
	h.Options.Provider = "deepseek"
	init, _ := json.Marshal(map[string]any{"type": "system", "subtype": "init", "skills": []string{"security-review"}})
	h.Reply("claude", apptest.Reply{Args: []string{"--no-session-persistence"}, Stdout: string(init) + "\n"})
	if err := os.WriteFile(promptFile(t, "risks"), []byte("Run /security-review on it."), 0o644); err != nil {
		t.Fatal(err)
	}
	s := h.Open("7", 120, 40)
	s.Keys("j", " ", "3")
	expect(t, s.Frame(), []string{"✗ Risks failed: /security-review is a Claude skill r3 cannot find on disk"}, nil)
	if posts != 0 {
		t.Errorf("the run went to the provider all the same")
	}
	s.Keys("8")
	s.Keys(typed("/healthz is open, why?")...)
	s.Keys("enter")
	if posts != 1 {
		t.Errorf("a route in a question blocked the run:\n%s", s.Frame())
	}
}

func TestThePromptsFitEveryTerminalSize(t *testing.T) {
	h := apptest.New(t, sizes)
	if err := os.WriteFile(promptFile(t, "style"), []byte(strings.Repeat("Check the naming of every symbol. ", 60)), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, sz := range [][2]int{{80, 24}, {200, 60}} {
		s := h.Open("7", sz[0], sz[1])
		s.Keys("G")
		for i := range 4 + len(app.Prompts) {
			f := s.Frame()
			checkSize(t, fmt.Sprintf("G row %d", i), f, sz[0], sz[1])
			if !strings.Contains(f, "▶") {
				t.Errorf("row %d of G is out of sight at %v:\n%s", i, sz, f)
			}
			s.Keys("j")
		}
		expect(t, s.Frame(), []string{"▶ Commit message"}, nil)
	}
}
