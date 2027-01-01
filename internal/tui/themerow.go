package tui

import (
	"fmt"

	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
)

// themeLabel is a Theme's tree row in w cells: the counts, risk marker and
// over count are the suffix, and only the title gives way to fit.
func (m *Model) themeLabel(ti, w int, selected bool) string {
	t := m.review.Themes[ti]
	arrow := "▸ "
	if m.nav.open[ti] {
		arrow = "▾ "
	}
	suffix := dim.Render(fmt.Sprintf("  %d", len(t.ChangeIDs))) + riskMark(m.themeRisky(ti), "risk") + m.themeOver(ti) + m.themeProgressTag(ti)
	if len(currentPalette.areaTiles) > 0 {
		arrow += areaTile(ti, fmt.Sprint(ti+1)) + " "
	}
	title := ansi.Truncate(t.Title, max(1, w-ansi.StringWidth(arrow)-ansi.StringWidth(suffix)), "…")
	if selected && len(currentPalette.areaTiles) > 0 { // the tile's reset ends a bold put around the whole row
		title = bold.Render(title)
	}
	return arrow + title + suffix
}

// noiseFiles is the Noise overview: one row per file, however many hunks it
// has, with the lines summed.
func (m *Model) noiseFiles(t analysis.Theme) []string {
	files := app.NoiseFiles(m.review, t)
	rows := make([]string, len(files))
	for i, f := range files {
		rows[i] = fmt.Sprintf("%s · %s · %s +%d -%d", visible(f.File), f.Noise, f.Kind, f.Add, f.Del)
	}
	return rows
}
