package tui

import (
	"slices"

	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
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
	saved := m.vis
	m.vis = [2]int{-1, -1}
	v := m.codeRows(c)
	m.vis = saved
	return m.cursorIn(v, m.posOf(c.ID))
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

type codeLayoutKey struct {
	changeID string
	paneW    int
	side     bool
	expand   int
	full     bool
	phase    phase
	edit     int
	replyOn  bool
	inLen    int
	draftLen int
}

type codeCache struct {
	valid     bool
	key       codeLayoutKey
	rowOf     []int
	totalRows int
}

func (m *Model) layoutKey(c *analysis.Change, paneW int) codeLayoutKey {
	return codeLayoutKey{
		changeID: c.ID,
		paneW:    paneW,
		side:     m.side && m.w >= sideMinWidth,
		expand:   m.expand[c.ID],
		full:     m.full[c.ID],
		phase:    m.rv.phase,
		edit:     m.rv.edit,
		replyOn:  m.th.reply.on,
		inLen:    len(m.rv.in.text),
		draftLen: len(m.rv.draft.Comments),
	}
}

func (m *Model) recordCodeLayout(c *analysis.Change, paneW int, rowOf []int, totalRows int) {
	m.codeCache = codeCache{
		valid:     true,
		key:       m.layoutKey(c, paneW),
		rowOf:     rowOf,
		totalRows: totalRows,
	}
}

func (m *Model) moveCursor(d int) {
	c := m.change()
	paneW := panelInnerW(m.rightW())
	var rowOf []int
	var totalRows int
	if m.codeCache.valid && m.codeCache.key == m.layoutKey(c, paneW) {
		rowOf = m.codeCache.rowOf
		totalRows = m.codeCache.totalRows
	} else {
		saved := m.vis
		m.vis = [2]int{-1, -1}
		v := m.codeRows(c)
		m.vis = saved
		rowOf = v.rowOf
		totalRows = len(v.rows)
	}
	p := m.posOf(c.ID)
	if len(rowOf) == 0 {
		return
	}
	line := clamp(p.line, 0, len(rowOf)-1)
	end := totalRows - 1
	if line+1 < len(rowOf) {
		end = rowOf[line+1] - 1
	}
	curRow := min(rowOf[line]+p.sub, end)
	row := clamp(curRow+d, rowOf[0], totalRows-1)
	idx, exact := slices.BinarySearch(rowOf, row)
	if !exact && idx > 0 {
		idx--
	}
	// When multiple lines share a rowOf (side-by-side pairings), keep the last matching entry.
	for idx+1 < len(rowOf) && rowOf[idx+1] <= row {
		idx++
	}
	p.line, p.sub = idx, row-rowOf[idx]
}

// follow scrolls so the cursor is inside a pane of h rows, and reports
// whether it moved. It also sets the rows that get lazily highlighted.
func (m *Model) follow(v codeView, p *pos, h int) bool {
	old := p.top
	row := m.cursorIn(v, p).row
	p.top = clamp(p.top, row-h+1, row)
	m.vis = [2]int{max(0, p.top-4), p.top + h + 4}
	return p.top != old
}

// markCursor returns the visible slice of v.rows starting at top, putting ▶ on
// the cursor row and ▎ on the other rows of the thread or draft it is in.
func (m *Model) markCursor(v codeView, at cursorAt, top, height int) []string {
	if top < 0 {
		top = 0
	}
	if top >= len(v.rows) {
		return nil
	}
	end := min(len(v.rows), top+height)
	out := make([]string, end-top)
	for j := range out {
		i := top + j
		s := v.rows[i]
		switch {
		case i == at.row:
			s = accent.Render("▶") + ansi.TruncateLeft(s, 1, "")
		case at.thread != nil && v.threadAt(i) == at.thread,
			at.draft >= 0 && v.draftAt(i) == at.draft:
			s = accent.Render("▎") + ansi.TruncateLeft(s, 1, "")
		}
		out[j] = s
	}
	return out
}
