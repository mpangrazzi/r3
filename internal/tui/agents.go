package tui

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
)

// agentsPanel is A's panel (ctrl+a in the Inbox): the Presets, the comment
// style, and the Agent Sessions of one PR. Claude Code runs the sessions;
// r3 starts them, lists them, attaches to them and drafts comments from them.
type agentsPanel struct {
	all     bool // every PR's sessions, not one PR's
	pr      github.PR
	wt      repo.Worktree // the PR worktree, "" until fetched
	sel     int
	naming  input  // the name of a new Preset
	preview string // the Preset whose prompt is on show before it starts
	note    string // the Reviewer's extra instructions for this PR only
	noteIn  input  // on while the note is typed
	consent string // the Preset waiting for consent to run the PR's code
	anyway  string // the Preset the Reviewer chose to start despite missing skills
	confirm string // the session whose worktree holds work: x again removes it
	page    string // the session on its own page (session_page.go), or ""
	fsel    int    // the Finding selected on the page
	diff    bool   // show the selected Finding's fix instead of its code
	text    input  // on while the selected Finding's comment is edited
}

// agentsState is what r3 knows of its Agent Sessions, kept across PRs.
type agentsState struct {
	p             agentsPanel
	sessions      map[int][]app.AgentSession
	busy          map[string]string            // session ID -> what r3 is doing with it
	polling       bool                         // a poll tick is pending; reopening the panel must not start another
	reviews       map[string]app.SessionReview // by session id
	cachedOf      int                          // the PR whose cached SessionReviews are loaded
	skills        map[string]bool              // what a session would have; nil until checked
	skillsAt      string                       // "checking", or why the check failed
	fixes         map[string][]repo.Fix        // each session's fix commits, by session id
	fixesHead     map[string]string
	presetsLoaded bool
	presets       []app.PresetInfo
	commentStyle  string
	fixInstr      string
}

type (
	sessionsMsg struct {
		s   map[int][]app.AgentSession
		err error
	}
	sessionStartedMsg struct {
		s   app.AgentSession
		err error
	}
	sessionRemovedMsg struct {
		s   app.AgentSession
		err error
	}
	removalWarningMsg struct {
		s    app.AgentSession
		lost string
		err  error
	}
	skillsMsg struct {
		have map[string]bool
		err  error
	}
	agentOpenMsg struct {
		pr  github.PR
		wt  repo.Worktree
		sel string // the session to select once the PR is open
		err error
	}
	agentPollMsg  struct{}
	attachDoneMsg struct{ err error }
)

const agentPollInterval = 3 * time.Second

func (m *Model) invalidateAgentFiles() {
	m.ag.presetsLoaded = false
	m.ag.presets = nil
	m.ag.commentStyle = ""
	m.ag.fixInstr = ""
	m.ag.p.anyway = ""
}

func (m *Model) presetWorktree() repo.Worktree {
	if m.ag.p.wt.Base != "" {
		return m.ag.p.wt
	}
	return m.wt
}

func (m *Model) ensureAgentFiles() {
	if m.ag.presetsLoaded {
		return
	}
	m.ag.presetsLoaded = true
	m.ag.presets = app.PresetsFor(m.repo, m.presetWorktree())
	m.ag.commentStyle = app.CommentStyle()
	m.ag.fixInstr = app.FixInstructions()
}

func (m *Model) presetInfo(name string) (app.PresetInfo, bool) {
	m.ensureAgentFiles()
	for _, p := range m.ag.presets {
		if p.Name == name {
			return p, true
		}
	}
	return app.PresetFor(m.repo, m.presetWorktree(), name)
}

func (m *Model) presetPrompt(name string) string {
	p, _ := m.presetInfo(name)
	return p.Text
}

// agentsOff is why Agent Sessions cannot run, or "".
func (m *Model) agentsOff() string {
	if m.repo != nil && m.repo.Bare {
		return "Agent Sessions need a local clone: run r3 from inside a clone of " + m.repo.Owner + "/" + m.repo.Name
	}
	if m.llm.opts.NoLLM {
		return "Agent Sessions are off with --no-llm"
	}
	if !m.hasCLI("claude") {
		return "Agent Sessions need the claude CLI: it is not installed"
	}
	return ""
}

// agentsOffered reports whether the key bars, help and palette list A.
func (m *Model) agentsOffered() bool { return !m.IsCommit() && m.agentsOff() == "" }

func (m *Model) openAgents() tea.Cmd {
	if m.IsCommit() {
		m.note = "Agent Sessions run on PRs, not on a commit view"
		return nil
	}
	if s := m.agentsOff(); s != "" {
		m.note = s
		return nil
	}
	return m.showAgents(m.pr, m.wt)
}

