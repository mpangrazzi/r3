// Package tui is r3's Bubble Tea app: it opens a PR and shows its Review in
// the Split layout (header, Goal bar, Theme → Change tree, code pane, status).
package tui

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3/formatters"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/alecthomas/chroma/v3/styles"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
)

var (
	dim     = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	bold    = lipgloss.NewStyle().Bold(true)
	accent  = lipgloss.NewStyle().Foreground(lipgloss.Color("212")).Bold(true)
	addSty  = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	delSty  = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	warn    = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	goalTag = lipgloss.NewStyle().Background(lipgloss.Color("212")).Foreground(lipgloss.Color("0")).Bold(true)
)

type focus int

const (
	onTheme focus = iota
	onChange
	inCode
)

// nav is all navigation state. change is meaningful only when focus is
// onChange or inCode. The code-pane cursor lives in Model.pos: see cursor.go.
type nav struct {
	focus         focus
	theme, change int
	open          map[int]bool
}

type Model struct {
	repo   *repo.Repo
	pr     github.PR
	review *analysis.Review // nil until the head is fetched and analysed
	err    error
	w, h   int
	nav    nav
	hl     map[string]string
	th     threadState
	rv     reviewState // Draft Comments and submit: see review.go
	// screen and inbox: see inbox.go. inbox is nil when r3 opened a PR directly.
	screen screen
	inbox  *inboxState
	full   map[string]bool // Noise Change IDs whose full diff is shown
	// parsing is true while review holds hunks and symbols are being parsed.
	parsing bool
	// view extras: see keys.go and view.go.
	ov     overlay
	ovTop  int   // first row shown of the help or Signals overlay
	q      input // the palette's query
	sel    int   // palette selection
	sr     search
	side   bool
	expand map[string]int // Change ID -> 0 hunk, 1 context lines, 2 whole file
	note   string         // one-off status message
	wt     repo.Worktree
	rd     reviewedState   // Reviewed marks: see reviewed.go
	vis    [2]int          // code rows highlighted lazily: first, last
	pos    map[string]*pos // code-pane cursor per Change ID
	llm    llmState        // the Goal and Themes overlay: see overview.go
	ins    insightState    // the Insight drawer: see insight.go
	ed     editState       // Edits: see edit.go
}

var prURL = regexp.MustCompile(`^https://github\.com/([^/]+)/([^/]+)/pull/(\d+)`)

// Open checks the environment, finds the clone containing dir and reads the
// metadata of the PR that arg (a number or a GitHub PR URL) names. The PR
// head is fetched later, by the command Init returns. A PR opened before is
// read from the cache, with no network call, and refreshed after the first
// paint (see refresh.go).
func Open(dir, arg string, o Options) (*Model, error) {
	if err := repo.Check(); err != nil {
		return nil, err
	}
	r, err := repo.Find(dir)
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(arg)
	if m := prURL.FindStringSubmatch(arg); m != nil {
		if !strings.EqualFold(m[1], r.Owner) || !strings.EqualFold(m[2], r.Name) {
			return nil, fmt.Errorf("%s is a PR in %s/%s, but this clone's origin is %s/%s", arg, m[1], m[2], r.Owner, r.Name)
		}
		n, err = strconv.Atoi(m[3])
	}
	if err != nil || n <= 0 {
		return nil, errors.New("usage: r3 <number|url>")
	}
	m := &Model{repo: r, nav: nav{open: map[int]bool{0: true}}, hl: map[string]string{}, full: map[string]bool{}, expand: map[string]int{}, llm: llmState{opts: o}}
	if lo, ok := loadLastOpen(r, n); ok {
		m.pr, m.wt = lo.PR, lo.WT
		return m, nil
	}
	if err := github.Check(); err != nil {
		return nil, err
	}
	m.pr, err = github.FetchPR(r.Owner, r.Name, n)
	return m, err
}

// checkedOutMsg says the PR's worktree is ready, at wt.
type checkedOutMsg struct {
	wt  repo.Worktree
	err error
}

// loadedMsg carries the hunk-level Review of the head wt is at, shown at
// once, and symbols, the command that parses both sides into the
// symbol-level Review.
type loadedMsg struct {
	head    string
	review  *analysis.Review
	symbols tea.Cmd
	err     error
}

