package tui

import (
	"fmt"

	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
)

// themeLabel is a Theme's tree row in w cells: the counts, risk marker and
// over count are the suffix, and only the title gives way to fit.
func (m *Model) themeLabel(ti, w int) string {
	t := m.review.Themes[ti]
	arrow := "▸ "
	if m.nav.open[ti] {
		arrow = "▾ "
	}
	suffix := dim.Render(fmt.Sprintf("  %d", len(t.ChangeIDs))) + riskMark(m.review.Risky(t), "risk") + m.themeOver(t) + m.progressTag(t.ChangeIDs)
	return arrow + ansi.Truncate(t.Title, max(1, w-2-ansi.StringWidth(suffix)), "…") + suffix
}

// noiseFiles is the Noise overview: one row per file, however many hunks it
// has, with the lines summed.
func (m *Model) noiseFiles(t analysis.Theme) []string {
	var order []string
	sum := map[string]*analysis.Change{}
	for _, id := range t.ChangeIDs {
		c := m.review.Changes[id]
		if sum[c.File] == nil {
			cp := *c
			cp.Lines = nil
			sum[c.File] = &cp
			order = append(order, c.File)
		}
		sum[c.File].Lines = append(sum[c.File].Lines, c.Lines...)
	}
	rows := make([]string, len(order))
	for i, f := range order {
		rows[i] = noiseSummary(sum[f])
	}
	return rows
}
