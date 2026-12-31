package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/repo"
)

// editStep is where an Edit is in its life: queued → running → ready, then
// accepted, discarded or conflict; failed from any of the first three. An
// accepted Edit is delivered, or discarded.
type editStep int

const (
	queued   editStep = iota // its worktree is being made
	editing                  // claude is running in it
	ready                    // its diff waits for the Reviewer
	accepted                 // applied to the PR worktree
	discarded
	conflict // its diff no longer applies to the PR worktree
	editFailed
	delivered // sent as a Suggestion or pushed in a Commit
)

var stepNames = [...]string{"queued", "running", "ready", "accepted", "discarded", "conflict", "failed", "delivered"}

// edit is one Edit. Only queued, running and ready Edits own a worktree
// (dir); every other step has released it.
type edit struct {
	n       int // "Edit n"
	instr   string
	sc      agent.Scope
	step    editStep
	dir     string
	diff    string
	summary string
	origin  *app.Origin // the Finding it fixes, or nil
	err     error
	cancel  context.CancelFunc
	// Once accepted: how it is to be delivered, and the Suggestion it would
	// be, or why it cannot be one (see delivery.go).
	via   via
	sug   analysis.Suggestion
	noSug string
	head  string // the PR head whose lines sug replaces
}

func (e *edit) live() bool { return e.step != accepted && e.step != discarded && e.step != delivered }

// editState is the Edit queue, the instruction prompt and the Edit whose
// diff is in the code pane.
type editState struct {
	list   []*edit
	in     input
	sc     agent.Scope // what the instruction being typed is about
	from   *edit       // the Edit a retry replaces
	origin *app.Origin // the Finding it fixes, or nil
	show   *edit
	top    int // first diff row on show
	dl     deliverState
}

type editAddedMsg struct {
	e   *edit
	dir string
	scr repo.Scratch
	err error
}

type editDoneMsg struct {
	e    *edit
	res  agent.EditResult
	diff string
	err  error
}

type editAppliedMsg struct {
	head  string
	e     *edit
	err   error
	sug   analysis.Suggestion
	noSug string
}

type scratchRemovedMsg struct{ err error }

func editKeys() []keyDef {
	return []keyDef{
		{"e", "edit", "Edit: instruct the agent to change the line, range (v), Change or Code Area", (*Model).startEdit},
		{"E", "next edit", "show the next Edit's diff in the code pane", (*Model).nextEdit},
		{"a", "accept edit", "accept the Edit on show: apply it to the PR worktree", (*Model).acceptEdit},
		{"X", "discard edit", "discard the Edit on show", (*Model).discardEdit},
		{"t", "retry edit", "retry the Edit on show with a refined instruction", (*Model).retryEdit},
		{"D", "deliver edits", "deliver the accepted Edits: each as a Suggestion or in one pushed Commit", (*Model).openDeliver},
		{"f", "finding to edit", "turn the selected Finding into an Edit; an Agent Session's Finding is marked for its session to fix", (*Model).findingEdit},
		{"C", "finding to comment", "turn the selected Finding into a Draft Comment on its line", (*Model).findingComment},
	}
}

// editOff is why Edits cannot run, or "".
func (m *Model) editOff() string {
	if m.IsCommit() {
		return "Edits are off in a read-only commit view"
	}
	if s := m.insightOff(); s != "" {
		return strings.Replace(s, "Insights", "Edits", 1)
	}
	p := agent.Provider(m.modelSpec())
	if !p.Repo {
		return fmt.Sprintf("Edits require --provider claude or codex (current: %s)", p.Name)
	}
	if !m.hasCLI(p.Name) {
		return "LLM Edits off: " + p.Name + " is not installed"
	}
	if m.wt.Path == "" {
		return "the PR worktree is not ready yet"
	}
	return ""
}

func (m *Model) startEdit() tea.Cmd {
	if s := m.editOff(); s != "" {
		m.note = s
		return nil
	}
	m.ed.sc, m.ed.from, m.ed.origin, m.ed.in = m.editScope(), nil, nil, input{on: true}
	if m.rv.phase == selecting {
		m.rv.phase = reading
	}
	return nil
}

