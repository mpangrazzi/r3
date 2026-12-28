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

// via is how an accepted Edit leaves r3.
type via int

const (
	byCommit via = iota
	bySuggestion
)

var viaNames = [...]string{"Commit", "Suggestion"}

// deliverState is the Deliver pane (D): the accepted Edits, how each goes
// out, and the one Commit being made of those going as a Commit.
type deliverState struct {
	open   bool
	at     int // cursor among the accepted Edits
	top    int
	manual bool
	commit []*edit // the Edits the Commit in progress carries
	msg    input   // its message, while the Reviewer edits it
	busy   string  // what the Commit is waiting on, or ""
	cancel context.CancelFunc
	moved  []string // what is new on the PR's branch after a refused push
	noMsg  error    // why no model wrote the commit message
	pushed string   // the Commit r3 pushed last, now the PR worktree's HEAD
}

type messageMsg struct {
	text string
	err  error // why no model wrote it
}

type pushedMsg struct {
	pr   int
	head string
	sha  string
	err  error
}

type leftoversMsg struct {
	head  string
	diff  string
	sug   analysis.Suggestion
	noSug string
}

type editRevertedMsg struct {
	head string
	e    *edit
	err  error
}

type deliveredSugsMsg struct {
	pr     int
	head   string
	done   []*edit
	failed *edit
	err    error
	commit []*edit
}

func (m *Model) leftovers(wt repo.Worktree) tea.Cmd {
	r := m.repo
	return func() tea.Msg {
		p, err := r.Pending(wt)
		if err != nil || strings.TrimSpace(p) == "" {
			return nil
		}
		var sug analysis.Suggestion
		var noSug string
		if diff, derr := r.Diff(wt); derr != nil {
			noSug = derr.Error()
		} else {
			sug, noSug = analysis.SuggestionFor(diff, p)
		}
		return leftoversMsg{head: wt.Head, diff: p, sug: sug, noSug: noSug}
	}
}

// adoptLeftovers turns accepted Edits an earlier session left in the PR
// worktree into one accepted Edit, so they are delivered or discarded like
// any other, and new Edits start from them.
func (m *Model) adoptLeftovers(msg leftoversMsg) {
	e := &edit{n: len(m.ed.list) + 1, instr: "accepted in an earlier session", step: accepted, diff: msg.diff,
		sc: agent.Scope{Label: "left in the PR worktree"}, sug: msg.sug, noSug: msg.noSug}
	e.via = byCommit
	if e.noSug == "" {
		e.via = bySuggestion
	}
	m.ed.list = append(m.ed.list, e)
	m.disarm()
	m.note = fmt.Sprintf("Edit %d, accepted in an earlier session, is still in the PR worktree: D delivers or discards it", e.n)
}

// toDeliver lists the accepted Edits.
func (m *Model) toDeliver() []*edit {
	var es []*edit
	for _, e := range m.ed.list {
		if e.step == accepted {
			es = append(es, e)
		}
	}
	return es
}

func (m *Model) openDeliver() tea.Cmd {
	if m.IsCommit() {
		m.note = "read-only commit view: cannot deliver Edits to a commit"
		return nil
	}
	m.ed.show, m.ed.dl.open, m.ed.dl.at, m.ed.dl.top, m.ed.dl.manual, m.ed.dl.moved = nil, true, 0, 0, false, nil
	return nil
}

