package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/store"
)

type runState int

const (
	running runState = iota
	done
	failed
)

// run is one Insight on one scope. Runs stay in insightState.runs for the
// session, so Findings are still there when the Reviewer comes back.
type run struct {
	def    agent.InsightDef
	sc     agent.Scope
	q      string // the Ask question
	state  runState
	fs     []agent.Finding
	err    error
	cancel context.CancelFunc
	task   string        // def.TaskKey() of the prompt an LLM run was given
	kind   agent.Backend // LLM or Ask for a claude run, even of a Lint Insight; else see command.go
	note   string        // why a command run has nothing to show
	out    []string      // streamed output of a tests run
	bench  agent.BenchOutcome
}

// insightState is the Insight drawer: see insight.go. wide widens the scope
// of the selection: 0 the Change, 1 its Theme, 2 the whole PR.
type insightState struct {
	open     bool
	wide     int
	runs     []*run
	sel      int // selected Finding of the scope on show
	page     findingPage
	ask      input
	tried    map[string]bool             // cache entries already looked for
	consent  *consentAsk                 // set while the drawer asks to run the PR's code
	benches  map[string][]agent.BenchCmd // matching benchmarks by scope
	looked   []app.Origin                // the Findings the Reviewer selected or opened
	lookPath map[string]bool             // cached exec.LookPath hits keyed by name+"\x00"+PATH
}

type findingPage struct {
	finding       agent.Finding
	offset, limit int
}

type insightMsg struct {
	r   *run
	fs  []agent.Finding
	err error
}

// insightKeys are the table's Insight entries: key 1.. runs Insights[0]...
func insightKeys() []keyDef {
	ks := []keyDef{
		{"space", "insights", "open or close the Insight drawer for the selection", (*Model).toggleDrawer},
		{"w", "widen insight scope", "drawer scope: the Change, its Code Area, the whole PR", (*Model).widen},
		{"]", "next finding", "select the next Finding and jump to its line", func(m *Model) tea.Cmd { m.stepFinding(1); return nil }},
		{"[", "previous finding", "select the previous Finding and jump to its line", func(m *Model) tea.Cmd { m.stepFinding(-1); return nil }},
		{"ctrl+x", "cancel insights", "stop every running Insight, including Bench's two runs", func(m *Model) tea.Cmd { m.cancelInsights(); return nil }},
	}
	for i, d := range agent.Insights {
		ks = append(ks, keyDef{fmt.Sprint(i + 1), strings.ToLower(d.Name), "run the " + d.Name + " Insight on the selection", func(m *Model) tea.Cmd { return m.runInsight(i) }})
	}
	return ks
}

func (m *Model) prepareScope(sc agent.Scope) {
	m.loadCached(sc)
	if m.wt.Path != "" {
		_ = m.benchPlan(sc)
	}
	if sc.Kind == agent.PRScope {
		m.cachedReviews()
	}
}

func (m *Model) toggleDrawer() tea.Cmd {
	m.ins.open = !m.ins.open
	m.ins.page = findingPage{}
	return nil
}

func (m *Model) widen() tea.Cmd {
	if m.nav.focus == onTheme && m.ins.wide == 0 {
		m.ins.wide = int(agent.PRScope)
	} else {
		m.ins.wide = (m.ins.wide + 1) % 3
	}
	return nil
}

func (m *Model) hasCLI(name string) bool {
	key := name + "\x00" + os.Getenv("PATH")
	if ok, cached := m.ins.lookPath[key]; cached {
		return ok
	}
	_, err := exec.LookPath(name)
	ok := err == nil
	if m.ins.lookPath == nil {
		m.ins.lookPath = map[string]bool{}
	}
	m.ins.lookPath[key] = ok
	return ok
}

// insightOff is why LLM-backed Insights cannot run, or "". Command-backed
// ones (linters, Tests) need no LLM and run regardless.
func (m *Model) insightOff() string {
	if m.llm.opts.NoLLM {
		return "LLM Insights off (--no-llm)"
	}
	if p := agent.Provider(m.modelSpec()); strings.HasSuffix(p.Wire, "-cli") {
		if !m.hasCLI(p.Name) {
			return "LLM Insights off: " + p.Name + " is not installed"
		}
	}
	return ""
}

