package tui

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
)

type overlay int

const (
	noOverlay overlay = iota
	helpOverlay
	paletteOverlay
	signalsOverlay
	searchOverlay
	settingsOverlay
	agentsOverlay
	aboutOverlay
)

// keyDef is one key: the dispatcher runs do, the `?` overlay lists key and
// help, and the `:` palette fuzzy-matches name and runs do, so none can drift.
// do is nil for keys still handled by Update's own switch; they are listed
// for help only (follow-up: route them through this table).
type keyDef struct {
	key, name, help string
	do              func(*Model) tea.Cmd
}

var keyTable = sync.OnceValue(func() []keyDef {
	return append([]keyDef{
		{"tab", "switch tab", "switch between the Map (Code Areas and how they connect) and the Diff", nil},
		{"j/k", "move", "move down / up", nil},
		{"l/enter", "in", "go in", nil},
		{"h/esc", "out", "go out", nil},
		{"d", "full diff", "full diff of a Noise Change", nil},
		{"+", "expand", "expand the Change: surrounding lines, whole file, back", (*Model).expandChange},
		{"s", "side-by-side", "toggle side-by-side diff (needs 160+ columns)", (*Model).toggleSide},
		{"z", "zoom diff", "toggle full-width code pane (hide/show sidebar)", (*Model).toggleZoom},
		{"T", "colors", "cycle the color palette (also ctrl+t in the Inbox, --colors at launch)", func(m *Model) tea.Cmd {
			label, cmd := m.cycleColorTheme()
			m.note = "Colors: " + label
			return cmd
		}},
		{"{", "prev stack PR", "open the parent (down-stack) PR in a stacked PR chain", (*Model).prevStackPR},
		{"}", "next stack PR", "open the child (up-stack) PR in a stacked PR chain", (*Model).nextStackPR},
		{"ctrl+r", "refresh", "read the PR again from GitHub: a new head, the review threads", (*Model).refreshKey},
		{"O", "open on GitHub", "open the PR in the browser, for CI logs and the conversation", (*Model).openBrowser},
		{"i", "about this PR", "the PR's description, its conversation, and the review threads on files outside the diff", (*Model).openAbout},
		{">", "next thread", "jump to the next unresolved review thread", (*Model).nextThread},
		{"g", "write the Overview", "g twice: the model writes the Overview in 3 levels (the PR's Goal, its Code Areas, each Change's role); opening a PR only loads it from the cache", (*Model).writeOverview},
		{"G", "analysis settings", "model, effort, and the prompts for the Goal, Code Areas, Insights, Edits and commit messages; saved for every PR", (*Model).openSettings},
		{"o", "open in editor", "open the current line in $EDITOR in the PR worktree", (*Model).openEditor},
		{"x", "mark reviewed", "toggle the Reviewed mark of the Change (x twice: delete a Draft Comment in the pending review)", (*Model).toggleReviewed},
		{"c", "comment", "in code: add or edit a Draft Comment on the line or selected range", nil},
		{"S", "suggest change", "in code: suggest a replacement for the line or selected range (RIGHT side)", nil},
		{"v", "select range", "in code: start a line range; j/k extend, c comments, S suggests, esc cancels", nil},
		{"P", "pending review", "the pending review: e edit, S suggestion, x twice delete, m move one that lost its line to the summary, s submit", nil},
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
		{"Y", "approve", "Y twice: approve the PR on GitHub, with the pending Review's Draft Comments; with a summary, read it first", (*Model).approve},
		{"M", "approve and merge", "M twice: approve, then merge by your default method, only if the head is still the one you see", (*Model).merge},
		{"q", "quit", "quit (back to the inbox when opened from it)", nil},
	}, append(append(insightKeys(), editKeys()...),
		keyDef{"A", "agent sessions", "Presets and Agent Sessions: start a Preset on the PR as a background claude session, attach to it, draft comments from it. The Preset mine reviews the way you do: run r3 learn to teach it", (*Model).openAgents})...)
})

// twice reports whether k is pressed a second time in a row, for a key that
// costs money, acts on GitHub or throws words away. The first press says what the second does.
func (m *Model) twice(k, what string) bool {
	if m.armed == k {
		m.disarm()
		return true
	}
	m.armed, m.armedNote = k, k+" again "+what
	return false
}

// search is the state of `/`: while typing (ov == searchOverlay) and after
// enter, while n/N step through hits.
type search struct {
	q     input
	hits  []app.SearchHit
	at    int
	prior nav
	kept  bool // enter pressed: n/N and esc belong to the search
}

type editorDoneMsg struct{ err error }

// noteMsg is a background command's line for the status bar.
type noteMsg string

