package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/github"
)

// phase is where the Reviewer is in writing and sending a Review.
type phase int

const (
	reading     phase = iota // browsing the PR
	selecting                // visual mode: extending a range of lines
	composing                // typing a Draft Comment
	reviewing                // the pending-review screen
	choosing                 // picking a verdict
	summarising              // typing the Review summary
	submitting               // waiting for GitHub
)

// reviewState is everything the Draft Comment and submit feature keeps on
// the Model. Draft belongs to the PR named by key.
type reviewState struct {
	key    string
	path   string // draft file; "" when the State root is unavailable
	phase  phase
	draft  Draft
	in     input
	anchor int          // line index where visual mode started
	target DraftComment // the comment being composed; Body is filled on enter
	edit   int          // index in draft being edited, -1 for a new one
	sel    int          // cursor on the pending-review screen
	event  string       // verdict being submitted
	err    error
	note   string
}

type submittedMsg struct{ err error }

// sync loads the Draft of the PR on screen, resetting state when the PR changes.
func (m *Model) syncDraft() {
	key := fmt.Sprintf("%s/%s#%d", m.repo.Owner, m.repo.Name, m.pr.Number)
	if m.rv.key == key {
		return
	}
	m.rv = reviewState{key: key, edit: -1}
	p, err := draftPath(m.repo.Owner, m.repo.Name, m.pr.Number)
	if err == nil {
		m.rv.path = p
		m.rv.draft, err = loadDraft(p)
	}
	m.rv.err = err
}

func (m *Model) saveDraft() {
	if m.rv.path == "" {
		return
	}
	m.rv.err = saveDraft(m.rv.path, m.rv.draft)
}

// lineSide is the side a diff line is on and its number there.
func lineSide(l analysis.Line) (string, int) {
	if l.Kind == '-' {
		return "LEFT", l.Old
	}
	return "RIGHT", l.New
}

func numOn(l analysis.Line, side string) int {
	if side == "LEFT" {
		return l.Old
	}
	return l.New
}

// selection is the inclusive line range being selected.
func (m *Model) selection() (lo, hi int) {
	cur := m.cursorAt().line
	return min(m.rv.anchor, cur), max(m.rv.anchor, cur)
}

// targetFor builds the comment target for lines lo..hi of the current Change.
func (m *Model) targetFor(lo, hi int) (DraftComment, bool) {
	c := m.change()
	if hi < 0 || hi >= len(c.Lines) {
		return DraftComment{}, false
	}
	side, end := lineSide(c.Lines[hi])
	if end == 0 {
		return DraftComment{}, false
	}
	d := DraftComment{Path: c.File, Side: side, Line: end}
	for _, l := range c.Lines[lo:hi] {
		if n := numOn(l, side); n != 0 {
			if n != end {
				d.Start = n
			}
			break
		}
	}
	return d, true
}

// draftAt lists the drafts anchored to line l of c, by index into the Draft.
func (m *Model) draftsAt(c *analysis.Change, i int) (idx []int) {
	for k, d := range m.rv.draft.Comments {
		if d.Path == c.File && numOn(c.Lines[i], d.Side) == d.Line {
			idx = append(idx, k)
		}
	}
	return
}

// draftRows are the rows shown under line i of c: its drafts, and the editor
// when a new comment is being composed there.
func (m *Model) draftRows(c *analysis.Change, i int) (out []string, idx []int) {
	for _, k := range m.draftsAt(c, i) {
		if m.rv.phase == composing && m.rv.edit == k {
			continue
		}
		out, idx = append(out, draftLine(m.rv.draft.Comments[k])), append(idx, k)
	}
	if m.rv.phase == composing && m.rv.edit < 0 && m.rv.target.Path == c.File &&
		numOn(c.Lines[i], m.rv.target.Side) == m.rv.target.Line {
		out, idx = append(out, dim.Render("      ✎ ")+m.rv.in.view()), append(idx, -1)
	}
	return
}

func draftLine(d DraftComment) string {
	body, _, _ := strings.Cut(d.Body, "\n")
	kind := "draft"
	if d.Suggestion != nil {
		kind = "suggestion"
	}
	return accent.Render("      ✎ "+kind) + dim.Render(": ") + body
}

// reviewUpdate is Update's hook for Draft Comments and the submit flow.
func (m *Model) reviewUpdate(msg tea.Msg) (tea.Cmd, bool) {
	if m.repo == nil {
		return nil, false
	}
	m.syncDraft()
	rv := &m.rv
	switch msg := msg.(type) {
	case submittedMsg:
		if msg.err != nil {
			rv.phase, rv.err = reviewing, msg.err
			return nil, true
		}
		rv.draft, rv.phase, rv.err, rv.note = Draft{}, reading, nil, "Review submitted."
		m.saveDraft()
		return nil, true
	case tea.PasteMsg:
		if rv.phase == composing || rv.phase == summarising {
			rv.in.text += msg.Content
			return nil, true
		}
	case tea.KeyPressMsg:
		rv.note = ""
		k := msg.String()
		if k == "ctrl+c" {
			return nil, false
		}
		switch rv.phase {
		case reading, selecting:
			return m.readingKey(k)
		case composing:
			submit, cancel := rv.in.key(msg)
			switch {
			case cancel:
				rv.phase, rv.err = m.afterCompose(), nil
			case submit:
				rv.target.Body = rv.in.text
				if rv.edit >= 0 {
					rv.target.Suggestion = rv.draft.Comments[rv.edit].Suggestion
					rv.draft.Comments[rv.edit] = rv.target
				} else {
					rv.draft.Comments = append(rv.draft.Comments, rv.target)
				}
				m.saveDraft()
				rv.phase = m.afterCompose()
			}
			return nil, true
		case reviewing:
			return m.reviewingKey(k)
		case choosing:
			ev := map[string]string{"a": "APPROVE", "r": "REQUEST_CHANGES", "c": "COMMENT"}[k]
			switch {
			case k == "esc":
				rv.phase = reviewing
			case ev != "":
				rv.event, rv.phase, rv.in, rv.err = ev, summarising, input{on: true}, nil
			}
			return nil, true
		case summarising:
			return m.summaryKey(msg)
		case submitting:
			return nil, true
		}
	}
	return nil, false
}

