package tui

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/repo"
)

// The session page is one Agent Session from review to delivery, in four
// steps: Review (the session runs), Decide (the Reviewer marks each Finding
// comment, fix or skip), Fix (the session fixes the ones marked fix, one
// commit each) and Send (comments go to the pending Review, fixes to the
// Deliver pane, which pushes them as a Commit or adds them as Suggestions).
// It needs the session's PR open: Draft Comments and Edits belong to it.

type (
	reviewMsg struct {
		s   app.AgentSession
		rv  app.SessionReview
		err error
	}
	fixesMsg struct {
		id    string
		fixes []repo.Fix
		err   error
	}
	fixStartedMsg struct {
		id   string
		nums []int
		err  error
	}
	draftedMsg struct {
		id      string
		ds      []app.DraftComment
		summary string
		idx     []int // the Findings these comments come from
		err     error
	}
)

// pageSession is the session on the page, if it is still listed.
func (m *Model) pageSession() (app.AgentSession, bool) {
	for _, s := range m.ag.sessions[m.pr.Number] {
		if s.ID == m.ag.p.page {
			return s, true
		}
	}
	return app.AgentSession{}, false
}

// openPage shows session s, reading its Findings when it has finished and
// they are not cached yet, and its fix commits.
func (m *Model) openPage(s app.AgentSession) tea.Cmd {
	p := &m.ag.p
	p.page, p.fsel, p.diff, p.text, m.ovTop = s.ID, 0, false, input{}, 0
	m.cachedReviews()
	return tea.Batch(m.loadReview(s), m.loadFixes(s))
}

func (m *Model) loadReview(s app.AgentSession) tea.Cmd {
	if _, ok := m.ag.reviews[s.ID]; ok || sessionState(s.Session) != "done" || m.ag.busy[s.ID] != "" {
		return nil
	}
	m.setBusy(s.ID, "reading its Findings")
	r, pr, wt := m.repo, m.pr, m.wt
	return tea.Batch(m.ensureSpinner(), func() tea.Msg {
		wt, err := headWorktree(r, pr, wt)
		if err != nil {
			return reviewMsg{s: s, err: err}
		}
		rv, err := app.ReviewOf(context.Background(), r, wt, s)
		return reviewMsg{s, rv, err}
	})
}

func (m *Model) loadFixes(s app.AgentSession) tea.Cmd {
	return func() tea.Msg {
		fs, err := repo.Fixes(s.Cwd)
		return fixesMsg{s.ID, fs, err}
	}
}

// pageUpdate handles the page's messages.
func (m *Model) pageUpdate(msg tea.Msg) (tea.Cmd, bool) {
	a := &m.ag
	switch msg := msg.(type) {
	case reviewMsg:
		delete(a.busy, msg.s.ID)
		if msg.err != nil {
			m.note = fmt.Sprintf("Reading the Findings of session %s: %v", msg.s.ID, msg.err)
			return nil, true
		}
		if a.reviews == nil {
			a.reviews = map[string]app.SessionReview{}
		}
		a.reviews[msg.s.ID] = msg.rv
	case fixesMsg:
		if msg.err == nil {
			if a.fixes == nil {
				a.fixes = map[string][]repo.Fix{}
			}
			a.fixes[msg.id] = msg.fixes
		}
	case fixStartedMsg:
		delete(a.busy, msg.id)
		if msg.err != nil {
			m.note = "Fixing: " + msg.err.Error()
			return nil, true
		}
		m.edit(msg.id, func(rv *app.SessionReview) {
			for _, n := range msg.nums {
				rv.Asked[n-1] = true
			}
		})
		m.note = fmt.Sprintf("Session %s is fixing %d %s, one commit each · a attaches", msg.id, len(msg.nums), plural(len(msg.nums), "Finding"))
		return m.loadSessions(), true
	case draftedMsg:
		delete(a.busy, msg.id)
		if msg.err != nil {
			m.note = "Drafting comments: " + msg.err.Error()
			return nil, true
		}
		m.rv.draft.Add(msg.ds, msg.summary)
		m.saveDraft()
		m.edit(msg.id, func(rv *app.SessionReview) {
			for _, i := range msg.idx {
				rv.Sent[i] = true
			}
			rv.SummarySent = rv.SummarySent || msg.summary != ""
		})
		m.note = fmt.Sprintf("%d Draft %s added to your pending review · P reads them before you submit", len(msg.ds), plural(len(msg.ds), "Comment"))
	default:
		return nil, false
	}
	return nil, true
}

