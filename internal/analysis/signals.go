package analysis

import (
	"bytes"
	"path"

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
			"golangci-lint recommends 10-20 and defaults to 30; r3 uses 15. gocyclo is off by default in golangci-lint."},
		{"cognitive", 15, "gocognit (SonarSource model)",
			"if, switch, select, for add 1 plus the nesting level. else if and else add 1. A run of && or || adds 1 per change of operator. Labeled break/continue/goto add 1. Recursion adds 1. Function literals add nesting only.",
			"SonarSource's recommended 15 (gocognit and golangci-lint default to 30). gocognit is off by default in golangci-lint."},
		{"length", 60, "funlen",
			"Lines strictly between the signature line and the closing brace, minus comments. Blank lines count.",
			"funlen's default of 60 lines. funlen is off by default in golangci-lint."},
		{"statements", 40, "funlen",
			"Statements, nested ones included. An if, for, switch or select counts 1 plus its body only: statements in an else branch are not counted. Function literals count toward the parent.",
			"funlen's default of 40 statements. funlen is off by default in golangci-lint."},
		{"nesting", 5, "revive max-control-nesting",
			"Deepest nesting of if, for, switch and select. else if does not add a level. A function literal starts again at 0.",
			"revive's default of 5. max-control-nesting is not in revive's default rule set."},
		{"params", 8, "revive argument-limit",
			"Named parameters. The receiver is excluded and unnamed parameters count 0.",
			"revive's default of 8. argument-limit is not in revive's default rule set."},
	}
	pyMetrics = []Metric{
		{"cyclomatic", 10, "ruff C901",
			"1, plus 1 for each if, elif, for, while, except, finally, try-else, match case (not the last if irrefutable) and nested def. and/or and comprehensions are not counted.",
			"ruff's default of 10. C901 is not in ruff's default rule set."},
		{"cognitive", 15, "SonarSource model (complexipy)",
			"if, for, while, except, match, conditional expressions add 1 plus the nesting level. elif and else add 1. A run of and/or adds 1 per change of operator. Nested functions and lambdas add nesting only.",
			"complexipy's default of 15. ruff and pylint have no cognitive complexity rule."},
		{"length", 50, "pylint max-statements",
			"Statements, nested ones included: 1, plus each statement. if, elif and else count 1 each. try counts each handler, else and finally. Docstrings are not counted.",
			"pylint's default of 50. Pylint's design checks run by default."},
		{"nesting", 5, "pylint max-nested-blocks",
			"Deepest nesting of if, for, while and try. elif does not add a level, and with does not count.",
			"pylint's default of 5. Pylint's design checks run by default."},
		{"params", 5, "pylint max-args",
			"Positional-only, regular and keyword-only parameters. self, cls, *args, **kwargs and names starting with _, ignored_ or unused_ are not counted.",
			"pylint's default of 5. Pylint's design checks run by default."},
	}
	jsMetrics = []Metric{
		{"cyclomatic", 20, "eslint complexity",
			"1, plus 1 for each if, loop, catch, ?:, case with a test, &&, ||, ??, logical assignment, ?. and default parameter value. Nested functions are scored on their own.",
			"eslint's default of 20. The complexity rule is off unless configured."},
		{"cognitive", 15, "sonarjs cognitive-complexity",
			"if, loops, switch, catch, ?: add 1 plus the nesting level. else if and else add 1. A run of &&, || or ?? adds 1 per change of operator. Labeled break/continue add 1. Nested functions add nesting and count toward the outer function.",
			"sonarjs's default of 15. The rule is part of eslint-plugin-sonarjs, not eslint core."},
		{"length", 50, "eslint max-lines-per-function",
			"Every line from the start of the function to its end, inclusive: signature and closing brace count, and so do blank lines and comments.",
			"eslint's default of 50. The rule is off unless configured."},
		{"nesting", 4, "eslint max-depth",
			"Deepest nesting of if (not else if), switch, try, loops and with. Nested functions are counted on their own.",
			"eslint's default of 4. The rule is off unless configured."},
		{"params", 3, "eslint max-params",
			"The number of parameters, rest parameters included.",
			"eslint's default of 3. The rule is off unless configured."},
	}
)

