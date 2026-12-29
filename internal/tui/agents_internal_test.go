package tui

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
)

func TestAgentsOffBareRepo(t *testing.T) {
	m := &Model{repo: &repo.Repo{Owner: "o", Name: "r", Dir: t.TempDir(), Bare: true}}
	got := m.agentsOff()
	want := "Agent Sessions need a local clone: run r3 from inside a clone of o/r"
	if got != want {
		t.Fatalf("agentsOff() = %q, want %q", got, want)
	}
	if cmd := m.openAgents(); cmd != nil || m.ov != noOverlay || m.note != want {
		t.Fatalf("openAgents() on bare repo: cmd=%v ov=%v note=%q", cmd, m.ov, m.note)
	}
}

func TestDeliveryStaleMessagesIgnoredAndArmedNoteWins(t *testing.T) {
	ed := &edit{n: 1, instr: "fix", step: accepted, via: bySuggestion}
	m := &Model{
		repo:      &repo.Repo{Owner: "o", Name: "r", Dir: t.TempDir()},
		pr:        github.PR{Number: 2, HeadSHA: "h2"},
		wt:        repo.Worktree{Path: "/wt/2", Head: "h2"},
		screen:    reviewScreen,
		w:         120,
		rv:        reviewState{key: "o/r#2", edit: -1},
		ed:        editState{list: []*edit{ed}, dl: deliverState{busy: "Pushing...", commit: []*edit{ed}}},
		ag:        agentsState{busy: map[string]string{"deliver-sugs": "converting"}},
		armed:     "Y",
		armedNote: "Y again approves #2",
		note:      "background update",
	}

	m.deliveryUpdate(deliveredSugsMsg{pr: 1, head: "h1", done: []*edit{ed}})
	if len(m.rv.draft.Comments) != 0 || ed.step != accepted || m.armed != "Y" {
		t.Fatalf("stale PR deliveredSugsMsg mutated state: drafts=%d step=%v armed=%q", len(m.rv.draft.Comments), ed.step, m.armed)
	}

	m.deliveryUpdate(deliveredSugsMsg{pr: 2, head: "h1", done: []*edit{ed}})
	if len(m.rv.draft.Comments) != 0 || ed.step != accepted || m.armed != "Y" {
		t.Fatalf("stale head deliveredSugsMsg mutated state: drafts=%d step=%v armed=%q", len(m.rv.draft.Comments), ed.step, m.armed)
	}

	m.deliveryUpdate(pushedMsg{pr: 1, head: "h1", sha: "deadbeef"})
	if ed.step != accepted || m.ed.dl.pushed != "" || m.ed.dl.busy == "" || m.armed != "Y" {
		t.Fatalf("stale PR pushedMsg mutated state: step=%v pushed=%q busy=%q armed=%q", ed.step, m.ed.dl.pushed, m.ed.dl.busy, m.armed)
	}

	m.deliveryUpdate(pushedMsg{pr: 2, head: "h1", sha: "deadbeef"})
	if ed.step != accepted || m.ed.dl.pushed != "" || m.ed.dl.busy != "" || m.ed.dl.commit != nil || m.armed != "Y" {
		t.Fatalf("stale head pushedMsg left bad state: step=%v pushed=%q busy=%q commit=%d armed=%q", ed.step, m.ed.dl.pushed, m.ed.dl.busy, len(m.ed.dl.commit), m.armed)
	}

	if plain := m.status(); !strings.Contains(plain, "Y again approves #2") {
		t.Fatalf("status lost armedNote under m.note: %q", plain)
	}
	if plain := m.overlayStatus(); !strings.Contains(plain, "Y again approves #2") {
		t.Fatalf("overlayStatus lost armedNote under m.note: %q", plain)
	}
}

func TestPushedMsgMatchesMovedHead(t *testing.T) {
	ed := &edit{n: 1, instr: "fix", step: accepted, via: byCommit}
	m := &Model{
		repo:      &repo.Repo{Owner: "o", Name: "r", Dir: t.TempDir()},
		pr:        github.PR{Number: 2, HeadSHA: "h2", HeadRepo: "o/r", HeadRef: "feat"},
		wt:        repo.Worktree{Path: "/wt/2", Head: "h2"},
		screen:    reviewScreen,
		rv:        reviewState{key: "o/r#2", edit: -1},
		ed:        editState{list: []*edit{ed}, dl: deliverState{busy: "Pushing...", commit: []*edit{ed}}},
		armed:     "Y",
		armedNote: "Y again approves #2",
	}

	m.deliveryUpdate(pushedMsg{pr: 2, head: "h1", sha: "deadbeef"})
	if ed.step != accepted || m.ed.dl.pushed != "" || m.ed.dl.busy != "" || m.ed.dl.commit != nil || m.armed != "Y" {
		t.Fatalf("mismatched sha mutated state: step=%v pushed=%q busy=%q commit=%d armed=%q", ed.step, m.ed.dl.pushed, m.ed.dl.busy, len(m.ed.dl.commit), m.armed)
	}

	m.ed.dl.busy, m.ed.dl.commit = "Pushing...", []*edit{ed}
	m.deliveryUpdate(pushedMsg{pr: 2, head: "h1", sha: "h2"})
	if ed.step != delivered || m.ed.dl.pushed != "h2" || m.ed.dl.busy != "" || m.ed.dl.commit != nil || m.armed != "" || m.armedNote != "" {
		t.Fatalf("matching moved-head push did not finalize: step=%v pushed=%q busy=%q commit=%d armed=%q armedNote=%q",
			ed.step, m.ed.dl.pushed, m.ed.dl.busy, len(m.ed.dl.commit), m.armed, m.armedNote)
	}
	if !strings.Contains(m.note, "Pushed h2 to o/r feat") {
		t.Fatalf("note = %q, want Pushed h2 to o/r feat", m.note)
	}
}