// edit changes session id's SessionReview and saves it.
func (m *Model) edit(id string, f func(*app.SessionReview)) {
	rv, ok := m.ag.reviews[id]
	if !ok {
		return
	}
	if rv.Decisions == nil {
		rv.Decisions = map[int]string{}
	}
	if rv.Asked == nil {
		rv.Asked = map[int]bool{}
	}
	if rv.Sent == nil {
		rv.Sent = map[int]bool{}
	}
	f(&rv)
	m.ag.reviews[id] = rv
	if err := app.SaveReview(m.repo, rv); err != nil {
		m.note = "Saving decisions: " + err.Error()
	}
}

// pageKey handles the keys of the session page.
func (m *Model) pageKey(msg tea.KeyPressMsg) tea.Cmd {
	p := &m.ag.p
	s, ok := m.pageSession()
	if !ok {
		p.page = ""
		return nil
	}
	rv, read := m.ag.reviews[s.ID]
	if p.text.on {
		if submit, cancel := p.text.key(msg); cancel {
			p.text = input{}
		} else if submit {
			text := strings.TrimSpace(p.text.text)
			p.text = input{}
			if text != "" {
				m.edit(s.ID, func(rv *app.SessionReview) { rv.Findings[p.fsel].Text = text })
			}
		}
		return nil
	}
	k := msg.String()
	switch k {
	case "esc", "q":
		p.page, m.ovTop = "", 0
		return nil
	case "a":
		return tea.ExecProcess(agent.AttachCmd(s.ID), func(err error) tea.Msg { return attachDoneMsg{err} })
	}
	if !read || len(rv.Findings) == 0 {
		return nil
	}
	p.fsel = clamp(p.fsel, 0, len(rv.Findings)-1)
	i := p.fsel
	switch k {
	case "j", "down":
		p.fsel, p.diff = min(i+1, len(rv.Findings)-1), false
	case "k", "up":
		p.fsel, p.diff = max(i-1, 0), false
	case "c", "f", "s":
		if rv.Sent[i] {
			m.note = "Already sent: change it in P or the Deliver pane"
			return nil
		}
		d := map[string]string{"c": "comment", "f": "fix", "s": "skip"}[k]
		m.edit(s.ID, func(rv *app.SessionReview) {
			if rv.Decisions[i] == d {
				delete(rv.Decisions, i)
			} else {
				rv.Decisions[i] = d
			}
		})
		if p.fsel < len(rv.Findings)-1 && m.ag.reviews[s.ID].Decisions[i] != "" {
			p.fsel++ // on to the next Finding
		}
	case "e":
		p.text = input{on: true, text: rv.Findings[i].Text, multi: true}
	case "d":
		p.diff = !p.diff
	case "enter":
		return m.showFinding(rv.Findings[i])
	case "F":
		return m.askFixes(s, rv)
	case "S":
		return m.send(s, rv)
	}
	return nil
}

// showFinding closes the page on the Finding's line in the diff, with the
// Insight drawer open on it.
func (m *Model) showFinding(f agent.Finding) tea.Cmd {
	if m.review == nil {
		m.note = "The PR is still loading"
		return nil
	}
	m.ov, m.ins.open, m.ins.wide = noOverlay, true, int(agent.PRScope)
	sc := m.scope()
	_, fs := m.shown(sc)
	for i, g := range fs {
		if g.Insight == f.Insight && g.File == f.File && g.Line == f.Line {
			m.ins.sel = i
		}
	}
	m.jumpFinding(sc, f)
	return nil
}

// askFixes resumes the session to fix the Findings marked fix that it has
// not been asked to fix yet.
func (m *Model) askFixes(s app.AgentSession, rv app.SessionReview) tea.Cmd {
	var nums []int
	var fs []agent.Finding
	for i, f := range rv.Findings {
		if rv.Decisions[i] == "fix" && !rv.Asked[i] && !rv.Sent[i] {
			nums, fs = append(nums, i+1), append(fs, f)
		}
	}
	switch {
	case len(fs) == 0:
		m.note = "No Finding is marked fix and waiting: f marks one"
		return nil
	case sessionState(s.Session) != "done":
		m.note = fmt.Sprintf("Session %s is still %s: wait for it, or attach with a", s.ID, sessionState(s.Session))
		return nil
	case m.ag.busy[s.ID] != "":
		return nil
	}
	m.setBusy(s.ID, "starting fixes")
	return func() tea.Msg { return fixStartedMsg{s.ID, nums, app.FixFindings(s, nums, fs)} }
}

