package github

import (
	"errors"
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
const myCommentsQuery = `query($search:String!,$me:String!,$after:String){
search(query:$search,type:ISSUE,first:20,after:$after){pageInfo{hasNextPage endCursor}
nodes{... on PullRequest{number author{login}
reviews(author:$me,last:50){nodes{databaseId submittedAt body
comments(first:100){nodes{path body diffHunk replyTo{id}}}}}}}}}`

// Me is the login gh is logged in as.
func Me() (string, error) {
	out, err := gh("api", "user", "--jq", ".login")
	return strings.TrimSpace(string(out)), err
}

// RepoInfo is a repository as GitHub knows it now, whatever it was called when
// a clone was made. ID stays the same when it is renamed or transferred.
type RepoInfo struct {
	ID       int    `json:"databaseId"`
	FullName string `json:"nameWithOwner"`
	Private  bool   `json:"isPrivate"`
}

// FindRepo is the repository once or still called owner/name.
func FindRepo(owner, name string) (RepoInfo, error) {
	var d struct{ Repository RepoInfo }
	err := graphqlInto(`query($owner:String!,$repo:String!){repository(owner:$owner,name:$repo){databaseId nameWithOwner isPrivate}}`,
		&d, "looking up the repository", "-f", "owner="+owner, "-f", "repo="+name)
	if err == nil && d.Repository.FullName == "" {
		err = errors.New("GitHub does not know it")
	}
	return d.Repository, err
}

// MyReviewComments reads what me wrote since then in Reviews of other people's
// PRs in the repository fullName, except replies in a thread. fullName must be
// its name of today: GitHub's search finds nothing under an old one.
func MyReviewComments(fullName, me string, since time.Time) (cs []MyComment, err error) {
	search := "repo:" + fullName + " is:pr reviewed-by:" + me + " -author:" + me + " updated:>=" + since.Format(time.DateOnly) + " sort:updated-desc"
	for after := ""; ; {
		var d struct {
			Search struct {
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
		vars := []string{"-f", "search=" + search, "-f", "me=" + me}
		if after != "" {
			vars = append(vars, "-f", "after="+after)
		}
		if err := graphqlInto(myCommentsQuery, &d, "parsing your review comments", vars...); err != nil {
			return nil, err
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
			return cs, nil
		}
	}
}
