// Package apptest is the App seam: it runs the real r3 TUI model inside a
// real temporary git clone, with fake gh and claude executables first on
// PATH, and reads back plain-text frames and the calls the fakes received.
package apptest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/tui"
)

// Owner and Repo name the fixture repository as GitHub would; HeadRef is
// the PR's branch.
const Owner, Repo, HeadRef = "acme", "widgets", "feature"

// PR describes the fixture pull request. Base is the tree on main. Head lists
// the files the PR changes on top of Base; an empty string deletes the file.
type PR struct {
	Number        int
	Title, Author string
	Body          string
	// Fork makes the head branch live in another repository, stranger's;
	// OrgFork makes an organization own it.
	Fork, OrgFork bool
	// MaintainerCanModify is the author's "allow edits from maintainers".
	MaintainerCanModify bool
	// NoPush takes the Reviewer's push access to the repository away.
	NoPush bool
	// Mine makes the Reviewer the PR's author.
	Mine       bool
	Base, Head map[string]string
}

// Reply is a canned answer a fake tool gives when its args start with Args,
// after waiting Delay. Files (path relative to its working directory →
// content) are written first, as an Edit agent would. Has, when set, must also
// be somewhere in the args: a field name tells one GraphQL query from another.
type Reply struct {
	Args           []string
	Has            string
	Stdout, Stderr string
	Code           int
	Delay          time.Duration
	Files          map[string]string
}

// Call is one recorded invocation of a fake tool.
type Call struct {
	Args  []string
	Stdin string
	Dir   string // the working directory it ran in
	Pid   int
}

type Harness struct {
	t testing.TB
	// Clone is the Reviewer's clone, where r3 runs.
	Clone string
	// Home is the temporary HOME; r3's cache and state live under it.
	Home string
	// Options are the command-line options r3 is started with.
	Options tui.Options
	// HeadRepo is the bare repository holding the PR's branch, HeadRef: the
	// origin itself, or the fork's for a Fork PR.
	HeadRepo string
	fakes    string
	tools    string
	git      string
	// origin, src and n: the fixture's remote, its working tree and PR number.
	origin, src string
	n           int
	meta        map[string]any // the PR node gh answers the metadata query with
	perm        string         // the Reviewer's viewerPermission
	slow        time.Duration  // how long gh takes to answer: see SlowNetwork
}

var (
	buildOnce sync.Once
	fakeBin   string
	sleepBin  string // resolved once, before New puts its own PATH in place
	buildErr  error
)

func buildFake() {
	if sleepBin, buildErr = exec.LookPath("sleep"); buildErr != nil {
		return
	}
	dir, err := os.MkdirTemp("", "r3fake")
	if err != nil {
		buildErr = err
		return
	}
	fakeBin = filepath.Join(dir, "fake")
	out, err := exec.Command("go", "build", "-o", fakeBin, "github.com/mpangrazzi/r3/internal/apptest/fake").CombinedOutput()
	if err != nil {
		buildErr = fmt.Errorf("building fake: %v\n%s", err, out)
	}
}

