// Command r3 reviews a GitHub pull request in the terminal, by intent rather
// than by file. Run it inside a clone of the PR's repository.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/tui"
	"github.com/mpangrazzi/r3/internal/web"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, isTTY(os.Stdout) && os.Getenv("NO_COLOR") == ""))
}

func isTTY(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func run(args []string, stdout, stderr io.Writer, color bool) int {
	if len(args) > 0 && args[0] == "learn" {
		return runLearn(args[1:], os.Stdin, isTTY(os.Stdout), stdout, stderr)
	}
	if serveArgs, ok := extractServeArgs(args); ok {
		return runServe(serveArgs, stdout, stderr)
	}
	var o tui.Options
	fs := flag.NewFlagSet("r3", flag.ContinueOnError)
	fs.SetOutput(stderr)
	registerLLMFlags(fs, &o)
	fs.StringVar(&o.Theme, "colors", "", "color palette: textual-dark, tokyo-night, catppuccin, gruvbox, github-light, paper, paper-night (T cycles it)")
	version := fs.Bool("version", false, "print r3's version and exit")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: r3 [flags] [number|url|owner/repo#number|commit]")
		fmt.Fprintln(stderr, "       r3 serve [flags] [number|url|owner/repo#number|commit]")
		fmt.Fprintln(stderr, "       r3 learn [--repo owner/name]... | --forget")
		fmt.Fprintln(stderr, "       r3 doctor")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	pos := fs.Args()
	if len(pos) > 1 && !stoppedAtTerminator(args, pos) {
		if err := fs.Parse(pos[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		pos = append(pos[:1], fs.Args()...)
	}
	if len(pos) > 1 {
		fs.Usage()
		return 2
	}
	if *version || len(pos) == 1 && pos[0] == "version" {
		printVersion(stdout)
		return 0
	}
	if len(pos) == 1 && pos[0] == "learn" {
		fmt.Fprintln(stderr, "r3: r3 learn takes no such flags. It uses the claude model and effort saved with G. Run: r3 learn")
		return 2
	}
	o = tui.WithSettings(o)
	if len(pos) == 1 && pos[0] == "doctor" {
		checks := app.RunDoctor(o)
		fmt.Fprint(stdout, app.FormatDoctor(checks, color))
		if !app.DoctorOK(checks) {
			return 1
		}
		return 0
	}
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, "r3:", err)
		return 1
	}
	open := func() (*tui.Model, error) { return tui.OpenInbox(dir, o) }
	if len(pos) == 1 {
		open = func() (*tui.Model, error) { return tui.Open(dir, pos[0], o) }
	}
	m, err := open()
	if err != nil {
		fmt.Fprintln(stderr, "r3:", err)
		return 1
	}
	defer m.Close()
	p := tea.NewProgram(m)
	update := make(chan string, 1)
	if !m.IsCommit() {
		go checkUpdate(p, update)
	}
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(stderr, "r3:", err)
		return 1
	}
	select {
	case note := <-update:
		fmt.Fprintln(stderr, note)
	default:
	}
	return 0
}

// wrapWriter breaks lines longer than width between words, and indents what
// follows like the text of the line it belongs to. A line that is a file's
// path stays whole, so it can be copied.
type wrapWriter struct {
	w     io.Writer
	width int
}

var (
	hang     = regexp.MustCompile(`^ *([-+>] |\d+\. )*`)
	pathLine = regexp.MustCompile(`^ *(Wrote )?/`)
)

func (w wrapWriter) Write(p []byte) (int, error) {
	lines := strings.Split(string(p), "\n")
	for i, l := range lines {
		if ansi.StringWidth(l) > w.width && !pathLine.MatchString(l) {
			head := hang.FindString(l)
			// Wordwrap also breaks at hyphens, which would cut names and options.
			body := strings.ReplaceAll(l[len(head):], "-", "\ue000")
			body = strings.ReplaceAll(ansi.Wordwrap(body, w.width-len(head), ""), "\ue000", "-")
			lines[i] = head + strings.ReplaceAll(body, "\n", "\n"+strings.Repeat(" ", len(head)))
		}
	}
	_, err := io.WriteString(w.w, strings.Join(lines, "\n"))
	return len(p), err
}

// runLearn is r3 learn, which writes the Reviewer's Review Skill, or forgets it.
func runLearn(args []string, stdin *os.File, outIsTTY bool, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("r3 learn", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var repos []string
	fs.Func("repo", "also learn from your comments in this `owner/name`; repeat it for more", func(s string) error {
		repos = append(repos, s)
		return nil
	})
	forget := fs.Bool("forget", false, "delete what r3 learned about how you review")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: r3 learn [--repo owner/name]...\n       r3 learn --forget")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 || *forget && len(repos) > 0 {
		fs.Usage()
		return 2
	}
	if !isTTY(stdin) || !outIsTTY {
		fmt.Fprintln(stderr, "r3 learn: it shows and asks before each step, so run it in a terminal")
		return 1
	}
	if w, _, err := term.GetSize(os.Stdout.Fd()); err == nil && w > 20 {
		stdout = wrapWriter{stdout, min(w, 100)}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dir, err := os.Getwd()
	switch {
	case err != nil:
	case *forget:
		err = app.Forget(ctx, stdin, stdout)
	default:
		err = app.Learn(ctx, stdin, stdout, dir, repos, tui.WithSettings(tui.Options{}))
	}
	if err != nil {
		fmt.Fprintln(stderr, "r3 learn:", err)
		return 1
	}
	return 0
}

func registerLLMFlags(fs *flag.FlagSet, o *tui.Options) {
	fs.StringVar(&o.Provider, "provider", "", "LLM provider: claude, codex, agy, anthropic, openai, deepseek, openrouter, ollama, openai-compat (default $R3_PROVIDER, then claude)")
	fs.StringVar(&o.Model, "model", "", "LLM model or provider:model (e.g. deepseek:deepseek-chat, openai:gpt-4o, sonnet; default $R3_MODEL)")
	fs.StringVar(&o.Effort, "effort", "", "claude, codex or agy effort: low, medium, high, xhigh, max (G changes it mid-session)")
	fs.BoolVar(&o.NoLLM, "no-llm", false, "never run LLM; show the deterministic view")
}

var cliValueFlags = map[string]bool{
	"-provider": true, "--provider": true,
	"-model": true, "--model": true,
	"-effort": true, "--effort": true,
	"-colors": true, "--colors": true,
	"-addr": true, "--addr": true,
}

func isServeOnlyFlag(a string) bool {
	name, _, _ := strings.Cut(a, "=")
	return name == "-addr" || name == "--addr" || name == "-no-open" || name == "--no-open"
}

func stoppedAtTerminator(args, pos []string) bool {
	for i := 0; i < len(args)-len(pos); i++ {
		a := args[i]
		if a == "--" {
			return true
		}
		if len(a) > 1 && a[0] == '-' && cliValueFlags[a] && !strings.Contains(a, "=") {
			i++
		}
	}
	return false
}

func extractServeArgs(args []string) ([]string, bool) {
	sawServeFlag := false
	firstPos := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if len(a) > 1 && a[0] == '-' {
			if isServeOnlyFlag(a) {
				sawServeFlag = true
			}
			if cliValueFlags[a] && !strings.Contains(a, "=") {
				i++
			}
			continue
		}
		if !firstPos {
			firstPos = true
			if a == "serve" {
				out := make([]string, 0, len(args)-1)
				out = append(out, args[:i]...)
				out = append(out, args[i+1:]...)
				return out, true
			}
			if a == "doctor" {
				return nil, false
			}
		}
	}
	if sawServeFlag {
		return args, true
	}
	return nil, false
}

func runServe(args []string, stdout, stderr io.Writer) int {
	var o tui.Options
	addr := "127.0.0.1:0"
	noOpen := false
	fs := flag.NewFlagSet("r3 serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	registerLLMFlags(fs, &o)
	fs.StringVar(&o.Theme, "colors", "", "unused in web UI; accepted for flag compatibility")
	fs.StringVar(&addr, "addr", addr, "loopback listen address (127.0.0.1, localhost, or ::1)")
	fs.BoolVar(&noOpen, "no-open", false, "do not open the browser automatically")
	version := fs.Bool("version", false, "print r3's version and exit")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: r3 serve [flags] [number|url|owner/repo#number|commit]")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	pos := fs.Args()
	if len(pos) > 1 && !stoppedAtTerminator(args, pos) {
		if err := fs.Parse(pos[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		pos = append(pos[:1], fs.Args()...)
	}
	if len(pos) > 1 {
		fs.Usage()
		return 2
	}
	if *version {
		printVersion(stdout)
		return 0
	}
	if err := web.ValidateLoopbackAddr(addr); err != nil {
		fmt.Fprintln(stderr, "r3 serve:", err)
		return 2
	}
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, "r3 serve:", err)
		return 1
	}
	var target string
	if len(pos) == 1 {
		target = pos[0]
	}
	o = tui.WithSettings(o)
	srv, err := web.New(dir, target, o)
	if err != nil {
		fmt.Fprintln(stderr, "r3 serve:", err)
		return 1
	}
	defer srv.Close()
	ln, launchURL, err := srv.Listen(addr)
	if err != nil {
		fmt.Fprintln(stderr, "r3 serve:", err)
		return 1
	}
	fmt.Fprintf(stdout, "r3 serve listening on %s\n", launchURL)
	if !noOpen {
		openBrowser(launchURL, stderr)
	}
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serveErr := make(chan error, 1)
	go func() {
		err := httpSrv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serveErr <- err
	}()
	select {
	case err := <-serveErr:
		if err != nil {
			fmt.Fprintln(stderr, "r3 serve:", err)
			return 1
		}
		return 0
	case <-ctx.Done():
		srv.Close()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
		if err := <-serveErr; err != nil {
			fmt.Fprintln(stderr, "r3 serve:", err)
			return 1
		}
		return 0
	}
}

func openBrowser(url string, stderr io.Writer) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux":
		cmd = exec.Command("xdg-open", url)
	default:
		return
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(stderr, "r3 serve: could not open browser:", err)
		return
	}
	go func() { _ = cmd.Wait() }()
}

func checkUpdate(p *tea.Program, update chan<- string) {
	bi, ok := debug.ReadBuildInfo()
	if !ok || os.Getenv("R3_NO_UPDATE_CHECK") != "" {
		return
	}
	if _, ok := release(bi.Main.Version); !ok {
		return
	}
	latest, err := github.LatestRelease()
	if err != nil || !newer(latest, bi.Main.Version) {
		return
	}
	note := fmt.Sprintf("r3 %s is out (you have %s)", latest, bi.Main.Version)
	how := "curl -fsSL https://mpangrazzi.github.io/r3/install.sh | bash"
	if exe, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(exe); err == nil && strings.Contains(real, "/Cellar/") {
			how = "brew update && brew upgrade r3"
		}
	}
	update <- note + "; to update:\n  " + how
	p.Send(tui.UpdateAvailable(latest))
}

func release(v string) ([]int, bool) {
	parts := strings.Split(strings.TrimPrefix(v, "v"), ".")
	if !strings.HasPrefix(v, "v") || len(parts) != 3 {
		return nil, false
	}
	n := make([]int, 3)
	for i, s := range parts {
		if strings.Trim(s, "0123456789") != "" {
			return nil, false
		}
		var err error
		if n[i], err = strconv.Atoi(s); err != nil {
			return nil, false
		}
	}
	return n, true
}

func newer(latest, current string) bool {
	l, okL := release(latest)
	c, okC := release(current)
	return okL && okC && slices.Compare(l, c) > 0
}

func printVersion(w io.Writer) {
	v := "(devel)"
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		v = bi.Main.Version
	}
	fmt.Fprintln(w, "r3", v)
}