// send sends what is decided and ready: the Findings marked comment become
// Draft Comments (with the session's summary), and the fixed ones become
// accepted Edits in the Deliver pane, as Commits when the Reviewer can push.
func (m *Model) send(s app.AgentSession, rv app.SessionReview) tea.Cmd {
	var idx []int
	var cs []agent.Finding
	var fixed []int
	for i, f := range rv.Findings {
		switch {
		case rv.Sent[i]:
		case rv.Decisions[i] == "comment":
			idx, cs = append(idx, i), append(cs, f)
		case rv.Decisions[i] == "fix":
			if _, ok := app.FixFor(m.ag.fixes[s.ID], i+1); ok {
				fixed = append(fixed, i)
			}
		}
	}
	if len(cs) == 0 && len(fixed) == 0 {
		m.note = "Nothing to send yet: mark Findings c to comment, or f then F to fix"
		return nil
	}
	var cmd tea.Cmd
	if len(cs) > 0 {
		summary := ""
		if !rv.SummarySent {
			summary = rv.Summary
		}
		r, wt := m.repo, m.wt
		m.setBusy(s.ID, "drafting comments")
		cmd = func() tea.Msg {
			ds, sum, err := app.DraftComments(r, wt, cs, summary)
			return draftedMsg{s.ID, ds, sum, idx, err}
		}
	}
	if len(fixed) > 0 {
		var sent []int
		for _, i := range fixed {
			fx, _ := app.FixFor(m.ag.fixes[s.ID], i+1)
			if err := m.repo.Apply(m.wt, fx.Patch); err != nil {
				m.note = fmt.Sprintf("The fix for Finding %d does not apply to the PR as it is now: %v", i+1, err)
				break
			}
			e := &edit{n: len(m.ed.list) + 1, instr: fx.Subject, summary: rv.Findings[i].Text, step: accepted, diff: fx.Patch,
				sc: agent.Scope{Kind: agent.PRScope, Label: "fix from Agent Session " + s.ID}}
			m.ed.list = append(m.ed.list, e)
			m.choose(e)
			if m.pr.CannotPush() == "" {
				e.via = byCommit
			}
			sent = append(sent, i)
		}
		clear(m.fileLines)
		m.edit(s.ID, func(rv *app.SessionReview) {
			for _, i := range sent {
				rv.Sent[i] = true
			}
		})
		if len(sent) > 0 {
			m.ov = noOverlay
			m.openDeliver()
			m.note = fmt.Sprintf("%d %s ready to deliver · tab picks Commit or Suggestion · enter sends", len(sent), plural(len(sent), "fix"))
		}
	}
	return cmd
}

// findingState is where Finding i stands, in words, and whether it is done.
func (m *Model) findingState(s app.AgentSession, rv app.SessionReview, i int) (string, bool) {
	fx, fixed := app.FixFor(m.ag.fixes[s.ID], i+1)
	switch d := rv.Decisions[i]; {
	case rv.Sent[i] && d == "fix":
		return "fix sent to Deliver", true
	case rv.Sent[i]:
		return "comment sent to your review", true
	case d == "fix" && fixed:
		return "fixed: " + strings.TrimPrefix(fx.Subject, fmt.Sprintf("Fix %d: ", i+1)), false
	case d == "fix" && rv.Asked[i] && sessionState(s.Session) == "running":
		return "fixing…", false
	case d == "fix" && rv.Asked[i]:
		return "not fixed: a asks the session why", false
	case d == "fix":
		return "fix", false
	case d != "":
		return d, false
	}
	return "", false
}