// editScope is what e is about: the cursor line or v range in the code
// pane, else the Change, else the Theme.
func (m *Model) editScope() agent.Scope {
	if m.nav.focus == onTheme {
		return m.areaScope()
	}
	c := m.change()
	s := agent.Scope{Kind: agent.ChangeScope, Label: "Change: " + c.Symbol, Changes: []*analysis.Change{c}}
	lo, hi := -1, -1
	if m.nav.focus == inCode {
		lo = m.cursorAt().line
		hi = lo
		if m.rv.phase == selecting {
			lo, hi = m.selection()
		}
	}
	if lo < 0 {
		return s
	}
	// Head line numbers, as the prompt's diff shows them.
	var news []int
	for _, l := range c.Lines[lo : hi+1] {
		if l.New > 0 {
			news = append(news, l.New)
		}
	}
	var where string
	switch {
	case len(news) == 0:
		where = fmt.Sprintf("the removed line %q", strings.TrimSpace(c.Lines[lo].Text))
	case news[0] == news[len(news)-1]:
		where = fmt.Sprintf("line %d", news[0])
	default:
		where = fmt.Sprintf("lines %d-%d", news[0], news[len(news)-1])
	}
	s.Label = fmt.Sprintf("%s of %s in %s", where, visible(c.File), c.Symbol)
	return s
}

// queueEdit adds an Edit, for the Finding at origin if any, and starts making
// its worktree.
func (m *Model) queueEdit(instr string, sc agent.Scope, origin *app.Origin) tea.Cmd {
	e := &edit{n: len(m.ed.list) + 1, instr: instr, sc: sc, origin: origin}
	m.ed.list, m.ed.show = append(m.ed.list, e), nil
	dir, err := m.repo.ScratchDir(m.pr.Number)
	if dir == "" || err != nil {
		return m.fail(e, err)
	}
	e.dir = dir
	var diffs []string // of the accepted Edits
	for _, x := range m.ed.list {
		if x.step == accepted {
			diffs = append(diffs, x.diff)
		}
	}
	r, wt := m.repo, m.wt
	wt.Head = cmp.Or(m.ed.dl.pushed, wt.Head) // the PR worktree's HEAD
	return func() tea.Msg {
		scr, err := r.AddScratch(dir, wt, diffs)
		return editAddedMsg{e, dir, scr, err}
	}
}

// editUpdate is Update's hook: Edit progress, the instruction prompt, and
// scrolling or closing the Edit on show.
func (m *Model) editUpdate(msg tea.Msg) (tea.Cmd, bool) {
	if cmd, ok := m.deliveryUpdate(msg); ok {
		return cmd, true
	}
	switch msg := msg.(type) {
	case scratchRemovedMsg:
		if msg.err != nil {
			m.note = "removing an Edit worktree: " + msg.err.Error()
		}
		return nil, true
	case editAppliedMsg:
		e := msg.e
		delete(m.ag.busy, fmt.Sprintf("edit-%d", e.n))
		if msg.head != m.wt.Head || !slices.Contains(m.ed.list, e) {
			return m.release(e), true
		}
		m.disarm()
		switch {
		case errors.Is(msg.err, repo.ErrConflict):
			e.step = conflict
			m.note = fmt.Sprintf("Edit %d conflicts with what the PR worktree holds now: t re-runs it", e.n)
		case msg.err != nil:
			m.note = msg.err.Error()
			return nil, true
		default:
			e.step, m.ed.show = accepted, nil
			clear(m.fileLines)
			e.sug, e.noSug, e.head = msg.sug, msg.noSug, msg.head
			e.via = byCommit
			if e.noSug == "" {
				e.via = bySuggestion
			}
			m.note = fmt.Sprintf("Edit %d accepted into the PR worktree · D delivers it", e.n)
		}
		return m.release(e), true
	case editAddedMsg:
		e := msg.e
		if e.step != queued { // discarded meanwhile
			return m.removeScratchCmd(msg.dir), true
		}
		if msg.err != nil {
			return m.fail(e, msg.err), true
		}
		ctx, cancel := context.WithCancel(context.Background())
		e.step, e.cancel = editing, cancel
		job := agent.EditJob(app.EditInstructions(), e.instr, e.sc, agent.Context{
			Repo: m.repo.Owner + "/" + m.repo.Name, Title: m.pr.Title, Body: m.pr.Body,
			Dir: msg.scr.Path, Model: m.modelSpec(), Effort: m.llm.opts.Effort,
		})
		r, scr := m.repo, msg.scr
		return func() tea.Msg {
			var res agent.EditResult
			err := agent.Run(ctx, job, &res)
			diff := ""
			if err == nil {
				diff, err = r.ScratchDiff(scr)
			}
			return editDoneMsg{e, res, diff, err}
		}, true
	case editDoneMsg:
		e := msg.e
		if e.cancel != nil {
			e.cancel()
			e.cancel = nil
		}
		switch {
		case e.step != editing: // discarded meanwhile, worktree and all
		case msg.err != nil:
			return m.fail(e, msg.err), true
		case strings.TrimSpace(msg.diff) == "":
			return m.fail(e, errors.New("the agent changed nothing")), true
		default:
			e.step, e.diff, e.summary = ready, msg.diff, msg.res.Summary
			m.note = fmt.Sprintf("Edit %d ready · E to review", e.n)
		}
		return nil, true
	case tea.PasteMsg:
		if m.ed.in.on {
			m.ed.in.insert(msg.Content)
			return nil, true
		}
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			return nil, false
		}
		if m.ed.in.on {
			submit, cancel := m.ed.in.key(msg)
			switch {
			case cancel:
				m.ed.in = input{}
			case submit:
				var rel tea.Cmd
				if f := m.ed.from; f != nil && f.live() {
					f.step = discarded
					rel = m.release(f)
				}
				instr := strings.TrimSpace(m.ed.in.text)
				m.ed.in = input{}
				return tea.Batch(rel, m.queueEdit(instr, m.ed.sc, m.ed.origin)), true
			}
			return nil, true
		}
		if m.ed.show == nil || m.rv.phase != reading || m.th.reply.on || m.ins.ask.on {
			return nil, false // another prompt owns the keys
		}
		k := msg.String()
		if k == "ctrl+c" {
			return nil, false
		}
		page := max(1, (m.h-6)/2)
		switch k {
		case "j", "down":
			m.ed.top++
		case "k", "up":
			m.ed.top = max(0, m.ed.top-1)
		case "pgdown", "ctrl+d":
			m.ed.top += page
		case "pgup", "ctrl+u":
			m.ed.top = max(0, m.ed.top-page)
		case "esc", "q":
			m.ed.show = nil
		case "a":
			return m.acceptEdit(), true
		case "X":
			return m.discardEdit(), true
		case "t":
			return m.retryEdit(), true
		case "E":
			return m.nextEdit(), true
		case "D":
			return m.openDeliver(), true
		case "?", ":", "A":
			return keyByName(k).do(m), true
		}
		return nil, true
	}
	return nil, false
}

