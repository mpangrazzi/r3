package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
)

// phase is where the Reviewer is in writing and sending a Review.
type phase int

const (
	reading     phase = iota // browsing the PR
	selecting                // visual mode: extending a range of lines
	suggesting               // typing replacement code for a manual Suggestion
	composing                // typing a Draft Comment (or optional note for a Suggestion)
	reviewing                // the pending-review screen
	choosing                 // picking a verdict
	summarising              // typing the Review summary
	submitting               // waiting for GitHub
)

// reviewState is everything the Draft Comment and submit feature keeps on
// the Model. Draft belongs to the PR named by key.
type reviewState struct {
	key        string
	path       string // draft file; "" when the State root is unavailable
	phase      phase
	draft      app.Draft // its Comments are never changed in place: disk and what is on its way to GitHub share them
	disk       app.Draft // what the file held when last read or written
	in         input
	anchor     int              // line index where visual mode started
	target     app.DraftComment // the comment being composed; Body is filled on enter
	edit       int              // index in draft being edited, -1 for a new one
	fromReview bool             // true when editing from the Pending Review screen
	sel        int              // cursor on the pending-review screen
	top        int
	event      string // verdict being submitted
	err        error
	note       string
}

// submittedMsg is the end of a submit of the PR named by key; note is
// app.Submit's, and sent is what went to GitHub when err is nil.
type submittedMsg struct {
	key  string
	note string
	sent app.Draft
	err  error
}

// actedMsg is the end of Y or M on the PR named by key: note says what
// happened on GitHub, and sent is the pending Review that went with it, if any.
type actedMsg struct {
	key  string
	path string // of that PR's Draft
	note string
	sent *app.Draft
	err  error
}

// sync loads the Draft of the PR on screen, resetting state when the PR changes.
func (m *Model) syncDraft() {
	key := m.prKey()
	if m.rv.key == key {
		return
	}
	m.rv = reviewState{key: key, edit: -1}
	p, err := app.DraftPath(m.repo.Owner, m.repo.Name, m.pr.Number)
	if err == nil {
		m.rv.path = p
		m.rv.disk, err = app.LoadDraft(p)
		m.rv.draft = m.rv.disk.WrittenOn(m.wt)
	}
	m.rv.err = err
}

// saveDraft writes the Draft, with what another r3 on the same PR did to it,
// and reports whether that changed it. It does not wait for the event loop: two
// writes out of order would lose a comment.
func (m *Model) saveDraft() (changed bool) {
	m.codeCache.valid = false
	d, err := app.SyncDraft(m.repo, m.reviewWT, m.rv.path, m.rv.disk, m.rv.draft)
	if err != nil {
		m.rv.err = err
		return false
	}
	changed = !d.Same(m.rv.draft)
	m.setDraft(d)
	m.rv.disk = d
	return changed
}

// setDraft shows d, and keeps the cursor and an edit in progress on their
// Draft Comments. An edit whose comment is gone saves a new one.
func (m *Model) setDraft(d app.Draft) {
	rv := &m.rv
	at := func(i int) int {
		if i < 0 || i >= len(rv.draft.Comments) {
			return -1
		}
		if i < len(d.Comments) && app.SameComment(rv.draft.Comments[i], d.Comments[i]) {
			return i
		}
		return slices.IndexFunc(d.Comments, func(c app.DraftComment) bool { return app.SameComment(rv.draft.Comments[i], c) })
	}
	rv.edit = at(rv.edit)
	if i := at(rv.sel); i >= 0 {
		rv.sel = i
	}
	rv.draft, rv.sel = d, clamp(rv.sel, 0, max(0, len(d.Comments)-1))
}

