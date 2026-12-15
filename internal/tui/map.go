package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
)

type tabMode int

const (
	mapTab  tabMode = iota // Map: high-level PR overview
	diffTab                // Diff: the Theme tree and the code pane
)

// mapState tracks navigation inside the high-level Map tab.
type mapState struct {
	theme   int // selected Theme index
	top     int // vertical scroll offset
	bodyY   int // top terminal Y of the Map panel content (for mouse clicks)
	rowHits []int
}

// mapKey handles keyboard navigation on the Map tab.
// enter or l opens the selected Theme in Diff.
func (m *Model) mapKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if m.tab != mapTab || m.review == nil || len(m.review.Themes) == 0 {
		return nil, false
	}
	ts := m.review.Themes
	m.mp.theme = clamp(m.mp.theme, 0, len(ts)-1)

	switch msg.String() {
	case "tab", "enter":
		m.enterDiffFromMap(m.mp.theme)
		return nil, true
	case "l", "right":
		m.enterDiffFromMap(m.mp.theme)
		return nil, true
	case "j", "down":
		m.mp.theme = clamp(m.mp.theme+1, 0, len(ts)-1)
		return nil, true
	case "k", "up":
		m.mp.theme = clamp(m.mp.theme-1, 0, len(ts)-1)
		return nil, true
	case "pgdown", "ctrl+d":
		m.mp.theme = clamp(m.mp.theme+4, 0, len(ts)-1)
		return nil, true
	case "pgup", "ctrl+u":
		m.mp.theme = clamp(m.mp.theme-4, 0, len(ts)-1)
		return nil, true
	}
	return nil, false
}

// mapClick opens the clicked Theme in Diff.
func (m *Model) mapClick(y int) bool {
	if m.tab != mapTab || m.review == nil || len(m.review.Themes) == 0 {
		return false
	}
	rel := y - m.mp.bodyY
	if rel < 0 || rel >= len(m.mp.rowHits) {
		return false
	}
	idx := m.mp.rowHits[rel]
	if idx < 0 {
		return false
	}
	m.enterDiffFromMap(idx)
	return true
}

// enterDiffFromMap switches to Diff on Theme ti, expanded in the tree.
func (m *Model) enterDiffFromMap(ti int) {
	m.tab = diffTab
	if m.review == nil || len(m.review.Themes) == 0 {
		return
	}
	ti = clamp(ti, 0, len(m.review.Themes)-1)
	m.nav.theme = ti
	m.nav.open[ti] = true
	m.nav.change = 0
	m.nav.focus = onTheme
}

// renderMap renders the high-level PR Map landing view.
func (m *Model) renderMap(bodyH, topY int) string {
	p := currentPalette
	m.mp.bodyY = topY + 1 // 1 line for panel top border
	m.mp.rowHits = nil

	if m.err != nil {
		return panel("Error", "", wrap("Could not open the PR: "+m.err.Error(), max(20, m.w-4)), m.w, bodyH, true, p.mainBG, scrollInfo{})
	}
	if m.review == nil {
		msg := fmt.Sprintf("%s Fetching pull/%d/head…", m.spinFrame(), m.pr.Number)
		if m.wt.Path != "" {
			msg = m.spinFrame() + " Reading the diff…"
		}
		return panel("PR Map", "", []string{"", "  " + dim.Render(msg)}, m.w, bodyH, true, p.mainBG, scrollInfo{})
	}
	if len(m.review.Themes) == 0 {
		return panel("PR Map", "", []string{"", "  " + dim.Render("This PR changes nothing.")}, m.w, bodyH, true, p.mainBG, scrollInfo{})
	}

	m.mp.theme = clamp(m.mp.theme, 0, len(m.review.Themes)-1)
	iw := panelInnerW(m.w)
	ih := max(1, bodyH-2)

	lines, hits, curStart, curEnd := m.renderOverviewList(iw)
	if curEnd >= m.mp.top+ih {
		m.mp.top = curEnd - ih + 1
	}
	if curStart < m.mp.top {
		m.mp.top = curStart
	}
	m.mp.top = clamp(m.mp.top, 0, max(0, len(lines)-ih))
	vis := lines[min(m.mp.top, len(lines)):]
	if m.mp.top < len(hits) {
		m.mp.rowHits = hits[m.mp.top:]
	}
	title := fmt.Sprintf("PR Map · %d %s", len(m.review.Themes), plural(len(m.review.Themes), "Code Area"))
	sub := "enter opens a Code Area"
	if m.parsing {
		sub = m.spinFrame() + " parsing symbols…"
	}
	return panel(title, sub, vis, m.w, bodyH, true, p.mainBG, scrollInfo{top: m.mp.top, visible: ih, total: len(lines)})
}

