package analysis

import (
	"bytes"
	"path"
	"regexp"
	"slices"
	"strings"
)

// lockfiles are matched on the base name.
var lockfiles = map[string]bool{
	"go.sum": true, "package-lock.json": true, "npm-shrinkwrap.json": true, "pnpm-lock.yaml": true,
	"yarn.lock": true, "bun.lock": true, "poetry.lock": true, "uv.lock": true, "Pipfile.lock": true,
	"Cargo.lock": true, "Gemfile.lock": true, "composer.lock": true, "pubspec.lock": true,
	"Podfile.lock": true, "mix.lock": true, "flake.lock": true,
}

// noiseRules is the table: category → matcher. The first match wins.
var noiseRules = []struct {
	category string
	match    func(c *Change, in Input, attrs []attrRule) bool
}{
	{"lockfile", func(c *Change, _ Input, _ []attrRule) bool { return lockfiles[path.Base(c.File)] }},
	{"vendored", func(c *Change, _ Input, a []attrRule) bool {
		if set, ok := attr(a, c.File, "linguist-vendored"); ok {
			return set
		}
		return vendored.MatchString(c.File)
	}},
	{"generated", func(c *Change, in Input, a []attrRule) bool {
		if set, ok := attr(a, c.File, "linguist-generated"); ok {
			return set
		}
		for l := range strings.SplitSeq(in.Heads[c.File], "\n") {
			if strings.Contains(l, "Code generated") && strings.Contains(l, "DO NOT EDIT") {
				return true
			}
		}
		return false
	}},
	{"rename", func(c *Change, _ Input, _ []attrRule) bool { return c.Kind == "renamed" && len(c.Lines) == 0 }},
	// fileChanges decides this one, from the file's hunks: see whitespaceOnly.
	{whitespace, func(c *Change, _ Input, _ []attrRule) bool { return c.Noise == whitespace }},
}

const whitespace = "whitespace"

// vendored matches dependencies kept in the repository. Below the root,
// "vendor" is also a word for a supplier, so there it needs what Go puts in
// it: a module's host (vendor/github.com/) or modules.txt.
var vendored = regexp.MustCompile(`^vendor/|/vendor/(modules\.txt$|([\w-]+\.)+[a-z]+/)|(^|/)node_modules/`)

// spacing holds, by file extension, the languages whose indentation and
// spacing carry no meaning outside strings, with the token that starts a
// string of several lines ("" if none does). Files of any other language are
// never whitespace Noise: indentation, a shell's words or a heredoc matter.
var spacing = map[string]string{
	".go": "`",
	".js": "`", ".jsx": "`", ".mjs": "`", ".cjs": "`", ".ts": "`", ".mts": "`", ".cts": "`", ".tsx": "`",
	".java": `"""`, ".kt": `"""`, ".swift": `"""`, ".scala": `"""`,
	".rs": `"`, ".cs": `"`,
	".c": "", ".h": `R"`, ".cc": `R"`, ".cpp": `R"`, ".cxx": `R"`, ".hh": `R"`, ".hpp": `R"`,
	".css": "", ".scss": "", ".less": "", ".json": "", ".proto": "",
}

