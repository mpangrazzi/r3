package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
	"github.com/mpangrazzi/r3/internal/store"
)

// Options are r3's application options.
type Options struct {
	Provider string // --provider: claude, codex, agy, anthropic, openai, deepseek, openrouter, ollama, openai-compat
	Model    string // --model: model name or provider:model (see agent.ResolveModel)
	Effort   string // --effort: claude's effort level, low to max
	Theme    string // --theme: UX + syntax color theme name
	NoLLM    bool   // --no-llm: stay in the deterministic view
}

// LastOpen is a PR as r3 last opened it: its metadata and its worktree.
type LastOpen struct {
	PR github.PR
	WT repo.Worktree
}

var (
	prURL       = regexp.MustCompile(`^https://github\.com/([^/]+)/([^/]+)/pull/(\d+)(?:[/?#].*)?$`)
	prShorthand = regexp.MustCompile(`^([^/\s]+)/([^/\s]+)#(\d+)$`)
)

// ParseRemotePR parses a GitHub PR URL or owner/repo#N shorthand, validating
// owner, name, and PR number at the boundary.
func ParseRemotePR(arg string) (owner, name string, number int, ok bool) {
	m := prURL.FindStringSubmatch(arg)
	if m == nil {
		m = prShorthand.FindStringSubmatch(arg)
	}
	if m == nil {
		return "", "", 0, false
	}
	name = strings.TrimSuffix(m[2], ".git")
	if !repo.ValidName(m[1]) || !repo.ValidName(name) {
		return "", "", 0, false
	}
	n, err := strconv.Atoi(m[3])
	if err != nil || n <= 0 {
		return "", "", 0, false
	}
	return m[1], name, n, true
}

// OpenRepo checks git and locates the clone containing dir.
func OpenRepo(dir string) (*repo.Repo, error) {
	if err := repo.Check(); err != nil {
		return nil, err
	}
	return repo.Find(dir)
}

// ParsePRArg resolves a PR number, GitHub PR URL, or owner/repo#N shorthand
// against r's origin.
func ParsePRArg(r *repo.Repo, arg string) (int, error) {
	if owner, name, n, ok := ParseRemotePR(arg); ok {
		if !strings.EqualFold(owner, r.Owner) || !strings.EqualFold(name, r.Name) {
			return 0, fmt.Errorf("%s is a PR in %s/%s, but this clone's origin is %s/%s", arg, owner, name, r.Owner, r.Name)
		}
		return n, nil
	}
	n, err := strconv.Atoi(arg)
	if err != nil || n <= 0 {
		return 0, errors.New("usage: r3 <number|url|owner/repo#number>")
	}
	return n, nil
}

// PRDescriptionSummary extracts the first meaningful prose paragraph from a
// GitHub PR description, skipping HTML template comments, markdown headings,
// badges, and checklist boilerplate.
func PRDescriptionSummary(body string) string {
	body = WithoutHTMLComments(body)
	var para []string
	for raw := range strings.SplitSeq(body, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			if len(para) > 0 {
				break
			}
			continue
		}
		if strings.HasPrefix(line, "#") || line == "---" || line == "***" ||
			strings.HasPrefix(line, "![") || strings.HasPrefix(line, "- [ ]") || strings.HasPrefix(line, "* [ ]") {
			if len(para) > 0 {
				break
			}
			continue
		}
		line = strings.TrimLeft(line, "-*> ")
		if line != "" {
			para = append(para, line)
		}
	}
	out := strings.Join(para, " ")
	if len(out) > 260 {
		if rs := []rune(out); len(rs) > 260 {
			out = strings.TrimSpace(string(rs[:259])) + "…"
		}
	}
	return out
}

// WithoutHTMLComments drops what GitHub does not show either: a template's
// hints, and the state bots keep in their comments. ponytail: one in a code
// block goes too; parse Markdown if that hides something.
func WithoutHTMLComments(body string) string {
	if !strings.Contains(body, "<!--") {
		return body
	}
	var clean strings.Builder
	clean.Grow(len(body))
	for rest := body; rest != ""; {
		start := strings.Index(rest, "<!--")
		if start < 0 {
			clean.WriteString(rest)
			break
		}
		clean.WriteString(rest[:start])
		after := rest[start+4:]
		_, after0, ok := strings.Cut(after, "-->")
		if !ok {
			break
		}
		rest = after0
	}
	return clean.String()
}