func (m *Model) fail(e *edit, err error) tea.Cmd {
	if errors.Is(err, agent.ErrNoClaude) {
		err = errors.New("claude is not installed")
	}
	e.step, e.err = editFailed, err
	rel := m.release(e)
	m.note = fmt.Sprintf("Edit %d failed: %v", e.n, err)
	return rel
}

func (m *Model) removeScratchCmd(dir string) tea.Cmd {
	if dir == "" {
		return nil
	}
	r := m.repo
	return func() tea.Msg {
		return scratchRemovedMsg{err: r.RemoveScratch(dir)}
	}
}

func (m *Model) release(e *edit) tea.Cmd {
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
	dir := e.dir
	e.dir = ""
	return m.removeScratchCmd(dir)
}

func (m *Model) releaseSync(e *edit) {
	if e.cancel != nil {
		e.cancel()
		e.cancel = nil
	}
	if err := m.repo.RemoveScratch(e.dir); err != nil {
		m.note = "removing an Edit worktree: " + err.Error()
	}
	e.dir = ""
}

// stopEdits releases every Edit; Close calls it when r3 exits or opens
// another PR.
func (m *Model) stopEdits() {
	for _, e := range m.ed.list {
		if e.dir != "" {
			e.step = discarded
			m.releaseSync(e)
		}
	}
	if m.ed.dl.cancel != nil {
		m.ed.dl.cancel()
	}
	m.ed = editState{}
}

// nextEdit shows the next live Edit after the one on show.
func (m *Model) nextEdit() tea.Cmd {
	at := -1
	for i, e := range m.ed.list {
		if e == m.ed.show {
			at = i
		}
	}
	for i := 1; i <= len(m.ed.list); i++ {
		if e := m.ed.list[(at+i)%len(m.ed.list)]; e.live() {
			m.ed.show, m.ed.top = e, 0
			return nil
		}
	}
	m.note = "No Edits: e on a line, a Change or a Code Area makes one"
	return nil
}

// onShow is the Edit on show if it is in one of steps.
func (m *Model) onShow(steps ...editStep) *edit {
	e := m.ed.show
	for _, s := range steps {
		if e != nil && e.step == s {
			return e
		}
	}
	m.note = "No such Edit on show: E shows the next one"
	return nil
}