// New builds the origin repo with pr published as refs/pull/N/head, clones
// it, isolates HOME and PATH, and registers default gh replies for auth and
// PR metadata. Later Reply calls take precedence over the defaults.
func New(t testing.TB, pr PR) *Harness {
	t.Helper()
	buildOnce.Do(buildFake)
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	if pr.Title == "" {
		pr.Title = "Add widget sizes"
	}
	if pr.Author == "" {
		pr.Author = "octocat"
	}

	root := t.TempDir()
	t.Setenv("R3_NO_SPINNER", "1")
	h := &Harness{
		t:     t,
		Clone: filepath.Join(root, "clone"),
		Home:  filepath.Join(root, "home"),
		fakes: filepath.Join(root, "fakes"),
		tools: filepath.Join(root, "tools"),
		git:   realGit,
	}
	for _, d := range []string{h.Home, h.fakes, h.tools} {
		must(t, os.MkdirAll(d, 0o755))
	}
	for _, tool := range []string{"gh", "claude"} {
		must(t, os.Symlink(fakeBin, filepath.Join(h.fakes, tool)))
	}
	// git is real, behind a wrapper that records r3's calls (see GitCalls)
	// makes fetches as slow as SlowNetwork says, and fails to add a worktree
	// after FailWorktree.
	must(t, os.WriteFile(filepath.Join(h.tools, "git"), []byte(
		"#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$R3_FAKE_DIR/git.calls\"\n"+
			"[ \"$1 $2\" = 'worktree add' ] && [ -e \"$R3_FAKE_DIR/worktree.fail\" ] && { echo 'fatal: No space left on device' >&2; exit 128; }\n"+
			"[ \"$1\" = fetch ] && "+sleepBin+" \"${R3_FETCH_DELAY:-0}\"\nexec "+realGit+" \"$@\"\n"), 0o755))

	t.Setenv("HOME", h.Home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Fixture")
	t.Setenv("GIT_AUTHOR_EMAIL", "fixture@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Fixture")
	t.Setenv("GIT_COMMITTER_EMAIL", "fixture@example.com")
	t.Setenv("PATH", h.fakes+string(os.PathListSeparator)+h.tools)
	t.Setenv("R3_FAKE_DIR", h.fakes)

	origin := filepath.Join(root, Owner, Repo+".git")
	src := filepath.Join(root, "src")
	h.origin, h.src, h.n = origin, src, pr.Number
	h.Git(root, "init", "-q", "--bare", "-b", "main", origin)
	h.Git(root, "init", "-q", "-b", "main", src)
	writeTree(t, src, pr.Base)
	h.Git(src, "add", "-A")
	h.Git(src, "commit", "-q", "--allow-empty", "-m", "base")
	h.Git(src, "push", "-q", origin, "main")
	baseSHA := h.Git(src, "rev-parse", "HEAD")
	writeTree(t, src, pr.Head)
	h.Git(src, "add", "-A")
	h.Git(src, "commit", "-q", "--allow-empty", "-m", pr.Title)
	headSHA := h.Git(src, "rev-parse", "HEAD")
	h.Git(src, "push", "-q", origin, fmt.Sprintf("HEAD:refs/pull/%d/head", pr.Number))
	headRepo := Owner + "/" + Repo
	h.HeadRepo = origin
	if pr.Fork {
		headRepo, h.HeadRepo = "stranger/"+Repo, filepath.Join(root, "stranger", Repo+".git")
		h.Git(root, "init", "-q", "--bare", "-b", "main", h.HeadRepo)
	}
	h.Git(src, "push", "-q", h.HeadRepo, "HEAD:refs/heads/"+HeadRef)

	h.Git(root, "clone", "-q", origin, h.Clone)
	h.Git(h.Clone, "remote", "set-url", "origin", "https://github.com/"+Owner+"/"+Repo+".git")
	h.Git(h.Clone, "config", "url."+root+"/.insteadOf", "https://github.com/")

	var adds, dels, files int
	for l := range strings.SplitSeq(h.Git(src, "diff", "--numstat", baseSHA, headSHA), "\n") {
		var a, d int
		if _, err := fmt.Sscanf(l, "%d\t%d", &a, &d); err == nil {
			adds, dels, files = adds+a, dels+d, files+1
		}
	}
	owner := "User"
	if pr.OrgFork {
		owner = "Organization"
	}
	h.perm = "WRITE"
	if pr.NoPush {
		h.perm = "READ"
	}
	h.meta = map[string]any{
		"number": pr.Number, "title": pr.Title, "body": pr.Body, "maintainerCanModify": pr.MaintainerCanModify, "viewerDidAuthor": pr.Mine,
		"author":    map[string]any{"login": pr.Author},
		"additions": adds, "deletions": dels, "changedFiles": files,
		"baseRefName": "main", "baseRefOid": baseSHA, "headRefName": HeadRef, "headRefOid": headSHA, "isCrossRepository": pr.Fork,
		"headRepository": map[string]any{"nameWithOwner": headRepo, "owner": map[string]any{"__typename": owner}},
	}
	h.Reply("gh", Reply{Args: []string{"auth", "status"}})
	h.Reply("gh", Reply{Args: []string{"api", "graphql"}, Stdout: `{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[]}}}}}`})
	h.replyMeta()
	return h
}

func (h *Harness) replyMeta() {
	h.Reply("gh", Reply{Args: MetaArgs(h.n), Stdout: PRReply(h.perm, h.meta, nil), Delay: h.slow})
}

// MetaArgs is the start of r3's call for PR n's metadata.
func MetaArgs(n int) []string { return []string{"api", "graphql", "-F", fmt.Sprintf("number=%d", n)} }

// PRReply is gh's answer to the PR metadata query: the PR node, the
// Reviewer's permission and the repository's open PRs.
func PRReply(perm string, pr map[string]any, open []map[string]any) string {
	b, _ := json.Marshal(map[string]any{"data": map[string]any{"repository": map[string]any{
		"viewerPermission": perm, "pullRequest": pr, "pullRequests": map[string]any{"nodes": open}}}})
	return string(b)
}

// PRStates sets the state (OPEN, CLOSED or MERGED) gh reports for the
// given PRs of the repository when r3 asks which cached PRs to prune.
func (h *Harness) PRStates(states map[int]string) {
	h.t.Helper()
	var fields []string
	for n, st := range states {
		fields = append(fields, fmt.Sprintf(`"pr%d":{"state":%q}`, n, st))
	}
	h.Reply("gh", Reply{Args: []string{"api", "graphql", "-f", "owner=" + Owner, "-f", "repo=" + Repo, "-f"},
		Stdout: `{"data":{"repository":{` + strings.Join(fields, ",") + `}}}`})
}

// Status sets what gh answers r3's query for the PR's Status at its current
// head: the checks' rollup state, mergeable and the review decision.
func (h *Harness) Status(checks, mergeable, decision string) {
	h.t.Helper()
	h.Reply("gh", Reply{Args: []string{"api", "graphql"}, Has: "statusCheckRollup", Stdout: fmt.Sprintf(
		`{"data":{"repository":{"pullRequest":{"headRefOid":%q,"mergeable":%q,"reviewDecision":%q,"commits":{"nodes":[{"commit":{"statusCheckRollup":{"state":%q}}}]}}}}}`,
		h.meta["headRefOid"], mergeable, decision, checks)})
}

// SlowNetwork makes every default gh answer (auth, PR metadata, threads) and
// every git fetch take d, as a slow or distant GitHub would.
func (h *Harness) SlowNetwork(d time.Duration) {
	h.t.Helper()
	h.slow = d
	h.t.Setenv("R3_FETCH_DELAY", fmt.Sprintf("%.3f", d.Seconds()))
	h.Reply("gh", Reply{Args: []string{"auth", "status"}, Delay: d})
	h.Reply("gh", Reply{Args: []string{"api", "graphql"}, Stdout: `{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[]}}}}}`, Delay: d})
	h.replyMeta()
}

// FirstPaint runs r3 on arg as main does, in a real Bubble Tea program at a
// w×ht terminal, and returns the time from tui.Open to the first frame that
// contains want. Commands run concurrently, as they do for the Reviewer, and
// the program quits at that frame, leaving slower commands behind.
func (h *Harness) FirstPaint(arg string, w, ht int, want string) time.Duration {
	h.t.Helper()
	start := time.Now()
	m, err := tui.Open(h.Clone, arg, h.Options)
	if err != nil {
		h.t.Fatalf("r3 %s: %v", arg, err)
	}
	defer m.Close()
	p := &painter{m: m, want: want}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tea.NewProgram(p, tea.WithContext(ctx), tea.WithInput(nil), tea.WithOutput(io.Discard),
		tea.WithWindowSize(w, ht), tea.WithoutSignals(), tea.WithColorProfile(colorprofile.TrueColor)).Run()
	if p.at.IsZero() {
		h.t.Fatalf("r3 never showed %q:\n%s", want, ansi.Strip(m.View().Content))
	}
	return p.at.Sub(start)
}

// painter wraps r3's model and notes when a frame first contains want.
type painter struct {
	m    tea.Model
	want string
	at   time.Time
}

func (p *painter) Init() tea.Cmd { return p.m.Init() }

func (p *painter) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	p.m, cmd = p.m.Update(msg)
	if strings.Contains(ansi.Strip(p.m.View().Content), p.want) {
		p.at = time.Now()
		return p, tea.Quit
	}
	return p, cmd
}

