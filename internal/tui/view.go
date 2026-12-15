package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
)

const sideMinWidth = 160

func (m *Model) leftW() int { return clamp(m.w*36/100, 30, 56) }

// context returns the file lines an expanded Change shows around and between
// c's own lines, read from the PR worktree (head side): fill[i] goes before
// c.Lines[i], and fill[len(c.Lines)] after the last of them.
func (m *Model) context(c *analysis.Change) [][]analysis.Line {
	return app.ContextSpans(m.wt.Path, c, m.expand[c.ID])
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
	renderCell := func(n int, mark string, l analysis.Line, markSty func(...string) string, bg string) []string {
		num := "    "
		if n > 0 {
			num = fmt.Sprintf("%4d", n)
		}
		gutter := " " + dim.Render(num) + markSty(" "+mark+" ")
		contGutter := " " + dim.Render("     ┆ ")
		wrapped := wrapCodeLine(m.highlightLine(c.File, l), codeW)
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
	same := func(s ...string) string { return strings.Join(s, "") }
	del := func(s ...string) string { return delSty.Render(strings.Join(s, "")) }
	add := func(s ...string) string { return addSty.Render(strings.Join(s, "")) }
	emptyCell := strings.Repeat(" ", half)

	out := m.codeHeader(c, paneW)
	rowOf := make([]int, len(c.Lines))
	var owner []*github.Thread
	var drafts []int
	pl := m.place(c)
	attach := func(i int) {
		out, owner = m.threadRows(out, owner, pl.At[i])
		rows, ks := m.draftRows(c, i)
		for len(drafts) < len(out) {
			drafts = append(drafts, -1)
		}
		out, drafts = append(out, rows...), append(drafts, ks...)
	}
	fill := m.context(c)
	appendCtx := func(ls []analysis.Line) {
		for _, f := range ls {
			lcell := renderCell(f.New, " ", f, same, "")
			out = append(out, lcell[0]+"│"+lcell[0])
		}
	}
	prev := 0
	for i := 0; i < len(c.Lines); {
		if len(fill[i]) > 0 {
			appendCtx(fill[i])
		}
		if c.Lines[i].New > 0 {
			if len(fill[i]) == 0 && prev > 0 && c.Lines[i].New > prev+1 {
				gap := dim.Render(fmt.Sprintf("       ⋯ %d lines", c.Lines[i].New-prev-1))
				out = append(out, gap)
			}
			prev = c.Lines[i].New
		}
		if c.Lines[i].Kind == ' ' {
			l := c.Lines[i]
			rowOf[i] = len(out)
			lc := renderCell(l.Old, " ", l, same, "")
			rc := renderCell(l.New, " ", l, same, "")
			for k := 0; k < max(len(lc), len(rc)); k++ {
				leftStr, rightStr := emptyCell, emptyCell
				if k < len(lc) {
					leftStr = lc[k]
				}
				if k < len(rc) {
					rightStr = rc[k]
				}
				out = append(out, leftStr+"│"+rightStr)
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
		for j := 0; j < max(len(ds), len(as)); j++ {
			var lc, rc []string
			if j < len(ds) {
				rowOf[dIdx[j]] = len(out)
				lc = renderCell(ds[j].Old, "-", ds[j], del, currentPalette.delBG)
			}
			if j < len(as) {
				rowOf[aIdx[j]] = len(out)
				rc = renderCell(as[j].New, "+", as[j], add, currentPalette.addBG)
			}
			for k := 0; k < max(len(lc), len(rc)); k++ {
				leftStr, rightStr := emptyCell, emptyCell
				if k < len(lc) {
					leftStr = lc[k]
				}
				if k < len(rc) {
					rightStr = rc[k]
				}
				out = append(out, leftStr+"│"+rightStr)
			}
		}
		for k := first; k < i; k++ {
			attach(k)
		}
	}
	if len(fill[len(c.Lines)]) > 0 {
		appendCtx(fill[len(c.Lines)])
	}
	if len(pl.Elsewhere) > 0 {
		out = append(out, "", dim.Render("    elsewhere in "+c.File))
		out, owner = m.threadRows(out, owner, pl.Elsewhere)
	}
	return codeView{out, owner, drafts, rowOf}
}