func (m *Model) acceptEdit() tea.Cmd {
	e := m.onShow(ready)
	if e == nil {
		return nil
	}
	key := fmt.Sprintf("edit-%d", e.n)
	if m.ag.busy[key] != "" {
		return nil
	}
	m.setBusy(key, "applying")
	r, wt, ediff := m.repo, m.wt, e.diff
	return tea.Batch(m.ensureSpinner(), func() tea.Msg {
		err := r.Apply(wt, ediff)
		if err != nil {
			return editAppliedMsg{head: wt.Head, e: e, err: err}
		}
		var sug analysis.Suggestion
		var noSug string
		if diff, derr := r.Diff(wt); derr != nil {
			noSug = derr.Error()
		} else {
			sug, noSug = analysis.SuggestionFor(diff, ediff)
		}
		return editAppliedMsg{head: wt.Head, e: e, sug: sug, noSug: noSug}
	})
}

func (m *Model) discardEdit() tea.Cmd {
	e := m.onShow(queued, editing, ready, conflict, editFailed)
	if e == nil {
		return nil
	}
	if !m.twice("X", fmt.Sprintf("discards Edit %d", e.n)) {
		return nil
	}
	e.step, m.ed.show = discarded, nil
	return m.release(e)
}

func (m *Model) retryEdit() tea.Cmd {
	if e := m.onShow(queued, editing, ready, conflict, editFailed); e != nil {
		m.ed.sc, m.ed.from, m.ed.origin, m.ed.in = e.sc, e, e.origin, input{on: true, text: e.instr}
	}
	return nil
}

// selectedFinding is the Finding selected in the open drawer, for a key that
// acts on it.
func (m *Model) selectedFinding() (agent.Scope, agent.Finding, bool) {
	if m.review != nil && len(m.review.Themes) > 0 && m.ins.open {
		sc := m.scope()
		m.prepareScope(sc)
		if _, fs := m.shown(sc); len(fs) > 0 {
			f := fs[clamp(m.ins.sel, 0, len(fs)-1)]
			m.look(f)
			return sc, f, true
		}
	}
	m.note = "No Finding selected: space opens the Insight drawer"
	return agent.Scope{}, agent.Finding{}, false
}

func (m *Model) findingEdit() tea.Cmd {
	sc, f, ok := m.selectedFinding()
	if !ok {
		return nil
	}
	if cmd, ok := m.markSessionFinding(f, "fix", "have it fixed"); ok {
		return cmd
	}
	if s := m.editOff(); s != "" {
		m.note = s
		return nil
	}
	es := agent.Scope{Kind: agent.ChangeScope, Label: fmt.Sprintf("Finding at %s:%d", visible(f.File), f.Line)}
	for _, c := range sc.Changes {
		if c.File == f.File {
			es.Changes = append(es.Changes, c)
		}
	}
	o := m.originOf(f)
	m.ed.sc, m.ed.from, m.ed.origin, m.ed.in = es, nil, &o, input{on: true, text: o.Text}
	return nil
}

// markSessionFinding records decision d on f when an Agent Session found it,
// so the session page sends it once, and reports whether it did.
func (m *Model) markSessionFinding(f agent.Finding, d, then string) (tea.Cmd, bool) {
	id, ok := app.SessionOfFinding(f)
	if !ok {
		return nil, false
	}
	var saveCmd tea.Cmd
	for i, g := range m.ag.reviews[id].Findings {
		if g.File == f.File && g.Line == f.Line && g.Text == f.Text {
			if m.ag.reviews[id].Sent[i] {
				m.note = "Already sent: change it in P or the Deliver pane"
				return nil, true
			}
			saveCmd = m.edit(id, func(rv *app.SessionReview) { rv.Decisions[i] = d })
		}
	}
	m.note = "Marked " + d + " · A then enter on session " + id + " to " + then
	return saveCmd, true
}

// findingComment opens a Draft Comment on the Finding's line, its text
// prefilled. GitHub only takes comments on lines of the diff.
func (m *Model) findingComment() tea.Cmd {
	sc, f, ok := m.selectedFinding()
	if !ok {
		return nil
	}
	if cmd, handled := m.markSessionFinding(f, "comment", "send it"); handled {
		return cmd
	}
	m.jumpFinding(sc, f)
	at := -1
	if m.nav.focus == inCode {
		at = m.cursorAt().line
	}
	if at < 0 || f.Line <= 0 || m.change().File != f.File || m.change().Lines[at].New != f.Line {
		m.note = fmt.Sprintf("%s:%d is outside this diff selection and cannot take a comment", f.File, f.Line)
		return nil
	}
	t, _ := m.targetFor(at, at)
	o := m.originOf(f)
	t.Origin = &o
	m.rv.target, m.rv.edit, m.rv.in, m.rv.phase, m.rv.err = t, -1, input{on: true, text: o.Text, multi: true}, composing, nil
	return nil
}

