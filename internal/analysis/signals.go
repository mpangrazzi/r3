package analysis

import (
	"path"
	"slices"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

// Signal is one metric of a function before and after the PR, with the
// threshold it is judged against. It is over when After > Threshold.
type Signal struct {
	Metric                   string
	Before, After, Threshold int
}

func (s Signal) Over() bool { return s.After > s.Threshold }

// Raised reports that the PR put s over its threshold or made it worse there,
// as opposed to touching a function that was already over by the same amount.
func (s Signal) Raised() bool { return s.Over() && s.After > s.Before }

// Metric is one row of the registry: how a language counts a metric, what it
// is judged against, and the text `?` shows. Counting and help share the row.
type Metric struct {
	Name      string // cyclomatic | cognitive | length | statements | nesting | params
	Threshold int
	Tool      string // the standard tool whose counting rules this follows
	How       string // how it counts, as the help shows it
	Source    string // where the threshold comes from, and whether the rule is on by default
	count     func(fn *sitter.Node, src []byte) int
}

// MetricFor returns the registry row for file's language and metric name.
func MetricFor(file, name string) (Metric, bool) {
	if g := grammars[path.Ext(file)]; g != nil {
		for _, m := range g.metrics {
			if m.Name == name {
				return m, true
			}
		}
	}
	return Metric{}, false
}

var (
	goMetrics = []Metric{
		{"cyclomatic", 15, "gocyclo",
			"1, plus 1 for each if, for, range, non-default case, non-default select case, and each && or ||. else adds nothing. Closures count toward the enclosing function.",
			"golangci-lint recommends 10-20 and defaults to 30; r3 uses 15. gocyclo is off by default in golangci-lint.", goCyclo},
		{"cognitive", 15, "gocognit (SonarSource model)",
			"if, switch, select, for add 1 plus the nesting level. else if and else add 1. A run of && or || adds 1 per change of operator. Labeled break/continue/goto add 1. Recursion adds 1. Function literals add nesting only.",
			"SonarSource's recommended 15 (gocognit and golangci-lint default to 30). gocognit is off by default in golangci-lint.", goCognitive},
		{"length", 60, "funlen",
			"Lines strictly between the signature line and the closing brace, minus comments. Blank lines count.",
			"funlen's default of 60 lines. funlen is off by default in golangci-lint.", goLines},
		{"statements", 40, "funlen",
			"Statements, nested ones included. An if, for, switch or select counts 1 plus its body only: statements in an else branch are not counted. Function literals count toward the parent.",
			"funlen's default of 40 statements. funlen is off by default in golangci-lint.", goStatements},
		{"nesting", 5, "revive max-control-nesting",
			"Deepest nesting of if, for, switch and select. else if does not add a level. A function literal starts again at 0.",
			"revive's default of 5. max-control-nesting is not in revive's default rule set.", goNesting},
		{"params", 8, "revive argument-limit",
			"Named parameters. The receiver is excluded and unnamed parameters count 0.",
			"revive's default of 8. argument-limit is not in revive's default rule set.", goParams},
	}
	pyMetrics = []Metric{
		{"cyclomatic", 10, "ruff C901",
			"1, plus 1 for each if, elif, for, while, except, finally, try-else, match case (not the last if irrefutable) and nested def. and/or and comprehensions are not counted.",
			"ruff's default of 10. C901 is not in ruff's default rule set.", pyCyclo},
		{"cognitive", 15, "SonarSource model (complexipy)",
			"if, for, while, except, match, conditional expressions add 1 plus the nesting level. elif and else add 1. A run of and/or adds 1 per change of operator. Nested functions and lambdas add nesting only.",
			"complexipy's default of 15. ruff and pylint have no cognitive complexity rule.", pyCognitive},
		{"length", 50, "pylint max-statements",
			"Statements, nested ones included: 1, plus each statement. if, elif and else count 1 each. try counts each handler, else and finally. Docstrings are not counted.",
			"pylint's default of 50. Pylint's design checks run by default.", pyStatements},
		{"nesting", 5, "pylint max-nested-blocks",
			"Deepest nesting of if, for, while and try. elif does not add a level, and with does not count.",
			"pylint's default of 5. Pylint's design checks run by default.", pyNesting},
		{"params", 5, "pylint max-args",
			"Positional-only, regular and keyword-only parameters. self, cls, *args, **kwargs and names starting with _, ignored_ or unused_ are not counted.",
			"pylint's default of 5. Pylint's design checks run by default.", pyParams},
	}
	jsMetrics = []Metric{
		{"cyclomatic", 20, "eslint complexity",
			"1, plus 1 for each if, loop, catch, ?:, case with a test, &&, ||, ??, logical assignment, ?. and default parameter value. Nested functions are scored on their own.",
			"eslint's default of 20. The complexity rule is off unless configured.", jsCyclo},
		{"cognitive", 15, "sonarjs cognitive-complexity",
			"if, loops, switch, catch, ?: add 1 plus the nesting level. else if and else add 1. A run of &&, || or ?? adds 1 per change of operator. Labeled break/continue add 1. Nested functions add nesting and count toward the outer function.",
			"sonarjs's default of 15. The rule is part of eslint-plugin-sonarjs, not eslint core.", jsCognitive},
		{"length", 50, "eslint max-lines-per-function",
			"Every line from the start of the function to its end, inclusive: signature and closing brace count, and so do blank lines and comments.",
			"eslint's default of 50. The rule is off unless configured.", jsLines},
		{"nesting", 4, "eslint max-depth",
			"Deepest nesting of if (not else if), switch, try, loops and with. Nested functions are counted on their own.",
			"eslint's default of 4. The rule is off unless configured.", jsNesting},
		{"params", 3, "eslint max-params",
			"The number of parameters, rest parameters included.",
			"eslint's default of 3. The rule is off unless configured.", jsParams},
	}
)

// --- tree helpers -----------------------------------------------------------

func set(kinds ...string) map[string]bool {
	m := make(map[string]bool, len(kinds))
	for _, k := range kinds {
		m[k] = true
	}
	return m
}

// forEachChild calls f for every direct child of n via a TreeCursor, avoiding
// slice allocations and repeated index lookups. f returns false to stop early.
func forEachChild(n *sitter.Node, f func(child *sitter.Node, field string) bool) {
	if n == nil {
		return
	}
	cur := n.Walk()
	defer cur.Close()
	if !cur.GotoFirstChild() {
		return
	}
	for {
		if !f(cur.Node(), cur.FieldName()) {
			return
		}
		if !cur.GotoNextSibling() {
			return
		}
	}
}

// each calls f for every descendant of n (not n itself) using a single
// TreeCursor; f returns false to skip a node's children.
func each(n *sitter.Node, f func(*sitter.Node) bool) {
	if n == nil {
		return
	}
	cur := n.Walk()
	defer cur.Close()
	var walk func()
	walk = func() {
		if !cur.GotoFirstChild() {
			return
		}
		for {
			if f(cur.Node()) {
				walk()
			}
			if !cur.GotoNextSibling() {
				break
			}
		}
		cur.GotoParent()
	}
	walk()
}

func op(n *sitter.Node, src []byte) string {
	if o := n.ChildByFieldName("operator"); o != nil {
		return o.Utf8Text(src)
	}
	return ""
}

func rows(n *sitter.Node) int { return int(n.EndPosition().Row) - int(n.StartPosition().Row) }

// --- cyclomatic -------------------------------------------------------------

func goCyclo(fn *sitter.Node, src []byte) int {
	c := 1
	each(fn, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "if_statement", "for_statement", "expression_case", "type_case", "communication_case":
			c++
		case "binary_expression":
			if o := op(n, src); o == "&&" || o == "||" {
				c++
			}
		}
		return true
	})
	return c
}

