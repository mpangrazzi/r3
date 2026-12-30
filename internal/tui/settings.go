package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/app"
)

// settingsPanel is G's panel. It edits a copy of the Settings, with the
// session's model and effort and the prompts in effect, and applies it on
// close. The app.Prompts listed under them are files of their own, edited in
// $EDITOR and in effect at once.
type settingsPanel struct {
	s, was app.Settings
	sel    int // row: model, effort, goal, themes, then app.Prompts
	manual bool
	edit   input // on while the selected row's text is typed
}

const (
	modelRow = iota
	effortRow
	goalRow
	themesRow
	promptRows // the first of app.Prompts
)

var (
	modelPresets  = []string{"claude:sonnet", "claude:opus", "claude:haiku", "codex:default", "agy:default"}
	effortPresets = []string{"", "low", "medium", "high", "xhigh", "max"}
)

func (m *Model) openSettings() tea.Cmd {
	s := app.LoadSettings()
	prov, model := agent.SplitProviderModel(m.modelSpec())
	s.Model, s.Effort = prov+":"+model, m.llm.opts.Effort
	s.GoalPrompt = cmp.Or(s.GoalPrompt, agent.DefaultGoalPrompt)
	s.ThemesPrompt = cmp.Or(s.ThemesPrompt, agent.DefaultThemesPrompt)
	m.set = settingsPanel{s: s, was: s}
	m.ov, m.ovTop = settingsOverlay, 0
	return m.checkPromptSkills()
}

// field is the text the row edits.
func (p *settingsPanel) field(row int) *string {
	return []*string{&p.s.Model, &p.s.Effort, &p.s.GoalPrompt, &p.s.ThemesPrompt}[row]
}

func (m *Model) settingsKey(msg tea.KeyPressMsg) tea.Cmd {
	p := &m.set
	p.manual = false
	if k := msg.String(); k == "pgup" || k == "pgdown" {
		p.manual = true
		page := max(1, m.overlayRows()-1)
		if k == "pgup" {
			page = -page
		}
		m.ovTop = clamp(m.ovTop+page, 0, max(0, len(m.overlayLines())-m.overlayRows()))
		return nil
	}
	if p.edit.on {
		if submit, cancel := p.edit.key(msg); submit {
			*p.field(p.sel) = strings.TrimSpace(p.edit.text)
			p.edit = input{}
		} else if cancel {
			p.edit = input{}
		}
		return nil
	}
	if k := msg.String(); p.sel >= promptRows && (k == "enter" || k == "r") {
		return m.promptKey(k, app.Prompts[p.sel-promptRows])
	}
	switch msg.String() {
	case "j", "down":
		p.sel = min(p.sel+1, promptRows+len(app.Prompts)-1)
	case "k", "up":
		p.sel = max(p.sel-1, modelRow)
	case "l", "right", "h", "left":
		step := 1
		if k := msg.String(); k == "h" || k == "left" {
			step = -1
		}
		switch p.sel {
		case modelRow:
			p.s.Model = cycle(modelPresets, p.s.Model, step)
		case effortRow:
			p.s.Effort = cycle(effortPresets, p.s.Effort, step)
		}
	case "enter":
		if p.sel != effortRow {
			p.edit = input{on: true, text: *p.field(p.sel), multi: p.sel != modelRow}
		}
	case "r":
		to, f := []string{p.was.Model, "", agent.DefaultGoalPrompt, agent.DefaultThemesPrompt}[p.sel], p.field(p.sel)
		if p.sel < goalRow || *f != to && m.twice("r", "drops your text and goes back to the default") {
			*f = to
		}
	case "esc", "q", "G":
		m.ov = noOverlay
		if err := app.DropDefaultPrompts(); err != nil {
			m.note = err.Error()
		}
		return m.applySettings()
	}
	return nil
}

// promptKey edits or resets pr, one of app.Prompts.
func (m *Model) promptKey(k string, pr app.Prompt) tea.Cmd {
	switch {
	case k == "enter" && len(editorCommand()) == 0:
		m.note = "set $EDITOR to edit the " + pr.Name + " prompt" // without making a file nobody can open
	case k == "enter":
		return m.editInEditor(pr.File())
	case pr.Text() == pr.Default:
		m.note = pr.Name + " is the default already"
	case m.twice("r", "deletes your "+pr.Name+" prompt and goes back to the default"):
		if err := pr.Reset(); err != nil {
			m.note = err.Error()
		}
	}
	return nil
}

// checkPromptSkills finds out which skills claude has, if a prompt names any.
func (m *Model) checkPromptSkills() tea.Cmd {
	for _, pr := range app.Prompts {
		if text := pr.Text(); text != pr.Default && len(agent.SkillRefs(text)) > 0 && agent.Provider(m.modelSpec()).Name == "claude" {
			return m.checkSkills()
		}
	}
	return nil
}

// cycle steps from cur through opts; a value not among them steps to the first.
func cycle(opts []string, cur string, step int) string {
	i := slices.Index(opts, cur)
	if i < 0 {
		return opts[0]
	}
	return opts[(i+step+len(opts))%len(opts)]
}