// moveDraft puts the Draft, and a comment being typed, on the lines of the
// Review now on screen.
func (m *Model) moveDraft() {
	if m.reviewWT.Head != m.wt.Head {
		m.disarm() // a first Y was for the version that just left the screen
	}
	m.reviewWT = m.wt
	if m.IsCommit() || m.review == nil {
		return
	}
	m.syncDraft()
	rv := &m.rv
	was := rv.draft.Lost()
	m.saveDraft()
	if n := rv.draft.Lost() - was; n > 0 {
		m.note = strings.TrimPrefix(fmt.Sprintf("%s · %d Draft %s lost in the push: see P", m.note, n, plural(n, "Comment")), " · ")
	}
	if rv.phase != composing && rv.phase != suggesting {
		return
	}
	one, _ := app.Reanchor(m.repo, m.reviewWT, app.Draft{Comments: []app.DraftComment{rv.target}})
	if rv.target = one.Comments[0]; !rv.target.Lost || rv.fromReview {
		return
	}
	// There is no line left to type under: keep what was typed.
	text := rv.in.text
	typed := rv.edit >= 0 || rv.target.Suggestion != nil || strings.TrimSpace(text) != "" && text != strings.Join(rv.target.Text, "\n")
	if rv.phase == suggesting {
		rv.target.Suggestion = &text
	} else {
		rv.target.Body = text
	}
	rv.phase, m.note = reading, "The line you were writing on changed"
	if typed {
		m.note += ": P holds what you wrote"
		m.putDraft()
	}
}

// putDraft puts the comment just written into the Draft.
func (m *Model) putDraft() {
	rv := &m.rv
	cs := slices.Clone(rv.draft.Comments)
	if rv.edit >= 0 {
		cs[rv.edit] = rv.target
	} else {
		cs = append(cs, rv.target)
	}
	rv.draft.Comments = cs
	m.saveDraft()
}

// selection is the inclusive line range being selected.
func (m *Model) selection() (lo, hi int) {
	cur := m.cursorAt().line
	return min(m.rv.anchor, cur), max(m.rv.anchor, cur)
}

// targetFor builds the comment target for lines lo..hi of the current Change.
func (m *Model) targetFor(lo, hi int) (app.DraftComment, bool) {
	d, ok := app.TargetFor(m.change(), lo, hi)
	d.Head, d.Base = m.reviewWT.Head, m.reviewWT.Base
	return d, ok
}

type draftKey struct {
	side string
	line int
}

func (m *Model) draftIndex(file string) (map[draftKey][]int, bool) {
	editingInline := (m.rv.phase == composing || m.rv.phase == suggesting) && !m.rv.fromReview && m.rv.target.Path == file
	var idx map[draftKey][]int
	for i := range m.rv.draft.Comments {
		dc := m.rv.draft.Comments[i]
		if dc.Path != file || dc.Lost {
			continue
		}
		if idx == nil {
			idx = make(map[draftKey][]int)
		}
		k := draftKey{dc.Side, dc.Line}
		idx[k] = append(idx[k], i)
	}
	return idx, idx != nil || editingInline
}

// draftRows are the rows shown under line i of c: its drafts, and the editor
// when a comment or suggestion is being composed there.
func (m *Model) draftRows(c *analysis.Change, i int, byPos map[draftKey][]int) (out []string, idx []int) {
	w := panelInnerW(m.rightW())
	editingInline := (m.rv.phase == composing || m.rv.phase == suggesting) && !m.rv.fromReview
	l := c.Lines[i]
	if byPos != nil {
		if l.Old > 0 {
			for _, k := range byPos[draftKey{"LEFT", l.Old}] {
				if editingInline && m.rv.edit == k {
					continue
				}
				for _, row := range draftLines(m.rv.draft.Comments[k], w) {
					out, idx = append(out, row), append(idx, k)
				}
			}
		}
		if l.New > 0 {
			for _, k := range byPos[draftKey{"RIGHT", l.New}] {
				if editingInline && m.rv.edit == k {
					continue
				}
				for _, row := range draftLines(m.rv.draft.Comments[k], w) {
					out, idx = append(out, row), append(idx, k)
				}
			}
		}
	}
	if !editingInline || m.rv.target.Path != c.File ||
		app.NumOn(l, m.rv.target.Side) != m.rv.target.Line {
		return
	}
	switch m.rv.phase {
	case suggesting:
		out = append(out, accent.Render("      ┌ suggest replacement")+dim.Render(" (enter next · ctrl+j newline · esc cancel)"))
		idx = append(idx, -1)
		for _, sl := range m.rv.in.viewLines(max(12, w-12)) {
			out = append(out, dim.Render("      │ ")+addSty.Render("+ ")+sl)
			idx = append(idx, -1)
		}
		out = append(out, dim.Render("      └"))
		idx = append(idx, -1)
	case composing:
		if m.rv.target.Suggestion != nil {
			for _, pl := range suggestionPreviewLines(*m.rv.target.Suggestion, w) {
				out, idx = append(out, pl), append(idx, -1)
			}
			label := accent.Render("      ✎ note: ")
			if strings.Contains(m.rv.in.text, "\n") {
				out, idx = append(out, label), append(idx, -1)
				for _, sl := range m.rv.in.viewLines(max(12, w-8)) {
					out, idx = append(out, "        "+sl), append(idx, -1)
				}
			} else {
				out = append(out, label+m.rv.in.viewWidth(max(12, w-ansi.StringWidth(label))))
				idx = append(idx, -1)
			}
		} else if strings.Contains(m.rv.in.text, "\n") {
			for li, sl := range m.rv.in.viewLines(max(12, w-8)) {
				if li == 0 {
					out, idx = append(out, dim.Render("      ✎ ")+sl), append(idx, -1)
				} else {
					out, idx = append(out, "        "+sl), append(idx, -1)
				}
			}
		} else {
			out, idx = append(out, dim.Render("      ✎ ")+m.rv.in.viewWidth(max(12, w-8))), append(idx, -1)
		}
	}
	return
}

