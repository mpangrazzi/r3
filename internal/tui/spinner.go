package tui

import (
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
)

var spinFrames = [...]string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type spinTickMsg struct{}

func (m *Model) spinFrame() string {
	return spinFrames[m.spinIdx%len(spinFrames)]
}

// isLoading reports whether any asynchronous operation is currently in flight.
func (m *Model) isLoading() bool {
	if len(m.ag.busy) > 0 {
		return true
	}
	if m.screen == inboxScreen && m.inbox != nil {
		return !m.inbox.loaded || m.inbox.refreshing || m.inbox.opening > 0
	}
	if m.review == nil && m.err == nil {
		return true
	}
	if m.parsing || m.wtMaking != "" || m.llm.cancel != nil || m.runningCount() > 0 || m.rv.phase == submitting || len(m.acting) > 0 || m.ed.dl.busy != "" {
		return true
	}
	for _, e := range m.ed.list {
		if e.step == queued || e.step == editing {
			return true
		}
	}
	return false
}

func (m *Model) ensureSpinner() tea.Cmd {
	if m.spinning || !m.isLoading() || os.Getenv("R3_NO_SPINNER") == "1" {
		return nil
	}
	m.spinning = true
	return tea.Tick(140*time.Millisecond, func(time.Time) tea.Msg { return spinTickMsg{} })
}

func (m *Model) handleSpinTick() tea.Cmd {
	m.spinning = false
	if !m.isLoading() {
		return nil
	}
	m.spinIdx = (m.spinIdx + 1) % len(spinFrames)
	return m.ensureSpinner()
}
