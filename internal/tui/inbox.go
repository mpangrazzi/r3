package tui

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
)

// screen is the top-level screen. The zero value is the Review, so a Model
// built by Open needs no setup.
type screen int

const (
	reviewScreen screen = iota
	inboxScreen
)

type inboxTab int

const (
	prsInboxTab inboxTab = iota
	commitsInboxTab
)

const inboxPollInterval = 30 * time.Second

// inboxState is the Main screen's data and navigation across Pull Requests and Commits.
type inboxState struct {
	// dir is where r3 runs when that is no clone of a GitHub repository, and
	// "" when it is: the Inbox then lists the PRs of every repository, m.repo
	// is the one of the PR opened last, and there are no commits or sessions.
	dir          string
	tab          inboxTab
	loaded       bool
	refreshing   bool
	polling      bool
	updatedAt    time.Time
	opening      int    // PR number currently being fetched, 0 when idle
	openingLabel string // commit SHA currently being opened, "" when idle
	err          error
	in           github.Inbox
	progress     map[int]app.Progress // Reviewed progress of the PRs r3 has opened
	commits      []repo.RecentCommit
	commitsErr   error
	filter       string
	cursor       int
	top          int
	bodyY        int
	rowHits      []int
}

type inboxPollMsg struct{}

type inboxMsg struct {
	in       github.Inbox
	progress map[int]app.Progress
	err      error
}

type commitsMsg struct {
	commits []repo.RecentCommit
	err     error
}

// openedMsg carries the full metadata of the PR the Reviewer chose, and its
// worktree when it comes from the cache. repo is set when it can be another.
type openedMsg struct {
	repo *repo.Repo
	pr   github.PR
	wt   repo.Worktree
	err  error
}

// OpenInbox checks git and returns a Model showing the Inbox of
// the clone containing dir, or of every repository when dir is in none.
// gh is checked by the Init command, because `gh auth status` takes ~350 ms
// and the first frame must not wait for it.
func OpenInbox(dir string, o Options) (*Model, error) {
	initTheme(o.Theme)
	if err := repo.Check(); err != nil {
		return nil, err
	}
	in := &inboxState{}
	r, err := repo.Find(dir)
	if err != nil {
		in.dir, r = dir, &repo.Repo{Bare: true}
	}
	return &Model{repo: r, screen: inboxScreen, inbox: in, nav: nav{open: map[int]bool{0: true}}, hl: map[string]string{}, llm: llmState{opts: o}}, nil
}

// initInbox searches PRs, loads local git commits, and prunes concurrently.
func (m *Model) initInbox() tea.Cmd {
	if m.inbox.dir != "" {
		return m.fetchInboxCmd()
	}
	r := m.repo
	return tea.Batch(
		m.fetchInboxCmd(),
		func() tea.Msg { app.Prune(r, 0); return nil })
}

func (m *Model) fetchInboxCmd() tea.Cmd {
	if m.inbox.dir != "" {
		return func() tea.Msg {
			d := app.FetchInbox(nil)
			return inboxMsg{d.Inbox, d.Progress, d.Err}
		}
	}
	r := m.repo
	var sessions tea.Cmd
	if m.agentsOff() == "" {
		sessions = m.loadSessions()
	}
	return tea.Batch(sessions,
		func() tea.Msg {
			d := app.FetchInbox(r)
			return inboxMsg{d.Inbox, d.Progress, d.Err}
		},
		func() tea.Msg {
			cs, err := r.RecentCommits(50)
			return commitsMsg{cs, err}
		})
}

func (m *Model) refreshInbox() tea.Cmd {
	if m.inbox == nil || m.inbox.refreshing {
		return nil
	}
	m.inbox.refreshing = true
	return tea.Batch(m.fetchInboxCmd(), m.ensureSpinner())
}

func (m *Model) scheduleInboxPoll() tea.Cmd {
	if m.inbox == nil || m.screen != inboxScreen || m.inbox.polling || os.Getenv("R3_NO_SPINNER") == "1" {
		return nil
	}
	m.inbox.polling = true
	return tea.Tick(inboxPollInterval, func(time.Time) tea.Msg { return inboxPollMsg{} })
}

// visible is the sections with the filter applied, empty ones dropped while filtering.
func (s *inboxState) visible() []app.InboxSection {
	return app.FilterInbox(s.in, s.filter)
}

func (s *inboxState) flat() []github.InboxItem {
	var out []github.InboxItem
	for _, sec := range s.visible() {
		out = append(out, sec.Items...)
	}
	return out
}