func isCaptureIdent(s string) bool {
	if len(s) == 0 || !(s[0] >= 'a' && s[0] <= 'z' || s[0] >= 'A' && s[0] <= 'Z' || s[0] == '_') {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isWordByte(s[i]) {
			return false
		}
	}
	return true
}

func pyCyclo(fn *sitter.Node, src []byte) int {
	c := 1
	each(fn, func(n *sitter.Node) bool {
		switch n.Kind() {
		case "if_statement", "elif_clause", "for_statement", "while_statement",
			"except_clause", "except_group_clause", "finally_clause", "function_definition":
			c++
		case "else_clause":
			if parentIs(n, "try_statement") {
				c++
			}
		case "match_statement":
			var cases []*sitter.Node
			each(n, func(m *sitter.Node) bool {
				k := m.Kind()
				if k == "case_clause" {
					cases = append(cases, m)
				}
				return k == "block"
			})
			c += len(cases)
			if len(cases) > 0 && irrefutable(cases[len(cases)-1], src) {
				c--
			}
		}
		return true
	})
	return c
}

// irrefutable reports a `case _:` or `case name:` without a guard.
func irrefutable(c *sitter.Node, src []byte) bool {
	if c.ChildByFieldName("guard") != nil {
		return false
	}
	res := false
	forEachChild(c, func(k *sitter.Node, _ string) bool {
		if k.Kind() == "case_pattern" {
			t := k.Utf8Text(src)
			res = isCaptureIdent(t) && t != "None" && t != "True" && t != "False"
			return false
		}
		return true
	})
	return res
}

