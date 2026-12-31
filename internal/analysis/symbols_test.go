package analysis_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/analysis"
)

// gitDiff builds the fixture: the diff git itself produces from base to head.
func gitDiff(t testing.TB, base, head map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "HOME="+dir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	write := func(files map[string]string) {
		for name, body := range files {
			p := filepath.Join(dir, name)
			if body == "" {
				os.Remove(p)
				continue
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	run("init", "-q")
	write(base)
	run("add", "-A")
	run("-c", "user.name=f", "-c", "user.email=f@f", "commit", "-q", "--allow-empty", "-m", "base")
	write(head)
	run("add", "-A")
	return run("diff", "--cached", "--no-color", "--find-renames", "--src-prefix=a/", "--dst-prefix=b/")
}

func analyze(t testing.TB, base, head map[string]string) *analysis.Review {
	t.Helper()
	return analyzeDiff(t, gitDiff(t, base, head), base, head)
}

func analyzeDiff(t testing.TB, diff string, base, head map[string]string) *analysis.Review {
	t.Helper()
	r, err := analysis.Analyze(diff, analysis.Input{Blob: blobs(base, head)})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func blobs(base, head map[string]string) func(analysis.Side, string) []byte {
	return func(s analysis.Side, path string) []byte {
		m := head
		if s == analysis.Base {
			m = base
		}
		if b, ok := m[path]; ok && b != "" {
			return []byte(b)
		}
		return nil
	}
}

type sym struct{ Symbol, Kind string }

func symbols(r *analysis.Review) []sym {
	var out []sym
	for _, th := range r.Themes {
		for _, id := range th.ChangeIDs {
			c := r.Changes[id]
			out = append(out, sym{c.Symbol, c.Kind})
		}
	}
	return sorted(out)
}

// sorted makes Symbol lists comparable regardless of review order.
func sorted(ss []sym) []sym {
	slices.SortFunc(ss, func(a, b sym) int { return strings.Compare(a.Symbol+a.Kind, b.Symbol+b.Kind) })
	return ss
}

func TestChangesAreTheSymbolsEachHunkTouches(t *testing.T) {
	for _, tc := range []struct {
		name, file, base, head string
		want                   []sym
	}{
		{
			name: "Go", file: "shapes.go",
			base: "package shapes\n\nconst Version = 1\n\ntype Point struct {\n\tX, Y int\n}\n\nfunc (p *Point) Move(dx int) {\n\tp.X += dx\n}\n\nfunc Area(w, h int) int {\n\treturn w * h\n}\n\nfunc Gone() {}\n" + pad(20) + "func Last() {}\n",
			head: "package shapes\n\nconst Version = 2\n\ntype Point struct {\n\tX, Y, Z int\n}\n\nfunc (p *Point) Move(dx int) {\n\tp.X += dx * 2\n}\n\nfunc Area(w, h int) int {\n\treturn w * h * 1\n}\n" + pad(20) + "func Last() {}\n\nfunc New() *Point { return &Point{} }\n",
			want: []sym{{"shapes.go:1", "modified"}, {"Point", "modified"}, {"(*Point).Move", "modified"}, {"Area", "modified"}, {"Gone", "deleted"}, {"New", "added"}},
		},
		{
			name: "Python", file: "box.py",
			base: "import os\n\nLIMIT = 1\n\nclass Box:\n    def size(self):\n        return 1\n\ndef area(w, h):\n    return w * h\n",
			head: "import os\n\nLIMIT = 2\n\nclass Box:\n    def size(self):\n        return 2\n\ndef area(w, h):\n    return w * h + 0\n",
			want: []sym{{"box.py:1", "modified"}, {"Box.size", "modified"}, {"area", "modified"}},
		},
		{
			name: "JavaScript", file: "box.js",
			base: "const limit = 1;\n\nclass Box {\n  size() {\n    return 1;\n  }\n}\n\nfunction area(w, h) {\n  return w * h;\n}\n\nconst twice = (x) => x * 2;\n",
			head: "const limit = 2;\n\nclass Box {\n  size() {\n    return 2;\n  }\n}\n\nfunction area(w, h) {\n  return w * h + 0;\n}\n\nconst twice = (x) => x * 3;\n",
			want: []sym{{"box.js:1", "modified"}, {"Box.size", "modified"}, {"area", "modified"}, {"twice", "modified"}},
		},
		{
			name: "TypeScript", file: "shape.ts",
			base: "export const limit = 1;\n\nexport interface Shape {\n  area(): number;\n}\n\nexport function area(s: Shape): number {\n  return s.area();\n}\n\ntype Id = string;\n",
			head: "export const limit = 2;\n\nexport interface Shape {\n  area(): number;\n  name: string;\n}\n\nexport function area(s: Shape): number {\n  return s.area() + 0;\n}\n\ntype Id = number;\n",
			want: []sym{{"shape.ts:1", "modified"}, {"Shape", "modified"}, {"area", "modified"}, {"Id", "modified"}},
		},
		{
			name: "TSX", file: "app.tsx",
			base: "const title = \"a\";\n\nexport function App() {\n  return <div>{title}</div>;\n}\n\nexport const Card = () => <span>card</span>;\n",
			head: "const title = \"b\";\n\nexport function App() {\n  return <div className=\"x\">{title}</div>;\n}\n\nexport const Card = () => <span>card!</span>;\n",
			want: []sym{{"app.tsx:1", "modified"}, {"App", "modified"}, {"Card", "modified"}},
		},
		{
			name: "no grammar", file: "notes.txt",
			base: "a\nb\n",
			head: "a\nc\n",
			want: []sym{{"notes.txt:1", "modified"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := analyze(t, map[string]string{tc.file: tc.base}, map[string]string{tc.file: tc.head})
			if got := symbols(r); !reflect.DeepEqual(got, sorted(tc.want)) {
				t.Errorf("Changes:\n got %v\nwant %v", got, tc.want)
			}
		})
	}
}

func pad(n int) string { return strings.Repeat("\n", n) }

func TestASymbolEditedInTwoHunksIsOneChange(t *testing.T) {
	body := "func Long() {\n\ta := 1\n" + strings.Repeat("\t_ = a\n", 20) + "\tb := 2\n\t_ = b\n}\n"
	edited := strings.Replace(strings.Replace(body, "a := 1", "a := 10", 1), "b := 2", "b := 20", 1)
	r := analyze(t, map[string]string{"l.go": "package l\n\n" + body}, map[string]string{"l.go": "package l\n\n" + edited})
	if got := symbols(r); !reflect.DeepEqual(got, []sym{{"Long", "modified"}}) {
		t.Errorf("Changes: %v", got)
	}
}

// Two symbols of one name must not lend each other their Signals.
func TestSignalsAreOfTheSymbolThatChanged(t *testing.T) {
	const branch = "        if v:\n            pass\n"
	const jsBranch = "    if (v) return 1;\n"
	prop := "class A:\n    @property\n    def x(self):\n        return 1\n\n    @x.setter\n    def x(self, v):\n        a = v\n\n    @x.deleter\n    def x(self):\n        b = 1\n"
	js := "module.exports = {\n  login(v) {\n    a();\n  },\n  'pay': (v) => {\n    b();\n  },\n};\nexports.refund = function (v) {\n    c();\n};\nmodule.exports.undo = (v) => {\n    d();\n};\nexport default (v) => {\n    e();\n};\n"
	dup := "if a:\n    def f(v):\n        x = 1\nelse:\n    def f(v):\n        y = 1\n"
	for _, tc := range []struct {
		file, base, at, with string
		want                 string // symbol and cyclomatic complexity, before and after
	}{
		{"a.py", prop, "        return 1\n", strings.Repeat(branch, 3), "A.x 1→4"},
		{"a.py", prop, "        a = v\n", strings.Repeat(branch, 18), "A.x.setter 1→19"},
		{"a.py", prop, "        b = 1\n", strings.Repeat(branch, 2), "A.x.deleter 1→3"},
		{"a.py", dup, "        y = 1\n", strings.Repeat(branch, 18), "f"},
		{"b.py", "def f(v):\n    x = 1\ndef f(v):\n    y = 1\n", "def f(v):\n    y = 1\n", "", "f"}, // two before, one after
		{"a.js", js, "    a();\n", strings.Repeat(jsBranch, 5), "login 1→6"},
		{"a.js", js, "    b();\n", strings.Repeat(jsBranch, 5), "pay 1→6"},
		{"a.js", js, "    c();\n", strings.Repeat(jsBranch, 5), "refund 1→6"},
		{"a.js", js, "    d();\n", strings.Repeat(jsBranch, 5), "undo 1→6"},
		{"a.js", js, "    e();\n", strings.Repeat(jsBranch, 5), "default 1→6"},
		{"a.ts", js, "    e();\n", strings.Repeat(jsBranch, 5), "default 1→6"},
	} {
		r := analyze(t, map[string]string{tc.file: tc.base}, map[string]string{tc.file: strings.Replace(tc.base, tc.at, tc.with, 1)})
		var got []string
		for _, c := range r.Changes {
			s := c.Symbol
			for _, sig := range c.Signals {
				if sig.Metric == "cyclomatic" {
					s += fmt.Sprintf(" %d→%d", sig.Before, sig.After)
				}
			}
			got = append(got, s)
		}
		if len(got) != 1 || got[0] != tc.want {
			t.Errorf("%s, %q changed: %q, want %q", tc.file, tc.at, got, tc.want)
		}
	}
}

// Callbacks stay in the Change around them: a test file is not one Change per
// it(), and a component is not one per option of its hooks.
func TestCallbacksAreNotSymbols(t *testing.T) {
	base := "describe('a', () => {\n  mock({ get: () => 1 });\n  it('b', () => {\n    c(1);\n  });\n});\n" + pad(20) +
		"function App() {\n  use({ onOk: () => 1 });\n}\n"
	r := analyze(t, map[string]string{"a.test.js": base}, map[string]string{"a.test.js": strings.NewReplacer("=> 1", "=> 2", "c(1)", "c(2)").Replace(base)})
	if got := symbols(r); !reflect.DeepEqual(got, sorted([]sym{{"a.test.js:1", "modified"}, {"App", "modified"}})) {
		t.Errorf("Changes: %v", got)
	}
}

func TestDocCommentsAndDecoratorsBelongToTheirSymbol(t *testing.T) {
	r := analyze(t,
		map[string]string{"d.go": "package d\n\nfunc A() {}\n", "d.py": "x = 1\n"},
		map[string]string{
			"d.go": "package d\n\nfunc A() {}\n\n// B is new.\n// It has a doc comment.\nfunc B() {}\n",
			"d.py": "x = 1\n\n\n@cache\ndef f():\n    pass\n",
		})
	if got := symbols(r); !reflect.DeepEqual(got, []sym{{"B", "added"}, {"f", "added"}}) {
		t.Errorf("Changes: %v", got)
	}
}

func TestAddedAndDeletedFilesAreSymbolsToo(t *testing.T) {
	r := analyze(t,
		map[string]string{"old.py": "def gone():\n    pass\n"},
		map[string]string{"old.py": "", "new.go": "package n\n\nfunc Fresh() {}\n"})
	want := []sym{{"new.go:1", "added"}, {"Fresh", "added"}, {"gone", "deleted"}}
	if got := symbols(r); !reflect.DeepEqual(got, sorted(want)) {
		t.Errorf("Changes:\n got %v\nwant %v", got, want)
	}
}

func TestSymbolChangeIDIsAContentHash(t *testing.T) {
	src := "package m\n\n%sfunc F() int {\n\treturn %s\n}\n"
	id := func(above, before, after string) string {
		r := analyze(t,
			map[string]string{"m.go": sprintf(src, above, before)},
			map[string]string{"m.go": sprintf(src, above, after)})
		if len(r.Changes) != 1 {
			t.Fatalf("want one Change, got %v", symbols(r))
		}
		for id := range r.Changes {
			return id
		}
		return ""
	}
	moved := strings.Repeat("var _ = 0\n", 50)
	if id("", "1", "2") != id(moved, "1", "2") {
		t.Error("moving the edit down 50 lines changed its ID")
	}
	if id("", "1", "2") == id("", "1", "3") {
		t.Error("changing one character of the edit kept its ID")
	}
	f := id("", "1", "2")
	src = strings.Replace(src, "func F", "func G", 1)
	if f == id("", "1", "2") {
		t.Error("the same edit in another symbol has the same ID")
	}
}

func sprintf(format string, a ...string) string {
	for _, s := range a {
		format = strings.Replace(format, "%s", s, 1)
	}
	return format
}

func TestModifiedLinesCarryTheChangedWords(t *testing.T) {
	r := analyze(t,
		map[string]string{"w.go": "package w\n\nfunc W() int {\n\treturn width * 2\n\tpanic(1)\n}\n"},
		map[string]string{"w.go": "package w\n\nfunc W() int {\n\treturn height * 2 // tall\n\tos.Exit(2)\n}\n"})
	var got []string
	for _, c := range r.Changes {
		for _, l := range c.Lines {
			for _, w := range l.Words {
				got = append(got, string(l.Kind)+l.Text[w.Start:w.End])
			}
		}
	}
	want := []string{"-width", "+height", "+ // tall"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("changed words: got %q, want %q", got, want)
	}
}

// The ID leaves out where a Change is, so that marks and caches survive a
// rebase; the Place holds what the edit sits between.
func TestPlaceChangesWhenAnEditMovesAndNotWhenTheCodeAroundItDoes(t *testing.T) {
	const check = "\tif !u.Admin { return errDenied }\n"
	drop := func(before, mid, after string) string {
		return "package p\n\nfunc Delete(u User, id string) error {\n\tlog(id)\n" + before + "\tif err := db.Drop(id); err != nil {\n\t\treturn err\n\t}\n" + mid + "\treturn nil\n" + after + "}\n"
	}
	env := func(staging, production string) string {
		pad := "    a: 1\n    b: 2\n    c: 3\n    d: 4\n"
		return "envs:\n  staging:\n" + pad + staging + "  production:\n" + pad + production
	}
	const off = "    authRequired: false\n"
	const far = "package p\n\nvar added int\n\nfunc New() {}\n"
	for _, tc := range []struct {
		name, file         string
		base, head         string
		base2, head2       string
		sameID, samePlaces bool
	}{
		{"a check moves below the call it guards", "d.go", drop("", "", ""), drop(check, "", ""), drop("", "", ""), drop("", check, ""), true, false},
		{"a setting moves to another section", "deploy.yaml", env("", ""), env(off, ""), env("", ""), env("", off), true, false},
		{"one of two lines moves over an unchanged one", "x.txt", "a\nb\nc\n", "a\nN\nN\nb\nc\n", "a\nb\nc\n", "a\nN\nb\nN\nc\n", true, false},
		{"other content in a binary", "tool.wasm", "\x00base", "\x00good", "\x00base", "\x00evil", true, false},
		{"a rebase over code elsewhere in the file", "d.go", drop("", "", ""), drop(check, "", ""),
			strings.Replace(drop("", "", ""), "package p\n", far, 1), strings.Replace(drop(check, "", ""), "package p\n", far, 1), true, true},
		{"a rebase that adds a blank line by the edit", "d.go", drop("", "", ""), drop(check, "", ""),
			strings.Replace(drop("", "", ""), "log(id)\n", "log(id)\n\n", 1), strings.Replace(drop(check, "", ""), "log(id)\n", "log(id)\n\n", 1), true, true},
		{"a new edit", "d.go", drop("", "", ""), drop(check, "", ""), drop("", "", ""), drop("\tother()\n", "", ""), false, true},
	} {
		var cs []*analysis.Change
		for _, v := range [][2]string{{tc.base, tc.head}, {tc.base2, tc.head2}} {
			r := analyze(t, map[string]string{tc.file: v[0]}, map[string]string{tc.file: v[1]})
			for _, c := range r.Changes {
				if c.Place == "" {
					t.Errorf("%s: no Place for %+v", tc.name, c)
				}
				cs = append(cs, c)
			}
		}
		if len(cs) != 2 {
			t.Fatalf("%s: want one Change a side, got %d", tc.name, len(cs))
		}
		if (cs[0].ID == cs[1].ID) != tc.sameID || (cs[0].Place == cs[1].Place) != tc.samePlaces {
			t.Errorf("%s: IDs %s %s, Places %s %s", tc.name, cs[0].ID, cs[1].ID, cs[0].Place, cs[1].Place)
		}
	}
}