func (p *painter) View() tea.View { return p.m.View() }

// MoveHead force-pushes refs/pull/N/head and the PR's branch to a new commit
// that applies files (as in PR.Head) on top of the previous head, as an
// Author's push would.
func (h *Harness) MoveHead(files map[string]string) {
	h.t.Helper()
	writeTree(h.t, h.src, files)
	h.Git(h.src, "add", "-A")
	h.Git(h.src, "commit", "-q", "--allow-empty", "-m", "push")
	h.Git(h.src, "push", "-q", "-f", h.origin, fmt.Sprintf("HEAD:refs/pull/%d/head", h.n))
	h.Git(h.src, "push", "-q", "-f", h.HeadRepo, "HEAD:refs/heads/"+HeadRef)
	h.meta["headRefOid"] = h.Git(h.src, "rev-parse", "HEAD")
	h.replyMeta()
}

// DropBase deletes the PR's base branch on the remote, as after a stack merges.
func (h *Harness) DropBase() {
	h.t.Helper()
	h.Git(h.origin, "update-ref", "-d", "refs/heads/main")
}

// Reply registers a canned answer for a fake tool. The newest matching reply wins.
func (h *Harness) Reply(tool string, r Reply) {
	h.t.Helper()
	path := filepath.Join(h.fakes, tool+".replies")
	var rs []Reply
	if b, err := os.ReadFile(path); err == nil {
		must(h.t, json.Unmarshal(b, &rs))
	}
	b, err := json.Marshal(append([]Reply{r}, rs...))
	must(h.t, err)
	must(h.t, os.WriteFile(path, b, 0o644))
}

