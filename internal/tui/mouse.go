package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/app"
)

type paneID int

const (
	paneNone paneID = iota
	paneLeft
	paneRight
	paneDrawer
	paneMap
	paneOverlay
	paneReview
	paneInbox
)

type paneBox struct {
	id         paneID
	x, y, w, h int
	lines      []string
}

type dragMode int

const (
	dragNone dragMode = iota
	dragLeftW
	dragDrawerH
	dragSelect
)

type panelSelection struct {
	active         bool
	r0, c0, r1, c1 int
}

func (s panelSelection) cols(row, width int) (int, int) {
	c0, c1 := 0, max(0, width-1)
	if row == s.r0 {
		c0 = clamp(s.c0, 0, max(0, width-1))
	}
	if row == s.r1 {
		c1 = clamp(s.c1, 0, max(0, width-1))
	}
	return c0, c1
}

type tabHit struct{ x0, x1 int }

type mouseState struct {
	panes      []paneBox
	splitX     int
	splitY0    int
	splitY1    int
	drawerY    int
	topChromeH int
	tabs       [2]tabHit
	codeY      int
	codeLines  []int

	drag       dragMode
	dragOffset int
	downX      int
	downY      int
	dragged    bool

	selPane paneID
	anchorX int
	anchorY int
	headX   int
	headY   int
}

func (ms *mouseState) beginFrame() {
	ms.panes = ms.panes[:0]
	ms.splitX = 0
	ms.drawerY = 0
	ms.tabs = [2]tabHit{}
	ms.codeY = 0
	ms.codeLines = ms.codeLines[:0]
}

func (ms *mouseState) setTabHits(x0, w0, x1, w1 int) {
	ms.tabs[0] = tabHit{x0: x0, x1: x0 + w0}
	ms.tabs[1] = tabHit{x0: x1, x1: x1 + w1}
}

func (ms *mouseState) paneAt(x, y int) *paneBox {
	for i := range ms.panes {
		p := &ms.panes[i]
		if x >= p.x && x < p.x+p.w && y >= p.y && y < p.y+p.h {
			return p
		}
	}
	return nil
}

func (ms *mouseState) paneByID(id paneID) *paneBox {
	for i := range ms.panes {
		if ms.panes[i].id == id {
			return &ms.panes[i]
		}
	}
	return nil
}

func (ms *mouseState) selectionFor(id paneID) panelSelection {
	if !ms.dragged || ms.selPane != id {
		return panelSelection{}
	}
	r0, c0, r1, c1 := ms.anchorY, ms.anchorX, ms.headY, ms.headX
	if r0 > r1 || (r0 == r1 && c0 > c1) {
		r0, c0, r1, c1 = r1, c1, r0, c0
	}
	return panelSelection{active: true, r0: r0, c0: c0, r1: r1, c1: c1}
}

func (m *Model) clearSelection() {
	m.mouse.selPane = paneNone
	m.mouse.dragged = false
	if m.mouse.drag == dragSelect {
		m.mouse.drag = dragNone
	}
}

func (m *Model) canClickNav() bool {
	return m.screen == reviewScreen && m.ov == noOverlay && !m.inReviewView() &&
		m.rv.phase == reading && !m.ins.ask.on && !m.ed.in.on && !m.th.reply.on
}

func (m *Model) leftBounds() (lo, hi int) {
	lo = min(18, max(6, m.w/3))
	hi = max(lo, m.w-min(24, max(6, m.w/2)))
	return lo, hi
}

func (m *Model) drawerBounds() (lo, hi int) {
	chrome := m.mouse.topChromeH
	if chrome == 0 {
		chrome = 4
	}
	lo = min(4, max(3, m.h-chrome-4))
	hi = max(lo, m.h-chrome-6)
	return lo, hi
}

func panelContentW(iw int, sc scrollInfo) (int, bool) {
	if sc.total > sc.visible && sc.visible > 0 && iw >= 6 {
		return iw - 1, true
	}
	return iw, false
}

