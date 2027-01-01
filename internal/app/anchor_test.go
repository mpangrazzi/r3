package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/repo"
)

// tree is a commit's files, each written as its lines.
type tree map[string][]string

// commits makes one commit of each tree, whatever came before, and returns
// their ids.
func commits(t *testing.T, trees ...tree) (*repo.Repo, []string) {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Env = dir, append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "HOME="+dir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	var ids []string
	for _, tr := range trees {
		git("rm", "-rfq", "--ignore-unmatch", ".")
		for name, lines := range tr {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		git("add", "-A")
		git("-c", "user.name=f", "-c", "user.email=f@f", "commit", "-q", "--allow-empty", "-m", "c")
		ids = append(ids, git("rev-parse", "HEAD"))
	}
	return &repo.Repo{Dir: dir, Owner: "acme", Name: "widgets"}, ids
}

func TestReanchorFollowsTheCodeOrSaysItIsLost(t *testing.T) {
	const gone = "1234567890123456789012345678901234567890"
	f := func(lines ...string) tree { return tree{"a.go": lines} }
	base := f("a", "b", "c", "d", "e", "f", "g", "h", "i", "j")
	right := func(start, line int, text ...string) DraftComment {
		return DraftComment{Path: "a.go", Side: "RIGHT", Start: start, Line: line, Text: text, Body: "x"}
	}
	left := func(line int, text string) DraftComment {
		return DraftComment{Path: "a.go", Side: "LEFT", Line: line, Text: []string{text}, Body: "x"}
	}
	with := func(from, to int, lines ...string) tree { // base with lines in place of [from, to)
		return f(append(append(append([]string{}, base["a.go"][:from-1]...), lines...), base["a.go"][to-1:]...)...)
	}
	for name, tt := range map[string]struct {
		base2, head, head2 tree // base2 nil: the same base
		forget             bool // the old commits are no longer in the clone
		c                  DraftComment
		start, line        int // 0: lost
	}{
		"nothing above changed":           {nil, with(5, 5, "NEW"), with(5, 5, "NEW", "MORE"), false, right(0, 5, "NEW"), 0, 5},
		"lines added above":               {nil, with(5, 5, "NEW"), with(5, 5, "x", "y", "NEW"), false, right(0, 5, "NEW"), 0, 7},
		"the line changed":                {nil, with(5, 5, "NEW"), with(5, 5, "NEWER"), false, right(0, 5, "NEW"), 0, 0},
		"the line was deleted":            {nil, with(5, 5, "NEW", "KEPT"), with(5, 5, "KEPT"), false, right(0, 5, "NEW"), 0, 0},
		"a range moved":                   {nil, with(5, 5, "N1", "N2"), with(4, 5, "N1", "N2"), false, right(5, 6, "N1", "N2"), 4, 5},
		"a range lost a line":             {nil, with(5, 5, "N1", "N2", "N3"), with(5, 5, "N1", "N3"), false, right(5, 7, "N1", "N2", "N3"), 0, 0},
		"a range got one inside":          {nil, with(5, 5, "N1", "N2"), with(5, 5, "N1", "in", "N2"), false, right(5, 6, "N1", "N2"), 0, 0},
		"the second of two alike":         {nil, with(5, 5, "}", "x", "}"), with(5, 5, "new", "}", "x", "}"), false, right(0, 7, "}"), 0, 8},
		"left the diff":                   {nil, with(5, 5, "NEW"), with(10, 10, "NEW"), false, right(0, 3, "c"), 0, 0},
		"the file left the PR":            {nil, with(5, 5, "NEW"), base, false, right(0, 5, "NEW"), 0, 0},
		"the file is gone":                {nil, with(5, 5, "NEW"), tree{"b.go": {"x"}}, false, right(0, 5, "NEW"), 0, 0},
		"a deleted line":                  {nil, with(5, 6), with(5, 6, "NEW"), false, left(5, "e"), 0, 5},
		"a deleted line, rebased":         {with(1, 1, "main", "main"), with(5, 6), f("main", "main", "a", "b", "c", "d", "f", "g", "h", "i", "j"), false, left(5, "e"), 0, 7},
		"no longer deleted there":         {with(5, 6), with(5, 6), with(5, 6, "NEW"), false, left(5, "e"), 0, 0},
		"old commit gone, one such line":  {nil, with(5, 5, "NEW"), with(5, 5, "x", "NEW"), true, right(0, 5, "NEW"), 0, 6},
		"old commit gone, two such lines": {nil, with(5, 5, "NEW"), with(5, 5, "NEW", "NEW"), true, right(0, 5, "NEW"), 0, 0},
		"old commit gone, no such line":   {nil, with(5, 5, "NEW"), with(5, 5, "x"), true, right(0, 5, "NEW"), 0, 0},
		"from an older r3":                {nil, with(5, 5, "NEW"), with(5, 5, "NEW"), false, DraftComment{Path: "a.go", Side: "RIGHT", Line: 5, Body: "x"}, 0, 5},
		"from an older r3, off the diff":  {nil, with(9, 9, "NEW"), with(9, 9, "NEW"), false, DraftComment{Path: "a.go", Side: "RIGHT", Line: 1, Body: "x"}, 0, 0},
	} {
		if tt.base2 == nil {
			tt.base2 = base
		}
		r, ids := commits(t, base, tt.head, tt.base2, tt.head2)
		wt := repo.Worktree{Base: ids[2], Head: ids[3]}
		if tt.c.Text != nil {
			tt.c.Base, tt.c.Head = ids[0], ids[1]
		}
		if tt.forget {
			tt.c.Base, tt.c.Head = gone, gone
		}
		d, err := Reanchor(r, wt, Draft{Comments: []DraftComment{tt.c}})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := d.Comments[0]
		if got.Lost != (tt.line == 0) {
			t.Errorf("%s: %+v", name, got)
			continue
		}
		if got.Lost {
			if got.Line != tt.c.Line || d.Ready(wt.Head) == nil {
				t.Errorf("%s: a lost comment moved, or can be sent: %+v", name, got)
			}
			continue
		}
		if got.Start != tt.start || got.Line != tt.line || got.Head != wt.Head || got.Base != wt.Base || len(got.Text) == 0 ||
			tt.c.Text != nil && strings.Join(got.Text, "\n") != strings.Join(tt.c.Text, "\n") {
			t.Errorf("%s: %+v", name, got)
		}
		if err := d.Ready(wt.Head); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestALostCommentComesBackWithItsLine(t *testing.T) {
	r, ids := commits(t, tree{"a.go": {"a"}}, tree{"a.go": {"a", "NEW"}}, tree{"a.go": {"a", "OTHER"}}, tree{"a.go": {"a", "x", "NEW"}})
	at := func(head int) repo.Worktree { return repo.Worktree{Base: ids[0], Head: ids[head]} }
	d := Draft{Comments: []DraftComment{{Path: "a.go", Side: "RIGHT", Line: 2, Text: []string{"NEW"}, Base: ids[0], Head: ids[1]}}}
	if d, _ = Reanchor(r, at(2), d); !d.Comments[0].Lost {
		t.Fatalf("not lost: %+v", d)
	}
	if d, _ = Reanchor(r, at(3), d); d.Comments[0].Lost || d.Comments[0].Line != 3 {
		t.Errorf("not back: %+v", d)
	}
	if err := d.Ready(ids[1]); err == nil {
		t.Error("ready for another version of the PR")
	}
}

func TestToSummaryKeepsAllOfTheComment(t *testing.T) {
	code, none := "new()", ""
	o := Origin{Finding: agent.Finding{File: "a.go", Line: 3, Text: "Use new"}}
	d := Draft{Summary: "Hello", Comments: []DraftComment{
		{Path: "a.go", Line: 3, Body: "Use new", Suggestion: &code, Origin: &o}, {Path: "b.go", Line: 4, Suggestion: &none}, {Path: "c.go", Line: 5, Body: "stays"}}}
	d = d.ToSummary(0).ToSummary(0)
	want := "Hello\n\na.go:3: Use new\n\n```\nnew()\n```\n\nb.go:4: I suggest deleting this."
	if d.Summary != want || len(d.Comments) != 1 || d.Comments[0].Body != "stays" || len(d.SummaryFrom) != 1 || d.SummaryFrom[0] != o {
		t.Errorf("got %+v, want summary %q", d, want)
	}
}

// Two comments read alike, one r3 on each version of the PR: deleting one in
// the first r3 deletes that one, not the other, in the second.
func TestLookalikeCommentsStayApartOnTwoVersions(t *testing.T) {
	r, ids := commits(t, tree{"a.go": {"a"}}, tree{"a.go": {"a", "b", "c", "}", "e", "f", "}", "h"}}, tree{"a.go": {"top", "a", "b", "c", "}", "e", "f", "}", "h"}})
	old, now := repo.Worktree{Base: ids[0], Head: ids[1]}, repo.Worktree{Base: ids[0], Head: ids[2]}
	at := func(line int) DraftComment {
		return DraftComment{Path: "a.go", Side: "RIGHT", Line: line, Body: "nit", Text: []string{"}"}, Head: now.Head, Base: now.Base}
	}
	path := filepath.Join(t.TempDir(), "7.json")
	second := Draft{Comments: []DraftComment{at(5), at(8)}}
	if err := SaveDraft(path, second); err != nil {
		t.Fatal(err)
	}
	first, err := SyncDraft(r, old, path, Draft{}, Draft{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = SyncDraft(r, old, path, first, Draft{Comments: first.Comments[1:]}); err != nil {
		t.Fatal(err)
	}
	got, err := SyncDraft(r, now, path, second, second)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Comments) != 1 || got.Comments[0].Line != 8 {
		t.Errorf("kept %+v, want the one on line 8", got.Comments)
	}
}

// A Lost comment is looked for once per version, not on every save.
func TestALostCommentIsNotLookedForAgain(t *testing.T) {
	r, ids := commits(t, tree{"a.go": {"a"}}, tree{"a.go": {"a", "b"}}, tree{"a.go": {"a", "c"}})
	wt := func(i int) repo.Worktree { return repo.Worktree{Base: ids[0], Head: ids[i]} }
	d := Draft{Comments: []DraftComment{{Path: "a.go", Side: "RIGHT", Line: 2, Text: []string{"b"}, Head: ids[1], Base: ids[0]}}}
	d, err := Reanchor(r, wt(2), d)
	if err != nil || d.Lost() != 1 {
		t.Fatalf("%+v, %v", d, err)
	}
	if _, err := Reanchor(&repo.Repo{Dir: "/nowhere"}, wt(2), d); err != nil {
		t.Errorf("ran git again: %v", err)
	}
	if d, err = Reanchor(r, wt(1), d); err != nil || d.Lost() != 0 || d.Comments[0].Line != 2 {
		t.Errorf("not found again on its own version: %+v, %v", d, err)
	}
}

func TestACommentFollowsItsRenamedFile(t *testing.T) {
	base := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	head := []string{"a", "b", "NEW", "d", "e", "f", "g", "h"}
	moved := append([]string{"top"}, head...)
	cut := []string{"a", "b", "d", "e", "f", "g", "h"}
	r, ids := commits(t, tree{"old [1].go": base}, tree{"old [1].go": head}, tree{"new.go": moved}, tree{"old [1].go": cut}, tree{"new.go": cut})
	at := func(head int) repo.Worktree { return repo.Worktree{Base: ids[0], Head: ids[head]} }
	for _, tt := range []struct {
		c              DraftComment
		from, to, line int
	}{
		{DraftComment{Side: "RIGHT", Line: 3, Text: []string{"NEW"}}, 1, 2, 4},
		{DraftComment{Side: "RIGHT", Start: 3, Line: 4, Text: []string{"NEW", "d"}}, 1, 2, 5},
		{DraftComment{Side: "LEFT", Line: 3, Text: []string{"c"}}, 3, 4, 3},
	} {
		c := tt.c
		c.Path, c.Body, c.Base, c.Head = "old [1].go", "x", ids[0], ids[tt.from]
		was := Draft{Comments: []DraftComment{c}}
		d, err := Reanchor(r, at(tt.to), was)
		if got := d.Comments[0]; err != nil || got.Lost || got.Path != "new.go" || got.Line != tt.line || d.Ready(ids[tt.to]) != nil {
			t.Errorf("%s: %+v, %v", c.Side, got, err)
			continue
		}
		// Another r3 may still be on the version before the rename.
		if !d.Same(was) || len(was.Without(d).Comments) != 0 {
			t.Errorf("%s: no longer the same comment", c.Side)
		}
		if back, _ := Reanchor(r, at(tt.from), d); back.Comments[0].Path != c.Path || back.Comments[0].Line != c.Line || !back.Same(was) {
			t.Errorf("%s: not back: %+v", c.Side, back.Comments[0])
		}
	}
	// Deleted, with nothing like it: still lost.
	r, ids = commits(t, tree{"a.go": base}, tree{"a.go": head}, tree{"b.go": {"other"}})
	d, _ := Reanchor(r, at(2), Draft{Comments: []DraftComment{{Path: "a.go", Side: "RIGHT", Line: 3, Text: []string{"NEW"}, Base: ids[0], Head: ids[1]}}})
	if !d.Comments[0].Lost || d.Comments[0].Path != "a.go" {
		t.Errorf("not lost: %+v", d.Comments[0])
	}
}
