package tui_test

import (
	"fmt"
	"maps"
	"os"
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

// slowNetwork is how long every gh call and git fetch takes in the budget
// test: far over the budget, so that any network call in front of the first
// paint fails it.
const slowNetwork = time.Second

// firstPaint reopens PR #1, already opened once, and returns the time from
// tui.Open to the tree on screen, in a real Bubble Tea program. Then it waits
// for the network calls the open started, so that they do not overlap the
// next measurement.
func firstPaint(h *apptest.Harness) time.Duration {
	d := h.FirstPaint("1", 160, 45, "PR Map · ")
	time.Sleep(slowNetwork + 500*time.Millisecond)
	return d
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
	if os.Getenv("CI") != "" {
		t.Skip("timing budgets need a quiet machine; shared CI runners miss them")
	}
	h := openLarge(t)

	h.SlowNetwork(slowNetwork)
	var paints []time.Duration
	for range 5 {
		paints = append(paints, firstPaint(h))
	}
	t.Logf("first paint from tui.Open, with gh and git fetch taking %s: %s (budget %s)", slowNetwork, summary(paints), firstPaintBudget)
	if med := median(paints); med > firstPaintBudget {
		t.Errorf("first paint median %s is over its %s budget", med, firstPaintBudget)
	}
	h.SlowNetwork(0)

	s, err := h.Start("1", 160, 45)
	if err != nil {
		t.Fatal(err)
	}
	for !strings.Contains(s.Frame(), "PR Map · ") {
		if !s.Step() {
			t.Fatalf("r3 never showed the map:\n%s", s.Frame())
		}
	}
	start := time.Now()
	s.Settle()
	t.Logf("symbols parsed in %s after first paint (no budget; off the UI loop)", time.Since(start).Round(time.Millisecond))
	s.Keys("tab")

	// A frame over budget fails only if it recurs in each of three fresh
	// opens, so that a stall from another process on the machine does not
	// fail the test, while a slow frame r3 causes every time still does.
	for pass := 1; ; pass++ {
		over := scrollPass(t, s)
		if over == "" {
			break
		}
		if pass == 3 {
			t.Error(over)
			break
		}
		t.Logf("pass %d: %s; retrying in a fresh open", pass, over)
		s = h.Open("1", 160, 45)
	}
	if heap := heapMiB(s); heap > heapCeiling {
		t.Errorf("heap in use after scrolling is %d MiB, over the %d MiB ceiling", heap, heapCeiling)
	} else {
		t.Logf("heap in use after scrolling: %d MiB (ceiling %d MiB)", heap, heapCeiling)
	}
}

// scrollPass scrolls the tree from the top, then the code pane of the big
// Change, and names the slowest frame if it was over budget.
func scrollPass(t *testing.T, s *apptest.Screen) (over string) {
	tree := frames(s, "j", 400)
	t.Logf("tree scroll: %s (budget %s)", summary(tree), frameBudget)
	s.Keys("h", "h")
	toBigChange(t, s)
	code := frames(s, "j", 1000)
	t.Logf("code scroll: %s (budget %s)", summary(code), frameBudget)
	expect(t, s.Frame(), []string{"  994 ▌+     x += 11960", "▶     1032 ▌+     x += 11998"}, nil)
	for name, fs := range map[string][]time.Duration{"tree": tree, "code": code} {
		if worst := slices.Max(fs); worst > frameBudget {
			return fmt.Sprintf("slowest %s frame %s is over the %s budget", name, worst, frameBudget)
		}
	}
	return ""
}

// heapCeiling bounds the live heap with the fixture open and scrolled: the
// Review model plus what was highlighted, never the whole PR highlighted.
const heapCeiling = 64

// heapMiB is the live heap while s is still open.
func heapMiB(s *apptest.Screen) uint64 {
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	runtime.KeepAlive(s)
	return ms.HeapInuse >> 20
}

func BenchmarkFirstPaint(b *testing.B) {
	h := openLarge(b)
	h.SlowNetwork(slowNetwork)
	for b.Loop() {
		firstPaint(h)
	}
}

func BenchmarkScrollTree(b *testing.B) {
	s := openLarge(b).Open("1", 160, 45)
	for b.Loop() {
		frames(s, "j", 1)
	}
}

func BenchmarkScrollTree50Threads(b *testing.B) {
	h := openLarge(b)
	exts := []string{".go", ".py", ".ts"}
	nodes := make([]string, 0, 50)
	for i := 1; len(nodes) < 50; i++ {
		if i%10 == 0 {
			continue
		}
		path := fmt.Sprintf("pkg%d/f%d%s", i%20, i, exts[i%3])
		line := 4
		if i == 1 {
			line = 34
		}
		nodes = append(nodes, node(fmt.Sprintf("T%d", len(nodes)), path, "RIGHT", line, false, false, "review comment"))
	}
	h.Reply("gh", threads(nodes...))
	s := h.Open("1", 160, 45)
	if !strings.Contains(s.Frame(), "◆ 1") {
		b.Fatalf("expected thread badge on tree row:\n%s", s.Frame())
	}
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
	b.ReportMetric(float64(heapMiB(s)), "heap-MiB")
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
