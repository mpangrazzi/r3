package analysis_test

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/analysis"
)

// measured analyses src as a new file and returns, per symbol, each metric's
// After value: the whole analysis seam, from diff to Signals.
func measured(t testing.TB, file, src string) map[string]map[string]int {
	t.Helper()
	r := analyze(t, map[string]string{"keep.txt": "x\n"}, map[string]string{"keep.txt": "x\n", file: src})
	out := map[string]map[string]int{}
	for _, c := range r.Changes {
		if c.File != file || len(c.Signals) == 0 {
			continue
		}
		m := map[string]int{}
		for _, s := range c.Signals {
			if s.Before != 0 {
				t.Errorf("%s: added symbol %s has Before %d", file, c.Symbol, s.Before)
			}
			m[s.Metric] = s.After
		}
		out[c.Symbol] = m
	}
	return out
}

type metricCase struct {
	name, src, fn, metric string
	want                  int
	cite                  string
}

func runCases(t *testing.T, file string, cases []metricCase) {
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := measured(t, file, tc.src)[tc.fn][tc.metric]
			if got != tc.want {
				t.Errorf("%s of %s = %d, want %d (%s)", tc.metric, tc.fn, got, tc.want, tc.cite)
			}
		})
	}
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/signals/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// fixtureCases checks every function of a fixture file against a number the
// reference tool's own test data states for it: re matches the function's
// name line (name) or its last line (end), and its first group is the value.
func fixtureCases(t *testing.T, file, fixtureName, metric string, re *regexp.Regexp, atEnd bool, skip ...string) {
	src := fixture(t, fixtureName)
	lines := strings.Split(src, "\n")
	got := measured(t, file, src)
	hdr := regexp.MustCompile(`^(?:async )?(?:func|def) (?:\([^)]*\) )?(\w+)`)
	checked := 0
	for i, l := range lines {
		m := hdr.FindStringSubmatch(l)
		if m == nil || strings.Contains(strings.Join(skip, " "), m[1]) {
			continue
		}
		var v []string
		if atEnd { // the first closing line, "}" at column 0, carries the value
			for j := i; j < len(lines); j++ {
				if strings.HasPrefix(lines[j], "}") {
					v = re.FindStringSubmatch(lines[j])
					break
				}
			}
		} else {
			v = re.FindStringSubmatch(l)
			if v == nil && i > 0 {
				v = re.FindStringSubmatch(lines[i-1])
			}
		}
		if v == nil {
			continue
		}
		want, _ := strconv.Atoi(v[1])
		if g := got[m[1]][metric]; g != want {
			t.Errorf("%s of %s = %d, want %d", metric, m[1], g, want)
		}
		checked++
	}
	if checked == 0 {
		t.Fatalf("no expectation found in %s", fixtureName)
	}
}

// gocyclo's testdata (github.com/fzipp/gocyclo, testdata/*.go) names each
// function after its complexity: c3nested is 3, op3mixed is 3.
func TestGoCyclomaticMatchesGocyclo(t *testing.T) {
	name := regexp.MustCompile(`func \w*?(\d)`)
	for _, f := range []string{"cases", "ifs", "comms", "loops", "operators"} {
		fixtureCases(t, "x.go", "gocyclo_"+f+".go", "cyclomatic", name, false)
	}
}

// gocognit's testdata (github.com/uudashr/gocognit, testdata/src/a/a.go and
// e/e.go) ends every function with "// total complexity = N".
func TestGoCognitiveMatchesGocognit(t *testing.T) {
	total := regexp.MustCompile(`comp\w*ity = (\d+)`)
	fixtureCases(t, "x.go", "gocognit_a.go", "cognitive", total, true)
	fixtureCases(t, "x.go", "gocognit_e.go", "cognitive", total, true, "foo")
}