func (m *Model) showAgents(pr github.PR, wt repo.Worktree) tea.Cmd {
	m.ag.p = agentsPanel{pr: pr, wt: wt}
	m.invalidateAgentFiles()
	m.ensureAgentFiles()
	m.ov, m.ovTop = agentsOverlay, 0
	return tea.Batch(m.loadSessions(), m.pollAgents(), m.checkSkills())
}

// checkSkills asks Claude Code once per r3 run which skills a session
// would have, so the panel can flag the ones a Preset names but lacks.
func (m *Model) checkSkills() tea.Cmd {
	if m.ag.skills != nil || m.ag.skillsAt == "checking" {
		return nil
	}
	m.ag.skillsAt = "checking"
	dir := m.repo.Dir
	return func() tea.Msg {
		have, err := agent.AvailableSkills(context.Background(), dir)
		return skillsMsg{have, err}
	}
}

// missing are the skills text names that a session would not have, or nil
// while that is unknown.
func (m *Model) missing(text string) []string {
	if m.ag.skills == nil {
		return nil
	}
	return agent.MissingSkills(text, m.ag.skills)
}

func (m *Model) loadSessions() tea.Cmd {
	r := m.repo
	return func() tea.Msg {
		s, err := app.AgentSessions(r)
		return sessionsMsg{s, err}
	}
}

func (m *Model) pollAgents() tea.Cmd {
	if m.ag.polling || os.Getenv("R3_NO_SPINNER") == "1" {
		return nil
	}
	m.ag.polling = true
	return tea.Tick(agentPollInterval, func(time.Time) tea.Msg { return agentPollMsg{} })
}

// agentRow is one row of the panel: a Preset, the comment style, or a session.
type agentRow struct {
	preset  string
	file    string // "comments" or "fixes": the comment style or fix instructions
	session *app.AgentSession
}

func (m *Model) agentRows() []agentRow {
	var rs []agentRow
	if m.ag.p.all {
		for _, n := range m.sessionPRs() {
			for i := range m.ag.sessions[n] {
				rs = append(rs, agentRow{session: &m.ag.sessions[n][i]})
			}
		}
		return rs
	}
	for i := range m.ag.sessions[m.ag.p.pr.Number] {
		rs = append(rs, agentRow{session: &m.ag.sessions[m.ag.p.pr.Number][i]})
	}
	m.ensureAgentFiles()
	for _, p := range m.ag.presets {
		rs = append(rs, agentRow{preset: p.Name})
	}
	return append(rs, agentRow{file: "comments"}, agentRow{file: "fixes"})
}

// sessionPRs are the PRs with sessions, those that need the Reviewer
// first, then running ones, then by number.
func (m *Model) sessionPRs() []int {
	rank := func(n int) int {
		switch sessionsTag(m.ag.sessions[n]) {
		case "needs you":
			return 0
		case "running":
			return 1
		}
		return 2
	}
	ns := slices.Collect(maps.Keys(m.ag.sessions))
	slices.SortFunc(ns, func(a, b int) int { return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(b, a)) })
	return slices.DeleteFunc(ns, func(n int) bool { return len(m.ag.sessions[n]) == 0 })
}

// prTitle is PR n's title as r3 knows it, or "".
func (m *Model) prTitle(n int) string {
	if m.pr.Number == n {
		return m.pr.Title
	}
	if m.ag.p.pr.Number == n {
		return m.ag.p.pr.Title
	}
	for _, s := range m.ag.sessions[n] {
		if _, t, ok := strings.Cut(s.Name, " · "); ok {
			return t
		}
	}
	if m.inbox != nil {
		for _, it := range m.inbox.flat() {
			if it.Number == n {
				return it.Title
			}
		}
	}
	return ""
}

// active says whether any session may still change on its own.
func (m *Model) active() bool {
	for _, ss := range m.ag.sessions {
		for _, s := range ss {
			if st := sessionState(s.Session); st == "running" || st == "needs you" {
				return true
			}
		}
	}
	return false
}

