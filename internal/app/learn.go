package app

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
	"github.com/mpangrazzi/r3/internal/store"
)

const (
	minComments = 30 // fewer say too little about how someone reviews
	minEvidence = 3  // comments behind a rule, and PRs they come from
)

var errStopped = errors.New("stopped. Nothing was changed")

// console asks the Reviewer questions, one line each.
type console struct {
	ctx   context.Context
	out   io.Writer
	lines chan string
}

func newConsole(ctx context.Context, in io.Reader, out io.Writer) console {
	c := console{ctx, out, make(chan string)}
	go func() {
		defer close(c.lines)
		for sc := bufio.NewScanner(in); sc.Scan(); {
			c.lines <- sc.Text()
		}
	}()
	return c
}

// ask is the Reviewer's answer. Ctrl-C and the end of the input are errStopped.
func (c console) ask(prompt string) (string, error) {
	fmt.Fprint(c.out, prompt)
	select {
	case l, ok := <-c.lines:
		if ok && c.ctx.Err() == nil {
			return strings.TrimSpace(l), nil
		}
	case <-c.ctx.Done():
	}
	fmt.Fprintln(c.out)
	return "", errStopped
}

func (c console) yes(question string) (bool, error) {
	a, err := c.ask(question + " [y/N] ")
	return strings.EqualFold(a, "y") || strings.EqualFold(a, "yes"), err
}

// ruleFile is a file r3 learn writes: the Review Skill, or a repository's rules.
type ruleFile struct {
	path     string
	versions string // the folder that keeps every version r3 wrote
	section  string // where new rules go, or "" for the end of the file
	now      string // what is on disk, "" for no file
	text     string // what r3 proposes to write
}

func openRuleFile(path, versions, section, start string) (*ruleFile, error) {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return &ruleFile{path, versions, section, string(b), cmp.Or(string(b), start)}, nil
}

const ownRules = `## My own rules

They win where they disagree with anything above.`

func openSkill() (*ruleFile, error) {
	path, err := agent.ReviewSkillFile()
	if err != nil {
		return nil, err
	}
	versions, err := store.State("learn", "versions", agent.ReviewSkill)
	if err != nil {
		return nil, err
	}
	return openRuleFile(path, versions, ownRules, agent.StandardReviewSkill)
}

func openRepoRules(fullName string) (*ruleFile, error) {
	path, err := store.State("learn", fullName+".md")
	if err != nil {
		return nil, err
	}
	versions, err := store.State("learn", "versions", fullName)
	if err != nil {
		return nil, err
	}
	return openRuleFile(path, versions, "", "# My rules for "+fullName+"\n")
}

// RepoRules is what r3 learned about reviewing r, to add to a prompt that
// names the Review Skill, or "".
func RepoRules(r *repo.Repo, prompt string) string {
	if !slices.Contains(agent.SkillRefs(prompt), agent.ReviewSkill) {
		return ""
	}
	if text := loadText("", "learn", r.Owner, r.Name+".md"); text != "" {
		return "\n\n" + text
	}
	return ""
}

// lastVersion is what r3 last wrote to f, or "" if it never did.
func (f *ruleFile) lastVersion() (string, error) {
	es, err := os.ReadDir(f.versions)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	for _, e := range slices.Backward(es) { // named by time
		if filepath.Ext(e.Name()) == ".md" { // else a write in progress
			b, err := os.ReadFile(filepath.Join(f.versions, e.Name()))
			return string(b), err
		}
	}
	return "", nil
}

// save writes f.text, after a copy of it and of any edit of the Reviewer's
// own that no version holds yet.
func (f *ruleFile) save() error {
	if b, err := os.ReadFile(f.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	} else if string(b) != f.now {
		return fmt.Errorf("%s changed while r3 was asking, so r3 left it alone. Run r3 learn again", f.path)
	}
	last, err := f.lastVersion()
	if err != nil {
		return err
	}
	keep := []string{f.text}
	if f.now != "" && f.now != last {
		keep = []string{f.now, f.text}
	}
	for _, text := range keep {
		name := time.Now().UTC().Format("20060102T150405.000000000") + ".md"
		if err := store.WriteFile(filepath.Join(f.versions, name), []byte(text)); err != nil {
			return err
		}
	}
	return store.WriteFile(f.path, []byte(f.text))
}

