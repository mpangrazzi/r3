package analysis

import (
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bluekeyes/go-gitdiff/gitdiff"

	sitter "github.com/tree-sitter/go-tree-sitter"
	tsgo "github.com/tree-sitter/tree-sitter-go/bindings/go"
	tsjs "github.com/tree-sitter/tree-sitter-javascript/bindings/go"
	tspy "github.com/tree-sitter/tree-sitter-python/bindings/go"
	tsts "github.com/tree-sitter/tree-sitter-typescript/bindings/go"
)

// namer names a symbol node; "" means the node is not a symbol after all.
type namer func(g *grammar, n *sitter.Node, src []byte) string

// grammar is everything symbol extraction knows about one language.
type grammar struct {
	lang      *sitter.Language
	symbolsID []namer
	// doc lists the prefixes of lines (comments, decorators) that belong to
	// the symbol directly below them.
	doc [][]byte
	// exported says whether a symbol is public API in this language. name is
	// qualified by its parents; nested says it has any.
	exported func(name string, nested, inExport bool) bool
	// metrics is the registry for the language's functions.
	metrics []Metric
	ids     langIDs
	measure func(ids *langIDs, fn *sitter.Node, src []byte) []int
}

func newGrammar(lang *sitter.Language, symbols map[string]namer, doc [][]byte, exported func(string, bool, bool) bool, metrics []Metric, initIDs func(*sitter.Language) langIDs, measure func(*langIDs, *sitter.Node, []byte) []int) *grammar {
	symbolsID := make([]namer, lang.NodeKindCount()+1)
	for kind, fn := range symbols {
		if id := lang.IdForNodeKind(kind, true); id != 0 && int(id) < len(symbolsID) {
			symbolsID[id] = fn
		}
	}
	return &grammar{
		lang:      lang,
		symbolsID: symbolsID,
		doc:       doc,
		exported:  exported,
		metrics:   metrics,
		ids:       initIDs(lang),
		measure:   measure,
	}
}

var (
	jsSymbols = map[string]namer{
		"function_declaration":           byName,
		"generator_function_declaration": byName,
		"class_declaration":              byName,
		"method_definition":              byName,
		"variable_declarator":            jsFunctionValue,
		"pair":                           jsPair,
		"export_statement":               jsDefault,
		"assignment_expression":          jsExports,
	}
	tsSymbols = merge(jsSymbols, map[string]namer{
		"abstract_class_declaration": byName,
		"interface_declaration":      byName,
		"type_alias_declaration":     byName,
		"enum_declaration":           byName,
	})
	jsDoc = [][]byte{[]byte("//"), []byte("/*"), []byte("*"), []byte("@")}

	golang     = newGrammar(sitter.NewLanguage(tsgo.Language()), map[string]namer{"function_declaration": byName, "method_declaration": goMethod, "type_spec": byName}, [][]byte{[]byte("//")}, goExported, goMetrics, newGoIDs, measureGo)
	python     = newGrammar(sitter.NewLanguage(tspy.Language()), map[string]namer{"function_definition": pyFunction, "class_definition": byName}, [][]byte{[]byte("#"), []byte("@")}, pyExported, pyMetrics, newPyIDs, measurePy)
	javascript = newGrammar(sitter.NewLanguage(tsjs.Language()), jsSymbols, jsDoc, jsExported, jsMetrics, newJSIDs, measureJS)
	typescript = newGrammar(sitter.NewLanguage(tsts.LanguageTypescript()), tsSymbols, jsDoc, jsExported, jsMetrics, newJSIDs, measureJS)
	tsx        = newGrammar(sitter.NewLanguage(tsts.LanguageTSX()), tsSymbols, jsDoc, jsExported, jsMetrics, newJSIDs, measureJS)

	// grammars is keyed by file extension.
	grammars = map[string]*grammar{
		".go": golang,
		".py": python,
		".js": javascript, ".jsx": javascript, ".mjs": javascript, ".cjs": javascript,
		".ts": typescript, ".mts": typescript, ".cts": typescript,
		".tsx": tsx,
	}
)

func merge(a, b map[string]namer) map[string]namer {
	out := make(map[string]namer, len(a)+len(b))
	maps.Copy(out, a)
	maps.Copy(out, b)
	return out
}