// llmOff is why d's LLM half cannot run, or "".
func (m *Model) llmOff(d agent.InsightDef) string {
	return m.llmOffWith(d, m.insightOff())
}

func (m *Model) llmOffWith(d agent.InsightDef, off string) string {
	if off != "" {
		return off
	}
	if p := agent.Provider(m.modelSpec()); d.NeedsRepo && !p.Repo {
		return fmt.Sprintf("%s needs claude or codex to read the repository (current: %s)", d.Name, p.Name)
	}
	return m.modelNeedsWorktree()
}

func (m *Model) areaScope() agent.Scope {
	t := m.review.Themes[m.nav.theme]
	s := agent.Scope{Kind: agent.ThemeScope, Label: "Code Area: " + t.Title}
	for _, id := range t.ChangeIDs {
		s.Changes = append(s.Changes, m.review.Changes[id])
	}
	return s
}

// scope is the selection the drawer is about.
func (m *Model) scope() agent.Scope {
	kind := agent.ScopeKind(m.ins.wide)
	if m.nav.focus == onTheme {
		kind = max(kind, agent.ThemeScope)
	}
	switch kind {
	case agent.ChangeScope:
		c := m.change()
		return agent.Scope{Kind: kind, Label: "Change: " + c.Symbol, Changes: []*analysis.Change{c}}
	case agent.ThemeScope:
		return m.areaScope()
	}
	s := agent.Scope{Kind: kind, Label: "whole PR"}
	for _, t := range m.review.Themes {
		if !t.Noise {
			for _, id := range t.ChangeIDs {
				s.Changes = append(s.Changes, m.review.Changes[id])
			}
		}
	}
	return s
}

func (m *Model) runInsight(i int) tea.Cmd {
	m.ins.open = true
	d, sc := agent.Insights[i], m.scope()
	m.prepareScope(sc)
	if sc.Kind > d.Widest {
		m.note = d.Name + " needs a narrower scope: press w"
		return nil
	}
	off := m.llmOff(d)
	if d.Backend == agent.Ask {
		if off != "" {
			m.note = off
			return nil
		}
		m.ins.ask = input{on: true}
		return nil
	}
	if why := m.noWorktree(); why != "" && d.Backend.Command() {
		m.note = why
		return nil
	}
	cmd, llm := m.commandInsight(d, sc)
	if llm {
		if off != "" {
			m.note = off
		} else {
			cmd = tea.Batch(m.startRun(d, sc, ""), cmd)
		}
	}
	return cmd
}

