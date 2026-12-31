package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
	"github.com/mpangrazzi/r3/internal/store"
)

// Presets are kept as Markdown files, one per Preset, in the State root.
func presetsDir() (string, error) { return store.State("presets") }

var presetName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// PresetInfo is a Preset resolved from user State, .r3/presets on the trusted
// base commit, or shipped defaults.
type PresetInfo struct {
	Name   string
	Source string // "user", "repo", or "built-in"
	Text   string
}

const (
	repoPresetsDir = ".r3/presets"
	maxRepoPresets = 64
	maxPresetBytes = 64 << 10
)

func trustedPresetRev(r *repo.Repo, wt repo.Worktree) string {
	if r == nil {
		return ""
	}
	return wt.Base
}

func repoPresets(r *repo.Repo, wt repo.Worktree) map[string]string {
	rev := trustedPresetRev(r, wt)
	if rev == "" {
		return nil
	}
	files, err := r.ReadTreeFiles(rev, repoPresetsDir, maxRepoPresets, maxPresetBytes, func(file string) bool {
		name, ok := strings.CutSuffix(file, ".md")
		return ok && presetName.MatchString(name)
	})
	if err != nil {
		return nil
	}
	out := make(map[string]string, len(files))
	for file, body := range files {
		name, ok := strings.CutSuffix(file, ".md")
		if !ok || !presetName.MatchString(name) {
			continue
		}
		if text := strings.TrimSpace(string(body)); text != "" {
			out[name] = text
		}
	}
	return out
}

// PresetsFor lists available Presets for r and wt sorted by name.
// Precedence is user State, then repo .r3/presets, then shipped defaults.
func PresetsFor(r *repo.Repo, wt repo.Worktree) []PresetInfo {
	byName := make(map[string]PresetInfo, len(agent.DefaultPresets))
	for name, text := range agent.DefaultPresets {
		byName[name] = PresetInfo{Name: name, Source: "built-in", Text: text}
	}
	for name, text := range repoPresets(r, wt) {
		byName[name] = PresetInfo{Name: name, Source: "repo", Text: text}
	}
	if dir, err := presetsDir(); err == nil {
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			name, ok := strings.CutSuffix(e.Name(), ".md")
			if !ok || !presetName.MatchString(name) || e.IsDir() {
				continue
			}
			if b, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil {
				if text := strings.TrimSpace(string(b)); text != "" {
					byName[name] = PresetInfo{Name: name, Source: "user", Text: text}
				}
			}
		}
	}
	out := slices.Collect(maps.Values(byName))
	slices.SortFunc(out, func(a, b PresetInfo) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

// PresetFor resolves Preset name for r and wt with the same precedence as
// PresetsFor.
func PresetFor(r *repo.Repo, wt repo.Worktree, name string) (PresetInfo, bool) {
	if !presetName.MatchString(name) {
		return PresetInfo{}, false
	}
	if text := loadText("", "presets", name+".md"); text != "" {
		return PresetInfo{Name: name, Source: "user", Text: text}, true
	}
	if text := repoPresets(r, wt)[name]; text != "" {
		return PresetInfo{Name: name, Source: "repo", Text: text}, true
	}
	if text := agent.DefaultPresets[name]; text != "" {
		return PresetInfo{Name: name, Source: "built-in", Text: text}, true
	}
	return PresetInfo{}, false
}

// PresetFileFor returns the user State file for Preset name, seeding it from
// the active repo or built-in Preset when missing so editing never mutates the
// repository working tree.
func PresetFileFor(r *repo.Repo, wt repo.Worktree, name string) (string, error) {
	if !presetName.MatchString(name) {
		return "", fmt.Errorf("a Preset name is lowercase letters, digits, - and _: %q", name)
	}
	dir, err := presetsDir()
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name+".md")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	def := "Describe how the agent should review this PR. Name skills as /name.\n"
	if p, ok := PresetFor(r, wt, name); ok {
		def = p.Text + "\n"
	}
	return seed(path, def)
}

// CommentStyleFile is the file that holds the comment style, seeded from
// the default.
func CommentStyleFile() (string, error) {
	path, err := store.State("comment-style.md")
	if err != nil {
		return "", err
	}
	return seed(path, agent.DefaultCommentStyle+"\n")
}

func seed(path, text string) (string, error) {
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	return path, os.WriteFile(path, []byte(text), 0o644)
}