// renderOverviewList renders the Themes with their summaries and whys.
func (m *Model) renderOverviewList(iw int) (lines []string, hits []int, curStart, curEnd int) {
	p := currentPalette
	textW := min(96, max(20, iw-6))
	appendRow := func(s string, hit int) {
		lines = append(lines, s)
		hits = append(hits, hit)
	}

	for ti, t := range m.review.Themes {
		if ti > 0 {
			appendRow("", -1)
		}
		isSel := ti == m.mp.theme
		if isSel {
			curStart = len(lines)
		}

		add, del := m.review.ThemeStat(t)
		stat := addSty.Render(fmt.Sprintf("+%d", add)) + " " + delSty.Render(fmt.Sprintf("-%d", del))
		count := dim.Render(fmt.Sprintf("%d %s", len(t.ChangeIDs), plural(len(t.ChangeIDs), "change")))
		prog := ""
		if !t.Noise && !m.parsing {
			done, total := m.progress(t.ChangeIDs)
			if total > 0 {
				prog = dim.Render(fmt.Sprintf(" · %d/%d reviewed", done, total))
			}
		}

		numTag := lipgloss.NewStyle().Foreground(p.accentColor).Bold(true).Render(fmt.Sprintf("%d.", ti+1))
		meta := "  " + count + "  " + stat + prog
		titleBudget := max(12, iw-ansi.StringWidth(numTag)-ansi.StringWidth(meta)-4)
		titleLine := numTag + " " + bold.Render(ansi.Truncate(t.Title, titleBudget, "…")) + meta
		if isSel {
			appendRow(activeRow(titleLine, iw), ti)
		} else {
			appendRow("  "+titleLine, ti)
		}

		summary := app.ThemeSummary(m.review, ti)
		for wl := range strings.SplitSeq(ansi.Wrap(summary, textW, ""), "\n") {
			if isSel {
				appendRow("     "+lipgloss.NewStyle().Foreground(p.textPrimary).Render(wl), ti)
			} else {
				appendRow("     "+dim.Render(wl), ti)
			}
		}
		if t.Why != "" {
			sty := dim
			if isSel {
				sty = warn
			}
			for wl := range strings.SplitSeq(ansi.Wrap("⚑ "+t.Why, textW, ""), "\n") {
				appendRow("     "+sty.Render(wl), ti)
			}
		}
		if isSel {
			curEnd = len(lines) - 1
		}
	}

	if len(m.review.ThemeEdges) > 0 {
		appendRow("", -1)
		appendRow("  "+dim.Render(strings.Repeat("─", max(10, iw-4))), -1)
		appendRow("  "+lipgloss.NewStyle().Foreground(p.cyanColor).Bold(true).Render("HOW CODE AREAS CONNECT"), -1)
		edgeW := max(20, iw-6)
		for _, e := range m.review.ThemeEdges {
			if e.From < 0 || e.From >= len(m.review.Themes) || e.To < 0 || e.To >= len(m.review.Themes) {
				continue
			}
			touches := e.From == m.mp.theme || e.To == m.mp.theme
			text := fmt.Sprintf("%d. %s  →  %d. %s  (%s)", e.From+1, m.review.Themes[e.From].Title, e.To+1, m.review.Themes[e.To].Title, e.Label)
			for wl := range strings.SplitSeq(ansi.Wrap(text, edgeW, ""), "\n") {
				if touches {
					appendRow("    "+lipgloss.NewStyle().Foreground(p.textPrimary).Render(wl), -1)
				} else {
					appendRow("    "+dim.Render(wl), -1)
				}
			}
		}
	}
	return lines, hits, curStart, curEnd
}

// relatedStrip renders a compact "Related in this PR" line for the code pane header.
func (m *Model) relatedStrip(c *analysis.Change, w int) string {
	in, out := app.RelatedChangeLinks(m.review, c.ID)
	if len(in) == 0 && len(out) == 0 {
		return ""
	}
	var parts []string
	if len(in) > 0 {
		var names []string
		for _, l := range in[:min(3, len(in))] {
			names = append(names, l.Symbol)
		}
		label := "← used by: " + strings.Join(names, ", ")
		if len(in) > 3 {
			label += fmt.Sprintf(" +%d", len(in)-3)
		}
		parts = append(parts, label)
	}
	if len(out) > 0 {
		var names []string
		for _, l := range out[:min(3, len(out))] {
			names = append(names, l.Symbol)
		}
		label := "→ uses: " + strings.Join(names, ", ")
		if len(out) > 3 {
			label += fmt.Sprintf(" +%d", len(out)-3)
		}
		parts = append(parts, label)
	}
	p := currentPalette
	return lipgloss.NewStyle().Foreground(p.cyanColor).Render(ansi.Truncate(strings.Join(parts, "   "), w, "…"))
}
