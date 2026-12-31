package tui_test

import (
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

func TestTheHeaderAndTheApprovalPromptShowTheStatus(t *testing.T) {
	pr := widgets
	pr.Head = map[string]string{"widget/size.go": widgets.Head["widget/size.go"], "go.sum": "example.com/a v1 h1:x\n"}
	h := apptest.New(t, pr)
	h.Status("FAILURE", "CONFLICTING", "CHANGES_REQUESTED")
	s := h.Open("7", 200, 30)
	expect(t, s.Frame(), []string{"checks failing · conflicts with main · changes requested"}, nil)

	s.Keys("Y")
	expect(t, s.Frame(), []string{"Y again approves #7 · checks failing · conflicts with main · changes requested · 2 unread (1 Noise)"}, nil)
	s.Keys("M")
	expect(t, s.Frame(), []string{"M again approves and merges #7 · checks failing"}, nil)

	s.Keys("esc", "esc", "l", "l", "x")
	h.Status("SUCCESS", "MERGEABLE", "APPROVED")
	s.Keys("Y") // asks again: GitHub may have moved on since the PR opened
	expect(t, s.Frame(), []string{"checks passed · approved", "Y again approves #7 · 1 unread (1 Noise)"}, []string{"checks failing"})
}

func TestTheStatusSaysWhenTheHeadMoved(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Status("SUCCESS", "MERGEABLE", "")
	s := h.Open("7", 200, 30)
	h.MoveHead(map[string]string{"new.go": "package widget\n"})
	h.Status("FAILURE", "MERGEABLE", "")
	s.Keys("Y")
	expect(t, s.Frame(), []string{"Y again approves #7 · new commits: ctrl+r"}, []string{"checks failing"})
}

// A token that may not read checks makes gh fail the whole query.
func TestAFailedStatusSaysNothingAndStopsNothing(t *testing.T) {
	h := apptest.New(t, widgets)
	h.Reply("gh", apptest.Reply{Args: []string{"api", "graphql"}, Has: "statusCheckRollup", Code: 1, Stderr: "Resource not accessible by personal access token"})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews", "-X", "POST"}, Stdout: `{"id":55}`})
	h.Reply("gh", apptest.Reply{Args: []string{"api", "repos/acme/widgets/pulls/7/reviews/55/events"}})
	s := h.Open("7", 200, 30)
	expect(t, s.Frame(), []string{"Large"}, []string{"checks", "not accessible"})
	s.Keys("Y")
	expect(t, s.Frame(), []string{"Y again approves #7 · 2 unread"}, []string{"checks", "not accessible"})
	s.Keys("Y")
	if f := s.Frame(); !strings.Contains(f, "Approved #7") {
		t.Errorf("a failed status query stopped the approval:\n%s", f)
	}
}
