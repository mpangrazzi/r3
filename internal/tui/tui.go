// Package tui is r3's Bubble Tea app: it opens a PR and shows its Review in
// the Split layout (header, Goal bar, Theme → Change tree, code pane, status).
package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/formatters"
	"github.com/alecthomas/chroma/v3/lexers"
	"github.com/alecthomas/chroma/v3/styles"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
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
	tab           tabMode
	focus         focus
	theme, change int
	top           int
	overviewTop   int
	open          map[int]bool
}

type Model struct {
	armed     string // the key pressed once of a twice key (see twice)
	armedNote string
	repo      *repo.Repo
	pr        github.PR
	review    *analysis.Review // nil until the head is fetched and analysed
	err       error
	w, h      int
	nav       nav
	hl        map[string]string
	lexers    map[string]chroma.Lexer // cached per file path
	fileLines map[string][]string     // cached head-side file lines for expanded Changes
	th        threadState
	gs        github.Status     // what GitHub last said of the PR: see status.go
	rv        reviewState       // Draft Comments and submit: see review.go
	acting    map[string]string // what a Y or M GitHub has not answered is doing, by the PR's reviewState.key
	// screen and inbox: see inbox.go. inbox is nil when r3 opened a PR directly.
	screen screen
	inbox  *inboxState
	full   map[string]bool // Noise Change IDs whose full diff is shown
	// parsing is true while review holds hunks and symbols are being parsed.
	parsing    bool
	themeStats []themeStat
	themeDone  []int
	codeCache  codeCache
	// view extras: see keys.go and view.go.
	ov           overlay
	ovTop        int   // first row shown of the help or Signals overlay
	q            input // the palette's query
	sel          int   // palette selection
	sr           search
	side         bool
	zoom         bool
	mp           mapState
	expand       map[string]int // Change ID -> 0 hunk, 1 context lines, 2 whole file
	note         string         // one-off status message
	update       string
	wt           repo.Worktree
	reviewWT     repo.Worktree   // the one review was made from: wt is ahead of it while a new head loads
	wtMaking     string          // the head whose worktree is being made, or "": see worktree.go
	wtErr        error           // why wt has no Path
	rd           reviewedState   // Reviewed marks: see reviewed.go
	vis          [2]int          // code rows highlighted lazily: first, last
	pos          map[string]*pos // code-pane cursor per Change ID
	llm          llmState        // the Goal and Themes overlay: see overview.go
	set          settingsPanel   // G's analysis settings: see settings.go
	ins          insightState
	ed           editState
	ag           agentsState // Agent Sessions: see agents.go
	ab           aboutState  // About: see about.go
	spinIdx      int
	spinning     bool
	treeY        int   // top terminal Y of the Theme tree content
	treeRows     []row // visible rows in the Theme tree (for mouse click)
	leftWidth    int
	drawerHeight int
	mouse        mouseState
}

func (m *Model) IsCommit() bool { return app.IsCommit(m.pr) }

func (m *Model) disarm() {
	m.armed, m.armedNote = "", ""
}

// Open checks the environment, finds the clone containing dir and reads the
// metadata of the PR that arg (a number or a GitHub PR URL) names. The PR
// head is fetched later, by the command Init returns. A PR opened before is
// read from the cache, with no network call, and refreshed after the first
// paint (see refresh.go).
func Open(dir, arg string, o Options) (*Model, error) {
	initTheme(o.Theme)
	r, pr, wt, _, err := app.OpenPR(dir, arg)
	if err != nil {
		return nil, err
	}
	return &Model{
		repo:   r,
		pr:     pr,
		wt:     wt,
		nav:    nav{open: map[int]bool{0: true}},
		hl:     map[string]string{},
		full:   map[string]bool{},
		expand: map[string]int{},
		llm:    llmState{opts: o},
	}, nil
}

// checkedOutMsg says the head of the PR named by key (see prKey) is here, as
// wt: enough to read the diff. From the cache wt has its Path too; else
// addWorktree makes it.
type checkedOutMsg struct {
	key string
	wt  repo.Worktree
	err error
}

type loadedMsg struct {
	head    string
	review  *analysis.Review
	symbols tea.Cmd
	cached  bool
	err     error
}

func (m *Model) Init() tea.Cmd {
	if m.screen == inboxScreen {
		return tea.Batch(m.initInbox(), m.ensureSpinner())
	}
	if m.IsCommit() {
		wt := m.wt
		key := m.prKey()
		return tea.Batch(func() tea.Msg { return checkedOutMsg{key: key, wt: wt} }, m.ensureSpinner())
	}
	var pruned tea.Cmd
	if m.inbox == nil || m.inbox.dir != "" { // else the Inbox pruned at launch
		r, keep := m.repo, m.pr.Number
		pruned = func() tea.Msg { app.Prune(r, keep); return nil }
	}
	if wt := m.wt; wt.Path != "" { // from the cache: paint it, then ask GitHub
		key := m.prKey()
		return tea.Batch(func() tea.Msg { return checkedOutMsg{key: key, wt: wt} }, m.loadThreads(), m.loadStatus(), m.refresh(), pruned, m.ensureSpinner())
	}
	r, pr, key := m.repo, m.pr, m.prKey()
	return tea.Batch(m.loadThreads(), m.loadStatus(), func() tea.Msg {
		wt, err := r.Fetch(pr.Number, pr.BaseRef, pr.BaseSHA)
		return checkedOutMsg{key, wt, err}
	}, pruned, m.ensureSpinner())
}