// applySettings saves what changed and switches the session to it. It reruns
// the Goal and Themes only where the Reviewer has asked for them already.
func (m *Model) applySettings() tea.Cmd {
	p := m.set
	if p.s == p.was {
		return nil
	}
	saved := app.LoadSettings()
	if p.s.Model != p.was.Model {
		saved.Model = p.s.Model
		m.llm.opts.Provider, m.llm.opts.Model = "", p.s.Model
	}
	saved.Effort, m.llm.opts.Effort = p.s.Effort, p.s.Effort
	saved.GoalPrompt, saved.ThemesPrompt = p.s.GoalPrompt, p.s.ThemesPrompt
	if err := app.SaveSettings(saved); err != nil {
		m.note = "settings not saved: " + err.Error()
		return m.startOverview(!m.llm.ask, false)
	}
	if m.llm.opts.NoLLM {
		m.note = "settings saved; they apply without --no-llm"
		return nil
	}
	if m.llm.ask {
		m.note = "settings saved"
		return m.startOverview(false, false) // these settings may have one cached
	}
	m.note = "settings saved; rerunning the Goal and Code Areas with " + agent.ProviderLabel(m.modelSpec())
	return m.startOverview(true, false)
}

func (m *Model) settingsLines(w int) []string {
	p := &m.set
	tw := max(16, w-6)
	effort := cmp.Or(p.s.Effort, "default")
	if !agent.Provider(p.s.Model).Effort {
		effort += dim.Render("  (not used by this provider)")
	}
	rows := []struct{ label, value, hint string }{
		{"Model", p.s.Model, "←/→ claude, codex, agy · enter types any provider:model"},
		{"Effort", effort, "←/→ low to max"},
		{"Goal prompt", "", "enter edits · ctrl+j new line · ctrl+u clears · r r resets"},
		{"Code Areas prompt", "", "enter edits · ctrl+j new line · r r resets"},
	}
	lines := []string{dim.Render(" Applies to the Goal, Code Areas, Insights and Edits. j/k move · esc applies"), ""}
	focus, last := 0, 0 // the lines to keep in view: the selected row or the cursor, and some of its text
	inView := func() { last = min(len(lines)-1, focus+m.overlayRows()/2) }
	for i, r := range rows {
		if i == p.sel {
			focus = len(lines)
		}
		head := cursor(i == p.sel, bold.Render(fmt.Sprintf("%-7s", r.label)))
		if r.value != "" && !(p.edit.on && i == p.sel) {
			head += "  " + accent.Render(r.value)
		}
		if i == p.sel {
			head += "  " + dim.Render(r.hint)
		}
		lines = append(lines, ansi.Truncate(head, w, "…"))
		text := ""
		switch {
		case p.edit.on && i == p.sel:
			text = p.edit.withCursor()
		case i >= goalRow:
			text = *p.field(i)
			if text == []string{agent.DefaultGoalPrompt, agent.DefaultThemesPrompt}[i-goalRow] {
				label := "(default)"
				if i == themesRow {
					label = "(default) In this prompt, \"Themes\" means Code Areas."
				}
				lines = append(lines, "    "+dim.Render(label))
			} else {
				lines = append(lines, "    "+warn.Render("changed"))
			}
		}
		for l := range strings.SplitSeq(ansi.Wrap(text, tw, ""), "\n") {
			if l != "" {
				if i == p.sel && p.edit.on && strings.Contains(l, "▏") {
					focus = len(lines)
				}
				lines = append(lines, "    "+dim.Render(l))
			}
		}
		if i == p.sel {
			inView()
			if p.edit.on {
				last = focus
			}
		}
		lines = append(lines, "")
	}
	lines = append(lines, " "+accent.Render("PROMPTS")+dim.Render("  for Insights, Edits and commits · /name uses your skill"))
	for i, pr := range app.Prompts {
		text, state := pr.Text(), dim.Render("default")
		if text != pr.Default {
			state = warn.Render("changed")
		}
		sel := promptRows+i == p.sel
		row := fmt.Sprintf("%-16s", pr.Name) + state
		if !sel {
			first, _, _ := strings.Cut(cmp.Or(text, "(none)"), "\n")
			lines = append(lines, ansi.Truncate(cursor(false, row+"  "+dim.Render(first)), w, "…"))
			continue
		}
		focus = len(lines)
		lines = append(lines, ansi.Truncate(cursor(true, row+"  "+dim.Render("enter edits in $EDITOR · r r resets to the default")), w, "…"))
		if miss := m.missing(text); agent.Provider(p.s.Model).Name == "claude" && text != pr.Default && len(miss) > 0 {
			lines = append(lines, "    "+warn.Render("✗ no skill called "+strings.Join(miss, ", ")+": it counts as plain text"))
		}
		for l := range strings.SplitSeq(ansi.Wrap(cmp.Or(text, "(none) What you write here is added to the instruction of every Edit."), tw, ""), "\n") {
			lines = append(lines, "    "+dim.Render(l))
		}
		inView()
	}
	if !p.manual {
		m.ovTop = clamp(m.ovTop, clamp(last-m.overlayRows()+2, 0, focus), focus)
	}
	return lines
}