// FailWorktree makes r3's next `git worktree add` fail, or work again.
func (h *Harness) FailWorktree(fail bool) {
	h.t.Helper()
	p := filepath.Join(h.fakes, "worktree.fail")
	if fail {
		must(h.t, os.WriteFile(p, nil, 0o644))
	} else {
		must(h.t, os.Remove(p))
	}
}

// Reachable lets r3 clone the fixture repository from github.com, as it does
// for a PR opened outside a clone.
func (h *Harness) Reachable() {
	h.t.Helper()
	p := filepath.Join(h.fakes, "gitconfig")
	must(h.t, os.WriteFile(p, []byte("[url \"file://"+filepath.Dir(h.Clone)+"/\"]\n\tinsteadOf = https://github.com/\n"), 0o644))
	h.t.Setenv("GIT_CONFIG_GLOBAL", p)
}

// GitCalls returns r3's git invocations so far, each as its space-joined args.
func (h *Harness) GitCalls() []string {
	h.t.Helper()
	b, err := os.ReadFile(filepath.Join(h.fakes, "git.calls"))
	if os.IsNotExist(err) {
		return nil
	}
	must(h.t, err)
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// Shallow advances the origin's main by a commit, then replaces the Clone
// with a depth-1 clone, so the PR's base is cut off from its history.
// (file:// because git ignores --depth for plain local paths.)
func (h *Harness) Shallow() {
	h.t.Helper()
	h.Git(h.src, "checkout", "-q", "-b", "trunk", "HEAD~1")
	h.Git(h.src, "commit", "-q", "--allow-empty", "-m", "main moves on")
	h.Git(h.src, "push", "-q", h.origin, "trunk:main")
	must(h.t, os.RemoveAll(h.Clone))
	h.Git(filepath.Dir(h.Clone), "clone", "-q", "--depth", "1", "file://"+h.origin, h.Clone)
	h.Git(h.Clone, "remote", "set-url", "origin", "https://github.com/"+Owner+"/"+Repo+".git")
	h.Git(h.Clone, "config", "url.file://"+filepath.Dir(filepath.Dir(h.origin))+"/.insteadOf", "https://github.com/")
}

// Calls returns every invocation of a fake tool so far, in order.
func (h *Harness) Calls(tool string) []Call {
	h.t.Helper()
	b, err := os.ReadFile(filepath.Join(h.fakes, tool+".calls"))
	if os.IsNotExist(err) {
		return nil
	}
	must(h.t, err)
	var calls []Call
	for l := range strings.SplitSeq(strings.TrimSpace(string(b)), "\n") {
		var c Call
		must(h.t, json.Unmarshal([]byte(l), &c))
		calls = append(calls, c)
	}
	return calls
}

// Fake puts a fake tool on PATH; it records its calls and answers with Reply.
func (h *Harness) Fake(tool string) {
	h.t.Helper()
	must(h.t, os.Symlink(fakeBin, filepath.Join(h.fakes, tool)))
}

// Remove takes a tool (gh, claude or git) off PATH.
func (h *Harness) Remove(tool string) {
	h.t.Helper()
	if err := os.Remove(filepath.Join(h.fakes, tool)); err != nil {
		must(h.t, os.Remove(filepath.Join(h.tools, tool)))
	}
}

// Git runs the real git in dir and returns its trimmed stdout.
func (h *Harness) Git(dir string, args ...string) string {
	h.t.Helper()
	cmd := exec.Command(h.git, args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		stderr := ""
		if ee, ok := err.(*exec.ExitError); ok {
			stderr = string(ee.Stderr)
		}
		h.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, stderr)
	}
	return strings.TrimSpace(string(out))
}

