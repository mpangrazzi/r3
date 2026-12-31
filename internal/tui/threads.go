package tui

import (
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
)

// threadState is everything the review-thread feature keeps on the Model.
type threadState struct {
	all      []github.Thread
	placed   map[string]app.ThreadPlacement
	placedOK bool
	err      error  // last fetch or mutation failure, shown in the status line
	reply    input  // the inline reply box, open on target
	target   string // ID of the thread being replied to
}

func (m *Model) invalidateThreads() {
	m.th.placed, m.th.placedOK = nil, false
	m.codeCache.valid = false
}

// threadsMsg is the review threads of the PR named by key (see prKey).
type threadsMsg struct {
	key string
	ts  []github.Thread
	err error
}

// mutatedMsg reports a finished reply or resolve on the PR named by key; err is nil on success.
type mutatedMsg struct {
	key   string
	err   error
	reply bool
}

func (m *Model) loadThreads() tea.Cmd {
	key, owner, name, n := m.prKey(), m.repo.Owner, m.repo.Name, m.pr.Number
	return func() tea.Msg {
		ts, err := github.FetchThreads(owner, name, n)
		return threadsMsg{key, ts, err}
	}
}

// threadUpdate is Update's hook: it claims thread messages, and keys while
// the reply box is open or the Reviewer is in code.
func (m *Model) threadUpdate(msg tea.Msg) (tea.Cmd, bool) {
	th := &m.th
	switch msg := msg.(type) {
	case threadsMsg:
		if !m.showing(msg.key) {
			return nil, true
		}
		if msg.err == nil {
			th.all = msg.ts
			m.invalidateThreads()
		}
		if msg.err != nil || !th.reply.on { // else why the reply failed stays
			th.err = msg.err
		}
		return nil, true
	case mutatedMsg:
		if !m.showing(msg.key) {
			return nil, true
		}
		th.err = msg.err
		if msg.err != nil && msg.reply { // keep the typed text, and show the thread as GitHub has it
			th.err = fmt.Errorf("the reply may be on GitHub: look at the thread before you send it again (%w)", msg.err)
			return m.loadThreads(), true
		}
		if msg.err != nil {
			return nil, true
		}
		if msg.reply {
			th.reply = input{}
		}
		return m.loadThreads(), true
	case tea.PasteMsg:
		if th.reply.on {
			th.reply.insert(msg.Content)
			return nil, true
		}
	case tea.KeyPressMsg:
		if th.reply.on {
			k := msg.String()
			if (k == "ctrl+c" || k == "esc") && th.reply.typed() && !m.twice(k, dropsWords) {
				return nil, true
			}
			if k == "ctrl+c" {
				return nil, false
			}
			submit, cancel := th.reply.key(msg)
			switch {
			case cancel:
				th.reply, th.err = input{}, nil
			case submit:
				key, id, body := m.prKey(), th.target, th.reply.text
				return func() tea.Msg { return mutatedMsg{key, github.ReplyToThread(id, body), true} }, true
			}
			return nil, true
		}
		if m.nav.focus != inCode || m.review == nil {
			return nil, false
		}
		if msg.String() != "r" && msg.String() != "R" {
			return nil, false
		}
		t := m.cursorAt().thread
		if t == nil {
			m.note = "no thread here: > goes to the next open one"
			return nil, true
		}
		if msg.String() == "r" {
			th.reply, th.target, th.err = input{on: true}, t.ID, nil
			return nil, true
		}
		key, id, resolved := m.prKey(), t.ID, !t.Resolved
		return func() tea.Msg { return mutatedMsg{key, github.SetResolved(id, resolved), false} }, true
	}
	return nil, false
}

// threadStatus replaces the status line while there is something to say.
// When hasThread is true, curThread is the already-resolved thread at the
// cursor from render(), avoiding a redundant codeRows rebuild.
func (m *Model) threadStatus(curThread *github.Thread, hasThread bool) string {
	th := &m.th
	var s string
	switch {
	case th.reply.on:
		s = " reply · enter send · esc cancel"
	case m.nav.focus == inCode && m.review != nil:
		t := curThread
		if !hasThread {
			t = m.cursorAt().thread
		}
		if t != nil {
			s = " r reply · R resolve/unresolve · h out"
			if m.note != "" {
				s = " " + visible(m.note) + " ·" + s
			}
		}
	}
	if th.err != nil {
		return delSty.Render(ansi.Truncate(" "+visible(th.err.Error())+" ·"+s, m.w, "…"))
	}
	if s == "" {
		return ""
	}
	return dim.Render(ansi.Truncate(s, m.w, "…"))
}