var jsFuncs = set("function_declaration", "function_expression", "function", "arrow_function",
	"generator_function", "generator_function_declaration", "method_definition")

func jsCyclo(fn *sitter.Node, src []byte) int {
	c := 1
	each(fn, func(n *sitter.Node) bool {
		k := n.Kind()
		if jsFuncs[k] {
			return false
		}
		switch k {
		case "if_statement", "for_statement", "for_in_statement", "while_statement", "do_statement",
			"catch_clause", "ternary_expression", "switch_case", "optional_chain",
			"assignment_pattern", "object_assignment_pattern":
			c++
		case "required_parameter", "optional_parameter":
			if n.ChildByFieldName("value") != nil {
				c++
			}
		case "binary_expression":
			if o := op(n, src); o == "&&" || o == "||" || o == "??" {
				c++
			}
		case "augmented_assignment_expression":
			if o := op(n, src); o == "&&=" || o == "||=" || o == "??=" {
				c++
			}
		}
		return true
	})
	return c
}

// --- cognitive (SonarSource) ------------------------------------------------

// cogLang is what the cognitive walk needs to know about a grammar.
type cogLang struct {
	structural, funcs map[string]bool
	// flat reports an else if / else, which adds 1 and no nesting.
	flat func(n *sitter.Node) bool
	// logic names the operator of a logical expression, or "".
	logic func(n *sitter.Node, src []byte) string
	// jump reports a labeled break/continue or a goto.
	jump func(n *sitter.Node) bool
	// recursive is the name of the function whose self-calls count, or "".
	recursive string
}

func parentIs(n *sitter.Node, kind string) bool {
	p := n.Parent()
	return p != nil && p.Kind() == kind
}

func isAlt(n *sitter.Node, parent string) bool {
	p := n.Parent()
	if p == nil || p.Kind() != parent {
		return false
	}
	a := p.ChildByFieldName("alternative")
	return a != nil && a.Id() == n.Id()
}

func (l cogLang) score(fn *sitter.Node, src []byte) int {
	if fn == nil {
		return 0
	}
	total, recursed := 0, false
	cur := fn.Walk()
	defer cur.Close()
	var walk func(nest int)
	walk = func(nest int) {
		if !cur.GotoFirstChild() {
			return
		}
		for {
			n := cur.Node()
			k := n.Kind()
			childNest := nest
			switch {
			case l.flat(n):
				total++
			case l.structural[k]:
				total += 1 + nest
				childNest++
			case l.funcs[k]:
				childNest++
			case l.jump != nil && l.jump(n):
				total++
			case k == "call_expression" && l.recursive != "" && !recursed:
				if f := n.ChildByFieldName("function"); f != nil && f.Kind() == "identifier" && f.Utf8Text(src) == l.recursive {
					recursed = true
					total++
				}
			}
			if (k == "binary_expression" || k == "boolean_operator") && l.logic(n, src) != "" && !l.inSequence(n, src) {
				total += changes(l, n, src)
			}
			walk(childNest)
			if !cur.GotoNextSibling() {
				break
			}
		}
		cur.GotoParent()
	}
	walk(0)
	return total
}

// unparen skips redundant parentheses, which the Sonar model sees through.
func unparen(n *sitter.Node) *sitter.Node {
	for n != nil && n.Kind() == "parenthesized_expression" && n.NamedChildCount() == 1 {
		n = n.NamedChild(0)
	}
	return n
}