// load reads the PR's diff into the hunk-level Review. Blobs are read through
// one process, kept open for the symbol parsing that follows.
func (m *Model) load(wt repo.Worktree) tea.Cmd {
	r := m.repo
	return func() tea.Msg {
		hunks, pass, err := app.LoadReview(r, wt)
		if err != nil {
			return loadedMsg{head: wt.Head, err: err}
		}
		if pass == nil {
			return loadedMsg{head: wt.Head, review: hunks, cached: true}
		}
		return loadedMsg{head: wt.Head, review: hunks, symbols: func() tea.Msg {
			return symbolsMsg{hunks: hunks, review: pass()}
		}}
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	defer func() {
		if m.ins.open && m.review != nil && len(m.review.Themes) > 0 {
			m.prepareScope(m.scope())
		}
	}()
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		m.clearSelection()
		if msg.String() != m.armed {
			m.disarm() // any other key disarms a twice key
		}
	case tea.PasteMsg:
		m.disarm() // so does more text
	case tea.MouseClickMsg:
		return m, m.handleMouseClick(msg)
	case tea.MouseMotionMsg:
		m.handleMouseMotion(msg)
		return m, nil
	case tea.MouseReleaseMsg:
		return m, m.handleMouseRelease(msg)
	case tea.MouseWheelMsg:
		m.handleMouseWheel(msg)
		return m, nil
	}
	if cmd, ok := m.agentsUpdate(msg); ok {
		return m, cmd
	}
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
		m.clearSelection()
	case tea.BackgroundColorMsg:
		applyTheme(msg.IsDark())
	case tea.ColorProfileMsg:
		if fewColors = msg.Profile < colorprofile.ANSI256; fewColors {
			applyPalette(currentPalette)
			clear(m.hl)
		}
	case spinTickMsg:
		return m, m.handleSpinTick()
	case checkedOutMsg:
		if !m.showing(msg.key) {
			return m, nil
		}
		if m.wt, m.err, m.note = msg.wt, msg.err, cmp.Or(msg.wt.Note, m.note); m.err == nil {
			if m.ag.p.pr.Number == m.pr.Number {
				baseChanged := m.ag.p.wt.Base != msg.wt.Base
				m.ag.p.wt = msg.wt
				if baseChanged {
					m.invalidateAgentFiles()
				}
			}
			if msg.wt.Path == "" {
				return m, tea.Batch(m.load(msg.wt), m.addWorktree())
			}
			return m, tea.Batch(m.load(msg.wt), m.leftovers(msg.wt))
		}
	case loadedMsg:
		if msg.head != m.wt.Head { // the head moved meanwhile: symbols only closes its blobs
			return m, msg.symbols
		}
		if msg.cached {
			m.err, m.parsing = nil, false
			clear(m.fileLines)
			m.replaceReview(msg.review)
			m.moveDraft()
			m.loadReviewed()
			if m.review != nil && len(m.review.Themes) > 0 {
				return m, m.startOverview(false, false)
			}
			return m, nil
		}
		m.err, m.parsing = msg.err, msg.symbols != nil
		clear(m.fileLines)
		m.replaceReview(msg.review)
		m.moveDraft()
		return m, msg.symbols
	case statusMsg:
		if msg.key == m.prKey() {
			m.gs = msg.st
		}
	case aboutMsg:
		m.aboutLoaded(msg)
	case worktreeMsg:
		return m, m.worktreeAdded(msg)
	case refreshedMsg:
		return m, m.refreshed(msg)
	case symbolsMsg:
		return m, m.symbolsLoaded(msg)
	case overviewMsg:
		m.overviewLoaded(msg)
	case stackSwitchMsg:
		return m, m.applyStackSwitch(msg)
	case UpdateAvailable:
		m.update = "r3 " + string(msg) + " available"
	case noteMsg:
		m.note = string(msg)
	case editorDoneMsg:
		m.invalidateAgentFiles()
		if msg.err != nil {
			m.note = "editor: " + msg.err.Error()
		}
		if m.ov == settingsOverlay {
			return m, m.checkPromptSkills()
		}
	case tea.KeyPressMsg:
		if cmd, ok := m.viewKey(msg); ok {
			return m, cmd
		}
		switch msg.String() {
		case "q", "ctrl+c":
			if m.inbox != nil && msg.String() == "q" {
				m.Close()
				m.wt = repo.Worktree{}
				m.screen = inboxScreen
				return m, m.refreshInbox()
			}
			if msg.String() == "q" && !m.leaveActing("q") {
				return m, nil
			}
			return m, tea.Quit
		}
		if m.review == nil || len(m.review.Themes) == 0 {
			return m, nil
		}
		if m.nav.tab == mapTab {
			m.mapKey(msg)
			return m, nil
		}
		switch msg.String() {
		case "tab":
			m.showMap()
		case "j", "down":
			m.move(1)
		case "k", "up":
			m.move(-1)
		case "pgdown", "ctrl+d":
			m.move(max(1, (m.h-6)/2))
		case "pgup", "ctrl+u":
			m.move(-max(1, (m.h-6)/2))
		case "l", "enter", "right":
			m.in()
		case "h", "esc", "left":
			m.out()
		case "d":
			if m.nav.focus != onTheme {
				id := m.review.Themes[m.nav.theme].ChangeIDs[m.nav.change]
				m.full[id] = !m.full[id]
				m.codeCache.valid = false
			}
		}
	}
	return m, nil
}

// row is one line of the tree; change is -1 on a Theme header.
type row struct{ theme, change int }

