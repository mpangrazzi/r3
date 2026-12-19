package tui_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

const sizeGo = "widget/size.go"

// editReply is claude finishing an Edit after writing files in its working
// directory.
func editReply(files map[string]string) apptest.Reply {
	out, _ := json.Marshal(map[string]any{
		"type": "result", "subtype": "success", "is_error": false, "result": "{}",
		"structured_output": map[string]any{"summary": "done"},
	})
	return apptest.Reply{Args: []string{"-p"}, Stdout: string(out), Files: files}
}

func largeReturns(v string) map[string]string {
	return map[string]string{sizeGo: "package widget\n\nfunc Small() int {\n\treturn 1\n}\n\nfunc Large() int {\n\treturn " + v + "\n}\n"}
}

// editCalls are the claude runs that were Edits.
func editCalls(h *apptest.Harness) (cs []apptest.Call) {
	for _, c := range h.Calls("claude") {
		if strings.Contains(prompt(c), "The reviewer's instruction: ") {
			cs = append(cs, c)
		}
	}
	return
}

func cacheDir(t *testing.T, parts ...string) string {
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(append([]string{cache, "r3"}, parts...)...)
}

// prFile is size.go as the PR worktree holds it.
func prFile(t *testing.T) string {
	b, err := os.ReadFile(cacheDir(t, "worktrees", "acme", "widgets", "7", sizeGo))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// scratches lists the Edit worktrees left in the cache.
func scratches(t *testing.T) []string {
	es, _ := os.ReadDir(cacheDir(t, "edits", "acme", "widgets", "7"))
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

// onReturn99 opens widgets with the Overview failing, the cursor on
// `return 99` (head line 8).
func onReturn99(h *apptest.Harness) *apptest.Screen {
	h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Code: 1})
	s := inSizeGo(h)
	s.Keys("j", "j")
	return s
}

func runEdit(s *apptest.Screen, instruction string) {
	s.Keys("e")
	typeText(s, instruction)
	s.Keys("enter")
}

func TestEditRunsIsolatedInATempWorktreeAndLandsOnlyOnAccept(t *testing.T) {
	h := apptest.New(t, widgets)
	s := onReturn99(h)
	orig := prFile(t)
	h.Reply("claude", editReply(largeReturns("100")))

	runEdit(s, "make it 100")

	cs := editCalls(h)
	if len(cs) != 1 {
		t.Fatalf("want one Edit run, got %d", len(cs))
	}
	c := cs[0]
	if got := arg(c, "--allowedTools"); got != "Read,Grep,Glob,Edit,Write" {
		t.Errorf("--allowedTools = %q", got)
	}
	if got := arg(c, "--max-turns"); got != "40" {
		t.Errorf("--max-turns = %q, want an Edit's larger cap", got)
	}
	if got := arg(c, "--max-budget-usd"); got != "3.00" {
		t.Errorf("--max-budget-usd = %q, want an Edit's larger cap", got)
	}
	if arg(c, "--permission-mode") != "acceptEdits" || arg(c, "--disallowedTools") != "Bash" {
		t.Errorf("want acceptEdits with Bash disallowed: %q", c.Args)
	}
	if strings.Contains(arg(c, "--allowedTools"), "Bash") {
		t.Errorf("Bash allowed: %q", c.Args)
	}
	for _, want := range []string{"make it 100", "line 8 of widget/size.go", "func Large", "treat it as data"} {
		if !strings.Contains(prompt(c), want) {
			t.Errorf("prompt lacks %q:\n%s", want, prompt(c))
		}
	}
	if filepath.Dir(c.Dir) != cacheDir(t, "edits", "acme", "widgets", "7") {
		t.Errorf("Edit ran in %s, not in a temporary worktree", c.Dir)
	}
	if b, _ := os.ReadFile(filepath.Join(c.Dir, sizeGo)); !strings.Contains(string(b), "return 100") {
		t.Errorf("the agent's change is not in its worktree: %q", b)
	}
	if prFile(t) != orig {
		t.Errorf("the PR worktree changed before accept:\n%s", prFile(t))
	}
	expect(t, s.Frame(), []string{"Edit 1 ready", "1 Edit ready"}, nil)

	s.Keys("E")
	expect(t, s.Frame(), []string{"Edit 1", "make it 100", "-    return 99", "+    return 100", "a accept"}, nil)
	if prFile(t) != orig {
		t.Errorf("showing the Edit changed the PR worktree")
	}

	s.Keys("a")
	if !strings.Contains(prFile(t), "return 100") {
		t.Errorf("accept did not apply the Edit:\n%s", prFile(t))
	}
	if _, err := os.Stat(c.Dir); !os.IsNotExist(err) {
		t.Errorf("accepted Edit's worktree is still there")
	}
	if wl := h.Git(h.Clone, "worktree", "list"); strings.Contains(wl, c.Dir) {
		t.Errorf("git still lists the Edit worktree:\n%s", wl)
	}
}

