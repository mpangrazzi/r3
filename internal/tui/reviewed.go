package tui

import (
	"errors"
	"fmt"
	"os"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/mpangrazzi/r3/internal/store"
)

// reviewedState is the Reviewed marks of the PR on screen: the Change IDs the
// Reviewer marked, in the State root (ADR 0005), and whether the "new since
// my last review" filter is on.
type reviewedState struct {
	path  string // "" when the State root is unavailable
	set   map[string]bool
	only  bool
	saved progress // what the file says
}

// progress is how many of a PR's Changes, Noise left out, are Reviewed.
type progress struct{ Done, Total int }

// reviewedFile is a PR's Reviewed marks, with the progress they made when
// last saved, which the Inbox shows without opening the PR.
type reviewedFile struct {
	IDs []string `json:"ids"`
	progress
}

func reviewedPath(owner, name string, n int) (string, error) {
	return store.State("reviewed", owner, name, fmt.Sprintf("%d.json", n))
}

// loadReviewed reads the marks. They are used only once symbols have loaded,
// because Change IDs of the hunk-only pass differ from the symbol pass. The
// progress is saved when it is not what the file says, so that the Inbox
// counts every PR r3 has opened.
func (m *Model) loadReviewed() {
	m.rd = reviewedState{set: map[string]bool{}}
	p, err := reviewedPath(m.repo.Owner, m.repo.Name, m.pr.Number)
	if err != nil {
		m.note = "Reviewed marks are not saved: " + err.Error()
		return
	}
	m.rd.path = p
	var f reviewedFile
	if err := store.ReadJSON(p, &f); err != nil && !errors.Is(err, os.ErrNotExist) {
		m.note = "Reviewed marks: " + err.Error()
	}
	for _, id := range f.IDs {
		m.rd.set[id] = true
	}
	if m.rd.saved = f.progress; m.overall() != f.progress {
		m.saveReviewed()
	}
}

func (m *Model) saveReviewed() {
	if m.rd.path == "" {
		return
	}
	f := reviewedFile{IDs: make([]string, 0, len(m.rd.set)), progress: m.overall()}
	for id := range m.rd.set {
		f.IDs = append(f.IDs, id)
	}
	slices.Sort(f.IDs)
	if err := store.WriteJSON(m.rd.path, f); err != nil {
		m.note = "Reviewed marks not saved: " + err.Error()
		return
	}
	m.rd.saved = f.progress
	if m.inbox != nil && m.inbox.progress != nil {
		m.inbox.progress[m.pr.Number] = f.progress
	}
}

// savedProgress reads, for each PR r3 has opened, its progress as last saved.
func savedProgress(owner, name string, nums []int) map[int]progress {
	out := map[int]progress{}
	for _, n := range nums {
		var f reviewedFile
		if p, err := reviewedPath(owner, name, n); err == nil && store.ReadJSON(p, &f) == nil {
			out[n] = f.progress
		}
	}
	return out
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
	if m.nav.focus == onTheme || !m.marksReady() {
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
func (m *Model) overall() (p progress) {
	for _, t := range m.review.Themes {
		d, n := m.progress(t.ChangeIDs)
		p.Done, p.Total = p.Done+d, p.Total+n
	}
	return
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