// deliveryUpdate is editUpdate's hook for the Deliver pane and its jobs.
func (m *Model) deliveryUpdate(msg tea.Msg) (tea.Cmd, bool) {
	d := &m.ed.dl
	switch msg := msg.(type) {
	case leftoversMsg:
		if msg.head != m.wt.Head {
			return nil, true
		}
		m.adoptLeftovers(msg)
		return nil, true
	case editRevertedMsg:
		delete(m.ag.busy, fmt.Sprintf("edit-%d", msg.e.n))
		if msg.head != m.wt.Head || !slices.Contains(m.ed.list, msg.e) {
			return nil, true
		}
		m.disarm()
		if msg.err != nil {
			m.note = fmt.Sprintf("Edit %d cannot come out of the PR worktree, a later Edit builds on it: %v", msg.e.n, msg.err)
			return nil, true
		}
		if msg.e.origin != nil {
			m.setOutcome(*msg.e.origin, app.Skipped)
		}
		msg.e.step, m.note = discarded, fmt.Sprintf("Edit %d discarded", msg.e.n)
		clear(m.fileLines)
		return nil, true
	case deliveredSugsMsg:
		delete(m.ag.busy, "deliver-sugs")
		if m.screen != reviewScreen || m.pr.Number != msg.pr || m.wt.Head != msg.head {
			return nil, true
		}
		m.disarm()
		var saveCmd tea.Cmd
		if len(msg.done) > 0 {
			m.syncDraft()
			for _, e := range msg.done {
				c := app.DraftComment{
					Path: e.sug.Path, Side: "RIGHT", Start: e.sug.Start, Line: e.sug.Line,
					Body: cmp.Or(e.summary, e.instr), Suggestion: &e.sug.Text, Origin: e.origin,
				}
				if e.origin == nil {
					c.Origin = app.EditOrigin(c)
				} else {
					m.setOutcome(*e.origin, app.Skipped) // until a Review carries the Suggestion
				}
				m.rv.draft.Comments = append(m.rv.draft.Comments, c)
				e.step = delivered
			}
			clear(m.fileLines)
			saveCmd = m.saveDraft()
			m.note = fmt.Sprintf("%d %s added to the pending review (P)", len(msg.done), plural(len(msg.done), "Suggestion"))
		}
		if msg.err != nil {
			m.note = fmt.Sprintf("Edit %d cannot become a Suggestion, a later Edit builds on it: %v", msg.failed.n, msg.err)
			return saveCmd, true
		}
		return tea.Batch(saveCmd, m.draftCommitMsg(msg.commit)), true
	case messageMsg:
		if d.busy != "" {
			d.busy, d.msg, d.noMsg = "", input{on: true, text: msg.text}, msg.err
		}
		return nil, true
	case pushedMsg:
		if m.screen != reviewScreen || m.pr.Number != msg.pr {
			return nil, true
		}
		if m.wt.Head != msg.head {
			if msg.err != nil || msg.sha == "" || msg.sha != m.wt.Head {
				d.busy, d.commit = "", nil
				return nil, true
			}
		}
		m.disarm()
		var mv *repo.MovedError
		switch {
		case errors.As(msg.err, &mv):
			d.moved, m.note = mv.Commits, "Nothing was pushed: the PR's branch moved"
		case msg.err != nil:
			m.note = "Push failed: " + msg.err.Error()
		default:
			for _, e := range d.commit {
				e.step = delivered
			}
			d.pushed = msg.sha
			m.note = fmt.Sprintf("Pushed %s to %s %s", msg.sha[:min(7, len(msg.sha))], m.pr.HeadRepo, m.pr.HeadRef)
		}
		d.busy, d.commit = "", nil
		return nil, true
	case tea.PasteMsg:
		if d.msg.on {
			d.msg.insert(msg.Content)
			return nil, true
		}
	case tea.KeyPressMsg:
		if d.open && !m.ed.in.on && m.ed.show == nil && m.rv.phase == reading && !m.th.reply.on && !m.ins.ask.on {
			return m.deliverKey(msg)
		}
	}
	return nil, false
}

func (m *Model) deliverKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	d := &m.ed.dl
	if d.msg.on {
		if msg.String() == "ctrl+c" {
			return nil, false
		}
		switch submit, cancel := d.msg.key(msg); {
		case cancel:
			d.msg, d.commit, m.note = input{}, nil, "No Commit made: its Edits stay accepted"
		case submit:
			return m.push(), true
		}
		return nil, true
	}
	if d.busy != "" { // esc gives up on the message draft; a push runs to its end
		if msg.String() == "ctrl+c" {
			return nil, false
		}
		if msg.String() == "esc" && d.cancel != nil && len(d.commit) > 0 && strings.HasPrefix(d.busy, "Drafting") {
			d.cancel()
			d.busy, d.commit, m.note = "", nil, "No Commit made: its Edits stay accepted"
		}
		return nil, true
	}
	es := m.toDeliver()
	d.at = clamp(d.at, 0, max(0, len(es)-1))
	k := msg.String()
	page := max(1, (m.h-6)/2)
	switch k {
	case "ctrl+c":
		return nil, false
	case "j", "down":
		d.at = clamp(d.at+1, 0, max(0, len(es)-1))
		d.manual = false
	case "k", "up":
		d.at = max(0, d.at-1)
		d.manual = false
	case "pgdown", "ctrl+d":
		d.top += page
		d.manual = true
	case "pgup", "ctrl+u":
		d.top = max(0, d.top-page)
		d.manual = true
	case "tab":
		if len(es) > 0 {
			m.switchVia(es[d.at])
		}
	case "X":
		if len(es) > 0 {
			return m.takeOut(es[d.at]), true
		}
	case "enter":
		return m.deliver(es), true
	case "esc", "q":
		d.open, d.moved = false, nil
	case "P":
		m.openReview()
		return nil, true
	case "e":
		return m.startEdit(), true
	case "?", ":", "A":
		return keyByName(k).do(m), true
	}
	return nil, true
}

