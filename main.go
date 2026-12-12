// Command r3 reviews a GitHub pull request in the terminal, by intent rather
// than by file. Run it inside a clone of the PR's repository.
package main

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/tui"
)

func main() {
	if len(os.Args) > 2 {
		fmt.Fprintln(os.Stderr, "usage: r3 [number|url]")
		os.Exit(2)
	}
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "r3:", err)
		os.Exit(1)
	}
	open := func() (*tui.Model, error) { return tui.OpenInbox(dir) }
	if len(os.Args) == 2 {
		open = func() (*tui.Model, error) { return tui.Open(dir, os.Args[1]) }
	}
	m, err := open()
	if err != nil {
		fmt.Fprintln(os.Stderr, "r3:", err)
		os.Exit(1)
	}
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "r3:", err)
		os.Exit(1)
	}
}
