package tui_test

import (
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/apptest"
)

// busy nests n ifs: Sonar cognitive complexity n(n+1)/2, nesting depth n.
func busy(n int) string {
	var b strings.Builder
	b.WriteString("package p\n\nfunc Busy(a int) int {\n")
	for i := range n {
		b.WriteString(strings.Repeat("\t", i+1) + "if a > " + string(rune('0'+i)) + " {\n")
	}
	b.WriteString(strings.Repeat("\t", n+1) + "return a\n")
	for i := n; i > 0; i-- {
		b.WriteString(strings.Repeat("\t", i) + "}\n")
	}
	return b.String() + "\treturn 0\n}\n\nfunc Calm() int {\n\treturn 1\n}\n"
}

var signalsPR = apptest.PR{
	Number: 7, Title: "Busy",
	Base: map[string]string{"p/p.go": busy(1)},
	Head: map[string]string{"p/p.go": strings.Replace(busy(6), "return 1", "return 2", 1)},
}

func TestOverThresholdSignalsShowInTreeThemeAndHeader(t *testing.T) {
	h := apptest.New(t, signalsPR)
	s := h.Open("7", 160, 40)
	// 6 nested ifs: cognitive 21 > 15 and nesting 6 > 5; Calm has no badge.
	expect(t, s.Frame(), []string{"▾ p", "2 over"}, nil)
	s.Keys("j")
	f := s.Frame()
	expect(t, f, []string{"Busy  cogn 1→21▲15 nest 1→6▲5"}, []string{"Calm  cogn"})

	// the code pane header shows every Signal, over or not
	expect(t, f, []string{"cyc 2→7", "len 4→14", "args 1→1"}, nil)
}

func TestQuestionMarkOnABadgeExplainsTheRegistryRow(t *testing.T) {
	h := apptest.New(t, signalsPR)
	s := h.Open("7", 160, 40)
	s.Keys("?")
	expect(t, s.Frame(), []string{"Keys"}, []string{"gocognit"}) // on a Theme: the key help

	s.Keys("esc", "j", "?")
	expect(t, s.Frame(), []string{"cogn 1→21▲15", "gocognit", "threshold 15", "off by default", "revive max-control-nesting", "threshold 5"}, []string{"Keys"})
	s.Keys("esc")
	expect(t, s.Frame(), []string{"▾ p"}, []string{"gocognit"})

	// the palette entry works on a Change with nothing over, too
	s.Keys("j", ":", "s", "i", "g", "enter")
	expect(t, s.Frame(), []string{"Signals of Calm", "gocyclo"}, nil)
}

func TestAlreadyOverSignalsTheReviewerDidNotCauseStayQuiet(t *testing.T) {
	// Busy is over before and after; the PR only edits a literal in it.
	h := apptest.New(t, apptest.PR{
		Number: 8, Title: "Literal",
		Base: map[string]string{"p/p.go": busy(6)},
		Head: map[string]string{"p/p.go": strings.Replace(busy(6), "return 0", "return -1", 1)},
	})
	s := h.Open("8", 160, 40)
	expect(t, s.Frame(), []string{"▾ p"}, []string{"over"})
	s.Keys("j")
	f := s.Frame()
	expect(t, f, nil, []string{"Busy  cogn"})
	// the header still shows them, dim, with the threshold mark
	expect(t, f, []string{"cogn 21→21▲15"}, nil)
}
