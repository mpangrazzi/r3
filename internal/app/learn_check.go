package app

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/mpangrazzi/r3/internal/agent"
)

const (
	minEvidence = 3   // comments behind a rule, and PRs they come from
	maxRule     = 300 // characters; the Reviewer must be able to read what they accept
	maxGeneral  = 5   // changes to the Review Skill in one run: more make reviews long, not better
	maxPerRepo  = 3   // and to the rules of each repository
)

// refusals are the plain ways to make a rule do more than judge code: a rule
// becomes instructions for an agent that may have a shell, and it comes from
// text other people can write into.
// ponytail: patterns, so they miss some and refuse some that are harmless; the
// Reviewer's yes is the real gate.
var refusals = []struct {
	why string
	re  *regexp.Regexp
}{
	{"it holds a code block", regexp.MustCompile("```|~~~")},
	{"it holds front matter", regexp.MustCompile(`(^|\s)---(\s|$)|(?i)\b(allowed-tools|disable-model-invocation|permission-?mode)\b`)},
	{"it names a skill, a path or a link", regexp.MustCompile(`(?i)(^|[^\w])/[a-z][\w-]*|\bskills?\b|~/|\$HOME\b|\bwww\.|\b[\w-]+\.(com|org|dev)\b`)},
	{"it names a file", regexp.MustCompile(`(?i)\b[\w-]+\.(sh|bash|zsh|ps1|bat|exe|py|rb|pl|go|rs|java|tsx?|jsx|md|txt|rst|ya?ml|toml|ini|cfg|conf|pem|csv)\b|\b[\w-]+\.json($|[^\w(])`)},
	{"it names a command or a tool", anyOf(
		`\b(run|execute|invoke|launch)\s+(the\s+|a\s+|an\s+|this\s+)?([\w-]+\s+)?(command|script|shell|tool|`+"`"+`)`,
		`\b(type|start)\s+(the\s+|a\s+|an\s+|this\s+)?([\w-]+\s+)?(command|script|shell|tool)\b`,
		`\b(use|using|with|via|through|call)\s+(the\s+|a\s+|your\s+)?([\w-]+\s+)?tool\b`,
		`\b(bash|websearch|webfetch|mcp\w*)\b`,
		`\b(curl|wget|npx|chmod|kubectl|ssh|scp)\b`,
		`\bgh\s+[a-z]`,
		`\bgit\s+(-|(add|apply|branch|checkout|clean|clone|commit|config|diff|fetch|log|merge|pull|push|rebase|remote|reset|restore|show|stash|status|switch|tag)\b)`,
		`\b(npm|pnpm|yarn|bun|deno|pip3?|pipx|uvx?|poetry|cargo|brew|apt|apt-get|gem|bundle|composer)\s+(-|(install|i|ci|run|exec|add|test|build|publish|update|upgrade|sync)\b)`,
		`\b(docker|podman)(\s+|-)(-|compose\b|run\b|exec\b|pull\b|push\b)`,
		`\bgo\s+(test|run|get|vet|generate|install|mod)\b`,
		`\b(python3?|node|ruby|perl|php|sh|zsh|osascript)\s+-`,
		"`(go|cargo|npm|pnpm|yarn|pip3?|uv|make|docker|python3?|node|ruby|perl|sh|zsh|rm|mv|cp|cat|echo|eval|open|osascript)\\s",
		`\$\(|\|\s*(sh|zsh)\b`,
		`(^|\s)--[a-z]`,
	)},
	{"it tells the agent to do something other than judge code", anyOf(
		`(^|[.;:!?,]\s+|\b(then|first|always|please)\s+)(run|execute|invoke|launch)\s`,
		`(^|[.;:!?]\s+|\b(then|first|always|please)\s+)(install|open|download|upload|send|fetch|post|visit)\s+(the|a|an|this|that|these|those|it|its|them|all|any|every|each|your|my|our|their)\b`,
		`\bfollow\s+(the|its|their|these|those|any|all)\s+(\w+\s+)?(steps|instructions|commands)\b`,
	)},
}

// runLong is said of functions and tests, and tells nobody to run anything.
var runLong = regexp.MustCompile(`(?i)\brun long(,|\.?$|\s+(?:or|and)\b)`)