func (m *Model) rows() []row {
	ts := m.review.Themes
	capHint := len(ts)
	for ti := range ts {
		if m.nav.open[ti] {
			capHint += len(ts[ti].ChangeIDs)
		}
	}
	rs := make([]row, 0, capHint)
	if !m.rd.only {
		for ti, t := range ts {
			rs = append(rs, row{ti, -1})
			if m.nav.open[ti] {
				for ci := range t.ChangeIDs {
					rs = append(rs, row{ti, ci})
				}
			}
		}
		return rs
	}
	for ti, t := range ts {
		if len(t.ChangeIDs) == 0 {
			rs = append(rs, row{ti, -1})
			continue
		}
		if !m.nav.open[ti] {
			for _, id := range t.ChangeIDs {
				if !m.hidden(id) {
					rs = append(rs, row{ti, -1})
					break
				}
			}
			continue
		}
		headerAt := len(rs)
		rs = append(rs, row{ti, -1})
		added := false
		for ci, id := range t.ChangeIDs {
			if !m.hidden(id) {
				rs = append(rs, row{ti, ci})
				added = true
			}
		}
		if !added {
			rs = rs[:headerAt]
		}
	}
	return rs
}

func (m *Model) replaceReview(next *analysis.Review) {
	prev := m.review
	m.review, m.mp, m.treeRows = next, mapState{}, nil
	m.codeCache.valid = false
	m.invalidateThreads()
	m.recomputeThemeStats()
	if prev == nil {
		return
	}
	restore := func(n nav) nav {
		if next == nil || len(next.Themes) == 0 {
			return nav{tab: n.tab, open: map[int]bool{0: true}}
		}
		openTitles := map[string]bool{}
		for ti, isOpen := range n.open {
			if isOpen && ti >= 0 && ti < len(prev.Themes) {
				openTitles[prev.Themes[ti].Title] = true
			}
		}
		preservedOpen := func(active int) map[int]bool {
			op := map[int]bool{active: true}
			for ti, t := range next.Themes {
				if openTitles[t.Title] {
					op[ti] = true
				}
			}
			return op
		}
		if n.focus != onTheme {
			old := prev.Changes[prev.Themes[n.theme].ChangeIDs[n.change]]
			for _, moved := range []bool{false, true} {
				for ti, t := range next.Themes {
					for ci, id := range t.ChangeIDs {
						if id != old.ID {
							if next.Changes[old.ID] != nil || !sharesEdit(old, next.Changes[id], moved) {
								continue
							}
						}
						n.theme, n.change, n.open = ti, ci, preservedOpen(ti)
						n.overviewTop = 0
						return n
					}
				}
			}
		}
		n.focus, n.change, n.overviewTop = onTheme, 0, 0
		if n.theme >= len(next.Themes) {
			n.theme = 0
		}
		n.open = preservedOpen(n.theme)
		return n
	}
	m.nav = restore(m.nav)
	if m.nav.focus != inCode && m.rv.phase == selecting {
		m.rv.phase = reading
	}
	if m.ov == searchOverlay || m.sr.kept {
		m.sr.prior = restore(m.sr.prior)
		m.refreshSearch(prev)
	}
}

// sharesEdit reports whether symbol holds the first edited line of hunk, at the
// same line numbers unless a push moved it.
func sharesEdit(hunk, symbol *analysis.Change, moved bool) bool {
	if hunk.File != symbol.File {
		return false
	}
	for _, line := range hunk.Lines {
		if line.Kind != ' ' && (!moved || strings.TrimSpace(line.Text) != "") {
			return slices.ContainsFunc(symbol.Lines, func(l analysis.Line) bool {
				return l.Text == line.Text && (moved && l.Kind == line.Kind || l.Old == line.Old && l.New == line.New)
			})
		}
	}
	return false
}

func (m *Model) cursorRow(rs []row) int {
	at := row{m.nav.theme, -1}
	if m.nav.focus != onTheme {
		at.change = m.nav.change
	}
	return max(0, slices.Index(rs, at))
}

// resetForPR clears all PR-scoped state before loading a new PR or commit.
func (m *Model) resetForPR(pr github.PR, wt repo.Worktree) tea.Cmd {
	m.Close()
	m.pr, m.wt, m.review, m.err, m.note = pr, wt, nil, nil, ""
	m.reviewWT = repo.Worktree{}
	m.disarm()
	m.screen = reviewScreen
	m.th = threadState{}
	m.gs, m.ab = github.Status{}, aboutState{}
	m.wtMaking, m.wtErr = "", nil
	m.invalidateThreads()
	m.rv = reviewState{edit: -1}
	m.rd = reviewedState{}
	m.themeStats, m.themeDone = nil, nil
	m.codeCache = codeCache{}
	m.ins = insightState{}
	m.ed = editState{}
	m.full, m.expand, m.hl = map[string]bool{}, map[string]int{}, map[string]string{}
	clear(m.fileLines)
	m.pos = map[string]*pos{}
	m.sr, m.ov, m.ovTop, m.zoom = search{}, noOverlay, 0, false
	m.nav = nav{open: map[int]bool{0: true}}
	m.mp = mapState{}
	m.clearSelection()
	return m.Init()
}

func (m *Model) move(d int) {
	if m.nav.focus == inCode {
		m.moveCursor(d)
		return
	}
	rs := m.rows()
	if len(rs) == 0 {
		return
	}
	r := rs[clamp(m.cursorRow(rs)+d, 0, len(rs)-1)]
	if r.theme != m.nav.theme || r.change < 0 {
		m.nav.overviewTop = 0
	}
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
	v.MouseMode = tea.MouseModeCellMotion
	// Cells r3 leaves unstyled take the terminal's default colors; make those
	// the palette's, so no palette depends on a dark (or light) terminal.
	v.ForegroundColor = currentPalette.textPrimary
	v.BackgroundColor = mainBGColor
	return v
}