type langIDs struct {
	fName, fReceiver, fType, fValue, fBody, fOperator uint16
	fGuard, fAlternative, fFunction, fLeft, fRight    uint16
	fLabel, fConsequence, fParameters, fParameter     uint16
	fPattern, fKey                                    uint16

	variableDeclarator, exportStmt uint16
	pair, assignExpr               uint16
	funcDecl, methodDecl, funcDef  uint16
	genFuncDecl, methodDef         uint16
	identifier, comment, parenExpr uint16
	binaryExpr, booleanOp          uint16
	ifStmt, forStmt, forInStmt     uint16
	whileStmt, doStmt, elseClause  uint16
	breakStmt, continueStmt        uint16
	callExpr                       uint16

	exprCase, typeCase, commCase, defaultCase uint16
	exprSwitch, typeSwitch, selectStmt        uint16
	funcLit, gotoStmt, stmtList, block        uint16
	shortVarDecl, assignStmt                  uint16
	goStmt, deferStmt, exprList               uint16

	elifClause, exceptClause, exceptGroupClause, finallyClause uint16
	tryStmt, matchStmt, caseClause, casePattern                uint16
	condExpr, lambda, classDef, exprStmt, stringLit            uint16
	typedParam, defaultParam, typedDefaultParam                uint16

	catchClause, ternaryExpr, switchCase, switchStmt uint16
	optChain, assignPat, objAssignPat                uint16
	reqParam, optParam, augAssignExpr                uint16
	withStmt, thisNode                               uint16
	jsFnVal                                          []bool
	jsFunc                                           []bool

	logicKind uint16
	logicOps  []string
}

func kindID(l *sitter.Language, name string) uint16 {
	return l.IdForNodeKind(name, true)
}

func kindMask(l *sitter.Language, names ...string) []bool {
	m := make([]bool, l.NodeKindCount()+1)
	for _, name := range names {
		if id := kindID(l, name); id != 0 && int(id) < len(m) {
			m[id] = true
		}
	}
	return m
}

func (ids *langIDs) isJSFnVal(id uint16) bool {
	return int(id) < len(ids.jsFnVal) && ids.jsFnVal[id]
}

func (ids *langIDs) isJSFunc(id uint16) bool {
	return int(id) < len(ids.jsFunc) && ids.jsFunc[id]
}

func newGoIDs(l *sitter.Language) langIDs {
	return langIDs{
		fName:        l.FieldIdForName("name"),
		fReceiver:    l.FieldIdForName("receiver"),
		fType:        l.FieldIdForName("type"),
		fBody:        l.FieldIdForName("body"),
		fOperator:    l.FieldIdForName("operator"),
		fAlternative: l.FieldIdForName("alternative"),
		fFunction:    l.FieldIdForName("function"),
		fLeft:        l.FieldIdForName("left"),
		fRight:       l.FieldIdForName("right"),
		fConsequence: l.FieldIdForName("consequence"),
		fParameters:  l.FieldIdForName("parameters"),

		funcDecl:     kindID(l, "function_declaration"),
		methodDecl:   kindID(l, "method_declaration"),
		identifier:   kindID(l, "identifier"),
		comment:      kindID(l, "comment"),
		parenExpr:    kindID(l, "parenthesized_expression"),
		binaryExpr:   kindID(l, "binary_expression"),
		ifStmt:       kindID(l, "if_statement"),
		forStmt:      kindID(l, "for_statement"),
		breakStmt:    kindID(l, "break_statement"),
		continueStmt: kindID(l, "continue_statement"),
		callExpr:     kindID(l, "call_expression"),

		exprCase:     kindID(l, "expression_case"),
		typeCase:     kindID(l, "type_case"),
		commCase:     kindID(l, "communication_case"),
		defaultCase:  kindID(l, "default_case"),
		exprSwitch:   kindID(l, "expression_switch_statement"),
		typeSwitch:   kindID(l, "type_switch_statement"),
		selectStmt:   kindID(l, "select_statement"),
		funcLit:      kindID(l, "func_literal"),
		gotoStmt:     kindID(l, "goto_statement"),
		stmtList:     kindID(l, "statement_list"),
		block:        kindID(l, "block"),
		shortVarDecl: kindID(l, "short_var_declaration"),
		assignStmt:   kindID(l, "assignment_statement"),
		goStmt:       kindID(l, "go_statement"),
		deferStmt:    kindID(l, "defer_statement"),
		exprList:     kindID(l, "expression_list"),

		logicKind: kindID(l, "binary_expression"),
		logicOps:  []string{"&&", "||"},
	}
}