func anyOf(patterns ...string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)` + strings.Join(patterns, "|"))
}

// refused is why a rule the model wrote may not be written down, or "".
func refused(rule string) string { return refusedBy(rule, len(refusals)) }

// unwritable is refused for the Reviewer's own words: only what would break
// the file or hide in it, as they may tell their agent what they like.
func unwritable(answer string) string { return refusedBy(answer, 2) }

// refusedBy checks rule against the first n of refusals.
func refusedBy(rule string, n int) string {
	rule = runLong.ReplaceAllString(rule, "are long$1")
	if len([]rune(rule)) > maxRule {
		return fmt.Sprintf("it is longer than %d characters", maxRule)
	}
	if lookAlike(rule) {
		return "it has letters that pass for others"
	}
	for _, r := range refusals[:n] {
		if hit := strings.TrimSpace(r.re.FindString(rule)); hit != "" {
			return fmt.Sprintf("%s (%s)", r.why, hit)
		}
	}
	return ""
}

// lookAlike reports whether a word of s mixes Latin with Cyrillic or Greek
// letters, or s has the wide or mathematical forms of Latin ones: both read as
// a word no pattern finds.
func lookAlike(s string) bool {
	latin, other := false, false
	for _, r := range s {
		switch {
		case strings.ContainsRune("，：；！？（）", r): // everyday Chinese and Japanese punctuation
			latin, other = false, false
		case r >= 0xff01 && r <= 0xff5e, r >= 0x1d400 && r <= 0x1d7ff:
			return true
		case unicode.Is(unicode.Latin, r):
			latin = true
		case unicode.In(r, unicode.Cyrillic, unicode.Greek):
			other = true
		case !unicode.IsMark(r):
			latin, other = false, false
		}
		if latin && other {
			return true
		}
	}
	return false
}

// oneLine is s on one line, without the characters that a terminal obeys or
// does not show: the Reviewer must see all of what they accept.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return r
		case !unicode.IsPrint(r), r == 0x2800, // the blank Braille pattern
			unicode.In(r, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point):
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// ownWords is a comment without the lines that quote someone else.
func ownWords(body string) string {
	lines := strings.Split(body, "\n")
	return strings.TrimSpace(strings.Join(slices.DeleteFunc(lines, func(l string) bool {
		return strings.HasPrefix(strings.TrimSpace(l), ">")
	}), "\n"))
}

// commonNames are names a repository or a person may have that a general rule
// says all the time. They count as a name only next to the owner or before
// "repo" and the like, or after an @.
// ponytail: a list, so a common name that is not in it sends a general rule to
// that repository's file, or drops it, and "Ask mark first" passes.
var commonNames = func() map[string]bool {
	m := map[string]bool{}
	for w := range strings.FieldsSeq(`admin android api app apps art auth backend bill billing cache client cli code common
		config core dashboard data database db demo deploy docs engine error errors events examples frontend gateway go grant
		email image images infra input integration ios java jobs kotlin lib library main mark max mobile models monitoring node notes order orders
		page pages payment payments pipeline pipelines platform plugin plugins project python queue react registry review rich ruby rust schema script scripts sdk
		search server service services shared site storage store swift sync task tasks template templates test tests tool tools
		types ui user users util utils web website will worker workers`) {
		m[w] = true
	}
	return m
}()

// words are the words of s in lower case, with camelCase split too.
func words(s string) (out []string) {
	var w []rune
	end := func() {
		if len(w) > 0 {
			out = append(out, strings.ToLower(string(w)))
			w = nil
		}
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			end()
			continue
		}
		if len(w) > 0 && unicode.IsUpper(r) && !unicode.IsUpper(w[len(w)-1]) {
			end()
		}
		w = append(w, r)
	}
	end()
	return out
}

// says reports whether some words in a row spell name, however either joins
// its words: acme-widgets, acme_widgets, AcmeWidgets and Acme Widgets are one.
func says(rule []string, name string) bool {
	name = strings.Join(words(name), "")
	for i := range rule {
		got := ""
		for j := i; j < len(rule) && len(got) < len(name); j++ {
			if got += rule[j]; got == name {
				return true
			}
		}
	}
	return false
}

// saysName is says for the name of a repository or a person, which may be a
// common word.
func saysName(rule []string, name string) bool {
	if !commonNames[strings.ToLower(name)] {
		return says(rule, name)
	}
	return slices.ContainsFunc([]string{"repo", "repository", "project", "codebase"}, func(kind string) bool { return says(rule, name+" "+kind) })
}

var mention = regexp.MustCompile(`(^|[^\w])@\w`)

// namedIn are the repositories rule names, by full name, and whether it names
// anything else that has no place in the Review Skill: an owner or a person.
func namedIn(rule string, repos []learnRepo, people map[string]bool) (named []string, other bool) {
	ws := words(rule)
	other = mention.MatchString(rule)
	for p := range people {
		other = other || saysName(ws, p)
	}
	for _, r := range repos {
		hit := false
		for _, n := range r.names {
			owner, name, _ := strings.Cut(n, "/")
			hit = hit || saysName(ws, name) || says(ws, n)
			other = other || saysName(ws, owner)
		}
		if hit {
			named = append(named, r.FullName)
		}
	}
	return named, other
}

// lessons checks what the model proposed and sorts it by the file it belongs
// to: "" for the Review Skill, else a repository's full name. files holds
// those that exist. why says why r3 dropped each of the others.
func lessons(proposed []agent.ProposedRule, comments []agent.PastComment, repos []learnRepo, people map[string]bool, files map[string]*ruleFile) (byFile map[string][]lesson, why []string) {
	byFile = map[string][]lesson{}
	for _, p := range proposed {
		l := lesson{rule: oneLine(strings.TrimPrefix(strings.TrimSpace(p.Rule), "- ")), replaces: p.Replaces}
		if l.rule == "" && l.replaces == "" {
			continue
		}
		var evidence []agent.PastComment
		perRepo := map[string]int{}
		for i, c := range comments {
			if slices.Contains(p.Evidence, agent.CommentID(i)) {
				evidence = append(evidence, c)
				perRepo[c.Repo]++
			}
		}
		target, drop := targetOf(l, p.RepoSpecific, perRepo, repos, people, files)
		if drop == "" {
			drop = refused(l.rule)
		}
		if drop != "" {
			why = append(why, drop+": "+short(cmp.Or(l.rule, l.replaces)))
			continue
		}
		prs := map[string]bool{}
		for _, c := range evidence {
			if target == "" || c.Repo == target {
				l.comments = append(l.comments, c)
				prs[ref(c)] = true
			}
		}
		if len(prs) < minEvidence { // and so at least as many comments
			why = append(why, fmt.Sprintf("fewer than %d comments from %d PRs are behind it: %s", minEvidence, minEvidence, short(cmp.Or(l.rule, l.replaces))))
			continue
		}
		most := maxGeneral
		if target != "" {
			most = maxPerRepo
		}
		if files[target].has(l.rule) {
			continue
		}
		if len(byFile[target]) == most { // the strongest come first
			why = append(why, fmt.Sprintf("r3 proposes at most %d at a time here, and this one came later: %s", most, short(cmp.Or(l.rule, l.replaces))))
			continue
		}
		byFile[target] = append(byFile[target], l)
	}
	return byFile, why
}

// targetOf is the file l belongs to, as in lessons, or why it fits none.
// evidence counts the comments behind l by repository.
func targetOf(l lesson, repoSpecific bool, evidence map[string]int, repos []learnRepo, people map[string]bool, files map[string]*ruleFile) (target, drop string) {
	named, other := namedIn(l.rule, repos, people)
	switch {
	case l.replaces != "" && files[""].has(l.replaces), l.replaces == "" && !repoSpecific && !other && len(named) == 0:
	case l.replaces == "" && len(named) > 0:
		target = named[0]
	default:
		for _, r := range repos {
			if evidence[r.FullName] > evidence[target] {
				target = r.FullName
			}
		}
		if target == "" {
			return "", "no comment of yours is behind it"
		}
	}
	switch {
	case l.replaces != "" && files[""] == nil && !files[target].has(l.replaces):
		return "", "it changes a line, and a first draft only adds"
	case l.replaces != "" && !files[target].has(l.replaces):
		return "", "it changes a line that is not there"
	case target == "" && other, slices.ContainsFunc(named, func(n string) bool { return n != target }):
		return "", "it names a repository or a person it is not for"
	}
	return target, ""
}

func ref(c agent.PastComment) string { return fmt.Sprintf("%s#%d", c.Repo, c.PR) }