// agentsUpdate is Update's hook for Agent Sessions: their messages, and the
// panel's keys wherever it is open.
func (m *Model) agentsUpdate(msg tea.Msg) (tea.Cmd, bool) {
	a := &m.ag
	if cmd, ok := m.pageUpdate(msg); ok {
		return cmd, true
	}
	switch msg := msg.(type) {
	case sessionsMsg:
		if msg.err != nil {
			if m.ov == agentsOverlay {
				m.note = "claude agents: " + msg.err.Error()
			}
			return nil, true
		}
		if n := m.changed(a.sessions, msg.s); n != "" && m.armed == "" && a.p.confirm == "" {
			m.note = n
		}
		a.sessions = msg.s
		var cmds []tea.Cmd
		if s, ok := m.pageSession(); ok && m.ov == agentsOverlay {
			cmds = append(cmds, m.loadReview(s), m.loadFixes(s))
		}
		if m.active() {
			cmds = append(cmds, m.pollAgents())
		}
		return tea.Batch(cmds...), true
	case skillsMsg:
		a.skills, a.skillsAt = msg.have, ""
		if msg.err != nil {
			a.skillsAt = msg.err.Error()
		}
		return nil, true
	case agentPollMsg:
		a.polling = false
		if m.ov != agentsOverlay && !m.active() {
			return nil, true
		}
		return tea.Batch(m.loadSessions(), m.pollAgents()), true
	case agentOpenMsg:
		if m.inbox != nil {
			m.inbox.opening = 0
		}
		if msg.err != nil {
			m.note = msg.err.Error()
			return nil, true
		}
		cmds := []tea.Cmd{m.resetForPR(msg.pr, msg.wt), m.showAgents(msg.pr, msg.wt), m.selectSession(msg.sel)}
		for _, s := range m.ag.sessions[msg.pr.Number] {
			if s.ID == msg.sel {
				cmds = append(cmds, m.openPage(s))
			}
		}
		return tea.Batch(cmds...), true
	case sessionStartedMsg:
		if msg.err != nil {
			m.note = "Agent Session not started: " + msg.err.Error()
			return nil, true
		}
		if a.sessions == nil {
			a.sessions = map[int][]app.AgentSession{}
		}
		a.sessions[msg.s.PR] = append([]app.AgentSession{msg.s}, a.sessions[msg.s.PR]...)
		m.note = fmt.Sprintf("Agent Session %s started on #%d · enter opens it, a attaches", msg.s.ID, msg.s.PR)
		return m.loadSessions(), true
	case removalWarningMsg:
		if m.ag.p.confirm == msg.s.ID {
			m.note = formatRemovalWarning(msg.s, msg.lost, msg.err)
		}
		return nil, true
	case sessionRemovedMsg:
		delete(a.busy, msg.s.ID)
		if msg.err != nil {
			m.note = "Removing session " + msg.s.ID + ": " + msg.err.Error()
		} else {
			m.note = "Session " + msg.s.ID + " removed, with its worktree and Claude Code conversation"
		}
		return m.loadSessions(), true
	case attachDoneMsg:
		if msg.err != nil {
			m.note = "claude attach: " + msg.err.Error()
		}
		return m.loadSessions(), true
	case tea.KeyPressMsg:
		if m.ov != agentsOverlay {
			return nil, false
		}
		return m.agentsKey(msg), true
	}
	return nil, false
}

func (m *Model) agentsKey(msg tea.KeyPressMsg) tea.Cmd {
	p := &m.ag.p
	k := msg.String()
	if k == "ctrl+c" {
		return tea.Quit
	}
	if p.naming.on {
		if submit, cancel := p.naming.key(msg); cancel {
			p.naming = input{}
		} else if submit {
			name := strings.TrimSpace(p.naming.text)
			p.naming = input{}
			return m.editInEditor(app.PresetFileFor(m.repo, m.presetWorktree(), name))
		}
		return nil
	}
	if p.consent != "" {
		preset := p.consent
		p.consent = ""
		if k != "y" {
			m.note = "Agent Session not started"
			return nil
		}
		if err := app.GrantConsent(m.repo.Owner, m.repo.Name, p.pr.HeadSHA, p.pr.Fork); err != nil {
			m.note = err.Error()
			return nil
		}
		return m.startSession(preset)
	}
	if p.noteIn.on {
		if submit, cancel := p.noteIn.key(msg); submit {
			p.note, p.noteIn = strings.TrimSpace(p.noteIn.text), input{}
		} else if cancel {
			p.noteIn = input{}
		}
		return nil
	}
	if p.preview != "" {
		return m.previewKey(k)
	}
	if p.page != "" {
		return m.pageKey(msg)
	}
	rows := m.agentRows()
	var row agentRow
	if len(rows) > 0 {
		p.sel = clamp(p.sel, 0, len(rows)-1)
		row = rows[p.sel]
	} else {
		p.sel = 0
	}
	if k != "x" {
		p.confirm = ""
	}
	switch k {
	case "esc", "q", "A":
		m.ov = noOverlay
	case "tab":
		if p.pr.Number == 0 {
			m.note = "Open a PR to start a session on it"
			return nil
		}
		p.all, p.sel, m.ovTop = !p.all, 0, 0
	case "j", "down":
		p.sel = clamp(p.sel+1, 0, max(0, len(rows)-1))
	case "k", "up":
		p.sel = max(p.sel-1, 0)
	case "n":
		if !p.all {
			p.naming = input{on: true}
		}
	case "e", "enter":
		switch {
		case row.preset != "" && k == "e":
			return m.editInEditor(app.PresetFileFor(m.repo, m.presetWorktree(), row.preset))
		case row.preset != "":
			p.preview, p.note, m.ovTop = row.preset, "", 0
		case row.file == "comments":
			return m.editInEditor(app.CommentStyleFile())
		case row.file == "fixes":
			return m.editInEditor(app.FixInstructionsFile())
		case row.session != nil && k == "enter" && p.all:
			return m.openSessionPR(*row.session)
		case row.session != nil && k == "enter":
			return m.openPage(*row.session)
		}
	case "a":
		if row.session != nil {
			return tea.ExecProcess(agent.AttachCmd(row.session.ID), func(err error) tea.Msg { return attachDoneMsg{err} })
		}
	case "x":
		s := row.session
		if s == nil || m.ag.busy[s.ID] != "" {
			return nil
		}
		if p.confirm != s.ID {
			p.confirm = s.ID
			rs := *s
			m.note = formatRemovalWarning(rs, "", nil)
			return func() tea.Msg {
				lost, err := app.RemovalLoses(rs)
				return removalWarningMsg{s: rs, lost: lost, err: err}
			}
		}
		p.confirm = ""
		m.setBusy(s.ID, "removing")
		r, rs := m.repo, *s
		return tea.Batch(m.ensureSpinner(), func() tea.Msg { return sessionRemovedMsg{rs, app.RemoveAgentSession(r, rs)} })
	}
	return nil
}

