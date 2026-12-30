package app

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
	"github.com/mpangrazzi/r3/internal/store"
)

const minComments = 30 // fewer say too little about how someone reviews

var errStopped = errors.New("stopped. Nothing was changed")

// console asks the Reviewer questions, one line each.
type console struct {
	ctx   context.Context
	in    io.Reader
	out   io.Writer
	lines chan string // read ahead, so that yes can drop what came too early
}

func newConsole(ctx context.Context, in io.Reader, out io.Writer) console {
	c := console{ctx, in, out, make(chan string, 1024)}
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

// yes asks for the Reviewer's approval. What they typed before they could see
// the question does not answer it.
func (c console) yes(question string) (bool, error) {
	flushTerminal(c.in)
	for early := true; early; {
		select {
		case _, early = <-c.lines: // closed at the end of the input
		default:
			early = false
		}
	}
	a, err := c.ask(question + " [y/N] ")
	return strings.EqualFold(a, "y") || strings.EqualFold(a, "yes"), err
}

// flushTerminal has the terminal behind in forget what was typed and not read
// yet, such as a line without its enter. It does nothing for any other input.
func flushTerminal(in io.Reader) {
	f, ok := in.(*os.File)
	if !ok {
		return
	}
	switch runtime.GOOS {
	case "darwin":
		queue := int32(1)                                                                       // FREAD: the input
		syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), 0x80047410, uintptr(unsafe.Pointer(&queue))) // TIOCFLUSH
	case "linux":
		syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), 0x540b, 0) // TCFLSH, TCIFLUSH
	}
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

// openRepoRules opens the rules of the repository called name, whose GitHub id
// is id, or 0 to go by the name alone.
func openRepoRules(name string, id int) (*ruleFile, error) {
	file := rulesName(name, id)
	path, err := store.State("learn", file+".md")
	if err != nil {
		return nil, err
	}
	versions, err := store.State("learn", "versions", file)
	if err != nil {
		return nil, err
	}
	return openRuleFile(path, versions, "", "# My rules for "+name+"\n")
}

// repoIDs are the GitHub ids of the repositories r3 has rules for, by each
// full name it has seen for them, so that a renamed one keeps its rules.
func repoIDs() (ids map[string]int, path string) {
	path, err := store.State("learn", "names.json")
	if err == nil {
		store.ReadJSON(path, &ids)
	}
	return ids, path
}

// rulesName is the name the rules of the repository called name are filed
// under: that one, or another it had.
func rulesName(name string, id int) string {
	ids, _ := repoIDs()
	names := []string{name}
	for _, n := range slices.Sorted(maps.Keys(ids)) {
		if ids[n] == cmp.Or(id, ids[name]) {
			names = append(names, n)
		}
	}
	for _, n := range names {
		if path, err := store.State("learn", n+".md"); err == nil {
			if _, err := os.Stat(path); err == nil {
				return n
			}
		}
	}
	return name
}

// rememberNames keeps the names of those repos that have rules.
func rememberNames(repos []learnRepo) error {
	ids, path := repoIDs()
	known := maps.Clone(ids)
	if known == nil {
		known = map[string]int{}
	}
	for _, r := range repos {
		if f, err := openRepoRules(r.FullName, r.ID); err != nil || f.now == "" {
			continue
		}
		for _, n := range r.names {
			known[n] = r.ID
		}
	}
	if maps.Equal(ids, known) {
		return nil
	}
	return store.WriteJSON(path, known)
}

// RepoRules is what r3 learned about reviewing r, to add to a prompt that
// names the Review Skill, or "".
func RepoRules(r *repo.Repo, prompt string) string {
	if !slices.Contains(agent.SkillRefs(prompt), agent.ReviewSkill) {
		return ""
	}
	f, err := openRepoRules(r.Owner+"/"+r.Name, 0)
	if err != nil || strings.TrimSpace(f.now) == "" {
		return ""
	}
	return "\n\n" + strings.TrimSpace(f.now)
}

const maxOwnRules = 20 // the Overview's prompt holds no more

// htmlComment is one, or all that follows one that starts a line and never ends.
var htmlComment = regexp.MustCompile(`(?sm)<!--.*?-->|^[ \t]*<!--.*`)

