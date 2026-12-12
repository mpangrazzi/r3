package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// reviewView is the full-screen pending-review list, verdict prompt and
// summary box.
func (m *Model) reviewView() string {
	rv := &m.rv
	lines := []string{bold.Render(fmt.Sprintf("Pending review · %d Draft Comments", len(rv.draft.Comments))), ""}
	if len(rv.draft.Comments) == 0 {
		lines = append(lines, dim.Render("No Draft Comments yet."))
	}
	for i, d := range rv.draft.Comments {
		at := fmt.Sprintf("%s:%d", d.Path, d.Line)
		if d.Start != 0 {
			at = fmt.Sprintf("%s:%d-%d", d.Path, d.Start, d.Line)
		}
		body := d.Body
		if rv.phase == composing && rv.edit == i {
			body = rv.in.view()
		}
		lines = append(lines, cursor(i == rv.sel, at+dim.Render("  "+d.Side)+"  "+body))
	}
	lines = append(lines, "")
	var help string
	switch rv.phase {
	case reviewing:
		help = " j/k move · e edit · x delete · s submit · esc back"
	case composing:
		help = " edit · enter save · esc cancel"
	case choosing:
		lines = append(lines, accent.Render("Verdict: ")+"a approve · r request changes · c comment")
		help = " esc back"
	case summarising:
		lines = append(lines, accent.Render("Summary ("+strings.ToLower(strings.ReplaceAll(rv.event, "_", " "))+"): ")+rv.in.view())
		help = " enter send · esc back"
	case submitting:
		lines = append(lines, dim.Render("Submitting…"))
	}
	if rv.err != nil {
		help = delSty.Render(" " + rv.err.Error())
	} else {
		help = dim.Render(help)
	}
	body := make([]string, 0, m.h)
	for _, l := range lines {
		body = append(body, ansi.Truncate(l, m.w, "…"))
	}
	for len(body) < m.h-2 {
		body = append(body, "")
	}
	return m.header() + "\n" + strings.Join(body[:max(0, m.h-2)], "\n") + "\n" + ansi.Truncate(help, m.w, "…")
}