// inSequence reports that n is an operand of a logical expression, so the
// expression above it already counted the whole run.
func (l cogLang) inSequence(n *sitter.Node, src []byte) bool {
	p := n.Parent()
	for p != nil && p.Kind() == "parenthesized_expression" {
		p = p.Parent()
	}
	return p != nil && l.logic(p, src) != ""
}

// changes counts the runs of one operator in the flattened expression n.
func changes(l cogLang, n *sitter.Node, src []byte) int {
	c := 0
	prev := ""
	var flatten func(n *sitter.Node)
	flatten = func(n *sitter.Node) {
		n = unparen(n)
		if n == nil {
			return
		}
		o := l.logic(n, src)
		if o == "" {
			return
		}
		flatten(n.ChildByFieldName("left"))
		if o != prev {
			c++
			prev = o
		}
		flatten(n.ChildByFieldName("right"))
	}
	flatten(n)
	return c
}

func binLogic(ops ...string) func(*sitter.Node, []byte) string {
	return func(n *sitter.Node, src []byte) string {
		if k := n.Kind(); k == "binary_expression" || k == "boolean_operator" {
			v := op(n, src)
			if slices.Contains(ops, v) {
				return v
			}
		}
		return ""
	}
}

var (
	goCog = cogLang{
		structural: set("if_statement", "for_statement", "expression_switch_statement", "type_switch_statement", "select_statement"),
		funcs:      set("func_literal"),
		flat:       func(n *sitter.Node) bool { return isAlt(n, "if_statement") },
		logic:      binLogic("&&", "||"),
		jump: func(n *sitter.Node) bool {
			switch n.Kind() {
			case "goto_statement":
				return true
			case "break_statement", "continue_statement":
				return n.NamedChildCount() > 0
			}
			return false
		},
	}
	pyCog = cogLang{
		structural: set("if_statement", "for_statement", "while_statement", "except_clause", "except_group_clause", "match_statement", "conditional_expression"),
		funcs:      set("function_definition", "lambda"),
		flat: func(n *sitter.Node) bool {
			return (n.Kind() == "elif_clause" || n.Kind() == "else_clause") && parentIs(n, "if_statement")
		},
		logic: binLogic("and", "or"),
	}
	jsCog = cogLang{
		structural: set("if_statement", "for_statement", "for_in_statement", "while_statement", "do_statement", "switch_statement", "catch_clause", "ternary_expression"),
		funcs:      jsFuncs,
		flat: func(n *sitter.Node) bool {
			switch n.Kind() {
			case "else_clause":
				return n.NamedChildCount() == 1 && n.NamedChild(0).Kind() != "if_statement"
			case "if_statement":
				return parentIs(n, "else_clause")
			}
			return false
		},
		logic: binLogic("&&", "||", "??"),
		jump: func(n *sitter.Node) bool {
			return (n.Kind() == "break_statement" || n.Kind() == "continue_statement") && n.ChildByFieldName("label") != nil
		},
	}
)

func goCognitive(fn *sitter.Node, src []byte) int {
	l := goCog
	if name := fn.ChildByFieldName("name"); name != nil {
		l.recursive = name.Utf8Text(src)
	}
	return l.score(fn, src)
}
func pyCognitive(fn *sitter.Node, src []byte) int { return pyCog.score(fn, src) }
func jsCognitive(fn *sitter.Node, src []byte) int { return jsCog.score(fn, src) }

// --- length -----------------------------------------------------------------

// goLines follows funlen with golangci-lint's ignore-comments: the lines
// between signature and closing brace, less one per comment.
func goLines(fn *sitter.Node, src []byte) int {
	n := rows(fn) - 1
	each(fn, func(c *sitter.Node) bool {
		if c.Kind() == "comment" {
			n--
		}
		return true
	})
	return max(n, 0)
}

// goStatements follows funlen's statement count, including its quirk of
// ignoring else branches.
func goStatements(fn *sitter.Node, src []byte) int {
	body := fn.ChildByFieldName("body")
	if body == nil {
		return 0
	}
	return goStmts(body)
}

// goStmts counts the statements directly under n.
func goStmts(n *sitter.Node) int {
	if n == nil {
		return 0
	}
	c := 0
	forEachChild(n, func(s *sitter.Node, _ string) bool {
		if s.IsNamed() && s.Kind() != "comment" {
			c += goStmt(s)
		}
		return true
	})
	return c
}

