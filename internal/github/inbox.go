package github

import (
	"fmt"
	"strings"
	"time"
)

// InboxItem is one PR as listed in the Inbox.
type InboxItem struct {
	Repo           string // "owner/name" in an Inbox of every repository, else ""
	Number         int
	Title          string
	Author         string
	IsBot          bool
	Created        time.Time
	Additions      int
	Deletions      int
	State          string // OPEN, MERGED, CLOSED
	Draft          bool
	ReviewDecision string // APPROVED, CHANGES_REQUESTED, REVIEW_REQUIRED, ""
	Queued         bool   // auto-merge / merge queue enabled
	HasReviews     bool   // at least one submitted review
}

// StatusLabel returns the concise human-readable review/merge status for it:
// merged, closed, queued, draft, approved, changes req, reviewed, or "".
func (it InboxItem) StatusLabel() string {
	switch {
	case it.State == "MERGED":
		return "merged"
	case it.State == "CLOSED":
		return "closed"
	case it.Queued:
		return "queued"
	case it.Draft:
		return "draft"
	case it.ReviewDecision == "APPROVED":
		return "approved"
	case it.ReviewDecision == "CHANGES_REQUESTED":
		return "changes req"
	case it.HasReviews:
		return "reviewed"
	default:
		return ""
	}
}

// Inbox holds the raw search results. Direct is user-review-requested:@me;
// TeamOrDirect is review-requested:@me, so it repeats Direct; All is the
// repository's open PRs, and empty when the Inbox is Everywhere, over every
// repository the Reviewer can see.
type Inbox struct {
	Direct, TeamOrDirect, Mine, All []InboxItem
	Everywhere                      bool
}

// inboxQuery runs the Inbox's four lists in one round trip.
const inboxQuery = `fragment f on PullRequest{number title author{login __typename} createdAt additions deletions
state isDraft reviewDecision autoMergeRequest{enabledAt} latestReviews(first:1){totalCount}}
query($direct:String!,$team:String!,$mine:String!,$owner:String!,$repo:String!){
direct:search(query:$direct,type:ISSUE,first:100){nodes{...f}}
team:search(query:$team,type:ISSUE,first:100){nodes{...f}}
mine:search(query:$mine,type:ISSUE,first:100){nodes{...f}}
repository(owner:$owner,name:$repo){pullRequests(states:OPEN,first:100,orderBy:{field:CREATED_AT,direction:DESC}){nodes{...f}}}}`

// FetchInbox reads the Inbox of owner/repo in one GraphQL query.
func FetchInbox(owner, repo string) (Inbox, error) {
	in := "repo:" + owner + "/" + repo + " is:pr is:open "
	type list struct{ Nodes []inboxNode }
	var d struct {
		Direct, Team, Mine list
		Repository         struct{ PullRequests list }
	}
	if err := graphqlInto(inboxQuery, &d, "parsing the Inbox",
		"-f", "direct="+in+"user-review-requested:@me", "-f", "team="+in+"review-requested:@me",
		"-f", "mine="+in+"author:@me", "-f", "owner="+owner, "-f", "repo="+repo); err != nil {
		return Inbox{}, err
	}
	return Inbox{Direct: items(d.Direct.Nodes), TeamOrDirect: items(d.Team.Nodes), Mine: items(d.Mine.Nodes), All: items(d.Repository.PullRequests.Nodes)}, nil
}

// everywhereQuery is inboxQuery without a repository of its own.
const everywhereQuery = `fragment f on PullRequest{number title author{login __typename} createdAt additions deletions
state isDraft reviewDecision autoMergeRequest{enabledAt} latestReviews(first:1){totalCount} repository{nameWithOwner}}
query($direct:String!,$team:String!,$mine:String!){
direct:search(query:$direct,type:ISSUE,first:100){nodes{...f}}
team:search(query:$team,type:ISSUE,first:100){nodes{...f}}
mine:search(query:$mine,type:ISSUE,first:100){nodes{...f}}}`

// FetchInboxEverywhere reads the Inbox of every repository the Reviewer can
// see. ponytail: at most 100 PRs a list, like FetchInbox.
func FetchInboxEverywhere() (Inbox, error) {
	const in = "is:pr is:open archived:false "
	var d struct{ Direct, Team, Mine struct{ Nodes []inboxNode } }
	if err := graphqlInto(everywhereQuery, &d, "parsing the Inbox",
		"-f", "direct="+in+"user-review-requested:@me", "-f", "team="+in+"review-requested:@me", "-f", "mine="+in+"author:@me"); err != nil {
		return Inbox{}, err
	}
	return Inbox{Direct: items(d.Direct.Nodes), TeamOrDirect: items(d.Team.Nodes), Mine: items(d.Mine.Nodes), Everywhere: true}, nil
}

// NotOpen returns which of the given PRs are merged or closed, asking about
// exactly those in one GraphQL query.
func NotOpen(owner, repo string, numbers []int) ([]int, error) {
	unique := make([]int, 0, len(numbers))
	seen := make(map[int]struct{}, len(numbers))
	for _, n := range numbers {
		if n <= 0 {
			continue
		}
		if _, ok := seen[n]; !ok {
			seen[n] = struct{}{}
			unique = append(unique, n)
		}
	}
	if len(unique) == 0 {
		return nil, nil
	}
	var q strings.Builder
	q.WriteString("query($owner:String!,$repo:String!){repository(owner:$owner,name:$repo){")
	for _, n := range unique {
		fmt.Fprintf(&q, "pr%d:pullRequest(number:%d){state}", n, n)
	}
	q.WriteString("}}")
	var data struct {
		Repository map[string]*struct{ State string }
	}
	if err := graphqlInto(q.String(), &data, "parsing PR states", "-f", "owner="+owner, "-f", "repo="+repo); err != nil {
		return nil, err
	}
	var nums []int
	for _, n := range unique {
		if p := data.Repository[fmt.Sprintf("pr%d", n)]; p != nil && (p.State == "CLOSED" || p.State == "MERGED") {
			nums = append(nums, n)
		}
	}
	return nums, nil
}

type inboxNode struct {
	Number int
	Title  string
	Author struct {
		Login    string
		Typename string `json:"__typename"`
	}
	CreatedAt        time.Time
	Additions        int
	Deletions        int
	State            string
	IsDraft          bool
	ReviewDecision   string
	AutoMergeRequest *struct{}
	LatestReviews    struct{ TotalCount int }
	Repository       struct{ NameWithOwner string }
}

func items(ns []inboxNode) []InboxItem {
	out := make([]InboxItem, 0, len(ns))
	for _, r := range ns {
		if r.Number == 0 { // a search hit that is not a PR
			continue
		}
		out = append(out, InboxItem{
			Repo:           r.Repository.NameWithOwner,
			Number:         r.Number,
			Title:          visible(r.Title),
			Author:         r.Author.Login,
			IsBot:          r.Author.Typename == "Bot" || isBotLogin(r.Author.Login),
			Created:        r.CreatedAt,
			Additions:      r.Additions,
			Deletions:      r.Deletions,
			State:          r.State,
			Draft:          r.IsDraft,
			ReviewDecision: r.ReviewDecision,
			Queued:         r.AutoMergeRequest != nil,
			HasReviews:     r.LatestReviews.TotalCount > 0,
		})
	}
	return out
}

func isBotLogin(login string) bool {
	low := strings.ToLower(strings.TrimSpace(login))
	return strings.HasSuffix(low, "[bot]") ||
		strings.HasPrefix(low, "app/") ||
		strings.HasSuffix(low, "-bot") ||
		low == "dependabot" || low == "renovate" || low == "github-actions"
}