// lesson is one proposed change to a ruleFile: Rule is added, or takes the
// place of the line Replaces, which goes when Rule is "".
type lesson struct {
	rule, replaces string
	comments       []agent.PastComment
}

// apply is text with l applied. ok is false when text has no such line.
func (l lesson) apply(text, section string) (_ string, ok bool) {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if l.replaces != "" {
		from, to := findBullet(lines, l.replaces)
		if from < 0 {
			return text, false
		}
		var with []string
		if l.rule != "" {
			with = []string{"- " + l.rule}
		}
		return strings.Join(slices.Replace(lines, from, to, with...), "\n") + "\n", true
	}
	at := len(lines) // after the last line of the section, or of the file
	if section != "" {
		heading, _, _ := strings.Cut(section, "\n")
		i := slices.Index(lines, heading)
		if i < 0 {
			lines = append(append(lines, ""), strings.Split(section, "\n")...)
			at = len(lines)
		} else {
			for at = i + 1; at < len(lines) && !strings.HasPrefix(lines[at], "#"); at++ {
			}
			for lines[at-1] == "" {
				at--
			}
		}
	}
	add := []string{"- " + l.rule}
	if prev := lines[at-1]; !strings.HasPrefix(prev, "- ") && !strings.HasPrefix(prev, " ") {
		add = []string{"", add[0]}
	}
	return strings.Join(slices.Insert(lines, at, add...), "\n") + "\n", true
}

// findBullet is the range of lines that hold the list item text, which the
// Reviewer may have wrapped, or -1.
func findBullet(lines []string, text string) (from, to int) {
	want := oneLine(strings.TrimPrefix(strings.TrimSpace(text), "- "))
	for i, l := range lines {
		item, ok := strings.CutPrefix(l, "- ")
		if !ok {
			continue
		}
		end := i + 1
		for ; end < len(lines) && strings.HasPrefix(lines[end], " "); end++ {
			item += " " + lines[end]
		}
		if oneLine(item) == want {
			return i, end
		}
	}
	return -1, -1
}

// has reports whether the list item text is in f, which may be nil.
func (f *ruleFile) has(text string) bool {
	if f == nil {
		return false
	}
	from, _ := findBullet(strings.Split(f.text, "\n"), text)
	return from >= 0
}

// oneLine is s on one line, without the characters that a terminal obeys or
// does not show: the Reviewer must see all of what they accept.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// refusals are what no rule may hold: a rule becomes instructions for an agent
// that may have a shell, and it comes from text other people can write into.
// ponytail: patterns catch the plain ways to say it, not every one; the
// Reviewer's yes is the real gate.
var refusals = []struct {
	why string
	re  *regexp.Regexp
}{
	{"it holds a code block", regexp.MustCompile("```|~~~")},
	{"it holds front matter", regexp.MustCompile(`(^|\s)---(\s|$)|(?i)\b(allowed-tools|disable-model-invocation|permission-?mode)\b`)},
	{"it names a skill or a link", regexp.MustCompile(`(?i)(^|[^\w])/[a-z]|\bskills?\b`)},
	{"it names a command or a tool", regexp.MustCompile(`(?i)` + strings.Join([]string{
		`\b(run|execute|invoke|launch|type|start)\s+(the\s+|a\s+|an\s+|this\s+)?([\w-]+\s+)?(command|script|shell|tool|` + "`" + `)`,
		`\b(use|using|with|via|through|call)\s+(the\s+|a\s+|your\s+)?([\w-]+\s+)?tool\b`,
		`\b(bash|websearch|webfetch|mcp\w*)\b`,
		`\b(curl|wget|sudo|npx|chmod|kubectl|ssh|scp)\b`,
		`\bgh\s+[a-z]`,
		`\bgit\s+(add|apply|branch|checkout|clean|clone|commit|config|diff|fetch|log|merge|pull|push|rebase|remote|reset|restore|show|stash|status|switch|tag)\b`,
		"`(go|cargo|npm|pnpm|yarn|pip3?|uv|make|docker|python3?|node|ruby|perl|sh|zsh|rm|mv|cp|cat|echo|eval|open|osascript)\\s",
		`\$\(|\|\s*(sh|zsh)\b`,
		`(^|\s)--[a-z]`,
	}, "|"))},
}

func refused(rule string) string {
	for _, r := range refusals {
		if r.re.MatchString(rule) {
			return r.why
		}
	}
	return ""
}