func (m *Model) renderPanel(id paneID, x, y int, title, rightTitle string, lines []string, w, h int, focused bool, surfaceBG string, sc scrollInfo) string {
	iw, ih := w-2, h-2
	if iw >= 1 && ih >= 1 {
		contentW, _ := panelContentW(iw, sc)
		vis := lines
		if len(vis) > ih {
			vis = vis[:ih]
		}
		m.mouse.panes = append(m.mouse.panes, paneBox{
			id:    id,
			x:     x + 1,
			y:     y + 1,
			w:     contentW,
			h:     ih,
			lines: vis,
		})
	}
	return panel(title, rightTitle, lines, w, h, focused, surfaceBG, sc, m.mouse.selectionFor(id))
}

func (m *Model) handleMouseClick(msg tea.MouseClickMsg) tea.Cmd {
	ev := msg.Mouse()
	if ev.Button != tea.MouseLeft {
		return nil
	}
	m.clearSelection()
	m.note = ""
	m.mouse.drag = dragNone
	m.mouse.downX, m.mouse.downY = ev.X, ev.Y

	if ev.Y == 0 {
		t0, t1 := m.mouse.tabs[0], m.mouse.tabs[1]
		if m.screen == inboxScreen && m.inbox != nil {
			if ev.X >= t0.x0 && ev.X < t0.x1 {
				m.inbox.tab, m.inbox.cursor, m.inbox.top = prsInboxTab, 0, 0
				return nil
			}
			if ev.X >= t1.x0 && ev.X < t1.x1 {
				m.inbox.tab, m.inbox.cursor, m.inbox.top = commitsInboxTab, 0, 0
				return nil
			}
			return nil
		}
		if m.canClickNav() {
			if ev.X >= t0.x0 && ev.X < t0.x1 && m.nav.tab == diffTab {
				m.showMap()
				return nil
			}
			if ev.X >= t1.x0 && ev.X < t1.x1 && m.nav.tab == mapTab {
				m.enterDiffFromMap(m.nav.theme)
				return nil
			}
		}
	}

	if m.mouse.drawerY > 0 && (ev.Y == m.mouse.drawerY || ev.Y == m.mouse.drawerY-1) {
		m.mouse.drag = dragDrawerH
		m.mouse.dragOffset = m.mouse.drawerY - ev.Y
		return nil
	}
	if m.mouse.splitX > 0 && ev.Y >= m.mouse.splitY0 && ev.Y < m.mouse.splitY1 &&
		(ev.X == m.mouse.splitX-1 || ev.X == m.mouse.splitX) {
		m.mouse.drag = dragLeftW
		m.mouse.dragOffset = m.leftW() - ev.X
		return nil
	}

	if p := m.mouse.paneAt(ev.X, ev.Y); p != nil {
		m.mouse.drag = dragSelect
		m.mouse.selPane = p.id
		m.mouse.anchorX = ev.X - p.x
		m.mouse.anchorY = ev.Y - p.y
		m.mouse.headX = m.mouse.anchorX
		m.mouse.headY = m.mouse.anchorY
		return nil
	}
	return nil
}

func (m *Model) applyResize(x, y int) {
	switch m.mouse.drag {
	case dragLeftW:
		lo, hi := m.leftBounds()
		m.leftWidth = clamp(x+m.mouse.dragOffset, lo, hi)
	case dragDrawerH:
		lo, hi := m.drawerBounds()
		m.drawerHeight = clamp((m.h-1)-(y+m.mouse.dragOffset), lo, hi)
	}
}

func (m *Model) handleMouseMotion(msg tea.MouseMotionMsg) {
	ev := msg.Mouse()
	switch m.mouse.drag {
	case dragLeftW, dragDrawerH:
		m.applyResize(ev.X, ev.Y)
	case dragSelect:
		p := m.mouse.paneByID(m.mouse.selPane)
		if p == nil {
			m.clearSelection()
			return
		}
		lx := clamp(ev.X-p.x, 0, max(0, p.w-1))
		ly := clamp(ev.Y-p.y, 0, max(0, p.h-1))
		if ev.X != m.mouse.downX || ev.Y != m.mouse.downY {
			m.mouse.dragged = true
		}
		m.mouse.headX, m.mouse.headY = lx, ly
	}
}