func suggestionPreviewLines(code string, w int) []string {
	if code == "" {
		return []string{dim.Render("        (delete selected lines)")}
	}
	trimmed := strings.TrimSuffix(visible(code), "\n")
	lines := strings.Split(trimmed, "\n")
	maxCodeW := max(12, w-12)
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, dim.Render("      │ ")+addSty.Render("+ "+ansi.Truncate(l, maxCodeW, "…")))
	}
	return out
}

func draftLines(d app.DraftComment, w int) []string {
	kind := "draft"
	if d.Suggestion != nil {
		kind = "suggestion"
	}
	prefix := accent.Render("      ✎ "+kind) + dim.Render(": ")
	prefixW := ansi.StringWidth(prefix)
	bodyW := max(12, w-prefixW)
	indent := strings.Repeat(" ", prefixW)
	var rows []string
	if strings.TrimSpace(d.Body) != "" {
		for pi, para := range strings.Split(visible(d.Body), "\n") {
			wrapped := strings.Split(ansi.Wrap(para, bodyW, ""), "\n")
			for wi, l := range wrapped {
				if pi == 0 && wi == 0 {
					rows = append(rows, prefix+l)
				} else {
					rows = append(rows, indent+l)
				}
			}
		}
	}
	if len(rows) == 0 {
		rows = append(rows, accent.Render("      ✎ "+kind))
	}
	if d.Suggestion != nil {
		rows = append(rows, suggestionPreviewLines(*d.Suggestion, w)...)
	}
	return rows
}

