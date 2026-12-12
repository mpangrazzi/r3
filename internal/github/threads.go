package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

// Comment is one comment in a review thread.
type Comment struct{ Author, Body string }

// Thread is an existing review thread. Side is LEFT (base file) or RIGHT
// (head file); Line is on that side, and is the original line when the
// thread is outdated and GitHub no longer maps it.
type Thread struct {
	ID, Path           string
	Line               int
	Side               string
	Resolved, Outdated bool
	Comments           []Comment
}

const threadsQuery = `query($owner:String!,$repo:String!,$number:Int!){
repository(owner:$owner,name:$repo){pullRequest(number:$number){
reviewThreads(first:100){nodes{id isResolved isOutdated line originalLine diffSide path
comments(first:100){nodes{author{login} body}}}}}}}`

// FetchThreads reads the PR's review threads with their resolved state, which
// REST cannot give. ponytail: first 100 threads of 100 comments; page when a PR exceeds that.
func FetchThreads(owner, repo string, number int) ([]Thread, error) {
	out, err := graphql(threadsQuery, "-f", "owner="+owner, "-f", "repo="+repo, "-F", "number="+strconv.Itoa(number))
	if err != nil {
		return nil, err
	}
	var raw struct {
		Data struct {
			Repository struct {
				PullRequest struct {
					ReviewThreads struct {
						Nodes []struct {
							ID, Path, DiffSide     string
							IsResolved, IsOutdated bool
							Line, OriginalLine     *int
							Comments               struct {
								Nodes []struct {
									Author struct{ Login string }
									Body   string
								}
							}
						}
					}
				}
			}
		}
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("parsing review threads: %w", err)
	}
	var ts []Thread
	for _, n := range raw.Data.Repository.PullRequest.ReviewThreads.Nodes {
		t := Thread{ID: n.ID, Path: n.Path, Side: n.DiffSide, Resolved: n.IsResolved, Outdated: n.IsOutdated}
		switch {
		case n.Line != nil:
			t.Line = *n.Line
		case n.OriginalLine != nil:
			t.Line = *n.OriginalLine
		}
		for _, c := range n.Comments.Nodes {
			t.Comments = append(t.Comments, Comment{c.Author.Login, c.Body})
		}
		ts = append(ts, t)
	}
	return ts, nil
}

// ReplyToThread adds a comment to an existing review thread.
func ReplyToThread(threadID, body string) error {
	_, err := graphql(`mutation Reply($threadId:ID!,$body:String!){
addPullRequestReviewThreadReply(input:{pullRequestReviewThreadId:$threadId,body:$body}){comment{id}}}`,
		"-f", "threadId="+threadID, "-f", "body="+body)
	return err
}

// SetResolved resolves or unresolves a review thread.
func SetResolved(threadID string, resolved bool) error {
	q := `mutation Unresolve($threadId:ID!){unresolveReviewThread(input:{threadId:$threadId}){thread{id}}}`
	if resolved {
		q = `mutation Resolve($threadId:ID!){resolveReviewThread(input:{threadId:$threadId}){thread{id}}}`
	}
	_, err := graphql(q, "-f", "threadId="+threadID)
	return err
}

// graphql runs query with the given variable flags. The flags come first so
// that a call is recognisable by its leading args; the query is last.
func graphql(query string, vars ...string) ([]byte, error) {
	out, err := gh(append(append([]string{"api", "graphql"}, vars...), "-f", "query="+query)...)
	if err != nil {
		return nil, err
	}
	var r struct{ Errors []struct{ Message string } }
	if json.Unmarshal(out, &r) == nil && len(r.Errors) > 0 {
		return nil, errors.New(r.Errors[0].Message)
	}
	return out, nil
}
