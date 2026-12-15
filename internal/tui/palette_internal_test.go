package tui

import "testing"

func TestPalettesSetTerminalColors(t *testing.T) {
	for _, p := range builtinThemes {
		if sgrColor(p.mainBG) == nil || p.textPrimary == nil {
			t.Errorf("%s: mainBG %q gives no terminal background", p.name, p.mainBG)
		}
	}
}
