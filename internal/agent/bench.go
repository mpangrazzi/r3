package agent

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mpangrazzi/r3/internal/analysis"
)

// BenchCount is the -count of each side. benchstat needs at least 4 samples
// to detect a difference, 6 for a CI, and recommends 10.
const BenchCount = 10

// BenchResult is one row of benchstat's CSV: a benchmark's median on the
// base and on the head. Delta is "~" when benchstat sees no difference.
type BenchResult struct {
	Name, Unit, Base, Head, Delta string
	P                             float64
	N                             string // samples, as benchstat prints them: "10" or "10+10"
	Significant                   bool
}

// Regression is a significant change for the worse: more time, bytes or
// allocations. Throughput units (B/s) are the only ones where up is better.
func (r BenchResult) Regression() bool {
	return r.Significant && strings.HasPrefix(r.Delta, "+") != strings.HasSuffix(r.Unit, "/s")
}

// BenchOutcome is a finished comparison: the table and benchstat's warnings.
type BenchOutcome struct {
	Results []BenchResult
	Warns   []string
}

// BenchCmd is the benchmarks of one package that mention a changed symbol.
type BenchCmd struct {
	Pkg   string
	Names []string
}

var goBench = regexp.MustCompile(`(?m)^func (Benchmark\w+)\(`)

// FindBenches finds the Go benchmarks in dir, in the package of a changed
// Go file, whose body mentions a changed symbol.
func FindBenches(dir string, cs []*analysis.Change) []BenchCmd {
	symsByPkg := map[string][]string{}
	var pkgOrder []string
	for _, c := range cs {
		if c.Kind == "deleted" || c.Symbol == "" || filepath.Ext(c.File) != ".go" {
			continue
		}
		name := c.Symbol[strings.LastIndex(c.Symbol, ".")+1:]
		d := filepath.Dir(c.File)
		if _, ok := symsByPkg[d]; !ok {
			pkgOrder = append(pkgOrder, d)
		}
		symsByPkg[d] = appendNew(symsByPkg[d], name)
	}
	var out []BenchCmd
	for _, d := range pkgOrder {
		sym := symRegex(symsByPkg[d])
		var names []string
		for _, f := range siblings(dir, d, "*_test.go") {
			names = appendNew(names, mentions(f, goBench, goFunc, sym)...)
		}
		if len(names) > 0 {
			out = append(out, BenchCmd{d, names})
		}
	}
	return out
}

func (b BenchCmd) args() []string {
	return []string{"test", "-run", "^$", "-bench", "^(" + strings.Join(b.Names, "|") + ")$", "-count", strconv.Itoa(BenchCount), "./" + filepath.ToSlash(b.Pkg)}
}

// BenchKey identifies what plan runs, for the cache file name.
func BenchKey(plan []BenchCmd) string {
	var s []string
	for _, b := range plan {
		s = append(s, strings.Join(b.args(), " "))
	}
	sum := sha256.Sum256([]byte(strings.Join(s, "\n")))
	return fmt.Sprintf("%x", sum[:8])
}

// BenchEstimate is a rough duration: go test runs each benchmark for about a
// second per count, on both sides. ponytail: a guess; time one iteration
// first if it misleads.
func BenchEstimate(plan []BenchCmd) time.Duration {
	n := 0
	for _, b := range plan {
		n += len(b.Names)
	}
	return time.Duration(n*BenchCount*2) * time.Second
}

// RunBench runs plan in baseDir and in headDir, one after the other so that
// they do not disturb each other's timings, and compares them with benchstat.
// Cancelling ctx kills the process group of whatever is running.
func RunBench(ctx context.Context, baseDir, headDir string, plan []BenchCmd) (BenchOutcome, error) {
	tmp, err := os.MkdirTemp("", "r3-bench-")
	if err != nil {
		return BenchOutcome{}, err
	}
	defer os.RemoveAll(tmp)
	files := map[string]string{}
	for _, sd := range [][2]string{{"base", baseDir}, {"head", headDir}} {
		side, dir := sd[0], sd[1]
		var all bytes.Buffer
		for _, b := range plan {
			if _, err := runGroup(ctx, dir, &all, "go", b.args()...); err != nil {
				return BenchOutcome{}, fmt.Errorf("%s: %w", side, err)
			}
		}
		files[side] = filepath.Join(tmp, side+".txt")
		if err := os.WriteFile(files[side], all.Bytes(), 0o644); err != nil {
			return BenchOutcome{}, err
		}
	}
	var out bytes.Buffer
	errs, err := runGroup(ctx, tmp, &out, "benchstat", "-format", "csv", files["base"], files["head"])
	if err != nil {
		return BenchOutcome{}, err
	}
	rs, warns := ParseBenchstat(out.String() + "\n" + errs)
	return BenchOutcome{rs, warns}, nil
}

// runGroup runs a command in its own process group, so cancelling kills it
// and everything it started. It returns the tail of stderr.
func runGroup(ctx context.Context, dir string, stdout *bytes.Buffer, name string, args ...string) (string, error) {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	runIn(cmd, dir)
	cmd.Stdout, cmd.Stderr = stdout, &stderr
	setProcessGroup(cmd)
	err := cmd.Run()
	if err != nil && ctx.Err() == nil {
		tail := strings.TrimSpace(stderr.String())
		if len(tail) > 300 {
			start := len(tail) - 300
			for start < len(tail) && !utf8.RuneStart(tail[start]) {
				start++
			}
			tail = tail[start:]
		}
		return stderr.String(), fmt.Errorf("%s: %w: %s", name, err, tail)
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return stderr.String(), nil
}

// ParseBenchstat reads benchstat's `-format csv` output, with its stderr
// appended: the table rows, and the warnings such as "need >= 4 samples".
func ParseBenchstat(out string) (rs []BenchResult, warns []string) {
	r := csv.NewReader(strings.NewReader(out))
	r.FieldsPerRecord, r.LazyQuotes = -1, true
	unit := ""
	for {
		rec, err := r.Read()
		if err != nil && rec == nil {
			break
		}
		switch {
		case len(rec) >= 7 && rec[0] == "" && rec[5] == "vs base":
			unit = rec[1]
		case len(rec) >= 7 && rec[0] != "" && unit != "" && rec[0] != "geomean":
			res := BenchResult{Name: rec[0], Unit: unit, Base: rec[1], Head: rec[3], Delta: rec[5], Significant: rec[5] != "~"}
			for f := range strings.FieldsSeq(rec[6]) {
				switch k, v, _ := strings.Cut(f, "="); k {
				case "p":
					res.P, _ = strconv.ParseFloat(v, 64)
				case "n":
					res.N = v
				}
			}
			rs = append(rs, res)
		default:
			line := strings.Join(rec, ",")
			if i := strings.Index(line, "need >="); i >= 0 && !slices.Contains(warns, line[i:]) {
				warns = append(warns, line[i:])
			}
		}
	}
	return
}
