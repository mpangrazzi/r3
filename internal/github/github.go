// Package github owns every call to GitHub, made through the gh CLI so that
// authentication is gh's.
package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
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

// FetchPR reads pull request metadata from the REST API.
func FetchPR(owner, repo string, number int) (PR, error) {
	out, err := gh("api", fmt.Sprintf("repos/%s/%s/pulls/%d", owner, repo, number))
	if err != nil {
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
			Repo struct {
				FullName string `json:"full_name"`
			}
		}
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return PR{}, fmt.Errorf("parsing PR %d: %w", number, err)
	}
	return PR{
		Number:    raw.Number,
		Title:     raw.Title,
		Body:      raw.Body,
		Author:    raw.User.Login,
		Additions: raw.Additions,
		Deletions: raw.Deletions,
		Files:     raw.ChangedFiles,
		BaseRef:   raw.Base.Ref,
		HeadSHA:   raw.Head.SHA,
		Fork:      raw.Head.Repo.FullName != raw.Base.Repo.FullName,
	}, nil
}

func gh(args ...string) ([]byte, error) {
	out, err := exec.Command("gh", args...).Output()
	if err != nil {
		args = args[:min(len(args), 2)] // a GraphQL query would drown the message
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return nil, fmt.Errorf("gh %s: %s", strings.Join(args, " "), strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, fmt.Errorf("gh %s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}