// reviewUpdate is Update's hook for Draft Comments, Suggestions, and the submit flow.
func (m *Model) reviewUpdate(msg tea.Msg) (tea.Cmd, bool) {
	if m.repo == nil {
		return nil, false
	}
	if msg, ok := msg.(actedMsg); ok { // whatever is on screen by now
		return m.acted(msg), true
	}
	if m.IsCommit() {
		if k, ok := msg.(tea.KeyPressMsg); ok {
			switch k.String() {
			case "c", "S", "v", "P":
				m.note = "read-only commit view: Draft Comments and Suggestions apply to PRs"
				return nil, true
			}
		}
		return nil, false
	}
	m.syncDraft()
	rv := &m.rv
	switch msg := msg.(type) {
	case submittedMsg:
		if msg.key != rv.key { // app.Submit cleared that PR's Draft already
			return nil, true
		}
		if msg.err != nil {
			rv.phase, rv.err = reviewing, msg.err
			return nil, true
		}
		rv.phase, rv.err, rv.note = reading, nil, "Review submitted."+msg.note
		m.setDraft(rv.draft.Without(msg.sent))
		m.saveDraft()
		return m.loadThreads(), true
	case tea.PasteMsg:
		if rv.phase == composing || rv.phase == suggesting || rv.phase == summarising {
			rv.in.insert(msg.Content)
			return nil, true
		}
	case tea.KeyPressMsg:
		rv.note = ""
		rv.err = nil
		k := msg.String()
		if (k == "ctrl+c" || k == "esc" && rv.phase != summarising) && m.typed() && !m.twice(k, dropsWords) {
			return nil, true
		}
		if k == "ctrl+c" {
			return nil, false
		}
		switch rv.phase {
		case reading, selecting:
			return m.readingKey(k)
		case suggesting:
			submit, cancel := rv.in.key(msg)
			switch {
			case cancel:
				rv.phase, rv.err, rv.fromReview = m.afterCompose(), nil, false
			case submit:
				code := rv.in.text
				rv.target.Suggestion = &code
				if rv.fromReview && rv.edit >= 0 {
					m.putDraft()
					rv.phase, rv.fromReview = reviewing, false
					return nil, true
				}
				rv.in = input{on: true, text: rv.target.Body, was: rv.target.Body, multi: true, allowEmpty: true}
				rv.phase = composing
			}
			return nil, true
		case composing:
			submit, cancel := rv.in.key(msg)
			switch {
			case cancel:
				rv.phase, rv.err, rv.fromReview = m.afterCompose(), nil, false
			case submit:
				rv.target.Body = rv.in.text
				if rv.edit >= 0 && rv.target.Suggestion == nil {
					rv.target.Suggestion = rv.draft.Comments[rv.edit].Suggestion
				}
				m.putDraft()
				rv.phase, rv.fromReview = m.afterCompose(), false
				return nil, true
			}
			return nil, true
		case reviewing:
			return m.reviewingKey(k)
		case choosing:
			ev := map[string]string{"a": "APPROVE", "r": "REQUEST_CHANGES", "c": "COMMENT"}[k]
			switch {
			case k == "esc":
				rv.phase = reviewing
			case ev != "":
				rv.event, rv.phase, rv.in, rv.err = ev, summarising, input{on: true, text: rv.draft.Summary, was: rv.draft.Summary, multi: true}, nil
			}
			return nil, true
		case summarising:
			return m.summaryKey(msg)
		case submitting:
			return nil, true
		}
	}
	return nil, false
}

const dropsWords = "throws away what you typed"

// typed reports whether leaving the comment, suggestion or summary being
// written would lose something. A suggestion's code is typed before its note.
func (m *Model) typed() bool {
	rv := &m.rv
	switch rv.phase {
	case composing:
		if s := rv.target.Suggestion; s != nil && (rv.edit < 0 || rv.draft.Comments[rv.edit].Suggestion != s) {
			return true
		}
	case suggesting, summarising:
	default:
		return false
	}
	return rv.in.typed()
}

func (m *Model) afterCompose() phase {
	if m.rv.fromReview {
		return reviewing
	}
	return reading
}

// acted ends a Y or M. The PR on screen may be another one by now, or have
// Draft Comments the Reviewer wrote while GitHub was answering: those stay.
func (m *Model) acted(msg actedMsg) tea.Cmd {
	rv := &m.rv
	delete(m.acting, msg.key)
	m.disarm()
	if msg.key != rv.key || m.screen == inboxScreen {
		// app.Submit took what was sent out of the file, but a comment written
		// after that, before the Reviewer left the PR, saved it all again.
		if msg.sent != nil && msg.path != "" {
			if _, err := app.UpdateDraft(msg.path, func(d app.Draft) app.Draft { return d.Without(*msg.sent) }); err != nil && msg.err == nil {
				msg.err = err
			}
		}
		m.note = msg.note
		if msg.err != nil {
			m.note = msg.key + ": " + msg.err.Error()
		}
		return nil
	}
	if msg.sent != nil {
		m.setDraft(rv.draft.Without(*msg.sent))
		m.saveDraft()
	}
	if msg.err != nil {
		rv.err = msg.err
		return nil
	}
	rv.note = msg.note
	return tea.Batch(m.loadThreads(), m.loadStatus())
}

// busyActing notes that GitHub has yet to answer an earlier Y or M on this PR.
func (m *Model) busyActing() bool {
	m.syncDraft()
	verb := m.acting[m.rv.key]
	if verb != "" {
		m.note = verb + ": wait for GitHub's answer first"
	}
	return verb != ""
}

// startActing has nothing else sent for this PR until acted.
func (m *Model) startActing(verb string) (key string) {
	if m.acting == nil {
		m.acting = map[string]string{}
	}
	m.acting[m.rv.key] = verb
	return m.rv.key
}