func (m *Model) place(c *analysis.Change) app.ThreadPlacement {
	if !m.th.placedOK {
		m.th.placed = app.PlaceAllThreads(m.review, m.th.all)
		m.th.placedOK = true
	}
	return m.th.placed[c.ID]
}

// threadBadge is the tree suffix counting threads on a Change.
func (m *Model) threadBadge(c *analysis.Change) string {
	n := m.place(c).Count()
	if n == 0 {
		return ""
	}
	return dim.Render(fmt.Sprintf("  ◆ %d", n))
}

// threadRows appends the blocks of ts to out, keeping owner in step: owner[i]
// is the thread row i belongs to, nil for code rows.
func (m *Model) threadRows(out []string, owner []*github.Thread, ts []*github.Thread) ([]string, []*github.Thread) {
	if len(ts) == 0 {
		return out, owner
	}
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
	w := max(10, m.rightW()-12)
	out := []string{accent.Render("      ┌ thread") + dim.Render(tag)}
	for _, c := range t.Comments {
		out = append(out, dim.Render("      │ ")+bold.Render("@"+c.Author))
		for _, l := range wrap(c.Body, w) {
			out = append(out, dim.Render("      │   ")+l)
		}
	}
	if m.th.reply.on && m.th.target == t.ID {
		out = append(out, dim.Render("      │ ")+m.th.reply.viewWidth(max(12, w)))
	}
	return append(out, dim.Render("      └"))
}

// nextThread jumps to the next unresolved thread after the cursor, wrapping
// around, so a re-review starts from "did the Author answer?".
func (m *Model) nextThread() tea.Cmd {
	if m.review == nil {
		return nil
	}
	hs := app.UnresolvedSpots(m.review, m.th.all)
	if len(hs) == 0 {
		m.note = "no unresolved threads"
		if n := len(slices.DeleteFunc(app.UnplacedThreads(m.review, m.th.all), func(t github.Thread) bool { return t.Resolved })); n > 0 {
			m.note += fmt.Sprintf(" in the diff · %d on files outside it: i", n)
		}
		return nil
	}
	from, i := -1, -1 // the row to look below in this Change; the hit whose Change is next
	if m.nav.focus == inCode {
		from = m.cursorAt().row
	}
	in := func(h app.SearchHit) bool { return h.Theme == m.nav.theme && h.Change == m.nav.change }
	if m.nav.focus != onTheme {
		if i = slices.IndexFunc(hs, in); i >= 0 {
			if n := m.toThread(from); n > 0 {
				m.note = fmt.Sprintf("unresolved thread %d/%d", i+n, len(hs))
				return nil
			}
		}
	}
	i = max(0, slices.IndexFunc(hs, func(h app.SearchHit) bool {
		return h.Theme > m.nav.theme || h.Theme == m.nav.theme && (h.Change > m.nav.change || m.nav.focus == onTheme)
	}))
	m.jump(hs[i])
	m.nav.focus = inCode
	m.toThread(-1)
	m.note = fmt.Sprintf("unresolved thread %d/%d", i+1, len(hs))
	return nil
}

// toThread puts the code cursor on the first unresolved thread of this Change
// below row from, where r and R work, and returns which of them it is, or 0.
func (m *Model) toThread(from int) (n int) {
	c := m.change()
	saved := m.vis
	m.vis = [2]int{-1, -1}
	v := m.codeRows(c)
	m.vis = saved
	if len(v.rowOf) == 0 {
		return 0
	}
	at := v.threadAt(max(0, from))
	var last *github.Thread
	for row, t := range v.thread {
		if t == nil || t == last || t.Resolved {
			continue
		}
		last = t
		if n++; row > from && t != at {
			line := 0
			for line+1 < len(v.rowOf) && v.rowOf[line+1] <= row {
				line++
			}
			p := m.posOf(c.ID)
			p.line, p.sub = line, row-v.rowOf[line]
			m.nav.focus = inCode
			return n
		}
	}
	return 0
}

// openBrowser opens the PR on GitHub, for what r3 does not show (CI logs,
// the conversation tab).
func (m *Model) openBrowser() tea.Cmd {
	if m.IsCommit() {
		m.note = "a local commit has no GitHub page"
		return nil
	}
	repo, n := m.repo.Owner+"/"+m.repo.Name, strconv.Itoa(m.pr.Number)
	return func() tea.Msg {
		if err := exec.Command("gh", "pr", "view", n, "--web", "-R", repo).Run(); err != nil {
			return noteMsg("could not open the browser: " + err.Error())
		}
		return nil
	}
}
