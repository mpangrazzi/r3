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
	var data struct {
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
	if err := graphqlInto(threadsQuery, &data, "parsing review threads", "-f", "owner="+owner, "-f", "repo="+repo, "-F", "number="+strconv.Itoa(number)); err != nil {
		return nil, err
	}
	nodes := data.Repository.PullRequest.ReviewThreads.Nodes
	ts := make([]Thread, 0, len(nodes))
	for _, n := range nodes {
		t := Thread{
			ID:       n.ID,
			Path:     n.Path,
			Side:     n.DiffSide,
			Resolved: n.IsResolved,
			Outdated: n.IsOutdated,
			Comments: make([]Comment, 0, len(n.Comments.Nodes)),
		}
		switch {
		case n.Line != nil:
			t.Line = *n.Line
		case n.OriginalLine != nil:
			t.Line = *n.OriginalLine
		}
		for _, c := range n.Comments.Nodes {
			t.Comments = append(t.Comments, Comment{c.Author.Login, visible(c.Body)})
		}
		ts = append(ts, t)
	}
	return ts, nil
}

// ReplyToThread adds a comment to an existing review thread.
func ReplyToThread(threadID, body string) error {
	var discard json.RawMessage
	return graphqlInto(`mutation Reply($threadId:ID!,$body:String!){
addPullRequestReviewThreadReply(input:{pullRequestReviewThreadId:$threadId,body:$body}){comment{id}}}`,
		&discard, "replying to review thread", "-f", "threadId="+threadID, "-f", "body="+body)
}

// SetResolved resolves or unresolves a review thread.
func SetResolved(threadID string, resolved bool) error {
	q := `mutation Unresolve($threadId:ID!){unresolveReviewThread(input:{threadId:$threadId}){thread{id}}}`
	if resolved {
		q = `mutation Resolve($threadId:ID!){resolveReviewThread(input:{threadId:$threadId}){thread{id}}}`
	}
	var discard json.RawMessage
	return graphqlInto(q, &discard, "updating review thread", "-f", "threadId="+threadID)
}

// graphqlInto runs query with vars and decodes the response envelope in a single
// pass, returning GraphQL errors or decode errors with context.
func graphqlInto[T any](query string, out *T, what string, vars ...string) error {
	raw, err := gh(append(append([]string{"api", "graphql"}, vars...), "-f", "query="+query)...)
	if err != nil {
		return err
	}
	var env struct {
		Data   T
		Errors []struct{ Message string }
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if len(env.Errors) > 0 {
		return errors.New(env.Errors[0].Message)
	}
	*out = env.Data
	return nil
}