// leaveActing asks for k twice when quitting now could stop an approval
// halfway, with a Review started on GitHub and never submitted.
func (m *Model) leaveActing(k string) bool {
	if len(m.acting) == 0 || m.twice(k, "quits before GitHub has answered your approval") {
		return true
	}
	m.note = m.armedNote // the inbox shows only notes
	return false
}

// approve approves the PR on GitHub, with the pending Review, on Y twice.
func (m *Model) approve() tea.Cmd {
	verb := fmt.Sprintf("Approving #%d", m.pr.Number)
	switch {
	case m.busyActing():
		return nil
	case m.IsCommit():
		m.note = "read-only commit view: there is no PR to approve"
		return nil
	case m.pr.ViewerDidAuthor:
		m.note = "GitHub does not let the author approve their own PR"
		return nil
	case !m.draftReady() || m.showSummary():
		return nil
	case !m.twice("Y", fmt.Sprintf("approves #%d%s", m.pr.Number, m.withDrafts())):
		return m.loadStatus()
	}
	key, path := m.startActing(verb), m.rv.path
	r, pr, d, had := m.repo, m.shownPR(), m.rv.draft, m.outcomes()
	return func() tea.Msg {
		note, err := app.Submit(r, pr, "APPROVE", d.Summary, d, had)
		msg := actedMsg{key: key, path: path, note: fmt.Sprintf("Approved #%d%s", pr.Number, note), err: err}
		if err == nil {
			msg.sent = &d
		}
		return msg
	}
}

// merge approves the PR (unless the Reviewer wrote it) and merges it, on M
// twice.
func (m *Model) merge() tea.Cmd {
	if m.IsCommit() {
		m.note = "read-only commit view: there is no PR to merge"
		return nil
	}
	if m.busyActing() {
		return nil
	}
	if !m.draftReady() || m.showSummary() {
		return nil
	}
	verb := fmt.Sprintf("Merging #%d", m.pr.Number)
	what := fmt.Sprintf("approves and merges #%d%s", m.pr.Number, m.withDrafts())
	if m.pr.ViewerDidAuthor {
		// No approval carries the pending Review, so it would stay behind.
		if n := len(m.rv.draft.Comments); n > 0 {
			m.note = fmt.Sprintf("submit your %d Draft %s with P first", n, plural(n, "Comment"))
			return nil
		}
		what = fmt.Sprintf("merges #%d", m.pr.Number)
	}
	if !m.twice("M", what) {
		return m.loadStatus()
	}
	key, path := m.startActing(verb), m.rv.path
	r, pr, d, had := m.repo, m.shownPR(), m.rv.draft, m.outcomes()
	return func() tea.Msg {
		approved, note, err := app.Merge(r, pr, d, had)
		if err != nil {
			err = fmt.Errorf("%w%s", err, note)
			if approved {
				err = fmt.Errorf("Approved #%d, but not merged: %w", pr.Number, err)
			}
		}
		msg := actedMsg{key: key, path: path, note: fmt.Sprintf("Merged #%d%s", pr.Number, note), err: err}
		if approved {
			msg.sent = &d
		}
		return msg
	}
}

// draftReady brings the Draft up to date before it goes to GitHub, or another
// r3 could post the same comments again. When that changed it, a key pressed
// once asks again.
func (m *Model) draftReady() bool {
	if m.reviewWT.Head == "" {
		m.note = "the diff has not loaded yet"
		return false
	}
	m.rv.err = nil
	if m.saveDraft() {
		m.disarm()
	}
	if m.rv.err == nil {
		m.rv.err = m.rv.draft.Ready(m.reviewWT.Head)
	}
	return m.rv.err == nil
}

// shownPR is the PR at the head on screen, the one the Reviewer read: GitHub
// can have a newer one.
func (m *Model) shownPR() github.PR {
	pr := m.pr
	pr.HeadSHA = m.reviewWT.Head
	return pr
}

// showSummary opens the pending Review if it has a summary, which Y and M would
// post unseen: it may be old, or written for another verdict.
func (m *Model) showSummary() bool {
	if strings.TrimSpace(m.rv.draft.Summary) == "" {
		return false
	}
	m.disarm()
	m.openReview()
	m.note = "This Review has a summary: read it, then s submits it"
	return true
}

