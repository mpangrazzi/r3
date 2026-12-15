package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func parseFixture(t *testing.T, name string) ([]BenchResult, []string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "benchstat", name))
	if err != nil {
		t.Fatal(err)
	}
	return ParseBenchstat(string(b))
}

func TestParseBenchstat(t *testing.T) {
	rs, warns := parseFixture(t, "regression.csv")
	want := []BenchResult{
		{"Large-8", "sec/op", "1.2e-06", "1.8e-06", "+50.00%", 0, "10", true},
		{"Small-8", "sec/op", "5e-07", "5e-07", "~", 0.481, "10", false},
	}
	if len(rs) != 2 || rs[0] != want[0] || rs[1] != want[1] || len(warns) != 0 {
		t.Fatalf("regression: got %+v %q", rs, warns)
	}
	if !rs[0].Regression() || rs[1].Regression() {
		t.Error("only the significant increase is a regression")
	}

	rs, _ = parseFixture(t, "improvement.csv")
	if len(rs) != 2 || rs[0].Delta != "-50.00%" || rs[0].Regression() || rs[1].Unit != "B/op" {
		t.Errorf("improvement, two units: got %+v", rs)
	}

	rs, _ = parseFixture(t, "nochange.csv")
	if len(rs) != 1 || rs[0].Delta != "~" || rs[0].Significant || rs[0].P != 0.739 {
		t.Errorf("no change: got %+v", rs)
	}

	rs, warns = parseFixture(t, "smallsample.csv")
	if len(rs) != 1 || rs[0].Significant || len(warns) != 1 || warns[0] != "need >= 4 samples to detect a difference at alpha level 0.05" {
		t.Errorf("small sample: got %+v %q", rs, warns)
	}
}

func TestBenchKeyDistinctAndHandlesEmpty(t *testing.T) {
	empty := BenchKey(nil)
	if len(empty) != 16 {
		t.Fatalf("empty BenchKey len = %d, want 16 (%q)", len(empty), empty)
	}
	k1 := BenchKey([]BenchCmd{{Pkg: "a", Names: []string{"BenchmarkOne"}}})
	k2 := BenchKey([]BenchCmd{{Pkg: "b", Names: []string{"BenchmarkTwo"}}})
	if k1 == k2 {
		t.Errorf("distinct benchmark plans collided on key %q", k1)
	}
}