func (m *Model) switchVia(e *edit) {
	switch {
	case e.via == byCommit && e.noSug != "":
		m.note = fmt.Sprintf("Edit %d can only be a Commit: %s", e.n, e.noSug)
	case e.via == bySuggestion && m.pr.CannotPush() != "":
		m.note = fmt.Sprintf("Edit %d can only be a Suggestion: %s", e.n, m.pr.CannotPush())
	default:
		e.via = 1 - e.via
	}
}

func (m *Model) takeOut(e *edit) tea.Cmd {
	if !m.twice("X", fmt.Sprintf("discards Edit %d from the PR worktree", e.n)) {
		return nil
	}
	key := fmt.Sprintf("edit-%d", e.n)
	if m.ag.busy[key] != "" {
		return nil
	}
	m.setBusy(key, "discarding")
	r, wt, diff := m.repo, m.wt, e.diff
	return tea.Batch(m.ensureSpinner(), func() tea.Msg {
		return editRevertedMsg{head: wt.Head, e: e, err: r.Revert(wt, diff)}
	})
}

func (m *Model) deliver(es []*edit) tea.Cmd {
	var commit, sugs []*edit
	for _, e := range es {
		if e.via == byCommit {
			if s := m.pr.CannotPush(); s != "" {
				m.note = fmt.Sprintf("Edit %d cannot be a Suggestion (%s) nor a Commit (%s): X discards it", e.n, e.noSug, s)
				return nil
			}
			commit = append(commit, e)
		} else {
			sugs = append(sugs, e)
		}
	}
	if len(es) == 0 {
		m.note = "No accepted Edits to deliver"
		return nil
	}
	if len(sugs) == 0 {
		return m.draftCommitMsg(commit)
	}
	if m.ag.busy["deliver-sugs"] != "" {
		return nil
	}
	m.setBusy("deliver-sugs", "converting")
	r, wt, prNum := m.repo, m.wt, m.pr.Number
	return tea.Batch(m.ensureSpinner(), func() tea.Msg {
		var done []*edit
		for _, e := range sugs {
			if err := r.Revert(wt, e.diff); err != nil {
				return deliveredSugsMsg{pr: prNum, head: wt.Head, done: done, failed: e, err: err, commit: commit}
			}
			done = append(done, e)
		}
		return deliveredSugsMsg{pr: prNum, head: wt.Head, done: done, commit: commit}
	})
}