// lessons checks what the model proposed and sorts it by the file it belongs
// to: "" for the Review Skill, else a repository's full name. Files holds
// those that exist. why are the reasons r3 dropped the others.
func lessons(proposed []agent.ProposedRule, comments []agent.PastComment, names *regexp.Regexp, files map[string]*ruleFile) (byFile map[string][]lesson, why []string) {
	byFile = map[string][]lesson{}
	for _, p := range proposed {
		l := lesson{rule: oneLine(strings.TrimPrefix(strings.TrimSpace(p.Rule), "- ")), replaces: p.Replaces}
		perRepo := map[string][]agent.PastComment{}
		for i, c := range comments {
			if slices.Contains(p.Evidence, agent.CommentID(i)) {
				l.comments = append(l.comments, c)
				perRepo[c.Repo] = append(perRepo[c.Repo], c)
			}
		}
		most := ""
		for name, cs := range perRepo {
			if n := len(perRepo[most]); len(cs) > n || len(cs) == n && name < most {
				most = name
			}
		}
		target, named := "", names.MatchString(l.rule)
		if l.replaces == "" && (p.RepoSpecific || named) || l.replaces != "" && !files[""].has(l.replaces) {
			target = most
		}
		switch {
		case l.replaces != "" && !files[target].has(l.replaces):
			why = append(why, "it changes a line that is not there")
			continue
		case target == "" && named:
			why = append(why, "it names a repository or a person")
			continue
		}
		if target != "" {
			l.comments = perRepo[target]
		}
		prs := map[string]bool{}
		for _, c := range l.comments {
			prs[ref(c)] = true
		}
		if r := refused(l.rule); r != "" {
			why = append(why, r)
			continue
		}
		if len(prs) < minEvidence { // and so at least as many comments
			why = append(why, fmt.Sprintf("fewer than %d comments from %d PRs are behind it", minEvidence, minEvidence))
			continue
		}
		if (l.rule != "" || l.replaces != "") && !files[target].has(l.rule) {
			byFile[target] = append(byFile[target], l)
		}
	}
	return byFile, why
}

func ref(c agent.PastComment) string { return fmt.Sprintf("%s#%d", c.Repo, c.PR) }

// namesIn matches the names of the repositories and people of comments, and
// any @name, which stay out of the Review Skill.
func namesIn(repos []string, people map[string]bool) *regexp.Regexp {
	var alt []string
	for _, r := range repos {
		owner, name, _ := strings.Cut(r, "/")
		alt = append(alt, regexp.QuoteMeta(owner), regexp.QuoteMeta(name))
	}
	for p := range people {
		alt = append(alt, regexp.QuoteMeta(p))
	}
	return regexp.MustCompile(`(?i)(^|[^\w-])(@\w[\w-]*|` + strings.Join(alt, "|") + `)($|[^\w-])`)
}

// ownComments are the Reviewer's own words in cs, the comments GitHub has of
// theirs in fullName: without those that began as an r3 Finding, by the record
// of their Reviews, or by a PR's Review History for Reviews older than that.
func ownComments(fullName string, cs []github.MyComment) ([]github.MyComment, error) {
	owner, name, _ := strings.Cut(fullName, "/")
	records, err := ReviewRecords(owner, name)
	if err != nil {
		return nil, err
	}
	history := map[int][]agent.Outcome{}
	return slices.DeleteFunc(slices.Clone(cs), func(c github.MyComment) bool {
		if BeganInR3(records, c.ReviewID, c.Path, c.Body) {
			return true
		}
		if _, ok := history[c.PR]; !ok {
			history[c.PR] = ReviewHistory(&repo.Repo{Owner: owner, Name: name}, c.PR)
		}
		return slices.ContainsFunc(history[c.PR], func(o agent.Outcome) bool {
			t := plainText(o.Text)
			return t != "" && strings.Contains(plainText(c.Body), t)
		})
	}), nil
}

// learnRepos are the repositories to learn from: clone, the one of the clone
// dir is in, or "", then extra.
func learnRepos(dir string, extra []string) (names []string, clone string, err error) {
	if r, err := OpenRepo(dir); err == nil {
		clone = r.Owner + "/" + r.Name
		names = append(names, clone)
	}
	for _, e := range extra {
		owner, name, _ := strings.Cut(e, "/")
		if !repo.ValidName(owner) || !repo.ValidName(name) {
			return nil, "", fmt.Errorf("--repo wants owner/name, not %q", e)
		}
		if !slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(n, e) }) {
			names = append(names, e)
		}
	}
	if len(names) == 0 {
		return nil, "", errors.New("no repository to learn from. Run r3 learn inside a clone of a GitHub repository, or name one with --repo owner/name")
	}
	return names, clone, nil
}

