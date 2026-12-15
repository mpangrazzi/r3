package repo

import (
	"errors"
	"fmt"
	"strings"
)

// MovedError is a push GitHub refused because the PR's branch moved on.
// Commits ("<short sha> <subject>") are what is new there.
type MovedError struct{ Commits []string }

func (e *MovedError) Error() string { return "the PR's branch moved on GitHub" }

// Push commits what the PR worktree's index holds, the Edits delivered as a
// Commit, with msg, and pushes it to branch of the GitHub repository fullName
// ("owner/name"), never to refs/pull. It never forces (ADR 0006): if the push
// fails the commit is undone, its Edits stay staged, and when the branch
// moved the error is a *MovedError, after fetching what is new.
// --no-verify keeps hooks the PR's own config names (core.hooksPath) from
// running its code without consent (ADR 0007).
func (r *Repo) Push(w Worktree, number int, fullName, branch, msg string) (string, error) {
	origin, err := git(r.Dir, "config", "--get", "remote.origin.url")
	if err != nil {
		return "", err
	}
	// The head repo's URL in the transport (SSH or HTTPS) origin uses.
	url := strings.Replace(origin, r.Owner+"/"+r.Name, fullName, 1)
	if _, err := git(w.Path, "commit", "--quiet", "--no-verify", "-m", msg); err != nil {
		return "", err
	}
	_, err = git(w.Path, "push", "--no-verify", url, "HEAD:refs/heads/"+branch)
	if err == nil {
		return git(w.Path, "rev-parse", "HEAD")
	}
	if _, uerr := git(w.Path, "reset", "--quiet", "--soft", "HEAD^"); uerr != nil {
		return "", errors.Join(err, uerr)
	}
	if !strings.Contains(err.Error(), "[rejected]") {
		return "", err
	}
	ref := fmt.Sprintf("refs/r3/pull/%d/branch", number)
	if _, err := git(r.Dir, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", url, "+refs/heads/"+branch+":"+ref); err != nil {
		return "", err
	}
	log, err := git(w.Path, "log", "--format=%h %s", "HEAD.."+ref)
	if err != nil {
		return "", err
	}
	var commits []string
	if log != "" {
		commits = strings.Split(log, "\n")
	}
	return "", &MovedError{Commits: commits}
}
