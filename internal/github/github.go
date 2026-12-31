// Package github owns every call to GitHub, made through the gh CLI so that
// authentication is gh's.
package github

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/proc"
)

// PR is the metadata r3 needs about a pull request.
type PR struct {
	Number    int
	Title     string
	Body      string
	Author    string
	Additions int
	Deletions int
	Files     int
	BaseRef   string
	BaseSHA   string // for when the base branch is gone; "" from an older r3
	HeadSHA   string
	// Fork is set when the head branch lives in another repository.
	Fork bool
	// HeadRepo ("owner/name") and HeadRef are where the PR's branch lives;
	// HeadRepo is "" when the fork was deleted. HeadOrg is set when an
	// organization owns HeadRepo.
	HeadRepo, HeadRef   string
	HeadOrg             bool
	MaintainerCanModify bool
	// Push is the Reviewer's push access to the PR's base repository.
	Push bool
	// ViewerDidAuthor is set when the Reviewer wrote the PR; GitHub refuses
	// their approval.
	ViewerDidAuthor bool
	// MergeMethod is the Reviewer's default way to merge in this
	// repository: MERGE, SQUASH or REBASE.
	MergeMethod string
	// Stack is the chain of open PRs this one belongs to, bottom first, or
	// nil when it stands alone.
	Stack []StackPR
}

// CannotPush says why the Reviewer cannot push to the PR's branch, or "" if
// r3 may try. Pushing needs push access to the repository; research §3: a
// fork also needs "allow edits from maintainers", and GitHub never grants
// pushes to a fork an organization owns.
func (p PR) CannotPush() string {
	switch {
	case !p.Push:
		return "you have no push access to this repository"
	case !p.Fork:
		return ""
	case p.HeadRepo == "":
		return "the PR's fork was deleted"
	case p.HeadOrg:
		return "an organization owns the PR's fork"
	case !p.MaintainerCanModify:
		return "the author did not allow edits from maintainers"
	}
	return ""
}

// Check fails with the exact fix command when gh is missing or logged out.
func Check() error {
	if _, err := exec.LookPath("gh"); err != nil {
		fix := "see https://cli.github.com"
		if runtime.GOOS == "darwin" {
			fix = "brew install gh"
		}
		return fmt.Errorf("gh is not installed. Fix: %s", fix)
	}
	if err := exec.Command("gh", "auth", "status", "--hostname", "github.com").Run(); err != nil {
		return errors.New("gh is not logged in to github.com. Fix: gh auth login")
	}
	return nil
}

// prQuery reads, in one round trip, the PR's metadata, the Reviewer's
// permission on the repository, and the open PRs' branches, enough to find
// the stack the PR is part of.
// ponytail: the stack sees the 100 most recently updated open PRs.
const prQuery = `query($number:Int!,$owner:String!,$repo:String!){repository(owner:$owner,name:$repo){
viewerPermission viewerDefaultMergeMethod
pullRequest(number:$number){number title body author{login} viewerDidAuthor additions deletions changedFiles
baseRefName baseRefOid headRefName headRefOid isCrossRepository maintainerCanModify
headRepository{nameWithOwner owner{__typename}}}
pullRequests(states:OPEN,first:100,orderBy:{field:UPDATED_AT,direction:DESC}){nodes{number title baseRefName headRefName isCrossRepository}}}}`

// FetchPR reads pull request metadata, the Reviewer's push access and the
// PR's stack in one GraphQL query.
func FetchPR(owner, repo string, number int) (PR, error) {
	type branchPR struct {
		Number                   int
		Title                    string
		BaseRefName, HeadRefName string
		IsCrossRepository        bool
	}
	var data struct {
		Repository struct {
			ViewerPermission         string
			ViewerDefaultMergeMethod string
			PullRequest              *struct {
				branchPR
				Body                 string
				ViewerDidAuthor      bool
				Author               struct{ Login string }
				Additions, Deletions int
				ChangedFiles         int
				BaseRefOid           string
				HeadRefOid           string
				MaintainerCanModify  bool
				HeadRepository       *struct {
					NameWithOwner string
					Owner         struct {
						Typename string `json:"__typename"`
					}
				}
			}
			PullRequests struct{ Nodes []branchPR }
		}
	}
	if err := graphqlInto(prQuery, &data, fmt.Sprintf("parsing PR %d", number),
		"-F", "number="+strconv.Itoa(number), "-f", "owner="+owner, "-f", "repo="+repo); err != nil {
		return PR{}, err
	}
	rp := data.Repository
	p := rp.PullRequest
	if p == nil {
		return PR{}, fmt.Errorf("PR %d not found in %s/%s", number, owner, repo)
	}
	pr := PR{
		Number:    p.Number,
		Title:     visible(p.Title),
		Body:      visible(p.Body),
		Author:    p.Author.Login,
		Additions: p.Additions,
		Deletions: p.Deletions,
		Files:     p.ChangedFiles,
		BaseRef:   p.BaseRefName,
		BaseSHA:   p.BaseRefOid,
		HeadSHA:   p.HeadRefOid,
		HeadRef:   p.HeadRefName,
		Fork:      p.IsCrossRepository,

		MaintainerCanModify: p.MaintainerCanModify,
		ViewerDidAuthor:     p.ViewerDidAuthor,
		MergeMethod:         rp.ViewerDefaultMergeMethod,
		Push:                rp.ViewerPermission == "ADMIN" || rp.ViewerPermission == "MAINTAIN" || rp.ViewerPermission == "WRITE",
	}
	if h := p.HeadRepository; h != nil {
		pr.HeadRepo, pr.HeadOrg = h.NameWithOwner, h.Owner.Typename == "Organization"
	}
	var open []StackPR
	for _, n := range rp.PullRequests.Nodes {
		// A fork's branch shares only its name with this repository's branches.
		if !n.IsCrossRepository {
			open = append(open, StackPR{n.Number, visible(n.Title), n.BaseRefName, n.HeadRefName})
		}
	}
	if !pr.Fork {
		pr.Stack = BuildStack(open, StackPR{pr.Number, pr.Title, pr.BaseRef, pr.HeadRef})
	}
	return pr, nil
}

// visible is text an Author wrote, with nothing hidden in it.
func visible(s string) string {
	s, _ = analysis.Visible(s, nil)
	return s
}

func gh(args ...string) ([]byte, error) { return proc.Run("", nil, "gh", args...) }

// MergePR merges PR number by method (MERGE, SQUASH or REBASE; MERGE when
// blank), only if its head is still headSHA.
func MergePR(owner, repo string, number int, headSHA, method string) error {
	flag := map[string]string{"SQUASH": "--squash", "REBASE": "--rebase"}[method]
	if flag == "" {
		flag = "--merge"
	}
	_, err := gh("pr", "merge", strconv.Itoa(number), "-R", owner+"/"+repo, flag, "--match-head-commit", headSHA)
	if err != nil { // or only the answer got lost
		if out, serr := gh("api", fmt.Sprintf("repos/%s/%s/pulls/%d", owner, repo, number), "--jq", ".merged"); serr == nil && strings.TrimSpace(string(out)) == "true" {
			return nil
		}
	}
	return err
}

// LatestRelease returns r3's newest release tag, such as v0.3.0.
func LatestRelease() (string, error) {
	out, err := gh("api", "repos/mpangrazzi/r3/releases/latest", "--jq", ".tag_name")
	return strings.TrimSpace(string(out)), err
}