// loadText is the trimmed file at parts under the State root, or def when it
// is missing or blank.
func loadText(def string, parts ...string) string {
	if path, err := store.State(parts...); err == nil {
		if b, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(b)) != "" {
			return strings.TrimSpace(string(b))
		}
	}
	return def
}

// AgentSession is an Agent Session r3 started, with the PR and Preset its
// worktree's name records.
type AgentSession struct {
	agent.Session
	PR       int
	Preset   string
	Progress agent.Progress
}

// StartAgentSession checks pr's head out into a new worktree of its own and
// starts Preset preset there as a background claude session, with note, the
// Reviewer's instructions for this PR only, after it. wt is the PR worktree,
// already fetched.
func StartAgentSession(r *repo.Repo, pr github.PR, wt repo.Worktree, preset, note string) (AgentSession, error) {
	p, ok := PresetFor(r, wt, preset)
	if !ok || p.Text == "" {
		return AgentSession{}, fmt.Errorf("no Preset %q", preset)
	}
	text := p.Text + RepoRules(r, p.Text)
	if note != "" {
		text += "\n\nFor this PR, the reviewer adds:\n" + note
	}
	dir, err := r.SessionDir(pr.Number, preset)
	if err != nil {
		return AgentSession{}, err
	}
	if _, err := r.AddScratch(dir, wt, nil); err != nil {
		os.Remove(dir)
		return AgentSession{}, err
	}
	name := fmt.Sprintf("r3 %s/%s#%d %s · %s", r.Owner, r.Name, pr.Number, preset, pr.Title)
	id, err := agent.StartSession(dir, name, agent.SessionPrompt(r.Owner+"/"+r.Name, pr.Number, pr.Title, wt.Head, wt.Base, text, ReviewHistory(r, pr.Number)))
	if err != nil {
		r.RemoveScratch(dir)
		return AgentSession{}, err
	}
	return AgentSession{Session: agent.Session{ID: id, Cwd: dir, State: "starting"}, PR: pr.Number, Preset: preset}, nil
}

// AgentSessions lists the Agent Sessions r3 started in this clone, by PR,
// newest first.
func AgentSessions(r *repo.Repo) (map[int][]AgentSession, error) {
	all, err := agent.Sessions()
	if err != nil {
		return nil, err
	}
	out := map[int][]AgentSession{}
	for _, s := range all {
		if n, preset, ok := r.SessionOf(s.Cwd); ok {
			out[n] = append(out[n], AgentSession{Session: s, PR: n, Preset: preset, Progress: s.Progress()})
		}
	}
	for _, ss := range out {
		slices.SortFunc(ss, func(a, b AgentSession) int { return cmp.Compare(b.StartedAt, a.StartedAt) })
	}
	return out, nil
}

// RemovalLoses says what removing s loses beyond the session itself: the
// commits and changes in its worktree that no ref has, or "".
func RemovalLoses(s AgentSession) (string, error) {
	if _, err := os.Stat(s.Cwd); err != nil {
		return "", nil
	}
	return repo.LocalWork(s.Cwd)
}

// RemoveAgentSession removes s for good: it stops it, takes it off `claude
// agents`, deletes its conversation and task list, its worktree and r3's
// cache of its Findings. It refuses a directory that is not one of r3's
// session worktrees, so it never deletes the clone's own Claude Code data.
func RemoveAgentSession(r *repo.Repo, s AgentSession) error {
	if _, _, ok := r.SessionOf(s.Cwd); !ok {
		return fmt.Errorf("%s is not an Agent Session worktree of this clone", s.Cwd)
	}
	if err := agent.RemoveSession(s.Session); err != nil {
		return err
	}
	if path, err := reviewPath(r, s.PR, s.ID); err == nil {
		os.Remove(path)
	}
	return r.RemoveScratch(s.Cwd)
}