// updateInbox handles messages for the Inbox. handled is false for messages
// the Review should see.
func (m *Model) updateInbox(msg tea.Msg) (cmd tea.Cmd, handled bool) {
	s := m.inbox
	switch msg := msg.(type) {
	case inboxPollMsg:
		s.polling = false
		if m.screen != inboxScreen {
			return nil, true
		}
		if s.opening > 0 || s.openingLabel != "" {
			return m.scheduleInboxPoll(), true
		}
		return m.refreshInbox(), true
	case inboxMsg:
		s.refreshing = false
		if msg.err != nil && s.loaded {
			m.note = "Refresh failed: " + msg.err.Error()
			return m.scheduleInboxPoll(), true
		}
		var selected github.InboxItem
		if items := s.flat(); len(items) > 0 && s.cursor >= 0 && s.cursor < len(items) {
			selected = items[s.cursor]
		}
		s.loaded, s.in, s.progress, s.err = true, msg.in, msg.progress, msg.err
		if msg.err == nil {
			s.updatedAt = time.Now()
		}
		if selected.Number != 0 {
			for i, it := range s.flat() {
				if it.Number == selected.Number && it.Repo == selected.Repo {
					s.cursor = i
					break
				}
			}
		}
		s.cursor = clamp(s.cursor, 0, max(0, len(s.flat())-1))
		return m.scheduleInboxPoll(), true
	case commitsMsg:
		s.commits, s.commitsErr = msg.commits, msg.err
		return nil, true
	case openedMsg:
		s.opening, s.openingLabel = 0, ""
		if msg.err != nil {
			s.err = msg.err
			return nil, true
		}
		if msg.repo != nil {
			m.repo, m.ag = msg.repo, agentsState{}
		}
		return m.resetForPR(msg.pr, msg.wt), true
	case tea.KeyPressMsg:
		if m.screen != inboxScreen {
			return nil, false
		}
		m.note = ""
		items := s.flat()
		commits := app.FilterCommits(s.commits, s.filter)
		switch k := msg.String(); k {
		case "ctrl+c":
			return tea.Quit, true
		case "tab":
			if s.dir != "" {
				return nil, true
			}
			if s.tab == prsInboxTab {
				s.tab = commitsInboxTab
			} else {
				s.tab = prsInboxTab
			}
			s.cursor = 0
			return nil, true
		case "q":
			if s.filter == "" {
				if !m.leaveActing(k) {
					return nil, true
				}
				return tea.Quit, true
			}
			s.filter += k
		case "esc":
			if s.filter == "" {
				if !m.leaveActing(k) {
					return nil, true
				}
				return tea.Quit, true
			}
			s.filter = ""
		case "backspace":
			if r := []rune(s.filter); len(r) > 0 {
				s.filter = string(r[:len(r)-1])
			}
		case "ctrl+t":
			label, cmd := m.cycleColorTheme()
			m.note = "Colors: " + label
			return cmd, true
		case "ctrl+r":
			return m.refreshInbox(), true
		case "ctrl+a":
			if s.dir != "" {
				m.note = "Agent Sessions need a local clone: run r3 from inside one"
				return nil, true
			}
			if off := m.agentsOff(); off != "" {
				m.note = off
				return nil, true
			}
			m.ag.p = agentsPanel{all: true}
			m.invalidateAgentFiles()
			m.ensureAgentFiles()
			m.ov, m.ovTop = agentsOverlay, 0
			return tea.Batch(m.loadSessions(), m.pollAgents(), m.checkSkills()), true
		case "down", "ctrl+n":
			s.cursor++
		case "up", "ctrl+p":
			s.cursor--
		case "enter":
			if s.tab == commitsInboxTab {
				if len(commits) > 0 {
					c := commits[clamp(s.cursor, 0, len(commits)-1)]
					s.openingLabel = c.ShortSHA
					r := m.repo
					return func() tea.Msg {
						pr, wt, err := app.OpenCommitTarget(r, c.SHA)
						return openedMsg{pr: pr, wt: wt, err: err}
					}, true
				}
				return nil, true
			}
			if len(items) > 0 {
				it, r := items[clamp(s.cursor, 0, len(items)-1)], m.repo
				n, dir := it.Number, s.dir
				s.opening = n
				return func() tea.Msg {
					if dir != "" {
						r, pr, wt, _, err := app.OpenPR(dir, fmt.Sprintf("%s#%d", it.Repo, n))
						return openedMsg{repo: r, pr: pr, wt: wt, err: err}
					}
					pr, wt, _, err := app.OpenPRNumber(r, n)
					return openedMsg{pr: pr, wt: wt, err: err}
				}, true
			}
		default:
			if msg.Text != "" {
				s.filter += msg.Text
			}
		}
		if s.tab == commitsInboxTab {
			s.cursor = clamp(s.cursor, 0, max(0, len(app.FilterCommits(s.commits, s.filter))-1))
		} else {
			s.cursor = clamp(s.cursor, 0, max(0, len(s.flat())-1))
		}
		return nil, true
	}
	return nil, false
}

