package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/github"
)

// threadState is everything the review-thread feature keeps on the Model.
type threadState struct {
	all    []github.Thread
	err    error  // last fetch or mutation failure, shown in the status line
	reply  input  // the inline reply box, open on target
	target string // ID of the thread being replied to
}

type threadsMsg struct {
	ts  []github.Thread
	err error
}

// mutatedMsg reports a finished reply or resolve; err is nil on success.
type mutatedMsg struct {
	err   error
	reply bool
}

func (m *Model) loadThreads() tea.Cmd {
	owner, name, n := m.repo.Owner, m.repo.Name, m.pr.Number
	return func() tea.Msg {
		ts, err := github.FetchThreads(owner, name, n)
		return threadsMsg{ts, err}
	}
}

// threadUpdate is Update's hook: it claims thread messages, and keys while
// the reply box is open or the Reviewer is in code.
func (m *Model) threadUpdate(msg tea.Msg) (tea.Cmd, bool) {
	th := &m.th
	switch msg := msg.(type) {
	case threadsMsg:
		if msg.err == nil {
			th.all = msg.ts
		}
		th.err = msg.err
		return nil, true
	case mutatedMsg:
		th.err = msg.err
		if msg.err != nil {
			return nil, true // keep the typed text so it can be retried
		}
		if msg.reply {
			th.reply = input{}
		}
		return m.loadThreads(), true
	case tea.PasteMsg:
		if th.reply.on {
			th.reply.text += msg.Content
			return nil, true
		}
	case tea.KeyPressMsg:
		if th.reply.on {
			submit, cancel := th.reply.key(msg)
			switch {
			case cancel:
				th.reply, th.err = input{}, nil
			case submit:
				id, body := th.target, th.reply.text
				return func() tea.Msg { return mutatedMsg{github.ReplyToThread(id, body), true} }, true
			}
			return nil, true
		}
		if m.nav.focus != inCode || m.review == nil {
			return nil, false
		}
		if msg.String() != "r" && msg.String() != "R" {
			return nil, false
		}
		t := m.threadAtScroll()
		if t == nil {
			return nil, true
		}
		if msg.String() == "r" {
			th.reply, th.target, th.err = input{on: true}, t.ID, nil
			return nil, true
		}
		id, resolved := t.ID, !t.Resolved
		return func() tea.Msg { return mutatedMsg{github.SetResolved(id, resolved), false} }, true
	}
	return nil, false
}

// threadAtScroll is the thread the top line of the code pane is in, or the
// one directly under that line.
func (m *Model) threadAtScroll() *github.Thread {
	_, owner, _ := m.codeRows(m.change())
	for _, i := range []int{m.nav.scroll, m.nav.scroll + 1} {
		if i < len(owner) && owner[i] != nil {
			return owner[i]
		}
	}
	return nil
}

// threadStatus replaces the status line while there is something to say.
func (m *Model) threadStatus() string {
	th := &m.th
	var s string
	switch {
	case th.reply.on:
		s = " reply · enter send · esc cancel"
	case m.nav.focus == inCode && m.review != nil && m.threadAtScroll() != nil:
		s = " r reply · R resolve/unresolve · h out"
	}
	if th.err != nil {
		return delSty.Render(ansi.Truncate(" "+th.err.Error()+" ·"+s, m.w, "…"))
	}
	if s == "" {
		return ""
	}
	return dim.Render(ansi.Truncate(s, m.w, "…"))
}

// reach is how far thread t is from change c on t's side, and the index of
// the line it is anchored to (-1 when no line of c matches).
func reach(c *analysis.Change, t *github.Thread) (dist, at int) {
	dist, at = 1<<30, -1
	for i, l := range c.Lines {
		n := l.New
		if t.Side == "LEFT" {
			n = l.Old
		}
		if n == 0 {
			continue
		}
		if d := max(n-t.Line, t.Line-n); d < dist {
			dist, at = d, i
		}
		if n == t.Line {
			return 0, i
		}
	}
	return dist, -1
}

// home is the Change a thread is shown under: the one with a line matching
// (path, side, line), else the closest Change in the same file. ok is false
// when the PR does not touch the thread's file.
func (m *Model) home(t *github.Thread) (id string, at int, ok bool) {
	best := 1 << 31
	for cid, c := range m.review.Changes {
		if c.File != t.Path {
			continue
		}
		if d, i := reach(c, t); d < best || d == best && cid < id {
			best, id, at, ok = d, cid, i, true
		}
	}
	return
}

// placement is the threads shown under one Change: at[i] under line i, and
// the rest in an "elsewhere" block at the bottom.
type placement struct {
	at        map[int][]*github.Thread
	elsewhere []*github.Thread
}

func (m *Model) place(c *analysis.Change) placement {
	p := placement{at: map[int][]*github.Thread{}}
	for i := range m.th.all {
		t := &m.th.all[i]
		if id, at, ok := m.home(t); ok && id == c.ID {
			if at < 0 {
				p.elsewhere = append(p.elsewhere, t)
			} else {
				p.at[at] = append(p.at[at], t)
			}
		}
	}
	return p
}

// threadBadge is the tree suffix counting threads on a Change.
func (m *Model) threadBadge(c *analysis.Change) string {
	p := m.place(c)
	n := len(p.elsewhere)
	for _, ts := range p.at {
		n += len(ts)
	}
	if n == 0 {
		return ""
	}
	return dim.Render(fmt.Sprintf("  ◆ %d", n))
}

// threadRows appends the blocks of ts to out, keeping owner in step: owner[i]
// is the thread row i belongs to, nil for code rows.
func (m *Model) threadRows(out []string, owner []*github.Thread, ts []*github.Thread) ([]string, []*github.Thread) {
	for len(owner) < len(out) {
		owner = append(owner, nil)
	}
	for _, t := range ts {
		for _, l := range m.threadBlock(t) {
			out, owner = append(out, l), append(owner, t)
		}
	}
	return out, owner
}

func (m *Model) threadBlock(t *github.Thread) []string {
	tag := ""
	if t.Outdated {
		tag = " (outdated)"
	}
	if len(t.Comments) == 0 {
		return nil
	}
	first := t.Comments[0]
	if t.Resolved {
		body, _, _ := strings.Cut(first.Body, "\n")
		return []string{dim.Render(fmt.Sprintf("      ▸ resolved%s · @%s: %s", tag, first.Author, body))}
	}
	w := max(10, m.w-clamp(m.w*36/100, 30, 56)-2-10)
	out := []string{accent.Render("      ┌ thread") + dim.Render(tag)}
	for _, c := range t.Comments {
		out = append(out, dim.Render("      │ ")+bold.Render("@"+c.Author))
		for _, l := range wrap(c.Body, w) {
			out = append(out, dim.Render("      │   ")+l)
		}
	}
	if m.th.reply.on && m.th.target == t.ID {
		out = append(out, dim.Render("      │ ")+m.th.reply.view())
	}
	return append(out, dim.Render("      └"))
}
