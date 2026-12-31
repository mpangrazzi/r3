package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// reviewView is the full-screen pending-review list, verdict prompt and
// summary box, rendered using the unified Design System.
func (m *Model) reviewView() string {
	rv := &m.rv
	p := currentPalette
	iw := panelInnerW(m.w)
	lines := []string{bold.Render(fmt.Sprintf("Pending review · %d %s", len(rv.draft.Comments), plural(len(rv.draft.Comments), "Draft Comment"))), ""}
	if len(rv.draft.Comments) == 0 {
		lines = append(lines, dim.Render("No Draft Comments yet. Press c to comment or S to suggest a change in Diff."))
	}
	if rv.draft.Summary != "" {
		lines = append(lines, dim.Render("Summary (s submits with it):"))
		for _, l := range strings.Split(ansi.Wrap(visible(rv.draft.Summary), max(16, iw-4), ""), "\n") {
			lines = append(lines, "  "+dim.Render(l))
		}
		lines = append(lines, "")
	}
	curStart, curEnd := 0, 0
	for i, d := range rv.draft.Comments {
		if i == rv.sel {
			curStart = len(lines)
		}
		at := fmt.Sprintf("%s:%d", visible(d.Path), d.Line)
		if d.Start != 0 {
			at = fmt.Sprintf("%s:%d-%d", visible(d.Path), d.Start, d.Line)
		}
		sugTag := ""
		if d.Suggestion != nil {
			sugTag = " " + addSty.Render("[suggestion]")
		}
		if d.Lost {
			sugTag += " " + warn.Render("[lost in a push]")
		}
		head := at + dim.Render("  "+d.Side) + sugTag + "  "
		if rv.phase == composing && rv.edit == i {
			if strings.Contains(rv.in.text, "\n") {
				lines = append(lines, activeRow(head, iw))
				for _, sl := range rv.in.viewLines(max(12, iw-6)) {
					lines = append(lines, "    "+sl)
				}
			} else {
				w := max(12, iw-ansi.StringWidth(head)-2)
				lines = append(lines, activeRow(head+rv.in.viewWidth(w), iw))
			}
			if d.Suggestion != nil {
				lines = append(lines, suggestionPreviewLines(*d.Suggestion, iw)...)
			}
			if i == rv.sel {
				curEnd = len(lines) - 1
			}
			continue
		}
		if rv.phase == suggesting && rv.edit == i {
			lines = append(lines, activeRow(head+accent.Render("editing suggestion"), iw))
			for _, sl := range rv.in.viewLines(max(12, iw-8)) {
				lines = append(lines, dim.Render("    │ ")+addSty.Render("+ ")+sl)
			}
			if i == rv.sel {
				curEnd = len(lines) - 1
			}
			continue
		}
		bodyW := max(16, iw-6)
		body := visible(d.Body)
		if strings.TrimSpace(body) == "" && d.Suggestion != nil {
			body = dim.Render("(no note)")
		}
		wrapped := strings.Split(ansi.Wrap(body, bodyW, ""), "\n")
		if len(wrapped) == 1 && ansi.StringWidth(head)+ansi.StringWidth(wrapped[0])+2 <= iw {
			if i == rv.sel {
				lines = append(lines, activeRow(head+wrapped[0], iw))
			} else {
				lines = append(lines, "  "+head+wrapped[0])
			}
		} else {
			if i == rv.sel {
				lines = append(lines, activeRow(head, iw))
			} else {
				lines = append(lines, "  "+head)
			}
			for _, wl := range wrapped {
				lines = append(lines, "    "+wl)
			}
		}
		if d.Lost && len(d.Text) > 0 {
			lines = append(lines, dim.Render("    was on:"))
			for _, l := range d.Text {
				lines = append(lines, dim.Render("      "+ansi.Truncate(visible(l), max(12, iw-8), "…")))
			}
		}
		if d.Suggestion != nil {
			lines = append(lines, suggestionPreviewLines(*d.Suggestion, iw)...)
		}
		if i == rv.sel {
			curEnd = len(lines) - 1
		}
	}
	lines = append(lines, "")
	var footer, toSummary string
	if rv.sel < len(rv.draft.Comments) && rv.draft.Comments[rv.sel].Lost {
		toSummary = keycap("m", "To summary")
	}
	switch rv.phase {
	case reviewing:
		footer = keycap("j/k", "Move") + keycap("e", "Edit") + keycap("S", "Suggestion") + keycap("o", "Editor") + keycap("x", "Delete") + toSummary + hotcap("s", "Submit") + keycap("esc", "Back")
	case composing:
		footer = keycap("enter", "Save") + keycap("ctrl+j", "Newline") + keycap("esc", "Cancel")
	case suggesting:
		footer = keycap("enter", "Save Suggestion") + keycap("ctrl+j", "Newline") + keycap("esc", "Cancel")
	case choosing:
		curStart = len(lines)
		lines = append(lines, accent.Render("Verdict: ")+"a approve · r request changes · c comment")
		curEnd = len(lines) - 1
		footer = hotcap("a", "Approve") + keycap("r", "Request Changes") + keycap("c", "Comment") + keycap("esc", "Back")
	case summarising:
		curStart = len(lines)
		label := accent.Render("Summary (" + strings.ToLower(strings.ReplaceAll(rv.event, "_", " ")) + "): ")
		if !strings.Contains(rv.in.text, "\n") {
			lines = append(lines, label+rv.in.viewWidth(max(12, iw-ansi.StringWidth(label))))
		} else {
			lines = append(lines, label)
			for _, l := range rv.in.viewLines(max(12, iw-4)) {
				lines = append(lines, "  "+l)
			}
		}
		curEnd = len(lines) - 1
		footer = keycap("enter", "Send") + keycap("ctrl+j", "Newline") + keycap("esc", "Back")
	case submitting:
		curStart = len(lines)
		lines = append(lines, lipgloss.NewStyle().Foreground(p.cyanColor).Render(m.spinFrame()+" Submitting…"))
		curEnd = len(lines) - 1
		footer = dim.Render(" " + m.spinFrame() + " Submitting review…")
	}
	if m.armed != "" && m.armedNote != "" {
		footer = dim.Render(" " + m.armedNote)
	} else if rv.err != nil {
		footer = delSty.Render(" " + visible(rv.err.Error()))
	} else if m.note != "" {
		footer = dim.Render(" " + visible(m.note))
	}
	bodyH := max(4, m.h-2)
	ih := max(1, bodyH-2)
	if curEnd >= rv.top+ih {
		rv.top = curEnd - ih + 1
	}
	if curStart < rv.top {
		rv.top = curStart
	}
	rv.top = clamp(rv.top, 0, max(0, len(lines)-ih))
	vis := lines[min(rv.top, len(lines)):]
	mainPanel := m.renderPanel(paneReview, 0, 1, "Pending Review", fmt.Sprintf("%d %s", len(rv.draft.Comments), plural(len(rv.draft.Comments), "draft")), vis, m.w, bodyH, true, p.mainBG, scrollInfo{top: rv.top, visible: ih, total: len(lines)})
	return joinVertical(m.header(), mainPanel, barLine(footer, m.w, p.footerBG))
}