func (m *Model) inboxView() string {
	s := m.inbox
	p := currentPalette

	// Docked Design System Header matching the PR view, with [Pull Requests] [Commits] tabs.
	brandInk := p.accentColor
	if p.strip != nil { // the accent is ink too
		brandInk = p.keycapFG
	}
	brand := lipgloss.NewStyle().Background(p.keycapBG).Foreground(brandInk).Bold(true).Render(" r3 ")
	act := lipgloss.NewStyle().Background(p.tabActiveBG).Foreground(p.tabActiveFG).Bold(true)
	idle := lipgloss.NewStyle().Background(p.headerBG).Foreground(p.tabIdleFG)
	prTabStr := idle.Render(" Pull Requests ")
	cmTabStr := idle.Render(" Commits ")
	if s.tab == prsInboxTab {
		prTabStr = act.Render(" Pull Requests ")
	} else {
		cmTabStr = act.Render(" Commits ")
	}
	tabs := " " + prTabStr + " " + cmTabStr + " "
	repoLabel := dim.Render(fmt.Sprintf(" %s/%s ", m.repo.Owner, m.repo.Name))
	if s.dir != "" {
		cmTabStr = ""
		tabs, repoLabel = " "+prTabStr+" ", dim.Render(" every repository ")
	}
	var rightHdr string
	switch {
	case s.tab == prsInboxTab && !s.loaded:
		rightHdr = lipgloss.NewStyle().Foreground(p.cyanColor).Bold(true).Render(m.spinFrame() + " Loading pull requests…")
	case s.refreshing:
		rightHdr = lipgloss.NewStyle().Foreground(p.cyanColor).Bold(true).Render(m.spinFrame() + " Refreshing…")
	case s.opening > 0:
		rightHdr = lipgloss.NewStyle().Foreground(p.cyanColor).Bold(true).Render(fmt.Sprintf("%s Opening #%d…", m.spinFrame(), s.opening))
	case s.openingLabel != "":
		rightHdr = lipgloss.NewStyle().Foreground(p.cyanColor).Bold(true).Render(fmt.Sprintf("%s Opening %s…", m.spinFrame(), s.openingLabel))
	case m.update != "":
		rightHdr = accent.Render(m.update)
	default:
		rightHdr = dim.Render(currentPalette.label)
	}
	m.mouse.setTabHits(ansi.StringWidth(brand)+1, ansi.StringWidth(prTabStr), ansi.StringWidth(brand)+1+ansi.StringWidth(prTabStr)+1, ansi.StringWidth(cmTabStr))
	hdrGap := max(1, m.w-ansi.StringWidth(brand)-ansi.StringWidth(tabs)-ansi.StringWidth(repoLabel)-ansi.StringWidth(rightHdr)-1)
	header := barLine(brand+tabs+repoLabel+strings.Repeat(" ", hdrGap)+rightHdr, m.w, p.headerBG)

	// Elevated Filter strip with comfortable margin matching the PR Purpose rail aesthetic.
	rail := lipgloss.NewStyle().Foreground(p.accentColor).Bold(true).Render("┃")
	filterPrefix := "  " + rail + " " + dim.Render("filter: ")
	fin := input{on: true, text: s.filter}
	filterStr := filterPrefix + fin.viewWidth(max(12, m.w-ansi.StringWidth(filterPrefix)-2))
	filterBar := fillSurface(ansi.Truncate(filterStr, m.w, "…"), p.cardBG, m.w)

	bodyH := max(4, m.h-3)
	iw := panelInnerW(m.w)
	var lines []string
	var hits []int
	cur := 0
	panelTitle := "Pull Requests"
	sub := ""

	if s.tab == commitsInboxTab {
		panelTitle = "Recent Commits"
		if s.commitsErr != nil {
			for _, l := range wrap("Could not read git log: "+s.commitsErr.Error(), iw) {
				lines, hits = append(lines, l), append(hits, -1)
			}
		} else {
			cs := app.FilterCommits(s.commits, s.filter)
			sub = fmt.Sprintf("%d commits", len(cs))
			for i, c := range cs {
				if i == s.cursor {
					cur = len(lines)
				}
				lines, hits = append(lines, commitRow(c, i == s.cursor, iw)), append(hits, i)
			}
			if len(cs) == 0 {
				lines, hits = append(lines, dim.Render(" No commits match.")), append(hits, -1)
			}
		}
	} else {
		totalPRs := 0
		switch {
		case s.err != nil:
			for _, l := range wrap("Could not load the Inbox: "+visible(s.err.Error()), iw) {
				lines, hits = append(lines, l), append(hits, -1)
			}
		case !s.loaded:
			lines, hits = append(lines, "", "  "+lipgloss.NewStyle().Foreground(p.cyanColor).Render(m.spinFrame()+" Loading…")), append(hits, -1, -1)
		default:
			i := 0
			secHdr := lipgloss.NewStyle().Foreground(p.cyanColor).Bold(true)
			hiHdr := lipgloss.NewStyle().Foreground(p.warnColor).Bold(true)
			for _, sec := range s.visible() {
				if len(lines) > 0 {
					lines, hits = append(lines, ""), append(hits, -1)
				}
				if sec.Highlight {
					lines, hits = append(lines, " "+hiHdr.Render(fmt.Sprintf("★ %s  %d", sec.Title, len(sec.Items)))), append(hits, -1)
				} else {
					lines, hits = append(lines, " "+secHdr.Render(fmt.Sprintf("%s  %d", sec.Title, len(sec.Items)))), append(hits, -1)
				}
				for _, it := range sec.Items {
					if i == s.cursor {
						cur = len(lines)
					}
					lines, hits = append(lines, inboxRow(it, i == s.cursor, sec.Highlight, s.progress[it.Number], agentSummary(m.ag.sessions[it.Number]), iw)), append(hits, i)
					i++
				}
				if len(sec.Items) == 0 {
					lines, hits = append(lines, dim.Render("   none")), append(hits, -1)
				}
			}
			totalPRs = i
			if i == 0 && s.filter != "" {
				lines, hits = append(lines, dim.Render(" No PR matches.")), append(hits, -1)
			}
		}
		if s.loaded && s.err == nil {
			sub = fmt.Sprintf("%d PRs", totalPRs)
			if !s.updatedAt.IsZero() {
				sub += " · " + s.updatedAt.Local().Format("15:04:05")
			}
		}
	}
	ih := max(1, bodyH-2)
	s.top = clamp(s.top, max(0, cur-ih+1), cur)
	s.top = clamp(s.top, 0, max(0, len(lines)-ih))
	s.bodyY = 3
	s.rowHits = nil
	if s.top < len(hits) {
		s.rowHits = hits[s.top:min(len(hits), s.top+ih)]
	}
	vis := lines[min(s.top, len(lines)):]
	mainPanel := m.renderPanel(paneInbox, 0, 2, panelTitle, sub, vis, m.w, bodyH, true, p.mainBG, scrollInfo{top: s.top, visible: ih, total: len(lines)})
	if m.ov == agentsOverlay {
		mainPanel = m.overlayView(bodyH, 2)
	}

	// Docked Design System Keycap Footer matching the PR view.
	tabLabel := "Commits"
	if s.tab == commitsInboxTab {
		tabLabel = "Pull Requests"
	}
	var footerContent string
	if m.armed != "" && m.armedNote != "" {
		footerContent = dim.Render(" " + m.armedNote)
	} else if m.note != "" {
		footerContent = dim.Render(" " + visible(m.note))
	} else {
		secondary := []string{keycap("tab", tabLabel), keycap("type", "Filter"), keycap("↑/↓", "Move")}
		if s.dir != "" {
			secondary = secondary[1:]
		} else if m.agentsOff() == "" {
			secondary = append(secondary, keycap("ctrl+a", m.agentsLabel()))
		}
		footerContent = fitKeycaps(
			[]string{hotcap("enter", "Open")},
			append(secondary, keycap("ctrl+r", "Refresh")),
			[]string{keycap("esc", "Quit")},
			m.w,
		)
		if s.opening > 0 {
			footerContent = lipgloss.NewStyle().Foreground(p.cyanColor).Render(fmt.Sprintf(" %s Opening #%d… · ", m.spinFrame(), s.opening)) + footerContent
		} else if s.openingLabel != "" {
			footerContent = lipgloss.NewStyle().Foreground(p.cyanColor).Render(fmt.Sprintf(" %s Opening %s… · ", m.spinFrame(), s.openingLabel)) + footerContent
		}
	}
	footer := barLine(footerContent, m.w, p.footerBG)

	return joinVertical(header, filterBar, mainPanel, footer)
}