// whitespaceOnly reports whether the edits of run, consecutive edited lines
// with nothing unchanged between them, differ in spacing alone: the same
// lines in the same order, but for blank ones. before is the line above run.
func whitespaceOnly(before string, run []Line) bool {
	var del, add []string
	// A line that ends in a backslash goes on below, perhaps inside a string.
	goesOn := func(s string) bool { return strings.HasSuffix(strings.TrimRight(s, " \t\r"), `\`) }
	if goesOn(before) {
		return false
	}
	prev := before
	for _, l := range run {
		if goesOn(l.Text) || directive(l.Text) {
			return false
		}
		s := respace(l.Text)
		if s == "" && aboveGap(prev) {
			return false
		}
		prev = l.Text
		switch {
		case s == "":
		case l.Kind == '-':
			del = append(del, s)
		default:
			add = append(add, s)
		}
	}
	return slices.Equal(del, add)
}

// directive reports whether line is a comment Go reads, if at the line's start.
func directive(line string) bool {
	line = strings.TrimSpace(line)
	return slices.ContainsFunc([]string{"//go:", "//export ", "//line ", "// +build"}, func(p string) bool { return strings.HasPrefix(line, p) })
}

// aboveGap reports whether a blank line below line can mean something: it is
// what parts a comment from the code, as a cgo preamble from its import "C".
func aboveGap(line string) bool {
	line = strings.TrimSpace(line)
	return strings.HasPrefix(line, "//") || strings.HasSuffix(line, "*/")
}

// respace is s with its ends trimmed and each run of blanks made one space.
// Strings stay exact, and so does all that follows a quote left open or a
// place where this cannot tell what is in a string: a backquote, a raw string,
// code inside a string ("${…}") and a slash, which may start a regexp.
func respace(s string) string {
	s = strings.Trim(s, " \t\r")
	var b strings.Builder
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			switch {
			case c == '{', strings.HasPrefix(s[i:], `\(`):
				return b.String() + s[i:]
			case c == '\\' && i+1 < len(s):
				b.WriteByte(c)
				i++
				c = s[i]
			case c == quote:
				quote = 0
			}
		case c == '`', c == '/', strings.HasPrefix(s[i:], `"""`), strings.HasPrefix(s[i:], `#"`), strings.HasPrefix(s[i:], `R"`):
			return b.String() + s[i:]
		case c == '"' || c == '\'':
			quote = c
		case c == ' ' || c == '\t':
			if p := s[i-1]; p == ' ' || p == '\t' {
				continue
			}
			c = ' '
		}
		b.WriteByte(c)
	}
	return b.String()
}

// firstOpen is the first line of src that may leave open a string starting
// with token (see mayOpen). 0 means none does.
// ponytail: all below it counts as text, even once the string has ended, so
// spacing there is shown; follow the grammar's strings if that is too much.
func firstOpen(src []byte, token string) int {
	n := 0
	for l := range bytes.SplitSeq(src, []byte("\n")) {
		if n++; mayOpen(string(l), token) {
			return n
		}
	}
	return 0
}

// mayOpen reports whether a string starting with token may still be open at the
// end of line. It is sure of no only when every token of line plainly pairs
// up: nothing before one could put it in a comment or another string, and
// nothing between two could escape or nest one.
func mayOpen(line, token string) bool {
	for {
		before, rest, ok := strings.Cut(line, token)
		if !ok {
			return false
		}
		in, after, closed := strings.Cut(rest, token)
		if !closed || strings.ContainsAny(before, "\"'`/#") || strings.ContainsAny(in, `\`) || strings.Contains(in, "${") {
			return true
		}
		line = after
	}
}

// markWorded adds to worded the keys of the edited lines of ls, a hunk, that
// change more than spacing, taking each run of edits as a whole.
func markWorded(worded map[string]bool, ls []Line, keys []string, inString bool) {
	before := ""
	for j := 0; j < len(ls); j++ {
		k := j
		for k < len(ls) && ls[k].Kind != ' ' {
			k++
		}
		if inString || !whitespaceOnly(before, ls[j:k]) {
			for _, key := range keys[j:k] {
				worded[key] = true
			}
		}
		if j = k; j < len(ls) {
			before = ls[j].Text
		}
	}
}

type attrRule struct {
	pattern string
	attrs   []string
}

func parseAttrs(s string) []attrRule {
	var out []attrRule
	for l := range strings.SplitSeq(s, "\n") {
		if f := strings.Fields(l); len(f) > 1 && !strings.HasPrefix(f[0], "#") {
			out = append(out, attrRule{f[0], f[1:]})
		}
	}
	return out
}

// attr is the value the last matching rule gives name: set (bare or =true) or
// unset (- or =false). ok is false when no rule decides.
// ponytail: path.Match semantics plus a trailing "/**"; add a gitignore-style matcher if real repos need it.
func attr(rules []attrRule, file, name string) (set, ok bool) {
	for _, r := range rules {
		p := strings.TrimPrefix(r.pattern, "/")
		match := false
		if dir, isDir := strings.CutSuffix(strings.TrimSuffix(p, "**"), "/"); isDir {
			match = strings.HasPrefix(file, dir+"/")
		} else if strings.Contains(p, "/") {
			match, _ = path.Match(p, file)
		} else {
			match, _ = path.Match(p, path.Base(file))
		}
		if !match {
			continue
		}
		for _, a := range r.attrs {
			switch a {
			case name, name + "=true":
				set, ok = true, true
			case "-" + name, name + "=false":
				set, ok = false, true
			case "!" + name:
				set, ok = false, false
			}
		}
	}
	return set, ok
}

// applyNoise tags each Noise Change with its category and moves it out of
// its Theme into one Noise Theme, listed last.
func applyNoise(r *Review, in Input) {
	attrs := parseAttrs(in.Attributes)
	noise := Theme{Title: "Noise", Why: "Needs no reading: lockfiles, generated, vendored, renames, whitespace.", Noise: true}
	var themes []Theme
	for _, t := range r.Themes {
		var keep []string
		for _, id := range t.ChangeIDs {
			c := r.Changes[id]
			for _, rule := range noiseRules {
				if rule.match(c, in, attrs) {
					c.Noise = rule.category
					break
				}
			}
			if strings.HasPrefix(c.Mode, newMode) { // never Noise, whatever the lines are
				c.Noise = ""
			}
			if c.Noise != "" {
				noise.ChangeIDs = append(noise.ChangeIDs, id)
			} else {
				keep = append(keep, id)
			}
		}
		if len(keep) > 0 {
			t.ChangeIDs = keep
			themes = append(themes, t)
		}
	}
	if len(noise.ChangeIDs) > 0 {
		themes = append(themes, noise)
	}
	r.Themes = themes
}
