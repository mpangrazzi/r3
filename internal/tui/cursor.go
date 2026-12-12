package tui

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/github"
)

// pos is the code-pane cursor of one Change: a diff line, and sub rows below
// it (0 is the line itself, more is inside the thread or draft blocks under
// it). top is the first visible row, always derived from the cursor by follow.
type pos struct{ line, sub, top int }

// codeView is the rendered code pane: its rows, the thread and draft (index
// into the Draft, else -1) each row belongs to, and the row each diff line
// starts at. thread and draft may be shorter than rows.
type codeView struct {
	rows   []string
	thread []*github.Thread
	draft  []int
	rowOf  []int
}

func (v codeView) threadAt(r int) *github.Thread {
	if r < len(v.thread) {
		return v.thread[r]
	}
	return nil
}

func (v codeView) draftAt(r int) int {
	if r < len(v.draft) {
		return v.draft[r]
	}
	return -1
}

// cursorAt is the resolved cursor: the one answer to "where is the Reviewer"
// that c, v, r, R and o all use.
type cursorAt struct {
	line, row int // line is -1 when the Change has no diff lines on show
	thread    *github.Thread
	draft     int
}

func (m *Model) posOf(id string) *pos {
	if m.pos == nil {
		m.pos = map[string]*pos{}
	}
	if m.pos[id] == nil {
		m.pos[id] = &pos{}
	}
	return m.pos[id]
}

func (m *Model) cursorAt() cursorAt {
	c := m.change()
	return m.cursorIn(m.codeRows(c), m.posOf(c.ID))
}

func (m *Model) cursorIn(v codeView, p *pos) cursorAt {
	if len(v.rowOf) == 0 {
		return cursorAt{line: -1, draft: -1}
	}
	line := clamp(p.line, 0, len(v.rowOf)-1)
	end := len(v.rows) - 1
	if line+1 < len(v.rowOf) {
		end = v.rowOf[line+1] - 1
	}
	row := min(v.rowOf[line]+p.sub, end)
	return cursorAt{line, row, v.threadAt(row), v.draftAt(row)}
}

// moveCursor moves the cursor d rows, staying between the first diff line
// and the last row.
func (m *Model) moveCursor(d int) {
	c := m.change()
	v, p := m.codeRows(c), m.posOf(c.ID)
	if len(v.rowOf) == 0 {
		return
	}
	row := clamp(m.cursorIn(v, p).row+d, v.rowOf[0], len(v.rows)-1)
	for i, r := range v.rowOf {
		if r <= row {
			p.line, p.sub = i, row-r
		}
	}
}

// follow scrolls so the cursor is inside a pane of h rows, and reports
// whether it moved. It also sets the rows that get lazily highlighted.
func (m *Model) follow(v codeView, p *pos, h int) bool {
	old := p.top
	row := m.cursorIn(v, p).row
	p.top = clamp(p.top, row-h+1, row)
	m.vis = [2]int{p.top, p.top + h + 2}
	return p.top != old
}

// markCursor puts ▶ on the cursor row and ▎ on the other rows of the thread
// or draft it is in.
func (m *Model) markCursor(v codeView, at cursorAt) []string {
	out := append([]string(nil), v.rows...)
	for i := range out {
		switch {
		case i == at.row:
			out[i] = accent.Render("▶") + ansi.TruncateLeft(out[i], 1, "")
		case at.thread != nil && v.threadAt(i) == at.thread,
			at.draft >= 0 && v.draftAt(i) == at.draft:
			out[i] = accent.Render("▎") + ansi.TruncateLeft(out[i], 1, "")
		}
	}
	return out
}