func (m *Model) draftCommitMsg(commit []*edit) tea.Cmd {
	if len(commit) == 0 {
		return nil
	}
	d := &m.ed.dl
	d.commit, d.busy, d.moved = commit, "Drafting the commit message…", nil
	var diffs, instrs []string
	for _, e := range commit {
		diffs, instrs = append(diffs, e.diff), append(instrs, e.instr)
	}
	fallback := agent.MessageResult{Message: "Apply review Edits: " + strings.Join(instrs, "; ")}.Line()
	if m.llm.opts.NoLLM {
		return func() tea.Msg { return messageMsg{text: fallback} }
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	job := agent.MessageJob(app.MessagePrompt(), strings.Join(diffs, ""), agent.Context{
		Repo: m.repo.Owner + "/" + m.repo.Name, Title: m.pr.Title, Dir: m.wt.Path,
		Model: m.modelSpec(), Effort: m.llm.opts.Effort,
	})
	return func() tea.Msg {
		var res agent.MessageResult
		err := agent.Run(ctx, job, &res)
		return messageMsg{cmp.Or(res.Line(), fallback), err}
	}
}

// push makes the Commit and pushes it.
func (m *Model) push() tea.Cmd {
	d := &m.ed.dl
	msg := strings.TrimSpace(d.msg.text)
	d.msg, d.busy = input{}, fmt.Sprintf("Pushing to %s %s…", m.pr.HeadRepo, m.pr.HeadRef)
	r, wt, pr := m.repo, m.wt, m.pr
	return func() tea.Msg {
		sha, err := r.Push(wt, pr.Number, pr.HeadRepo, pr.HeadRef, msg)
		return pushedMsg{pr: pr.Number, head: wt.Head, sha: sha, err: err}
	}
}

// deliverPane is the code pane while the Deliver pane is open.
func (m *Model) deliverPane(ih int) ([]string, scrollInfo) {
	d := &m.ed.dl
	es := m.toDeliver()
	iw := max(20, m.rightW()-4)
	out := []string{bold.Render(fmt.Sprintf("Deliver %d accepted %s", len(es), plural(len(es), "Edit")))}
	noPush := m.pr.CannotPush()
	if noPush != "" {
		out = append(out, strings.Split(ansi.Wrap(warn.Render("You cannot push: "+noPush), iw, ""), "\n")...)
	}
	out = append(out, "")
	curStart, curEnd := 0, 0
	for i, e := range es {
		if i == d.at {
			curStart = len(out)
		}
		row := fmt.Sprintf("Edit %d · %s · %s", e.n, viaNames[e.via], e.instr)
		for wi, wl := range strings.Split(ansi.Wrap(row, max(16, iw-2), ""), "\n") {
			if wi == 0 {
				out = append(out, cursor(i == d.at, wl))
			} else {
				out = append(out, "  "+wl)
			}
		}
		var why string
		switch {
		case e.noSug != "" && noPush != "":
			why = warn.Render("cannot be delivered: no Suggestion, " + e.noSug + " · X X discard")
		case e.noSug != "":
			why = "no Suggestion: " + e.noSug
		case noPush != "":
			why = "no Commit: you cannot push"
		default:
			why = "tab switches to " + viaNames[1-e.via]
		}
		for wl := range strings.SplitSeq(ansi.Wrap(why, max(16, iw-6), ""), "\n") {
			out = append(out, "      "+dim.Render(wl))
		}
		if i == d.at {
			curEnd = len(out) - 1
		}
	}
	out = append(out, "")
	switch {
	case d.busy != "":
		out = append(out, dim.Render(d.busy))
	case d.msg.on:
		out = append(out, accent.Render("Commit message ")+d.msg.viewWidth(max(12, iw-15)), dim.Render("enter commit and push · esc cancel"))
		if d.noMsg != nil {
			out = append(out, strings.Split(ansi.Wrap(warn.Render("No commit message drafted: "+d.noMsg.Error()), iw, ""), "\n")...)
		}
	default:
		for wl := range strings.SplitSeq(ansi.Wrap("enter deliver: Suggestions to the pending review, the rest as one pushed Commit · tab switch · X X discard · esc back", iw, ""), "\n") {
			out = append(out, dim.Render(wl))
		}
	}
	if len(d.moved) > 0 {
		out = append(out, "", warn.Render("The PR's branch moved on GitHub, so nothing was pushed. New there:"))
		for _, c := range d.moved {
			out = append(out, "  "+c)
		}
		for wl := range strings.SplitSeq(ansi.Wrap("Your Edits stay accepted in the PR worktree. Reopen the PR to build on the new head.", iw, ""), "\n") {
			out = append(out, dim.Render(wl))
		}
	}
	ih = max(1, ih)
	if !d.manual && len(es) > 0 {
		if curEnd >= d.top+ih {
			d.top = curEnd - ih + 1
		}
		if curStart < d.top {
			d.top = curStart
		}
	}
	d.top = clamp(d.top, 0, max(0, len(out)-ih))
	end := min(len(out), d.top+ih)
	return out[d.top:end], scrollInfo{top: d.top, visible: ih, total: len(out)}
}