// previewKey handles the keys while a Preset's prompt is on show.
func (m *Model) previewKey(k string) tea.Cmd {
	p := &m.ag.p
	page := max(1, m.overlayRows()-1)
	switch k {
	case "esc", "q":
		p.preview, m.ovTop = "", 0
	case "j", "down":
		m.ovTop++
	case "k", "up":
		m.ovTop = max(0, m.ovTop-1)
	case "pgdown":
		m.ovTop += page
	case "pgup":
		m.ovTop = max(0, m.ovTop-page)
	case "e":
		return m.editInEditor(app.PresetFileFor(m.repo, m.presetWorktree(), p.preview))
	case "i":
		p.noteIn = input{on: true, text: p.note, multi: true}
	case "enter":
		if miss := m.missing(m.presetPrompt(p.preview) + "\n" + p.note); len(miss) > 0 && p.anyway != p.preview {
			p.anyway = p.preview
			m.note = fmt.Sprintf("%s not available to the session · enter again starts anyway", strings.Join(miss, ", "))
			return nil
		}
		if !app.HasConsent(m.repo.Owner, m.repo.Name, p.pr.HeadSHA) {
			p.consent, m.ovTop = p.preview, 0
			return nil
		}
		return m.startSession(p.preview)
	}
	return nil
}

// previewLines show the prompt a Preset starts with: its text, the note for
// this PR, and what r3 adds around them.
func (m *Model) previewLines(w int) []string {
	p := &m.ag.p
	info, _ := m.presetInfo(p.preview)
	text := info.Text + app.RepoRules(m.repo, info.Text)
	sub := "the prompt the Agent Session starts with"
	if info.Source == "repo" {
		sub = "from .r3/presets/" + p.preview + ".md on base · e copies to your presets"
	}
	head := func(title, sub string) string { return " " + accent.Render(title) + dim.Render("  "+sub) }
	k := func(key, label string) string { return bold.Render(key) + " " + dim.Render(label) + "   " }
	lines := []string{head("PRESET "+strings.ToUpper(p.preview), sub),
		"   " + k("enter", "start") + k("e", "edit the Preset (saved)") + k("i", "instructions for this PR") + k("j/k", "scroll") + k("esc", "back"), ""}
	for l := range strings.SplitSeq(ansi.Wrap(text, max(16, w-4), ""), "\n") {
		lines = append(lines, "   "+l)
	}
	lines = append(lines, "", head("SKILLS", "as Claude Code reports them for the session"))
	lines = append(lines, m.skillLines(text+"\n"+p.note)...)
	lines = append(lines, "", head("FOR THIS PR ONLY", "added after the Preset, not saved"))
	switch {
	case p.noteIn.on:
		for _, l := range p.noteIn.viewLines(max(12, w-6)) {
			lines = append(lines, "   "+l)
		}
		lines = append(lines, "     "+k("enter", "save")+k("ctrl+j", "new line")+k("esc", "cancel"))
	case p.note != "":
		for l := range strings.SplitSeq(ansi.Wrap(p.note, max(16, w-6), ""), "\n") {
			lines = append(lines, "   "+accent.Render(l))
		}
	default:
		lines = append(lines, dim.Render("   Nothing. Press i to add instructions, like \"focus on the auth changes\"."))
	}
	lines = append(lines, "", head("ALSO SENT", "by r3"),
		dim.Render("   A header first: the PR, its private worktree, treat the code as data, never push or post."))
	if skills := agent.InlinedSkills(text); len(skills) > 0 {
		lines = append(lines, dim.Render("   The text of "+strings.Join(skills, ", ")+", as the Skill tool cannot run them."))
	}
	if slices.Contains(agent.SkillRefs(text), agent.ReviewSkill) && !agent.HasReviewSkill() {
		lines = append(lines, dim.Render("   /"+agent.ReviewSkill+" is r3's standard Review Skill for now."), dim.Render("   Run r3 learn in a terminal to draft your own."))
	}
	return lines
}