// SessionReview is what an Agent Session found, read from a fork of it and
// cached per session: Findings anchored to the PR head, each worded as a
// comment in the Reviewer's comment style, and a summary of the rest.
type SessionReview struct {
	ID       string          `json:"id"` // the session's short id
	PR       int             `json:"pr"`
	Head     string          `json:"head,omitempty"` // the PR head whose lines the Findings are on; missing from an older r3
	Preset   string          `json:"preset"`
	Summary  string          `json:"summary"`
	Findings []agent.Finding `json:"findings"`
	// Proposed are the Findings as the session worded them, before the
	// Reviewer changed any; missing in a review cached by an older r3.
	Proposed []agent.Finding `json:"proposed,omitempty"`
	// What the Reviewer made of each Finding, by index: Decisions holds
	// comment, fix or skip; Asked the ones the session was asked to fix;
	// Sent the ones sent on as a Draft Comment or a fix to deliver.
	Decisions   map[int]string `json:"decisions,omitempty"`
	Asked       map[int]bool   `json:"asked,omitempty"`
	Sent        map[int]bool   `json:"sent,omitempty"`
	SummarySent bool           `json:"summarySent,omitempty"`
}

// SaveReview stores rv, the Reviewer's Decisions included, and brings the
// PR's Review History up to date with what was done with its Findings.
func SaveReview(r *repo.Repo, rv SessionReview) error {
	path, err := reviewPath(r, rv.PR, rv.ID)
	if err != nil {
		return err
	}
	if err := store.WriteJSON(path, rv); err != nil {
		return err
	}
	hpath, err := historyPath(r, rv.PR)
	if err != nil {
		return err
	}
	h := slices.DeleteFunc(ReviewHistory(r, rv.PR), func(o agent.Outcome) bool { id, _ := SessionOfFinding(o.Finding); return id == rv.ID })
	for i, f := range rv.Findings {
		did := ""
		switch d := rv.Decisions[i]; {
		case d == "skip":
			did = "skipped"
		case rv.Sent[i] && d == "fix":
			did = "fixed"
		case rv.Sent[i]:
			did = "commented"
		default:
			continue
		}
		h = append(h, agent.Outcome{Finding: f, Did: did})
	}
	return store.WriteJSON(hpath, h)
}

// ReviewHistory is PR n's Review History, oldest session first. It is kept
// in the State root, so removing a session leaves it.
func ReviewHistory(r *repo.Repo, n int) []agent.Outcome {
	var h []agent.Outcome
	if path, err := historyPath(r, n); err == nil {
		store.ReadJSON(path, &h)
	}
	return h
}

func historyPath(r *repo.Repo, n int) (string, error) {
	return store.State("history", r.Owner, r.Name, strconv.Itoa(n)+".json")
}

var fixSubject = regexp.MustCompile(`^Fix (\d+): `)

// FixFor is the session commit that fixes Finding n (1-based), by the
// "Fix N: " its subject starts with.
func FixFor(fixes []repo.Fix, n int) (repo.Fix, bool) {
	for _, f := range fixes {
		if m := fixSubject.FindStringSubmatch(f.Subject); m != nil && m[1] == strconv.Itoa(n) {
			return f, true
		}
	}
	return repo.Fix{}, false
}

// findingsLabel tags the Findings of session id in the Insight drawer.
const findingsLabel = "Agent Session "

// SessionOfFinding is the short id of the session f came from, if any.
func SessionOfFinding(f agent.Finding) (string, bool) {
	return strings.CutPrefix(f.Insight, findingsLabel)
}

func reviewPath(r *repo.Repo, n int, id string) (string, error) {
	return store.Cache("sessions", r.Owner, r.Name, strconv.Itoa(n), id+".json")
}

// CachedReviews are the SessionReviews read for PR n so far.
func CachedReviews(r *repo.Repo, n int) []SessionReview {
	dir, err := store.Cache("sessions", r.Owner, r.Name, strconv.Itoa(n))
	if err != nil {
		return nil
	}
	es, _ := os.ReadDir(dir)
	var out []SessionReview
	for _, e := range es {
		var rv SessionReview
		if strings.HasSuffix(e.Name(), ".json") && store.ReadJSON(filepath.Join(dir, e.Name()), &rv) == nil {
			out = append(out, rv)
		}
	}
	return out
}

