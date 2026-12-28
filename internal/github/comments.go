package github

import (
	"strings"
	"time"
)

// MyComment is something the Reviewer wrote in a Review of someone else's PR:
// an inline comment, or the Review's summary, whose Path and Hunk are "".
type MyComment struct {
	PR       int
	Author   string // the PR's
	ReviewID int
	Time     time.Time
	Path     string
	Hunk     string // the diff hunk, which ends at the comment's line
	Body     string
}

// The newest PRs first. GitHub's search stops at 1,000 of them.
// ponytail: the last 50 Reviews of a PR and 100 comments of a Review; page
// them when someone writes more.
const myCommentsQuery = `query($search:String!,$me:String!,$owner:String!,$repo:String!,$after:String){
repository(owner:$owner,name:$repo){nameWithOwner}
search(query:$search,type:ISSUE,first:20,after:$after){pageInfo{hasNextPage endCursor}
nodes{... on PullRequest{number author{login}
reviews(author:$me,last:50){nodes{databaseId submittedAt body
comments(first:100){nodes{path body diffHunk replyTo{id}}}}}}}}}`

// Me is the login gh is logged in as.
func Me() (string, error) {
	out, err := gh("api", "user", "--jq", ".login")
	return strings.TrimSpace(string(out)), err
}

// MyReviewComments reads what me wrote since then in Reviews of other people's
// PRs in owner/repo, except replies in a thread. fullName is "owner/name" as
// GitHub writes it.
func MyReviewComments(owner, repo, me string, since time.Time) (fullName string, cs []MyComment, err error) {
	search := "repo:" + owner + "/" + repo + " is:pr reviewed-by:" + me + " -author:" + me + " updated:>=" + since.Format(time.DateOnly) + " sort:updated-desc"
	for after := ""; ; {
		var d struct {
			Repository struct{ NameWithOwner string }
			Search     struct {
				PageInfo struct {
					HasNextPage bool
					EndCursor   string
				}
				Nodes []struct {
					Number  int
					Author  struct{ Login string }
					Reviews struct {
						Nodes []struct {
							DatabaseID  int
							SubmittedAt time.Time // zero while the Review is pending
							Body        string
							Comments    struct {
								Nodes []struct {
									Path, Body, DiffHunk string
									ReplyTo              *struct{}
								}
							}
						}
					}
				}
			}
		}
		vars := []string{"-f", "search=" + search, "-f", "me=" + me, "-f", "owner=" + owner, "-f", "repo=" + repo}
		if after != "" {
			vars = append(vars, "-f", "after="+after)
		}
		if err := graphqlInto(myCommentsQuery, &d, "parsing your review comments", vars...); err != nil {
			return "", nil, err
		}
		for _, pr := range d.Search.Nodes {
			for _, rv := range pr.Reviews.Nodes {
				if rv.SubmittedAt.Before(since) {
					continue
				}
				c := MyComment{PR: pr.Number, Author: pr.Author.Login, ReviewID: rv.DatabaseID, Time: rv.SubmittedAt}
				if strings.TrimSpace(rv.Body) != "" {
					c.Body = rv.Body
					cs = append(cs, c)
				}
				for _, in := range rv.Comments.Nodes {
					if in.ReplyTo == nil {
						c.Path, c.Hunk, c.Body = in.Path, in.DiffHunk, in.Body
						cs = append(cs, c)
					}
				}
			}
		}
		if after = d.Search.PageInfo.EndCursor; !d.Search.PageInfo.HasNextPage {
			return d.Repository.NameWithOwner, cs, nil
		}
	}
}