// ruff's fixture (crates/ruff_linter/resources/test/fixtures/mccabe/C901.py)
// gives "# Complexity = N" above each def; `Class.handle` is the class's 9.
func TestPythonCyclomaticMatchesRuffC901(t *testing.T) {
	src := fixture(t, "ruff_c901.py")
	got := measured(t, "x.py", src)
	for fn, want := range map[string]int{
		"trivial": 1, "expr_as_statement": 1, "sequential": 1, "if_elif_else_dead_path": 3,
		"nested_ifs": 3, "for_loop": 2, "for_else": 2, "recursive": 2, "nested_functions": 3,
		"try_else": 4, "nested_try_finally": 3, "foobar": 3, "annotated_assign": 1, "Class.handle": 9,
	} {
		if g := got[fn]["cyclomatic"]; g != want {
			t.Errorf("cyclomatic of %s = %d, want %d", fn, g, want)
		}
	}
}

func TestSignalsBeforeAndAfter(t *testing.T) {
	file := "f.go"
	base := "package p\n\nfunc f(a, b int) int {\n\tif a > 0 {\n\t\treturn a\n\t}\n\treturn b\n}\n\nfunc gone(a int) {\n\tif a > 0 {\n\t}\n}\n"
	head := "package p\n\nfunc f(a, b, c int) int {\n\tif a > 0 && b > 0 {\n\t\treturn a\n\t}\n\treturn b\n}\n\nfunc fresh(a int) {\n\tif a > 0 {\n\t}\n}\n"
	r := analyze(t, map[string]string{file: base}, map[string]string{file: head})
	got := map[string][]analysis.Signal{}
	for _, c := range r.Changes {
		got[c.Symbol] = c.Signals
	}
	pick := func(sym, metric string) analysis.Signal {
		for _, s := range got[sym] {
			if s.Metric == metric {
				return s
			}
		}
		t.Fatalf("no %s signal on %s", metric, sym)
		return analysis.Signal{}
	}
	if s := pick("f", "cyclomatic"); s != (analysis.Signal{Metric: "cyclomatic", Before: 2, After: 3, Threshold: 15}) {
		t.Errorf("modified: %+v", s)
	}
	if s := pick("f", "params"); s.Before != 2 || s.After != 3 {
		t.Errorf("modified params: %+v", s)
	}
	if s := pick("fresh", "cyclomatic"); s.Before != 0 || s.After != 2 {
		t.Errorf("added symbol should have Before 0: %+v", s)
	}
	if len(got["gone"]) != 0 {
		t.Errorf("deleted symbol has Signals: %+v", got["gone"])
	}
}

func TestOverMeansAfterAboveThreshold(t *testing.T) {
	if (analysis.Signal{After: 15, Threshold: 15}).Over() || !(analysis.Signal{After: 16, Threshold: 15}).Over() {
		t.Error("Over must be After > Threshold")
	}
}

func TestEveryRegistryRowExplainsItself(t *testing.T) {
	for _, file := range []string{"a.go", "a.py", "a.ts", "a.js", "a.tsx"} {
		for _, name := range []string{"cyclomatic", "cognitive", "length", "nesting", "params"} {
			m, ok := analysis.MetricFor(file, name)
			if !ok || m.Tool == "" || m.How == "" || m.Source == "" || m.Threshold == 0 {
				t.Errorf("%s %s: incomplete row %+v", file, name, m)
			}
		}
	}
}

