// Package repo owns git: the Reviewer's clone, PR heads fetched from
// pull/N/head, the cached worktree each PR is reviewed in, and its diff.
// It never touches the clone's own working tree or current branch.
package repo

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/mpangrazzi/r3/internal/analysis"
)

// Repo is a local clone of a GitHub repository.
type Repo struct {
	Dir         string
	Owner, Name string
}

// Worktree is a PR checked out at its head in r3's cache.
type Worktree struct {
	Path string
	// Base is the merge-base of the PR's base branch and Head.
	Base, Head string
	// Note tells the Reviewer what Checkout did beyond the ordinary, if anything.
	Note string
}

// Check fails with the exact fix command when git is missing.
func Check() error {
	if _, err := exec.LookPath("git"); err != nil {
		fix := "see https://git-scm.com/downloads"
		if runtime.GOOS == "darwin" {
			fix = "xcode-select --install"
		}
		return fmt.Errorf("git is not installed. Fix: %s", fix)
	}
	return nil
}

var originRe = regexp.MustCompile(`github\.com[:/]([^/]+)/([^/]+?)(?:\.git)?/?$`)

// Find returns the clone containing dir and the GitHub repo its origin names.
func Find(dir string) (*Repo, error) {
	top, err := git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, errors.New("not inside a git clone. Run r3 from a clone of the PR's repository")
	}
	url, err := git(top, "config", "--get", "remote.origin.url")
	if err != nil {
		return nil, errors.New("this clone has no origin remote")
	}
	m := originRe.FindStringSubmatch(url)
	if m == nil {
		return nil, fmt.Errorf("origin %s is not a GitHub repository", url)
	}
	return &Repo{Dir: top, Owner: m[1], Name: m[2]}, nil
}

// maxDeepen caps one `git fetch --deepen` step; past it the Reviewer unshallows by hand.
const maxDeepen = 3200

// Checkout fetches PR number's head and its base branch into refs/r3/, then
// checks the head out, detached, in the PR's cached worktree, creating it on
// first use and reusing it after.
func (r *Repo) Checkout(number int, baseRef string) (Worktree, error) {
	ns := fmt.Sprintf("refs/r3/pull/%d/", number)
	refspecs := []string{
		fmt.Sprintf("+refs/pull/%d/head:%shead", number, ns),
		"+refs/heads/" + baseRef + ":" + ns + "base",
	}
	fetch := func(extra ...string) error {
		args := append([]string{"fetch", "--quiet", "--no-tags", "--no-write-fetch-head"}, extra...)
		_, err := git(r.Dir, append(append(args, "origin"), refspecs...)...)
		return err
	}
	if err := fetch(); err != nil {
		return Worktree{}, err
	}
	head, err := git(r.Dir, "rev-parse", ns+"head")
	if err != nil {
		return Worktree{}, err
	}
	base, err := git(r.Dir, "merge-base", ns+"base", head)
	var note string
	if err != nil {
		if shallow, _ := git(r.Dir, "rev-parse", "--is-shallow-repository"); shallow != "true" {
			return Worktree{}, err
		}
		// A shallow clone may lack the history joining base and head: deepen in doubling steps.
		for step := 50; err != nil && step <= maxDeepen; step *= 2 {
			if ferr := fetch(fmt.Sprintf("--deepen=%d", step)); ferr != nil {
				return Worktree{}, ferr
			}
			note = fmt.Sprintf("shallow clone: deepened history by %d commits to find the merge-base", step)
			base, err = git(r.Dir, "merge-base", ns+"base", head)
		}
		if err != nil {
			return Worktree{}, fmt.Errorf("no merge-base after deepening this shallow clone by %d commits. Fix: git fetch --unshallow", maxDeepen)
		}
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return Worktree{}, err
	}
	path := filepath.Join(cache, "r3", "worktrees", r.Owner, r.Name, strconv.Itoa(number))
	if _, err := os.Stat(path); err == nil {
		_, err = git(path, "checkout", "--quiet", "--detach", head)
		return Worktree{Path: path, Base: base, Head: head, Note: note}, err
	}
	if _, err := git(r.Dir, "worktree", "prune"); err != nil {
		return Worktree{}, err
	}
	_, err = git(r.Dir, "worktree", "add", "--quiet", "--detach", path, head)
	return Worktree{Path: path, Base: base, Head: head, Note: note}, err
}

// Diff is the PR's diff in git's patch format, base to head.
func (r *Repo) Diff(w Worktree) (string, error) {
	return gitRaw(r.Dir, "diff", "--no-color", "--no-ext-diff", "--find-renames",
		"--src-prefix=a/", "--dst-prefix=b/", w.Base, w.Head)
}

// Blob is path's content at rev, or nil where rev has no such file.
// ponytail: one git process per blob; batch through `git cat-file --batch` if large PRs need it.
func (r *Repo) Blob(rev, path string) []byte {
	out, err := gitRaw(r.Dir, "cat-file", "blob", rev+":"+path)
	if err != nil {
		return nil
	}
	return []byte(out)
}

// NoiseInput reads what Noise detection needs: the head's root .gitattributes
// and the first lines of each changed file's head blob.
func (r *Repo) NoiseInput(w Worktree) (analysis.Input, error) {
	in := analysis.Input{Heads: map[string]string{}}
	// A missing .gitattributes is normal.
	in.Attributes, _ = gitRaw(r.Dir, "show", w.Head+":.gitattributes")
	names, err := gitRaw(r.Dir, "diff", "--name-only", "--no-renames", "--diff-filter=d", "-z", w.Base, w.Head)
	if err != nil {
		return in, err
	}
	for _, f := range strings.Split(names, "\x00") {
		if f == "" {
			continue
		}
		if body, err := gitRaw(r.Dir, "show", w.Head+":"+f); err == nil {
			lines := strings.SplitN(body, "\n", 6)
			in.Heads[f] = strings.Join(lines[:min(5, len(lines))], "\n")
		}
	}
	return in, nil
}

func git(dir string, args ...string) (string, error) {
	out, err := gitRaw(dir, args...)
	return strings.TrimSpace(out), err
}

func gitRaw(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), strings.TrimSpace(string(ee.Stderr)))
		}
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}

// Prune removes the cached worktrees, and their refs/r3/pull/N/* refs, of the
// given PRs. PRs without a cached worktree are skipped. State is not touched.
func (r *Repo) Prune(numbers []int) error {
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	var errs []error
	for _, n := range numbers {
		path := filepath.Join(cache, "r3", "worktrees", r.Owner, r.Name, strconv.Itoa(n))
		if _, err := os.Stat(path); err != nil {
			continue
		}
		if _, err := git(r.Dir, "worktree", "remove", "--force", path); err != nil {
			errs = append(errs, err)
			continue
		}
		refs, err := git(r.Dir, "for-each-ref", "--format=%(refname)", fmt.Sprintf("refs/r3/pull/%d/", n))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for ref := range strings.FieldsSeq(refs) {
			if _, err := git(r.Dir, "update-ref", "-d", ref); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}