func (m *Model) afterCompose() phase {
	if m.rv.edit >= 0 {
		return reviewing
	}
	return reading
}

func (m *Model) readingKey(k string) (tea.Cmd, bool) {
	rv := &m.rv
	if m.review == nil || len(m.review.Themes) == 0 {
		return nil, false
	}
	if k == "P" {
		rv.phase, rv.sel, rv.err = reviewing, 0, nil
		return nil, true
	}
	if m.nav.focus != inCode || m.th.reply.on || len(m.change().Lines) == 0 {
		return nil, false
	}
	switch {
	case rv.phase == selecting && k == "esc":
		rv.phase = reading
	case rv.phase == reading && k == "v":
		rv.anchor, rv.phase = m.cursorAt().line, selecting
	case k == "c":
		line := m.cursorAt().line
		lo, hi := line, line
		if rv.phase == selecting {
			lo, hi = m.selection()
		}
		t, ok := m.targetFor(lo, hi)
		if !ok {
			rv.err = fmt.Errorf("no line to comment on here")
			return nil, true
		}
		rv.target, rv.edit, rv.in, rv.phase, rv.err = t, -1, input{on: true}, composing, nil
	default:
		return nil, false
	}
	return nil, true
}

func (m *Model) reviewingKey(k string) (tea.Cmd, bool) {
	rv := &m.rv
	n := len(rv.draft.Comments)
	switch k {
	case "esc", "q", "h":
		rv.phase, rv.err = reading, nil
	case "j", "down":
		rv.sel = clamp(rv.sel+1, 0, n-1)
	case "k", "up":
		rv.sel = clamp(rv.sel-1, 0, n-1)
	case "e", "enter":
		if n > 0 {
			d := rv.draft.Comments[rv.sel]
			rv.target, rv.edit, rv.in, rv.phase = d, rv.sel, input{on: true, text: d.Body}, composing
		}
	case "x":
		if n > 0 {
			rv.draft.Comments = append(rv.draft.Comments[:rv.sel:rv.sel], rv.draft.Comments[rv.sel+1:]...)
			rv.sel = clamp(rv.sel, 0, len(rv.draft.Comments)-1)
			m.saveDraft()
		}
	case "s":
		rv.phase, rv.err = choosing, nil
	}
	return nil, true
}

func (m *Model) summaryKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	rv := &m.rv
	if msg.String() == "enter" {
		body := strings.TrimSpace(rv.in.text)
		if body == "" && rv.event != "APPROVE" {
			rv.err = fmt.Errorf("GitHub requires a summary to request changes or comment")
			return nil, true
		}
		rv.phase, rv.err = submitting, nil
		owner, name, n, sha := m.repo.Owner, m.repo.Name, m.pr.Number, m.pr.HeadSHA
		event, cs := rv.event, rv.draft.toReview()
		return func() tea.Msg {
			return submittedMsg{github.SubmitReview(owner, name, n, sha, event, body, cs)}
		}, true
	}
	if _, cancel := rv.in.key(msg); cancel {
		rv.phase, rv.err = choosing, nil
	}
	return nil, true
}

func (d Draft) toReview() []github.ReviewComment {
	var cs []github.ReviewComment
	for _, c := range d.Comments {
		r := github.ReviewComment{Path: c.Path, Body: c.Body + suggestionBlock(c), Line: c.Line, Side: c.Side}
		if c.Start != 0 {
			r.StartLine, r.StartSide = c.Start, c.Side
		}
		cs = append(cs, r)
	}
	return cs
}

// suggestionBlock is the fenced block GitHub turns into a suggestion, after
// the comment's text, or "" for a plain comment. The fence outgrows any
// backtick run in the suggested code.
func suggestionBlock(c DraftComment) string {
	if c.Suggestion == nil {
		return ""
	}
	fence := "```"
	for strings.Contains(*c.Suggestion, fence) {
		fence += "`"
	}
	return "\n\n" + fence + "suggestion\n" + *c.Suggestion + fence
}

// reviewStatus replaces the status line while a Draft Comment is in progress.
func (m *Model) reviewStatus() string {
	rv := &m.rv
	s := ""
	switch {
	case rv.err != nil:
		return delSty.Render(ansi.Truncate(" "+rv.err.Error(), m.w, "…"))
	case rv.note != "":
		s = " " + rv.note
	case rv.phase == selecting:
		s = " visual · j/k extend · c comment · esc cancel"
	case rv.phase == composing:
		s = " comment · enter save · esc cancel"
	}
	if s == "" {
		return ""
	}
	return dim.Render(ansi.Truncate(s, m.w, "…"))
}
