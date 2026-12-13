package analysis

import (
	"path"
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
		return hasAttr(a, c.File, "linguist-vendored") ||
			strings.HasPrefix(c.File, "vendor/") || strings.Contains(c.File, "/vendor/") ||
			strings.HasPrefix(c.File, "node_modules/") || strings.Contains(c.File, "/node_modules/")
	}},
	{"generated", func(c *Change, in Input, a []attrRule) bool {
		if hasAttr(a, c.File, "linguist-generated") {
			return true
		}
		for _, l := range strings.Split(in.Heads[c.File], "\n") {
			if strings.Contains(l, "Code generated") && strings.Contains(l, "DO NOT EDIT") {
				return true
			}
		}
		return false
	}},
	{"rename", func(c *Change, _ Input, _ []attrRule) bool { return c.Kind == "renamed" && len(c.Lines) == 0 }},
	{"whitespace", func(c *Change, _ Input, _ []attrRule) bool {
		var del, add strings.Builder
		for _, l := range c.Lines {
			switch l.Kind {
			case '-':
				del.WriteString(stripSpace(l.Text))
			case '+':
				add.WriteString(stripSpace(l.Text))
			}
		}
		return c.Kind == "modified" && len(c.Lines) > 0 && del.String() == add.String() && !indentMatters(c.File)
	}},
}

// indentMatters is true for files whose meaning depends on indentation, so a
// whitespace-only edit there is a real change (a config file is never Noise).
func indentMatters(file string) bool {
	switch path.Ext(file) {
	case ".yml", ".yaml", ".py", ".mk":
		return true
	}
	return path.Base(file) == "Makefile"
}

func stripSpace(s string) string { return strings.Join(strings.Fields(s), "") }

type attrRule struct {
	pattern string
	attrs   []string
}

func parseAttrs(s string) []attrRule {
	var out []attrRule
	for _, l := range strings.Split(s, "\n") {
		if f := strings.Fields(l); len(f) > 1 && !strings.HasPrefix(f[0], "#") {
			out = append(out, attrRule{f[0], f[1:]})
		}
	}
	return out
}

// hasAttr reports whether the last matching rule sets attr (bare or =true).
// ponytail: path.Match semantics only (no "**"); add a gitignore-style matcher if real repos need it.
func hasAttr(rules []attrRule, file, attr string) bool {
	set := false
	for _, r := range rules {
		p := strings.TrimPrefix(r.pattern, "/")
		ok := false
		switch {
		case strings.HasSuffix(p, "/"):
			ok = strings.HasPrefix(file, p)
		case strings.Contains(p, "/"):
			ok, _ = path.Match(p, file)
		default:
			ok, _ = path.Match(p, path.Base(file))
		}
		if !ok {
			continue
		}
		for _, a := range r.attrs {
			switch a {
			case attr, attr + "=true":
				set = true
			case "-" + attr, "!" + attr, attr + "=false":
				set = false
			}
		}
	}
	return set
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