// ReviewOf is s's SessionReview: from the cache, else from a fork of s,
// which costs a model run. wt is the PR worktree at the PR head.
func ReviewOf(ctx context.Context, r *repo.Repo, wt repo.Worktree, s AgentSession) (SessionReview, error) {
	path, err := reviewPath(r, s.PR, s.ID)
	if err != nil {
		return SessionReview{}, err
	}
	rv := SessionReview{ID: s.ID, PR: s.PR, Preset: s.Preset}
	if store.ReadJSON(path, &rv) == nil {
		return rv, nil
	}
	if s.SessionID == "" {
		return rv, errors.New("the session has not started yet")
	}
	diff, err := r.Diff(wt)
	if err != nil {
		return rv, err
	}
	files, err := analysis.DiffLines(diff)
	if err != nil {
		return rv, err
	}
	var res agent.FindingsResult
	if err := agent.Run(ctx, agent.FindingsJob(s.Session, wt.Path, lineRanges(files), CommentStyle()), &res); err != nil {
		return rv, err
	}
	for _, f := range res.Findings {
		if c := strings.TrimSpace(f.Comment); c != "" {
			rv.Findings = append(rv.Findings, agent.Finding{Insight: findingsLabel + s.ID, File: f.File, Line: f.Line, Text: c})
		}
	}
	rv.Findings, rv.Head = agent.Anchor(wt.Path, rv.Findings), wt.Head
	rv.Proposed = slices.Clone(rv.Findings)
	rv.Summary = strings.TrimSpace(res.Summary)
	return rv, store.WriteJSON(path, rv)
}

// Origin is the Origin of rv's Finding i.
func (rv SessionReview) Origin(i int) Origin {
	f := rv.Findings[i]
	if i < len(rv.Proposed) {
		f = rv.Proposed[i]
	}
	return Origin{f, rv.Preset}
}

// outcomes are what the Decisions on rv's Findings say became of them. A Fix
// sent on is fixed, as in the Review History, even if its Edit is discarded
// later. A comment sent on is skipped unless the Review carries it.
func (rv SessionReview) outcomes() []FindingOutcome {
	var out []FindingOutcome
	for i, f := range rv.Findings {
		o := FindingOutcome{rv.Origin(i), Unseen}
		switch {
		case rv.Decisions[i] == "fix" && rv.Sent[i]:
			o.Did = Fixed
		case (rv.Decisions[i] == "fix" || rv.Decisions[i] == "comment") && !rv.Sent[i]:
			o.Did = Marked
		case rv.Decisions[i] != "" || f.Text != o.Text:
			o.Did = Skipped
		}
		out = append(out, o)
	}
	return out
}

// Ready are rv's Findings decided and not sent yet, by index: those to
// comment on, and those to fix whose Fix is among fixes.
func (rv SessionReview) Ready(fixes []repo.Fix) (comment, fix []int) {
	for i := range rv.Findings {
		switch {
		case rv.Sent[i]:
		case rv.Decisions[i] == "comment":
			comment = append(comment, i)
		case rv.Decisions[i] == "fix":
			if _, ok := FixFor(fixes, i+1); ok {
				fix = append(fix, i)
			}
		}
	}
	return comment, fix
}

// ToFix are the Findings decided fix that the session has not been asked
// to fix yet, by index.
func (rv SessionReview) ToFix() []int {
	var out []int
	for i := range rv.Findings {
		if rv.Decisions[i] == "fix" && !rv.Asked[i] && !rv.Sent[i] {
			out = append(out, i)
		}
	}
	return out
}

// Sent is what SendSession sent on: Draft Comments and the text for the
// Review's summary, and the Fixes it applied to the PR worktree.
type Sent struct {
	Comments    []DraftComment
	Summary     string
	SummaryFrom []Origin
	Fixes       []SentFix
}

// SentFix is one Fix applied to the PR worktree, with the Finding it fixes.
type SentFix struct {
	Finding agent.Finding
	Origin  Origin
	Fix     repo.Fix
}

// SendSession sends what rv has decided and Ready: the Findings to comment
// on become Draft Comments, with rv's summary the first time, and each Fix
// among fixes is applied to wt, the PR worktree, in order. It stops at the
// first Fix that does not apply, with an error; what was sent before stays
// sent. It returns rv with what was sent marked, saved, and the Review
// History brought up to date.
func SendSession(r *repo.Repo, wt repo.Worktree, rv SessionReview, fixes []repo.Fix) (SessionReview, Sent, error) {
	comment, fix := rv.Ready(fixes)
	rv.Sent = maps.Clone(rv.Sent) // rv's maps are the caller's too
	if rv.Sent == nil {
		rv.Sent = map[int]bool{}
	}
	var sent Sent
	if len(comment) > 0 {
		var err error
		if sent, err = draftComments(r, wt, rv, comment); err != nil {
			return rv, sent, fmt.Errorf("drafting comments: %w", err)
		}
		for _, i := range comment {
			rv.Sent[i] = true
		}
		rv.SummarySent = rv.SummarySent || sent.Summary != ""
	}
	var err error
	for _, i := range fix {
		fx, _ := FixFor(fixes, i+1)
		if err = r.Apply(wt, fx.Patch); err != nil {
			err = fmt.Errorf("the Fix for Finding %d does not apply to the PR as it is now: %w", i+1, err)
			break
		}
		rv.Sent[i] = true
		sent.Fixes = append(sent.Fixes, SentFix{rv.Findings[i], rv.Origin(i), fx})
	}
	return rv, sent, errors.Join(err, SaveReview(r, rv))
}

