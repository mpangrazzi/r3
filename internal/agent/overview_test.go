package agent_test

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/analysis"
)

func TestDigestOfAThousandChangesStaysUnderTheCapAndSaysItIsTruncated(t *testing.T) {
	r := &analysis.Review{Changes: map[string]*analysis.Change{}}
	for ti := range 10 {
		th := analysis.Theme{Title: fmt.Sprintf("pkg%d", ti)}
		for ci := range 100 {
			c := &analysis.Change{ID: fmt.Sprintf("id%03d-%02d", ti, ci), Symbol: fmt.Sprintf("F%d_%d", ti, ci), File: fmt.Sprintf("pkg%d/f.go", ti), Kind: "modified"}
			for l := range 40 {
				c.Lines = append(c.Lines, analysis.Line{Kind: '+', New: l + 1, Text: strings.Repeat("x := compute(y) ", 8)})
			}
			r.Changes[c.ID] = c
			th.ChangeIDs = append(th.ChangeIDs, c.ID)
		}
		r.Themes = append(r.Themes, th)
	}
	r.Themes = append(r.Themes, analysis.Theme{Title: "Noise", Noise: true, ChangeIDs: []string{"lockfile"}})
	r.Changes["lockfile"] = &analysis.Change{ID: "lockfile", File: "go.sum", Kind: "modified"}
	r.Changes["id000-00"].Signals = []analysis.Signal{{Metric: "cyclomatic", Before: 8, After: 17, Threshold: 15}, {Metric: "params", After: 2, Threshold: 8}}
	r.Changes["id009-99"].Public = true           // ranked first though listed last
	r.Changes["id000-01"].File = "pkg0/f_test.go" // ranked below every logic Change

	j, _, _ := agent.OverviewJob(r, agent.Context{Title: "Big refactor", Body: strings.Repeat("why ", 50000), Dir: "/wt", Model: "sonnet"}, "", "", nil)
	p := j.Prompt

	if tokens := (len(p) + len(j.Schema)) / 4; tokens > agent.MaxDigestTokens {
		t.Errorf("digest and schema are about %d tokens, over the cap of %d", tokens, agent.MaxDigestTokens)
	}
	if !strings.Contains(p, "truncated") {
		t.Error("digest does not say it was truncated")
	}
	if !strings.Contains(p, "## id000-00\n") || !strings.Contains(p, "## id009-99\n") || strings.Contains(p, "id000-01") || strings.Contains(p, "id008-99") || strings.Contains(p, "lockfile") {
		t.Error("want the highest-ranked Changes kept, the lowest dropped and Noise left out")
	}
	if !strings.Contains(p, "signals: cyclomatic 8→17 (over 15), params 0→2 (limit 8)") {
		t.Error("digest lacks the Change's Signals")
	}
	var schema struct {
		Properties struct {
			Themes struct {
				Items struct {
					Properties struct {
						ChangeIDs struct {
							Items struct {
								Enum []string `json:"enum"`
							} `json:"items"`
						} `json:"change_ids"`
					} `json:"properties"`
				} `json:"items"`
			} `json:"themes"`
		} `json:"properties"`
	}
	if err := json.Unmarshal([]byte(j.Schema), &schema); err != nil {
		t.Fatal(err)
	}
	enum := schema.Properties.Themes.Items.Properties.ChangeIDs.Items.Enum
	listed := regexp.MustCompile(`(?m)^## (\S+)$`).FindAllStringSubmatch(p, -1)
	if len(enum) == 0 || len(enum) != len(listed) {
		t.Fatalf("schema allows %d IDs, digest lists %d", len(enum), len(listed))
	}
	for i, m := range listed {
		if enum[i] != m[1] {
			t.Fatalf("schema ID %d is %q, digest lists %q", i, enum[i], m[1])
		}
	}
}