func (m *Model) startRun(d agent.InsightDef, sc agent.Scope, q string) tea.Cmd {
	m.loadCached(sc)
	d = app.WithPrompt(d)
	task := d.TaskKey(q)
	for i, r := range m.ins.runs {
		if r.def.Name == d.Name && r.sc.Key() == sc.Key() && r.q == q && r.task == task && !r.kind.Command() {
			if r.state == failed {
				m.ins.runs = append(m.ins.runs[:i], m.ins.runs[i+1:]...)
				break
			}
			m.note = d.Name + " is already " + map[runState]string{running: "running", done: "shown"}[r.state]
			return nil
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{def: d, sc: sc, q: q, task: task, cancel: cancel}
	if d.Backend == agent.Ask {
		r.kind = agent.Ask
	}
	m.ins.runs = append(m.ins.runs, r)
	m.ins.sel = 0
	job := agent.InsightJob(d, sc, agent.Context{
		Repo: m.repo.Owner + "/" + m.repo.Name, Title: m.pr.Title, Body: m.pr.Body,
		Dir: m.wt.Path, Model: m.modelSpec(), Effort: m.llm.opts.Effort,
	}, q)
	base := 0
	if len(sc.Changes) > 0 {
		base = firstNew(sc.Changes[0])
	}
	path := m.insightPath(d, sc, task)
	return func() tea.Msg {
		var res agent.InsightResult
		err := agent.Run(ctx, job, &res)
		res.Findings = agent.Anchor(job.Dir, res.Findings)
		if err == nil && path != "" {
			store.WriteJSON(path, cached{base, stamp(d, res.Findings)}) // the cache is an optimisation: a failed write costs a rerun
		}
		return insightMsg{r, res.Findings, err}
	}
}

func stamp(d agent.InsightDef, fs []agent.Finding) []agent.Finding {
	out := fs[:0:0]
	for _, f := range fs {
		if f.Text = strings.TrimSpace(f.Text); f.Text != "" {
			f.Insight = d.Name
			out = append(out, f)
		}
	}
	return out
}

// insightUpdate is Update's hook: it claims finished runs and the keys typed
// into the Ask prompt.
func (m *Model) insightUpdate(msg tea.Msg) (tea.Cmd, bool) {
	if cmd, ok := m.commandUpdate(msg); ok {
		return cmd, true
	}
	switch msg := msg.(type) {
	case insightMsg:
		r := msg.r
		if r.cancel != nil {
			r.cancel()
			r.cancel = nil
		}
		switch {
		case errors.Is(msg.err, context.Canceled):
			return nil, true
		case errors.Is(msg.err, agent.ErrNoClaude):
			r.state, r.err = failed, errors.New("claude is not installed")
		case msg.err != nil:
			r.state, r.err = failed, msg.err
		default:
			r.state, r.fs = done, stamp(r.def, msg.fs)
		}
		return nil, true
	case tea.PasteMsg:
		if m.ins.ask.on {
			m.ins.ask.insert(msg.Content)
			return nil, true
		}
	case tea.KeyPressMsg:
		if !m.ins.ask.on || msg.String() == "ctrl+c" {
			return nil, false
		}
		submit, cancel := m.ins.ask.key(msg)
		switch {
		case cancel:
			m.ins.ask = input{}
		case submit:
			q := strings.TrimSpace(m.ins.ask.text)
			m.ins.ask = input{}
			ask := slices.IndexFunc(agent.Insights, func(d agent.InsightDef) bool { return d.Backend == agent.Ask })
			return m.startRun(agent.Insights[ask], m.scope(), q), true
		}
		return nil, true
	}
	return nil, false
}

// cached is an Insight's cache file. Base is the head line the Change started
// at, so that Findings follow the Change when a force-push only moved it.
type cached struct {
	Base     int
	Findings []agent.Finding
}

func firstNew(c *analysis.Change) int {
	for _, l := range c.Lines {
		if l.New > 0 {
			return l.New
		}
	}
	return 0
}

var insightKeyReplacer = strings.NewReplacer(":", "-", "/", "-")

// insightPath is where d's result for sc, asked for with the prompt task
// identifies, is cached, or "" when it is not:
// ponytail: only single-Change runs are cached (by Change ID); Theme and PR
// runs stay in memory. Add a key over the Change IDs if reruns hurt.
func (m *Model) insightPath(d agent.InsightDef, sc agent.Scope, task string) string {
	if !d.Cacheable || sc.Kind != agent.ChangeScope {
		return ""
	}
	// Keyed by model and effort too: one model's Findings are not another's.
	who := insightKeyReplacer.Replace(m.modelSpec()+"-"+m.llm.opts.Effort) + "-" + task
	p, _ := store.Cache("insights", m.repo.Owner, m.repo.Name, d.Key, who, sc.Key()+".json")
	return p
}

// loadCached adds the cached results for the Change sc to the runs, once. It
// is called from the view, so returning to a Change shows them at once.
func (m *Model) loadCached(sc agent.Scope) {
	if sc.Kind != agent.ChangeScope || len(sc.Changes) == 0 {
		return
	}
	if m.ins.tried == nil {
		m.ins.tried = map[string]bool{}
	}
	c := sc.Changes[0]
	for _, d := range agent.Insights {
		if !d.Cacheable {
			continue
		}
		task := app.WithPrompt(d).TaskKey("")
		path := m.insightPath(d, sc, task)
		if path == "" || m.ins.tried[path] {
			continue
		}
		m.ins.tried[path] = true
		var cf cached
		if store.ReadJSON(path, &cf) != nil {
			continue
		}
		for i, f := range cf.Findings {
			if f.File == c.File && f.Line > 0 {
				cf.Findings[i].Line += firstNew(c) - cf.Base
			}
		}
		m.ins.runs = append(m.ins.runs, &run{def: d, sc: sc, task: task, state: done, fs: cf.Findings})
	}
}

// shown is the runs of sc, and the Findings of those that are done. A run whose
// prompt, or a skill it names, the Reviewer has since changed is left out.
func (m *Model) shown(sc agent.Scope) (rs []*run, fs []agent.Finding) {
	for _, r := range m.ins.runs {
		if r.sc.Key() == sc.Key() && (r.kind.Command() || r.task == app.WithPrompt(r.def).TaskKey(r.q)) {
			rs, fs = append(rs, r), append(fs, r.fs...)
		}
	}
	if sc.Kind == agent.PRScope {
		for _, r := range m.sessionRuns(sc) {
			rs, fs = append(rs, r), append(fs, r.fs...)
		}
	}
	return
}

func (m *Model) runningCount() (n int) {
	for _, r := range m.ins.runs {
		if r.state == running {
			n++
		}
	}
	return
}

// stepFinding selects the next or previous Finding and jumps to its line.
func (m *Model) stepFinding(d int) {
	if m.review == nil {
		return
	}
	sc := m.scope()
	m.prepareScope(sc)
	_, fs := m.shown(sc)
	if len(fs) == 0 {
		m.ins.open = true
		return
	}
	m.ins.sel = (clamp(m.ins.sel, 0, len(fs)-1) + d + len(fs)) % len(fs)
	m.look(fs[m.ins.sel])
	m.jumpFinding(sc, fs[m.ins.sel])
}

// originOf is the Origin of a Finding in the drawer: its text as it would be
// posted, before the Reviewer changes it.
func (m *Model) originOf(f agent.Finding) app.Origin {
	if id, ok := app.SessionOfFinding(f); ok {
		rv := m.ag.reviews[id]
		if i := slices.Index(rv.Findings, f); i >= 0 {
			return rv.Origin(i)
		}
	}
	f.Text = plainMarkup(f.Text)
	return app.Origin{Finding: f}
}

// look notes that the Reviewer selected or opened f.
func (m *Model) look(f agent.Finding) {
	if o := m.originOf(f); !slices.Contains(m.ins.looked, o) {
		m.ins.looked = append(m.ins.looked, o)
	}
}

// outcomes are what became of the PR's Findings since r3 opened it: those the
// Reviewer looked at, those the Insights found and those Edits were made from.
func (m *Model) outcomes() (out []app.FindingOutcome) {
	for _, o := range m.ins.looked {
		out = append(out, app.FindingOutcome{Origin: o, Did: app.Skipped})
	}
	for _, r := range m.ins.runs {
		for _, f := range r.fs {
			out = append(out, app.FindingOutcome{Origin: m.originOf(f), Did: app.Unseen})
		}
	}
	for _, e := range m.ed.list {
		switch {
		case e.origin == nil:
		case e.live():
			out = append(out, app.FindingOutcome{Origin: *e.origin, Did: app.Marked})
		case e.step == accepted, e.step == delivered && e.via == byCommit: // a Suggestion counts once a Review carries it
			out = append(out, app.FindingOutcome{Origin: *e.origin, Did: app.Fixed})
		}
	}
	return out
}

// jumpFinding moves the cursor to the diff line f is about, in the Change of
// sc that holds it. A Finding outside the diff (a caller elsewhere) stays in
// the drawer.
func (m *Model) jumpFinding(sc agent.Scope, f agent.Finding) {
	var best *analysis.Change
	bestLine, bestDist := -1, 1<<30
	for _, c := range sc.Changes {
		if c.File != f.File {
			continue
		}
		line, dist := -1, 1<<29
		for i, l := range c.Lines {
			if d := abs(l.New - f.Line); l.New > 0 && f.Line > 0 && d < dist {
				line, dist = i, d
			}
		}
		if best == nil || dist < bestDist {
			best, bestLine, bestDist = c, line, dist
		}
	}
	if best == nil {
		m.note = fmt.Sprintf("%s:%d is outside the diff", f.File, f.Line)
		return
	}
	for ti, t := range m.review.Themes {
		for ci, id := range t.ChangeIDs {
			if id == best.ID {
				m.ins.wide = int(sc.Kind) // keep the drawer on this scope
				m.jump(app.SearchHit{Theme: ti, Change: ci, Line: bestLine})
				return
			}
		}
	}
}

func abs(n int) int { return max(n, -n) }

func (m *Model) drawerH() int {
	if !m.ins.open || m.boxOverlay() || m.review == nil || len(m.review.Themes) == 0 {
		return 0
	}
	if m.drawerHeight > 0 {
		lo, hi := m.drawerBounds()
		return clamp(m.drawerHeight, lo, hi)
	}
	return min(10, m.h/3)
}

func (m *Model) drawerView(y int) string {
	h := m.drawerH()
	iw := panelInnerW(m.w)
	sc := m.scope()
	lines := []string{bold.Render("Insights") + dim.Render("  ·  "+sc.Label+"  ·  w widens · [ ] Findings · space closes")}
	off := m.insightOff()
	if off != "" {
		lines = append(lines, warn.Render(off))
	}
	switch {
	case m.ins.consent != nil:
		for _, cl := range m.consentLines() {
			lines = append(lines, strings.Split(ansi.Wrap(cl, iw, ""), "\n")...)
		}
	case m.ins.ask.on:
		lines = append(lines, "Ask: "+m.ins.ask.viewWidth(max(12, iw-5)))
	default:
		var menu []string
		for i, d := range agent.Insights {
			if d.Backend == agent.Bench && len(m.ins.benches[sc.Key()]) == 0 {
				continue
			}
			item := fmt.Sprintf("%d %s", i+1, d.Name)
			if sc.Kind > d.Widest || m.llmOffWith(d, off) != "" && (d.Backend == agent.LLM || d.Backend == agent.Ask) {
				item = dim.Render(item)
			}
			menu = append(menu, item)
		}
		lines = append(lines, strings.Join(menu, "   "))
	}
	rs, fs := m.shown(sc)
	for _, r := range rs {
		if r.kind.Command() {
			lines = append(lines, commandLines(r, m.spinFrame())...)
			continue
		}
		name := r.def.Name
		if r.q != "" {
			name += " " + visible(r.q)
		}
		switch {
		case r.state == running:
			lines = append(lines, dim.Render(m.spinFrame()+" "+name+" running"))
		case r.state == failed:
			for wl := range strings.SplitSeq(ansi.Wrap("✗ "+name+" failed: "+visible(r.err.Error()), iw, ""), "\n") {
				lines = append(lines, warn.Render(wl))
			}
		case len(r.fs) == 0:
			lines = append(lines, dim.Render("✓ "+name+": nothing to report"))
		}
	}
	ih := max(1, h-2)
	top := 0
	page := findingPage{}
	sel := clamp(m.ins.sel, 0, max(0, len(fs)-1))
	for i, f := range fs {
		start := len(lines)
		where := visible(f.File)
		if f.Line > 0 {
			where += fmt.Sprintf(":%d", f.Line)
		}
		prefix := accent.Render(f.Insight) + " " + dim.Render(where) + " "
		wrapped := strings.Split(lipgloss.Wrap(prefix+rich(f.Text, lipgloss.NewStyle()), max(1, iw-2), ""), "\n")
		lines = append(lines, cursor(i == sel, wrapped[0]))
		for _, line := range wrapped[1:] {
			lines = append(lines, "  "+line)
		}
		if i == sel && !m.ins.ask.on && m.ins.consent == nil {
			top = clamp(len(lines)-ih, 0, start)
			if len(wrapped) > ih {
				page = findingPage{finding: f, limit: len(wrapped) - ih}
				if f == m.ins.page.finding {
					page.offset = min(m.ins.page.offset, page.limit)
				}
				top += page.offset
			}
		}
	}
	if len(rs) == 0 {
		lines = append(lines, "", dim.Render("No Findings yet."))
	}
	drawerFocused := m.ins.ask.on || m.ins.consent != nil || m.mouse.drag == dragDrawerH
	m.ins.page = page
	title := "Insights"
	if page.limit > 0 {
		title += " · PgUp/PgDn scroll"
	}
	return m.renderPanel(paneDrawer, 0, y, title, sc.Label, lines[min(top, len(lines)):], m.w, h, drawerFocused, currentPalette.cardBG, scrollInfo{top: top, visible: ih, total: len(lines)})
}

// stopInsights cancels every run still going.
func (m *Model) stopInsights() {
	for _, r := range m.ins.runs {
		if r.cancel != nil {
			r.cancel()
		}
	}
}