func newPyIDs(l *sitter.Language) langIDs {
	return langIDs{
		fName:       l.FieldIdForName("name"),
		fBody:       l.FieldIdForName("body"),
		fOperator:   l.FieldIdForName("operator"),
		fGuard:      l.FieldIdForName("guard"),
		fLeft:       l.FieldIdForName("left"),
		fRight:      l.FieldIdForName("right"),
		fParameters: l.FieldIdForName("parameters"),

		funcDef:    kindID(l, "function_definition"),
		identifier: kindID(l, "identifier"),
		comment:    kindID(l, "comment"),
		parenExpr:  kindID(l, "parenthesized_expression"),
		booleanOp:  kindID(l, "boolean_operator"),
		ifStmt:     kindID(l, "if_statement"),
		forStmt:    kindID(l, "for_statement"),
		whileStmt:  kindID(l, "while_statement"),
		elseClause: kindID(l, "else_clause"),
		block:      kindID(l, "block"),

		elifClause:        kindID(l, "elif_clause"),
		exceptClause:      kindID(l, "except_clause"),
		exceptGroupClause: kindID(l, "except_group_clause"),
		finallyClause:     kindID(l, "finally_clause"),
		tryStmt:           kindID(l, "try_statement"),
		matchStmt:         kindID(l, "match_statement"),
		caseClause:        kindID(l, "case_clause"),
		casePattern:       kindID(l, "case_pattern"),
		condExpr:          kindID(l, "conditional_expression"),
		lambda:            kindID(l, "lambda"),
		classDef:          kindID(l, "class_definition"),
		exprStmt:          kindID(l, "expression_statement"),
		stringLit:         kindID(l, "string"),
		typedParam:        kindID(l, "typed_parameter"),
		defaultParam:      kindID(l, "default_parameter"),
		typedDefaultParam: kindID(l, "typed_default_parameter"),

		logicKind: kindID(l, "boolean_operator"),
		logicOps:  []string{"and", "or"},
	}
}

