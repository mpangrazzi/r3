package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// input is a reusable text field supporting cursor movement, word delete,
// optional multi-line editing (ctrl+j / alt+enter), and enter/esc handling.
// back is the rune offset from the end of text (0 = cursor at end), so zero
// values work naturally when pre-filling text.
type input struct {
	on         bool
	text       string
	was        string // the text it opened with
	back       int
	multi      bool // allow inserting newlines via ctrl+j / alt+enter / shift+enter
	allowEmpty bool // allow submitting empty text on enter
}

func (in *input) insert(s string) {
	if !in.multi {
		s = strings.ReplaceAll(s, "\r\n", " ")
		s = strings.ReplaceAll(s, "\n", " ")
		s = strings.ReplaceAll(s, "\r", " ")
	}
	rs := []rune(in.text)
	pos := clamp(len(rs)-in.back, 0, len(rs))
	in.text = string(rs[:pos]) + s + string(rs[pos:])
}

// key applies a key press while the input is on. Enter inserts nothing; the
// caller reads text when submit is true.
func (in *input) key(msg tea.KeyPressMsg) (submit, cancel bool) {
	rs := []rune(in.text)
	pos := clamp(len(rs)-in.back, 0, len(rs))
	switch msg.String() {
	case "enter":
		if in.allowEmpty || strings.TrimSpace(in.text) != "" {
			return true, false
		}
		return false, false
	case "ctrl+j", "alt+enter", "shift+enter":
		if in.multi {
			in.insert("\n")
		}
	case "esc":
		return false, true
	case "left":
		if pos > 0 {
			in.back++
		}
	case "right":
		if in.back > 0 {
			in.back--
		}
	case "home", "ctrl+a":
		in.back = len(rs)
	case "end", "ctrl+e":
		in.back = 0
	case "backspace":
		if pos > 0 {
			in.text = string(rs[:pos-1]) + string(rs[pos:])
		}
	case "delete":
		if pos < len(rs) {
			in.text = string(rs[:pos]) + string(rs[pos+1:])
			in.back = max(0, in.back-1)
		}
	case "ctrl+w":
		if pos > 0 {
			i := pos
			for i > 0 && (rs[i-1] == ' ' || rs[i-1] == '\t') {
				i--
			}
			for i > 0 && rs[i-1] != ' ' && rs[i-1] != '\t' && rs[i-1] != '\n' {
				i--
			}
			in.text = string(rs[:i]) + string(rs[pos:])
		}
	case "ctrl+u":
		in.text = string(rs[pos:])
	default:
		if msg.Text != "" {
			in.insert(msg.Text)
		}
	}
	return false, false
}

// typed reports whether in holds words it did not open with.
func (in *input) typed() bool { return in.text != in.was && strings.TrimSpace(in.text) != "" }

func (in *input) withCursor() string {
	rs := []rune(in.text)
	pos := clamp(len(rs)-in.back, 0, len(rs))
	return visible(string(rs[:pos])) + "▏" + visible(string(rs[pos:]))
}

func (in *input) view() string { return "↳ " + in.withCursor() }

// viewWidth renders a single-line input panned horizontally to fit within w
// cells so the cursor ▏ is always visible even when typing long lines.
func (in *input) viewWidth(w int) string {
	full := in.view()
	if w <= 0 || ansi.StringWidth(full) <= w {
		return full
	}
	rs := []rune(in.text)
	pos := clamp(len(rs)-in.back, 0, len(rs))
	return panRunes([]rune(visible(string(rs[:pos]))), []rune(visible(string(rs[pos:]))), w, "↳ ", "↳ …")
}

func panRunes(before, after []rune, w int, lead, leadEllipsis string) string {
	leadW := ansi.StringWidth(lead)
	ellW := ansi.StringWidth(leadEllipsis)
	budget := max(1, w-ellW-1)
	width := 0
	start := len(before)
	for start > 0 {
		rw := ansi.StringWidth(string(before[start-1]))
		if width+rw > budget {
			break
		}
		width += rw
		start--
	}
	prefix := lead
	rem := max(0, w-leadW-1-width)
	if start > 0 {
		prefix = leadEllipsis
		rem = max(0, budget-width)
	}
	var tail strings.Builder
	for _, r := range after {
		rw := ansi.StringWidth(string(r))
		if rw > rem {
			break
		}
		tail.WriteRune(r)
		rem -= rw
	}
	return prefix + string(before[start:]) + "▏" + tail.String()
}

func (in *input) viewLines(w int) []string {
	lines := strings.Split(in.withCursor(), "\n")
	out := make([]string, len(lines))
	for i, l := range lines {
		if w > 0 && ansi.StringWidth(l) > w {
			if strings.ContainsRune(l, '▏') {
				lr := []rune(l)
				ci := 0
				for ci < len(lr) && lr[ci] != '▏' {
					ci++
				}
				l = panRunes(lr[:ci], lr[ci+1:], w, "", "…")
			} else {
				l = ansi.Truncate(l, w, "…")
			}
		}
		out[i] = l
	}
	return out
}
