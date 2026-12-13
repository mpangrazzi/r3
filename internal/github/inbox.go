package github

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

// InboxItem is one open PR in the current repository, as listed in the Inbox.
type InboxItem struct {
	Number    int
	Title     string
	Author    string
	Created   time.Time
	Additions int
	Deletions int
}

// Inbox holds the raw search results. Direct is user-review-requested:@me;
// TeamOrDirect is review-requested:@me, so it repeats Direct.
type Inbox struct {
	Direct, TeamOrDirect, Mine []InboxItem
}

const inboxFields = "number,title,author,createdAt,additions,deletions"

// FetchInbox runs the three searches concurrently, limited to owner/repo.
func FetchInbox(owner, repo string) (Inbox, error) {
	var in Inbox
	var errs [3]error
	var wg sync.WaitGroup
	for i, run := range []struct {
		dst  *[]InboxItem
		args []string
	}{
		{&in.Direct, []string{"--search", "user-review-requested:@me"}},
		{&in.TeamOrDirect, []string{"--search", "review-requested:@me"}},
		{&in.Mine, []string{"--author", "@me"}},
	} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			args := append([]string{"pr", "list", "-R", owner + "/" + repo}, run.args...)
			*run.dst, errs[i] = listPRs(append(args, "--state", "open", "--limit", "100", "--json", inboxFields))
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return Inbox{}, err
		}
	}
	return in, nil
}

// NotOpen returns which of the given PRs are merged or closed, asking about
// exactly those in one GraphQL query.
func NotOpen(owner, repo string, numbers []int) ([]int, error) {
	var q strings.Builder
	q.WriteString("query($owner:String!,$repo:String!){repository(owner:$owner,name:$repo){")
	for _, n := range numbers {
		fmt.Fprintf(&q, "pr%d:pullRequest(number:%d){state}", n, n)
	}
	q.WriteString("}}")
	out, err := graphql(q.String(), "-f", "owner="+owner, "-f", "repo="+repo)
	if err != nil {
		return nil, err
	}
	var raw struct {
		Data struct {
			Repository map[string]*struct{ State string }
		}
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("parsing PR states: %w", err)
	}
	var nums []int
	for _, n := range numbers {
		if p := raw.Data.Repository[fmt.Sprintf("pr%d", n)]; p != nil && (p.State == "CLOSED" || p.State == "MERGED") {
			nums = append(nums, n)
		}
	}
	return nums, nil
}

func listPRs(args []string) ([]InboxItem, error) {
	out, err := gh(args...)
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Number    int
		Title     string
		Author    struct{ Login string }
		CreatedAt time.Time
		Additions int
		Deletions int
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("parsing PR list: %w", err)
	}
	items := make([]InboxItem, len(raw))
	for i, r := range raw {
		items[i] = InboxItem{r.Number, r.Title, r.Author.Login, r.CreatedAt, r.Additions, r.Deletions}
	}
	return items, nil
}
