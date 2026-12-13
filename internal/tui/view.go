package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/github"
)

const sideMinWidth = 160

func (m *Model) leftW() int { return clamp(m.w*36/100, 30, 56) }

// context returns the file lines before and after c's own lines that an
// expanded Change shows, read from the PR worktree (head side).
func (m *Model) context(c *analysis.Change) (before, after []analysis.Line) {
	ex := m.expand[c.ID]
	first, last := 0, 0
	for _, l := range c.Lines {
		if l.New > 0 {
			if first == 0 {
				first = l.New
			}
			last = l.New
		}
	}
	if ex == 0 || first == 0 || m.wt.Path == "" {
		return
	}
	b, err := os.ReadFile(filepath.Join(m.wt.Path, c.File))
	if err != nil {
		return
	}
	text := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	lo, hi := 1, len(text)
	switch {
	case ex == 1 && c.End > 0:
		lo, hi = c.Start, min(len(text), c.End)
	case ex == 1:
		lo, hi = max(1, first-funcContext), min(len(text), last+funcContext)
	}
	for n := lo; n < first; n++ {
		before = append(before, analysis.Line{Kind: ' ', Old: 0, New: n, Text: text[n-1]})
	}
	for n := last + 1; n <= hi; n++ {
		after = append(after, analysis.Line{Kind: ' ', New: n, Text: text[n-1]})
	}
	return
}

// ctxRow is one unchanged expanded row. Only rows in the visible window are
// highlighted, so expanding a 5,000-line file stays fast.
func (m *Model) ctxRow(c *analysis.Change, l analysis.Line, row int) string {
	code := strings.ReplaceAll(l.Text, "\t", "    ")
	if row >= m.vis[0] && row <= m.vis[1] {
		code = m.highlight(c.File, l.Text)
	}
	return fmt.Sprintf("     %4d     %s", l.New, code)
}

// sideRows renders c as old | new columns. Threads and drafts follow the
// block of lines they belong to, across both columns.
// Deletions pair with additions in order, as their changed words do.
func (m *Model) sideRows(c *analysis.Change) codeView {
	half := (m.w - m.leftW() - 2) / 2
	cell := func(n int, mark string, l analysis.Line, sty func(...string) string) string {
		s := dim.Render(fmt.Sprintf("%4d ", n)) + sty(mark) + m.highlightLine(c.File, l)
		if n == 0 {
			s = ""
		}
		s = ansi.Truncate(s, half, "…")
		return s + strings.Repeat(" ", max(0, half-ansi.StringWidth(s)))
	}
	same := func(s ...string) string { return strings.Join(s, "") }
	del := func(s ...string) string { return delSty.Render(strings.Join(s, "")) }
	add := func(s ...string) string { return addSty.Render(strings.Join(s, "")) }
	out := []string{bold.Render(c.Symbol) + dim.Render("  "+c.File+" · "+c.Kind), signalBadges(c, true)}
	rowOf := make([]int, len(c.Lines))
	var owner []*github.Thread
	var drafts []int
	pl := m.place(c)
	attach := func(i int) {
		out, owner = m.threadRows(out, owner, pl.at[i])
		rows, ks := m.draftRows(c, i)
		for len(drafts) < len(out) {
			drafts = append(drafts, -1)
		}
		out, drafts = append(out, rows...), append(drafts, ks...)
	}
	for i := 0; i < len(c.Lines); {
		if c.Lines[i].Kind == ' ' {
			l := c.Lines[i]
			rowOf[i] = len(out)
			out = append(out, cell(l.Old, " ", l, same)+"│"+cell(l.New, " ", l, same))
			attach(i)
			i++
			continue
		}
		var ds, as []analysis.Line
		first := i
		for ; i < len(c.Lines) && c.Lines[i].Kind != ' '; i++ {
			if c.Lines[i].Kind == '-' {
				rowOf[i] = len(out) + len(ds)
				ds = append(ds, c.Lines[i])
			} else {
				rowOf[i] = len(out) + len(as)
				as = append(as, c.Lines[i])
			}
		}
		for j := 0; j < max(len(ds), len(as)); j++ {
			l, r := strings.Repeat(" ", half), strings.Repeat(" ", half)
			if j < len(ds) {
				l = cell(ds[j].Old, "-", ds[j], del)
			}
			if j < len(as) {
				r = cell(as[j].New, "+", as[j], add)
			}
			out = append(out, l+"│"+r)
		}
		for k := first; k < i; k++ {
			attach(k)
		}
	}
	if len(pl.elsewhere) > 0 {
		out = append(out, "", dim.Render("    elsewhere in "+c.File))
		out, owner = m.threadRows(out, owner, pl.elsewhere)
	}
	return codeView{out, owner, drafts, rowOf}
}