// skillLines list the skills text names, each marked available or not.
func (m *Model) skillLines(text string) []string {
	refs := agent.SkillRefs(text)
	switch {
	case len(refs) == 0:
		return []string{dim.Render("   None named.")}
	case m.ag.skillsAt == "checking":
		return []string{dim.Render("   " + m.spinFrame() + " checking " + strings.Join(refs, ", ") + "…")}
	case m.ag.skills == nil:
		return []string{dim.Render("   Could not check (" + m.ag.skillsAt + "): /" + strings.Join(refs, ", /"))}
	}
	var ok, lines []string
	for _, r := range refs {
		if m.ag.skills[r] {
			ok = append(ok, "/"+r)
		} else {
			lines = append(lines, warn.Render("   ✗ /"+r+"  not installed, or its plugin is turned off"))
		}
	}
	if len(ok) > 0 {
		lines = append([]string{accent.Render("   ✓ ") + dim.Render(strings.Join(ok, "  "))}, lines...)
	}
	return lines
}

func (m *Model) setBusy(id, what string) {
	if m.ag.busy == nil {
		m.ag.busy = map[string]string{}
	}
	m.ag.busy[id] = what
}

// startSession fetches the PR head if needed and starts preset on it, with
// the panel's note for this PR.
func (m *Model) startSession(preset string) tea.Cmd {
	r, pr, wt, note := m.repo, m.ag.p.pr, m.ag.p.wt, m.ag.p.note
	m.ag.p.preview, m.ag.p.note, m.ovTop = "", "", 0
	m.note = fmt.Sprintf("Starting %s on #%d…", preset, pr.Number)
	return func() tea.Msg {
		wt, err := headWorktree(r, pr, wt)
		if err != nil {
			return sessionStartedMsg{err: err}
		}
		s, err := app.StartAgentSession(r, pr, wt, preset, note)
		return sessionStartedMsg{s, err}
	}
}

// headWorktree is wt when it holds pr's head, else the PR worktree checked
// out anew (from the Inbox, wt may not exist yet).
// ponytail: two starts on one unfetched PR fetch it twice at once; serialise if git complains.
func headWorktree(r *repo.Repo, pr github.PR, wt repo.Worktree) (repo.Worktree, error) {
	if wt.Path != "" && wt.Head == pr.HeadSHA {
		return wt, nil
	}
	return app.CheckoutPR(r, pr)
}

func (m *Model) sessionRuns(sc agent.Scope) []*run {
	var rs []*run
	for _, id := range slices.Sorted(maps.Keys(m.ag.reviews)) {
		rv := m.ag.reviews[id]
		if rv.PR == m.pr.Number {
			rs = append(rs, &run{def: agent.InsightDef{Name: "Agent Session " + id + " (" + rv.Preset + ")"}, sc: sc, state: done, fs: rv.Findings})
		}
	}
	return rs
}

// editInEditor opens the file path in $EDITOR (or $VISUAL).
func (m *Model) editInEditor(path string, err error) tea.Cmd {
	if err != nil {
		m.note = err.Error()
		return nil
	}
	ed := editorCommand()
	if len(ed) == 0 {
		m.note = "set $EDITOR to edit " + path
		return nil
	}
	return tea.ExecProcess(exec.Command(ed[0], append(ed[1:], path)...), func(err error) tea.Msg { return editorDoneMsg{err} })
}

func editorCommand() []string {
	return strings.Fields(cmp.Or(os.Getenv("EDITOR"), os.Getenv("VISUAL")))
}

func formatRemovalWarning(s app.AgentSession, lost string, err error) string {
	what := "its worktree"
	if err != nil {
		what += " (cannot tell what it holds: " + err.Error() + ")"
	} else if lost != "" {
		what += " with " + lost + " no branch has"
	}
	if st := sessionState(s.Session); st == "running" || st == "needs you" {
		what = "stops it while it is " + st + ", deletes " + what
	} else {
		what = "deletes " + what
	}
	return fmt.Sprintf("x again removes session %s for good: %s, its Claude Code conversation and its Findings · any other key keeps it", s.ID, what)
}

