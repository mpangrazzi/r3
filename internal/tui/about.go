package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
)

// aboutState is the PR's conversation, fetched when the Reviewer opens About.
type aboutState struct {
	conv    github.Conversation
	loading bool
	err     error
}

// aboutMsg is the conversation of the PR named by key (see prKey).
type aboutMsg struct {
	key  string
	conv github.Conversation
	err  error
}

// openAbout shows the PR's description, its conversation and the threads the
// diff has no place for, to read only.
func (m *Model) openAbout() tea.Cmd {
	m.ov, m.ovTop = aboutOverlay, 0
	if m.IsCommit() {
		return nil
	}
	m.ab.loading, m.ab.err = true, nil
	key, owner, name, n := m.prKey(), m.repo.Owner, m.repo.Name, m.pr.Number
	return func() tea.Msg {
		c, err := github.FetchConversation(owner, name, n)
		return aboutMsg{key, c, err}
	}
}

func (m *Model) aboutLoaded(msg aboutMsg) {
	if msg.key != m.prKey() {
		return
	}
	m.ab.loading, m.ab.err = false, msg.err
	if msg.err == nil {
		m.ab.conv = msg.conv
	}
}

func (m *Model) aboutLines(w int) []string {
	text := func(s, indent string) (out []string) {
		s = strings.TrimSpace(app.WithoutHTMLComments(strings.ReplaceAll(s, "\r", "")))
		for _, l := range wrap(s, max(16, w-len(indent)-1)) {
			out = append(out, indent+l)
		}
		return out
	}
	lines := append(text(m.pr.Title, " "), dim.Render(fmt.Sprintf(" @%s · %s", m.pr.Author, m.pr.BaseRef+" ← "+m.pr.HeadRef))+m.statusTag(), "")
	lines = append(lines, " "+accent.Render("Description"))
	if app.WithoutHTMLComments(strings.TrimSpace(m.pr.Body)) == "" {
		lines = append(lines, dim.Render(" none"))
	} else {
		lines = append(lines, text(m.pr.Body, " ")...)
	}
	if m.IsCommit() {
		return lines
	}
	lines = append(lines, "", " "+accent.Render("Conversation"))
	c := m.ab.conv
	switch {
	case m.ab.err != nil:
		lines = append(lines, text("Could not read it: "+m.ab.err.Error(), " ")...)
	case len(c.Remarks) == 0 && m.ab.loading:
		lines = append(lines, dim.Render(" Loading…"))
	case len(c.Remarks) == 0:
		lines = append(lines, dim.Render(" none"))
	}
	if c.Omitted > 0 {
		lines = append(lines, dim.Render(fmt.Sprintf(" %d older not shown · O opens the PR on GitHub", c.Omitted)))
	}
	for i, r := range c.Remarks {
		if i > 0 {
			lines = append(lines, "")
		}
		who := " " + bold.Render("@"+r.Author)
		if v := app.VerdictLabel(r.Verdict); v != "" {
			who += " " + v
		}
		lines = append(lines, who+dim.Render(" · "+age(r.At)+" ago"))
		if r.Body != "" {
			lines = append(lines, text(r.Body, "   ")...)
		}
	}
	ts := app.UnplacedThreads(m.review, m.th.all)
	if len(ts) == 0 {
		return lines
	}
	lines = append(lines, "", " "+accent.Render("Review threads on files outside the diff"))
	for _, t := range ts {
		at := fmt.Sprintf(" %s:%d", t.Path, t.Line)
		if t.Line == 0 {
			at = " " + t.Path
		}
		if t.Resolved {
			at += " · resolved"
		}
		if t.Outdated {
			at += " · outdated"
		}
		lines = append(lines, dim.Render(strings.ReplaceAll(visible(at), "\n", "␊")))
		for _, c := range t.Comments {
			lines = append(append(lines, "   "+bold.Render("@"+c.Author)), text(c.Body, "     ")...)
		}
	}
	return lines
}