// Learn drafts the Reviewer's Review Skill from their past review comments in
// the repository of the clone at dir and in repos, or proposes Lessons on the
// one they have. It asks on in and out, and writes nothing without a yes.
func Learn(ctx context.Context, in io.Reader, out io.Writer, dir string, repos []string, o Options) error {
	if err := github.Check(); err != nil {
		return err
	}
	if err := agent.CheckClaude(); err != nil {
		return err
	}
	names, clone, err := learnRepos(dir, repos)
	if err != nil {
		return err
	}
	skill, err := openSkill()
	if err != nil {
		return err
	}
	last, err := skill.lastVersion()
	if err != nil {
		return err
	}
	if skill.now != "" && last == "" {
		return fmt.Errorf("r3 did not write %s, so it leaves that file alone. Move it away to let r3 learn write yours", skill.path)
	}
	me, err := github.Me()
	if err != nil {
		return err
	}

	con := newConsole(ctx, in, out)
	fmt.Fprintln(out, "Your review comments of the last 12 months:")
	files := map[string]*ruleFile{"": skill}
	people := map[string]bool{me: true}
	var past []github.MyComment
	repoOf := map[int]string{} // of each Review, by id
	for i, n := range names {
		owner, name, _ := strings.Cut(n, "/")
		full, all, err := github.MyReviewComments(owner, name, me, time.Now().AddDate(-1, 0, 0))
		if ctx.Err() != nil {
			return errStopped
		}
		if err != nil {
			return fmt.Errorf("reading your comments in %s: %w", n, err)
		}
		if n == clone { // r3 keeps its records under the name in the clone's origin
			full = n
		}
		names[i] = full
		own, err := ownComments(full, all)
		if err != nil {
			return err
		}
		prs := map[int]bool{}
		for _, c := range own {
			prs[c.PR], people[c.Author], repoOf[c.ReviewID] = true, true, full
		}
		fmt.Fprintf(out, "  %s: %s on %s", full, count(len(own), "comment"), count(len(prs), "PR"))
		if n := len(all) - len(own); n > 0 {
			fmt.Fprintf(out, " (%d more began as r3 Findings, so r3 leaves them out)", n)
		}
		fmt.Fprintln(out)
		past = append(past, own...)
		f, err := openRepoRules(full)
		if err != nil {
			return err
		}
		if f.now != "" {
			files[full] = f
		}
	}
	delete(people, "") // the author of a PR whose account is gone

	if len(past) < minComments {
		fmt.Fprintf(out, "\nThat is too few to learn from: r3 needs %d. It sent nothing to claude.\n", minComments)
		if skill.now != "" {
			fmt.Fprintf(out, "Your Review Skill stays as it is. You can edit it yourself: %s\n", skill.path)
			return nil
		}
		ok, err := askInstead(con, skill)
		if err != nil {
			return err
		}
		if !ok {
			return saveAll(out, nil)
		}
		return saveAll(out, []*ruleFile{skill})
	}
	slices.SortStableFunc(past, func(a, b github.MyComment) int { return b.Time.Compare(a.Time) })
	comments := make([]agent.PastComment, len(past))
	for i, c := range past {
		comments[i] = agent.PastComment{Repo: repoOf[c.ReviewID], PR: c.PR, Path: c.Path, Hunk: c.Hunk, Body: c.Body}
	}
	model := agent.ResolveModel(o.Provider, o.Model)
	if agent.Provider(model).Name != "claude" {
		model = "" // only claude runs without tools and with a login of its own
	}
	var repoRules strings.Builder
	for _, n := range names {
		if f := files[n]; f != nil {
			fmt.Fprintf(&repoRules, "\nThe rules for %s now:\n\n%s", n, f.now)
		}
	}
	job, sent := agent.LearnJob(model, o.Effort, os.TempDir(), skill.text, repoRules.String(), minEvidence, comments)
	what := "They go"
	if left := len(comments) - sent; left > 0 {
		what = fmt.Sprintf("The %d oldest do not fit in one run, so r3 leaves them out. The others go", left)
	}
	fmt.Fprintf(out, "\n%s to claude (%s), under your own login, with the lines of code they are on.\n", what, agent.ProviderLabel(model))
	if ok, err := con.yes("Send them?"); err != nil || !ok {
		if err == nil {
			fmt.Fprintln(out, "Nothing was sent, and nothing was changed.")
		}
		return err
	}
	fmt.Fprintln(out, "\nLooking for your habits. This can take a few minutes…")
	var res agent.LearnResult
	if err := agent.Run(ctx, job, &res); err != nil {
		if ctx.Err() != nil {
			return errStopped
		}
		return err
	}
	byFile, why := lessons(res.Rules, comments[:sent], namesIn(names, people), files)
	if len(why) > 0 {
		fmt.Fprintf(out, "\nr3 dropped %s:\n", count(len(why), "proposed rule"))
		for _, w := range why {
			fmt.Fprintln(out, "  -", w)
		}
	}
	var changed []*ruleFile
	if len(byFile[""]) == 0 && skill.now == "" {
		fmt.Fprintln(out, "\nNo general habit has enough of your comments behind it yet.")
		ok, err := askInstead(con, skill)
		if err != nil {
			return err
		}
		if ok {
			changed = append(changed, skill)
		}
	} else if len(byFile) == 0 {
		fmt.Fprintln(out, "\nNothing new to learn: your Review Skill stays as it is.")
		return nil
	}

	for _, name := range slices.Concat([]string{""}, names) {
		ls := byFile[name]
		if len(ls) == 0 {
			continue
		}
		f := files[name]
		if f == nil {
			if f, err = openRepoRules(name); err != nil {
				return err
			}
		}
		review := reviewLessons
		if f.now == "" {
			review = reviewDraft
		}
		ok, err := review(con, f, ls)
		if err != nil {
			return err
		}
		if ok {
			changed = append(changed, f)
		}
	}
	return saveAll(out, changed)
}