// openSessionPR opens s's PR on the review screen, with its sessions on
// show and s selected.
func (m *Model) openSessionPR(s app.AgentSession) tea.Cmd {
	if m.screen == reviewScreen && m.pr.Number == s.PR {
		m.ag.p = agentsPanel{pr: m.pr, wt: m.wt}
		return m.selectSession(s.ID)
	}
	m.note = fmt.Sprintf("Opening #%d…", s.PR)
	if m.inbox != nil {
		m.inbox.opening = s.PR
	}
	r := m.repo
	return tea.Batch(m.ensureSpinner(), func() tea.Msg {
		pr, wt, _, err := app.OpenPRNumber(r, s.PR)
		return agentOpenMsg{pr, wt, s.ID, err}
	})
}

// selectSession moves the panel's selection to session id.
func (m *Model) selectSession(id string) tea.Cmd {
	for i, r := range m.agentRows() {
		if r.session != nil && r.session.ID == id {
			m.ag.p.sel = i
		}
	}
	return nil
}

// changed words what moved between two session lists that the Reviewer
// should hear of: a session that finished or now needs them. "" if none.
func (m *Model) changed(old, now map[int][]app.AgentSession) string {
	if old == nil {
		return ""
	}
	was := map[string]string{}
	for _, ss := range old {
		for _, s := range ss {
			was[s.ID] = sessionState(s.Session)
		}
	}
	var news []string
	for _, n := range slices.Sorted(maps.Keys(now)) {
		for _, s := range now[n] {
			st, before := sessionState(s.Session), was[s.ID]
			if before == "" || before == st || (st != "done" && st != "needs you") {
				continue
			}
			news = append(news, fmt.Sprintf("session %s on #%d %s", s.ID, n, map[string]string{"done": "is done", "needs you": "needs you"}[st]))
		}
	}
	if len(news) == 0 {
		return ""
	}
	return strings.ToUpper(news[0][:1]) + strings.Join(news, ", ")[1:] + " · A shows it"
}

// progressText is a session's progress in a few words: its task count and
// what it is doing, or "".
func progressText(s app.AgentSession, live bool) string {
	p := s.Progress
	var parts []string
	if p.Total > 0 {
		parts = append(parts, fmt.Sprintf("%d/%d", p.Done, p.Total))
	}
	if live {
		if now := cmp.Or(p.Now, p.Last); now != "" {
			parts = append(parts, visible(now))
		}
	}
	return strings.Join(parts, " · ")
}

// taskBar draws done of total as a short bar.
func taskBar(done, total int) string {
	const n = 8
	f := done * n / max(1, total)
	return accent.Render(strings.Repeat("▰", f)) + dim.Render(strings.Repeat("▱", n-f))
}

// taskLines list a session's tasks under its row, and its last step.
func taskLines(s app.AgentSession, w int) []string {
	var lines []string
	for _, t := range s.Progress.Tasks {
		mark := dim.Render("◻ ")
		switch t.Status {
		case "completed":
			mark = accent.Render("✔ ")
		case "in_progress":
			mark = warn.Render("◼ ")
		}
		lines = append(lines, ansi.Truncate("       "+mark+visible(t.Subject), w, "…"))
	}
	if l := s.Progress.Last; l != "" {
		lines = append(lines, dim.Render(ansi.Truncate("       last: "+visible(l), w, "…")))
	}
	return lines
}

// sessionRow is a session's line in the panel: id, Preset, state, age and
// what r3 has read from it.
func (m *Model) sessionRow(s app.AgentSession) string {
	state := sessionState(s.Session)
	st := dim.Render("○ " + state)
	switch state {
	case "needs you":
		st = warn.Render("● " + state)
	case "running":
		st = accent.Render(m.spinFrame() + " " + state)
	case "done":
		st = accent.Render("✓ " + state)
	}
	if b := m.ag.busy[s.ID]; b != "" {
		st = accent.Render(m.spinFrame() + " " + b)
	}
	text := fmt.Sprintf("%-10s%-8s", s.ID, s.Preset) + st
	if p := s.Progress; p.Total > 0 {
		text += "  " + taskBar(p.Done, p.Total)
	}
	var more []string
	live := state == "running" || state == "needs you"
	if t := progressText(s, live); t != "" {
		more = append(more, t)
	}
	if s.StartedAt > 0 && !live {
		more = append(more, "started "+age(time.UnixMilli(s.StartedAt))+" ago")
	}
	if rv, ok := m.ag.reviews[s.ID]; ok {
		more = append(more, reviewTally(rv))
	}
	if len(more) > 0 {
		text += dim.Render(" · " + strings.Join(more, " · "))
	}
	return text
}

