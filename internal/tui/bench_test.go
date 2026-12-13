package tui_test

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mpangrazzi/r3/internal/apptest"
)

const bench = "7"

const benchstatCSV = ",base.txt,,head.txt,,,\n,sec/op,CI,sec/op,CI,vs base,P\nLarge-8,1.2e-06,1%,1.8e-06,2%,+50.00%,p=0.000 n=10\n"

// sizesWithBench adds a benchmark of Large and one of Small.
func sizesWithBench() apptest.PR {
	pr := sizes
	pr.Base = map[string]string{}
	for k, v := range sizes.Base {
		pr.Base[k] = v
	}
	pr.Base["widget/size_test.go"] = "package widget\n\nimport \"testing\"\n\nfunc BenchmarkSmall(b *testing.B) { Small() }\n\nfunc BenchmarkLarge(b *testing.B) {\n\tfor i := 0; i < b.N; i++ {\n\t\tLarge()\n\t}\n}\n"
	return pr
}

func benchHarness(t *testing.T) *apptest.Harness {
	h := apptest.New(t, sizesWithBench())
	h.Fake("go")
	h.Fake("benchstat")
	h.Reply("go", apptest.Reply{Stdout: "BenchmarkLarge-8 1000 1200 ns/op\n"})
	h.Reply("benchstat", apptest.Reply{Stdout: benchstatCSV})
	return h
}

func TestBenchIsHiddenWhenNoBenchmarkMatches(t *testing.T) {
	h := apptest.New(t, sizes)
	s := onLarge(t, h)
	s.Keys(" ")
	expect(t, s.Frame(), []string{"6 Tests"}, []string{"Bench"})

	s = onLarge(t, benchHarness(t))
	s.Keys(" ")
	expect(t, s.Frame(), []string{"7 Bench"}, nil)
}

func TestBenchEstimatesThenRunsBaseAndHeadAndShowsTheComparison(t *testing.T) {
	h := benchHarness(t)
	s := onLarge(t, h)

	s.Keys(" ", bench)

	if n := len(h.Calls("go")); n != 0 {
		t.Fatalf("go ran %d times before consent", n)
	}
	expect(t, s.Frame(), []string{"1 benchmark(s)", "-count=10", "about 20s", "Allow?"}, nil)

	s.Keys("y")

	cs := h.Calls("go")
	if len(cs) != 2 {
		t.Fatalf("want a base run and a head run, got %v", cs)
	}
	for _, c := range cs {
		if a := strings.Join(c.Args, " "); !strings.Contains(a, "-bench ^(BenchmarkLarge)$") || !strings.Contains(a, "-count 10") || strings.Contains(a, "BenchmarkSmall") {
			t.Errorf("wrong benchmarks: %s", a)
		}
	}
	if cs[0].Dir == cs[1].Dir || !strings.Contains(cs[0].Dir, "edit-") {
		t.Errorf("base and head need their own worktrees, ran in %s and %s", cs[0].Dir, cs[1].Dir)
	}
	if bs := h.Calls("benchstat"); len(bs) != 1 || strings.Join(bs[0].Args[:2], " ") != "-format csv" {
		t.Errorf("want one benchstat -format csv, got %v", bs)
	}
	expect(t, s.Frame(), []string{"Bench: base", "Large-8", "+50.00%", "p=0.000"}, []string{"Allow?"})
	if left, _ := filepath.Glob(filepath.Join(h.Home, "Library", "Caches", "r3", "edits", "acme", "widgets", "7", "*")); len(left) > 0 {
		t.Errorf("the base worktree was left behind: %v", left)
	}
}

func TestBenchRerunAtTheSameShasUsesTheCache(t *testing.T) {
	h := benchHarness(t)
	s := onLarge(t, h)
	s.Keys(" ", bench, "y")

	s = onLarge(t, h)
	s.Keys(" ", bench)

	if n := len(h.Calls("go")); n != 2 {
		t.Errorf("the second run reached go: %d calls, want 2", n)
	}
	expect(t, s.Frame(), []string{"(cached)", "+50.00%"}, []string{"Allow?"})
}

func TestMissingBenchstatShowsHowToInstallItAndRunsNothing(t *testing.T) {
	h := benchHarness(t)
	h.Remove("benchstat")
	s := onLarge(t, h)

	s.Keys(" ", bench)

	expect(t, s.Frame(), []string{"go install golang.org/x/perf/cmd/benchstat@latest"}, []string{"Allow?"})
	if n := len(h.Calls("go")); n != 0 {
		t.Errorf("go ran %d times without benchstat", n)
	}
}

func TestCancellingBenchKillsTheRunAndLeavesNoProcess(t *testing.T) {
	h := benchHarness(t)
	h.Reply("go", apptest.Reply{Delay: time.Minute})
	s := onLarge(t, h)
	s.Keys(" ", bench)
	s.Press("y")

	done := make(chan struct{})
	go func() { s.Settle(); close(done) }()
	var pid int
	for i := 0; i < 200 && pid == 0; i++ {
		if cs := h.Calls("go"); len(cs) > 0 {
			pid = cs[0].Pid
		}
		time.Sleep(25 * time.Millisecond)
	}
	if pid == 0 {
		t.Fatal("the benchmark run never started")
	}

	s.Close()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("cancelling did not stop the run")
	}
	for i := 0; i < 100 && syscall.Kill(pid, 0) == nil; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if syscall.Kill(pid, 0) == nil {
		t.Errorf("process %d still runs after cancel", pid)
	}
	if n := len(h.Calls("go")); n != 1 {
		t.Errorf("the head run started after cancelling: %d go calls", n)
	}
	if n := len(h.Calls("benchstat")); n != 0 {
		t.Errorf("benchstat ran after cancelling")
	}
	expect(t, s.Frame(), []string{"cancelled"}, nil)
}
