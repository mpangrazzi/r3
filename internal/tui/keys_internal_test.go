package tui

import (
	"slices"
	"testing"

	"github.com/mpangrazzi/r3/internal/analysis"
)

// `?` counts on every key a view names being a row of the key table.
func TestViewKeysAreInTheKeyTable(t *testing.T) {
	for _, at := range []nav{{tab: mapTab}, {tab: diffTab, focus: onTheme}, {tab: diffTab, focus: onChange}, {tab: diffTab, focus: inCode}} {
		m := &Model{review: &analysis.Review{}, nav: at}
		view, keys := m.viewKeys()
		for _, k := range keys {
			if !slices.ContainsFunc(keyTable(), func(d keyDef) bool { return d.key == k }) {
				t.Errorf("%s: %q is not in the key table", view, k)
			}
		}
	}
}
