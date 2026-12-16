package tui

import (
	"image/color"
	"math"
	"testing"
)

func TestPaletteContrastOnSelectedRows(t *testing.T) {
	luminance := func(c color.Color) float64 {
		channel := func(n uint32) float64 {
			v := float64(n) / 65535
			if v <= 0.04045 {
				return v / 12.92
			}
			return math.Pow((v+0.055)/1.055, 2.4)
		}
		r, g, b, _ := c.RGBA()
		return 0.2126*channel(r) + 0.7152*channel(g) + 0.0722*channel(b)
	}
	for _, p := range builtinThemes {
		bg := luminance(sgrColor(p.activeBG))
		for name, fg := range map[string]color.Color{
			"text": p.textPrimary, "muted": p.textMuted, "accent": p.accentColor,
			"added": p.addColor, "removed": p.delColor, "cyan": p.cyanColor,
		} {
			l := luminance(fg)
			if ratio := (max(bg, l) + 0.05) / (min(bg, l) + 0.05); ratio < 4.5 {
				t.Errorf("%s selected %s contrast %.2f:1, want at least 4.5:1", p.name, name, ratio)
			}
		}
	}
}
