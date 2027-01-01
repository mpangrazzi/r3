package tui

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

func TestPaletteContrastOnSelectedRows(t *testing.T) {
	for _, p := range builtinThemes {
		for name, fg := range map[string]color.Color{
			"text": p.textPrimary, "muted": p.textMuted, "accent": p.accentColor,
			"added": p.addColor, "removed": p.delColor, "cyan": p.cyanColor,
		} {
			if ratio := contrast(fg, sgrColor(p.activeBG)); ratio < 4.5 {
				t.Errorf("%s selected %s contrast %.2f:1, want at least 4.5:1", p.name, name, ratio)
			}
		}
	}
}

// The paper palettes put text on fills that the other palettes do not have.
func TestPaperPalettesAreReadable(t *testing.T) {
	defer applyPalette(currentPalette)
	if r := contrast(color.White, color.Black); r < 20.9 || r > 21.1 {
		t.Fatalf("white on black = %.2f:1, want 21:1", r)
	}
	for _, name := range []string{"paper", "paper-night"} {
		if !setThemeByName(name) {
			t.Fatalf("no palette %s", name)
		}
		p := currentPalette
		check := func(what string, fg, bg color.Color, want float64) {
			t.Helper()
			if r := contrast(fg, bg); r < want {
				t.Errorf("%s: %s %.2f:1, want at least %.1f:1", name, what, r, want)
			}
		}
		check("strip", p.stripInk, p.strip, 4.5)
		check("idle strip", p.stripIdleInk, p.stripIdle, 4.5)
		check("brand", p.keycapFG, p.keycapBG, 4.5)
		check("live", tileInk, p.live, 4.5)
		for i, tile := range p.areaTiles {
			check("number on tile", tileInk, tile, 4.5)
			check("tile on panel", tile, sgrColor(p.mainBG), 1.4)
			check("tile on sidebar", tile, sgrColor(p.sidebarBG), 1.3)
			if i >= 6 {
				t.Errorf("more than six tiles")
			}
		}
		for _, typ := range cachedChromaStyle.Types() {
			c := cachedChromaStyle.Get(typ).Colour
			if bg := cachedChromaStyle.Get(typ).Background; typ > 0 && bg.IsSet() {
				t.Errorf("%s: %s paints its own background %s", name, typ, bg)
			}
			if !c.IsSet() || strings.HasPrefix(typ.String(), "Generic") {
				continue
			}
			for where, bg := range map[string]string{"code": p.mainBG, "added": p.addBG, "removed": p.delBG, "added word": p.addWordBG, "removed word": p.delWordBG, "search hit": p.searchBG} {
				check(typ.String()+" on "+where, color.RGBA{c.Red(), c.Green(), c.Blue(), 255}, sgrColor(bg), 4.5)
			}
		}
	}
}

func TestTitleStripIsAsWideAsItsPanel(t *testing.T) {
	defer applyPalette(currentPalette)
	setThemeByName("paper")
	for _, title := range []string{"", "Code Areas", "日本語のファイル.go", strings.Repeat("long/", 30)} {
		for w := 3; w < 60; w++ {
			if got := ansi.StringWidth(titleStrip(title, "12/20", w, true)); got != w {
				t.Errorf("strip for %q is %d cells, want %d", title, got, w)
			}
		}
	}
}

// Cream paper is bright red in 16 colors, so those terminals get plain colors.
func TestPaperFallsBackInSixteenColors(t *testing.T) {
	defer func(p palette) { fewColors = false; applyPalette(p) }(currentPalette)
	setThemeByName("paper")
	m := &Model{}
	m.Update(tea.ColorProfileMsg{Profile: colorprofile.ANSI256})
	if currentPalette.name != "paper" {
		t.Errorf("256 colors: %s, want paper", currentPalette.name)
	}
	m.Update(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	if currentPalette.name != "github-light" {
		t.Errorf("16 colors: %s, want github-light", currentPalette.name)
	}
	m.cycleColorTheme()
	if currentPalette.name != "textual-dark" {
		t.Errorf("T after github-light in 16 colors: %s, want textual-dark", currentPalette.name)
	}
}
