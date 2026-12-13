package tui

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type overlay int

const (
	noOverlay overlay = iota
	helpOverlay
	paletteOverlay
	signalsOverlay
	searchOverlay
)

// keyDef is one key: the dispatcher runs do, the `?` overlay lists key and
// help, and the `:` palette fuzzy-matches name and runs do, so none can drift.
// do is nil for keys still handled by Update's own switch; they are listed
// for help only (follow-up: route them through this table).
type keyDef struct {
	key, name, help string
	do              func(*Model) tea.Cmd
}

func keyTable() []keyDef {
	return append([]keyDef{
		{"j/k", "move", "move down / up", nil},
		{"l/enter", "in", "go in", nil},
		{"h/esc", "out", "go out", nil},
		{"d", "full diff", "full diff of a Noise Change", nil},
		{"+", "expand", "expand the Change: surrounding lines, whole file, back", (*Model).expandChange},
		{"s", "side-by-side", "toggle side-by-side diff (needs 160+ columns)", (*Model).toggleSide},
		{"o", "open in editor", "open the current line in $EDITOR in the PR worktree", (*Model).openEditor},
		{"x", "mark reviewed", "toggle the Reviewed mark of the Change (delete a Draft Comment in the pending review)", (*Model).toggleReviewed},
		{"c", "comment", "in code: Draft Comment on the line, or the selected range", nil},
		{"v", "select range", "in code: start a line range; j/k extend, c comments, esc cancels", nil},
		{"P", "pending review", "the pending review: e edit, x delete, s submit (comment, approve, request changes)", nil},
		{"r/R", "reply / resolve", "in code, on a thread: r reply, R resolve or unresolve", nil},
		{"n", "next unreviewed", "next unreviewed Change (n/N step search hits while a search is kept)", (*Model).nextUnreviewed},
		{"N", "previous unreviewed", "previous unreviewed Change", (*Model).prevUnreviewed},
		{"u", "new since my last review", "show only unreviewed Changes", (*Model).toggleNewOnly},
		{"/", "search", "search symbols, paths and diff text; n/N next/prev, esc back", (*Model).startSearch},
		{":", "palette", "command palette", func(m *Model) tea.Cmd { m.ov, m.q = paletteOverlay, input{on: true}; m.sel = 0; return nil }},
		{"?", "help", "this help; on a Change with a Signal over its threshold, explains the Signal", func(m *Model) tea.Cmd {
			m.ov, m.ovTop = helpOverlay, 0
			if m.onSignals() {
				m.ov = signalsOverlay
			}
			return nil
		}},
		{"", "signals", "explain this Change's Signals (palette)", func(m *Model) tea.Cmd { m.openSignals(); return nil }},
		{"q", "quit", "quit (back to the inbox when opened from it)", nil},
	}, append(insightKeys(), editKeys()...)...)
}

// search is the state of `/`: while typing (ov == searchOverlay) and after
// enter, while n/N step through hits.
type search struct {
	q     input
	hits  []hit
	at    int
	prior nav
	kept  bool // enter pressed: n/N and esc belong to the search
}

type hit struct{ theme, change, line int }

type editorDoneMsg struct{ err error }

// viewKey is Update's hook for overlays, search stepping and the table keys.
func (m *Model) viewKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	k := msg.String()
	if k == "ctrl+c" {
		return nil, false
	}
	m.note = ""
	switch m.ov {
	case helpOverlay, signalsOverlay:
		page := max(1, m.overlayRows()-1)
		switch k {
		case "esc", "q", "?":
			m.ov = noOverlay
		case "j", "down":
			m.ovTop++
		case "k", "up":
			m.ovTop--
		case "pgdown":
			m.ovTop += page
		case "pgup":
			m.ovTop -= page
		}
		m.ovTop = clamp(m.ovTop, 0, max(0, len(m.overlayLines())-m.overlayRows()))
		return nil, true
	case paletteOverlay:
		return m.paletteKey(msg), true
	case searchOverlay:
		m.searchKey(msg)
		return nil, true
	}
	if m.review == nil || len(m.review.Themes) == 0 {
		if k == "?" || k == ":" {
			return keyByName(k).do(m), true
		}
		return nil, false
	}
	if m.sr.kept {
		switch k {
		case "n", "N":
			m.stepSearch(map[string]int{"n": 1, "N": -1}[k])
			return nil, true
		case "esc":
			m.nav, m.sr = m.sr.prior, search{}
			return nil, true
		}
	}
	if d := keyByName(k); d != nil && d.do != nil {
		return d.do(m), true
	}
	return nil, false
}

