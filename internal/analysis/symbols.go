package analysis

import (
	"bytes"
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
type namer func(n *sitter.Node, src []byte) string

// grammar is everything symbol extraction knows about one language.
type grammar struct {
	lang *sitter.Language
	// symbols maps the node kinds that can enclose a Change to their namer.
	symbols map[string]namer
	// doc lists the prefixes of lines (comments, decorators) that belong to
	// the symbol directly below them.
	doc [][]byte
	// exported says whether a symbol is public API in this language. name is
	// qualified by its parents; nested says it has any.
	exported func(n *sitter.Node, name string, nested bool) bool
	// metrics is the registry for the language's functions.
	metrics []Metric
}

var (
	jsSymbols = map[string]namer{
		"function_declaration":           byName,
		"generator_function_declaration": byName,
		"class_declaration":              byName,
		"method_definition":              byName,
		"variable_declarator":            jsFunctionValue,
	}
	tsSymbols = merge(jsSymbols, map[string]namer{
		"abstract_class_declaration": byName,
		"interface_declaration":      byName,
		"type_alias_declaration":     byName,
		"enum_declaration":           byName,
	})
	jsDoc = [][]byte{[]byte("//"), []byte("/*"), []byte("*"), []byte("@")}

	golang     = &grammar{sitter.NewLanguage(tsgo.Language()), map[string]namer{"function_declaration": byName, "method_declaration": goMethod, "type_spec": byName}, [][]byte{[]byte("//")}, goExported, goMetrics}
	python     = &grammar{sitter.NewLanguage(tspy.Language()), map[string]namer{"function_definition": byName, "class_definition": byName}, [][]byte{[]byte("#"), []byte("@")}, pyExported, pyMetrics}
	javascript = &grammar{sitter.NewLanguage(tsjs.Language()), jsSymbols, jsDoc, jsExported, jsMetrics}
	typescript = &grammar{sitter.NewLanguage(tsts.LanguageTypescript()), tsSymbols, jsDoc, jsExported, jsMetrics}
	tsx        = &grammar{sitter.NewLanguage(tsts.LanguageTSX()), tsSymbols, jsDoc, jsExported, jsMetrics}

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

func byName(n *sitter.Node, src []byte) string {
	if name := n.ChildByFieldName("name"); name != nil {
		return name.Utf8Text(src)
	}
	return ""
}

// goMethod names a method after its receiver type, as Go does: (*T).M or T.M.
func goMethod(n *sitter.Node, src []byte) string {
	name := byName(n, src)
	recv := n.ChildByFieldName("receiver")
	if recv == nil || recv.NamedChildCount() == 0 {
		return name
	}
	t := recv.NamedChild(0).ChildByFieldName("type")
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
func jsFunctionValue(n *sitter.Node, src []byte) string {
	if v := n.ChildByFieldName("value"); v != nil {
		switch v.Kind() {
		case "arrow_function", "function_expression", "function", "generator_function":
			return byName(n, src)
		}
	}
	return ""
}

func goExported(_ *sitter.Node, name string, _ bool) bool {
	name = name[strings.LastIndex(name, ".")+1:]
	r, _ := utf8.DecodeRuneInString(name)
	return unicode.IsUpper(r)
}

func pyExported(_ *sitter.Node, name string, nested bool) bool {
	return !nested && !strings.HasPrefix(name, "_")
}

// jsExported: the symbol, or a class around it, sits in an export statement.
func jsExported(n *sitter.Node, _ string, _ bool) bool {
	for ; n != nil; n = n.Parent() {
		if n.Kind() == "export_statement" {
			return true
		}
	}
	return false
}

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

func (ss symbols) find(name string) *symbol {
	idx, ok := ss.byName[name]
	if !ok {
		return nil
	}
	if idx >= 0 {
		return &ss.list[idx]
	}
	for i := range ss.list {
		if ss.list[i].name == name {
			return &ss.list[i]
		}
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
	var walk func(parent string)
	walk = func(parent string) {
		n := cur.Node()
		if name := g.symbols[n.Kind()]; name != nil {
			if s := name(n, src); s != "" {
				if parent != "" {
					s = parent + "." + s
				}
				sym := symbol{name: s, start: int(n.StartPosition().Row) + 1, end: int(n.EndPosition().Row) + 1}
				sym.decl, sym.sigEnd = sym.start, sym.end
				fn := n
				if v := n.ChildByFieldName("value"); v != nil && n.Kind() == "variable_declarator" {
					fn = v
				}
				if b := fn.ChildByFieldName("body"); b != nil {
					sym.sigEnd = int(b.StartPosition().Row) + 1
				}
				sym.exported = g.exported(n, s, parent != "")
				out = append(out, sym)
				funcs = append(funcs, funcNode(n))
				parent = s
			}
		}
		if cur.GotoFirstChild() {
			for {
				walk(parent)
				if !cur.GotoNextSibling() {
					break
				}
			}
			cur.GotoParent()
		}
	}
	walk("")

	if len(out) > 0 {
		srcLines := bytes.Split(src, []byte("\n"))
		for i := range out {
			for out[i].start > 1 && hasAnyPrefix(bytes.TrimSpace(srcLines[out[i].start-2]), g.doc) {
				out[i].start--
			}
			if mf := funcs[i]; mf != nil && (overlapsAny(out[i].start, out[i].end, touched) || extraNames[out[i].name]) {
				out[i].measures = g.measure(mf, src)
			}
		}
	}
	return buildSymbols(out)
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
func fileChanges(f *gitdiff.File, blob func(Side, string) []byte, pp **sitter.Parser) []*Change {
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
		c := &Change{Symbol: path.Base(file), File: file, Kind: kind}
		c.ID = contentID(c, "")
		return []*Change{c}
	}
	var base, head symbols
	if blob != nil {
		needHead := !f.IsDelete && grammars[path.Ext(f.NewName)] != nil
		needBase := !f.IsNew && grammars[path.Ext(f.OldName)] != nil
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
		ls := lines(frag)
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
	}

	var out []*Change
	byKey := make(map[string]*Change, len(edited))
	for _, l := range all {
		if !edited[l.key] {
			continue
		}
		c := byKey[l.key]
		if c == nil {
			c = &Change{Symbol: l.key, File: file, Kind: kind}
			switch {
			case hunkName[l.key] != "":
				c.Symbol = hunkName[l.key]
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
		if !isHunk {
			if s := head.find(key); s != nil {
				c.Start, c.End = s.start, s.end
			}
			c.ID = contentID(c, key)
			c.Signals = changeSignals(file, c.Kind, base.find(key), head.find(key))
		} else {
			c.ID = contentID(c, "") // a hunk's position is not part of its identity
		}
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