// withDrafts names the pending Review's Draft Comments an approval carries.
func (m *Model) withDrafts() string {
	if n := len(m.rv.draft.Comments); n > 0 {
		return fmt.Sprintf(" with %d Draft %s", n, plural(n, "Comment"))
	}
	return ""
}

// openReview shows the pending Review, where s submits it.
func (m *Model) openReview() {
	m.rv.phase, m.rv.sel, m.rv.top, m.rv.err, m.rv.fromReview = reviewing, 0, 0, nil, false
	m.saveDraft()
}

func (m *Model) readingKey(k string) (tea.Cmd, bool) {
	rv := &m.rv
	if m.review == nil || len(m.review.Themes) == 0 {
		return nil, false
	}
	if k == "P" {
		m.openReview()
		return nil, true
	}
	// Pressing c or S while focused on a Change in the sidebar enters code and acts immediately.
	if m.nav.focus == onChange && (k == "c" || k == "S") && len(m.change().Lines) > 0 {
		m.nav.focus = inCode
	}
	if m.nav.focus != inCode || m.th.reply.on || len(m.change().Lines) == 0 {
		return nil, false
	}
	switch {
	case rv.phase == selecting && k == "esc":
		rv.phase = reading
	case rv.phase == reading && k == "v":
		rv.anchor, rv.phase = m.cursorAt().line, selecting
	case k == "c":
		at := m.cursorAt()
		if rv.phase == reading && at.draft >= 0 && at.draft < len(rv.draft.Comments) {
			d := rv.draft.Comments[at.draft]
			rv.target, rv.edit, rv.fromReview = d, at.draft, false
			rv.in = input{on: true, text: d.Body, was: d.Body, multi: true, allowEmpty: d.Suggestion != nil}
			rv.phase, rv.err = composing, nil
			return nil, true
		}
		lo, hi := at.line, at.line
		if rv.phase == selecting {
			lo, hi = m.selection()
		}
		t, ok := m.targetFor(lo, hi)
		if !ok {
			rv.err = fmt.Errorf("no line to comment on here")
			if lo != hi {
				rv.err = fmt.Errorf("a range must start and end on lines of the diff, and cannot cross a hunk break")
			}
			return nil, true
		}
		rv.target, rv.edit, rv.fromReview, rv.in, rv.phase, rv.err = t, -1, false, input{on: true, multi: true}, composing, nil
	case k == "S":
		at := m.cursorAt()
		if rv.phase == reading && at.draft >= 0 && at.draft < len(rv.draft.Comments) {
			d := rv.draft.Comments[at.draft]
			if d.Side != "RIGHT" {
				rv.err = fmt.Errorf("suggestions only apply to added or context (RIGHT) lines")
				return nil, true
			}
			orig := ""
			if d.Suggestion != nil {
				orig = *d.Suggestion
			}
			rv.target, rv.edit, rv.fromReview = d, at.draft, false
			rv.in = input{on: true, text: orig, was: orig, multi: true, allowEmpty: true}
			rv.phase, rv.err = suggesting, nil
			return nil, true
		}
		lo, hi := at.line, at.line
		if rv.phase == selecting {
			lo, hi = m.selection()
		}
		t, orig, errMsg := app.SuggestionTarget(m.change(), lo, hi)
		if errMsg != "" {
			rv.err = fmt.Errorf("%s", errMsg)
			return nil, true
		}
		t.Head, t.Base = m.reviewWT.Head, m.reviewWT.Base
		rv.target, rv.edit, rv.fromReview = t, -1, false
		rv.in = input{on: true, text: orig, was: orig, multi: true, allowEmpty: true}
		rv.phase, rv.err = suggesting, nil
	case rv.phase == reading && k == "X":
		if at := m.cursorAt(); at.draft >= 0 && at.draft < len(rv.draft.Comments) {
			if !m.twice("X", "deletes this Draft Comment") {
				return nil, true
			}
			rv.draft.Comments = slices.Delete(slices.Clone(rv.draft.Comments), at.draft, at.draft+1)
			rv.note = "Draft deleted."
			m.saveDraft()
			return nil, true
		}
		return nil, false
	default:
		return nil, false
	}
	return nil, true
}