func goStmt(s *sitter.Node) int {
	switch s.Kind() {
	case "statement_list", "block":
		return goStmts(s)
	case "if_statement":
		return 1 + goStmts(s.ChildByFieldName("consequence"))
	case "for_statement":
		return 1 + goStmts(s.ChildByFieldName("body"))
	case "expression_switch_statement", "type_switch_statement", "select_statement":
		return 1 + goStmts(s)
	case "expression_case", "type_case", "communication_case", "default_case":
		c := 1
		forEachChild(s, func(k *sitter.Node, field string) bool {
			if k.IsNamed() && k.Kind() != "comment" && field == "" {
				c += goStmt(k)
			}
			return true
		})
		return c
	case "short_var_declaration", "assignment_statement":
		return 1 + funcLits(s.ChildByFieldName("right"))
	case "go_statement", "defer_statement":
		c := 1
		if call := s.NamedChild(0); call != nil {
			c += funcLits(call.ChildByFieldName("function"))
		}
		return c
	}
	return 1
}

// funcLits counts the statements of function literals directly in n.
func funcLits(n *sitter.Node) int {
	if n == nil {
		return 0
	}
	if n.Kind() == "func_literal" {
		return goStmts(n.ChildByFieldName("body"))
	}
	c := 0
	if n.Kind() == "expression_list" {
		forEachChild(n, func(k *sitter.Node, _ string) bool {
			c += funcLits(k)
			return true
		})
	}
	return c
}

// pyStatements follows pylint's max-statements.
func pyStatements(fn *sitter.Node, src []byte) int {
	c := 1
	each(fn, func(s *sitter.Node) bool {
		k := s.Kind()
		switch k {
		case "block":
			idx := 0
			forEachChild(s, func(st *sitter.Node, _ string) bool {
				if st.IsNamed() && st.Kind() != "comment" && st.Kind() != "try_statement" && !(idx == 0 && isDocstring(st)) {
					c++
				}
				idx++
				return true
			})
		case "elif_clause", "except_clause", "except_group_clause", "finally_clause":
			c++
		case "else_clause": // of an if or a try, but not of a loop
			if !parentIs(s, "for_statement") && !parentIs(s, "while_statement") {
				c++
			}
		}
		return k != "function_definition" && k != "class_definition"
	})
	return c
}

func isDocstring(st *sitter.Node) bool {
	return st.Kind() == "expression_statement" && st.NamedChildCount() == 1 && st.NamedChild(0).Kind() == "string"
}

func jsLines(fn *sitter.Node, src []byte) int { return rows(fn) + 1 }

// --- nesting ----------------------------------------------------------------

type nestLang struct {
	blocks map[string]bool
	// flat reports an else if, which adds no level.
	flat func(n *sitter.Node) bool
	// funcs: nested functions. reset starts them again at 0 (counting toward
	// the result); otherwise they are skipped.
	funcs map[string]bool
	reset bool
}

func (l nestLang) depth(fn *sitter.Node) int {
	if fn == nil {
		return 0
	}
	best := 0
	cur := fn.Walk()
	defer cur.Close()
	var walk func(d int)
	walk = func(d int) {
		if !cur.GotoFirstChild() {
			return
		}
		for {
			n := cur.Node()
			k := n.Kind()
			childD := d
			skip := false
			switch {
			case l.funcs[k]:
				if !l.reset {
					skip = true
				} else {
					childD = 0
				}
			case l.flat != nil && l.flat(n):
			case l.blocks[k]:
				childD++
				best = max(best, childD)
			}
			if !skip {
				walk(childD)
			}
			if !cur.GotoNextSibling() {
				break
			}
		}
		cur.GotoParent()
	}
	walk(0)
	return best
}

var (
	goNest = nestLang{
		blocks: set("if_statement", "for_statement", "expression_switch_statement", "type_switch_statement", "select_statement"),
		flat:   func(n *sitter.Node) bool { return isAlt(n, "if_statement") },
		funcs:  set("func_literal"), reset: true,
	}
	pyNest = nestLang{
		blocks: set("if_statement", "for_statement", "while_statement", "try_statement"),
		funcs:  set("function_definition"),
	}
	jsNest = nestLang{
		blocks: set("if_statement", "switch_statement", "try_statement", "while_statement", "do_statement", "for_statement", "for_in_statement", "with_statement"),
		flat:   func(n *sitter.Node) bool { return parentIs(n, "else_clause") },
		funcs:  jsFuncs,
	}
)