// DefaultGoal builds a deterministic PR goal from title and description when
// the LLM Overview has not completed or is disabled.
func DefaultGoal(title, body string) string {
	title = strings.TrimSpace(title)
	summary := PRDescriptionSummary(body)
	if summary == "" || strings.EqualFold(summary, title) {
		return title
	}
	if title == "" {
		return summary
	}
	return title + " · " + summary
}

// IsCommit reports whether pr represents a local commit (or commit range)
// rather than a GitHub pull request.
func IsCommit(pr github.PR) bool {
	return pr.Number == 0 && pr.HeadSHA != ""
}

// OpenPR resolves the repo and target for arg (a PR number, GitHub PR URL,
// owner/repo#N shorthand, or local git commit ref / base..head range). A URL
// or shorthand for a repo other than dir's clone uses a cached bare clone.
// A cached PR or local commit returns its worktree immediately with no network call.
func OpenPR(dir, arg string) (*repo.Repo, github.PR, repo.Worktree, bool, error) {
	if err := repo.Check(); err != nil {
		return nil, github.PR{}, repo.Worktree{}, false, err
	}
	if owner, name, n, ok := ParseRemotePR(arg); ok {
		r, err := repo.Find(dir)
		if err != nil || !strings.EqualFold(r.Owner, owner) || !strings.EqualFold(r.Name, name) {
			if r, err = repo.OpenCached(owner, name); err != nil {
				return nil, github.PR{}, repo.Worktree{}, false, err
			}
		}
		pr, wt, cached, err := OpenPRNumber(r, n)
		return r, pr, wt, cached, err
	}
	if strings.HasPrefix(arg, "https://github.com/") {
		return nil, github.PR{}, repo.Worktree{}, false, fmt.Errorf("invalid GitHub PR URL %q; expected https://github.com/<owner>/<repo>/pull/<number>", arg)
	}
	r, err := repo.Find(dir)
	if err != nil {
		return nil, github.PR{}, repo.Worktree{}, false, err
	}
	if n, perr := ParsePRArg(r, arg); perr == nil {
		pr, wt, cached, err := OpenPRNumber(r, n)
		if err != nil && len(arg) >= 7 { // an all-digit short SHA, not a PR number
			if pr, wt, cerr := OpenCommitTarget(r, arg); cerr == nil {
				return r, pr, wt, true, nil
			}
		}
		return r, pr, wt, cached, err
	}
	// Try resolving arg as a local git commit or commit range (no gh needed).
	pr, wt, cerr := OpenCommitTarget(r, arg)
	if cerr != nil {
		return nil, github.PR{}, repo.Worktree{}, false, errors.New("usage: r3 <number|url|owner/repo#number|commit>")
	}
	return r, pr, wt, true, nil
}

// fetchPR reads PR n. Only when that fails does it ask gh why, so a
// working setup pays for one call, not an extra auth check.
func fetchPR(r *repo.Repo, n int) (github.PR, error) {
	pr, err := github.FetchPR(r.Owner, r.Name, n)
	if err != nil {
		err = cmp.Or(github.Check(), err)
	}
	return pr, err
}

func LastOpenPath(r *repo.Repo, n int) (string, error) {
	return store.Cache("prs", r.Owner, r.Name, strconv.Itoa(n)+".json")
}

// LoadLastOpen reads PR n as r3 last opened it, if its worktree is still there.
func LoadLastOpen(r *repo.Repo, n int) (LastOpen, bool) {
	var lo LastOpen
	p, err := LastOpenPath(r, n)
	if err != nil || store.ReadJSON(p, &lo) != nil || lo.WT.Path == "" {
		return lo, false
	}
	_, err = os.Stat(lo.WT.Path)
	return lo, err == nil
}

