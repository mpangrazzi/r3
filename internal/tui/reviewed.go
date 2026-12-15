package tui

import (
	"errors"
	"fmt"
	"os"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/store"
)

// reviewedState is the Reviewed marks of the PR on screen: the Change IDs the
// Reviewer marked, in the State root (ADR 0005), and whether the "new since
// my last review" filter is on.
type reviewedState struct {
	path string // "" when the State root is unavailable
	set  map[string]bool
	only bool
}

// loadReviewed reads the marks. They are used only once symbols have loaded,
// because Change IDs of the hunk-only pass differ from the symbol pass. The
// progress is saved when it is not what the file says, so that the Inbox
// counts every PR r3 has opened.
func (m *Model) loadReviewed() {
	m.rd = reviewedState{set: map[string]bool{}}
	p, err := app.ReviewedPathFor(m.repo.Owner, m.repo.Name, m.pr)
	if err != nil {
		m.note = "Reviewed marks are not saved: " + err.Error()
		return
	}
	m.rd.path = p
	var f app.ReviewedFile
	if err := store.ReadJSON(p, &f); err != nil && !errors.Is(err, os.ErrNotExist) {
		m.note = "Reviewed marks: " + err.Error()
	}
	for _, id := range f.IDs {
		m.rd.set[id] = true
	}
	if m.overall() != f.Progress {
		m.saveReviewed()
	}
}

func (m *Model) saveReviewed() {
	if m.rd.path == "" {
		return
	}
	prog := m.overall()
	if err := app.SaveReviewedFile(m.rd.path, m.rd.set, prog); err != nil {
		m.note = "Reviewed marks not saved: " + err.Error()
		return
	}
	if m.inbox != nil && m.inbox.progress != nil {
		m.inbox.progress[m.pr.Number] = prog
	}
}

// marksReady reports whether marks may be shown and changed.
func (m *Model) marksReady() bool {
	if m.parsing || m.review == nil || len(m.review.Themes) == 0 {
		if m.parsing {
			m.note = "waiting for symbols before Reviewed marks apply"
		}
		return false
	}
	return true
}

func (m *Model) reviewed(id string) bool { return !m.parsing && m.rd.set[id] }

// hidden is true for a Change the "new since my last review" filter hides.
func (m *Model) hidden(id string) bool { return m.rd.only && m.reviewed(id) }

// progress counts the Reviewed Changes of a Theme, ignoring Noise.
func (m *Model) progress(ids []string) (done, total int) {
	for _, id := range ids {
		if m.review.Changes[id].Noise == "" {
			total++
			if m.reviewed(id) {
				done++
			}
		}
	}
	return
}

func (m *Model) toggleReviewed() tea.Cmd {
	if !m.marksReady() || m.tab == mapTab || m.nav.focus == onTheme {
		return nil
	}
	id := m.change().ID
	if m.rd.set[id] {
		delete(m.rd.set, id)
	} else {
		m.rd.set[id] = true
	}
	m.saveReviewed()
	if m.hidden(id) {
		m.stepUnreviewed(1)
	}
	return nil
}

func (m *Model) toggleNewOnly() tea.Cmd {
	if !m.marksReady() {
		return nil
	}
	m.rd.only = !m.rd.only
	if m.rd.only && m.nav.focus != onTheme && m.hidden(m.change().ID) {
		m.stepUnreviewed(1)
	}
	return nil
}

func (m *Model) nextUnreviewed() tea.Cmd { m.stepUnreviewed(1); return nil }
func (m *Model) prevUnreviewed() tea.Cmd { m.stepUnreviewed(-1); return nil }

// stepUnreviewed moves to the next (d=1) or previous unreviewed Change,
// wrapping around and skipping Noise.
func (m *Model) stepUnreviewed(d int) {
	if !m.marksReady() {
		return
	}
	var ps []row
	for ti, t := range m.review.Themes {
		for ci := range t.ChangeIDs {
			ps = append(ps, row{ti, ci})
		}
	}
	cur := slices.Index(ps, row{m.nav.theme, m.nav.change})
	if m.nav.focus == onTheme { // between the Theme's header and its first Change
		cur = slices.Index(ps, row{m.nav.theme, 0})
		if d > 0 {
			cur--
		}
	}
	for i := 1; i <= len(ps); i++ {
		p := ps[((cur+i*d)%len(ps)+len(ps))%len(ps)]
		id := m.review.Themes[p.theme].ChangeIDs[p.change]
		if m.review.Changes[id].Noise == "" && !m.reviewed(id) {
			m.tab = diffTab
			m.nav.open[p.theme] = true
			m.nav.theme, m.nav.change = p.theme, p.change
			if m.nav.focus != inCode {
				m.nav.focus = onChange
			}
			*m.posOf(id) = pos{}
			return
		}
	}
	m.nav.focus = onTheme
	m.note = "all reviewed"
}

func (m *Model) reviewedTag(id string) string {
	if m.reviewed(id) {
		return dim.Render("  ✓")
	}
	return ""
}

func (m *Model) progressTag(ids []string) string {
	if m.parsing {
		return ""
	}
	if done, total := m.progress(ids); total > 0 {
		return dim.Render(fmt.Sprintf("  %d/%d reviewed", done, total))
	}
	return ""
}

// overall is the progress over the whole PR.
func (m *Model) overall() app.Progress {
	if m.parsing {
		return app.Progress{}
	}
	return app.OverallProgress(m.rd.set, m.review)
}

func (m *Model) headerProgress() string {
	if m.parsing || m.review == nil {
		return ""
	}
	p := m.overall()
	s := fmt.Sprintf(" · %d/%d reviewed", p.Done, p.Total)
	if m.rd.only {
		s += " · new only"
	}
	return dim.Render(s)
}