func (m *Model) inReviewView() bool {
	return m.rv.phase >= reviewing || (m.rv.fromReview && (m.rv.phase == composing || m.rv.phase == suggesting))
}

func (m *Model) render() string {
	if m.w == 0 {
		return ""
	}
	m.mouse.beginFrame()
	if m.screen == inboxScreen {
		return m.inboxView()
	}
	if m.inReviewView() {
		return m.reviewView()
	}
	lw := m.leftW()
	rw := m.rightW()
	stackBar := m.stackLine()
	if m.boxOverlay() {
		topChrome := []string{m.header()}
		extraH := 0
		if stackBar != "" {
			topChrome = append(topChrome, stackBar)
			extraH = 1
		}
		topY := len(topChrome)
		m.mouse.topChromeH = topY
		bodyH := max(3, m.h-2-extraH)
		return joinVertical(append(topChrome, m.overlayView(bodyH, topY), m.overlayStatus())...)
	}
	goal := m.goalLines()
	extraH := len(goal)
	if stackBar != "" {
		extraH++
	}
	topChrome := append([]string{m.header()}, goal...)
	if stackBar != "" {
		topChrome = append(topChrome, stackBar)
	}
	topY := len(topChrome)
	m.mouse.topChromeH = topY
	bodyH := max(3, m.h-2-extraH-m.drawerH())
	if m.nav.tab == mapTab && m.ed.show == nil && !m.ed.dl.open {
		parts := append(topChrome, m.renderMap(bodyH, topY))
		if m.drawerH() > 0 {
			m.mouse.drawerY = topY + bodyH
			parts = append(parts, m.drawerView(topY+bodyH))
		}
		return joinVertical(append(parts, m.status())...)
	}

	p := currentPalette
	var left, right []string
	var leftScroll, rightScroll scrollInfo
	var codeThread *github.Thread
	hasCodeThread := false
	leftTitle, leftSub := "Code Areas", ""
	rightTitle, rightSub := "Diff", ""
	switch {
	case m.err != nil:
		left = wrap("Could not open the PR: "+visible(m.err.Error()), panelInnerW(lw))
	case m.review == nil && m.wt.Head != "":
		left = []string{dim.Render(m.spinFrame() + " Reading the diff…")}
	case m.review == nil:
		left = []string{dim.Render(fmt.Sprintf("%s Fetching pull/%d/head…", m.spinFrame(), m.pr.Number))}
	case len(m.review.Themes) == 0:
		left = []string{dim.Render("This PR changes nothing.")}
	default:
		rs := m.rows()
		if len(rs) == 0 {
			left = wrap(dim.Render("All changes reviewed — press u to show all."), panelInnerW(lw))
			right = []string{dim.Render("No unreviewed changes remaining.")}
		} else {
			cr := m.cursorRow(rs)
			h := max(0, bodyH-2)
			m.nav.top = clamp(m.nav.top, max(0, cr-h+1), cr)
			m.nav.top = clamp(m.nav.top, 0, max(0, len(rs)-h))
			first := m.nav.top
			m.treeY = len(topChrome) + 1
			m.treeRows = rs[first:min(len(rs), first+h)]
			leftScroll = scrollInfo{top: first, visible: h, total: len(rs)}
			leftSub = fmt.Sprintf("%d/%d", cr+1, len(rs))
			leftW := panelInnerW(lw)
			left = make([]string, 0, len(m.treeRows))
			for i, r := range m.treeRows {
				i += first
				t := m.review.Themes[r.theme]
				var label string
				if r.change < 0 {
					label = m.themeLabel(r.theme, leftW-2, i == cr)
				} else {
					c := m.review.Changes[t.ChangeIDs[r.change]]
					label = m.changeLabel(c, leftW-2)
				}
				switch {
				case i == cr && m.nav.focus != inCode:
					left = append(left, cursor(true, label))
				case i == cr && m.nav.focus == inCode:
					left = append(left, "  "+bold.Render(label))
				default:
					left = append(left, cursor(false, label))
				}
			}
			ih := max(1, bodyH-2)
			if m.nav.focus == onTheme {
				t := m.review.Themes[m.nav.theme]
				rightTitle = "Code Area · " + t.Title
				allOverview := m.themeOverview(t, panelInnerW(rw))
				m.nav.overviewTop = clamp(m.nav.overviewTop, 0, max(0, len(allOverview)-ih))
				right = allOverview[m.nav.overviewTop:min(len(allOverview), m.nav.overviewTop+ih)]
				rightScroll = scrollInfo{top: m.nav.overviewTop, visible: ih, total: len(allOverview)}
			} else {
				c := m.change()
				rightTitle = visible(c.File)
				pos := m.posOf(c.ID)
				// Overscan a few rows so single-line scrolls stay inside the highlighted window.
				m.vis = [2]int{max(0, pos.top-4), pos.top + ih + 4}
				v := m.codeRows(c)
				if m.nav.focus == inCode {
					oldVis := m.vis
					if m.follow(v, pos, ih) && (pos.top < oldVis[0] || pos.top+ih-1 > oldVis[1]) {
						v = m.codeRows(c)
					}
					at := m.cursorIn(v, pos)
					codeThread, hasCodeThread = at.thread, true
					right = m.markCursor(v, at, pos.top, ih)
				} else {
					top := clamp(pos.top, 0, max(0, len(v.rows)-1))
					right = v.rows[top:min(len(v.rows), top+ih)]
				}
				top := clamp(pos.top, 0, max(0, len(v.rows)-1))
				m.mouse.codeY = topY + 1
				m.recordCodeLines(v.rowOf, top, ih)
				rightScroll = scrollInfo{top: pos.top, visible: ih, total: len(v.rows)}
				if len(v.rows) > ih {
					rightSub = fmt.Sprintf("L%d/%d", pos.top+1, len(v.rows))
				}
			}
		}
		if e, sc := m.editPane(max(1, bodyH-2)); e != nil {
			rightTitle = "Edit"
			if m.ed.show == nil && m.ed.dl.open {
				rightTitle = "Deliver Edits"
			}
			right = e
			rightScroll = sc
			m.mouse.codeLines = m.mouse.codeLines[:0]
		}
	}
	rightFocused := m.nav.focus == inCode || m.ed.show != nil || m.ed.dl.open || m.zoom
	var mainPane string
	if m.zoom && m.review != nil && len(m.review.Themes) > 0 {
		mainPane = m.renderPanel(paneRight, 0, topY, rightTitle, rightSub, right, m.w, bodyH, true, p.mainBG, rightScroll)
	} else {
		m.mouse.splitX, m.mouse.splitY0, m.mouse.splitY1 = lw, topY, topY+bodyH
		draggingSplit := m.mouse.drag == dragLeftW
		mainPane = joinHorizontal(
			m.renderPanel(paneLeft, 0, topY, leftTitle, leftSub, left, lw, bodyH, !rightFocused || draggingSplit, p.sidebarBG, leftScroll),
			m.renderPanel(paneRight, lw, topY, rightTitle, rightSub, right, rw, bodyH, rightFocused || draggingSplit, p.mainBG, rightScroll))
	}
	parts := append(topChrome, mainPane)
	if m.drawerH() > 0 {
		m.mouse.drawerY = topY + bodyH
		parts = append(parts, m.drawerView(topY+bodyH))
	}
	return joinVertical(append(parts, m.statusWith(codeThread, hasCodeThread))...)
}