// OwnRules are the Reviewer's rules for the repository owner/name, then those
// under "My own rules" in their Review Skill. A rule too long to show whole is
// left out.
func OwnRules(owner, name string) (rules []string) {
	add := func(text string) {
		lines := strings.Split(text, "\n")
		for i := range lines {
			if item, _ := bulletAt(lines, i); item != "" && utf8.RuneCountInString(item) <= maxRule && len(rules) < maxOwnRules {
				rules = append(rules, item)
			}
		}
	}
	if f, err := openRepoRules(owner+"/"+name, 0); err == nil {
		add(htmlComment.ReplaceAllString(f.now, ""))
	}
	if f, err := openSkill(); err == nil {
		add(ownSection(htmlComment.ReplaceAllString(f.now, "")))
	}
	return rules
}

// ownSection is what skill holds under the heading of ownRules, up to the next
// heading of its level or above.
func ownSection(skill string) string {
	heading, _, _ := strings.Cut(ownRules, "\n")
	lines := strings.Split(skill, "\n")
	from := slices.IndexFunc(lines, func(l string) bool { return strings.TrimSpace(l) == heading })
	if from < 0 {
		return ""
	}
	lines = lines[from+1:]
	if to := slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "# ") || strings.HasPrefix(l, "## ") }); to >= 0 {
		lines = lines[:to]
	}
	return strings.Join(lines, "\n")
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
	path := f.path
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real // write through the Reviewer's link, not over it
	}
	return store.WriteFile(path, []byte(f.text))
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
	for i := range lines {
		if item, end := bulletAt(lines, i); strings.HasPrefix(lines[i], "- ") && item == want {
			return i, end
		}
	}
	return -1, -1
}

// newBlock starts a line that Markdown never reads as more of the item above.
var newBlock = regexp.MustCompile("^(#{1,6}(\\s|$)|[-*+]\\s|1[.)]\\s|>|<!--|```|~~~|(-{3,}|\\*{3,}|_{3,})\\s*$)")

// bulletAt is the list item that starts at lines[i], on one line, and the
// line after it, or 0 when none starts there. As in Markdown, the item goes on
// over indented lines, also after a blank one, and over plain text right below.
func bulletAt(lines []string, i int) (item string, end int) {
	l := lines[i]
	if !strings.HasPrefix(l, "- ") && !strings.HasPrefix(l, "* ") {
		return "", 0
	}
	item, end = l[2:], i+1
	for j := end; j < len(lines); j++ {
		l := lines[j]
		if strings.TrimSpace(l) == "" {
			continue
		}
		indented := l[0] == ' ' || l[0] == '\t'
		if !indented && (j > end || newBlock.MatchString(l)) {
			break
		}
		item += " " + l
		end = j + 1
	}
	return oneLine(item), end
}

// has reports whether the list item text is in f, which may be nil.
func (f *ruleFile) has(text string) bool {
	if f == nil {
		return false
	}
	from, _ := findBullet(strings.Split(f.text, "\n"), text)
	return from >= 0
}

// learnRepo is a repository to learn from.
type learnRepo struct {
	github.RepoInfo
	names []string // each name it goes by here: FullName, and what a clone or --repo calls it
}

// ownComments are the Reviewer's own words in cs, the comments GitHub has of
// theirs in repo: without those that began as an r3 Finding, by records, or by
// a PR's Review History for Reviews older than that.
func ownComments(repository learnRepo, records []ReviewRecord, cs []github.MyComment) []github.MyComment {
	history := map[int][]agent.Outcome{}
	return slices.DeleteFunc(slices.Clone(cs), func(c github.MyComment) bool {
		if BeganInR3(records, c.ReviewID, c.Path, c.Body) {
			return true
		}
		if _, ok := history[c.PR]; !ok {
			history[c.PR] = nil
			for _, n := range repository.names {
				owner, name, _ := strings.Cut(n, "/")
				history[c.PR] = append(history[c.PR], ReviewHistory(&repo.Repo{Owner: owner, Name: name}, c.PR)...)
			}
		}
		return slices.ContainsFunc(history[c.PR], func(o agent.Outcome) bool {
			t := plainText(o.Text)
			return t != "" && strings.Contains(plainText(c.Body), t)
		})
	})
}