func (m *Model) Init() tea.Cmd {
	if m.screen == inboxScreen {
		return m.initInbox()
	}
	var pruned tea.Cmd
	if m.inbox == nil { // else the Inbox pruned at launch
		pruned = prune(m.repo, m.pr.Number)
	}
	if wt := m.wt; wt.Path != "" { // from the cache: paint it, then ask GitHub
		return tea.Batch(func() tea.Msg { return checkedOutMsg{wt: wt} }, m.loadThreads(), m.refresh(), pruned)
	}
	r, pr := m.repo, m.pr
	return tea.Batch(m.loadThreads(), func() tea.Msg {
		wt, err := r.Checkout(pr.Number, pr.BaseRef)
		if err == nil {
			saveLastOpen(r, pr, wt)
		}
		return checkedOutMsg{wt, err}
	}, pruned)
}

// load reads the PR's diff into the hunk-level Review. Blobs are read through
// one process, kept open for the symbol parsing that follows.
func (m *Model) load(wt repo.Worktree) tea.Cmd {
	r := m.repo
	return func() tea.Msg {
		blobs, err := r.Blobs()
		if err != nil {
			return loadedMsg{head: wt.Head, err: err}
		}
		// The diff and the Noise input are independent git reads: overlap them.
		var diff string
		var diffErr error
		done := make(chan struct{})
		go func() {
			diff, diffErr = r.Diff(wt)
			close(done)
		}()
		var hunks *analysis.Review
		in, err := r.NoiseInput(wt, blobs)
		<-done
		if err = cmp.Or(err, diffErr); err == nil {
			hunks, err = analysis.Analyze(diff, in)
		}
		if err != nil {
			blobs.Close()
			return loadedMsg{head: wt.Head, err: err}
		}
		in.Blob = func(side analysis.Side, path string) []byte {
			if side == analysis.Base {
				return blobs.Get(wt.Base, path)
			}
			return blobs.Get(wt.Head, path)
		}
		return loadedMsg{head: wt.Head, review: hunks, symbols: func() tea.Msg {
			defer blobs.Close()
			review, _ := analysis.Analyze(diff, in) // the diff already parsed once
			return symbolsMsg{hunks: hunks, review: review}
		}}
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.inbox != nil {
		if cmd, ok := m.updateInbox(msg); ok {
			return m, cmd
		}
	}
	if k, ok := msg.(tea.KeyPressMsg); ok && m.ov != noOverlay {
		if cmd, ok := m.viewKey(k); ok {
			return m, cmd
		}
	}
	if cmd, ok := m.editUpdate(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.insightUpdate(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.reviewUpdate(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.threadUpdate(msg); ok {
		return m, cmd
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case checkedOutMsg:
		if m.wt, m.err, m.note = msg.wt, msg.err, cmp.Or(msg.wt.Note, m.note); m.err == nil {
			return m, tea.Batch(m.load(msg.wt), m.leftovers(msg.wt))
		}
	case loadedMsg:
		if msg.head != m.wt.Head { // the head moved meanwhile: symbols only closes its blobs
			return m, msg.symbols
		}
		m.review, m.err, m.parsing = msg.review, msg.err, msg.symbols != nil
		m.clampNav()
		return m, msg.symbols
	case refreshedMsg:
		return m, m.refreshed(msg)
	case symbolsMsg:
		return m, m.symbolsLoaded(msg)
	case overviewMsg:
		m.overviewLoaded(msg)
	case editorDoneMsg:
		if msg.err != nil {
			m.note = "editor: " + msg.err.Error()
		}
	case tea.KeyPressMsg:
		if cmd, ok := m.viewKey(msg); ok {
			return m, cmd
		}
		switch msg.String() {
		case "q", "ctrl+c":
			if m.inbox != nil && msg.String() == "q" {
				m.screen = inboxScreen
				return m, nil
			}
			return m, tea.Quit
		}
		if m.review == nil || len(m.review.Themes) == 0 {
			return m, nil
		}
		switch msg.String() {
		case "j", "down":
			m.move(1)
		case "k", "up":
			m.move(-1)
		case "l", "enter", "right":
			m.in()
		case "h", "esc", "left":
			m.out()
		case "d":
			if m.nav.focus != onTheme {
				id := m.review.Themes[m.nav.theme].ChangeIDs[m.nav.change]
				m.full[id] = !m.full[id]
			}
		}
	}
	return m, nil
}

// row is one line of the tree; change is -1 on a Theme header.
type row struct{ theme, change int }

func (m *Model) rows() []row {
	var rs []row
	for ti, t := range m.review.Themes {
		var cs []row
		for ci, id := range t.ChangeIDs {
			if !m.hidden(id) {
				cs = append(cs, row{ti, ci})
			}
		}
		if len(cs) == 0 && len(t.ChangeIDs) > 0 {
			continue // the filter left the Theme empty
		}
		rs = append(rs, row{ti, -1})
		if m.nav.open[ti] {
			rs = append(rs, cs...)
		}
	}
	return rs
}

// clampNav keeps the cursor inside a Review that replaced the one it was in.
func (m *Model) clampNav() {
	if m.review == nil {
		return
	}
	ts := m.review.Themes
	if len(ts) == 0 {
		m.nav.focus, m.nav.theme = onTheme, 0
		return
	}
	m.nav.theme = min(m.nav.theme, len(ts)-1)
	m.nav.change = min(m.nav.change, len(ts[m.nav.theme].ChangeIDs)-1)
}

func (m *Model) cursorRow(rs []row) int {
	at := row{m.nav.theme, -1}
	if m.nav.focus != onTheme {
		at.change = m.nav.change
	}
	return max(0, slices.Index(rs, at))
}

func (m *Model) move(d int) {
	if m.nav.focus == inCode {
		m.moveCursor(d)
		return
	}
	rs := m.rows()
	r := rs[clamp(m.cursorRow(rs)+d, 0, len(rs)-1)]
	m.nav.theme = r.theme
	if r.change < 0 {
		m.nav.focus = onTheme
	} else {
		m.nav.focus, m.nav.change = onChange, r.change
	}
}

func (m *Model) in() {
	switch m.nav.focus {
	case onTheme:
		if !m.nav.open[m.nav.theme] {
			m.nav.open[m.nav.theme] = true
		} else if len(m.review.Themes[m.nav.theme].ChangeIDs) > 0 {
			m.nav.focus, m.nav.change = onChange, 0
		}
	case onChange:
		m.nav.focus = inCode
	}
}

func (m *Model) out() {
	switch m.nav.focus {
	case inCode:
		m.nav.focus = onChange
	case onChange:
		m.nav.focus = onTheme
	default:
		m.nav.open[m.nav.theme] = false
	}
}

func (m *Model) change() *analysis.Change {
	t := m.review.Themes[m.nav.theme]
	return m.review.Changes[t.ChangeIDs[m.nav.change]]
}

func clamp(v, lo, hi int) int { return max(lo, min(v, hi)) }

func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

func (m *Model) render() string {
	if m.w == 0 {
		return ""
	}
	if m.screen == inboxScreen {
		return m.inboxView()
	}
	if m.rv.phase >= reviewing || m.rv.phase == composing && m.rv.edit >= 0 {
		return m.reviewView()
	}
	lw := m.leftW()
	bodyH := m.h - 3 - m.drawerH()
	var left, right []string
	switch {
	case m.err != nil:
		left = wrap("Could not open the PR: "+m.err.Error(), lw-2)
	case m.review == nil && m.wt.Path != "":
		left = []string{dim.Render("Reading the diff…")}
	case m.review == nil:
		left = []string{dim.Render(fmt.Sprintf("Fetching pull/%d/head…", m.pr.Number))}
	case len(m.review.Themes) == 0:
		left = []string{dim.Render("This PR changes nothing.")}
	default:
		rs := m.rows()
		cr := m.cursorRow(rs)
		// Only the rows in view are built: the pane keeps the cursor on its last row.
		h := max(0, bodyH-2)
		first := max(0, cr-h+1)
		for i, r := range rs[first:min(len(rs), first+h)] {
			i += first
			t := m.review.Themes[r.theme]
			var label string
			if r.change < 0 {
				label = m.themeLabel(r.theme, lw-4)
			} else {
				c := m.review.Changes[t.ChangeIDs[r.change]]
				label = "    " + c.Symbol + riskMark(c.Risk != "", "") + m.threadBadge(c) + overBadge(c) + m.reviewedTag(c.ID)
			}
			left = append(left, cursor(i == cr && m.nav.focus != inCode, label))
		}
		if m.nav.focus == onTheme {
			right = m.themeOverview(m.review.Themes[m.nav.theme])
		} else {
			c := m.change()
			top := 0
			if m.nav.focus == inCode {
				top = m.posOf(c.ID).top
			}
			m.vis = [2]int{top, top + bodyH}
			v := m.codeRows(c)
			if m.nav.focus == inCode {
				p := m.posOf(c.ID)
				if m.follow(v, p, bodyH-2) {
					v = m.codeRows(c) // rows near the new window are highlighted now
				}
				right = m.markCursor(v, m.cursorIn(v, p))[p.top:]
			} else {
				right = v.rows
			}
		}
		if e := m.editPane(); e != nil {
			right = e
		}
	}
	if m.ov == helpOverlay || m.ov == paletteOverlay || m.ov == signalsOverlay {
		return lipgloss.JoinVertical(lipgloss.Left, m.header(), m.goalLine(), m.overlayView(bodyH), m.status())
	}
	parts := []string{m.header(), m.goalLine(), lipgloss.JoinHorizontal(lipgloss.Top,
		box(left, lw, bodyH, m.nav.focus != inCode),
		box(right, m.w-lw, bodyH, m.nav.focus == inCode))}
	if m.drawerH() > 0 {
		parts = append(parts, m.drawerView())
	}
	return lipgloss.JoinVertical(lipgloss.Left, append(parts, m.status())...)
}

func (m *Model) header() string {
	return ansi.Truncate(bold.Render(fmt.Sprintf(" #%d %s ", m.pr.Number, m.pr.Title))+
		dim.Render(fmt.Sprintf(" @%s · +%d -%d · %d files", m.pr.Author, m.pr.Additions, m.pr.Deletions, m.pr.Files))+m.headerProgress()+m.editTag(), m.w, "…")
}

func (m *Model) goalLine() string {
	goal := m.pr.Title
	if m.review != nil && m.review.Goal != "" {
		goal = m.review.Goal
	}
	return ansi.Truncate(goalTag.Render(" GOAL ")+" "+goal, m.w, "…")
}

func (m *Model) status() string {
	if s := m.editStatus(); s != "" {
		return s
	}
	if s := m.searchStatus(); s != "" && m.rv.phase != composing {
		return s
	}
	if m.note != "" {
		return dim.Render(ansi.Truncate(" "+m.note, m.w, "…"))
	}
	if s := m.reviewStatus(); s != "" {
		return s
	}
	if s := m.threadStatus(); s != "" {
		return s
	}
	keys := " j/k move · l/enter in · h/esc out · d full diff of Noise · q quit"
	if m.nav.focus == inCode {
		keys = fmt.Sprintf(" c comment · v select range · P pending review (%d) · h out", len(m.rv.draft.Comments))
	}
	if m.parsing {
		keys += " · parsing symbols…"
	}
	if n := m.runningCount(); n > 0 {
		keys = fmt.Sprintf(" %d Insights running ·", n) + keys
	}
	if m.llm.status != "" {
		keys = " " + m.llm.status + " ·" + keys
	}
	if m.llm.notice != "" {
		keys = " " + m.llm.notice + " ·" + keys
	}
	if m.rd.only {
		keys = " new only ·" + keys
	}
	return dim.Render(ansi.Truncate(keys, m.w, "…"))
}

func (m *Model) themeOverview(t analysis.Theme) []string {
	out := []string{bold.Render(t.Title)}
	if t.Why != "" {
		out = append(out, dim.Render(t.Why))
	}
	out = append(out, "")
	if t.Noise {
		return append(out, m.noiseFiles(t)...)
	}
	for _, id := range t.ChangeIDs {
		c := m.review.Changes[id]
		out = append(out, c.Symbol, "    "+dim.Render(c.File+" · "+c.Kind))
	}
	return out
}

// codeRows renders the code pane of c.
func (m *Model) codeRows(c *analysis.Change) codeView {
	var owner []*github.Thread
	var drafts, rowOf []int
	pl := m.place(c)
	out := []string{bold.Render(c.Symbol) + dim.Render("  "+c.File+" · "+c.Kind) + riskMark(c.Risk != "", c.Risk), signalBadges(c, true)}
	if c.Noise != "" && !m.full[c.ID] {
		return codeView{rows: append(out, noiseSummary(c), "", dim.Render("press d for the full diff"))}
	}
	if m.side && m.w >= sideMinWidth {
		return m.sideRows(c)
	}
	lo, hi := m.posOf(c.ID).line, m.posOf(c.ID).line
	if m.rv.phase == selecting {
		lo, hi = min(m.rv.anchor, lo), max(m.rv.anchor, hi)
	}
	fill := m.context(c)
	num := func(n int) string {
		if n == 0 {
			return "    "
		}
		return fmt.Sprintf("%4d", n)
	}
	prev := 0 // the last head-side line shown
	for i, l := range c.Lines {
		for _, f := range fill[i] {
			out = append(out, m.ctxRow(c, f, len(out)))
		}
		if l.New > 0 {
			if len(fill[i]) == 0 && prev > 0 && l.New > prev+1 {
				out = append(out, dim.Render(fmt.Sprintf("          ⋯ %d lines", l.New-prev-1)))
			}
			prev = l.New
		}
		rowOf = append(rowOf, len(out))
		// Only rows in the visible window are built; the others are never shown.
		if len(out) < m.vis[0] || len(out) > m.vis[1] {
			out = append(out, "")
		} else {
			nums := dim.Render(num(l.Old) + " " + num(l.New))
			if m.rv.phase == selecting && i >= lo && i <= hi {
				nums = accent.Render(num(l.Old) + " " + num(l.New)) // inside the visual selection
			}
			code := m.highlightLine(c.File, l)
			switch l.Kind {
			case '+':
				out = append(out, nums+addSty.Render(" ▌+ ")+code)
			case '-':
				out = append(out, nums+delSty.Render(" ▌- ")+code)
			default:
				out = append(out, nums+"    "+code)
			}
		}
		out, owner = m.threadRows(out, owner, pl.at[i])
		rows, ks := m.draftRows(c, i)
		for len(drafts) < len(out) {
			drafts = append(drafts, -1)
		}
		out, drafts = append(out, rows...), append(drafts, ks...)
	}
	for _, f := range fill[len(c.Lines)] {
		out = append(out, m.ctxRow(c, f, len(out)))
	}
	if len(pl.elsewhere) > 0 {
		out = append(out, "", dim.Render("    elsewhere in "+c.File))
		out, owner = m.threadRows(out, owner, pl.elsewhere)
	}
	return codeView{out, owner, drafts, rowOf}
}

// maxHighlighted bounds the highlight cache: a full cache is dropped whole.
// ponytail: drop-all, not LRU; a scroll past it re-highlights one screen.
const maxHighlighted = 20000

// highlight colours one line of code. Tabs become spaces so that every cell
// is counted and boxes keep their exact width.
func (m *Model) highlight(file, text string) string {
	text = strings.ReplaceAll(text, "\t", "    ")
	k := file + "\x00" + text
	if s, ok := m.hl[k]; ok {
		return s
	}
	if len(m.hl) >= maxHighlighted {
		clear(m.hl)
	}
	lx := lexers.Match(file)
	if lx == nil {
		lx = lexers.Fallback
	}
	s := text
	if it, err := lx.Tokenise(text); err == nil {
		var b strings.Builder
		if formatters.Get("terminal16m").Format(&b, styles.Get("monokai"), it) == nil {
			s = strings.TrimRight(b.String(), "\n")
		}
	}
	m.hl[k] = s
	return s
}

func cursor(on bool, s string) string {
	if on {
		return accent.Render("▶ ") + bold.Render(s)
	}
	return "  " + s
}

func wrap(s string, w int) []string {
	return strings.Split(lipgloss.NewStyle().Width(max(1, w)).Render(s), "\n")
}

// window keeps the cursor row visible in a pane h rows tall.
func window(lines []string, cursor, h int) []string {
	if h < 1 {
		return nil
	}
	if cursor >= h {
		return lines[cursor-h+1:]
	}
	return lines
}

// box renders lines in a rounded border of exactly w×h cells.
func box(lines []string, w, h int, focused bool) string {
	iw, ih := w-2, h-2
	if iw < 1 || ih < 1 {
		return ""
	}
	out := make([]string, ih)
	for i := range out {
		if i < len(lines) {
			out[i] = ansi.Truncate(lines[i], iw, "…")
		}
	}
	c := lipgloss.Color("238")
	if focused {
		c = lipgloss.Color("212")
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(c).
		Width(w).Height(h).Render(strings.Join(out, "\n"))
}

// noiseSummary is the one line a Noise Change shows instead of its diff.
func noiseSummary(c *analysis.Change) string {
	add, del := c.Stat()
	return fmt.Sprintf("%s · %s · %s +%d -%d", c.File, c.Noise, c.Kind, add, del)
}
