package tui

import (
	"fmt"

	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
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
	files := app.NoiseFiles(m.review, t)
	rows := make([]string, len(files))
	for i, c := range files {
		rows[i] = noiseSummary(c)
	}
	return rows
}
