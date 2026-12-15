package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
)

var overSty = lipgloss.NewStyle().Foreground(lipgloss.Color("203")).Bold(true)

var metricLabel = map[string]string{
	"cyclomatic": "cyc", "cognitive": "cogn", "length": "len",
	"statements": "stmts", "nesting": "nest", "params": "args",
}

// signalText is `cogn 1→17▲15`: before→after and, when over, the threshold.
// An added symbol has no before.
func signalText(s analysis.Signal) string {
	t := fmt.Sprintf("%s %d→%d", metricLabel[s.Metric], s.Before, s.After)
	if s.Before == 0 {
		t = fmt.Sprintf("%s %d", metricLabel[s.Metric], s.After)
	}
	if s.Over() {
		t += fmt.Sprintf("▲%d", s.Threshold)
	}
	return t
}

// signalBadges renders c's Signals: the ones the PR raised prominently, the rest dim
// and only when all is set (the code pane header).
func signalBadges(c *analysis.Change, all bool) string {
	var parts []string
	for _, s := range c.Signals {
		switch {
		case s.Raised():
			parts = append(parts, overSty.Render(signalText(s)))
		case all:
			parts = append(parts, dim.Render(signalText(s)))
		}
	}
	return strings.Join(parts, " ")
}

// overBadge is the tree's suffix for a Change: the Signals the PR raised over threshold.
// With room for fewer than minSym cells of the symbol it shrinks to a count,
// so the name the Reviewer navigates by stays readable.
func overBadge(c *analysis.Change, room int) string {
	b := signalBadges(c, false)
	if b == "" {
		return ""
	}
	if room-ansi.StringWidth(b)-2 >= min(minSym, ansi.StringWidth(c.Symbol)) {
		return "  " + b
	}
	n := 0
	for _, s := range c.Signals {
		if s.Raised() {
			n++
		}
	}
	return overSty.Render(fmt.Sprintf("  ▲%d", n))
}

const minSym = 16

// themeOver is the tree's suffix for a Theme: how many Signals the PR raised over threshold.
func (m *Model) themeOver(t analysis.Theme) string {
	n := app.ThemeRaisedSignals(m.review, t)
	if n == 0 {
		return ""
	}
	return overSty.Render(fmt.Sprintf("  %d over", n))
}

// signalOverlay is the box `?` opens on a Change with a Signal over its
// threshold, and the palette's "signals" opens on any Change: the registry
// row of each over Signal, or of all of them when none is over.
func (m *Model) signalOverlay() []string {
	c := m.change()
	ss := c.Signals
	var over []analysis.Signal
	for _, s := range ss {
		if s.Over() {
			over = append(over, s)
		}
	}
	if len(over) > 0 {
		ss = over
	}
	lines := []string{bold.Render("Signals of "+c.Symbol) + dim.Render("  (esc closes · :help for keys)"), ""}
	if len(ss) == 0 {
		return append(lines, dim.Render("This Change has no Signals: they are computed for functions in Go, Python, TypeScript and JavaScript."))
	}
	w := max(20, m.w-6)
	for _, s := range ss {
		row, _ := analysis.MetricFor(c.File, s.Metric)
		lines = append(lines, accent.Render(signalText(s))+dim.Render(fmt.Sprintf("  %s · threshold %d", row.Tool, row.Threshold)))
		for _, text := range []string{row.How, row.Source} {
			for _, l := range wrap(text, w) {
				lines = append(lines, "  "+l)
			}
		}
		lines = append(lines, "")
	}
	return lines
}

// onSignals reports that `?` should explain the current Change's Signals.
func (m *Model) onSignals() bool {
	if m.review == nil || len(m.review.Themes) == 0 || m.nav.focus == onTheme {
		return false
	}
	for _, s := range m.change().Signals {
		if s.Raised() {
			return true
		}
	}
	return false
}

func (m *Model) openSignals() {
	if m.review != nil && len(m.review.Themes) > 0 && m.nav.focus != onTheme {
		m.ov, m.ovTop = signalsOverlay, 0
	} else {
		m.note = "select a Change to see its Signals"
	}
}