// learnRepos looks up the repositories to learn from: the one of clone, which
// may be nil, and extra.
func learnRepos(clone *repo.Repo, extra []string) (repos []learnRepo, err error) {
	var names []string
	if clone != nil {
		names = append(names, clone.Owner+"/"+clone.Name)
	}
	for _, n := range append(names, extra...) {
		owner, name, _ := strings.Cut(n, "/")
		if !repo.ValidName(owner) || !repo.ValidName(name) {
			return nil, fmt.Errorf("--repo wants owner/name, not %q", n)
		}
		info, err := github.FindRepo(owner, name)
		if err != nil {
			return nil, fmt.Errorf("looking up %s: %w", n, err)
		}
		i := slices.IndexFunc(repos, func(r learnRepo) bool { return r.ID == info.ID })
		if i < 0 {
			i = len(repos)
			repos = append(repos, learnRepo{info, []string{info.FullName}})
		}
		if !slices.Contains(repos[i].names, n) {
			repos[i].names = append(repos[i].names, n)
		}
	}
	if len(repos) == 0 {
		return nil, errors.New("no repository to learn from. Run r3 learn inside a clone of a GitHub repository, or name one with --repo owner/name")
	}
	return repos, nil
}

// Learn drafts the Reviewer's Review Skill from their past review comments in
// the repository of the clone at dir and in extra, or proposes Lessons on the
// one they have. It asks on in and out, and writes nothing without a yes.
func Learn(ctx context.Context, in io.Reader, out io.Writer, dir string, extra []string, o Options) error {
	if err := github.Check(); err != nil {
		return err
	}
	if err := agent.CheckClaude(); err != nil {
		return err
	}
	clone, err := OpenRepo(dir)
	if err != nil {
		clone = nil // --repo may name one
	}
	repos, err := learnRepos(clone, extra)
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
	changed, err := propose(newConsole(ctx, in, out), skill, repos, o)
	if ctx.Err() != nil {
		return errStopped
	}
	if err != nil {
		return err
	}
	if len(changed) == 0 {
		fmt.Fprintln(out, "\nNothing was changed.")
		return rememberNames(repos)
	}
	fmt.Fprintln(out)
	for _, f := range changed {
		if err := f.save(); err != nil {
			return err
		}
		fmt.Fprintf(out, "Wrote %s\n", f.path)
	}
	fmt.Fprintln(out, "Edit it as you like.", howToRun(clone))
	fmt.Fprintf(out, "When you have written more review comments, run r3 learn again for new Lessons. It needs %d in all.\nEvery version is kept in:\n  %s\n", minComments, changed[0].versions)
	return rememberNames(repos)
}

// howToRun says how to review with the Review Skill in clone, which may be nil.
func howToRun(clone *repo.Repo) string {
	// A PR reads the repository's Presets from its base; the clone's HEAD is
	// close enough to warn by.
	p, _ := PresetFor(clone, repo.Worktree{Base: "HEAD"}, "mine")
	if p.Source != "built-in" && !slices.Contains(agent.SkillRefs(p.Text), agent.ReviewSkill) {
		whose := "You have a Preset of your own called mine"
		if p.Source == "repo" {
			whose = "This repository has a Preset of its own called mine"
		}
		return whose + ", and it wins over r3's. Name /" + agent.ReviewSkill + " in a Preset to review with your Review Skill."
	}
	return "To review a PR with it, open the PR in r3, press A and start the Preset mine."
}

