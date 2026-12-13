// Package github owns every call to GitHub, made through the gh CLI so that
// authentication is gh's.
package github

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"runtime"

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

// FetchPR reads pull request metadata, and the Reviewer's push access to
// its repository, from the REST API.
func FetchPR(owner, repo string, number int) (PR, error) {
	var perms struct{ Permissions struct{ Push bool } }
	var permsErr error
	done := make(chan struct{})
	go func() {
		var b []byte
		if b, permsErr = gh("api", fmt.Sprintf("repos/%s/%s", owner, repo)); permsErr == nil {
			permsErr = json.Unmarshal(b, &perms)
		}
		close(done)
	}()
	out, err := gh("api", fmt.Sprintf("repos/%s/%s/pulls/%d", owner, repo, number))
	<-done
	if err = cmp.Or(err, permsErr); err != nil {
		return PR{}, err
	}
	var raw struct {
		Number       int
		Title        string
		Body         string
		User         struct{ Login string }
		Additions    int
		Deletions    int
		ChangedFiles int `json:"changed_files"`
		Base         struct {
			Ref  string
			Repo struct {
				FullName string `json:"full_name"`
			}
		}
		Head struct {
			SHA  string
			Ref  string
			Repo *struct {
				FullName string `json:"full_name"`
				Owner    struct{ Type string }
			}
		}
		MaintainerCanModify bool `json:"maintainer_can_modify"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return PR{}, fmt.Errorf("parsing PR %d: %w", number, err)
	}
	pr := PR{
		Number:    raw.Number,
		Title:     raw.Title,
		Body:      raw.Body,
		Author:    raw.User.Login,
		Additions: raw.Additions,
		Deletions: raw.Deletions,
		Files:     raw.ChangedFiles,
		BaseRef:   raw.Base.Ref,
		HeadSHA:   raw.Head.SHA,
		HeadRef:   raw.Head.Ref,

		MaintainerCanModify: raw.MaintainerCanModify,
		Push:                perms.Permissions.Push,
	}
	if h := raw.Head.Repo; h != nil {
		pr.HeadRepo, pr.HeadOrg = h.FullName, h.Owner.Type == "Organization"
	}
	pr.Fork = pr.HeadRepo != raw.Base.Repo.FullName
	return pr, nil
}

func gh(args ...string) ([]byte, error) { return proc.Run("", nil, "gh", args...) }
