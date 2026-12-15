package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
)

type stackSwitchMsg struct {
	pr  github.PR
	wt  repo.Worktree
	err error
}

func (m *Model) stackIdx() int {
	for i, s := range m.pr.Stack {
		if s.Number == m.pr.Number {
			return i
		}
	}
	return -1
}

func (m *Model) prevStackPR() tea.Cmd { return m.stepStack(-1) }
func (m *Model) nextStackPR() tea.Cmd { return m.stepStack(1) }

func (m *Model) stepStack(delta int) tea.Cmd {
	if len(m.pr.Stack) <= 1 {
		m.note = "not part of a PR stack"
		return nil
	}
	idx := m.stackIdx()
	if idx < 0 {
		return nil
	}
	next := idx + delta
	if next < 0 || next >= len(m.pr.Stack) {
		if delta < 0 {
			m.note = "already at the bottom PR of the stack"
		} else {
			m.note = "already at the top PR of the stack"
		}
		return nil
	}
	target := m.pr.Stack[next]
	m.note = fmt.Sprintf("Opening stack PR #%d…", target.Number)
	r := m.repo
	return func() tea.Msg {
		pr, wt, _, err := app.OpenPRNumber(r, target.Number)
		return stackSwitchMsg{pr: pr, wt: wt, err: err}
	}
}

func (m *Model) applyStackSwitch(msg stackSwitchMsg) tea.Cmd {
	if msg.err != nil {
		m.note = "Could not open stack PR: " + msg.err.Error()
		return nil
	}
	if len(msg.pr.Stack) == 0 { // cached before it knew its stack: refresh fills it
		msg.pr.Stack = m.pr.Stack
	}
	return m.resetForPR(msg.pr, msg.wt)
}

// stackLine renders a single docked bar showing the PR stack bottom-to-top,
// or "" when the PR is standalone.
func (m *Model) stackLine() string {
	if len(m.pr.Stack) <= 1 {
		return ""
	}
	p := currentPalette
	idx := m.stackIdx()
	tag := lipgloss.NewStyle().Background(p.cyanColor).Foreground(p.tabActiveFG).Bold(true).Render(fmt.Sprintf(" STACK %d/%d ", idx+1, len(m.pr.Stack)))
	arrow := lipgloss.NewStyle().Foreground(p.textMuted).Render(" → ")
	var parts []string
	for i, s := range m.pr.Stack {
		label := fmt.Sprintf("#%d %s", s.Number, ansi.Truncate(s.Title, 20, "…"))
		if i == idx {
			parts = append(parts, lipgloss.NewStyle().Background(p.tabActiveBG).Foreground(p.tabActiveFG).Bold(true).Render(" "+label+" "))
		} else {
			parts = append(parts, lipgloss.NewStyle().Foreground(p.textPrimary).Render(label))
		}
	}
	hint := dim.Render("  ({ / } switch PR)")
	return barLine(tag+" "+strings.Join(parts, arrow)+hint, m.w, p.footerBG)
}