// pageLines draw the session page.
func (m *Model) pageLines(s app.AgentSession, w int) []string {
	p := &m.ag.p
	rv, read := m.ag.reviews[s.ID]
	state := sessionState(s.Session)
	lines := []string{" " + bold.Render("Agent Session "+s.ID) + dim.Render(fmt.Sprintf(" · %s · #%d %s", s.Preset, s.PR, m.prTitle(s.PR))), ""}

	// The four steps, and where this session is.
	var decided, toFix, fixed, ready, sent int
	for i := range rv.Findings {
		d := rv.Decisions[i]
		if d != "" {
			decided++
		}
		_, isFixed := app.FixFor(m.ag.fixes[s.ID], i+1)
		switch {
		case rv.Sent[i]:
			sent++
		case d == "comment", d == "fix" && isFixed:
			ready++
		}
		if d == "fix" {
			toFix++
			if isFixed || rv.Sent[i] {
				fixed++
			}
		}
	}
	step := func(n int, name, status string, done, now bool) string {
		label := fmt.Sprintf("%d %s", n, name)
		switch {
		case done:
			return accent.Render(label+" ✓") + dim.Render(" "+status)
		case now:
			return bold.Render(label) + " " + warn.Render(status)
		}
		return dim.Render(label + " " + status)
	}
	n := len(rv.Findings)
	review := step(1, "REVIEW", progressText(s, false), read, !read)
	if !read && state == "running" {
		review = step(1, "REVIEW", m.spinFrame()+" "+cmp.Or(progressText(s, false), "running"), false, true)
	}
	decide := step(2, "DECIDE", fmt.Sprintf("%d/%d", decided, n), read && decided == n && n > 0, read && decided < n)
	fixing := step(3, "FIX", "—", false, false)
	if toFix == 0 && decided == n && n > 0 {
		fixing = step(3, "FIX", "nothing to fix", true, false)
	}
	if toFix > 0 {
		fixing = step(3, "FIX", fmt.Sprintf("%d/%d fixed", fixed, toFix), fixed == toFix, fixed < toFix && decided == n)
	}
	sendStatus := "—"
	switch {
	case ready > 0:
		sendStatus = fmt.Sprintf("%d ready", ready)
	case sent > 0:
		sendStatus = fmt.Sprintf("%d sent", sent)
	}
	sending := step(4, "SEND", sendStatus, sent > 0 && ready == 0 && sent+countSkips(rv) == n, ready > 0)
	arrow := dim.Render("  ›  ")
	lines = append(lines, " "+review+arrow+decide+arrow+fixing+arrow+sending, "")

	if !read {
		switch b := m.ag.busy[s.ID]; {
		case b != "":
			lines = append(lines, dim.Render("   "+m.spinFrame()+" "+b+"…"))
		case state == "running" || state == "needs you":
			lines = append(lines, dim.Render("   The Findings show here when the review is done."))
			lines = append(lines, taskLines(s, w)...)
		default:
			lines = append(lines, dim.Render("   No Findings read."))
		}
		return append(lines, "", pageKeys(false, s), "")
	}
	if n == 0 {
		lines = append(lines, dim.Render("   The session found nothing to report."))
	}
	if t := progressText(s, true); state == "running" && t != "" {
		lines = append(lines, dim.Render("   "+m.spinFrame()+" session: "+t), "")
	}
	p.fsel = clamp(p.fsel, 0, max(0, n-1))
	for i, f := range rv.Findings {
		where := fmt.Sprintf("%s:%d", f.File, f.Line)
		st, done := m.findingState(s, rv, i)
		mark := dim.Render("· undecided")
		switch {
		case done:
			mark = accent.Render("✓ " + st)
		case st == "skip":
			mark = dim.Render("skip")
		case st != "":
			mark = warn.Render(st)
		}
		first, _, _ := strings.Cut(f.Text, "\n")
		left := fmt.Sprintf("%2d  %-26s ", i+1, ansi.Truncate(where, 26, "…"))
		room := max(10, w-ansi.StringWidth(left)-ansi.StringWidth(mark)-8)
		row := left + ansi.Truncate(first, room, "…")
		if i == p.fsel {
			row = left // its text follows in full
		}
		row += strings.Repeat(" ", max(1, w-6-ansi.StringWidth(row)-ansi.StringWidth(mark))) + mark
		lines = append(lines, cursor(i == p.fsel, " "+row))
		if i == p.fsel {
			lines = append(lines, m.findingDetail(s, f, i, w)...)
		}
	}
	if rv.Summary != "" && !rv.SummarySent {
		lines = append(lines, "", dim.Render("   Also, for the review summary: ")+ansi.Truncate(rv.Summary, max(10, w-36), "…"))
	}
	lines = append(lines, "", pageKeys(true, s), " "+m.nextStep(s, rv, decided, ready))
	return lines
}

func countSkips(rv app.SessionReview) (n int) {
	for i := range rv.Findings {
		if rv.Decisions[i] == "skip" {
			n++
		}
	}
	return
}

