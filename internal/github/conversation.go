package github

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Remark is a comment on the PR as a whole, or the summary of a Review of it.
type Remark struct {
	Author string
	// Verdict is a Review's state (APPROVED, CHANGES_REQUESTED, COMMENTED or
	// DISMISSED), "" for a comment.
	Verdict string
	Body    string
	At      time.Time
}

// Conversation is what people wrote on the PR outside its diff, oldest
// first. Omitted is how many older comments and Reviews were not fetched.
type Conversation struct {
	Remarks []Remark
	Omitted int
}

const conversationQuery = `query($owner:String!,$repo:String!,$number:Int!){
repository(owner:$owner,name:$repo){pullRequest(number:$number){
comments(last:100){totalCount nodes{author{login} body createdAt}}
reviews(last:100){totalCount nodes{author{login} body state submittedAt}}}}}`

// FetchConversation reads the PR's last 100 comments and last 100 Reviews. A
// Review that says nothing of its own, only comments on lines, is left out.
func FetchConversation(owner, repo string, number int) (Conversation, error) {
	type list struct {
		TotalCount int
		Nodes      []struct {
			Author                 struct{ Login string }
			Body, State            string
			CreatedAt, SubmittedAt time.Time
		}
	}
	var data struct {
		Repository struct {
			PullRequest struct{ Comments, Reviews list }
		}
	}
	if err := graphqlInto(conversationQuery, &data, "parsing the PR's conversation", "-f", "owner="+owner, "-f", "repo="+repo, "-F", "number="+strconv.Itoa(number)); err != nil {
		return Conversation{}, err
	}
	var c Conversation
	for _, l := range []list{data.Repository.PullRequest.Comments, data.Repository.PullRequest.Reviews} {
		c.Omitted += max(0, l.TotalCount-len(l.Nodes))
		for _, n := range l.Nodes {
			body := visible(n.Body)
			if n.State == "PENDING" || body == "" && n.State == "COMMENTED" {
				continue
			}
			at := n.CreatedAt
			if n.State != "" {
				at = n.SubmittedAt
			}
			c.Remarks = append(c.Remarks, Remark{visible(cmp.Or(n.Author.Login, "ghost")), n.State, body, at})
		}
	}
	slices.SortStableFunc(c.Remarks, func(a, b Remark) int { return a.At.Compare(b.At) })
	return c, nil
}

// visible is every string of a Conversation: s without the control
// characters a terminal would obey.
func visible(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s))
}