func (m *Model) handleMouseRelease(msg tea.MouseReleaseMsg) tea.Cmd {
	ev := msg.Mouse()
	mode := m.mouse.drag
	if mode == dragLeftW || mode == dragDrawerH {
		m.applyResize(ev.X, ev.Y)
		m.mouse.drag = dragNone
		return nil
	}
	m.mouse.drag = dragNone
	if mode != dragSelect {
		return nil
	}
	p := m.mouse.paneByID(m.mouse.selPane)
	if !m.mouse.dragged && ev.X == m.mouse.downX && ev.Y == m.mouse.downY {
		m.clearSelection()
		m.handlePaneClick(ev.X, ev.Y)
		return nil
	}
	if p == nil {
		m.clearSelection()
		return nil
	}
	m.mouse.headX = clamp(ev.X-p.x, 0, max(0, p.w-1))
	m.mouse.headY = clamp(ev.Y-p.y, 0, max(0, p.h-1))
	m.mouse.dragged = true
	text := extractSelection(*p, m.mouse.selectionFor(p.id))
	if text == "" {
		m.clearSelection()
		return nil
	}
	if lines := strings.Count(text, "\n") + 1; lines > 1 {
		m.note = fmt.Sprintf("Copied %d lines", lines)
	} else {
		n := utf8.RuneCountInString(text)
		m.note = fmt.Sprintf("Copied %d %s", n, plural(n, "char"))
	}
	return copyToClipboard(text)
}

func (m *Model) handlePaneClick(x, y int) {
	if m.screen == inboxScreen && m.ov == noOverlay && m.inbox != nil {
		rel := y - m.inbox.bodyY
		if rel >= 0 && rel < len(m.inbox.rowHits) && m.inbox.rowHits[rel] >= 0 {
			m.inbox.cursor = m.inbox.rowHits[rel]
		}
		return
	}
	if !m.canClickNav() {
		return
	}
	if m.nav.tab == mapTab {
		m.mapClick(y)
		return
	}
	if m.nav.tab == diffTab && !m.zoom && m.review != nil && len(m.review.Themes) > 0 {
		if x < m.leftW() {
			rel := y - m.treeY
			if rel >= 0 && rel < len(m.treeRows) {
				r := m.treeRows[rel]
				m.nav.theme = r.theme
				m.nav.overviewTop = 0
				if r.change < 0 {
					m.nav.focus = onTheme
					m.nav.open[r.theme] = !m.nav.open[r.theme]
				} else {
					m.nav.focus, m.nav.change = onChange, r.change
				}
				return
			}
			if m.nav.focus == inCode {
				m.nav.focus = onChange
			}
			return
		}
	}
	if m.nav.tab == diffTab && m.review != nil && len(m.review.Themes) > 0 && m.ed.show == nil && !m.ed.dl.open && m.nav.focus != onTheme {
		m.nav.focus = inCode
		rel := y - m.mouse.codeY
		if rel >= 0 && rel < len(m.mouse.codeLines) && m.mouse.codeLines[rel] >= 0 {
			p := m.posOf(m.change().ID)
			p.line, p.sub = m.mouse.codeLines[rel], 0
		}
	}
}