// viewKey is Update's hook for overlays, search stepping and the table keys.
func (m *Model) viewKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	k := msg.String()
	if k == "ctrl+c" {
		return nil, false
	}
	if k != "tab" {
		m.note = ""
	}
	switch m.ov {
	case helpOverlay, signalsOverlay, aboutOverlay:
		page := max(1, m.overlayRows()-1)
		switch k {
		case "esc", "q", "?":
			m.ov = noOverlay
		case "i":
			if m.ov == aboutOverlay {
				m.ov = noOverlay
			}
		case "O":
			if m.ov == aboutOverlay {
				return m.openBrowser(), true
			}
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
	case settingsOverlay:
		return m.settingsKey(msg), true
	case searchOverlay:
		m.searchKey(msg)
		return nil, true
	}
	if m.review == nil || len(m.review.Themes) == 0 {
		if k == "?" || k == ":" || k == "i" {
			return keyByName(k).do(m), true
		}
		return nil, false
	}
	if p := &m.ins.page; m.ins.open && p.limit > 0 {
		step := max(1, m.drawerH()-3)
		switch k {
		case "pgdown":
			m.look(p.finding)
			p.offset = min(p.limit, p.offset+step)
			return nil, true
		case "pgup":
			p.offset = max(0, p.offset-step)
			return nil, true
		}
	}
	if m.sr.kept {
		switch k {
		case "n", "N":
			step := 1
			if k == "N" {
				step = -1
			}
			m.stepSearch(step)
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

// lists reports whether help and the palette show d; A still explains why
// Agent Sessions cannot run when pressed.
func (m *Model) lists(d keyDef) bool { return d.key != "A" || m.agentsOffered() }

// viewKeys names the view in focus and its keys of the table, the ones `?`
// lists first. A key it leaves out is listed with the others.
func (m *Model) viewKeys() (view string, keys []string) {
	switch {
	case m.review == nil:
		return "", nil
	case m.nav.tab == mapTab:
		return "On the Map", []string{"j/k", "l/enter", "g", "n", "Y", "M"}
	case m.nav.focus == inCode:
		return "In code", []string{"j/k", "h/esc", "c", "S", "v", "r/R", ">", "x", "n", "o", "+", "s"}
	case m.nav.focus == onTheme:
		return "On a Code Area", []string{"j/k", "l/enter", "n", "N", "u", "space", "e"}
	}
	return "On a Change", []string{"x", "n", "N", "u", "j/k", "l/enter", "h/esc", "+", "d", "space", "e"}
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
	case "down", "ctrl+n":
		if len(cmds) > 0 {
			m.sel = clamp(m.sel+1, 0, len(cmds)-1)
		}
	case "up", "ctrl+p":
		if len(cmds) > 0 {
			m.sel = clamp(m.sel-1, 0, len(cmds)-1)
		}
	case "enter":
		m.ov = noOverlay
		if m.sel >= 0 && m.sel < len(cmds) {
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
		if (m.review == nil || len(m.review.Themes) == 0) && d.key != "?" && d.key != "T" {
			continue
		}
		if d.do != nil && m.lists(d) && app.Fuzzy(m.q.text, d.name) {
			out = append(out, d)
		}
	}
	// A word that starts with the query beats a scattered match.
	q := strings.ToLower(m.q.text)
	starts := func(d keyDef) bool {
		n := strings.ToLower(d.name)
		return strings.HasPrefix(n, q) || strings.Contains(n, " "+q)
	}
	slices.SortStableFunc(out, func(a, b keyDef) int {
		switch {
		case starts(a) && !starts(b):
			return -1
		case starts(b) && !starts(a):
			return 1
		}
		return 0
	})
	return out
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
	m.refreshSearch(nil)
}

func (m *Model) refreshSearch(prev *analysis.Review) {
	s := &m.sr
	hits := app.FindHits(m.review, s.q.text)
	at := 0
	if prev != nil && len(s.hits) > 0 {
		old := s.hits[s.at]
		id := prev.Themes[old.Theme].ChangeIDs[old.Change]
		for i, hit := range hits {
			if hit.Line == old.Line && m.review.Themes[hit.Theme].ChangeIDs[hit.Change] == id {
				at = i
				break
			}
		}
	}
	s.hits, s.at = hits, at
	if len(hits) > 0 {
		m.jump(hits[at])
		return
	}
	m.nav = s.prior
	m.nav.open = maps.Clone(s.prior.open)
	if s.kept {
		m.sr = search{}
	}
}

func (m *Model) stepSearch(d int) {
	m.sr.at = (m.sr.at + d + len(m.sr.hits)) % len(m.sr.hits)
	m.jump(m.sr.hits[m.sr.at])
}

// jump moves to a hit: line < 0 selects the Change, else its diff line.
func (m *Model) jump(h app.SearchHit) {
	m.nav.tab = diffTab
	m.nav.open[h.Theme] = true
	m.nav.theme, m.nav.change = h.Theme, h.Change
	m.nav.focus = onChange
	if h.Line >= 0 {
		m.nav.focus = inCode
		p := m.posOf(m.change().ID)
		p.line, p.sub = h.Line, 0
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

// expandChange steps the code pane through the Change's hunks, its enclosing
// symbol, and the whole file.
func (m *Model) expandChange() tea.Cmd {
	if m.nav.focus == onTheme {
		return nil
	}
	c := m.change()
	m.expand[c.ID] = (m.expand[c.ID] + 1) % 3
	step := fmt.Sprintf("±%d lines of context", app.ExpandFallbackLines)
	if c.End > 0 {
		step = "enclosing " + c.Symbol
	}
	m.note = []string{"hunk only", step, "whole file"}[m.expand[c.ID]]
	return nil
}

type editorKind int

const (
	_ editorKind = iota
	edGoto
	edColon
	edLineFlag
)

type editorSpec struct {
	kind editorKind
	gui  bool
}

var editorSpecs = map[string]editorSpec{
	"code":          {edGoto, true},
	"code-insiders": {edGoto, true},
	"cursor":        {edGoto, true},
	"codium":        {edGoto, true},
	"windsurf":      {edGoto, true},
	"agy":           {edGoto, true},
	"antigravity":   {edGoto, true},
	"zed":           {edColon, true},
	"subl":          {edColon, true},
	"sublime":       {edColon, true},
	"sublime_text":  {edColon, true},
	"mate":          {edColon, true},
	"hx":            {edColon, false},
	"helix":         {edColon, false},
	"goland":        {edLineFlag, true},
	"idea":          {edLineFlag, true},
	"pycharm":       {edLineFlag, true},
	"webstorm":      {edLineFlag, true},
	"rubymine":      {edLineFlag, true},
	"clion":         {edLineFlag, true},
	"phpstorm":      {edLineFlag, true},
	"rider":         {edLineFlag, true},
	"fleet":         {edLineFlag, true},
}

func editorLineArgs(spec editorSpec, extra []string, target string, line int) []string {
	switch spec.kind {
	case edGoto:
		return append(slices.Clone(extra), "--goto", fmt.Sprintf("%s:%d", target, line))
	case edColon:
		return append(slices.Clone(extra), fmt.Sprintf("%s:%d", target, line))
	case edLineFlag:
		return append(slices.Clone(extra), "--line", strconv.Itoa(line), target)
	default:
		return append(slices.Clone(extra), fmt.Sprintf("+%d", line), target)
	}
}

func (m *Model) editorTarget() (file string, line int, note string) {
	if m.wt.Path == "" {
		return "", 0, "worktree is not ready yet"
	}
	if m.rv.phase == reviewing {
		if len(m.rv.draft.Comments) == 0 {
			return "", 0, ""
		}
		d := m.rv.draft.Comments[clamp(m.rv.sel, 0, len(m.rv.draft.Comments)-1)]
		if _, err := os.Stat(filepath.Join(m.wt.Path, d.Path)); err != nil {
			return "", 0, d.Path + " does not exist in the PR head"
		}
		return d.Path, max(1, d.Line), ""
	}
	if m.review == nil || len(m.review.Themes) == 0 {
		return "", 0, ""
	}
	var c *analysis.Change
	if m.nav.focus == onTheme {
		t := m.review.Themes[m.nav.theme]
		if len(t.ChangeIDs) == 0 {
			return "", 0, ""
		}
		c = m.review.Changes[t.ChangeIDs[0]]
	} else {
		c = m.change()
	}
	line = m.editorLine(c)
	if line == 0 {
		return "", 0, c.File + " does not exist in the PR head"
	}
	return c.File, line, ""
}

func (m *Model) editorLine(c *analysis.Change) int {
	if m.nav.focus == inCode || (m.nav.focus == onChange && m.posOf(c.ID).line > 0) {
		from := max(0, m.cursorAt().line)
		for _, l := range slices.Concat(c.Lines[from:], c.Lines[:from]) {
			if l.New > 0 {
				return l.New
			}
		}
		return 0
	}
	for _, l := range c.Lines {
		if l.Kind != ' ' && l.New > 0 {
			return l.New
		}
	}
	for _, l := range c.Lines {
		if l.New > 0 {
			return l.New
		}
	}
	return 0
}

func (m *Model) openEditor() tea.Cmd {
	file, line, note := m.editorTarget()
	if note != "" {
		m.note = note
		return nil
	}
	if file == "" {
		return nil
	}
	ed := strings.Fields(cmp.Or(os.Getenv("EDITOR"), os.Getenv("VISUAL")))
	if len(ed) == 0 {
		m.note = "set $EDITOR to open files"
		return nil
	}
	base := strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(filepath.Base(ed[0])), ".exe"), ".cmd")
	spec := editorSpecs[base]
	target := file
	if spec.gui {
		target = filepath.Join(m.wt.Path, file)
	}
	cmd := exec.Command(ed[0], editorLineArgs(spec, ed[1:], target, line)...)
	cmd.Dir = m.wt.Path
	wantsWait := slices.Contains(ed[1:], "-w") || slices.Contains(ed[1:], "--wait")
	if spec.gui && !wantsWait {
		m.note = fmt.Sprintf("Opened %s:%d in %s", file, line, filepath.Base(ed[0]))
		return func() tea.Msg { return editorDoneMsg{cmd.Run()} }
	}
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return editorDoneMsg{err} })
}

// boxOverlay reports whether an overlay replaces the panes with its box;
// search types in the status line instead.
func (m *Model) boxOverlay() bool { return m.ov != noOverlay && m.ov != searchOverlay }

// overlayView is the box that replaces the panes while an overlay is open.
// Help and Signals scroll from ovTop, with a marker while more is below.
func (m *Model) overlayView(h, y int) string {
	lines := m.overlayLines()
	total := len(lines)
	rows := max(1, h-2)
	top := 0
	if m.ov == paletteOverlay {
		// Keep the selected palette item visible when the list overflows.
		selRow := m.sel + 2
		if selRow >= rows {
			top = selRow - rows + 1
		}
		lines = lines[min(top, len(lines)):]
	} else if len(lines) > rows {
		top = min(m.ovTop, len(lines)-rows)
		lines = lines[top:]
		if len(lines) > rows {
			keys := "j/k or PgUp/PgDn"
			if m.ov == settingsOverlay {
				keys = "PgUp/PgDn"
			}
			lines = append(lines[:rows-1:rows-1], dim.Render(fmt.Sprintf("↓ %d more below · %s scroll", len(lines)-rows+1, keys)))
		}
	}
	title := "Help"
	switch m.ov {
	case paletteOverlay:
		title = "Command Palette"
	case signalsOverlay:
		title = "Signals"
	case settingsOverlay:
		title = "Analysis settings"
	case agentsOverlay:
		title = "Agent Sessions"
	case aboutOverlay:
		title = "About"
	}
	return m.renderPanel(paneOverlay, 0, y, title, "esc closes", lines, m.w, h, true, currentPalette.cardBG, scrollInfo{top: top, visible: rows, total: total})
}

func (m *Model) overlayRows() int {
	extra := 0
	if m.stackLine() != "" {
		extra++
	}
	return max(1, m.h-4-extra)
}

func (m *Model) overlayLines() []string {
	var lines []string
	iw := panelInnerW(m.w)
	switch m.ov {
	case helpOverlay:
		lines = []string{" " + bold.Render("Keys") + dim.Render("  (j/k scroll · esc closes)"), ""}
		view, first := m.viewKeys()
		place := func(d keyDef) int {
			if i := slices.Index(first, d.key); i >= 0 {
				return i
			}
			return len(first)
		}
		keys := slices.Clone(keyTable())
		slices.SortStableFunc(keys, func(a, b keyDef) int { return place(a) - place(b) })
		if len(first) > 0 {
			lines = append(lines, " "+bold.Render(view))
		}
		for i, d := range keys {
			if i > 0 && i == len(first) {
				lines = append(lines, "", " "+bold.Render("Other keys"))
			}
			if d.key == "" || !m.lists(d) {
				continue
			}
			kCol := " " + accent.Render(fmt.Sprintf("%-9s", d.key))
			descW := max(16, iw-13)
			wrapped := strings.Split(ansi.Wrap(d.help, descW, ""), "\n")
			for i, wl := range wrapped {
				if i == 0 {
					lines = append(lines, kCol+"  "+wl)
				} else {
					lines = append(lines, strings.Repeat(" ", 12)+wl)
				}
			}
		}
	case signalsOverlay:
		lines = m.signalOverlay()
	case settingsOverlay:
		lines = m.settingsLines(iw)
	case agentsOverlay:
		lines = m.agentsLines(iw)
	case aboutOverlay:
		lines = m.aboutLines(iw)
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

type UpdateAvailable string