func byName(g *grammar, n *sitter.Node, src []byte) string {
	if name := n.ChildByFieldId(g.ids.fName); name != nil {
		return name.Utf8Text(src)
	}
	return ""
}

// goMethod names a method after its receiver type, as Go does: (*T).M or T.M.
func goMethod(g *grammar, n *sitter.Node, src []byte) string {
	name := byName(g, n, src)
	recv := n.ChildByFieldId(g.ids.fReceiver)
	if recv == nil || recv.NamedChildCount() == 0 {
		return name
	}
	t := recv.NamedChild(0).ChildByFieldId(g.ids.fType)
	if t == nil {
		return name
	}
	if typ := t.Utf8Text(src); strings.HasPrefix(typ, "*") {
		return "(" + typ + ")." + name
	} else if typ != "" {
		return typ + "." + name
	}
	return name
}

// jsFunctionValue names `const f = () => …` and `const f = function …`.
func jsFunctionValue(g *grammar, n *sitter.Node, src []byte) string {
	if v := n.ChildByFieldId(g.ids.fValue); v != nil && g.ids.isJSFnVal(v.KindId()) {
		return byName(g, n, src)
	}
	return ""
}

// jsPair names the function an object holds under a key: `pay: () => …`.
func jsPair(g *grammar, n *sitter.Node, src []byte) string {
	k, v := n.ChildByFieldId(g.ids.fKey), n.ChildByFieldId(g.ids.fValue)
	if k == nil || v == nil || !g.ids.isJSFnVal(v.KindId()) {
		return ""
	}
	return strings.Trim(k.Utf8Text(src), "'\"")
}

// jsDefault names `export default () => …` and its function form without a name.
func jsDefault(g *grammar, n *sitter.Node, src []byte) string {
	if v := n.ChildByFieldId(g.ids.fValue); v != nil && g.ids.isJSFnVal(v.KindId()) {
		return "default"
	}
	return ""
}

// jsExports names `exports.pay = function …`, with or without `module.`, and
// `module.exports = …`.
func jsExports(g *grammar, n *sitter.Node, src []byte) string {
	l, r := n.ChildByFieldId(g.ids.fLeft), n.ChildByFieldId(g.ids.fRight)
	if l == nil || r == nil || !g.ids.isJSFnVal(r.KindId()) {
		return ""
	}
	left := l.Utf8Text(src)
	if left == "module.exports" {
		return left
	}
	name, ok := strings.CutPrefix(strings.TrimPrefix(left, "module."), "exports.")
	if !ok {
		return ""
	}
	return name
}

// pyFunction names a function after its decorator when that is made from an
// earlier function of the same name, so that a property's setter is not taken
// for its getter: `@x.setter` above `def x` is x.setter.
func pyFunction(g *grammar, n *sitter.Node, src []byte) string {
	name := byName(g, n, src)
	above := src[:min(int(n.StartByte()), len(src))]
	above = above[:bytes.LastIndexByte(above, '\n')+1]
	for len(above) > 0 {
		above = above[:len(above)-1]
		i := bytes.LastIndexByte(above, '\n') + 1
		line := string(bytes.TrimSpace(above[i:]))
		if how, ok := strings.CutPrefix(line, "@"+name+"."); ok && isIdent(how) {
			return name + "." + how
		}
		if !strings.HasPrefix(line, "@") && !strings.HasPrefix(line, "#") {
			break
		}
		above = above[:i]
	}
	return name
}

func isIdent(s string) bool {
	return s != "" && strings.IndexFunc(s, func(r rune) bool { return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) }) < 0
}

func goExported(name string, _, _ bool) bool {
	name = name[strings.LastIndex(name, ".")+1:]
	r, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(r)
}

func pyExported(name string, nested, _ bool) bool {
	return !nested && !strings.HasPrefix(name, "_")
}

// jsExported: the symbol, or a class around it, sits in an export statement.
func jsExported(_ string, _, inExport bool) bool { return inExport }

// symbol is a named range of 1-based lines.
type symbol struct {
	name       string
	start, end int
	exported   bool
	// decl..sigEnd are the lines of its signature: up to where the body starts,
	// or all of it for a symbol without a body (a type).
	decl, sigEnd int
	// measures holds one metric count per grammar.metrics entry, computed while the tree is open.
	measures []int
}

