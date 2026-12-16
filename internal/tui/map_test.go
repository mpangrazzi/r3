package tui_test

import (
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

func TestMapEntersCodeAreasDirectlyWithHighlightedAreaGoal(t *testing.T) {
	pr := apptest.PR{
		Number: 42,
		Title:  "Wire API handler to scoring engine",
		Author: "alice",
		Base: map[string]string{
			"api/handler.go": "package api\n\nfunc Handle() int { return 0 }\n",
			"core/score.go":  "package core\n\nfunc ComputeScore() int { return 1 }\n",
		},
		Head: map[string]string{
			"api/handler.go": "package api\n\nfunc Handle() int { return ComputeScore() }\n",
			"core/score.go":  "package core\n\nfunc ComputeScore() int { return 99 }\n",
		},
	}
	h := apptest.New(t, pr)
	s := h.OpenMap("42", 120, 34)

	// The PR Map: the Goal and the Themes, without Change-level detail.
	fr := s.Frame()
	checkSize(t, "map-overview", fr, 120, 34)
	expect(t, fr, []string{
		"GOAL   https://github.com/acme/widgets/pull/42",
		"PR Map · 2 Code Areas",
		"1. api",
		"2. core",
		"HOW CODE AREAS CONNECT",
		"calls ComputeScore",
	}, []string{"CHANGES (1)", "CODE AREA  "})

	// enter on Theme 2 (core) opens the Diff on that Theme, expanded in the tree.
	s.Keys("j", "enter")
	fr2 := s.Frame()
	checkSize(t, "code-areas-direct", fr2, 120, 34)
	expect(t, fr2, []string{"Code Areas", "CODE AREA  core", "← api (calls ComputeScore)", "ComputeScore"}, nil)

	// Press j + l to enter ComputeScore's diff directly.
	s.Keys("j", "l")
	fr3 := s.Frame()
	checkSize(t, "diff-from-area", fr3, 120, 34)
	expect(t, fr3, []string{"core/score.go", "← used by: Handle", "▌+ func ComputeScore() int { return 99 }"}, nil)

	// Tab back returns to the high-level PR Map.
	s.Keys("tab")
	expect(t, s.Frame(), []string{"PR Map · 2 Code Areas", "GOAL"}, nil)

	// l opens the selected Theme too, as everywhere else.
	s.Keys("k", "l")
	expect(t, s.Frame(), []string{"CODE AREA  api"}, []string{"PR Map ·"})
}

func TestMapActionsUseHighlightedCodeArea(t *testing.T) {
	h := apptest.New(t, sizes)
	s := h.OpenMap("7", 120, 34)
	h.Reply("claude", findings())
	s.Keys("j", "1")
	expect(t, s.Frame(), []string{"Code Area: api"}, nil)
	calls := insightCalls(h)
	if len(calls) != 1 || !strings.Contains(prompt(calls[0]), "func Serve") || strings.Contains(prompt(calls[0]), "func Large") {
		t.Errorf("Explain should only see the selected API area")
	}
	s.Keys("w")
	expect(t, s.Frame(), []string{"whole PR"}, nil)
	s.Keys("w", " ", "e")
	expect(t, s.Frame(), []string{"Edit Code Area: api"}, nil)
	s.Keys("esc", "n")
	expect(t, s.Frame(), []string{"Serve  api/api.go"}, nil)
	s.Keys("tab", "k", " ")
	expect(t, s.Frame(), []string{"Code Area: widget"}, []string{"Change: Serve"})
}

func TestMapCanScrollPastLastAreaToConnections(t *testing.T) {
	h := apptest.New(t, apptest.PR{
		Number: 42, Title: "Wire API to scoring",
		Base: map[string]string{"api/a.go": "package api\n", "core/c.go": "package core\n"},
		Head: map[string]string{"api/a.go": "package api\nfunc Handle() int { return ComputeScore() }\n", "core/c.go": "package core\nfunc ComputeScore() int { return 99 }\n"},
	})
	s := h.OpenMap("42", 80, 12)
	expect(t, s.Frame(), []string{"1. api"}, []string{"calls ComputeScore"})
	s.Keys("pgdown", "pgdown")
	expect(t, s.Frame(), []string{"calls ComputeScore"}, nil)
	s.Keys("pgup", "pgup")
	expect(t, s.Frame(), []string{"1. api"}, nil)
}
