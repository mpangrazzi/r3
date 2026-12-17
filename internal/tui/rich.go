package tui

import (
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
)

// richMark matches the highlight markup the Overview and Insight prompts ask
// for (agent.HighlightRules): <good>, <warn> and <risk> spans, and **bold**
// whose content neither starts nor ends with a space, so `**kwargs` stays text.
var richMark = regexp.MustCompile(`<(good|warn|risk)>(.*?)</(?:good|warn|risk)>|\*\*(\S(?:[^*]*?\S)?)\*\*`)

// rich renders s's highlight markup on top of base: good green, warn yellow,
// risk red, ** bold. Wrap the result with lipgloss.Wrap, which carries a
// style across line breaks; ansi.Wrap does not.
func rich(s string, base lipgloss.Style) string {
	p := currentPalette
	var b strings.Builder
	last := 0
	for _, m := range richMark.FindAllStringSubmatchIndex(s, -1) {
		b.WriteString(render(base, s[last:m[0]]))
		switch {
		case m[2] < 0: // **bold**
			b.WriteString(rich(s[m[6]:m[7]], base.Bold(true)))
		case s[m[2]:m[3]] == "good":
			b.WriteString(rich(s[m[4]:m[5]], base.Foreground(p.addColor)))
		case s[m[2]:m[3]] == "warn":
			b.WriteString(rich(s[m[4]:m[5]], base.Foreground(p.warnColor)))
		default:
			b.WriteString(rich(s[m[4]:m[5]], base.Foreground(p.delColor)))
		}
		last = m[1]
	}
	b.WriteString(render(base, s[last:]))
	return b.String()
}

func render(st lipgloss.Style, s string) string {
	if s == "" {
		return ""
	}
	return st.Render(s)
}

// plainMarkup drops the colour tags and keeps **bold**, which GitHub renders:
// for a Finding that becomes a Draft Comment or an Edit instruction.
func plainMarkup(s string) string {
	return richMark.ReplaceAllStringFunc(s, func(m string) string {
		if strings.HasPrefix(m, "**") {
			return m
		}
		sm := richMark.FindStringSubmatch(m)
		return plainMarkup(sm[2])
	})
}