func (m *Model) handleMouseWheel(msg tea.MouseWheelMsg) {
	m.clearSelection()
	ev := msg.Mouse()
	delta := 0
	switch ev.Button {
	case tea.MouseWheelUp:
		delta = -3
	case tea.MouseWheelDown:
		delta = 3
	default:
		return
	}
	p := m.mouse.paneAt(ev.X, ev.Y)
	id := paneNone
	if p != nil {
		id = p.id
	}
	switch id {
	case paneOverlay:
		if m.boxOverlay() {
			m.ovTop = clamp(m.ovTop+delta, 0, max(0, len(m.overlayLines())-m.overlayRows()))
		}
		return
	case paneInbox:
		if m.inbox != nil {
			n := len(m.inbox.flat())
			if m.inbox.tab == commitsInboxTab {
				n = len(app.FilterCommits(m.inbox.commits, m.inbox.filter))
			}
			m.inbox.cursor = clamp(m.inbox.cursor+delta, 0, max(0, n-1))
		}
		return
	case paneReview:
		m.rv.top = max(0, m.rv.top+delta)
		return
	case paneMap:
		m.mp.top = max(0, m.mp.top+delta)
		m.mp.manual = true
		return
	case paneLeft:
		if m.review != nil && len(m.review.Themes) > 0 {
			if m.nav.focus == inCode {
				m.nav.focus = onChange
			}
			m.move(delta)
		}
		return
	case paneRight:
		switch {
		case m.ed.show != nil:
			m.ed.top = max(0, m.ed.top+delta)
		case m.ed.dl.open:
			m.ed.dl.top = max(0, m.ed.dl.top+delta)
			m.ed.dl.manual = true
		case m.nav.focus == onTheme:
			m.nav.overviewTop = max(0, m.nav.overviewTop+delta)
		case m.review != nil && len(m.review.Themes) > 0:
			m.moveCursor(delta)
		}
		return
	}
	if m.screen != reviewScreen || m.ov != noOverlay || m.review == nil || len(m.review.Themes) == 0 {
		return
	}
	if m.nav.tab == mapTab {
		m.mp.top = max(0, m.mp.top+delta)
		m.mp.manual = true
		return
	}
	if m.nav.focus == inCode {
		m.moveCursor(delta)
	} else {
		m.move(delta)
	}
}

func highlightSpan(content string, c0, c1, width int) string {
	if width <= 0 || c0 > c1 || c0 >= width || c1 < 0 {
		return content
	}
	c0 = max(0, c0)
	c1 = min(width-1, c1)
	before := ansi.Cut(content, 0, c0)
	beforeW := ansi.StringWidth(before)
	mid := ansi.Cut(content, beforeW, c1+1)
	midW := ansi.StringWidth(mid)
	if midW == 0 {
		return content
	}
	after := ansi.Cut(content, beforeW+midW, width)
	reset := ""
	if before != "" {
		reset = "\x1b[0m"
	}
	return before + reset + selectionSty.Render(ansi.Strip(mid)) + after
}

func extractSelection(p paneBox, sel panelSelection) string {
	if !sel.active || p.w <= 0 || p.h <= 0 || len(p.lines) == 0 {
		return ""
	}
	lastRow := min(sel.r1, len(p.lines)-1)
	if sel.r0 > lastRow {
		return ""
	}
	out := make([]string, 0, lastRow-sel.r0+1)
	for r := sel.r0; r <= lastRow; r++ {
		c0, c1 := sel.cols(r, p.w)
		trunc := ansi.Truncate(p.lines[r], p.w, "…")
		seg := ansi.Strip(ansi.Cut(trunc, c0, c1+1))
		out = append(out, strings.TrimRight(seg, " "))
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

// OSC 52 works over SSH; the OS clipboard tool covers terminals that ignore OSC 52.
func copyToClipboard(text string) tea.Cmd {
	return tea.Batch(tea.SetClipboard(text), copyOSClipboard(text))
}

func copyOSClipboard(text string) tea.Cmd {
	return func() tea.Msg {
		var name string
		var args []string
		switch runtime.GOOS {
		case "darwin":
			name = "pbcopy"
		case "linux":
			switch {
			case os.Getenv("WAYLAND_DISPLAY") != "":
				name = "wl-copy"
			case os.Getenv("DISPLAY") != "":
				if _, err := exec.LookPath("xclip"); err == nil {
					name, args = "xclip", []string{"-selection", "clipboard"}
				} else {
					name, args = "xsel", []string{"--clipboard", "--input"}
				}
			}
		}
		if name == "" {
			return nil
		}
		if _, err := exec.LookPath(name); err != nil {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Stdin = strings.NewReader(text)
		_ = cmd.Run()
		return nil
	}
}
