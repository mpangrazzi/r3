package app

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
)

// InboxSection is one titled group of PRs in the Inbox.
type InboxSection struct {
	Title     string
	Highlight bool // true for PRs requiring the reviewer directly
	Items     []github.InboxItem
}

// InboxData is the result of fetching the Inbox and saved review progress.
type InboxData struct {
	Inbox    github.Inbox
	Progress map[int]Progress
	Err      error
}

// FetchInbox fetches the Inbox for r and loads saved progress. With r nil it
// is the Inbox of every repository, without the progress, which is kept by
// PR number. Only a failed fetch asks gh why.
func FetchInbox(r *repo.Repo) InboxData {
	if r == nil {
		in, err := github.FetchInboxEverywhere()
		if err != nil {
			err = cmp.Or(github.Check(), err)
		}
		return InboxData{Inbox: in, Err: err}
	}
	in, err := github.FetchInbox(r.Owner, r.Name)
	if err != nil {
		return InboxData{Err: cmp.Or(github.Check(), err)}
	}
	seen := make(map[int]struct{}, len(in.All))
	nums := make([]int, 0, len(in.All))
	for _, list := range [][]github.InboxItem{in.Direct, in.TeamOrDirect, in.Mine, in.All} {
		for _, it := range list {
			if _, ok := seen[it.Number]; !ok {
				seen[it.Number] = struct{}{}
				nums = append(nums, it.Number)
			}
		}
	}
	return InboxData{
		Inbox:    in,
		Progress: SavedProgress(r.Owner, r.Name, nums),
	}
}

// InboxSections organizes open PRs into tiers ordered newest first by
// creation date, each PR listed once, in its first tier:
//  1. Requested from you (highlighted)
//  2. Requested from your teams
//  3. Your PRs
//  4. Other open PRs
//
// Empty tiers are left out.
func InboxSections(in github.Inbox) []InboxSection {
	type key struct {
		repo string
		n    int
	}
	seen := map[key]bool{}
	dedupSort := func(items []github.InboxItem) []github.InboxItem {
		var out []github.InboxItem
		for _, it := range items {
			if k := (key{it.Repo, it.Number}); !seen[k] {
				seen[k] = true
				out = append(out, it)
			}
		}
		slices.SortFunc(out, func(a, b github.InboxItem) int {
			if c := b.Created.Compare(a.Created); c != 0 {
				return c
			}
			return b.Number - a.Number
		})
		return out
	}

	direct := dedupSort(in.Direct)
	teams := dedupSort(in.TeamOrDirect)
	mine := dedupSort(in.Mine)
	others := dedupSort(in.All)

	var sections []InboxSection
	if len(direct) > 0 {
		sections = append(sections, InboxSection{Title: "Requested from you", Highlight: true, Items: direct})
	}
	if len(teams) > 0 {
		sections = append(sections, InboxSection{Title: "Requested from your teams", Items: teams})
	}
	if len(mine) > 0 {
		sections = append(sections, InboxSection{Title: "Your PRs", Items: mine})
	}
	if in.Everywhere {
		if len(sections) == 0 {
			sections = []InboxSection{{Title: "PRs waiting for you, and yours"}}
		}
		return sections
	}
	if len(others) > 0 || len(sections) == 0 {
		sections = append(sections, InboxSection{Title: "Other open PRs", Items: others})
	}
	return sections
}

// MatchInboxItem reports whether filter's characters appear in order in the
// PR's repository, number, title, author, status label, or bot tag.
func MatchInboxItem(filter string, it github.InboxItem) bool {
	bot := ""
	if it.IsBot {
		bot = "bot"
	}
	return Fuzzy(filter, fmt.Sprintf("%s#%d %s @%s %s %s", it.Repo, it.Number, it.Title, it.Author, it.StatusLabel(), bot))
}

// FilterInbox applies filter to the Inbox sections, dropping empty sections while filtering.
func FilterInbox(in github.Inbox, filter string) []InboxSection {
	sections := InboxSections(in)
	if filter == "" {
		return sections
	}
	var out []InboxSection
	for _, sec := range sections {
		sec.Items = slices.DeleteFunc(sec.Items, func(it github.InboxItem) bool { return !MatchInboxItem(filter, it) })
		if len(sec.Items) > 0 {
			out = append(out, sec)
		}
	}
	return out
}

// OpenPRNumber returns the PR metadata and optional cached worktree for PR n.
func OpenPRNumber(r *repo.Repo, n int) (github.PR, repo.Worktree, bool, error) {
	if lo, ok := LoadLastOpen(r, n); ok {
		return lo.PR, lo.WT, true, nil
	}
	pr, err := fetchPR(r, n)
	return pr, repo.Worktree{}, false, err
}

// FilterCommits filters commits by fuzzy matching SHA, subject, or author.
func FilterCommits(commits []repo.RecentCommit, filter string) []repo.RecentCommit {
	if filter == "" {
		return commits
	}
	var out []repo.RecentCommit
	for _, c := range commits {
		if Fuzzy(filter, fmt.Sprintf("%s %s @%s", c.ShortSHA, c.Subject, c.Author)) {
			out = append(out, c)
		}
	}
	return out
}

// OpenCommitTarget resolves and checks out a local commit SHA into a cached worktree.
func OpenCommitTarget(r *repo.Repo, sha string) (github.PR, repo.Worktree, error) {
	info, err := r.ResolveCommit(sha)
	if err != nil {
		return github.PR{}, repo.Worktree{}, err
	}
	wt, err := r.CheckoutCommit(info)
	if err != nil {
		return github.PR{}, repo.Worktree{}, err
	}
	pr := github.PR{
		Title:     info.Subject,
		Body:      info.Body,
		Author:    info.Author,
		Additions: info.Additions,
		Deletions: info.Deletions,
		Files:     info.Files,
		BaseRef:   info.BaseSHA,
		HeadSHA:   info.HeadSHA,
		HeadRef:   info.ShortSHA,
	}
	return pr, wt, nil
}

// Fuzzy reports whether all runes of q appear in order in s (case-insensitive).
func Fuzzy(q, s string) bool {
	if q == "" {
		return true
	}
	s = strings.ToLower(s)
	for _, r := range strings.ToLower(q) {
		i := strings.IndexRune(s, r)
		if i < 0 {
			return false
		}
		s = s[i+utf8.RuneLen(r):]
	}
	return true
}