func keyByName(k string) *keyDef {
	for _, d := range keyTable() {
		if (d.key == k || strings.HasPrefix(d.key, k+"/")) && d.do != nil {
			return &d
		}
	}
	return nil
}

func (m *Model) paletteKey(msg tea.KeyPressMsg) tea.Cmd {
	cmds := m.paletteMatches()
	switch msg.String() {
	case "down":
		m.sel = min(m.sel+1, len(cmds)-1)
	case "up":
		m.sel = max(m.sel-1, 0)
	case "enter":
		m.ov = noOverlay
		if m.sel < len(cmds) {
			return cmds[m.sel].do(m)
		}
	case "esc":
		m.ov = noOverlay
	default:
		m.q.key(msg)
		m.sel = 0
	}
	return nil
}

// paletteMatches are the runnable commands whose name contains the typed
// letters in order.
func (m *Model) paletteMatches() []keyDef {
	var out []keyDef
	for _, d := range keyTable() {
		if d.do != nil && fuzzy(m.q.text, d.name) {
			out = append(out, d)
		}
	}
	return out
}

func fuzzy(q, s string) bool {
	s = strings.ToLower(s)
	for _, r := range strings.ToLower(q) {
		i := strings.IndexRune(s, r)
		if i < 0 {
			return false
		}
		s = s[i+len(string(r)):]
	}
	return true
}

func (m *Model) startSearch() tea.Cmd {
	m.ov = searchOverlay
	m.sr = search{q: input{on: true}, prior: m.nav}
	m.sr.prior.open = maps.Clone(m.nav.open)
	return nil
}

func (m *Model) searchKey(msg tea.KeyPressMsg) {
	submit, cancel := m.sr.q.key(msg)
	switch {
	case cancel:
		m.nav, m.sr, m.ov = m.sr.prior, search{}, noOverlay
		return
	case submit:
		m.ov, m.sr.kept = noOverlay, len(m.sr.hits) > 0
		if !m.sr.kept {
			m.nav, m.sr = m.sr.prior, search{}
		}
		return
	}
	m.sr.hits, m.sr.at = m.findHits(m.sr.q.text), 0
	if len(m.sr.hits) > 0 {
		m.jump(m.sr.hits[0])
	} else {
		m.nav = m.sr.prior
	}
}

func (m *Model) stepSearch(d int) {
	m.sr.at = (m.sr.at + d + len(m.sr.hits)) % len(m.sr.hits)
	m.jump(m.sr.hits[m.sr.at])
}

// findHits lists, in tree order, Changes whose symbol or path contains q and
// each diff line whose text does (case-insensitive).
func (m *Model) findHits(q string) []hit {
	if q == "" {
		return nil
	}
	q = strings.ToLower(q)
	var hs []hit
	for ti, t := range m.review.Themes {
		for ci, id := range t.ChangeIDs {
			c := m.review.Changes[id]
			if strings.Contains(strings.ToLower(c.Symbol+" "+c.File), q) {
				hs = append(hs, hit{ti, ci, -1})
			}
			if c.Noise != "" {
				continue
			}
			for i, l := range c.Lines {
				if strings.Contains(strings.ToLower(l.Text), q) {
					hs = append(hs, hit{ti, ci, i})
				}
			}
		}
	}
	return hs
}

// jump moves to a hit: line < 0 selects the Change, else its diff line.
func (m *Model) jump(h hit) {
	m.nav.open[h.theme] = true
	m.nav.theme, m.nav.change = h.theme, h.change
	m.nav.focus = onChange
	if h.line >= 0 {
		m.nav.focus = inCode
		p := m.posOf(m.change().ID)
		p.line, p.sub = h.line, 0
	}
}

