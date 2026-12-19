package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
)

const sideMinWidth = 160

func (m *Model) leftW() int {
	if m.leftWidth > 0 {
		lo, hi := m.leftBounds()
		return clamp(m.leftWidth, lo, hi)
	}
	if m.w < 80 {
		if m.w < 50 {
			return max(1, m.w/2)
		}
		return clamp(m.w*36/100, 18, max(18, m.w-32))
	}
	return clamp(m.w*36/100, 30, 56)
}

func (m *Model) headFileLines(file string) []string {
	if m.wt.Path == "" {
		return nil
	}
	key := m.wt.Path + "\x00" + file
	if lines, ok := m.fileLines[key]; ok {
		return lines
	}
	b, err := os.ReadFile(filepath.Join(m.wt.Path, filepath.FromSlash(file)))
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if m.fileLines == nil {
		m.fileLines = map[string][]string{}
	}
	m.fileLines[key] = lines
	return lines
}

// context returns the file lines an expanded Change shows around and between
// c's own lines, read from the PR worktree (head side): fill[i] goes before
// c.Lines[i], and fill[len(c.Lines)] after the last of them.
func (m *Model) context(c *analysis.Change) [][]analysis.Line {
	level := m.expand[c.ID]
	if level == 0 || m.wt.Path == "" {
		return nil
	}
	lines := m.headFileLines(c.File)
	if lines == nil {
		return nil
	}
	return app.ContextSpansFromLines(lines, c, level)
}

// ctxRow is one unchanged expanded row. Only rows in the visible window are
// rendered and highlighted, so expanding a 5,000-line file stays fast.
func (m *Model) ctxRow(c *analysis.Change, l analysis.Line, row int) string {
	if row < m.vis[0] || row > m.vis[1] {
		return ""
	}
	code := m.highlight(c.File, l.Text)
	return " " + dim.Render(fmt.Sprintf("     %4d", l.New)) + "    " + code
}

