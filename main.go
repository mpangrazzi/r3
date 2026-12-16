// Command r3 reviews a GitHub pull request in the terminal, by intent rather
// than by file. Run it inside a clone of the PR's repository.
package main

import (
	"flag"
	"fmt"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/tui"
)

func main() {
	os.Exit(run())
}

func run() int {
	var o tui.Options
	flag.StringVar(&o.Provider, "provider", "", "LLM provider: claude, codex, agy, anthropic, openai, deepseek, openrouter, ollama, openai-compat (default $R3_PROVIDER, then claude)")
	flag.StringVar(&o.Model, "model", "", "LLM model or provider:model (e.g. deepseek:deepseek-chat, openai:gpt-4o, sonnet; default $R3_MODEL)")
	flag.StringVar(&o.Effort, "effort", "", "claude, codex or agy effort: low, medium, high, xhigh, max (G changes it mid-session)")
	flag.StringVar(&o.Theme, "colors", "", "color palette: textual-dark, tokyo-night, catppuccin, gruvbox, github-light (T cycles it)")
	flag.BoolVar(&o.NoLLM, "no-llm", false, "never run LLM; show the deterministic view")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: r3 [--provider p] [--model m] [--effort e] [--colors c] [--no-llm] [number|url|commit]")
		flag.PrintDefaults()
	}
	flag.Parse()
	args := flag.Args()
	if len(args) > 1 {
		if err := flag.CommandLine.Parse(args[1:]); err != nil {
			return 2
		}
		args = append(args[:1], flag.Args()...)
	}
	if len(args) > 1 {
		flag.Usage()
		return 2
	}
	o = tui.WithSettings(o)
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "r3:", err)
		return 1
	}
	open := func() (*tui.Model, error) { return tui.OpenInbox(dir, o) }
	if len(args) == 1 {
		open = func() (*tui.Model, error) { return tui.Open(dir, args[0], o) }
	}
	m, err := open()
	if err != nil {
		fmt.Fprintln(os.Stderr, "r3:", err)
		return 1
	}
	defer m.Close()
	p := tea.NewProgram(m)
	update := make(chan string, 1)
	if !m.IsCommit() {
		go checkUpdate(p, update)
	}
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "r3:", err)
		return 1
	}
	select {
	case note := <-update:
		fmt.Fprintln(os.Stderr, note)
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