// draftComments drafts rv's Findings at idx: each one whose line GitHub shows
// in wt's diff, wherever it moved since, becomes a Draft Comment, and the
// others join the text for the Review's summary, after rv's own summary the
// first time.
func draftComments(r *repo.Repo, wt repo.Worktree, rv SessionReview, idx []int) (Sent, error) {
	var found Draft
	for _, i := range idx {
		f := rv.Findings[i]
		// Lost until Reanchor finds its line in the diff.
		found.Comments = append(found.Comments, DraftComment{Path: f.File, Side: "RIGHT", Line: f.Line, Body: f.Text,
			Head: cmp.Or(rv.Head, wt.Head), Base: wt.Base, Lost: true})
	}
	found, err := Reanchor(r, wt, found)
	if err != nil {
		return Sent{}, err
	}
	var s Sent
	var rest []string
	if rv.Summary != "" && !rv.SummarySent {
		rest = append(rest, rv.Summary)
		s.SummaryFrom = append(s.SummaryFrom, Origin{agent.Finding{Insight: findingsLabel + rv.ID, Text: rv.Summary}, rv.Preset})
	}
	for k, i := range idx {
		f, o := rv.Findings[i], rv.Origin(i)
		if c := found.Comments[k]; !c.Lost {
			c.Origin = &o
			s.Comments = append(s.Comments, c)
		} else {
			rest = append(rest, summaryAnchor(f)+f.Text)
			s.SummaryFrom = append(s.SummaryFrom, o)
		}
	}
	s.Summary = strings.Join(rest, "\n\n")
	return s, nil
}

// summaryAnchor starts f's text in a Review's summary.
func summaryAnchor(f agent.Finding) string {
	return fmt.Sprintf("%s:%d: ", cmp.Or(f.File, "(no file)"), f.Line)
}

// FixInstructionsFile is the file that holds how sessions fix Findings,
// seeded from the default.
func FixInstructionsFile() (string, error) {
	path, err := store.State("fix-instructions.md")
	if err != nil {
		return "", err
	}
	return seed(path, agent.DefaultFixInstructions+"\n")
}

// CommentStyle is the Reviewer's comment style.
func CommentStyle() string { return loadText(agent.DefaultCommentStyle, "comment-style.md") }

// FixInstructions are the Reviewer's fix instructions.
func FixInstructions() string { return loadText(agent.DefaultFixInstructions, "fix-instructions.md") }

// FixFindings resumes s in the background to fix fs, numbered nums, by the
// Reviewer's fix instructions. Its fixes become commits in its worktree,
// one per Finding (see repo.Fixes and FixFor).
func FixFindings(s AgentSession, nums []int, fs []agent.Finding) error {
	if len(fs) == 0 {
		return errors.New("no Findings to fix")
	}
	return agent.ResumeSession(s.Session, agent.FixPrompt(FixInstructions(), nums, fs))
}

// lineRanges writes lines as "file: 3-9, 12", one file per line.
func lineRanges(files map[string]analysis.FileLines) string {
	var b strings.Builder
	for _, f := range slices.Sorted(maps.Keys(files)) {
		ns := slices.Sorted(maps.Keys(files[f].Right))
		if len(ns) == 0 {
			continue
		}
		fmt.Fprintf(&b, "%s: ", f)
		for i := 0; i < len(ns); {
			j := i
			for j+1 < len(ns) && ns[j+1] == ns[j]+1 {
				j++
			}
			if i > 0 {
				b.WriteString(", ")
			}
			if i == j {
				fmt.Fprintf(&b, "%d", ns[i])
			} else {
				fmt.Fprintf(&b, "%d-%d", ns[i], ns[j])
			}
			i = j + 1
		}
		b.WriteString("\n")
	}
	return b.String()
}