// propose finds the Reviewer's comments in repos, has claude learn from them,
// and returns the files the Reviewer agrees to write.
func propose(con console, skill *ruleFile, repos []learnRepo, o Options) (changed []*ruleFile, err error) {
	out := con.out
	me, err := github.Me()
	if err != nil {
		return nil, err
	}
	records, err := ReviewRecords()
	if err != nil {
		return nil, err
	}
	fmt.Fprintln(out, "Reading your review comments of the last 12 months on GitHub…")
	files := map[string]*ruleFile{} // those that exist: see lessons
	if skill.now != "" {
		files[""] = skill
	}
	people := map[string]bool{me: true}
	type found struct {
		github.MyComment
		repo string
	}
	var past []found
	for _, r := range repos {
		all, err := github.MyReviewComments(r.FullName, me, time.Now().AddDate(-1, 0, 0))
		if err != nil {
			return nil, fmt.Errorf("reading your comments in %s: %w", r.FullName, err)
		}
		all = slices.DeleteFunc(all, func(c github.MyComment) bool { return ownWords(c.Body) == "" })
		own := ownComments(r, records, all)
		prs := map[int]bool{}
		for _, c := range own {
			past = append(past, found{c, r.FullName})
			prs[c.PR] = true
			if c.Author != "" { // else the account is gone
				people[c.Author] = true
			}
		}
		private := ""
		if r.Private {
			private = " (private)"
		}
		fmt.Fprintf(out, "  %s%s: %s on %s", r.FullName, private, count(len(own), "comment"), count(len(prs), "PR"))
		if n := len(all) - len(own); n > 0 {
			fmt.Fprintf(out, " (%d more began as r3 Findings, so r3 leaves them out)", n)
		}
		fmt.Fprintln(out)
		f, err := openRepoRules(r.FullName, r.ID)
		if err != nil {
			return nil, err
		}
		if f.now != "" {
			files[r.FullName] = f
		}
	}

	if len(past) < minComments {
		fmt.Fprintf(out, "\nThat is too few to learn from: r3 needs %d. It sent nothing to claude.\nIf you review in other repositories too, add them: r3 learn --repo owner/name\n", minComments)
		if skill.now != "" {
			fmt.Fprintf(out, "Your Review Skill stays as it is. You can edit it yourself: %s\n", skill.path)
			return nil, nil
		}
		return askInstead(con, skill)
	}
	slices.SortStableFunc(past, func(a, b found) int { return b.Time.Compare(a.Time) })
	comments := make([]agent.PastComment, len(past))
	for i, c := range past {
		comments[i] = agent.PastComment{Repo: c.repo, PR: c.PR, Time: c.Time, Path: c.Path, Hunk: c.Hunk, Body: c.Body}
	}
	model := agent.ResolveModel(o.Provider, o.Model)
	if agent.Provider(model).Name != "claude" {
		model = "" // only claude runs without tools and with a login of its own
	}
	var more strings.Builder
	if skill.now == "" {
		more.WriteString("\nThis is the first draft of this reviewer's skill: only add rules, and leave replaces empty.\n")
	}
	for _, r := range repos {
		if f := files[r.FullName]; f != nil {
			fmt.Fprintf(&more, "\nThe rules for %s now:\n\n%s", r.FullName, f.now)
		}
	}
	job, sent := agent.LearnJob(model, o.Effort, os.TempDir(), skill.text, more.String(), minEvidence, maxGeneral, maxPerRepo, comments)
	if sent == 0 {
		return nil, errors.New("your Review Skill and rules are so long that no comment fits next to them. Shorten them, then run r3 learn again")
	}
	what := "These comments go"
	if left := len(comments) - sent; left > 0 {
		what = fmt.Sprintf("The %d oldest do not fit in one run, so r3 leaves them out. The other comments go", left)
	}
	fmt.Fprintf(out, `
%s to claude (%s), under your own login. With them go the lines of code they are on, repository names, file paths, PR numbers, the month of each comment, and your Review Skill and rules as they are now.
`, what, agent.ProviderLabel(model))
	if ok, err := con.yes("Send them?"); err != nil || !ok {
		if err == nil {
			fmt.Fprintln(out, "Nothing was sent.")
		}
		return nil, err
	}
	fmt.Fprintln(out, "\nLooking for your habits. This can take a few minutes…")
	var res agent.LearnResult
	if err := agent.Run(con.ctx, job, &res); err != nil {
		return nil, err
	}
	byFile, why := lessons(res.Rules, comments[:sent], repos, people, files)
	if len(why) > 0 {
		fmt.Fprintf(out, "\nr3 dropped %s:\n", count(len(why), "proposed rule"))
		for _, w := range why {
			fmt.Fprintln(out, "  -", w)
		}
	}
	if len(byFile[""]) == 0 && skill.now == "" {
		fmt.Fprintln(out, "\nNo general habit has enough of your comments behind it yet.")
		if changed, err = askInstead(con, skill); err != nil {
			return nil, err
		}
	} else if len(byFile) == 0 {
		fmt.Fprintln(out, "\nNothing new to learn.")
	}
	for _, r := range slices.Concat([]learnRepo{{}}, repos) { // the skill first
		ls := byFile[r.FullName]
		if len(ls) == 0 {
			continue
		}
		f := skill
		if r.FullName != "" {
			if f, err = openRepoRules(r.FullName, r.ID); err != nil {
				return nil, err
			}
		}
		review := reviewLessons
		if f.now == "" {
			review = reviewDraft
		}
		ok, err := review(con, f, ls)
		if err != nil {
			return nil, err
		}
		if ok {
			changed = append(changed, f)
		}
	}
	return changed, nil
}

