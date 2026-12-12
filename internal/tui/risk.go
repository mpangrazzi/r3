package tui

import "strings"

// riskMark is the marker after a risky Theme, tree row or code header, with
// its label if any. Risk never changes the order, only what is shown.
func riskMark(risky bool, label string) string {
	if !risky {
		return ""
	}
	return warn.Render(strings.TrimRight(" ▲ "+label, " "))
}