func TestGoMetrics(t *testing.T) {
	const f = "x.go"
	runCases(t, f, []metricCase{
		// funlen testdata (github.com/ultraware/funlen, testdata/src/*): the
		// lines are those between signature and closing brace.
		{"funlen lines", "package main\n\nfunc main() {\n\tprint(\"main!\")\n\tprint(\"is!\")\n\tprint(\"too!\")\n\tprint(\"long\")\n}\n", "main", "length", 4, "funlen too_many_lines.go"},
		{"funlen statements", "package main\n\nfunc main() {\n\tprint(\"Hello, world!\")\n\tprint(\"Hello, world!\")\n}\n", "main", "statements", 2, "funlen too_many_statements.go"},
		{"funlen statements inline func", "package main\n\nfunc main() {\n\tprint(\"Hello, world!\")\n\tif true {\n\t\ty := []int{1, 2, 3, 4}\n\t\tfor k, v := range y {\n\t\t\tf := func() { print(\"test\", k, v) }\n\t\t\tf()\n\t\t}\n\t}\n\tprint(\"Hello, world!\")\n}\n", "main", "statements", 8, "funlen too_many_statements_inline_func.go"},
		// ignores_comments.go: comment lines are subtracted.
		{"funlen ignores comments", "package main\n\nfunc main() {\n\t// Comment 1\n\t// Comment 2\n\t// Comment 3\n\tprint(\"Hello, world!\")\n}\n", "main", "length", 1, "funlen ignores_comments.go with golangci-lint's ignore-comments"},
		// Hand-derived from research 1b: funlen skips statements in else; blank lines count.
		{"funlen else not counted", "package p\n\nfunc f(a bool) {\n\tif a {\n\t\tx()\n\t} else {\n\t\ty()\n\t\tz()\n\t}\n}\n", "f", "statements", 2, "research 1b: funlen counts the if body only"},
		{"funlen blank lines count", "package p\n\nfunc f() {\n\tx()\n\n\ty()\n}\n", "f", "length", 3, "research 1b"},
		// revive testdata/argument_limit.go: foo 4, bar 2, baz 2, qux 5.
		{"revive grouped names", "package p\n\nfunc foo(a, b, c, d int) {}\nfunc qux(a string, b int, c int, d string, e int64) {}\n", "foo", "params", 4, "revive argument_limit.go"},
		{"revive five", "package p\n\nfunc qux(a string, b int, c int, d string, e int64) {}\n", "qux", "params", 5, "revive argument_limit.go"},
		{"revive unnamed params count 0", "package p\n\nfunc f(int, string) {}\n", "f", "params", 0, "research 1b: unnamed params count 0"},
		{"revive receiver excluded, variadic named", "package p\n\nfunc (r *T) f(a int, rest ...string) {}\n", "(*T).f", "params", 2, "research 1b"},
		// revive testdata/max_control_nesting.go: the else branch reaches 4.
		{"revive nesting", "package fixtures\n\nfunc mcn() {\n\tif true {\n\t\tif true {\n\t\t\tif true {\n\t\t\t}\n\t\t}\n\t} else {\n\t\tif true {\n\t\t\tif true {\n\t\t\t\tif true {\n\t\t\t\t}\n\t\t\t}\n\t\t}\n\t}\n}\n", "mcn", "nesting", 4, "revive max_control_nesting.go: else body is one level in"},
		{"revive else if adds no level", "package p\n\nfunc f(a, b, c bool) {\n\tif a {\n\t} else if b {\n\t} else if c {\n\t}\n}\n", "f", "nesting", 1, "research 1b / revive"},
		{"revive closure restarts", "package p\n\nfunc f() {\n\tif true {\n\t\tg := func() {\n\t\t\tif true {\n\t\t\t\tfor {\n\t\t\t\t}\n\t\t\t}\n\t\t}\n\t\t_ = g\n\t}\n}\n", "f", "nesting", 2, "revive max_control_nesting.go: the closure case reports nothing"},
		// Quirk: gocyclo counts && and ||; case and switch details.
		{"gocyclo counts && ||", "package p\n\nfunc f(a, b, c bool) bool {\n\treturn a && b || c\n}\n", "f", "cyclomatic", 3, "gocyclo operators.go op3mixed"},
		{"gocyclo closure counts toward the enclosing function", "package p\n\nfunc f() {\n\tg := func() {\n\t\tif true {\n\t\t}\n\t}\n\t_ = g\n}\n", "f", "cyclomatic", 2, "research 1b"},
		{"gocognit label jump", "package p\n\nfunc f() {\nOUT:\n\tfor {\n\t\tfor {\n\t\t\tcontinue OUT\n\t\t}\n\t}\n}\n", "f", "cognitive", 4, "gocognit a.go SumOfPrimes: 1 + 2 + 1"},
	})
}

