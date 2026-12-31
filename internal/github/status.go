package github

import "strconv"

// Status is what GitHub says about a PR at the moment it is asked. It goes
// stale by itself, so it is never saved. A blank field is not known.
type Status struct {
	Head      string // the head commit the rest is about
	Checks    string // SUCCESS, FAILURE, ERROR, PENDING or EXPECTED
	Mergeable string // MERGEABLE, CONFLICTING or UNKNOWN
	Decision  string // APPROVED, CHANGES_REQUESTED or REVIEW_REQUIRED
}

const statusQuery = `query($owner:String!,$repo:String!,$number:Int!){
repository(owner:$owner,name:$repo){pullRequest(number:$number){headRefOid mergeable reviewDecision
commits(last:1){nodes{commit{statusCheckRollup{state}}}}}}}`

// FetchStatus reads the PR's Status. It is a query of its own because gh
// fails a whole query when one field is refused, and a token may read a PR
// but not its checks.
func FetchStatus(owner, repo string, number int) (Status, error) {
	var data struct {
		Repository struct {
			PullRequest struct {
				HeadRefOid, Mergeable, ReviewDecision string
				Commits                               struct {
					Nodes []struct {
						Commit struct {
							StatusCheckRollup struct{ State string }
						}
					}
				}
			}
		}
	}
	if err := graphqlInto(statusQuery, &data, "parsing the PR's status", "-f", "owner="+owner, "-f", "repo="+repo, "-F", "number="+strconv.Itoa(number)); err != nil {
		return Status{}, err
	}
	p := data.Repository.PullRequest
	st := Status{Head: p.HeadRefOid, Mergeable: p.Mergeable, Decision: p.ReviewDecision}
	if ns := p.Commits.Nodes; len(ns) > 0 {
		st.Checks = ns[0].Commit.StatusCheckRollup.State
	}
	return st, nil
}