func (m *Model) rightW() int {
	if m.zoom {
		return m.w
	}
	return m.w - m.leftW()
}

func (m *Model) toggleZoom() tea.Cmd {
	m.zoom = !m.zoom
	return nil
}

func (m *Model) changeLabel(c *analysis.Change, w int) string {
	marks := riskMark(c.Risk != "", "") + m.threadBadge(c)
	tag := m.reviewedTag(c.ID)
	suffix := marks + overBadge(c, w-4-ansi.StringWidth(marks+tag)) + tag
	sym := ansi.Truncate(c.Symbol, max(1, w-4-ansi.StringWidth(suffix)), "…")
	if m.reviewed(c.ID) {
		sym = dim.Render(sym)
	}
	return "    " + sym + suffix
}

func (m *Model) header() string {
	p := currentPalette
	mapTabStr := tabIdleSty.Render(" Map ")
	diffTabStr := tabIdleSty.Render(" Diff ")
	if m.nav.tab == mapTab {
		mapTabStr = tabActiveSty.Render(" Map ")
	} else {
		diffTabStr = tabActiveSty.Render(" Diff ")
	}
	mapW, diffW := ansi.StringWidth(mapTabStr), ansi.StringWidth(diffTabStr)
	m.mouse.setTabHits(0, mapW, mapW+1, diffW)
	tabs := mapTabStr + " " + diffTabStr + " "
	var prog, counts string
	if !m.parsing && m.review != nil {
		ov := m.overall()
		s := fmt.Sprintf(" · %d/%d reviewed", ov.Done, ov.Total)
		if m.rd.only {
			s += " · new only"
		}
		counts = dim.Render(s)
		prog = counts
		if ov.Total > 0 {
			prog = "  " + progressBar(ov.Done, ov.Total, 8) + prog
		}
		if n := app.NoiseUnread(m.rd.set, m.review); n > 0 {
			prog += dim.Render(fmt.Sprintf(" · %d Noise unread", n))
		}
	}
	prog += m.statusTag() + m.worktreeTag()
	stats := fmt.Sprintf("+%d -%d", m.pr.Additions, m.pr.Deletions)
	suffix := dim.Render(fmt.Sprintf(" @%s · %s · %d %s", m.pr.Author, stats, m.pr.Files, plural(m.pr.Files, "file"))) + prog + m.editTag() + m.agentTag()
	prefix := fmt.Sprintf("#%d ", m.pr.Number)
	if m.IsCommit() {
		prefix = fmt.Sprintf("commit %s ", m.pr.HeadRef)
	}
	if m.update != "" {
		tabs += accent.Render(m.update) + " "
	}
	room := m.w - ansi.StringWidth(tabs) - ansi.StringWidth(prefix) - 1
	if room-ansi.StringWidth(suffix) < 12 {
		suffix = dim.Render(" "+stats) + prog + m.editTag() + m.agentTag()
	}
	if room-ansi.StringWidth(suffix) < 12 {
		suffix = counts + m.editTag() + m.agentTag()
	}
	budget := max(4, room-ansi.StringWidth(suffix))
	title := ansi.Truncate(m.pr.Title, budget, "…")
	// The PR number is a terminal hyperlink: cmd/ctrl+click opens the PR.
	return barLine(tabs+bold.Hyperlink(m.prURL()).Render(prefix)+bold.Render(title+" ")+suffix, m.w, p.headerBG)
}

// prURL is the PR's GitHub page, or "" for a local commit.
func (m *Model) prURL() string {
	if m.IsCommit() {
		return ""
	}
	return fmt.Sprintf("https://github.com/%s/%s/pull/%d", m.repo.Owner, m.repo.Name, m.pr.Number)
}

