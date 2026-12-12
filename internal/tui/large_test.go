package tui_test

import (
	"fmt"
	"maps"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mpangrazzi/r3/internal/apptest"
)

// The spec's Performance budgets, on the 1,000-file / 50,000-line fixture.
const (
	firstPaintBudget = 200 * time.Millisecond
	frameBudget      = 16 * time.Millisecond
)

var large = apptest.Large(1000, 50_000)

func TestLargeFixtureIsTheSpecifiedSize(t *testing.T) {
	h := apptest.New(t, large)
	s, err := h.Start("1", 160, 45)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, s.Frame(), []string{"1000 files", "+40000 -10000"}, nil)
	if again := apptest.Large(1000, 50_000); !maps.Equal(again.Head, large.Head) || !maps.Equal(again.Base, large.Base) {
		t.Error("Large is not deterministic")
	}
}

// firstPaint opens PR #1 and steps until the tree shows, returning the time
// from opening to that frame.
func firstPaint(t testing.TB, h *apptest.Harness) (time.Duration, *apptest.Screen) {
	start := time.Now()
	s, err := h.Start("1", 160, 45)
	if err != nil {
		t.Fatal(err)
	}
	for strings.Contains(s.Frame(), "Fetching") {
		if !s.Step() {
			t.Fatalf("r3 never showed the tree:\n%s", s.Frame())
		}
	}
	return time.Since(start), s
}

// frames presses key n times and returns how long each press took to
// update and render.
func frames(s *apptest.Screen, key string, n int) []time.Duration {
	out := make([]time.Duration, n)
	for i := range out {
		start := time.Now()
		s.Keys(key)
		s.Frame()
		out[i] = time.Since(start)
	}
	return out
}

// openLarge builds the fixture and opens it once, so that the PR worktree
// exists and later opens measure what the budget covers.
func openLarge(tb testing.TB) *apptest.Harness {
	if testing.Short() {
		tb.Skip("builds a 1,000-file fixture")
	}
	h := apptest.New(tb, large)
	h.Open("1", 160, 45)
	return h
}

// toBigChange walks the tree, opening Themes, to the big Change and enters
// its code pane.
func toBigChange(t testing.TB, s *apptest.Screen) {
	for range 20_000 {
		f := s.Frame()
		switch {
		case strings.Contains(f, "▶     added1 "):
			s.Keys("l")
			return
		case strings.Contains(f, "▶ ▸ "):
			s.Keys("l")
		default:
			s.Keys("j")
		}
	}
	t.Fatalf("never reached added1:\n%s", s.Frame())
}

func TestLargePRBudgets(t *testing.T) {
	h := openLarge(t)

	var paints []time.Duration
	var s *apptest.Screen
	for range 5 {
		var d time.Duration
		d, s = firstPaint(t, h)
		paints = append(paints, d)
	}
	t.Logf("first paint: %s (budget %s)", summary(paints), firstPaintBudget)
	if med := median(paints); med > firstPaintBudget {
		t.Errorf("first paint median %s is over its %s budget", med, firstPaintBudget)
	}

	s.Settle() // symbols parsed
	tree := frames(s, "j", 400)
	t.Logf("tree scroll: %s (budget %s)", summary(tree), frameBudget)

	s.Keys("h", "h")
	toBigChange(t, s)
	code := frames(s, "j", 1000)
	t.Logf("code scroll: %s (budget %s)", summary(code), frameBudget)
	expect(t, s.Frame(), []string{"x += 11999"}, nil)

	for name, fs := range map[string][]time.Duration{"tree": tree, "code": code} {
		if worst := slices.Max(fs); worst > frameBudget {
			t.Errorf("slowest %s frame %s is over the %s budget", name, worst, frameBudget)
		}
	}
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	t.Logf("heap in use after scrolling: %d MiB", ms.HeapInuse>>20)
}

func BenchmarkFirstPaint(b *testing.B) {
	h := openLarge(b)
	for b.Loop() {
		firstPaint(b, h)
	}
}

func BenchmarkScrollTree(b *testing.B) {
	s := openLarge(b).Open("1", 160, 45)
	for b.Loop() {
		frames(s, "j", 1)
	}
}

func BenchmarkScrollCode(b *testing.B) {
	s := openLarge(b).Open("1", 160, 45)
	toBigChange(b, s)
	for b.Loop() {
		frames(s, "j", 1)
	}
}

func median(ds []time.Duration) time.Duration {
	s := slices.Sorted(slices.Values(ds))
	return s[len(s)/2]
}

func summary(ds []time.Duration) string {
	s := slices.Sorted(slices.Values(ds))
	return fmt.Sprintf("median %s, p99 %s, max %s over %d", s[len(s)/2].Round(time.Microsecond),
		s[len(s)*99/100].Round(time.Microsecond), s[len(s)-1].Round(time.Microsecond), len(s))
}
