package tui

import (
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
)

func TestAgentsOffBareRepo(t *testing.T) {
	m := &Model{repo: &repo.Repo{Owner: "o", Name: "r", Dir: t.TempDir(), Bare: true}}
	got := m.agentsOff()
	want := "Agent Sessions need a local clone: Claude Code requires workspace trust on the clone"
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