// sideRows renders c as old | new columns with full-line diff tints, soft-wrapped
// long code lines, hunk gap separators, and expanded context.
func (m *Model) sideRows(c *analysis.Change) codeView {
	paneW := panelInnerW(m.rightW())
	half := max(16, (paneW-1)/2)
	codeW := max(12, half-7)
	contGutter := " " + dim.Render("     ┆ ")
	renderHighlighted := func(n int, mark, styled string, markSty func(...string) string, bg string) []string {
		num := "    "
		if n > 0 {
			num = fmt.Sprintf("%4d", n)
		}
		gutter := " " + dim.Render(num) + markSty(" "+mark+" ")
		wrapped := wrapCodeLine(styled, codeW)
		rows := make([]string, len(wrapped))
		for idx, part := range wrapped {
			g := gutter
			if idx > 0 {
				g = contGutter
			}
			line := tintLine(g+part, bg, half)
			line = ansi.Truncate(line, half, "…")
			if pad := half - ansi.StringWidth(line); pad > 0 {
				line += strings.Repeat(" ", pad)
			}
			rows[idx] = line
		}
		return rows
	}
	renderCell := func(n int, mark string, l analysis.Line, markSty func(...string) string, bg string) []string {
		return renderHighlighted(n, mark, m.highlightLine(c.File, l), markSty, bg)
	}
	same := func(s ...string) string { return strings.Join(s, "") }
	del := func(s ...string) string { return delSty.Render(strings.Join(s, "")) }
	add := func(s ...string) string { return addSty.Render(strings.Join(s, "")) }
	emptyCell := strings.Repeat(" ", half)

	header := m.codeHeader(c, paneW)
	out := make([]string, len(header), len(header)+len(c.Lines))
	copy(out, header)
	rowOf := make([]int, len(c.Lines))
	var owner []*github.Thread
	var drafts []int
	pl := m.place(c)
	dIdx, hasDrafts := m.draftIndex(c.File)
	attach := func(i int) {
		if ts := pl.At[i]; len(ts) > 0 {
			out, owner = m.threadRows(out, owner, ts)
		}
		if hasDrafts {
			if rows, ks := m.draftRows(c, i, dIdx); len(rows) > 0 {
				for len(drafts) < len(out) {
					drafts = append(drafts, -1)
				}
				out, drafts = append(out, rows...), append(drafts, ks...)
			}
		}
	}
	var fill [][]analysis.Line
	if m.expand[c.ID] > 0 {
		fill = m.context(c)
	}
	appendCtx := func(ls []analysis.Line) {
		for _, f := range ls {
			rc := wrappedRowCount(f.Text, codeW)
			if len(out)+rc <= m.vis[0] || len(out) > m.vis[1] {
				for range rc {
					out = append(out, "")
				}
				continue
			}
			lcell := renderCell(f.New, " ", f, same, "")
			for _, row := range lcell {
				out = append(out, row+"│"+row)
			}
		}
	}
	prev := 0
	for i := 0; i < len(c.Lines); {
		if len(fill) > 0 && len(fill[i]) > 0 {
			appendCtx(fill[i])
		}
		if c.Lines[i].New > 0 {
			if (len(fill) == 0 || len(fill[i]) == 0) && prev > 0 && c.Lines[i].New > prev+1 {
				gap := dim.Render(fmt.Sprintf("       ⋯ %d lines", c.Lines[i].New-prev-1))
				out = append(out, gap)
			}
			prev = c.Lines[i].New
		}
		if c.Lines[i].Kind == ' ' {
			l := c.Lines[i]
			rowOf[i] = len(out)
			rc := wrappedRowCount(l.Text, codeW)
			if len(out)+rc <= m.vis[0] || len(out) > m.vis[1] {
				for range rc {
					out = append(out, "")
				}
			} else {
				styled := m.highlightLine(c.File, l)
				lc := renderHighlighted(l.Old, " ", styled, same, "")
				rcells := renderHighlighted(l.New, " ", styled, same, "")
				for k := range max(len(lc), len(rcells)) {
					leftStr, rightStr := emptyCell, emptyCell
					if k < len(lc) {
						leftStr = lc[k]
					}
					if k < len(rcells) {
						rightStr = rcells[k]
					}
					out = append(out, leftStr+"│"+rightStr)
				}
			}
			attach(i)
			i++
			continue
		}
		var ds, as []analysis.Line
		var dIdx, aIdx []int
		first := i
		for ; i < len(c.Lines) && c.Lines[i].Kind != ' '; i++ {
			if c.Lines[i].New > 0 {
				prev = c.Lines[i].New
			}
			if c.Lines[i].Kind == '-' {
				ds = append(ds, c.Lines[i])
				dIdx = append(dIdx, i)
			} else {
				as = append(as, c.Lines[i])
				aIdx = append(aIdx, i)
			}
		}
		for j := range max(len(ds), len(as)) {
			lrc, rrc := 0, 0
			if j < len(ds) {
				rowOf[dIdx[j]] = len(out)
				lrc = wrappedRowCount(ds[j].Text, codeW)
			}
			if j < len(as) {
				rowOf[aIdx[j]] = len(out)
				rrc = wrappedRowCount(as[j].Text, codeW)
			}
			rc := max(lrc, rrc)
			if len(out)+rc <= m.vis[0] || len(out) > m.vis[1] {
				for range rc {
					out = append(out, "")
				}
				continue
			}
			var lc, rcells []string
			if j < len(ds) {
				lc = renderCell(ds[j].Old, "-", ds[j], del, currentPalette.delBG)
			}
			if j < len(as) {
				rcells = renderCell(as[j].New, "+", as[j], add, currentPalette.addBG)
			}
			for k := range max(len(lc), len(rcells)) {
				leftStr, rightStr := emptyCell, emptyCell
				if k < len(lc) {
					leftStr = lc[k]
				}
				if k < len(rcells) {
					rightStr = rcells[k]
				}
				out = append(out, leftStr+"│"+rightStr)
			}
		}
		for k := first; k < i; k++ {
			attach(k)
		}
	}
	if len(fill) > len(c.Lines) && len(fill[len(c.Lines)]) > 0 {
		appendCtx(fill[len(c.Lines)])
	}
	if len(pl.Elsewhere) > 0 {
		out = append(out, "", dim.Render("    elsewhere in "+c.File))
		out, owner = m.threadRows(out, owner, pl.Elsewhere)
	}
	m.recordCodeLayout(c, paneW, rowOf, len(out))
	return codeView{out, owner, drafts, rowOf}
}