func newJSIDs(l *sitter.Language) langIDs {
	return langIDs{
		fName:       l.FieldIdForName("name"),
		fValue:      l.FieldIdForName("value"),
		fBody:       l.FieldIdForName("body"),
		fOperator:   l.FieldIdForName("operator"),
		fLeft:       l.FieldIdForName("left"),
		fRight:      l.FieldIdForName("right"),
		fLabel:      l.FieldIdForName("label"),
		fParameters: l.FieldIdForName("parameters"),
		fParameter:  l.FieldIdForName("parameter"),
		fPattern:    l.FieldIdForName("pattern"),
		fKey:        l.FieldIdForName("key"),

		variableDeclarator: kindID(l, "variable_declarator"),
		exportStmt:         kindID(l, "export_statement"),
		pair:               kindID(l, "pair"),
		assignExpr:         kindID(l, "assignment_expression"),
		funcDecl:           kindID(l, "function_declaration"),
		genFuncDecl:        kindID(l, "generator_function_declaration"),
		methodDef:          kindID(l, "method_definition"),
		comment:            kindID(l, "comment"),
		parenExpr:          kindID(l, "parenthesized_expression"),
		binaryExpr:         kindID(l, "binary_expression"),
		ifStmt:             kindID(l, "if_statement"),
		forStmt:            kindID(l, "for_statement"),
		forInStmt:          kindID(l, "for_in_statement"),
		whileStmt:          kindID(l, "while_statement"),
		doStmt:             kindID(l, "do_statement"),
		elseClause:         kindID(l, "else_clause"),
		breakStmt:          kindID(l, "break_statement"),
		continueStmt:       kindID(l, "continue_statement"),
		tryStmt:            kindID(l, "try_statement"),

		catchClause:   kindID(l, "catch_clause"),
		ternaryExpr:   kindID(l, "ternary_expression"),
		switchCase:    kindID(l, "switch_case"),
		switchStmt:    kindID(l, "switch_statement"),
		optChain:      kindID(l, "optional_chain"),
		assignPat:     kindID(l, "assignment_pattern"),
		objAssignPat:  kindID(l, "object_assignment_pattern"),
		reqParam:      kindID(l, "required_parameter"),
		optParam:      kindID(l, "optional_parameter"),
		augAssignExpr: kindID(l, "augmented_assignment_expression"),
		withStmt:      kindID(l, "with_statement"),
		thisNode:      kindID(l, "this"),
		jsFnVal:       kindMask(l, "arrow_function", "function_expression", "function", "generator_function"),
		jsFunc: kindMask(l,
			"function_declaration", "function_expression", "function", "arrow_function",
			"generator_function", "generator_function_declaration", "method_definition",
		),

		logicKind: kindID(l, "binary_expression"),
		logicOps:  []string{"&&", "||", "??"},
	}
}

// forEachChild calls f for every direct child of n via a TreeCursor, avoiding
// slice allocations and repeated index lookups. f returns false to stop early.
func forEachChild(n *sitter.Node, f func(child *sitter.Node, field uint16) bool) {
	if n == nil {
		return
	}
	cur := n.Walk()
	defer cur.Close()
	if !cur.GotoFirstChild() {
		return
	}
	for {
		if !f(cur.Node(), cur.FieldId()) {
			return
		}
		if !cur.GotoNextSibling() {
			return
		}
	}
}

func nodeBytes(n *sitter.Node, src []byte) []byte {
	s, e := n.ByteRange()
	return src[s:e]
}

func opBytes(n *sitter.Node, fOperator uint16, src []byte) []byte {
	if o := n.ChildByFieldId(fOperator); o != nil {
		return nodeBytes(o, src)
	}
	return nil
}

func (ids *langIDs) logicOp(n *sitter.Node, src []byte) string {
	if n.KindId() != ids.logicKind {
		return ""
	}
	b := opBytes(n, ids.fOperator, src)
	for _, want := range ids.logicOps {
		if len(b) == len(want) && string(b) == want {
			return want
		}
	}
	return ""
}

func unparen(n *sitter.Node, parenKind uint16) *sitter.Node {
	for n != nil && n.KindId() == parenKind && n.NamedChildCount() == 1 {
		n = n.NamedChild(0)
	}
	return n
}

func logicChanges(ids *langIDs, n *sitter.Node, src []byte) int {
	c := 0
	prev := ""
	var flatten func(n *sitter.Node)
	flatten = func(n *sitter.Node) {
		n = unparen(n, ids.parenExpr)
		if n == nil {
			return
		}
		o := ids.logicOp(n, src)
		if o == "" {
			return
		}
		flatten(n.ChildByFieldId(ids.fLeft))
		if o != prev {
			c++
			prev = o
		}
		flatten(n.ChildByFieldId(ids.fRight))
	}
	flatten(n)
	return c
}

func rows(n *sitter.Node) int { return int(n.EndPosition().Row) - int(n.StartPosition().Row) }

type goStmtMode uint8

const (
	goStmtOff goStmtMode = iota
	goStmtList
	goStmtFuncLit
	goStmtOnlyBody
	goStmtOnlyConseq
	goStmtOnlyUnnamed
	goStmtOnlyRight
	goStmtCallFirst
	goStmtOnlyFunc
)