func (m *Model) reviewingKey(k string) (tea.Cmd, bool) {
	rv := &m.rv
	m.note = ""
	n := len(rv.draft.Comments)
	switch k {
	case "esc", "q", "h":
		rv.phase, rv.err = reading, nil
	case "j", "down":
		rv.sel = clamp(rv.sel+1, 0, max(0, n-1))
	case "k", "up":
		rv.sel = clamp(rv.sel-1, 0, max(0, n-1))
	case "e", "enter":
		if n > 0 {
			d := rv.draft.Comments[rv.sel]
			rv.target, rv.edit, rv.fromReview = d, rv.sel, true
			rv.in = input{on: true, text: d.Body, was: d.Body, multi: true, allowEmpty: d.Suggestion != nil}
			rv.phase = composing
		}
	case "S":
		if n > 0 {
			d := rv.draft.Comments[rv.sel]
			if d.Side != "RIGHT" {
				rv.err = fmt.Errorf("suggestions only apply to added or context (RIGHT) lines")
				return nil, true
			}
			orig := ""
			if d.Suggestion != nil {
				orig = *d.Suggestion
			}
			rv.target, rv.edit, rv.fromReview = d, rv.sel, true
			rv.in = input{on: true, text: orig, was: orig, multi: true, allowEmpty: true}
			rv.phase, rv.err = suggesting, nil
		}
	case "x":
		if n > 0 && m.twice("x", "deletes this Draft Comment") {
			rv.draft.Comments = slices.Delete(slices.Clone(rv.draft.Comments), rv.sel, rv.sel+1)
			m.saveDraft()
			return nil, true
		}
	case "o":
		return m.openEditor(), true
	case "m":
		if n > 0 && rv.draft.Comments[rv.sel].Lost {
			m.setDraft(rv.draft.ToSummary(rv.sel))
			m.saveDraft()
		}
	case "s":
		if !m.busyActing() && m.draftReady() {
			rv.phase, rv.err = choosing, nil
		}
	}
	return nil, true
}

func (m *Model) summaryKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	rv := &m.rv
	if msg.String() == "enter" {
		body := strings.TrimSpace(rv.in.text)
		if body == "" && rv.event != "APPROVE" {
			rv.err = fmt.Errorf("GitHub requires a summary to request changes or comment")
			return nil, true
		}
		rv.err = nil
		if rv.draft.Summary = rv.in.text; m.saveDraft() || rv.err != nil {
			rv.phase, m.note = reviewing, "Another r3 changed this pending Review: read it, then submit it."
			return nil, true
		}
		rv.phase = submitting
		key, r, pr, event, d, had := rv.key, m.repo, m.shownPR(), rv.event, rv.draft, m.outcomes()
		return func() tea.Msg {
			note, err := app.Submit(r, pr, event, body, d, had)
			return submittedMsg{key, note, d, err}
		}, true
	}
	if _, cancel := rv.in.key(msg); cancel {
		rv.draft.Summary = rv.in.text
		rv.phase, rv.err = choosing, nil
		m.saveDraft()
		return nil, true
	}
	return nil, true
}

// reviewStatus replaces the status line while a Draft Comment or Suggestion is in progress.
func (m *Model) reviewStatus() string {
	rv := &m.rv
	switch {
	case rv.err != nil:
		return delSty.Render(" " + visible(rv.err.Error()))
	case rv.note != "":
		return dim.Render(" " + rv.note)
	case rv.phase == selecting:
		return keycap("j/k", "Extend") + keycap("c", "Comment") + keycap("S", "Suggest") + keycap("esc", "Cancel")
	case rv.phase == suggesting:
		return keycap("enter", "Next") + keycap("ctrl+j", "Newline") + keycap("esc", "Cancel")
	case rv.phase == composing:
		if rv.target.Suggestion != nil {
			return keycap("enter", "Save suggestion") + keycap("ctrl+j", "Newline") + keycap("esc", "Cancel")
		}
		return keycap("enter", "Save comment") + keycap("ctrl+j", "Newline") + keycap("esc", "Cancel")
	case m.acting[rv.key] != "" && m.note == "":
		return dim.Render(" " + m.spinFrame() + " " + m.acting[rv.key] + "…")
	}
	return ""
}