func commitRow(c repo.RecentCommit, on bool, w int) string {
	p := currentPalette
	mergeTag := ""
	if c.Merge {
		mergeTag = " " + lipgloss.NewStyle().Foreground(p.cyanColor).Bold(true).Render("[merge]")
	}
	meta := dim.Render(fmt.Sprintf("  %s · %s", c.Author, age(c.Date))) + mergeTag
	sha := lipgloss.NewStyle().Foreground(p.accentColor).Bold(true).Render(c.ShortSHA)
	budget := max(4, w-4-ansi.StringWidth(c.ShortSHA)-1-ansi.StringWidth(meta))
	subj := ansi.Truncate(c.Subject, budget, "…")
	if on {
		return activeRow(sha+" "+bold.Render(subj)+meta, w)
	}
	return "  " + sha + " " + subj + meta
}

func statusBadge(label string) string {
	p := currentPalette
	switch label {
	case "approved":
		return addSty.Render("[approved]") + " "
	case "changes req":
		return delSty.Render("[changes req]") + " "
	case "queued":
		return lipgloss.NewStyle().Foreground(p.cyanColor).Bold(true).Render("[queued]") + " "
	case "merged":
		return accent.Render("[merged]") + " "
	case "reviewed":
		return dim.Render("[reviewed]") + " "
	case "draft":
		return dim.Render("[draft]") + " "
	case "closed":
		return delSty.Render("[closed]") + " "
	default:
		return ""
	}
}

