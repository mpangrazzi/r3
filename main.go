// Command r3 reviews a GitHub pull request in the terminal, by intent rather
// than by file. Run it inside a clone of the PR's repository.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/tui"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, stdoutIsTTY() && os.Getenv("NO_COLOR") == ""))
}

func stdoutIsTTY() bool {
	fi, err := os.Stdout.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func run(args []string, stdout, stderr io.Writer, color bool) int {
	var o tui.Options
	fs := flag.NewFlagSet("r3", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&o.Provider, "provider", "", "LLM provider: claude, codex, agy, anthropic, openai, deepseek, openrouter, ollama, openai-compat (default $R3_PROVIDER, then claude)")
	fs.StringVar(&o.Model, "model", "", "LLM model or provider:model (e.g. deepseek:deepseek-chat, openai:gpt-4o, sonnet; default $R3_MODEL)")
	fs.StringVar(&o.Effort, "effort", "", "claude, codex or agy effort: low, medium, high, xhigh, max (G changes it mid-session)")
	fs.StringVar(&o.Theme, "colors", "", "color palette: textual-dark, tokyo-night, catppuccin, gruvbox, github-light (T cycles it)")
	fs.BoolVar(&o.NoLLM, "no-llm", false, "never run LLM; show the deterministic view")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: r3 [flags] [number|url|owner/repo#number|commit]")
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
	if len(pos) > 1 {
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
	update <- note + "; to update:\n  curl -fsSL https://mpangrazzi.github.io/r3/install.sh | bash"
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