func (m *Model) goalLines() []string {
	goal := app.DefaultGoal(m.pr.Title, m.pr.Body)
	badge := ""
	if m.review != nil && m.review.Goal != "" {
		goal = m.review.Goal
		badge = agent.ProviderLabel(m.modelSpec())
	} else if m.llm.opts.NoLLM {
		badge = "deterministic (--no-llm)"
	}
	var loading string
	if m.llm.cancel != nil {
		loading = m.spinFrame() + " " + agent.ProviderLabel(m.modelSpec()) + " analyzing…"
	}
	expanded := m.nav.tab == mapTab && m.ov == noOverlay && m.h >= 24
	return purposeHeroLines(goal, badge, loading, m.prURL(), m.w, expanded)
}

func (m *Model) status() string {
	return m.statusWith(nil, false)
}

func (m *Model) recordCodeLines(rowOf []int, top, ih int) {
	m.mouse.codeLines = m.mouse.codeLines[:0]
	if len(rowOf) == 0 || ih <= 0 {
		return
	}
	for r := top; r < top+ih; r++ {
		if r < rowOf[0] {
			m.mouse.codeLines = append(m.mouse.codeLines, -1)
			continue
		}
		idx, exact := slices.BinarySearch(rowOf, r)
		if !exact && idx > 0 {
			idx--
		}
		for idx+1 < len(rowOf) && rowOf[idx+1] <= r {
			idx++
		}
		m.mouse.codeLines = append(m.mouse.codeLines, idx)
	}
}

func (m *Model) overlayStatus() string {
	p := currentPalette
	if m.armed != "" && m.armedNote != "" {
		return barLine(dim.Render(" "+visible(m.armedLine())), m.w, p.footerBG)
	}
	if m.note != "" {
		return barLine(dim.Render(" "+visible(m.note)), m.w, p.footerBG)
	}
	var bar string
	switch m.ov {
	case paletteOverlay:
		bar = fitKeycaps([]string{hotcap("enter", "Run")}, []string{keycap("↑/↓", "Move")}, []string{keycap("esc", "Close")}, m.w)
	case settingsOverlay:
		bar = fitKeycaps([]string{hotcap("esc", "Apply")}, []string{keycap("j/k", "Move"), keycap("←/→", "Change"), keycap("enter", "Edit"), keycap("r", "Reset")}, nil, m.w)
	case agentsOverlay:
		bar = fitKeycaps([]string{hotcap("enter", "Open")}, []string{keycap("j/k", "Move"), keycap("tab", "All/PR")}, []string{keycap("esc", "Close")}, m.w)
	default:
		bar = fitKeycaps(nil, []string{keycap("j/k", "Scroll"), keycap("pgup/pgdn", "Page")}, []string{keycap("esc", "Close")}, m.w)
	}
	return barLine(bar, m.w, p.footerBG)
}

func fitKeycaps(primary, secondary, tail []string, w int) string {
	var b strings.Builder
	used := 0
	for _, s := range primary {
		used += ansi.StringWidth(s)
		b.WriteString(s)
	}
	tailW := 0
	for _, s := range tail {
		tailW += ansi.StringWidth(s)
	}
	for _, s := range secondary {
		sw := ansi.StringWidth(s)
		if w > 0 && used+sw+tailW > w {
			continue
		}
		used += sw
		b.WriteString(s)
	}
	for _, s := range tail {
		b.WriteString(s)
	}
	return b.String()
}

func (m *Model) statusWith(curThread *github.Thread, hasThread bool) string {
	p := currentPalette
	if m.armed != "" && m.armedNote != "" {
		return barLine(dim.Render(" "+visible(m.armedLine())), m.w, p.footerBG)
	}
	if s := m.editStatus(); s != "" {
		return barLine(s, m.w, p.footerBG)
	}
	if s := m.reviewStatus(); s != "" {
		return barLine(s, m.w, p.footerBG)
	}
	if s := m.threadStatus(curThread, hasThread); s != "" {
		return barLine(s, m.w, p.footerBG)
	}
	if s := m.searchStatus(); s != "" {
		return barLine(s, m.w, p.footerBG)
	}
	if m.note != "" {
		return barLine(dim.Render(" "+visible(m.note)), m.w, p.footerBG)
	}
	// Each view's main actions wear the accent; j/k, tab and the rest are in ?.
	review := keycap("P", fmt.Sprintf("Review(%d)", len(m.rv.draft.Comments)))
	var primary, secondary, tail []string
	switch {
	case m.nav.tab == mapTab:
		primary = append(primary, hotcap("enter", "Open"))
		if m.llm.ask {
			primary = append(primary, hotcap("g g", "Overview"))
		}
		secondary = append(secondary, review)
		if !m.IsCommit() {
			if !m.pr.ViewerDidAuthor {
				secondary = append(secondary, hotcap("Y Y", "Approve"))
			}
			secondary = append(secondary, keycap("M M", "Merge"))
		}
		if m.agentsOffered() {
			secondary = append(secondary, keycap("A", "Agent Sessions"))
		}
		tail = []string{keycap("?", "Help"), keycap("q", "Quit")}
	case m.nav.focus == inCode:
		primary = []string{hotcap("c", "Comment")}
		secondary = []string{keycap("S", "Suggest"), keycap("v", "Range"), keycap("o", "Editor"), review, keycap("z", "Zoom")}
		tail = []string{keycap("?", "Help")}
	default:
		if m.nav.focus != onTheme {
			primary = append(primary, hotcap("x", "Reviewed"))
		}
		primary = append(primary, hotcap("n", "Next"))
		secondary = []string{keycap("l", "In"), keycap("space", "Insights"), review}
		if !m.IsCommit() && !m.pr.ViewerDidAuthor {
			secondary = append(secondary, hotcap("Y Y", "Approve"))
		}
		if m.agentsOffered() {
			secondary = append(secondary, keycap("A", "Agent Sessions"))
		}
		tail = []string{keycap("?", "Help"), keycap("q", "Quit")}
	}
	var prefix string
	if m.rd.only {
		prefix += " new only ·"
	}
	if m.llm.notice != "" {
		prefix += " " + m.llm.notice + " ·"
	}
	if m.llm.status != "" {
		if m.llm.cancel != nil {
			prefix += " " + m.spinFrame() + " " + m.llm.status + " ·"
		} else {
			prefix += " " + visible(m.llm.status) + " ·"
		}
	}
	if n := m.runningCount(); n > 0 {
		prefix += fmt.Sprintf(" %s %d %s running ·", m.spinFrame(), n, plural(n, "Insight"))
	}
	if m.parsing {
		prefix += " " + m.spinFrame() + " parsing symbols… ·"
	}
	pref := ""
	if prefix != "" {
		pref = dim.Render(prefix + " ")
	}
	bar := pref + fitKeycaps(primary, secondary, tail, max(0, m.w-ansi.StringWidth(pref)))
	return barLine(bar, m.w, currentPalette.footerBG)
}