// editTag is the header's Edit queue indicator.
func (m *Model) editTag() string {
	if len(m.ed.list) == 0 {
		return ""
	}
	var runningN, readyN, conflictN, deliverN int
	for _, e := range m.ed.list {
		switch e.step {
		case queued, editing:
			runningN++
		case ready:
			readyN++
		case conflict:
			conflictN++
		case accepted:
			deliverN++
		}
	}
	if runningN == 0 && readyN == 0 && conflictN == 0 && deliverN == 0 {
		return ""
	}
	var parts []string
	if runningN > 0 {
		parts = append(parts, fmt.Sprintf("%d %s running", runningN, plural(runningN, "Edit")))
	}
	if readyN > 0 {
		parts = append(parts, fmt.Sprintf("%d %s ready", readyN, plural(readyN, "Edit")))
	}
	if conflictN > 0 {
		parts = append(parts, fmt.Sprintf("%d %s in conflict", conflictN, plural(conflictN, "Edit")))
	}
	tag := ""
	if len(parts) > 0 {
		tag = " · " + strings.Join(parts, ", ") + " (E)"
	}
	if deliverN > 0 {
		tag += fmt.Sprintf(" · %d %s to deliver (D)", deliverN, plural(deliverN, "Edit"))
	}
	return warn.Render(tag)
}

func plural(n int, s string) string {
	if n == 1 {
		return s
	}
	return s + "s"
}

// editStatus is the status line while an instruction or commit message is being typed.
func (m *Model) editStatus() string {
	if m.ed.dl.msg.on {
		return keycap("enter", "Commit & Push") + keycap("esc", "Cancel")
	}
	if !m.ed.in.on {
		return ""
	}
	prefix := " Edit " + m.ed.sc.Label + " "
	suffix := dim.Render(" · enter run · esc cancel")
	inW := max(12, m.w-ansi.StringWidth(prefix)-ansi.StringWidth(suffix))
	return ansi.Truncate(prefix+m.ed.in.viewWidth(inW)+suffix, m.w, "…")
}

// editPane is the code pane while an Edit is on show, else nil.
func (m *Model) editPane(ih int) ([]string, scrollInfo) {
	e := m.ed.show
	if e == nil && m.ed.dl.open {
		return m.deliverPane(ih)
	}
	if e == nil {
		return nil, scrollInfo{}
	}
	iw := max(20, m.rightW()-4)
	lines := strings.Split(ansi.Wrap(bold.Render(fmt.Sprintf("Edit %d", e.n))+dim.Render(" · "+stepNames[e.step]+" · ")+visible(e.instr), iw, ""), "\n")
	lines = append(lines, dim.Render(e.sc.Label))
	switch e.step {
	case queued, editing:
		lines = append(lines, dim.Render(m.spinFrame()+" running… · X X cancel · esc back"))
	case ready:
		if e.summary != "" {
			lines = append(lines, strings.Split(ansi.Wrap(visible(e.summary), iw, ""), "\n")...)
		}
		lines = append(lines, dim.Render("a accept · X X discard · t retry · E next · j/k scroll · esc back"))
	case conflict:
		lines = append(lines, warn.Render("conflict: it no longer applies to the PR worktree")+dim.Render(" · t re-run · X X discard · esc back"))
	case editFailed:
		lines = append(lines, strings.Split(ansi.Wrap(warn.Render("failed: "+visible(e.err.Error()))+dim.Render(" · t retry · X X discard · esc back"), iw, ""), "\n")...)
	}
	lines = append(lines, "")
	for _, l := range strings.Split(strings.TrimRight(e.diff, "\n"), "\n") {
		l = visible(l)
		var styled string
		switch {
		case strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"), strings.HasPrefix(l, "diff "), strings.HasPrefix(l, "index "):
			styled = dim.Render(l)
		case strings.HasPrefix(l, "+"):
			styled = tintLine(addSty.Render(l), currentPalette.addBG, iw)
		case strings.HasPrefix(l, "-"):
			styled = tintLine(delSty.Render(l), currentPalette.delBG, iw)
		case strings.HasPrefix(l, "@@"):
			styled = accent.Render(l)
		default:
			styled = l
		}
		lines = append(lines, wrapCodeLine(styled, iw)...)
	}
	ih = max(1, ih)
	m.ed.top = clamp(m.ed.top, 0, max(0, len(lines)-ih))
	end := min(len(lines), m.ed.top+ih)
	return lines[m.ed.top:end], scrollInfo{top: m.ed.top, visible: ih, total: len(lines)}
}