// SaveLastOpen records what was opened.
func SaveLastOpen(r *repo.Repo, pr github.PR, wt repo.Worktree) {
	if p, err := LastOpenPath(r, pr.Number); err == nil {
		wt.Note = ""
		store.WriteJSON(p, LastOpen{pr, wt})
	}
}

// CheckoutPR checks out pr into its cached worktree and records LastOpen.
func CheckoutPR(r *repo.Repo, pr github.PR) (repo.Worktree, error) {
	wt, err := r.Fetch(pr.Number, pr.BaseRef, pr.BaseSHA)
	if err != nil {
		return repo.Worktree{}, err
	}
	return AddWorktree(r, pr, wt)
}

// AddWorktree makes the worktree of a pr whose head was fetched as wt, and
// records LastOpen. A UI shows the diff first: this is the slow half.
func AddWorktree(r *repo.Repo, pr github.PR, wt repo.Worktree) (repo.Worktree, error) {
	wt, err := r.AddWorktree(pr.Number, wt)
	if err == nil {
		SaveLastOpen(r, pr, wt)
	}
	return wt, err
}

// RefreshPR rereads PR metadata, and fetches only when the head moved from
// wt's or the PR was retargeted: otherwise the diff cannot have changed. A wt
// without its Path comes back without one: AddWorktree makes it. One with a
// Path moves here, because Edits in it can refuse to.
func RefreshPR(r *repo.Repo, pr github.PR, wt repo.Worktree) (github.PR, repo.Worktree, error) {
	nextPR, err := fetchPR(r, pr.Number)
	if err != nil {
		return nextPR, wt, err
	}
	if nextPR.HeadSHA != wt.Head || nextPR.BaseRef != pr.BaseRef {
		get := r.Checkout
		if wt.Path == "" {
			get = r.Fetch
		}
		if wt, err = get(nextPR.Number, nextPR.BaseRef, nextPR.BaseSHA); err != nil {
			return nextPR, wt, err
		}
	}
	if wt.Path != "" {
		SaveLastOpen(r, nextPR, wt)
	}
	return nextPR, wt, nil
}

const (
	reviewCacheVersion = 5
	reviewCacheMaxAge  = 7 * 24 * time.Hour
)

type cachedReview struct {
	Version int
	Review  *analysis.Review
}

func reviewCachePath(r *repo.Repo, wt repo.Worktree) (string, error) {
	key := fmt.Sprintf("v%d-%s-%s", reviewCacheVersion, wt.Base, wt.Head)
	return store.Cache("reviews", r.Owner, r.Name, key+".gob")
}