func TestPythonMetrics(t *testing.T) {
	const f = "x.py"
	runCases(t, f, []metricCase{
		// ruff does not count and/or; gocyclo (above) and eslint (below) do.
		{"C901 ignores and/or", "def f(a, b, c):\n    if a and b or c:\n        pass\n", "f", "cyclomatic", 2, "ruff C901: boolean operators are not counted"},
		{"C901 with is transparent", "def f(a):\n    with a:\n        if a:\n            pass\n", "f", "cyclomatic", 2, "ruff C901: with only recurses"},
		{"C901 match", "def f(a):\n    match a:\n        case 1:\n            pass\n        case 2:\n            pass\n        case _:\n            pass\n", "f", "cyclomatic", 3, "research 1b: cases minus 1 for an irrefutable last"},
		// Sonar model, hand-derived.
		{"cognitive nesting", "def f(a, b):\n    if a:\n        for x in b:\n            if x:\n                pass\n    elif b:\n        pass\n    else:\n        pass\n", "f", "cognitive", 1 + 2 + 3 + 1 + 1, "SonarSource white paper: if, for, if at depth, elif, else"},
		{"cognitive and/or runs", "def f(a, b, c, d):\n    return a and b or c or d\n", "f", "cognitive", 2, "SonarSource white paper: one per change of operator"},
		{"cognitive nested def adds nesting", "def f(a):\n    def g():\n        if a:\n            pass\n    return g\n", "f", "cognitive", 2, "SonarSource white paper: nested functions add nesting"},
		// pylint testdata/functional/t/too/too_many_nested_blocks.py
		{"pylint nested my_function", "def my_function():\n    if 1:\n        for i in range(10):\n            if i == 2:\n                while True:\n                    try:\n                        if True:\n                            print(i)\n                    except IOError:\n                        pass\n", "my_function", "nesting", 6, "pylint too_many_nested_blocks.py: [too-many-nested-blocks] on the first if"},
		{"pylint elif adds no level", "def elif_function():\n    arg = None\n    if arg == 1:\n        return 1\n    elif arg == 2:\n        return 2\n    elif arg == 3:\n        return 3\n    return None\n", "elif_function", "nesting", 1, "pylint too_many_nested_blocks.py elif_function"},
		{"pylint else-if nests", "def else_if_function():\n    arg = None\n    if arg == 1:\n        return 1\n    else:\n        if arg == 2:\n            return 2\n        else:\n            if arg == 3:\n                return 3\n", "else_if_function", "nesting", 3, "pylint too_many_nested_blocks.py else_if_function"},
		{"pylint with is not a block", "def f(a):\n    with a:\n        with a:\n            if a:\n                pass\n", "f", "nesting", 1, "research 1b: pylint does not treat with as nesting"},
		{"pylint async for", "async def f(ait):\n    async for i in ait:\n        if i == 2:\n            while True:\n                try:\n                    if i:\n                        if i > 1:\n                            print(i)\n                except IOError:\n                    pass\n", "f", "nesting", 6, "pylint too_many_nested_blocks.py async_function_single_block"},
		// pylint testdata/functional/t/too/too_many_arguments.py
		{"pylint 9 args", "def stupid_function(arg1, arg2, arg3, arg4, arg5, arg6, arg7, arg8, arg9):\n    pass\n", "stupid_function", "params", 9, "pylint too_many_arguments.py"},
		{"pylint star args not counted", "def name1(param1, param2, param3, /, param4, param5, *args, param6=\"apple\", **kwargs):\n    pass\n", "name1", "params", 6, "pylint too_many_arguments.py name1: 6 > 5"},
		{"pylint self not counted", "class A:\n    def m(self, a, b: int, c=1, *, d):\n        pass\n", "A.m", "params", 4, "research 1b: self excluded"},
		{"pylint self after comment", "class A:\n    def m(\n        # leading comment\n        self, a):\n        pass\n", "A.m", "params", 1, "comment before self must not shift self into params"},
		{"pylint ignored names", "def f(a, _b, unused_c, ignored_d):\n    pass\n", "f", "params", 1, "research 1b: ignored-argument-names"},
		// pylint too_many_statements.py stupid_function: if + 10 elif + 13
		// prints/assigns + for + 30 prints + 1.
		{"pylint statements", pyStupid(), "stupid_function", "length", 56, "pylint too_many_statements.py, counted by hand: [too-many-statements]"},
		{"pylint docstring and try", "def f():\n    \"\"\"doc\"\"\"\n    try:\n        x()\n    except A:\n        y()\n    else:\n        z()\n    finally:\n        w()\n", "f", "length", 1 + 4 + 3, "research 1b: base 1, 4 statements, handler + else + finally"},
	})
}