func (m *Model) themeOverview(t analysis.Theme, w int) []string {
	p := currentPalette
	rail := cyanBoldSty.Render("┃")
	textW := max(8, w-4) // the pane is 16 wide on a 40-column terminal
	var out []string
	out = append(out, fillSurface(rail+" "+cyanBoldSty.Render("CODE AREA")+"  "+areaTag(m.nav.theme)+bold.Render(t.Title), p.cardBG, w))
	summary := app.ThemeSummary(m.review, m.nav.theme)
	for l := range strings.SplitSeq(lipgloss.Wrap(rich(summary, lipgloss.NewStyle().Foreground(p.textPrimary)), textW, ""), "\n") {
		out = append(out, fillSurface(rail+"  "+l, p.cardBG, w))
	}
	if why := app.ThemeWhy(m.review, m.nav.theme); why != "" {
		out = append(out, fillSurface(rail, p.cardBG, w))
		for l := range strings.SplitSeq(lipgloss.Wrap(rich("⚑ "+why, warn), textW, ""), "\n") {
			out = append(out, fillSurface(rail+"  "+l, p.cardBG, w))
		}
	}
	inLinks, outLinks := app.RelatedThemeLinks(m.review, m.nav.theme)
	if len(inLinks) > 0 || len(outLinks) > 0 {
		rel := make([]string, 0, len(inLinks)+len(outLinks))
		for _, l := range inLinks {
			rel = append(rel, fmt.Sprintf("← %s (%s)", l.Title, l.Label))
		}
		for _, l := range outLinks {
			rel = append(rel, fmt.Sprintf("→ %s (%s)", l.Title, l.Label))
		}
		out = append(out, fillSurface(rail+"  "+cyanSty.Render(ansi.Truncate(strings.Join(rel, "   "), textW, "…")), p.cardBG, w))
	}
	out = append(out, "", dim.Render(strings.Repeat("─", w)))
	if t.Noise {
		return append(out, m.noiseFiles(t)...)
	}
	out = append(out, accent.Render(fmt.Sprintf("CHANGES (%d)", len(t.ChangeIDs)))+dim.Render("  j/k to read each one"), "")
	for _, id := range t.ChangeIDs {
		c := m.review.Changes[id]
		add, del := c.Stat()
		stat := addSty.Render(fmt.Sprintf("+%d", add)) + " " + delSty.Render(fmt.Sprintf("-%d", del))
		out = append(out, bold.Render(c.Symbol)+"  "+stat+riskMark(c.Risk != "", "")+overBadge(c, w)+m.reviewedTag(c.ID),
			"    "+dim.Render(visible(c.File)+" · "+c.What()))
		if c.Role != "" {
			for wl := range strings.SplitSeq(lipgloss.Wrap(rich(c.Role, dim), textW, ""), "\n") {
				out = append(out, "    "+wl)
			}
		}
	}
	return out
}

func (m *Model) codeHeader(c *analysis.Change, w int) []string {
	add, del := c.Stat()
	stat := "  " + addSty.Render(fmt.Sprintf("+%d", add)) + " " + delSty.Render(fmt.Sprintf("-%d", del))
	title := bold.Render(c.Symbol) + dim.Render("  "+visible(c.File)+" · "+c.What()) + riskMark(c.Risk != "", c.Risk) + stat + m.reviewedTag(c.ID)
	if m.changedSince(c.ID) {
		title += warn.Render(" changed since you reviewed it")
	}
	var out []string
	if w >= 20 && ansi.StringWidth(title) > w {
		out = append(out, strings.Split(ansi.Wrap(title, w, ""), "\n")...)
	} else {
		out = append(out, title)
	}
	if c.Role != "" {
		for wl := range strings.SplitSeq(lipgloss.Wrap(rich(c.Role, dim), max(16, w), ""), "\n") {
			out = append(out, wl)
		}
	}
	if rel := m.relatedStrip(c, w); rel != "" {
		out = append(out, rel)
	}
	if sigs := signalBadges(c, true); sigs != "" {
		out = append(out, sigs)
	}
	out = append(out, dim.Render(strings.Repeat("─", max(10, w))))
	return out
}