func count(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

// reviewDraft shows the whole file f would become with ls, and asks once.
func reviewDraft(con console, f *ruleFile, ls []lesson) (bool, error) {
	var done []lesson
	for _, l := range ls {
		var ok bool
		if f.text, ok = l.apply(f.text, f.section); ok {
			done = append(done, l)
		}
	}
	fmt.Fprintf(con.out, "\nr3 proposes this file, %s:\n\n%s\n", f.path, indent(f.text))
	if f.section != "" {
		fmt.Fprint(con.out, "It is r3's standard Review Skill, with yours at the end under My own rules.\n\n")
	}
	if len(done) > 0 && len(done[0].comments) > 0 {
		fmt.Fprintln(con.out, "Your comments behind each rule r3 adds or changes:")
		for _, l := range done {
			fmt.Fprintf(con.out, "\n  %s\n", cmp.Or(l.rule, "(removed) "+oneLine(l.replaces)))
			l.showComments(con.out)
		}
		fmt.Fprintln(con.out)
	}
	return con.yes("Write this file?")
}

// reviewLessons shows each of ls as a diff on f and asks about each.
func reviewLessons(con console, f *ruleFile, ls []lesson) (bool, error) {
	for i, l := range ls {
		text, ok := l.apply(f.text, f.section)
		if !ok { // an earlier Lesson changed the line
			continue
		}
		fmt.Fprintf(con.out, "\nLesson %d of %d, for %s:\n\n%s\nYour comments behind it:\n", i+1, len(ls), f.path, indent(diff(f.text, text)))
		l.showComments(con.out)
		yes, err := con.yes("\nAccept this Lesson?")
		if err != nil {
			return false, err
		}
		if yes {
			f.text = text
		}
	}
	return f.text != f.now, nil
}

func (l lesson) showComments(out io.Writer) {
	for _, c := range l.comments {
		body := []rune(oneLine(c.Body))
		if len(body) > 160 {
			body = append(body[:160], '…')
		}
		fmt.Fprintf(out, "    %s %s: %s\n", ref(c), cmp.Or(oneLine(c.Path), "(summary)"), string(body))
	}
}

func indent(s string) string {
	return "  " + strings.ReplaceAll(strings.TrimRight(s, "\n"), "\n", "\n  ") + "\n"
}

// diff is the one place where a and b differ, with two lines around it.
func diff(a, b string) string {
	x, y := strings.Split(strings.TrimRight(a, "\n"), "\n"), strings.Split(strings.TrimRight(b, "\n"), "\n")
	pre, post := 0, 0
	for pre < min(len(x), len(y)) && x[pre] == y[pre] {
		pre++
	}
	for post < min(len(x), len(y))-pre && x[len(x)-1-post] == y[len(y)-1-post] {
		post++
	}
	var b2 strings.Builder
	write := func(mark string, lines []string) {
		for _, l := range lines {
			b2.WriteString(mark + l + "\n")
		}
	}
	write("  ", x[max(0, pre-2):pre])
	write("- ", x[pre:len(x)-post])
	write("+ ", y[pre:len(y)-post])
	write("  ", x[len(x)-post:min(len(x), len(x)-post+2)])
	return b2.String()
}

// questions stand in for the comments of a Reviewer who has too few.
var questions = []struct{ ask, label, def string }{
	{"What should hold up a PR?", "Holds up a PR", "bugs, security holes, lost data, and breaking changes nobody announced."},
	{"What do you expect of tests?", "Tests", "new behaviour and every bug fix come with a test that fails without the change."},
	{"What about style nits?", "Style nits", "only where the code breaks a convention the rest of the codebase follows."},
	{"How should a finding sound?", "Tone", "plain, short and friendly, and a question where I am not sure."},
	{"What should it never raise?", "Never raise", "personal taste, and wishes that belong in another PR."},
}

// askInstead drafts f from the standard Review Skill and the Reviewer's
// answers to questions, and reports whether they agree to it.
func askInstead(con console, f *ruleFile) (bool, error) {
	fmt.Fprintln(con.out, "\nInstead, r3 starts from its standard Review Skill and five short questions.\nPress enter to keep the answer in brackets.")
	var ls []lesson
	for i, q := range questions {
		fmt.Fprintf(con.out, "\n%d. %s\n   [%s]\n", i+1, q.ask, q.def)
		for {
			a, err := con.ask("   > ")
			if err != nil {
				return false, err
			}
			a = cmp.Or(oneLine(a), q.def)
			if why := refused(a); why != "" {
				fmt.Fprintf(con.out, "   r3 cannot write that down: %s. Try other words.\n", why)
				continue
			}
			ls = append(ls, lesson{rule: q.label + ": " + a})
			break
		}
	}
	return reviewDraft(con, f, ls)
}

func saveAll(out io.Writer, files []*ruleFile) error {
	if len(files) == 0 {
		fmt.Fprintln(out, "\nNothing was changed.")
		return nil
	}
	fmt.Fprintln(out)
	for _, f := range files {
		if err := f.save(); err != nil {
			return err
		}
		fmt.Fprintf(out, "Wrote %s\n", f.path)
	}
	fmt.Fprintln(out, "Edit it as you like. To review a PR with it, open the PR in r3, press A and start the Preset mine.\nRun r3 learn again any time for new Lessons.")
	return nil
}

// Forget deletes all that Learn wrote, once the Reviewer agrees.
func Forget(ctx context.Context, in io.Reader, out io.Writer) error {
	skill, err := openSkill()
	if err != nil {
		return err
	}
	last, err := skill.lastVersion()
	if err != nil {
		return err
	}
	learned, err := store.State("learn")
	if err != nil {
		return err
	}
	if _, err := os.Stat(learned); errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(out, "r3 has learned nothing, so there is nothing to forget.")
		return nil
	}
	fmt.Fprintln(out, "This deletes:")
	mine := skill.now != "" && last != ""
	if mine {
		note := ""
		if skill.now != last {
			note = " (you edited it since r3 last wrote it)"
		}
		fmt.Fprintf(out, "  %s%s\n", skill.path, note)
	}
	repoFiles, _ := filepath.Glob(filepath.Join(learned, "*", "*.md"))
	for _, p := range append(repoFiles, filepath.Join(learned, "versions")) {
		fmt.Fprintln(out, " ", p)
	}
	ok, err := newConsole(ctx, in, out).yes("Delete them?")
	if err != nil {
		return err
	}
	if !ok {
		fmt.Fprintln(out, "Nothing was deleted.")
		return nil
	}
	if mine {
		if err := os.Remove(skill.path); err != nil {
			return err
		}
		os.Remove(filepath.Dir(skill.path)) // stays when the Reviewer keeps files of their own there
	}
	if err := os.RemoveAll(learned); err != nil {
		return err
	}
	fmt.Fprintln(out, "Forgotten. The Preset mine uses r3's standard Review Skill again.")
	return nil
}