func goNesting(fn *sitter.Node, src []byte) int { return goNest.depth(fn) }
func pyNesting(fn *sitter.Node, src []byte) int { return pyNest.depth(fn) }
func jsNesting(fn *sitter.Node, src []byte) int { return jsNest.depth(fn) }

// --- parameters -------------------------------------------------------------

// goParams follows revive's argument-limit: names, not declarations.
func goParams(fn *sitter.Node, src []byte) int {
	ps := fn.ChildByFieldName("parameters")
	if ps == nil {
		return 0
	}
	c := 0
	forEachChild(ps, func(d *sitter.Node, _ string) bool {
		forEachChild(d, func(k *sitter.Node, _ string) bool {
			if k.Kind() == "identifier" {
				c++
			}
			return true
		})
		return true
	})
	return c
}

func isIgnoredArg(s string) bool {
	return strings.HasPrefix(s, "_") || strings.HasPrefix(s, "ignored_") || strings.HasPrefix(s, "unused_")
}

// pyParams follows pylint's max-args.
func pyParams(fn *sitter.Node, src []byte) int {
	ps := fn.ChildByFieldName("parameters")
	if ps == nil {
		return 0
	}
	c := 0
	firstParam := true
	forEachChild(ps, func(p *sitter.Node, _ string) bool {
		var name *sitter.Node
		switch p.Kind() {
		case "identifier":
			name = p
		case "typed_parameter":
			if p.NamedChildCount() > 0 && p.NamedChild(0).Kind() == "identifier" {
				name = p.NamedChild(0)
			}
		case "default_parameter", "typed_default_parameter":
			name = p.ChildByFieldName("name")
		}
		if name == nil {
			return true
		}
		isFirst := firstParam
		firstParam = false
		t := name.Utf8Text(src)
		if isIgnoredArg(t) || isFirst && (t == "self" || t == "cls") {
			return true
		}
		c++
		return true
	})
	return c
}

// jsParams follows eslint's max-params, which counts a TS `this: void` out.
func jsParams(fn *sitter.Node, src []byte) int {
	if p := fn.ChildByFieldName("parameter"); p != nil {
		return 1
	}
	ps := fn.ChildByFieldName("parameters")
	if ps == nil {
		return 0
	}
	c := 0
	forEachChild(ps, func(p *sitter.Node, _ string) bool {
		if !p.IsNamed() || p.Kind() == "comment" {
			return true
		}
		if pat := p.ChildByFieldName("pattern"); pat != nil && pat.Kind() == "this" && strings.Contains(p.Utf8Text(src), "void") {
			return true
		}
		c++
		return true
	})
	return c
}

// --- wiring -----------------------------------------------------------------

// funcNode is the node whose body the metrics measure, or nil for symbols
// that are not functions.
func funcNode(n *sitter.Node) *sitter.Node {
	switch n.Kind() {
	case "function_declaration", "method_declaration", "function_definition",
		"generator_function_declaration", "method_definition":
		return n
	case "variable_declarator": // const f = () => …
		return n.ChildByFieldName("value")
	}
	return nil
}

// measure counts every metric of language g for function node fn.
func (g *grammar) measure(fn *sitter.Node, src []byte) []int {
	out := make([]int, len(g.metrics))
	for i, m := range g.metrics {
		out[i] = m.count(fn, src)
	}
	return out
}

// signals compares the before and after measures of a modified or added
// symbol. A deleted symbol has none.
func signals(g *grammar, before, after []int) []Signal {
	if after == nil {
		return nil
	}
	out := make([]Signal, len(g.metrics))
	for i, m := range g.metrics {
		b := 0
		if i < len(before) {
			b = before[i]
		}
		out[i] = Signal{m.Name, b, after[i], m.Threshold}
	}
	return out
}

// changeSignals is the Signals of a Change of kind in file, given its symbol
// on each side.
func changeSignals(file, kind string, base, head *symbol) []Signal {
	g := grammars[path.Ext(file)]
	if g == nil || head == nil || kind == "deleted" {
		return nil
	}
	var before []int
	if base != nil && kind != "added" {
		before = base.measures
	}
	return signals(g, before, head.measures)
}