func measureGo(ids *langIDs, fn *sitter.Node, src []byte) []int {
	cyclo, cog, lines, stmts, maxNest := 1, 0, rows(fn)-1, 0, 0
	var recName []byte
	recursed := false
	if name := fn.ChildByFieldId(ids.fName); name != nil {
		recName = nodeBytes(name, src)
	}
	cur := fn.Walk()
	defer cur.Close()
	var walk func(parentKind uint16, cogNest, nestD int, inLogic bool, mode goStmtMode)
	walk = func(parentKind uint16, cogNest, nestD int, inLogic bool, mode goStmtMode) {
		if !cur.GotoFirstChild() {
			return
		}
		namedSeen := false
		for {
			n := cur.Node()
			k := n.KindId()
			field := cur.FieldId()
			childCog, childNest, childLogic := cogNest, nestD, false

			if k == ids.comment {
				lines--
			}

			if parentKind == ids.ifStmt && field == ids.fAlternative {
				cog++
				if k == ids.ifStmt {
					cyclo++
				}
			} else {
				switch k {
				case ids.ifStmt:
					cyclo++
					cog += 1 + cogNest
					childCog++
					childNest++
					maxNest = max(maxNest, childNest)
				case ids.forStmt:
					cyclo++
					cog += 1 + cogNest
					childCog++
					childNest++
					maxNest = max(maxNest, childNest)
				case ids.exprSwitch, ids.typeSwitch, ids.selectStmt:
					cog += 1 + cogNest
					childCog++
					childNest++
					maxNest = max(maxNest, childNest)
				case ids.exprCase, ids.typeCase, ids.commCase:
					cyclo++
				case ids.funcLit:
					childCog++
					childNest = 0
				case ids.gotoStmt:
					cog++
				case ids.breakStmt, ids.continueStmt:
					if n.NamedChildCount() > 0 {
						cog++
					}
				case ids.callExpr:
					if len(recName) > 0 && !recursed {
						if f := n.ChildByFieldId(ids.fFunction); f != nil && f.KindId() == ids.identifier && bytes.Equal(nodeBytes(f, src), recName) {
							recursed = true
							cog++
						}
					}
				case ids.binaryExpr:
					if o := opBytes(n, ids.fOperator, src); string(o) == "&&" || string(o) == "||" {
						cyclo++
						if !inLogic {
							cog += logicChanges(ids, n, src)
						}
						childLogic = true
					}
				case ids.parenExpr:
					childLogic = inLogic
				}
			}

			m := mode
			switch mode {
			case goStmtOnlyBody:
				if field == ids.fBody {
					m = goStmtList
				} else {
					m = goStmtOff
				}
			case goStmtOnlyConseq:
				if field == ids.fConsequence {
					m = goStmtList
				} else {
					m = goStmtOff
				}
			case goStmtOnlyUnnamed:
				if field == 0 {
					m = goStmtList
				} else {
					m = goStmtOff
				}
			case goStmtOnlyRight:
				if field == ids.fRight {
					m = goStmtFuncLit
				} else {
					m = goStmtOff
				}
			case goStmtOnlyFunc:
				if field == ids.fFunction {
					m = goStmtFuncLit
				} else {
					m = goStmtOff
				}
			}

			childMode := goStmtOff
			switch m {
			case goStmtList:
				if k != ids.comment && n.IsNamed() {
					switch k {
					case ids.stmtList, ids.block:
						childMode = goStmtList
					case ids.ifStmt:
						stmts++
						childMode = goStmtOnlyConseq
					case ids.forStmt:
						stmts++
						childMode = goStmtOnlyBody
					case ids.exprSwitch, ids.typeSwitch, ids.selectStmt:
						stmts++
						childMode = goStmtList
					case ids.exprCase, ids.typeCase, ids.commCase, ids.defaultCase:
						stmts++
						childMode = goStmtOnlyUnnamed
					case ids.shortVarDecl, ids.assignStmt:
						stmts++
						childMode = goStmtOnlyRight
					case ids.goStmt, ids.deferStmt:
						stmts++
						childMode = goStmtCallFirst
					default:
						stmts++
					}
				}
			case goStmtFuncLit:
				if k == ids.funcLit {
					childMode = goStmtOnlyBody
				} else if k == ids.exprList {
					childMode = goStmtFuncLit
				}
			case goStmtCallFirst:
				if !namedSeen && n.IsNamed() {
					namedSeen = true
					childMode = goStmtOnlyFunc
				}
			}

			walk(k, childCog, childNest, childLogic, childMode)
			if !cur.GotoNextSibling() {
				break
			}
		}
		cur.GotoParent()
	}
	walk(ids.funcDecl, 0, 0, false, goStmtOnlyBody)
	return []int{cyclo, cog, max(lines, 0), stmts, maxNest, goParams(ids, fn)}
}