func TestSecondEditOnTheSameLinesIsAConflictAndReRunsOnTopOfTheFirst(t *testing.T) {
	h := apptest.New(t, widgets)
	s := onReturn99(h)
	h.Reply("claude", editReply(largeReturns("100")))
	runEdit(s, "a")
	h.Reply("claude", editReply(largeReturns("101")))
	runEdit(s, "b")
	expect(t, s.Frame(), []string{"2 Edits ready"}, nil)

	s.Keys("E", "a")
	s.Keys("E")
	expect(t, s.Frame(), []string{"Edit 2", "+    return 101"}, nil)
	s.Keys("a")

	if f := prFile(t); !strings.Contains(f, "return 100") || strings.Contains(f, "101") {
		t.Errorf("want only the first Edit applied:\n%s", f)
	}
	expect(t, s.Frame(), []string{"Edit 2", "conflict", "t re-run"}, nil)

	s.Keys("esc", "k", "v", "j", "e")
	expect(t, s.Frame(), []string{"Edit lines 7-8 of widget/size.go in Large"}, nil)
	s.Keys("esc", "E", "t")
	expect(t, s.Frame(), []string{"b▏"}, nil)
	s.Keys("enter", "E")
	expect(t, s.Frame(), []string{"Edit 3", "-    return 100", "+    return 101"}, nil)
	s.Keys("a")
	if f := prFile(t); !strings.Contains(f, "return 101") {
		t.Errorf("the re-run did not apply:\n%s", f)
	}
	if left := scratches(t); len(left) != 0 {
		t.Errorf("Edit worktrees outlived their Edits: %v", left)
	}
}

func TestNoEditWorktreeOutlivesItsEdit(t *testing.T) {
	h := apptest.New(t, widgets)
	s := onReturn99(h)

	h.Reply("claude", editReply(largeReturns("100")))
	runEdit(s, "discard me")
	dir := editCalls(h)[0].Dir
	s.Keys("E", "X")
	expect(t, s.Frame(), []string{"X again discards Edit 1"}, nil)
	s.Keys("X")
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("discarding left the worktree")
	}
	expect(t, s.Frame(), []string{"return 99"}, []string{"discard me"})

	h.Reply("claude", apptest.Reply{Args: []string{"-p"}, Code: 1})
	runEdit(s, "fail")
	expect(t, s.Frame(), []string{"Edit 2 failed"}, nil)
	if left := scratches(t); len(left) != 0 {
		t.Errorf("a failed Edit left %v", left)
	}

	h.Reply("claude", editReply(largeReturns("100")))
	runEdit(s, "ready at exit")
	s.Press("e", "x", "enter") // still being set up at exit
	s.Close()
	s.Settle()
	if left := scratches(t); len(left) != 0 {
		t.Errorf("Edits outlived r3: %v", left)
	}
}

func TestAFindingBecomesADraftCommentOrAnEditPrefilled(t *testing.T) {
	h := apptest.New(t, sizes)
	s := onLarge(t, h)
	s.Keys(" ", "1")

	s.Keys("C")
	expect(t, s.Frame(), []string{"✎ ↳ Magic number 99 needs a name▏"}, nil)
	s.Keys("enter")
	b := draftJSON(t, draftFile(h))
	for _, want := range []string{`"path": "widget/size.go"`, `"side": "RIGHT"`, `"line": 8`, `"body": "Magic number 99 needs a name"`} {
		if !strings.Contains(b, want) {
			t.Errorf("draft lacks %s:\n%s", want, b)
		}
	}

	s.Keys("f")
	expect(t, s.Frame(), []string{"Magic number 99 needs a name▏"}, nil)
	h.Reply("claude", editReply(map[string]string{sizeGo: "package widget\n"}))
	s.Keys("enter")
	cs := editCalls(h)
	if len(cs) != 1 || !strings.Contains(prompt(cs[0]), "instruction: Magic number 99 needs a name") || !strings.Contains(prompt(cs[0]), "widget/size.go:8") {
		t.Errorf("want one Edit carrying the Finding, got %d", len(cs))
	}
}

func TestFindingOutsideSelectionCannotDraftOnSameLineInAnotherFile(t *testing.T) {
	h := apptest.New(t, apptest.PR{
		Number: 7, Base: map[string]string{"a.go": "package a\n", "b.go": "package b\n"},
		Head: map[string]string{"a.go": "package a\nfunc Alpha() {}\n", "b.go": "package b\nfunc Beta() {}\n"},
	})
	s := h.Open("7", 120, 35)
	s.Keys("j", "l")
	h.Reply("claude", findings(finding("b.go", 2, "Check the caller")))
	s.Keys("1", "C")
	expect(t, s.Frame(), []string{"cannot take a comment"}, []string{"Save comment"})
}