// findingDetail is the selected Finding opened up: its comment as it would
// be posted, then the code it is about, or its fix when d shows that.
func (m *Model) findingDetail(s app.AgentSession, f agent.Finding, i, w int) []string {
	p := &m.ag.p
	pad := "        "
	var out []string
	if p.text.on {
		out = append(out, pad+dim.Render("comment · enter saves · ctrl+j new line · esc cancels"))
		for _, l := range p.text.viewLines(max(12, w-12)) {
			out = append(out, pad+l)
		}
	} else {
		for _, l := range strings.Split(ansi.Wrap(f.Text, max(12, w-12), ""), "\n") {
			out = append(out, pad+l)
		}
	}
	out = append(out, "")
	if fx, ok := app.FixFor(m.ag.fixes[s.ID], i+1); ok && p.diff {
		out = append(out, pad+bold.Render("The fix")+dim.Render(" · "+fx.Subject))
		var rows []string
		for _, l := range strings.Split(strings.TrimRight(fx.Patch, "\n"), "\n") {
			switch {
			case strings.HasPrefix(l, "+++ b/"):
				rows = append(rows, bold.Render(strings.TrimPrefix(l, "+++ b/")))
			case strings.HasPrefix(l, "diff --git"), strings.HasPrefix(l, "index "), strings.HasPrefix(l, "--- "), strings.HasPrefix(l, "+++ "),
				strings.HasPrefix(l, "new file"), strings.HasPrefix(l, "deleted file"):
			default:
				rows = append(rows, l)
			}
		}
		for j, l := range rows {
			if j == 24 {
				out = append(out, pad+dim.Render(fmt.Sprintf("… %d more lines", len(rows)-j)))
				break
			}
			switch {
			case strings.HasPrefix(l, "+"):
				l = accent.Render(l)
			case strings.HasPrefix(l, "-"):
				l = warn.Render(l)
			case strings.HasPrefix(l, "@@"), strings.HasPrefix(l, " "):
				l = dim.Render(l)
			}
			out = append(out, pad+ansi.Truncate(l, max(12, w-10), "…"))
		}
		return append(out, "")
	}
	for _, l := range m.codeAround(f) {
		out = append(out, pad+ansi.Truncate(l, max(12, w-10), "…"))
	}
	return append(out, "")
}

// codeAround is the PR head's code at f's line, two lines either side.
func (m *Model) codeAround(f agent.Finding) []string {
	if m.wt.Path == "" || f.Line <= 0 {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(m.wt.Path, filepath.FromSlash(f.File)))
	if err != nil {
		return nil
	}
	src := strings.Split(string(b), "\n")
	var out []string
	for n := max(1, f.Line-2); n <= min(len(src), f.Line+2); n++ {
		l := strings.ReplaceAll(src[n-1], "\t", "    ")
		if n == f.Line {
			out = append(out, accent.Render(fmt.Sprintf("%4d ▌ ", n))+l)
		} else {
			out = append(out, dim.Render(fmt.Sprintf("%4d │ %s", n, l)))
		}
	}
	return out
}

func pageKeys(read bool, s app.AgentSession) string {
	k := func(key, label string) string { return bold.Render(key) + " " + dim.Render(label) + "   " }
	if !read {
		return " " + k("a", "attach (← then esc comes back)") + k("esc", "back")
	}
	return " " + k("c", "comment") + k("f", "fix") + k("s", "skip") + k("e", "edit text") + k("d", "the fix") +
		k("enter", "in the diff") + k("a", "attach") + k("esc", "back")
}

// nextStep says what to do next on the page, with its key.
func (m *Model) nextStep(s app.AgentSession, rv app.SessionReview, decided, ready int) string {
	waiting := 0
	for i := range rv.Findings {
		if rv.Decisions[i] == "fix" && !rv.Asked[i] && !rv.Sent[i] {
			waiting++
		}
	}
	next := func(key, text string) string {
		return accent.Render("NEXT ") + bold.Render(key) + " " + text
	}
	switch {
	case decided < len(rv.Findings):
		return accent.Render("NEXT ") + dim.Render("decide each Finding: c comment on it, f have it fixed, s skip it")
	case waiting > 0:
		return next("F", fmt.Sprintf("asks the session to fix %d %s, one commit each", waiting, plural(waiting, "Finding")))
	case ready > 0:
		return next("S", fmt.Sprintf("sends %d: comments to your pending review, fixes to the Deliver pane (push as a Commit, or Suggestions)", ready))
	case sessionState(s.Session) == "running":
		return dim.Render("The session is fixing. The page updates as fixes arrive.")
	}
	return accent.Render("DONE ") + dim.Render("P reads your pending review · D delivers fixes")
}

// cachedReviews loads the SessionReviews saved for the open PR, once.
func (m *Model) cachedReviews() {
	if m.ag.cachedOf == m.pr.Number || m.repo == nil {
		return
	}
	m.ag.cachedOf = m.pr.Number
	if m.ag.reviews == nil {
		m.ag.reviews = map[string]app.SessionReview{}
	}
	for _, rv := range app.CachedReviews(m.repo, m.pr.Number) {
		if _, ok := m.ag.reviews[rv.ID]; !ok {
			m.ag.reviews[rv.ID] = rv
		}
	}
}