// Start opens r3 with arg (a PR number or URL) in the clone at a w×ht
// terminal, without running the commands Init schedules.
func (h *Harness) Start(arg string, w, ht int) (*Screen, error) {
	return h.StartIn(h.Clone, arg, w, ht)
}

// StartIn is Start with r3 run from dir instead of the clone.
func (h *Harness) StartIn(dir, arg string, w, ht int) (*Screen, error) {
	m, err := tui.Open(dir, arg, tui.WithSettings(h.Options))
	if err != nil {
		return nil, err
	}
	s := &Screen{t: h.t, m: m, pending: []tea.Cmd{m.Init()}}
	s.send(tea.WindowSizeMsg{Width: w, Height: ht})
	return s, nil
}

// StartInbox opens r3 with no arguments in the clone, without settling.
func (h *Harness) StartInbox(w, ht int) *Screen { return h.StartInboxIn(h.Clone, w, ht) }

// StartInboxIn is StartInbox with r3 run from dir instead of the clone.
func (h *Harness) StartInboxIn(dir string, w, ht int) *Screen {
	m, err := tui.OpenInbox(dir, tui.WithSettings(h.Options))
	if err != nil {
		h.t.Fatal(err)
	}
	s := &Screen{t: h.t, m: m, pending: []tea.Cmd{m.Init()}}
	s.send(tea.WindowSizeMsg{Width: w, Height: ht})
	return s
}

// OpenMap is Start followed by Settle, staying on the 1 Map landing tab.
func (h *Harness) OpenMap(arg string, w, ht int) *Screen {
	h.t.Helper()
	s, err := h.Start(arg, w, ht)
	if err != nil {
		h.t.Fatalf("r3 %s: %v", arg, err)
	}
	s.Settle()
	return s
}

// Open is Start followed by Settle, then switches to the Diff tab for
// diff-focused tests.
func (h *Harness) Open(arg string, w, ht int) *Screen {
	h.t.Helper()
	s := h.OpenMap(arg, w, ht)
	s.Keys("tab")
	return s
}

// Screen is a running r3 model driven synchronously.
type Screen struct {
	t         testing.TB
	m         tea.Model
	pending   []tea.Cmd
	clipboard string
}

func (s *Screen) send(msg tea.Msg) {
	var cmd tea.Cmd
	s.m, cmd = s.m.Update(msg)
	s.pending = append(s.pending, cmd)
}