func TestDigestJobReportsHowManyChangesDidNotFit(t *testing.T) {
	r := &analysis.Review{Changes: map[string]*analysis.Change{}}
	th := analysis.Theme{Title: "pkg"}
	for i := range 500 {
		c := &analysis.Change{ID: fmt.Sprintf("id%03d", i), Symbol: "F", File: "p/f.go", Kind: "modified"}
		for l := range 30 {
			c.Lines = append(c.Lines, analysis.Line{Kind: '+', New: l + 1, Text: strings.Repeat("x := compute(y) ", 8)})
		}
		if i == 499 {
			c.Risk, c.Lines = "auth", c.Lines[:1]
		}
		if i == 498 {
			c.Lines = c.Lines[:1] // small enough for the room the others leave
		}
		r.Changes[c.ID] = c
		th.ChangeIDs = append(th.ChangeIDs, c.ID)
	}
	r.Themes = []analysis.Theme{th}
	j, unseen, total := agent.OverviewJob(r, agent.Context{Title: "t", Dir: "/wt", Model: "sonnet"}, "", "", nil)
	if total != 500 || len(unseen) == 0 || len(unseen) >= 500 {
		t.Errorf("total, unseen = %d, %d", total, len(unseen))
	}
	for _, id := range unseen {
		if strings.Contains(j.Prompt, "## "+id) {
			t.Errorf("%s is in the digest and unseen", id)
		}
	}
	if slices.Contains(unseen, "id499") {
		t.Error("the risky Change, last by rank, did not go in first")
	}
	if slices.Contains(unseen, "id498") {
		t.Error("a small Change was left out for a big one that did not fit")
	}
	if _, unseen, _ := agent.OverviewJob(&analysis.Review{Changes: map[string]*analysis.Change{}}, agent.Context{Title: "t", Dir: "/wt", Model: "sonnet"}, "", "", nil); len(unseen) != 0 {
		t.Errorf("empty digest omits %v", unseen)
	}
}

func TestApplyPutsUnplacedChangesWithTheirDirectorySiblings(t *testing.T) {
	mk := func(id, file string) *analysis.Change {
		return &analysis.Change{ID: id, Symbol: id, File: file, Kind: "modified"}
	}
	r := &analysis.Review{Changes: map[string]*analysis.Change{}}
	th := analysis.Theme{Title: "all"}
	for _, c := range []*analysis.Change{mk("a1", "x/a.go"), mk("a2", "x/b.go"), mk("b1", "y/a.go"), mk("a3", "x/c.go"), mk("z1", "z/z.go")} {
		r.Changes[c.ID] = c
		th.ChangeIDs = append(th.ChangeIDs, c.ID)
	}
	r.Themes = []analysis.Theme{th}
	var g agent.OverviewResult
	g.Themes = append(g.Themes,
		agent.OverviewTheme{Title: "X side", Why: "w", ChangeIDs: []string{"a1", "a2"}},
		agent.OverviewTheme{Title: "Y side", Why: "w", ChangeIDs: []string{"b1"}},
	)

	out := g.Apply(r)
	got := map[string][]string{}
	for _, t := range out.Themes {
		got[t.Title] = t.ChangeIDs
	}
	if !slices.Contains(got["X side"], "a3") {
		t.Errorf("a3 should join its directory siblings: %v", got)
	}
	if !slices.Equal(got["Other"], []string{"z1"}) {
		t.Errorf("only the Change with no placed sibling is Other: %v", got)
	}
}

// The real model echoed the digest's heading: "<ID> <Symbol>" (PR 1168).
func TestApplyKeepsThemesWhenTheModelEchoesIDsWithTheirSymbol(t *testing.T) {
	b, err := os.ReadFile("testdata/overview-1168.json")
	if err != nil {
		t.Fatal(err)
	}
	var g agent.OverviewResult
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	r := &analysis.Review{Changes: map[string]*analysis.Change{}}
	th := analysis.Theme{Title: "examples/table"}
	for id, file := range map[string]string{"e58159146cd62b8a": "examples/table/main.go", "5347058c06c052ed": "examples/table/main.go", "dd3b272d7ec6a6c9": "examples/table/main.go", "8c4b220d454b4ad5": "go.mod"} {
		r.Changes[id] = &analysis.Change{ID: id, File: file, Kind: "modified"}
		th.ChangeIDs = append(th.ChangeIDs, id)
	}
	r.Themes = []analysis.Theme{th}

	var got []string
	for _, t := range g.Apply(r).Themes {
		got = append(got, fmt.Sprintf("%s %v", t.Title, t.ChangeIDs))
	}
	want := []string{
		"Table example migrated to new API [e58159146cd62b8a]",
		"Window-size-driven height and bare render [5347058c06c052ed dd3b272d7ec6a6c9]",
		"Temporary lipgloss pin in go.mod [8c4b220d454b4ad5]",
	}
	if !slices.Equal(got, want) {
		t.Errorf("Themes:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