func count(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

// reviewDraft shows the whole file f would become with the rules of ls added,
// and asks once.
func reviewDraft(con console, f *ruleFile, ls []lesson) (bool, error) {
	for _, l := range ls {
		f.text, _ = l.apply(f.text, f.section) // adding always works
	}
	fmt.Fprintf(con.out, "\nr3 proposes this file:\n  %s\n\n%s\n", f.path, indent(f.text))
	if f.section != "" {
		fmt.Fprint(con.out, "It is r3's standard Review Skill, with yours at the end under My own rules.\n\n")
	}
	if len(ls[0].comments) > 0 {
		fmt.Fprintln(con.out, "Your comments behind each rule:")
		for _, l := range ls {
			fmt.Fprintf(con.out, "\n  %s\n", l.rule)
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
		fmt.Fprintf(con.out, "\nLesson %d of %d, for this file:\n  %s\n\n%s\nYour comments behind it:\n", i+1, len(ls), f.path, indent(diff(f.text, text)))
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
		fmt.Fprintf(out, "    %s %s: %s\n", ref(c), cmp.Or(oneLine(c.Path), "(summary)"), short(ownWords(c.Body)))
	}
}

// short is the start of s on one line, and says so when it is cut.
func short(s string) string {
	r := []rune(oneLine(s))
	if len(r) > 160 {
		return string(r[:160]) + "… [cut]"
	}
	return string(r)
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
			b2.WriteString(mark + strings.TrimPrefix(l, "- ") + "\n") // the bullet reads as a removal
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
// answers to questions, and returns it if they agree to it.
func askInstead(con console, f *ruleFile) ([]*ruleFile, error) {
	fmt.Fprintln(con.out, "\nInstead, r3 starts from its standard Review Skill and five short questions.\nPress enter to keep the answer in brackets.")
	var ls []lesson
	for i, q := range questions {
		fmt.Fprintf(con.out, "\n%d. %s\n   [%s]\n", i+1, q.ask, q.def)
		for {
			a, err := con.ask("   > ")
			if err != nil {
				return nil, err
			}
			a = cmp.Or(oneLine(a), q.def)
			if why := unwritable(a); why != "" {
				fmt.Fprintf(con.out, "   r3 cannot write that down: %s. Try other words.\n", why)
				continue
			}
			ls = append(ls, lesson{rule: q.label + ": " + a})
			break
		}
	}
	if ok, err := reviewDraft(con, f, ls); err != nil || !ok {
		return nil, err
	}
	return []*ruleFile{f}, nil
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
	mine := skill.now != "" && last != ""
	if skill.now != "" && !mine {
		fmt.Fprintf(out, "r3 has no record of writing %s, so it leaves that file. Delete it yourself if you no longer want it.\n", skill.path)
	}
	if _, err := os.Stat(learned); errors.Is(err, os.ErrNotExist) {
		fmt.Fprintln(out, "r3 has nothing else on what it learned, so there is nothing to forget.")
		return nil
	}
	fmt.Fprintln(out, "This deletes:")
	if mine {
		note := ""
		if fi, err := os.Lstat(skill.path); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			real, _ := filepath.EvalSymlinks(skill.path)
			note = " (a link; the file it points to stays: " + real + ")"
		}
		if skill.now != last {
			note += " (you edited it since r3 last wrote it)"
		}
		fmt.Fprintf(out, "  %s%s\n", skill.path, note)
	}
	repoFiles, _ := filepath.Glob(filepath.Join(learned, "*", "*.md"))
	for _, p := range repoFiles {
		fmt.Fprintln(out, " ", p)
	}
	fmt.Fprintf(out, "  %s, with every version r3 wrote\n", learned)
	ok, err := newConsole(ctx, in, out).yes("Delete them?")
	if err != nil {
		return err
	}
	if !ok {
		fmt.Fprintln(out, "Nothing was deleted.")
		return nil
	}
	if mine {
		if err := os.Remove(skill.path); err != nil { // never what a link points to: r3 may not have written that
			return err
		}
		// The folder stays when it is a link, or holds files of the Reviewer's own.
		if fi, err := os.Lstat(filepath.Dir(skill.path)); err == nil && fi.IsDir() {
			os.Remove(filepath.Dir(skill.path))
		}
	}
	if err := os.RemoveAll(learned); err != nil {
		return err
	}
	fmt.Fprintln(out, "Forgotten. The Preset mine uses r3's standard Review Skill again.")
	return nil
}
