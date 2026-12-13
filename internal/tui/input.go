package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// input is a one-line-at-a-time text field: typed text, backspace, enter to
// submit, esc to cancel. It is reusable by anything that needs the Reviewer
// to type (thread replies, Draft Comments).
type input struct {
	on   bool
	text string
}

// key applies a key press while the input is on. Enter inserts nothing; the
// caller reads text when submit is true.
func (in *input) key(msg tea.KeyPressMsg) (submit, cancel bool) {
	switch msg.String() {
	case "enter":
		return strings.TrimSpace(in.text) != "", false
	case "esc":
		return false, true
	case "backspace":
		if r := []rune(in.text); len(r) > 0 {
			in.text = string(r[:len(r)-1])
		}
	default:
		in.text += msg.Text
	}
	return false, false
}

func (in *input) view() string { return "↳ " + in.text + "▏" }
