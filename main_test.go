package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/apptest"
	"github.com/mpangrazzi/r3/internal/tui"
)

func TestNewer(t *testing.T) {
	for _, tc := range []struct {
		latest, current string
		want            bool
	}{
		{"v0.3.1", "v0.3.0", true},
		{"v0.10.0", "v0.9.9", true},
		{"v1.0.0", "v0.99.0", true},
		{"v0.3.0", "v0.3.0", false},
		{"v0.2.9", "v0.3.0", false},
		{"v0.4.0", "(devel)", false},
		{"v0.4.0", "v0.3.1-0.20261215140000-5808c3f0d1b1+dirty", false},
		{"", "v0.3.0", false},
		{"v1.-2.3", "v0.4.0", false},
		{"v1.2.+3", "v0.4.0", false},
	} {
		if got := newer(tc.latest, tc.current); got != tc.want {
			t.Errorf("newer(%q, %q) = %v, want %v", tc.latest, tc.current, got, tc.want)
		}
	}
}

func TestUpdateNoticeStaysInHeader(t *testing.T) {
	h := apptest.New(t, apptest.PR{Number: 7, Base: map[string]string{"a.go": "package a\n"}, Head: map[string]string{"a.go": "package a\nfunc A() {}\n"}})
	m, err := tui.Open(h.Clone, "7", tui.Options{NoLLM: true})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 25})
	m.Update(tui.UpdateAvailable("v0.4.1"))
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	header, _, _ := strings.Cut(ansi.Strip(m.View().Content), "\n")
	if !strings.Contains(header, "v0.4.1") {
		t.Errorf("missing update in %q", header)
	}
}