func (m *Model) toggleSide() tea.Cmd {
	if m.w < sideMinWidth {
		m.note = fmt.Sprintf("side-by-side needs %d+ columns; this terminal has %d", sideMinWidth, m.w)
		return nil
	}
	m.side = !m.side
	return nil
}

// funcContext is the first expansion of a Change with no enclosing symbol:
// in a file without a grammar, or an edit outside every symbol.
const funcContext = 12

// expandChange steps the code pane through the Change's hunks, its enclosing
// symbol, and the whole file.
func (m *Model) expandChange() tea.Cmd {
	if m.nav.focus == onTheme {
		return nil
	}
	c := m.change()
	m.expand[c.ID] = (m.expand[c.ID] + 1) % 3
	step := fmt.Sprintf("±%d lines of context", funcContext)
	if c.End > 0 {
		step = "enclosing " + c.Symbol
	}
	m.note = []string{"hunk only", step, "whole file"}[m.expand[c.ID]]
	return nil
}

func (m *Model) openEditor() tea.Cmd {
	if m.nav.focus == onTheme || m.wt.Path == "" {
		return nil
	}
	c := m.change()
	line, from := 0, 0
	if m.nav.focus == inCode {
		from = max(0, m.cursorAt().line)
	}
	for _, l := range append(c.Lines[from:], c.Lines[:from]...) {
		if l.New > 0 {
			line = l.New
			break
		}
	}
	if line == 0 {
		m.note = c.File + " does not exist in the PR head"
		return nil
	}
	ed := strings.Fields(os.Getenv("EDITOR"))
	if len(ed) == 0 {
		m.note = "set $EDITOR to open files"
		return nil
	}
	cmd := exec.Command(ed[0], append(ed[1:], fmt.Sprintf("+%d", line), c.File)...)
	cmd.Dir = m.wt.Path
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return editorDoneMsg{err} })
}

// overlayView is the box that replaces the panes while an overlay is open.
// Help and Signals scroll from ovTop, with a marker while more is below.
func (m *Model) overlayView(h int) string {
	lines := m.overlayLines()
	if rows := h - 2; m.ov != paletteOverlay && len(lines) > rows {
		lines = lines[min(m.ovTop, len(lines)-rows):]
		if len(lines) > rows {
			lines = append(lines[:rows-1:rows-1], dim.Render(fmt.Sprintf("↓ %d more below · j/k or PgUp/PgDn scroll", len(lines)-rows+1)))
		}
	}
	return box(lines, m.w, h, true)
}

// overlayRows is how many rows the overlay box shows: all but the header,
// the Goal line, the status line and the box's border.
func (m *Model) overlayRows() int { return m.h - 5 }

func (m *Model) overlayLines() []string {
	var lines []string
	switch m.ov {
	case helpOverlay:
		lines = []string{bold.Render("Keys") + dim.Render("  (esc closes)"), ""}
		for _, d := range keyTable() {
			if d.key != "" {
				lines = append(lines, fmt.Sprintf("%s  %s", accent.Render(fmt.Sprintf("%-8s", d.key)), d.help))
			}
		}
	case signalsOverlay:
		lines = m.signalOverlay()
	case paletteOverlay:
		lines = []string{": " + m.q.text + "▏", ""}
		for i, d := range m.paletteMatches() {
			lines = append(lines, cursor(i == m.sel, d.name+dim.Render("  "+d.key)))
		}
	}
	return lines
}

// searchStatus is the status line while a search is typed or being stepped.
func (m *Model) searchStatus() string {
	s := m.sr
	switch {
	case m.ov == searchOverlay:
		return ansi.Truncate(fmt.Sprintf(" /%s▏ %d matches · enter keep · esc back", s.q.text, len(s.hits)), m.w, "…")
	case s.kept:
		return dim.Render(ansi.Truncate(fmt.Sprintf(" /%s · %d/%d · n/N next/prev · esc back", s.q.text, s.at+1, len(s.hits)), m.w, "…"))
	}
	return ""
}