// symbols holds a file's symbols in pre-order (so the last one containing a
// line is the innermost) along with an O(1) name index.
type symbols struct {
	list   []symbol
	byName map[string]int // index into list of first occurrence; -1 if name repeats
}

func buildSymbols(list []symbol) symbols {
	if len(list) == 0 {
		return symbols{}
	}
	byName := make(map[string]int, len(list))
	for i := range list {
		name := list[i].name
		if _, exists := byName[name]; exists {
			byName[name] = -1
		} else {
			byName[name] = i
		}
	}
	return symbols{list: list, byName: byName}
}

// at names the innermost symbol enclosing line, or "".
func (ss symbols) at(line int) string {
	name := ""
	for i := range ss.list {
		s := &ss.list[i]
		if s.start <= line && line <= s.end {
			name = s.name
		}
	}
	return name
}

// sigLine reports whether line is in the signature of an exported symbol name.
func (ss symbols) sigLine(name string, line int) bool {
	idx, ok := ss.byName[name]
	if !ok {
		return false
	}
	if idx >= 0 {
		s := &ss.list[idx]
		return s.exported && s.decl <= line && line <= s.sigEnd
	}
	for i := range ss.list {
		s := &ss.list[i]
		if s.name == name && s.exported && s.decl <= line && line <= s.sigEnd {
			return true
		}
	}
	return false
}

func (ss symbols) has(name string) bool {
	_, ok := ss.byName[name]
	return ok
}

// find is the symbol called name, or nil when there is none or several: the
// lines and the metrics of the wrong one would be false.
func (ss symbols) find(name string) *symbol {
	if idx, ok := ss.byName[name]; ok && idx >= 0 {
		return &ss.list[idx]
	}
	return nil
}

type lineSpan struct{ start, end int }

func overlapsAny(start, end int, spans []lineSpan) bool {
	for _, sp := range spans {
		if start <= sp.end && sp.start <= end {
			return true
		}
	}
	return false
}

// parseSymbols lists the symbols of src, the content of file. Nested
// symbols are qualified by their parents: Class.method. Only functions
// overlapping touched or named in extraNames have their metrics measured.
func parseSymbols(pp **sitter.Parser, file string, src []byte, touched []lineSpan, extraNames map[string]bool) symbols {
	g := grammars[path.Ext(file)]
	if g == nil || src == nil {
		return symbols{}
	}
	if *pp == nil {
		*pp = sitter.NewParser()
	}
	p := *pp
	if p.SetLanguage(g.lang) != nil {
		return symbols{}
	}
	tree := p.Parse(src, nil)
	if tree == nil {
		return symbols{}
	}
	defer tree.Close()

	var out []symbol
	var funcs []*sitter.Node
	cur := tree.Walk()
	defer cur.Close()
	var walk func(parent string, inExport, inFunc bool)
	walk = func(parent string, inExport, inFunc bool) {
		n := cur.Node()
		kid := n.KindId()
		if g.ids.exportStmt != 0 && kid == g.ids.exportStmt {
			inExport = true
		}
		if int(kid) < len(g.symbolsID) {
			// A function in an object is a symbol of the file, not of the function
			// that builds the object: that one, or a test, would fall into pieces.
			if name := g.symbolsID[kid]; name != nil && !(inFunc && kid == g.ids.pair) {
				if s := name(g, n, src); s != "" {
					if parent != "" {
						s = parent + "." + s
					}
					sym := symbol{name: s, start: int(n.StartPosition().Row) + 1, end: int(n.EndPosition().Row) + 1}
					sym.decl, sym.sigEnd = sym.start, sym.end
					mf := funcNode(&g.ids, n, kid)
					fn := cmp.Or(mf, n)
					if b := fn.ChildByFieldId(g.ids.fBody); b != nil {
						sym.sigEnd = int(b.StartPosition().Row) + 1
					}
					sym.start = expandDocStart(src, int(n.StartByte()), sym.start, g.doc)
					sym.exported = g.exported(s, parent != "", inExport)
					out = append(out, sym)
					funcs = append(funcs, mf)
					parent = s
				}
			}
		}
		inFunc = inFunc || g.ids.isJSFunc(kid)
		if cur.GotoFirstChild() {
			for {
				walk(parent, inExport, inFunc)
				if !cur.GotoNextSibling() {
					break
				}
			}
			cur.GotoParent()
		}
	}
	walk("", false, false)

	for i := range out {
		if mf := funcs[i]; mf != nil && (overlapsAny(out[i].start, out[i].end, touched) || extraNames[out[i].name]) {
			out[i].measures = g.measure(&g.ids, mf, src)
		}
	}
	return buildSymbols(out)
}

