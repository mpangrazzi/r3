package tui

import (
	"errors"
	"fmt"
	"maps"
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
type themeStat struct {
	risky    bool
	raised   int
	nonNoise int
}

func (m *Model) recomputeThemeStats() {
	if m.review == nil || len(m.review.Themes) == 0 {
		m.themeStats = nil
		m.themeDone = nil
		return
	}
	stats := make([]themeStat, len(m.review.Themes))
	for ti, t := range m.review.Themes {
		var st themeStat
		st.risky = m.review.Risky(t)
		if !t.Noise {
			st.raised = app.ThemeRaisedSignals(m.review, t)
			for _, id := range t.ChangeIDs {
				if c := m.review.Changes[id]; c != nil && c.Noise == "" {
					st.nonNoise++
				}
			}
		}
		stats[ti] = st
	}
	m.themeStats = stats
	m.recomputeThemeDone()
}

func (m *Model) recomputeThemeDone() {
	if m.review == nil || len(m.review.Themes) == 0 {
		m.themeDone = nil
		return
	}
	done := make([]int, len(m.review.Themes))
	if !m.parsing {
		for ti, t := range m.review.Themes {
			if t.Noise {
				continue
			}
			for _, id := range t.ChangeIDs {
				if c := m.review.Changes[id]; c != nil && c.Noise == "" && m.rd.set[id] {
					done[ti]++
				}
			}
		}
	}
	m.themeDone = done
}

func (m *Model) themeRisky(ti int) bool {
	if ti >= 0 && ti < len(m.themeStats) {
		return m.themeStats[ti].risky
	}
	return m.review.Risky(m.review.Themes[ti])
}

func (m *Model) themeRaised(ti int) int {
	if ti >= 0 && ti < len(m.themeStats) {
		return m.themeStats[ti].raised
	}
	return app.ThemeRaisedSignals(m.review, m.review.Themes[ti])
}

func (m *Model) themeProgress(ti int) (done, total int) {
	if ti >= 0 && ti < len(m.themeStats) && ti < len(m.themeDone) {
		if m.parsing {
			return 0, 0
		}
		return m.themeDone[ti], m.themeStats[ti].nonNoise
	}
	return m.progress(m.review.Themes[ti].ChangeIDs)
}

func (m *Model) loadReviewed() tea.Cmd {
	m.rd = reviewedState{set: map[string]bool{}}
	p, err := app.ReviewedPathFor(m.repo.Owner, m.repo.Name, m.pr)
	if err != nil {
		m.note = "Reviewed marks are not saved: " + err.Error()
		m.recomputeThemeDone()
		return nil
	}
	m.rd.path = p
	var f app.ReviewedFile
	if err := store.ReadJSON(p, &f); err != nil && !errors.Is(err, os.ErrNotExist) {
		m.note = "Reviewed marks: " + err.Error()
	}
	for _, id := range f.IDs {
		m.rd.set[id] = true
	}
	m.recomputeThemeDone()
	if m.overall() != f.Progress {
		return m.saveReviewed()
	}
	return nil
}

func (m *Model) saveReviewed() tea.Cmd {
	if m.rd.path == "" {
		return nil
	}
	prog := m.overall()
	if m.inbox != nil && m.inbox.progress != nil {
		m.inbox.progress[m.pr.Number] = prog
	}
	path := m.rd.path
	snap := maps.Clone(m.rd.set)
	return func() tea.Msg {
		if err := app.SaveReviewedFile(path, snap, prog); err != nil {
			return noteMsg("Reviewed marks not saved: " + err.Error())
		}
		return nil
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
	if !m.marksReady() {
		return nil
	}
	if m.nav.tab == mapTab || m.nav.focus == onTheme {
		m.note = "x marks one Change, not a whole Code Area: n goes to the next unreviewed one"
		return nil
	}
	c := m.change()
	id := c.ID
	delta := 1
	if m.rd.set[id] {
		delete(m.rd.set, id)
		delta = -1
	} else {
		m.rd.set[id] = true
	}
	if c.Noise == "" && m.nav.theme >= 0 && m.nav.theme < len(m.themeDone) && !m.review.Themes[m.nav.theme].Noise {
		m.themeDone[m.nav.theme] += delta
	}
	saveCmd := m.saveReviewed()
	if m.hidden(id) {
		m.stepUnreviewed(1)
	}
	return saveCmd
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
			m.nav.tab = diffTab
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

func (m *Model) themeProgressTag(ti int) string {
	if m.parsing {
		return ""
	}
	if done, total := m.themeProgress(ti); total > 0 {
		return dim.Render(fmt.Sprintf("  %d/%d reviewed", done, total))
	}
	return ""
}

// overall is the progress over the whole PR.
func (m *Model) overall() app.Progress {
	if m.parsing {
		return app.Progress{}
	}
	if m.review != nil && len(m.themeStats) == len(m.review.Themes) && len(m.themeDone) == len(m.review.Themes) {
		var p app.Progress
		for ti := range m.themeStats {
			p.Done += m.themeDone[ti]
			p.Total += m.themeStats[ti].nonNoise
		}
		return p
	}
	return app.OverallProgress(m.rd.set, m.review)
}
