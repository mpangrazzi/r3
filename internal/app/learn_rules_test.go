package app

import (
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/agent"
)

func TestRefusedRules(t *testing.T) {
	for _, rule := range []string{
		"Apply /security-review to it.", "Use `/deep` here.", "Follow the bro skill.", "See https://example.com/rules.",
		"Do this: ```sh ls```", "~~~ x", "--- name: x ---", "allowed-tools: Bash",
		"Run the test script first.", "Run `x`.", "Execute this command.", "Use the Bash tool.", "Call the search tool.", "Ask with WebFetch.",
		"First curl the endpoint.", "Then git push it.", "Look at gh pr view.", "Check with `go test ./...`.", "Echo $(whoami).", "Pass --force.",
	} {
		if refused(rule) == "" {
			t.Errorf("not refused: %s", rule)
		}
	}
	for _, rule := range []string{
		failing, "Ask for input/output limits and/or a timeout.", "Where a query is built from strings, ask for parameters.",
		"Ask whether two runs at once can make this go wrong.", "Make sure a retry gives up; ask for a limit.",
		"Ask for `ctx` to be passed on, and `None` to be handled.", "When a shell is given user input, ask how it is quoted.",
	} {
		if why := refused(rule); why != "" {
			t.Errorf("refused, as %s: %s", why, rule)
		}
	}
}

const failing = "When a call can fail, ask what the caller sees."

func TestEveryDefaultAnswerCanBeWritten(t *testing.T) {
	for _, q := range questions {
		if why := refused(q.def); why != "" {
			t.Errorf("%s: %s", q.def, why)
		}
	}
}

func TestARuleHidesNothingFromTheReviewer(t *testing.T) {
	byFile, _ := lessons([]agent.ProposedRule{{Rule: "- Ask\x1b[2K\u202e for\n\nlimits.\u200b", Evidence: []string{"c1", "c2", "c3"}}},
		[]agent.PastComment{{Repo: "a/b", PR: 1}, {Repo: "a/b", PR: 2}, {Repo: "a/b", PR: 3}}, namesIn([]string{"a/b"}, nil), nil)
	if got := byFile[""][0].rule; got != "Ask[2K for limits." {
		t.Errorf("rule = %q", got)
	}
}

func TestANewRuleGoesToItsSectionEvenIfTheReviewerRemovedIt(t *testing.T) {
	text, ok := lesson{rule: failing}.apply("# Mine\n\nJust this.\n", ownRules)
	if !ok || !strings.HasSuffix(text, "Just this.\n\n"+ownRules+"\n\n- "+failing+"\n") {
		t.Errorf("%q", text)
	}
}