func inboxRow(it github.InboxItem, on, highlight bool, p app.Progress, agents string, w int) string {
	done := ""
	if p.Total > 0 {
		done = fmt.Sprintf(" · %d/%d reviewed", p.Done, p.Total)
	}
	if agents != "" {
		done += " · agent " + agents
	}
	badge := ""
	if highlight {
		badge = warn.Render("[review]") + " "
	}
	stBadge := statusBadge(it.StatusLabel())
	botBadge := ""
	if it.IsBot {
		botBadge = lipgloss.NewStyle().Background(currentPalette.cyanColor).Foreground(currentPalette.tabActiveFG).Bold(true).Render("[bot]") + " "
	}
	dateCol := ""
	if !it.Created.IsZero() {
		dateCol = dim.Render(fmt.Sprintf("%6s", age(it.Created))) + "  "
	}
	meta := dim.Render(fmt.Sprintf("  @%s · ", it.Author)) + sizeStyle(it.Additions+it.Deletions).Render(fmt.Sprintf("+%d -%d", it.Additions, it.Deletions)) + dim.Render(done)
	prefix := fmt.Sprintf("%s#%d ", it.Repo, it.Number)
	budget := max(4, w-4-ansi.StringWidth(dateCol)-ansi.StringWidth(badge)-ansi.StringWidth(botBadge)-ansi.StringWidth(stBadge)-ansi.StringWidth(prefix)-ansi.StringWidth(meta))
	title := ansi.Truncate(it.Title, budget, "…")
	if on {
		return activeRow(dateCol+badge+botBadge+stBadge+bold.Render(prefix+title)+meta, w)
	}
	if highlight {
		return "  " + dateCol + badge + botBadge + stBadge + bold.Render(prefix+title) + meta
	}
	if it.IsBot {
		return "  " + dateCol + botBadge + stBadge + lipgloss.NewStyle().Foreground(currentPalette.cyanColor).Render(prefix+title) + meta
	}
	return "  " + dateCol + stBadge + prefix + title + meta
}

// sizeStyle colours a PR's changed-line count: the bigger the PR, the louder.
// ponytail: fixed line thresholds; make them relative to the repo if they misfire.
func sizeStyle(lines int) lipgloss.Style {
	switch {
	case lines >= 1000:
		return overSty
	case lines >= 400:
		return delSty
	case lines >= 100:
		return warn
	case lines >= 20:
		return lipgloss.NewStyle().Foreground(currentPalette.textPrimary)
	}
	return dim
}

func age(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d.Hours())) + "h"
	}
	return strconv.Itoa(int(d.Hours()/24)) + "d"
}