func pruneReviews(r *repo.Repo, maxAge time.Duration) {
	dir, err := store.Cache("reviews", r.Owner, r.Name)
	if err != nil {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	prefix := fmt.Sprintf("v%d-", reviewCacheVersion)
	cutoff := time.Now().Add(-maxAge)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".gob") {
			continue
		}
		stale := !strings.HasPrefix(e.Name(), prefix)
		if !stale {
			if fi, err := e.Info(); err == nil && fi.ModTime().Before(cutoff) {
				stale = true
			}
		}
		if stale {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// Prune removes cached worktrees and LastOpen records of merged/closed PRs,
// keeping keep (the PR currently open) untouched, stale review caches, and
// commit-review worktrees not opened for a day.
func Prune(r *repo.Repo, keep int) {
	r.PruneCommits(24 * time.Hour)
	pruneReviews(r, reviewCacheMaxAge)
	nums, err := r.Cached()
	nums = slices.DeleteFunc(nums, func(n int) bool { return n == keep })
	if err != nil || len(nums) == 0 {
		return
	}
	closed, err := github.NotOpen(r.Owner, r.Name, nums)
	if err != nil {
		return
	}
	var keepPath string
	if lo, ok := LoadLastOpen(r, keep); ok {
		keepPath, _ = reviewCachePath(r, lo.WT)
	}
	r.Prune(closed)
	for _, n := range closed {
		if p, err := LastOpenPath(r, n); err == nil {
			var lo LastOpen
			if store.ReadJSON(p, &lo) == nil && lo.WT.Base != "" && lo.WT.Head != "" {
				if rp, err := reviewCachePath(r, lo.WT); err == nil && rp != keepPath {
					os.Remove(rp)
				}
			}
			os.Remove(p)
		}
	}
}

// SymbolPass completes the two-pass analysis by parsing both sides with tree-sitter
// and closing the shared git cat-file blob reader.
type SymbolPass func() *analysis.Review

// LoadReview returns a cached symbol-level Review with a nil SymbolPass when
// available, or runs the fast hunk-level analysis first and returns a
// SymbolPass that upgrades it and populates the gob cache.
func LoadReview(r *repo.Repo, wt repo.Worktree) (*analysis.Review, SymbolPass, error) {
	var cachePath string
	if wt.Base != "" && wt.Head != "" {
		if p, err := reviewCachePath(r, wt); err == nil {
			cachePath = p
			var cr cachedReview
			if store.ReadGob(cachePath, &cr) == nil && cr.Version == reviewCacheVersion && cr.Review != nil {
				if cr.Review.Changes == nil {
					cr.Review.Changes = map[string]*analysis.Change{}
				}
				return cr.Review, nil, nil
			}
		}
	}
	blobs, err := r.Blobs()
	if err != nil {
		return nil, nil, err
	}
	diff, err := r.Diff(wt)
	if err != nil {
		blobs.Close()
		return nil, nil, err
	}
	parsed, err := analysis.ParseDiff(diff)
	if err != nil {
		blobs.Close()
		return nil, nil, err
	}
	fetch, added := parsed.HeadFiles()
	basePaths, headPaths := parsed.SymbolPaths()
	wantHead := make(map[string]bool, len(headPaths))
	for _, p := range headPaths {
		wantHead[p] = true
	}
	headBlobs := make(map[string][]byte, len(headPaths))
	in := r.NoiseInputFor(wt, blobs, fetch, added, func(p string, body []byte) {
		if wantHead[p] && len(body) <= 1<<20 {
			headBlobs[p] = body
		}
	})
	hunks := parsed.Analyze(in)
	pass := func() *analysis.Review {
		baseBlobs := blobs.GetMany(wt.Base, basePaths)
		var missingHead []string
		for _, p := range headPaths {
			if _, ok := headBlobs[p]; !ok {
				missingHead = append(missingHead, p)
			}
		}
		if len(missingHead) > 0 {
			for p, body := range blobs.GetMany(wt.Head, missingHead) {
				headBlobs[p] = body
			}
		}
		blobs.Close()
		in.Blob = func(side analysis.Side, path string) []byte {
			if side == analysis.Base {
				return baseBlobs[path]
			}
			return headBlobs[path]
		}
		review := parsed.Analyze(in)
		if cachePath != "" {
			_ = store.WriteGob(cachePath, cachedReview{Version: reviewCacheVersion, Review: review})
		}
		return review
	}
	return hunks, pass, nil
}

// OverviewOutput holds the result of an Overview run and its digest coverage.
type OverviewOutput struct {
	Result  agent.OverviewResult
	Omitted int
	Total   int
}

// Settings are the Reviewer's analysis settings, kept in the State root and
// changed with G mid-session. Blank fields keep the default.
type Settings struct {
	Model        string `json:"model,omitempty"`  // provider:model, used when no flag or env names one
	Effort       string `json:"effort,omitempty"` // claude's --effort
	GoalPrompt   string `json:"goal_prompt,omitempty"`
	ThemesPrompt string `json:"themes_prompt,omitempty"`
}

func settingsPath() (string, error) { return store.State("settings.json") }

// LoadSettings reads the saved Settings; a missing or unreadable file is the
// defaults.
func LoadSettings() Settings {
	var s Settings
	if path, err := settingsPath(); err == nil {
		store.ReadJSON(path, &s)
	}
	return s
}

// SaveSettings writes s, dropping prompts equal to the defaults so later
// improvements to the defaults still reach the Reviewer.
func SaveSettings(s Settings) error {
	if strings.TrimSpace(s.GoalPrompt) == agent.DefaultGoalPrompt {
		s.GoalPrompt = ""
	}
	if strings.TrimSpace(s.ThemesPrompt) == agent.DefaultThemesPrompt {
		s.ThemesPrompt = ""
	}
	path, err := settingsPath()
	if err != nil {
		return err
	}
	return store.WriteJSON(path, s)
}

// WithSettings fills o's model and effort from the saved Settings where no
// flag or environment variable set them.
func WithSettings(o Options) Options {
	s := LoadSettings()
	if o.Model == "" && o.Provider == "" && os.Getenv("R3_MODEL") == "" && os.Getenv("R3_PROVIDER") == "" {
		o.Model = s.Model
	}
	o.Effort = cmp.Or(o.Effort, s.Effort)
	return o
}

// ErrNotCached means RunOverview was asked for the cache only and found none.
var ErrNotCached = errors.New("no cached Overview")

// cachedOverview is an Overview on disk. Rules is a hash of the Reviewer's
// rules it was written with, "" for none. Omitted and Total are those of its
// digest; a file from before r3 kept them has no Total.
type cachedOverview struct {
	agent.OverviewResult
	Rules   string `json:"rules,omitempty"`
	Omitted int    `json:"omitted,omitempty"`
	Total   int    `json:"total,omitempty"`
}

// RunOverview loads the cached Overview for wt's range, model, effort and the
// Reviewer's prompts, or, when run is set, runs the model to produce it. The
// Reviewer's rules are not in the cache's key: one written with other rules
// still shows, and only run replaces it.
func RunOverview(ctx context.Context, r *analysis.Review, pr github.PR, wt repo.Worktree, owner, name, model, effort string, run bool) (OverviewOutput, error) {
	s := LoadSettings()
	rules := OwnRules(owner, name)
	job, unseen, total := agent.OverviewJob(r, agent.Context{Title: pr.Title, Body: pr.Body, Dir: wt.Path, Model: model, Effort: effort}, s.GoalPrompt, s.ThemesPrompt, rules)
	out := OverviewOutput{Omitted: len(unseen), Total: total}
	// Everything that shapes the answer except the digest, which wt's range fixes.
	promptHead, _, _ := strings.Cut(job.Prompt, "\n---\n")
	block, rulesHash := agent.RulesBlock(rules), ""
	if block != "" {
		promptHead = strings.Replace(promptHead, block, "", 1)
		rulesHash = fmt.Sprintf("%.8x", sha256.Sum256([]byte(block)))
	}
	key := fmt.Sprintf("%s-%s-%.8x", wt.Base, wt.Head, sha256.Sum256([]byte(model+"\x00"+effort+"\x00"+promptHead)))
	path, err := store.Cache("overview", owner, name, key+".json")
	if err != nil {
		return out, err
	}
	var cached cachedOverview
	if store.ReadJSON(path, &cached) == nil && (!run || cached.Rules == rulesHash) {
		out.Result = cached.OverviewResult
		if cached.Total > 0 {
			out.Omitted, out.Total = cached.Omitted, cached.Total
		}
		return out, nil
	}
	if !run {
		if prov, _ := agent.SplitProviderModel(model); prov == "claude" {
			if _, err := exec.LookPath("claude"); err != nil {
				return out, agent.ErrNoClaude
			}
		}
		return out, ErrNotCached
	}
	if err := agent.Run(ctx, job, &out.Result); err != nil {
		return out, err
	}
	if !out.Result.Usable(r) {
		return OverviewOutput{Omitted: out.Omitted, Total: total}, errors.New("the model's answer names none of the PR's Changes. Fix: use a larger model (G)")
	}
	// A Change the digest had no room for says so, also when this is read from the cache.
	for _, id := range unseen {
		out.Result.ChangeRoles = append(out.Result.ChangeRoles, agent.OverviewRole{ID: id, Role: "Not seen by the model"})
	}
	store.WriteJSON(path, cachedOverview{out.Result, rulesHash, out.Omitted, total})
	return out, nil
}