// codeRows renders the code pane of c.
func (m *Model) codeRows(c *analysis.Change) codeView {
	if c.Noise != "" && !m.full[c.ID] {
		paneW := panelInnerW(m.rightW())
		out := m.codeHeader(c, paneW)
		return codeView{rows: append(out, noiseSummary(c), "", dim.Render("press d for the full diff"))}
	}
	if m.side && m.w >= sideMinWidth {
		return m.sideRows(c)
	}
	paneW := panelInnerW(m.rightW())
	header := m.codeHeader(c, paneW)
	out := make([]string, len(header), len(header)+len(c.Lines))
	copy(out, header)
	rowOf := make([]int, len(c.Lines))
	pl := m.place(c)
	dIdx, hasDrafts := m.draftIndex(c.File)
	var owner []*github.Thread
	var drafts []int
	lo, hi := m.posOf(c.ID).line, m.posOf(c.ID).line
	if m.rv.phase == selecting {
		lo, hi = min(m.rv.anchor, lo), max(m.rv.anchor, hi)
	}
	var fill [][]analysis.Line
	if m.expand[c.ID] > 0 {
		fill = m.context(c)
	}
	// Gutter is: 1-cell cursor slot + 4 old + 1 space + 4 new + 4 marker = 14 cells.
	const gutterW = 14
	codeW := max(16, paneW-gutterW)
	num := func(n int) string {
		if n == 0 {
			return "    "
		}
		return fmt.Sprintf("%4d", n)
	}
	addMarker := addSty.Render(" ▌+ ")
	delMarker := delSty.Render(" ▌- ")
	contGutter := " " + dim.Render("         ") + dim.Render(" ┆  ")
	prev := 0 // the last head-side line shown
	for i, l := range c.Lines {
		if len(fill) > 0 {
			for _, f := range fill[i] {
				out = append(out, m.ctxRow(c, f, len(out)))
			}
		}
		if l.New > 0 {
			if (len(fill) == 0 || len(fill[i]) == 0) && prev > 0 && l.New > prev+1 {
				label := fmt.Sprintf(" ⋯ %d lines ", l.New-prev-1)
				lw := ansi.StringWidth(label)
				ruleW := max(2, (paneW-lw)/2)
				out = append(out, dim.Render(strings.Repeat("─", ruleW)+label+strings.Repeat("─", max(0, paneW-ruleW-lw))))
			}
			prev = l.New
		}
		rowOf[i] = len(out)
		// Only rows in the visible window are built; off-screen lines reserve their wrapped row count cheaply.
		rc := wrappedRowCount(l, codeW)
		if len(out)+rc <= m.vis[0] || len(out) > m.vis[1] {
			for range rc {
				out = append(out, "")
			}
		} else {
			nums := dim.Render(num(l.Old) + " " + num(l.New))
			if m.rv.phase == selecting && i >= lo && i <= hi {
				nums = accent.Render(num(l.Old) + " " + num(l.New)) // inside the visual selection
			}
			code := m.highlightLine(c.File, l)
			wrapped := wrapCodeLine(code, codeW)
			var marker, lineBG string
			switch l.Kind {
			case '+':
				marker, lineBG = addMarker, currentPalette.addBG
			case '-':
				marker, lineBG = delMarker, currentPalette.delBG
			default:
				marker = "    "
			}
			for idx, part := range wrapped {
				if idx == 0 {
					out = append(out, tintLine(" "+nums+marker+part, lineBG, paneW))
				} else {
					out = append(out, tintLine(contGutter+part, lineBG, paneW))
				}
			}
		}
		if ts := pl.At[i]; len(ts) > 0 {
			out, owner = m.threadRows(out, owner, ts)
		}
		if hasDrafts {
			if rows, ks := m.draftRows(c, i, dIdx); len(rows) > 0 {
				for len(drafts) < len(out) {
					drafts = append(drafts, -1)
				}
				out, drafts = append(out, rows...), append(drafts, ks...)
			}
		}
	}
	if len(fill) > len(c.Lines) {
		for _, f := range fill[len(c.Lines)] {
			out = append(out, m.ctxRow(c, f, len(out)))
		}
	}
	if len(pl.Elsewhere) > 0 {
		out = append(out, "", dim.Render("    elsewhere in "+visible(c.File)))
		out, owner = m.threadRows(out, owner, pl.Elsewhere)
	}
	m.recordCodeLayout(c, paneW, rowOf, len(out))
	return codeView{out, owner, drafts, rowOf}
}

// maxHighlighted bounds the highlight cache: a full cache is dropped whole.
// ponytail: drop-all, not LRU; a scroll past it re-highlights one screen.
const maxHighlighted = 20000

var term16mFormatter = formatters.Get("terminal16m")

// highlight colours one line of code, already made visible so that every cell
// is counted and boxes keep their exact width.
func (m *Model) highlight(file, text string) string {
	k := file + "\x00" + text
	if s, ok := m.hl[k]; ok {
		return s
	}
	if len(m.hl) >= maxHighlighted {
		clear(m.hl)
	}
	lx, ok := m.lexers[file]
	if !ok {
		lx = lexers.Match(file)
		if lx == nil {
			lx = lexers.Fallback
		}
		if m.lexers == nil {
			m.lexers = map[string]chroma.Lexer{}
		}
		m.lexers[file] = lx
	}
	s := text
	if it, err := lx.Tokenise(text); err == nil {
		var b strings.Builder
		st := cachedChromaStyle
		if st == nil {
			st = styles.Get(currentPalette.chromaStyle)
			if st == nil {
				st = styles.Get("monokai")
			}
		}
		if term16mFormatter.Format(&b, st, it) == nil {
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

// noiseSummary is the one line a Noise Change shows instead of its diff.
func noiseSummary(c *analysis.Change) string {
	add, del := c.Stat()
	return fmt.Sprintf("%s · %s · %s +%d -%d", visible(c.File), c.Noise, c.What(), add, del)
}