// reviewTally is how far the Reviewer has got with a session's Findings.
func reviewTally(rv app.SessionReview) string {
	n, decided, sent := len(rv.Findings), len(rv.Decisions), len(rv.Sent)
	t := fmt.Sprintf("%d %s", n, plural(n, "Finding"))
	switch {
	case n == 0:
	case sent+countSkips(rv) == n:
		t += ", all sent"
	case decided < n:
		t += fmt.Sprintf(", %d to decide", n-decided)
	default:
		t += fmt.Sprintf(", %d sent", sent)
	}
	return t
}

// rowLabel is a Preset or settings row's name and description.
func (m *Model) rowLabel(r agentRow) (string, string) {
	switch {
	case r.preset != "":
		info, _ := m.presetInfo(r.preset)
		first, _, _ := strings.Cut(info.Text, "\n")
		if info.Source == "built-in" && r.preset == "mine" {
			first = "reviews with your Review Skill"
			if !agent.HasReviewSkill() {
				first = "reviews with r3's standard Review Skill · run r3 learn to make it yours"
			}
		}
		name := r.preset
		if info.Source == "repo" {
			name += " " + dim.Render("repo")
		}
		return name, dim.Render(first)
	case r.file == "comments":
		return "Comment style", dim.Render("how Findings are worded as comments")
	}
	return "Fix instructions", dim.Render("how a session fixes the Findings you pick")
}

// rowText is the text a Preset or settings row runs with, "" for a session.
func (m *Model) rowText(r agentRow) string {
	m.ensureAgentFiles()
	switch {
	case r.preset != "":
		return m.presetPrompt(r.preset)
	case r.file == "comments":
		return m.ag.commentStyle
	case r.file == "fixes":
		return m.ag.fixInstr
	}
	return ""
}

// rowHints are the keys of the selected panel row, shown under it.
func rowHints(r agentRow, all bool) []string {
	k := func(pairs ...string) string {
		var b strings.Builder
		b.WriteString("     ")
		for i := 0; i < len(pairs); i += 2 {
			b.WriteString(bold.Render(pairs[i]) + " " + dim.Render(pairs[i+1]) + "   ")
		}
		return b.String()
	}
	switch {
	case r.session != nil && all:
		return []string{k("enter", "open its PR", "a", "attach (← then esc comes back)", "x", "remove")}
	case r.session != nil:
		return []string{k("enter", "open: Findings, decide, fix, send", "a", "attach (← then esc comes back)", "x", "remove")}
	case r.preset != "":
		return []string{k("enter", "show the prompt, then start", "e", "edit", "n", "new Preset")}
	}
	return []string{k("enter", "edit in $EDITOR")}
}

// agentTag is the header's pointer to the open PR's Agent Sessions, or "".
func (m *Model) agentTag() string {
	tag := ""
	if t := agentSummary(m.ag.sessions[m.pr.Number]); t != "" {
		tag = " · agent " + t + " (A)"
	}
	var others []string
	for _, n := range m.sessionPRs() {
		if n != m.pr.Number && sessionsTag(m.ag.sessions[n]) == "needs you" {
			others = append(others, fmt.Sprintf("#%d", n))
		}
	}
	if len(others) > 0 {
		tag += fmt.Sprintf(" · %s %s you (A tab)", strings.Join(others, ", "), map[bool]string{true: "needs", false: "need"}[len(others) == 1])
	}
	if tag == "" {
		return ""
	}
	return warn.Render(tag)
}

// sessionState words a session's state for the Reviewer.
func sessionState(s agent.Session) string {
	switch {
	case s.State == "blocked":
		return "needs you"
	case s.Status == "busy", s.State == "working", s.State == "starting":
		return "running"
	}
	return cmp.Or(s.State, s.Status, "unknown")
}

// agentsLabel names the Agent Sessions key, with how many sessions need
// the Reviewer or are running.
func (m *Model) agentsLabel() string {
	var need, run int
	for _, ss := range m.ag.sessions {
		for _, s := range ss {
			switch sessionState(s.Session) {
			case "needs you":
				need++
			case "running":
				run++
			}
		}
	}
	var parts []string
	if need > 0 {
		parts = append(parts, fmt.Sprintf("%d %s you", need, map[bool]string{true: "needs", false: "need"}[need == 1]))
	}
	if run > 0 {
		parts = append(parts, fmt.Sprintf("%d running", run))
	}
	if len(parts) == 0 {
		return "Agent Sessions"
	}
	return "Agent Sessions: " + strings.Join(parts, ", ")
}