func pyStupid() string {
	var b strings.Builder
	b.WriteString("def stupid_function(arg):\n    if arg == 1:\n        print(1)\n")
	for i := 2; i <= 10; i++ {
		b.WriteString("    elif arg == " + strconv.Itoa(i) + ":\n        print(1)\n")
	}
	b.WriteString("    elif arg < 1:\n        print(1)\n        print(1)\n        arg = 0\n    for _ in range(arg):\n")
	b.WriteString(strings.Repeat("        print(1)\n", 30))
	return b.String()
}

func TestJavaScriptMetrics(t *testing.T) {
	const f = "x.ts"
	// Source: eslint tests/lib/rules/complexity.js. A rule accepted at max N
	// and reported at N-1 pins the count to N.
	cx := func(src string, want int) metricCase {
		return metricCase{src, src, "a", "cyclomatic", want, "eslint complexity.js"}
	}
	runCases(t, f, []metricCase{
		cx("function a(x) {if (true) {return x;}}", 2),
		cx("function a(x) {if (true) {return x;} else {return x+1;}}", 2),
		cx("function a(x) {if (true) {return x;} else if (false) {return x+1;} else {return 4;}}", 3),
		cx("function a(x) {for(var i = 0; i < 5; i ++) {x ++;} return x;}", 2),
		cx("function a(obj) {for(var i of obj) {obj[i] = 3;}}", 2),
		cx("function a(x) {for(var i = 0; i < 5; i ++) {if(i % 2 === 0) {x ++;}} return x;}", 3),
		cx("function a(x) {try {x.getThis();} catch (e) {x.getThat();}}", 2),
		cx("function a(x) {return x === 4 ? 3 : (x === 3 ? 2 : 1);}", 3),
		cx("function a(x) {return x || 4;}", 2),
		cx("function a(x) {x ?? 4;}", 2),
		cx("function a(x) {x ||= 4;}", 2),
		cx("function a(x) {x += 4;}", 1),
		cx("function a(x) {switch(x){case 1: 1; break; case 2: 2; break; default: 3;}}", 3),
		cx("function a(x) {switch(x){case 1: 1; break; case 2: 2; break; default: if(x == 'foo') {5;};}}", 4),
		cx("function a(x) {do {'foo';} while (true)}", 2),
		cx("function a(b) { b?.c; }", 2),
		cx("function a(b = '') {}", 2),
		cx("function a(b) { const { c = '' } = b; }", 2),
		cx("function a(x) {(function() {while(true){'foo';}})(); (function() {while(true){'bar';}})();}", 1),
		// max-depth.js: each valid/invalid pair pins the depth.
		{"depth 3", "function foo() { if (true) { if (false) { if (true) { } } } }", "foo", "nesting", 3, "eslint max-depth.js"},
		{"depth else if", "function foo() { if (true) { } else if (false) { } else if (true) { } else if (false) {} }", "foo", "nesting", 1, "eslint max-depth.js"},
		{"depth else for", "function foo() { if (true) {} else { for(;;) {} } }", "foo", "nesting", 2, "eslint max-depth.js: depth 2"},
		{"depth sequential", "function foo() { if (a) {} else if (b) {} if (c) { if (d) {} } }", "foo", "nesting", 2, "eslint max-depth.js: depth 2"},
		{"depth five", "function foo() { if (a) { if (b) { if (c) { if (d) { if (e) {} } } } } }", "foo", "nesting", 5, "eslint max-depth.js"},
		{"depth arrow", "var foo = () => { if (true) { if (false) { if (true) { } } } }", "foo", "nesting", 3, "eslint max-depth.js"},
		{"depth nested function is its own", "function foo() {\n if (a) {\n var g = function() {\n if (b) { if (c) {} }\n };\n }\n}", "foo", "nesting", 1, "eslint max-depth.js: each function starts its own counter"},
		// max-params.js
		{"params 3", "function test(a, b, c) {}", "test", "params", 3, "eslint max-params.js"},
		{"params 4", "function test(a, b, c, d) {}", "test", "params", 4, "eslint max-params.js"},
		{"params arrow 4", "var test = (a, b, c, d) => {};", "test", "params", 4, "eslint max-params.js"},
		{"params function expression 4", "var test = function(a, b, c, d) {};", "test", "params", 4, "eslint max-params.js"},
		{"params single arrow param", "const f = x => x;", "f", "params", 1, "eslint max-params.js"},
		{"params this void", "function f(this: void, a: number, ...r: number[]) {}", "f", "params", 2, "eslint max-params.js countThis except-void"},
		// max-lines-per-function.js: signature and closing brace count.
		{"lines empty", "function name() {}", "name", "length", 1, "eslint max-lines-per-function.js"},
		{"lines braces", "function name() {\nvar x = 5;\nvar x = 2;\n}", "name", "length", 4, "eslint max-lines-per-function.js"},
		{"lines blanks count", "function name() {\nvar x = 5;\n\t\n \n\nvar x = 2;\n}", "name", "length", 7, "eslint max-lines-per-function.js: skipBlankLines false"},
		{"lines comments count", "function name() {\nvar x = 5;\n// a comment on it's own line\nvar x = 2; // end of line comment\n}", "name", "length", 5, "eslint max-lines-per-function.js: skipComments false"},
		{"lines arrow", "const bar = () => {\nconst x = 2 + 1;\nreturn x;\n}", "bar", "length", 4, "eslint max-lines-per-function.js"},
		// Sonar model (sonarjs S3776), hand-derived: &&, || and ?? runs, labeled break, nested functions.
		{"sonarjs nesting", "function f(a, b) { if (a) { for (const x of b) { if (x) {} } } else if (b) {} else {} }", "f", "cognitive", 1 + 2 + 3 + 1 + 1, "SonarSource white paper"},
		{"sonarjs logical runs", "function f(a, b, c, d) { return a && b || c || d; }", "f", "cognitive", 2, "SonarSource white paper"},
		{"sonarjs nested function counts for outer", "function f(a) {\n const g = () => {\n if (a) {}\n };\n}", "f", "cognitive", 2, "sonarjs S3776: nested functions add nesting"},
		{"sonarjs ternary", "function f(a) { return a ? 1 : 2; }", "f", "cognitive", 1, "SonarSource white paper"},
		{"sonarjs labeled", "function f(a) { L: for (;;) { for (;;) { break L; } } }", "f", "cognitive", 1 + 2 + 1, "SonarSource white paper"},
	})
}

// The quirks the ticket names, side by side: the same source counts
// differently in different tools, and each language follows its own.
func TestToolQuirks(t *testing.T) {
	two := measured(t, "a.go", "package p\n\nfunc f(a, b bool) {\n\tif a && b {\n\t}\n}\n")["f"]
	if two["cyclomatic"] != 3 {
		t.Errorf("gocyclo counts && : %d", two["cyclomatic"])
	}
	py := measured(t, "a.py", "def f(a, b):\n    if a and b:\n        pass\n")["f"]
	if py["cyclomatic"] != 2 {
		t.Errorf("ruff C901 does not count and: %d", py["cyclomatic"])
	}
	js := measured(t, "a.js", "function f(a, b) {\n  if (a && b) {\n  }\n}\n")["f"]
	if js["cyclomatic"] != 3 {
		t.Errorf("eslint counts && : %d", js["cyclomatic"])
	}
	// funlen leaves the signature and brace lines out, eslint counts them.
	if g, j := measured(t, "a.go", "package p\n\nfunc f() {\n\tx()\n}\n")["f"]["length"], js["length"]; g != 1 || j != 4 {
		t.Errorf("funlen %d (want 1), eslint %d (want 4)", g, j)
	}
}