func expandDocStart(src []byte, startByte, startLine int, prefixes [][]byte) int {
	if startLine <= 1 {
		return startLine
	}
	if startByte > len(src) {
		startByte = len(src)
	}
	lineStart := bytes.LastIndexByte(src[:startByte], '\n') + 1
	for startLine > 1 && lineStart > 0 {
		lineEnd := lineStart - 1
		prevStart := bytes.LastIndexByte(src[:lineEnd], '\n') + 1
		if !hasAnyPrefix(bytes.TrimSpace(src[prevStart:lineEnd]), prefixes) {
			break
		}
		startLine--
		lineStart = prevStart
	}
	return startLine
}

func hasAnyPrefix(b []byte, prefixes [][]byte) bool {
	for _, p := range prefixes {
		if bytes.HasPrefix(b, p) {
			return true
		}
	}
	return false
}

// fileChanges splits one file's diff into Changes: one per symbol its edits
// touch, gathered across hunks, plus one per hunk for the edits outside any
// symbol. Without a grammar or blobs every hunk is one Change.
func fileChanges(f *gitdiff.File, cachedLines [][]Line, blob func(Side, string) []byte, pp **sitter.Parser) []*Change {
	file, kind := f.NewName, "modified"
	switch {
	case f.IsNew:
		kind = "added"
	case f.IsDelete:
		file, kind = f.OldName, "deleted"
	case f.IsRename:
		kind = "renamed"
	}
	if len(f.TextFragments) == 0 {
		c := &Change{File: file, Kind: kind, Mode: fileMode(f), Unnamed: true}
		c.Symbol, _ = Visible(path.Base(file), nil)
		c.ID, c.Place = contentID(c, ""), filePlace(f)
		return []*Change{c}
	}
	var base, head symbols
	parsed := false
	if blob != nil {
		needHead := !f.IsDelete && grammars[path.Ext(f.NewName)] != nil
		needBase := !f.IsNew && grammars[path.Ext(f.OldName)] != nil
		parsed = needHead || needBase
		var headSpans, baseSpans []lineSpan
		if needHead {
			headSpans = make([]lineSpan, len(f.TextFragments))
			for i, frag := range f.TextFragments {
				start := int(frag.NewPosition)
				headSpans[i] = lineSpan{max(1, start-1), start + int(frag.NewLines) + 1}
			}
			head = parseSymbols(pp, f.NewName, blob(Head, f.NewName), headSpans, nil)
		}
		if needBase {
			baseSpans = make([]lineSpan, len(f.TextFragments))
			for i, frag := range f.TextFragments {
				start := int(frag.OldPosition)
				baseSpans[i] = lineSpan{max(1, start-1), start + int(frag.OldLines) + 1}
			}
			var measuredHead map[string]bool
			for i := range head.list {
				if head.list[i].measures != nil {
					if measuredHead == nil {
						measuredHead = map[string]bool{}
					}
					measuredHead[head.list[i].name] = true
				}
			}
			base = parseSymbols(pp, f.OldName, blob(Base, f.OldName), baseSpans, measuredHead)
		}
	}

	// A key is a symbol name, or "\x00<i>" for the edits outside symbols in hunk i.
	type keyed struct {
		Line
		key string
	}
	var all []keyed
	edited := map[string]bool{}
	worded := map[string]bool{} // edits that are more than spacing, in a language where spacing is Noise
	stringAt, spaced := 0, false
	if token, ok := spacing[path.Ext(file)]; ok && kind == "modified" {
		spaced = true
		if token != "" {
			stringAt = 1 // of a file not read, any line may be text
			var src []byte
			if blob != nil {
				src = blob(Head, file)
			}
			if src != nil {
				stringAt = firstOpen(src, token)
				if i := bytes.Index(src, []byte("<pre")); i >= 0 { // JSX shows its spaces
					if n := bytes.Count(src[:i], []byte("\n")) + 1; stringAt == 0 || n < stringAt {
						stringAt = n
					}
				}
			}
		}
	}
	hunkName := make(map[string]string, len(f.TextFragments))
	for i, frag := range f.TextFragments {
		hunk := fmt.Sprintf("\x00%d", i)
		start := frag.NewPosition
		if f.IsDelete {
			start = frag.OldPosition
		}
		hunkName[hunk] = fmt.Sprintf("%s:%d", path.Base(file), start)
		if frag.Comment != "" {
			hunkName[hunk] += " " + frag.Comment
		}
		hunkName[hunk], _ = Visible(hunkName[hunk], nil) // a name to show: not hashed
		var ls []Line
		if cachedLines != nil {
			ls = cachedLines[i]
			if ls == nil {
				ls = lines(frag)
				cachedLines[i] = ls
			}
		} else {
			ls = lines(frag)
		}
		keys := make([]string, len(ls))
		for j, l := range ls {
			switch l.Kind {
			case '+':
				keys[j] = head.at(l.New)
			case '-':
				keys[j] = base.at(l.Old)
			default:
				if keys[j] = head.at(l.New); keys[j] == "" {
					keys[j] = base.at(l.Old)
				}
			}
		}
		for j, l := range ls {
			if keys[j] == "" && l.Kind != ' ' && strings.TrimSpace(l.Text) == "" {
				keys[j] = neighbour(ls, keys, j)
			}
		}
		for j, l := range ls {
			if keys[j] == "" {
				keys[j] = hunk
			}
			if l.Kind != ' ' {
				edited[keys[j]] = true
			}
			all = append(all, keyed{l, keys[j]})
		}
		if spaced {
			markWorded(worded, ls, keys, stringAt > 0 && int(frag.NewPosition+frag.NewLines) > stringAt)
		}
	}

	var out []*Change
	byKey := make(map[string]*Change, len(edited))
	for _, l := range all {
		if !edited[l.key] {
			continue
		}
		c := byKey[l.key]
		if c == nil {
			c = &Change{File: file, Kind: kind, Mode: fileMode(f)}
			c.Symbol, _ = Visible(l.key, nil)
			switch {
			case hunkName[l.key] != "":
				c.Symbol, c.Unnamed = hunkName[l.key], parsed
			case !base.has(l.key):
				c.Kind = "added"
			case !head.has(l.key):
				c.Kind = "deleted"
			}
			byKey[l.key] = c
			out = append(out, c)
		}
		c.Lines = append(c.Lines, l.Line)
		if l.Kind == '+' && head.sigLine(l.key, l.New) || l.Kind == '-' && base.sigLine(l.key, l.Old) {
			c.Public = true
		}
	}
	for key, c := range byKey {
		isHunk := hunkName[key] != ""
		if spaced && c.Kind == "modified" && !worded[key] {
			c.Noise = whitespace
		}
		if !isHunk {
			if s := head.find(key); s != nil {
				c.Start, c.End = s.start, s.end
			}
			c.ID = contentID(c, key)
			c.Signals = changeSignals(file, c.Kind, base.find(key), head.find(key))
		} else {
			c.ID = contentID(c, "") // a hunk's position is not part of its identity
		}
		c.Place = placeOf(c) + c.Mode // not in the ID, which cached Insights are stored under
	}
	return out
}

// neighbour is the symbol of the nearest non-blank edit to blank edit j in
// the same hunk, preferring the one below: the blank line that separates a
// new function from the one above belongs to the new function.
func neighbour(ls []Line, keys []string, j int) string {
	for _, step := range []int{1, -1} {
		for k := j + step; k >= 0 && k < len(ls); k += step {
			if ls[k].Kind != ' ' && strings.TrimSpace(ls[k].Text) != "" {
				if keys[k] != "" {
					return keys[k]
				}
				break
			}
		}
	}
	return ""
}
