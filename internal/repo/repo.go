// Package repo owns git: the Reviewer's clone, PR heads fetched from
// pull/N/head, the cached worktree each PR is reviewed in, and its diff.
// It never touches the clone's own working tree or current branch.
package repo

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/proc"
	"github.com/mpangrazzi/r3/internal/store"
)

// Repo is a local clone or cached bare clone of a GitHub repository.
type Repo struct {
	Dir         string
	Owner, Name string
	Bare        bool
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

var (
	originRe = regexp.MustCompile(`github\.com[:/]([^/]+)/([^/]+?)(?:\.git)?/?$`)
	slugRe   = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.-]*$`)
)

// ValidName reports whether s is a safe GitHub owner or repository name with
// no path separators, traversal segments, leading dash, or whitespace.
func ValidName(s string) bool {
	return s != "" && s != "." && s != ".." && slugRe.MatchString(s)
}

// OpenCached opens or initializes a bare git repository in r3's cache for
// owner/name, configured to authenticate HTTPS fetches through gh.
func OpenCached(owner, name string) (*Repo, error) {
	if !ValidName(owner) || !ValidName(name) {
		return nil, fmt.Errorf("invalid GitHub repository %q/%q", owner, name)
	}
	dir, err := store.Cache("clones", owner, name+".git")
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err == nil {
		return &Repo{Dir: dir, Owner: owner, Name: name, Bare: true}, nil
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(parent, ".init-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	origin := "https://github.com/" + owner + "/" + name + ".git"
	if _, err := git(tmp, "init", "--bare", "--quiet"); err != nil {
		return nil, err
	}
	if _, err := git(tmp, "remote", "add", "origin", origin); err != nil {
		return nil, err
	}
	if _, err := git(tmp, "config", "--local", "credential.https://github.com.helper", ""); err != nil {
		return nil, err
	}
	if _, err := git(tmp, "config", "--local", "--add", "credential.https://github.com.helper", "!gh auth git-credential"); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, dir); err != nil {
		if _, serr := os.Stat(filepath.Join(dir, "HEAD")); serr == nil {
			return &Repo{Dir: dir, Owner: owner, Name: name, Bare: true}, nil
		}
		return nil, err
	}
	return &Repo{Dir: dir, Owner: owner, Name: name, Bare: true}, nil
}

// Find returns the clone containing dir and the GitHub repo its origin names.
func Find(dir string) (*Repo, error) {
	// Both are on the way to the first paint: run them at once.
	var url string
	var urlErr error
	done := make(chan struct{})
	go func() {
		url, urlErr = git(dir, "config", "--get", "remote.origin.url")
		close(done)
	}()
	top, err := git(dir, "rev-parse", "--show-toplevel")
	<-done
	if err != nil {
		return nil, errors.New("not inside a git clone. Run r3 from a clone, or pass a PR URL: r3 https://github.com/owner/repo/pull/123")
	}
	if urlErr != nil {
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

// Checkout is Fetch, then AddWorktree.
func (r *Repo) Checkout(number int, baseRef, baseSHA string) (Worktree, error) {
	w, err := r.Fetch(number, baseRef, baseSHA)
	if err != nil {
		return Worktree{}, err
	}
	return r.AddWorktree(number, w)
}

func pullRef(number int) string { return fmt.Sprintf("refs/r3/pull/%d/", number) }

// Fetch fetches PR number's head and its base branch into refs/r3/. The
// Worktree it returns names them and has no Path yet: enough to read the
// diff, but not to run anything in. When the base branch is gone, as after a
// stack merges, the base is baseSHA, if known.
func (r *Repo) Fetch(number int, baseRef, baseSHA string) (Worktree, error) {
	ns := pullRef(number)
	refspecs := []string{
		fmt.Sprintf("+refs/pull/%d/head:%shead", number, ns),
		"+refs/heads/" + baseRef + ":" + ns + "base",
	}
	fetch := func(extra ...string) error {
		args := append([]string{"fetch", "--quiet", "--no-tags", "--no-write-fetch-head"}, extra...)
		_, err := git(r.Dir, append(append(args, "origin"), refspecs...)...)
		if err != nil && baseSHA != "" && strings.Contains(err.Error(), "refs/heads/"+baseRef) {
			refspecs[1] = "+" + baseSHA + ":" + ns + "base"
			_, err = git(r.Dir, append(append(args, "origin"), refspecs...)...)
		}
		return err
	}
	initialFetch := r.Bare
	if initialFetch {
		_, serr := os.Stat(filepath.Join(r.Dir, "shallow"))
		refs, rerr := git(r.Dir, "for-each-ref", "--count=1", "refs/r3/")
		initialFetch = os.IsNotExist(serr) && rerr == nil && refs == ""
	}
	if initialFetch {
		if err := fetch("--depth=50"); err != nil {
			msg := strings.ToLower(err.Error())
			if !strings.Contains(msg, "shallow") && !strings.Contains(msg, "dumb") {
				return Worktree{}, err
			}
			if err := fetch(); err != nil {
				return Worktree{}, err
			}
		}
	} else if err := fetch(); err != nil {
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
	return Worktree{Base: base, Head: head, Note: note}, nil
}

// addingWorktree lets one AddWorktree at a time touch a PR's folder: a
// Refresh can come while the first one still writes it.
var addingWorktree sync.Mutex

// AddWorktree checks w's head out, detached, in PR number's cached worktree,
// creating it on first use and reusing it after, and returns w with its Path.
func (r *Repo) AddWorktree(number int, w Worktree) (Worktree, error) {
	path, err := r.worktreePath(number)
	if err != nil {
		return w, err
	}
	addingWorktree.Lock()
	defer addingWorktree.Unlock()
	// A later Fetch owns the folder now: don't take it back to w's head.
	if head, err := git(r.Dir, "rev-parse", pullRef(number)+"head"); err != nil {
		return w, err
	} else if head != w.Head {
		return w, errors.New("the PR's head moved meanwhile")
	}
	if err := r.checkoutDetached(path, w.Head); err != nil {
		return w, err
	}
	w.Path = path
	return w, nil
}

// checkoutDetached creates or updates a detached worktree at path pointing to rev.
func (r *Repo) checkoutDetached(path, rev string) error {
	// Another r3 may be opening the same PR. A large checkout outlasts the
	// second store.Lock waits.
	unlock, err := store.Lock(path)
	for try := 1; err != nil && try < 30; try++ {
		unlock, err = store.Lock(path)
	}
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := os.Stat(path); err == nil {
		return r.moveWorktree(path, rev)
	}
	if _, err := git(r.Dir, "worktree", "prune"); err != nil {
		return err
	}
	_, err = git(r.Dir, "worktree", "add", "--quiet", "--detach", path, rev)
	return err
}

// moveWorktree puts the worktree at path on rev.
func (r *Repo) moveWorktree(path, rev string) error {
	// Without its own .git, git would act on a repository above path.
	if _, err := os.Stat(filepath.Join(path, ".git")); err != nil {
		return err
	}
	_, err := git(path, "checkout", "--quiet", "--detach", rev)
	if err == nil {
		return nil
	}
	// The folder may be another clone's, one PR having one folder: bring it
	// the commit only r has.
	if _, ferr := git(path, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", r.Dir, rev); ferr != nil {
		return err
	}
	_, err = git(path, "checkout", "--quiet", "--detach", rev)
	return err
}

func (r *Repo) worktreePath(number int) (string, error) {
	return store.Cache("worktrees", r.Owner, r.Name, strconv.Itoa(number))
}

// noAttributes keeps the Reviewer's own settings from turning code into
// "Binary files differ".
var noAttributes = []string{"-c", "core.attributesFile=" + os.DevNull, "-c", "core.bigFileThreshold=512m"}

// Diff is the PR's diff in git's patch format, base to head, as GitHub shows
// it: diff-tree ignores the Reviewer's diff settings (context lines, say),
// and the few it reads are pinned here. .gitattributes are the base's, not
// those of what is checked out, which can be the PR (needs git 2.43).
func (r *Repo) Diff(w Worktree) (string, error) {
	return gitRaw(r.Dir, append(slices.Clone(noAttributes), "-c", "attr.tree="+w.Base, "-c", "diff.suppressBlankEmpty=false", "-c", "diff.renameLimit=1000",
		"diff-tree", "-r", "-p", "--full-index", "--no-textconv", "--no-color", "--no-ext-diff", "--find-renames",
		"--src-prefix=a/", "--dst-prefix=b/", w.Base, w.Head)...)
}

// Renames maps the old name of each file renamed between two commits to its new one.
func (r *Repo) Renames(from, to string) (map[string]string, error) {
	out, err := gitRaw(r.Dir, append(slices.Clone(noAttributes), "-c", "diff.renameLimit=1000",
		"diff-tree", "-r", "-z", "--name-status", "--find-renames", "--diff-filter=R", from, to)...)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for f := strings.Split(out, "\x00"); len(f) >= 3; f = f[3:] { // R100, old, new
		names[f[1]] = f[2]
	}
	return names, nil
}

// LineDiff is the patch of one file between two commits, with no context
// lines. oldPath is its name in from.
func (r *Repo) LineDiff(from, to, oldPath, path string) (string, error) {
	renames := "--no-renames"
	if oldPath != path {
		renames = "--find-renames"
	}
	return gitRaw(r.Dir, append(slices.Clone(noAttributes), "--literal-pathspecs", "diff-tree", "-r", "-p", "-U0", "--text", "--full-index", "--no-textconv", "--no-color",
		"--no-ext-diff", renames, "--src-prefix=a/", "--dst-prefix=b/", from, to, "--", oldPath, path)...)
}

// ReadTreeFiles reads regular file blobs directly under dir at rev, ignoring
// subdirectories, symlinks, non-blobs, and (when match is non-nil) names match
// rejects. At most maxFiles matching entries, each no larger than maxBytes, are
// fetched in one pipelined batch. A missing dir returns an empty map and a nil
// error.
func (r *Repo) ReadTreeFiles(rev, dir string, maxFiles, maxBytes int, match func(string) bool) (map[string][]byte, error) {
	if maxFiles <= 0 || maxBytes <= 0 {
		return map[string][]byte{}, nil
	}
	dir = strings.Trim(dir, "/")
	args := []string{"ls-tree", "-l", "-z", rev}
	prefix := ""
	if dir != "" {
		prefix = dir + "/"
		args = append(args, "--", prefix)
	}
	raw, err := gitRaw(r.Dir, args...)
	if err != nil {
		return nil, err
	}
	var paths []string
	for entry := range strings.SplitSeq(raw, "\x00") {
		if entry == "" {
			continue
		}
		meta, path, ok := strings.Cut(entry, "\t")
		if !ok || strings.Contains(path, "\n") {
			continue
		}
		name, ok := strings.CutPrefix(path, prefix)
		if !ok || name == "" || strings.Contains(name, "/") {
			continue
		}
		if match != nil && !match(name) {
			continue
		}
		f := strings.Fields(meta)
		if len(f) != 4 || f[1] != "blob" || (f[0] != "100644" && f[0] != "100755") {
			continue
		}
		size, err := strconv.Atoi(f[3])
		if err != nil || size < 0 || size > maxBytes {
			continue
		}
		paths = append(paths, path)
		if len(paths) >= maxFiles {
			break
		}
	}
	if len(paths) == 0 {
		return map[string][]byte{}, nil
	}
	b, err := r.Blobs()
	if err != nil {
		return nil, err
	}
	defer b.Close()
	blobs := b.GetMany(rev, paths)
	out := make(map[string][]byte, len(blobs))
	for path, body := range blobs {
		out[strings.TrimPrefix(path, prefix)] = body
	}
	return out, nil
}

// Blobs reads file contents through one `git cat-file --batch` process, so
// that the thousands of blobs of a large PR cost one process, not one each.
// It is safe for concurrent use. Close it when done.
type Blobs struct {
	mu  sync.Mutex
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader // nil once the stream broke
}

func (r *Repo) Blobs() (*Blobs, error) {
	cmd := exec.Command("git", "cat-file", "--batch")
	cmd.Dir = r.Dir
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		in.Close()
		return nil, fmt.Errorf("git cat-file: %w", err)
	}
	return &Blobs{cmd: cmd, in: in, out: bufio.NewReader(out)}, nil
}

// Get is path's content at rev, or nil where rev has no such file.
// ponytail: a path with a newline breaks the batch protocol; feed `cat-file --batch -z` if one shows up.
func (b *Blobs) Get(rev, path string) []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.out == nil || strings.Contains(path, "\n") {
		return nil
	}
	body, err := b.read(rev + ":" + path)
	if err != nil {
		b.out = nil
	}
	return body
}

// read asks for one object. A missing one answers "<spec> missing".
func (b *Blobs) read(spec string) ([]byte, error) {
	if _, err := io.WriteString(b.in, spec+"\n"); err != nil {
		return nil, err
	}
	return b.readResp()
}

func (b *Blobs) readResp() ([]byte, error) {
	hdr, err := b.out.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(hdr, " missing\n") {
		return nil, nil
	}
	f := strings.Fields(hdr)
	if len(f) != 3 {
		return nil, nil
	}
	size, err := strconv.Atoi(f[2])
	if err != nil {
		return nil, fmt.Errorf("git cat-file: bad header %q", hdr)
	}
	body := make([]byte, size+1) // the content, then a newline
	if _, err := io.ReadFull(b.out, body); err != nil {
		return nil, err
	}
	if f[1] != "blob" {
		return nil, nil
	}
	return body[:size], nil
}

// GetMany fetches rev:path for all paths in one pipelined cat-file --batch
// pass. Missing objects and paths containing newlines are omitted.
func (b *Blobs) GetMany(rev string, paths []string) map[string][]byte {
	out := make(map[string][]byte, len(paths))
	b.batch(rev, paths, func(p string, body []byte) {
		if body != nil {
			out[p] = body
		}
	})
	return out
}

func (b *Blobs) batch(rev string, paths []string, fn func(path string, body []byte)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.out == nil || len(paths) == 0 {
		return
	}
	errCh := make(chan error, 1)
	go func() {
		bw := bufio.NewWriter(b.in)
		var werr error
		for _, p := range paths {
			if strings.Contains(p, "\n") {
				continue
			}
			if _, werr = bw.WriteString(rev); werr != nil {
				break
			}
			if werr = bw.WriteByte(':'); werr != nil {
				break
			}
			if _, werr = bw.WriteString(p); werr != nil {
				break
			}
			if werr = bw.WriteByte('\n'); werr != nil {
				break
			}
		}
		if werr == nil {
			werr = bw.Flush()
		}
		if werr != nil {
			_ = b.in.Close()
		}
		errCh <- werr
	}()
	var readErr error
	for _, p := range paths {
		if strings.Contains(p, "\n") {
			continue
		}
		body, err := b.readResp()
		if err != nil {
			readErr = err
			break
		}
		fn(p, body)
	}
	if readErr != nil {
		b.out = nil
		_ = b.in.Close()
		<-errCh
		return
	}
	if werr := <-errCh; werr != nil {
		b.out = nil
	}
}

// Close ends the cat-file process. Safe for concurrent and repeated calls.
func (b *Blobs) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cmd == nil {
		return nil
	}
	broken := b.out == nil
	b.out = nil
	closeErr := b.in.Close()
	if broken && b.cmd.Process != nil {
		_ = b.cmd.Process.Kill()
	}
	waitErr := b.cmd.Wait()
	b.cmd = nil
	if waitErr != nil && !broken {
		return waitErr
	}
	return closeErr
}

// NoiseInput reads what Noise detection needs: the base's root .gitattributes
// and the first lines of each changed file's head blob.
func (r *Repo) NoiseInput(w Worktree, b *Blobs) (analysis.Input, error) {
	names, err := gitRaw(r.Dir, "diff", "--name-only", "--no-renames", "--diff-filter=d", "-z", w.Base, w.Head)
	if err != nil {
		return analysis.Input{Heads: map[string]string{}}, err
	}
	var files []string
	for f := range strings.SplitSeq(names, "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return r.NoiseInputFor(w, b, files, nil, nil), nil
}

// NoiseInputFor reads .gitattributes at w.Base, for a PR's own copy could file
// its Changes as Noise, and the first lines of files at w.Head in a pipelined
// cat-file --batch pass, reusing added heads already read from the diff. If keepHead is non-nil, blobs for paths it receives are passed
// along so a following symbol pass can avoid reading head blobs twice.
func (r *Repo) NoiseInputFor(w Worktree, b *Blobs, files []string, added map[string]string, keepHead func(path string, body []byte)) analysis.Input {
	in := analysis.Input{Heads: make(map[string]string, len(files)+len(added))}
	for k, v := range added {
		in.Heads[k] = v
	}
	b.batch(w.Base, []string{".gitattributes"}, func(_ string, body []byte) { in.Attributes = string(body) })
	query := slices.DeleteFunc(slices.Clone(files), func(f string) bool { return f == "" })
	b.batch(w.Head, query, func(p string, body []byte) {
		if body != nil {
			in.Heads[p] = firstNLines(body, 5)
			if keepHead != nil {
				keepHead(p, body)
			}
		}
	})
	return in
}

// firstNLines returns the first n newline-delimited lines of b without
// converting the entire blob to a string.
func firstNLines(b []byte, n int) string {
	end := 0
	for range n {
		idx := bytes.IndexByte(b[end:], '\n')
		if idx < 0 {
			return string(b)
		}
		end += idx + 1
	}
	return string(b[:end-1])
}

func git(dir string, args ...string) (string, error) {
	out, err := gitRaw(dir, args...)
	return strings.TrimSpace(out), err
}

func gitRaw(dir string, args ...string) (string, error) {
	out, err := proc.Run(dir, nil, "git", args...)
	return string(out), err
}

// Cached lists the PRs that have a cached worktree.
func (r *Repo) Cached() ([]int, error) {
	dir, err := store.Cache("worktrees", r.Owner, r.Name)
	if err != nil {
		return nil, err
	}
	es, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var nums []int
	for _, e := range es {
		if n, err := strconv.Atoi(e.Name()); err == nil && e.IsDir() {
			nums = append(nums, n)
		}
	}
	return nums, nil
}

// Prune removes the cached worktrees, and their refs/r3/pull/N/* refs, of the
// given PRs. PRs without a cached worktree are skipped. State is not touched.
func (r *Repo) Prune(numbers []int) error {
	var errs []error
	for _, n := range numbers {
		path, err := r.worktreePath(n)
		if err != nil {
			return err
		}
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