func isCaptureIdent(s []byte) bool {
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

// irrefutable reports a `case _:` or `case name:` without a guard.
func irrefutable(ids *langIDs, c *sitter.Node, src []byte) bool {
	if c.ChildByFieldId(ids.fGuard) != nil {
		return false
	}
	res := false
	forEachChild(c, func(k *sitter.Node, _ uint16) bool {
		if k.KindId() == ids.casePattern {
			t := nodeBytes(k, src)
			res = isCaptureIdent(t) && string(t) != "None" && string(t) != "True" && string(t) != "False"
			return false
		}
		return true
	})
	return res
}

func pyMatchDelta(ids *langIDs, match *sitter.Node, src []byte) int {
	var lastCase *sitter.Node
	count := 0
	cur := match.Walk()
	defer cur.Close()
	var walk func()
	walk = func() {
		if !cur.GotoFirstChild() {
			return
		}
		for {
			m := cur.Node()
			k := m.KindId()
			if k == ids.caseClause {
				lastCase = m
				count++
			}
			if k == ids.block {
				walk()
			}
			if !cur.GotoNextSibling() {
				break
			}
		}
		cur.GotoParent()
	}
	walk()
	if lastCase != nil && irrefutable(ids, lastCase, src) {
		count--
	}
	return count
}

func isDocstring(ids *langIDs, st *sitter.Node) bool {
	return st.KindId() == ids.exprStmt && st.NamedChildCount() == 1 && st.NamedChild(0).KindId() == ids.stringLit
}

func measurePy(ids *langIDs, fn *sitter.Node, src []byte) []int {
	cyclo, cog, stmts, maxNest := 1, 0, 1, 0
	cur := fn.Walk()
	defer cur.Close()
	var walk func(parentKind uint16, cogNest, nestD int, inLogic, countStmt bool)
	walk = func(parentKind uint16, cogNest, nestD int, inLogic, countStmt bool) {
		if !cur.GotoFirstChild() {
			return
		}
		first := true
		for {
			n := cur.Node()
			k := n.KindId()
			childCog, childNest, childLogic, childStmt := cogNest, nestD, false, countStmt

			if countStmt {
				if parentKind == ids.block && k != ids.comment && k != ids.tryStmt && n.IsNamed() && !(first && isDocstring(ids, n)) {
					stmts++
				}
				switch k {
				case ids.elifClause, ids.exceptClause, ids.exceptGroupClause, ids.finallyClause:
					stmts++
				case ids.elseClause:
					if parentKind != ids.forStmt && parentKind != ids.whileStmt {
						stmts++
					}
				case ids.funcDef, ids.classDef:
					childStmt = false
				}
			}

			switch k {
			case ids.ifStmt:
				cyclo++
				cog += 1 + cogNest
				childCog++
				if nestD >= 0 {
					childNest++
					maxNest = max(maxNest, childNest)
				}
			case ids.elifClause:
				cyclo++
				if parentKind == ids.ifStmt {
					cog++
				}
			case ids.elseClause:
				if parentKind == ids.tryStmt {
					cyclo++
				}
				if parentKind == ids.ifStmt {
					cog++
				}
			case ids.forStmt, ids.whileStmt:
				cyclo++
				cog += 1 + cogNest
				childCog++
				if nestD >= 0 {
					childNest++
					maxNest = max(maxNest, childNest)
				}
			case ids.tryStmt:
				if nestD >= 0 {
					childNest++
					maxNest = max(maxNest, childNest)
				}
			case ids.exceptClause, ids.exceptGroupClause:
				cyclo++
				cog += 1 + cogNest
				childCog++
			case ids.finallyClause:
				cyclo++
			case ids.matchStmt:
				cyclo += pyMatchDelta(ids, n, src)
				cog += 1 + cogNest
				childCog++
			case ids.condExpr:
				cog += 1 + cogNest
				childCog++
			case ids.funcDef:
				cyclo++
				childCog++
				childNest = -1
			case ids.lambda:
				childCog++
			case ids.booleanOp:
				if o := opBytes(n, ids.fOperator, src); string(o) == "and" || string(o) == "or" {
					if !inLogic {
						cog += logicChanges(ids, n, src)
					}
					childLogic = true
				}
			case ids.parenExpr:
				childLogic = inLogic
			}

			walk(k, childCog, childNest, childLogic, childStmt)
			first = false
			if !cur.GotoNextSibling() {
				break
			}
		}
		cur.GotoParent()
	}
	walk(ids.funcDef, 0, 0, false, true)
	return []int{cyclo, cog, stmts, maxNest, pyParams(ids, fn, src)}
}

func measureJS(ids *langIDs, fn *sitter.Node, src []byte) []int {
	cyclo, cog, lines, maxNest := 1, 0, rows(fn)+1, 0
	cur := fn.Walk()
	defer cur.Close()
	var walk func(parentKind uint16, cogNest, nestD int, inLogic, inNestedFn bool)
	walk = func(parentKind uint16, cogNest, nestD int, inLogic, inNestedFn bool) {
		if !cur.GotoFirstChild() {
			return
		}
		for {
			n := cur.Node()
			k := n.KindId()
			childCog, childNest, childLogic, childNestedFn := cogNest, nestD, false, inNestedFn
			isNestedFunc := ids.isJSFunc(k)

			if isNestedFunc {
				childNestedFn = true
				childCog++
			} else if !inNestedFn {
				switch k {
				case ids.ifStmt, ids.forStmt, ids.forInStmt, ids.whileStmt, ids.doStmt,
					ids.catchClause, ids.ternaryExpr, ids.switchCase, ids.optChain,
					ids.assignPat, ids.objAssignPat:
					cyclo++
				case ids.reqParam, ids.optParam:
					if n.ChildByFieldId(ids.fValue) != nil {
						cyclo++
					}
				case ids.augAssignExpr:
					if o := opBytes(n, ids.fOperator, src); string(o) == "&&=" || string(o) == "||=" || string(o) == "??=" {
						cyclo++
					}
				}
				if parentKind != ids.elseClause {
					switch k {
					case ids.ifStmt, ids.switchStmt, ids.tryStmt, ids.whileStmt, ids.doStmt, ids.forStmt, ids.forInStmt, ids.withStmt:
						childNest++
						maxNest = max(maxNest, childNest)
					}
				}
			}

			switch k {
			case ids.elseClause:
				if n.NamedChildCount() == 1 && n.NamedChild(0).KindId() != ids.ifStmt {
					cog++
				}
			case ids.ifStmt:
				if parentKind == ids.elseClause {
					cog++
				} else {
					cog += 1 + cogNest
					childCog++
				}
			case ids.forStmt, ids.forInStmt, ids.whileStmt, ids.doStmt, ids.switchStmt, ids.catchClause, ids.ternaryExpr:
				cog += 1 + cogNest
				childCog++
			case ids.breakStmt, ids.continueStmt:
				if n.ChildByFieldId(ids.fLabel) != nil {
					cog++
				}
			case ids.binaryExpr:
				if o := opBytes(n, ids.fOperator, src); string(o) == "&&" || string(o) == "||" || string(o) == "??" {
					if !inNestedFn {
						cyclo++
					}
					if !inLogic {
						cog += logicChanges(ids, n, src)
					}
					childLogic = true
				}
			case ids.parenExpr:
				childLogic = inLogic
			}

			walk(k, childCog, childNest, childLogic, childNestedFn)
			if !cur.GotoNextSibling() {
				break
			}
		}
		cur.GotoParent()
	}
	walk(ids.funcDecl, 0, 0, false, false)
	return []int{cyclo, cog, lines, maxNest, jsParams(ids, fn, src)}
}

// --- parameters -------------------------------------------------------------

// goParams follows revive's argument-limit: names, not declarations.
func goParams(ids *langIDs, fn *sitter.Node) int {
	ps := fn.ChildByFieldId(ids.fParameters)
	if ps == nil {
		return 0
	}
	c := 0
	forEachChild(ps, func(d *sitter.Node, _ uint16) bool {
		forEachChild(d, func(k *sitter.Node, _ uint16) bool {
			if k.KindId() == ids.identifier {
				c++
			}
			return true
		})
		return true
	})
	return c
}

func isIgnoredArg(s []byte) bool {
	return bytes.HasPrefix(s, []byte("_")) || bytes.HasPrefix(s, []byte("ignored_")) || bytes.HasPrefix(s, []byte("unused_"))
}

// pyParams follows pylint's max-args.
func pyParams(ids *langIDs, fn *sitter.Node, src []byte) int {
	ps := fn.ChildByFieldId(ids.fParameters)
	if ps == nil {
		return 0
	}
	c := 0
	firstParam := true
	forEachChild(ps, func(p *sitter.Node, _ uint16) bool {
		var name *sitter.Node
		switch p.KindId() {
		case ids.identifier:
			name = p
		case ids.typedParam:
			if p.NamedChildCount() > 0 && p.NamedChild(0).KindId() == ids.identifier {
				name = p.NamedChild(0)
			}
		case ids.defaultParam, ids.typedDefaultParam:
			name = p.ChildByFieldId(ids.fName)
		}
		if name == nil {
			return true
		}
		isFirst := firstParam
		firstParam = false
		t := nodeBytes(name, src)
		if isIgnoredArg(t) || isFirst && (string(t) == "self" || string(t) == "cls") {
			return true
		}
		c++
		return true
	})
	return c
}

// jsParams follows eslint's max-params, which counts a TS `this: void` out.
func jsParams(ids *langIDs, fn *sitter.Node, src []byte) int {
	if p := fn.ChildByFieldId(ids.fParameter); p != nil {
		return 1
	}
	ps := fn.ChildByFieldId(ids.fParameters)
	if ps == nil {
		return 0
	}
	c := 0
	forEachChild(ps, func(p *sitter.Node, _ uint16) bool {
		if !p.IsNamed() || p.KindId() == ids.comment {
			return true
		}
		if pat := p.ChildByFieldId(ids.fPattern); pat != nil && pat.KindId() == ids.thisNode && bytes.Contains(nodeBytes(p, src), []byte("void")) {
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
func funcNode(ids *langIDs, n *sitter.Node, kid uint16) *sitter.Node {
	switch kid {
	case ids.funcDecl, ids.methodDecl, ids.funcDef, ids.genFuncDecl, ids.methodDef:
		if kid != 0 {
			return n
		}
	case ids.variableDeclarator, ids.pair, ids.exportStmt:
		if kid != 0 {
			return n.ChildByFieldId(ids.fValue)
		}
	case ids.assignExpr:
		if kid != 0 {
			return n.ChildByFieldId(ids.fRight)
		}
	}
	return nil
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
// on each side; none when a side has several symbols of its name.
func changeSignals(file, kind string, base, head *symbol) []Signal {
	g := grammars[path.Ext(file)]
	if g == nil || head == nil || kind == "deleted" || base == nil && kind != "added" {
		return nil
	}
	var before []int
	if base != nil && kind != "added" {
		before = base.measures
	}
	return signals(g, before, head.measures)
}