// Settle runs scheduled commands, feeding their messages back, until none remain.
func (s *Screen) Settle() {
	for s.Step() {
	}
}

// Step runs scheduled commands until one delivers a message, so that a test
// can look at r3 while later work is still pending. It reports whether a
// message was delivered.
func (s *Screen) Step() bool {
	for len(s.pending) > 0 {
		cmd := s.pending[0]
		s.pending = s.pending[1:]
		if cmd == nil {
			continue
		}
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			s.pending = append(s.pending, msg...)
		default:
			if clip, ok := clipboardOf(msg); ok {
				s.clipboard = clip
				continue
			}
			if e, ok := runExec(msg); ok {
				s.send(e)
				continue
			}
			s.send(msg)
			return true
		}
	}
	return false
}

func clipboardOf(msg tea.Msg) (string, bool) {
	v := reflect.ValueOf(msg)
	if v.Kind() == reflect.String && v.Type().Name() == "setClipboardMsg" {
		return v.String(), true
	}
	return "", false
}

// runExec runs what tea.Exec scheduled (Bubble Tea keeps its message type
// private, hence reflection) and returns the callback's message.
// It reads execMsg{cmd ExecCommand, fn ExecCallback} by field position, as
// in charm.land/bubbletea/v2 v2.3.0, the version go.mod pins. Recheck it on
// every Bubble Tea upgrade: a reordered or renamed field breaks it.
func runExec(msg tea.Msg) (tea.Msg, bool) {
	v := reflect.ValueOf(msg)
	if v.Kind() != reflect.Struct || v.Type().Name() != "execMsg" {
		return nil, false
	}
	field := func(i int) any {
		f := reflect.New(v.Type()).Elem()
		f.Set(v)
		f = f.Field(i)
		return reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Interface()
	}
	err := field(0).(tea.ExecCommand).Run()
	return field(1).(tea.ExecCallback)(err), true
}

// Press is Keys without settling: what a key schedules stays pending, as a
// background job that has not finished yet, until Settle or Step runs it.
func (s *Screen) Press(keys ...string) {
	for _, k := range keys {
		s.send(keyMsg(s.t, k))
	}
}

func keyMsg(t testing.TB, k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	}
	if c, ok := strings.CutPrefix(k, "ctrl+"); ok && len(c) == 1 {
		return tea.KeyPressMsg{Code: rune(c[0]), Mod: tea.ModCtrl}
	}
	r := []rune(k)
	if len(r) != 1 {
		t.Fatalf("apptest: unknown key %q", k)
	}
	return tea.KeyPressMsg{Code: r[0], Text: k}
}

// Keys presses each key in turn ("j", "enter", "esc", ...) and settles the
// commands each key schedules. Work pending from before stays pending.
func (s *Screen) Keys(keys ...string) {
	for _, k := range keys {
		msg := keyMsg(s.t, k)
		before := s.pending
		s.pending = nil
		s.send(msg)
		s.Settle()
		s.pending = before
	}
}

// Send delivers msg and settles the commands it schedules.
func (s *Screen) Send(msg tea.Msg) {
	before := s.pending
	s.pending = nil
	s.send(msg)
	s.Settle()
	s.pending = before
}

// Clipboard returns the last string written via tea.SetClipboard.
func (s *Screen) Clipboard() string { return s.clipboard }

// Close shuts r3 down as main does when the program exits.
func (s *Screen) Close() {
	s.m.(interface{ Close() }).Close()
}

// Styled is the current view with its ANSI styling.
func (s *Screen) Styled() string {
	return s.m.View().Content
}

// Frame is the current view as plain text, colour stripped.
func (s *Screen) Frame() string {
	return ansi.Strip(s.m.View().Content)
}

func writeTree(t testing.TB, dir string, files map[string]string) {
	for name, content := range files {
		p := filepath.Join(dir, name)
		if content == "" {
			must(t, os.Remove(p))
			continue
		}
		must(t, os.MkdirAll(filepath.Dir(p), 0o755))
		must(t, os.WriteFile(p, []byte(content), 0o644))
	}
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
