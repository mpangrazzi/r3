package github

import (
	"encoding/json"
	"fmt"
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

// FetchNotOpen returns the numbers of merged and closed PRs.
// ponytail: only the newest 200 PRs are asked about; a worktree of an older
// closed PR is not pruned. Page or query per cached number if that bites.
func FetchNotOpen(owner, repo string) ([]int, error) {
	out, err := gh("pr", "list", "-R", owner+"/"+repo, "--state", "all", "--limit", "200", "--json", "number,state")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Number int
		State  string
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("parsing PR list: %w", err)
	}
	var nums []int
	for _, r := range raw {
		if r.State != "OPEN" {
			nums = append(nums, r.Number)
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