func TestAnApprovalOnItsWayCannotBeSentAgain(t *testing.T) {
	for key, act := range map[string]func(*Model) tea.Cmd{"Y": (*Model).approve, "M": (*Model).merge} {
		m := &Model{repo: &repo.Repo{Owner: "o", Name: "r", Dir: t.TempDir()}, pr: github.PR{Number: 2, HeadSHA: "h2"}, screen: reviewScreen,
			rv: reviewState{key: "o/r#2", edit: -1}}
		act(m)
		if act(m) == nil {
			t.Fatalf("%s twice sends nothing", key)
		}
		if cmd, taken := m.reviewUpdate(tea.KeyPressMsg{Code: 'x', Text: key}); cmd != nil || !taken {
			t.Errorf("%s goes through while GitHub has not answered", key)
		}
		m.reviewUpdate(actedMsg{err: errors.New("offline")})
		if m.rv.phase != reading {
			t.Errorf("%s cannot be tried again after a failure", key)
		}
	}
}

func TestActedMsgDisarms(t *testing.T) {
	m := &Model{
		repo:      &repo.Repo{Owner: "o", Name: "r", Dir: t.TempDir()},
		pr:        github.PR{Number: 2, HeadSHA: "h2"},
		screen:    reviewScreen,
		rv:        reviewState{key: "o/r#2", edit: -1, draft: app.Draft{Summary: "lgtm"}},
		armed:     "Y",
		armedNote: "Y again approves #2 with 1 Draft Comment",
	}
	m.reviewUpdate(actedMsg{note: "Approved #2", approved: true})
	if m.armed != "" || m.armedNote != "" {
		t.Fatalf("actedMsg left armed=%q armedNote=%q", m.armed, m.armedNote)
	}
	if m.rv.note != "Approved #2" || m.rv.draft.Summary != "" {
		t.Fatalf("actedMsg state = note:%q summary:%q", m.rv.note, m.rv.draft.Summary)
	}
}

func TestInboxAgentsAfterQuitDoesNotLeakPresetsAndBlocksNew(t *testing.T) {
	home := t.TempDir()
	bin := t.TempDir()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("XDG_CACHE_HOME", home)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("R3_NO_SPINNER", "1")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	gitRun := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=t@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	gitRun("init", "-q", "-b", "main")
	if err := os.MkdirAll(filepath.Join(dir, ".r3", "presets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".r3", "presets", "security.md"), []byte("PR1 repo preset.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun("add", "-A")
	gitRun("commit", "-q", "-m", "base")
	base := gitRun("rev-parse", "HEAD")

	wt := repo.Worktree{Path: dir, Base: base, Head: base}
	m := &Model{
		repo:   &repo.Repo{Owner: "o", Name: "r", Dir: dir},
		pr:     github.PR{Number: 1, HeadSHA: base},
		wt:     wt,
		screen: reviewScreen,
		inbox:  &inboxState{},
		ag: agentsState{
			sessions: map[int][]app.AgentSession{
				1: {{Session: agent.Session{ID: "s1"}, PR: 1, Preset: "deep"}},
			},
		},
	}

	m.showAgents(m.pr, m.wt)
	if _, ok := m.presetInfo("security"); !ok {
		t.Fatal("expected PR #1 repo preset before quitting to Inbox")
	}
	m.ag.p.anyway = "security"
	m.invalidateAgentFiles()
	if m.ag.p.anyway != "" {
		t.Fatalf("invalidateAgentFiles left anyway=%q", m.ag.p.anyway)
	}
	m.ov = noOverlay

	m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if m.screen != inboxScreen || m.wt != (repo.Worktree{}) {
		t.Fatalf("after q: screen=%v wt=%+v, want inboxScreen and empty wt", m.screen, m.wt)
	}

	m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	if m.ov != agentsOverlay || !m.ag.p.all || m.ag.p.wt != (repo.Worktree{}) {
		t.Fatalf("after ctrl+a: ov=%v all=%v wt=%+v", m.ov, m.ag.p.all, m.ag.p.wt)
	}
	for _, p := range m.ag.presets {
		if p.Source == "repo" {
			t.Fatalf("ctrl+a leaked repo preset from prior PR: %+v", p)
		}
	}

	m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	if m.ag.p.naming.on {
		t.Fatal("n opened new-preset prompt in all-sessions mode")
	}
}
