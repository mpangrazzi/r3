package tui

import (
	"cmp"
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
)

// statusMsg is GitHub's Status of the PR named by key (see prKey).
type statusMsg struct {
	key string
	st  github.Status
}

// prKey names the PR on screen, so that an answer that comes after the
// Reviewer opened another one is dropped.
func (m *Model) prKey() string {
	return fmt.Sprintf("%s/%s#%d", m.repo.Owner, m.repo.Name, m.pr.Number)
}

// loadStatus asks GitHub for the PR's checks, conflicts and review decision.
// A failure says nothing: r3 then knows no more than it did.
func (m *Model) loadStatus() tea.Cmd {
	if m.IsCommit() {
		return nil
	}
	key, owner, name, n := m.prKey(), m.repo.Owner, m.repo.Name, m.pr.Number
	return func() tea.Msg {
		st, err := github.FetchStatus(owner, name, n)
		if err != nil {
			return nil
		}
		return statusMsg{key, st}
	}
}

func (m *Model) statusFlags() []app.StatusFlag {
	return app.StatusFlags(m.gs, cmp.Or(m.wt.Head, m.pr.HeadSHA), m.pr.BaseRef, "ctrl+r")
}

// statusTag is the header's word on the PR's Status.
func (m *Model) statusTag() string {
	s := ""
	for _, f := range m.statusFlags() {
		sty := dim
		if f.Against {
			sty = delSty
		}
		s += dim.Render(" · ") + sty.Render(f.Text)
	}
	return s
}

// armedLine is the status line of a key pressed once. For Y and M it adds
// what speaks against going on, which may still arrive while it shows.
func (m *Model) armedLine() string {
	s := m.armedNote
	if m.armed != "Y" && m.armed != "M" {
		return s
	}
	for _, f := range m.statusFlags() {
		if f.Against {
			s += " · " + f.Text
		}
	}
	if m.parsing || m.review == nil {
		return s + " · unread Changes not counted yet"
	}
	unread, noise := 0, 0
	for id, c := range m.review.Changes {
		if !m.reviewed(id) {
			unread++
			if c.Noise != "" {
				noise++
			}
		}
	}
	if unread > 0 {
		s += fmt.Sprintf(" · %d unread", unread)
	}
	if noise > 0 {
		s += fmt.Sprintf(" (%d Noise)", noise)
	}
	return s
}