// agentSummary is sessionsTag with the task count of a running session.
func agentSummary(ss []app.AgentSession) string {
	t := sessionsTag(ss)
	for _, s := range ss {
		if p := s.Progress; t == "running" && sessionState(s.Session) == "running" && p.Total > 0 {
			return fmt.Sprintf("%s %d/%d", t, p.Done, p.Total)
		}
	}
	return t
}

// sessionsTag is the state that matters most among a PR's sessions, or "".
func sessionsTag(ss []app.AgentSession) string {
	for _, st := range []string{"needs you", "running", "done"} {
		if slices.ContainsFunc(ss, func(s app.AgentSession) bool { return sessionState(s.Session) == st }) {
			return st
		}
	}
	if len(ss) > 0 {
		return sessionState(ss[0].Session)
	}
	return ""
}

func (m *Model) agentsLines(w int) []string {
	p := &m.ag.p
	lines := []string{dim.Render(fmt.Sprintf(" PR #%d %s", p.pr.Number, ansi.Truncate(p.pr.Title, max(8, w-12), "…"))), ""}
	if p.all {
		lines = []string{dim.Render(" Every PR of " + m.repo.Owner + "/" + m.repo.Name + " · the ones that need you first"), ""}
	}
	switch {
	case p.naming.on:
		lines = append(lines, " New Preset name: "+p.naming.viewWidth(max(12, w-20)), dim.Render(" lowercase letters, digits, - and _ · enter opens it in $EDITOR · esc cancels"), "")
	case p.consent != "":
		if p.pr.Fork {
			lines = append(lines, warn.Render(" !! FORK PR: the session may run code written by someone else on your machine !!"))
		}
		lines = append(lines,
			warn.Render(fmt.Sprintf(" An Agent Session may run this PR's tests and tools (head %.8s) with your Claude Code permissions. Allow?", p.pr.HeadSHA)),
			" y start "+p.consent+" · any other key cancels", "")
	}
	if p.preview != "" {
		return append(lines, m.previewLines(w)...)
	}
	if s, ok := m.pageSession(); ok && p.page != "" {
		return append(lines[len(lines)-1:], m.pageLines(s, w)...)
	}
	rows := m.agentRows()
	focus, section := 0, ""
	heading := func(title, sub string) {
		if section != "" {
			lines = append(lines, "")
		}
		section = title
		lines = append(lines, " "+accent.Render(title)+dim.Render("  "+sub))
	}
	if p.all && len(rows) == 0 {
		heading("AGENT SESSIONS", "")
		lines = append(lines, dim.Render("   None yet. Open a PR and press A to start one."))
	}
	if !p.all && len(m.ag.sessions[p.pr.Number]) == 0 {
		heading("AGENT SESSIONS", "on this PR")
		lines = append(lines, dim.Render("   None yet. Pick a Preset below and press enter to start one."))
	}
	for i, r := range rows {
		switch {
		case p.all && section != fmt.Sprint(r.session.PR):
			heading(fmt.Sprintf("#%d", r.session.PR), m.prTitle(r.session.PR))
			section = fmt.Sprint(r.session.PR)
		case !p.all && r.session != nil && section != "AGENT SESSIONS":
			heading("AGENT SESSIONS", "on this PR, newest first")
		case r.preset != "" && section != "PRESETS":
			heading("PRESETS", "saved review instructions")
		case r.file != "" && section != "SETTINGS":
			heading("SETTINGS", "used after a review")
		}
		text := ""
		if r.session != nil {
			text = m.sessionRow(*r.session)
		} else {
			name, desc := m.rowLabel(r)
			if miss := m.missing(m.rowText(r)); len(miss) > 0 {
				desc = warn.Render("✗ missing " + strings.Join(miss, ", "))
			}
			text = name + strings.Repeat(" ", max(1, 18-ansi.StringWidth(name))) + desc
		}
		if i == p.sel {
			focus = len(lines)
		}
		lines = append(lines, ansi.Truncate(cursor(i == p.sel, " "+text), w, "…"))
		if i == p.sel {
			if r.session != nil {
				lines = append(lines, taskLines(*r.session, w)...)
			}
			lines = append(lines, rowHints(r, p.all)...)
		}
	}
	foot := " j/k move · tab every PR's sessions · esc closes"
	switch {
	case p.all && p.pr.Number != 0:
		foot = fmt.Sprintf(" j/k move · tab back to #%d · esc closes", p.pr.Number)
	case p.all:
		foot = " j/k move · esc closes"
	}
	lines = append(lines, "", dim.Render(foot))
	m.ovTop = clamp(m.ovTop, max(0, focus-m.overlayRows()+2), focus)
	return lines
}
