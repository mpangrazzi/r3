package tui

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/agent"
	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/app"
	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
)

const (
	verifyMaxDepth  = 8
	verifyMaxStates = 20000
)

type verifyAction int

const (
	actKeyY verifyAction = iota
	actKeyM
	actKeyJ
	actKeyCBlank
	actDraftSavedErr
	actThreadsErr
	actNoteMsg
	actRefreshSame
	actRefreshMoved
	actRefreshErr
	actSessionsDone
	actSwitchPR2
	actLoadedPR2
	actKeyA
	actKeyEnter
	actKeyEsc
	actKeySend
	actSessionC
	actSessionF
	actSessionS
	actSessionE
	actSessionSent
	actKeyNextEdit
	actKeyAcceptEdit
	actEditApplied
	actKeyOpenDeliver
	actKeyX
	actEditReverted
	actLeftovers
)

func (a verifyAction) String() string {
	switch a {
	case actKeyY:
		return "press Y (quick approve)"
	case actKeyM:
		return "press M (quick approve and merge)"
	case actKeyJ:
		return "press j"
	case actKeyCBlank:
		return "press c on line with no comment target"
	case actDraftSavedErr:
		return "deliver draftSavedMsg (error)"
	case actThreadsErr:
		return "deliver threadsMsg (error)"
	case actNoteMsg:
		return "deliver noteMsg (background update)"
	case actRefreshSame:
		return "deliver refreshedMsg (same head)"
	case actRefreshMoved:
		return "deliver refreshedMsg (head h1 -> h2)"
	case actRefreshErr:
		return "deliver refreshedMsg (error)"
	case actSessionsDone:
		return "deliver sessionsMsg (s1 done)"
	case actSwitchPR2:
		return "switch to PR #2 (head h9) via stackSwitchMsg"
	case actLoadedPR2:
		return "deliver loadedMsg for PR #2 (head h9)"
	case actKeyA:
		return "press A (open Agent Sessions overlay)"
	case actKeyEnter:
		return "press enter (open session s1 page)"
	case actKeyEsc:
		return "press esc (close page, overlay, or edit pane)"
	case actKeySend:
		return "press S (start sending session s1)"
	case actSessionC:
		return "press c on session page"
	case actSessionF:
		return "press f on session page"
	case actSessionS:
		return "press s on session page"
	case actSessionE:
		return "press e on session page"
	case actSessionSent:
		return "deliver sessionSentMsg for s1"
	case actKeyNextEdit:
		return "press E (show Edit 1)"
	case actKeyAcceptEdit:
		return "press a (apply Edit 1)"
	case actEditApplied:
		return "deliver editAppliedMsg for Edit 1"
	case actKeyOpenDeliver:
		return "press D (open Deliver pane)"
	case actKeyX:
		return "press X (discard Edit 1 from PR worktree)"
	case actEditReverted:
		return "deliver editRevertedMsg for Edit 1"
	case actLeftovers:
		return "deliver leftoversMsg (head h1)"
	default:
		return fmt.Sprintf("action(%d)", int(a))
	}
}

type verifyGhost struct {
	armedKey   string
	armedPR    int
	armedHead  string
	armedFresh bool
	armedBreak string

	sendInFlight bool
	sendPR       int
	sendHead     string

	applyInFlight bool
	applyPR       int
	applyHead     string

	revertInFlight bool
	revertPR       int
	revertHead     string

	leftoverInFlight bool
	leftoverPR       int
	leftoverHead     string
}

type verifyEnv struct {
	tmp   string
	pr1   github.PR
	pr1h2 github.PR
	pr2   github.PR
	wt1   repo.Worktree
	wt1h2 repo.Worktree
	wt2   repo.Worktree
	e1    *edit
}

type editSnap struct {
	n     int
	step  editStep
	instr string
	via   via
	noSug string
}

type verifyViolation struct {
	invariant string
	detail    string
	trace     []verifyAction
}

var (
	verifyErrDraft   = errors.New("save failed")
	verifyErrThreads = errors.New("threads failed")
	verifyErrOffline = errors.New("offline")
)

func newVerifyEnv(tmp string) (*verifyEnv, *Model, verifyGhost) {
	env := &verifyEnv{
		tmp:   tmp,
		pr1:   github.PR{Number: 1, Title: "PR one", Author: "alice", HeadSHA: "h1", MergeMethod: "merge"},
		pr1h2: github.PR{Number: 1, Title: "PR one", Author: "alice", HeadSHA: "h2", MergeMethod: "merge"},
		pr2:   github.PR{Number: 2, Title: "PR two", Author: "bob", HeadSHA: "h9", MergeMethod: "merge"},
		wt1:   repo.Worktree{Path: "/wt/1", Head: "h1"},
		wt1h2: repo.Worktree{Path: "/wt/1", Head: "h2"},
		wt2:   repo.Worktree{Path: "/wt/2", Head: "h9"},
		e1:    &edit{n: 1, instr: "fix a", step: ready, diff: "diff --git a/a.go b/a.go\n"},
	}
	rv := newVerifyReview()
	m := &Model{
		repo:      &repo.Repo{Owner: "o", Name: "r", Dir: tmp, Bare: false},
		pr:        env.pr1,
		wt:        env.wt1,
		review:    rv,
		w:         120,
		h:         30,
		nav:       nav{focus: inCode, open: map[int]bool{0: true}},
		hl:        map[string]string{},
		full:      map[string]bool{},
		expand:    map[string]int{},
		pos:       map[string]*pos{"c1": {line: 0}},
		rv:        reviewState{key: "o/r#1", edit: -1},
		ed:        editState{list: []*edit{env.e1}},
		fileLines: map[string][]string{},
		ins: insightState{
			lookPath: map[string]bool{"claude\x00" + os.Getenv("PATH"): true},
		},
		ag: agentsState{
			cachedOf:      1,
			presetsLoaded: true,
			sessions: map[int][]app.AgentSession{
				1: {{Session: agent.Session{ID: "s1", State: "working"}, PR: 1, Preset: "review"}},
			},
			busy: map[string]string{},
			reviews: map[string]app.SessionReview{
				"s1": {
					ID:        "s1",
					PR:        1,
					Preset:    "review",
					Findings:  []agent.Finding{{File: "a.go", Line: 1, Text: "f1"}},
					Decisions: map[int]string{0: "comment"},
					Asked:     map[int]bool{},
					Sent:      map[int]bool{},
				},
			},
		},
	}
	g := verifyGhost{
		leftoverInFlight: true,
		leftoverPR:       1,
		leftoverHead:     "h1",
	}
	return env, m, g
}

func newVerifyReview() *analysis.Review {
	return &analysis.Review{
		Themes: []analysis.Theme{{Title: "Core", ChangeIDs: []string{"c1"}}},
		Changes: map[string]*analysis.Change{
			"c1": {
				ID:     "c1",
				File:   "a.go",
				Symbol: "F",
				Lines:  []analysis.Line{{Kind: '-', Old: 0, New: 0, Text: ""}},
			},
		},
	}
}

func verifyKeyPress(k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	default:
		r := []rune(k)[0]
		return tea.KeyPressMsg{Code: r, Text: k}
	}
}

func hasLiveEdit(m *Model) bool {
	for _, e := range m.ed.list {
		if e.live() {
			return true
		}
	}
	return false
}

func hasAcceptedEdit(m *Model) bool {
	for _, e := range m.ed.list {
		if e.step == accepted {
			return true
		}
	}
	return false
}

func enabledActions(m *Model, g verifyGhost) []verifyAction {
	var acts []verifyAction
	onReview := m.ov == noOverlay && m.ed.show == nil && !m.ed.dl.open && m.rv.phase == reading
	onSessionPage := m.ov == agentsOverlay && m.ag.p.page == "s1"

	if onReview {
		acts = append(acts, actKeyY, actKeyM, actKeyJ)
		if m.nav.focus == inCode && m.review != nil {
			acts = append(acts, actKeyCBlank)
		}
		acts = append(acts, actKeyA)
		if hasLiveEdit(m) {
			acts = append(acts, actKeyNextEdit)
		}
		if hasAcceptedEdit(m) {
			acts = append(acts, actKeyOpenDeliver)
		}
	}
	if m.ov == noOverlay && m.ed.show != nil && m.rv.phase == reading {
		acts = append(acts, actKeyEsc)
		if m.ed.show.step == ready {
			acts = append(acts, actKeyAcceptEdit)
		}
		if hasAcceptedEdit(m) {
			acts = append(acts, actKeyOpenDeliver)
		}
	}
	if m.ov == noOverlay && m.ed.dl.open && m.rv.phase == reading {
		acts = append(acts, actKeyEsc)
		if hasAcceptedEdit(m) {
			acts = append(acts, actKeyX)
		}
	}
	if m.ov == agentsOverlay && m.ag.p.page == "" {
		acts = append(acts, actKeyEsc)
		if m.pr.Number == 1 {
			acts = append(acts, actKeyEnter)
		}
	}
	if onSessionPage {
		acts = append(acts, actKeyEsc, actKeySend, actSessionC, actSessionF, actSessionS, actSessionE)
	}

	acts = append(acts, actDraftSavedErr, actThreadsErr, actNoteMsg, actRefreshSame, actRefreshErr)
	if m.pr.Number == 1 && m.wt.Head == "h1" {
		acts = append(acts, actRefreshMoved)
	}
	if ss := m.ag.sessions[1]; len(ss) > 0 && ss[0].State != "done" {
		acts = append(acts, actSessionsDone)
	}
	if m.pr.Number == 1 {
		acts = append(acts, actSwitchPR2)
	}
	if m.pr.Number == 2 && m.review == nil {
		acts = append(acts, actLoadedPR2)
	}
	if g.sendInFlight {
		acts = append(acts, actSessionSent)
	}
	if g.applyInFlight {
		acts = append(acts, actEditApplied)
	}
	if g.revertInFlight {
		acts = append(acts, actEditReverted)
	}
	if g.leftoverInFlight {
		acts = append(acts, actLeftovers)
	}
	return acts
}

func snapEdits(es []*edit) []editSnap {
	out := make([]editSnap, len(es))
	for i, e := range es {
		out[i] = editSnap{n: e.n, step: e.step, instr: e.instr, via: e.via, noSug: e.noSug}
	}
	return out
}

func editShowIdx(m *Model) int {
	if m.ed.show == nil {
		return -1
	}
	for i, e := range m.ed.list {
		if e == m.ed.show {
			return i
		}
	}
	return -2
}

func draftCommentEqual(a, b app.DraftComment) bool {
	if a.Path != b.Path || a.Side != b.Side || a.Start != b.Start || a.Line != b.Line || a.Body != b.Body {
		return false
	}
	if (a.Suggestion == nil) != (b.Suggestion == nil) {
		return false
	}
	if a.Suggestion != nil && *a.Suggestion != *b.Suggestion {
		return false
	}
	return true
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func isSilentArmed(m *Model) (silent bool, plain, want string) {
	if m.armed != "Y" && m.armed != "M" {
		return false, "", ""
	}
	plain = ansi.Strip(m.status())
	want = "again approves"
	if m.armed == "M" {
		want = "again approves and merges"
	}
	return !strings.Contains(plain, want), plain, want
}

func stepVerify(env *verifyEnv, m *Model, g *verifyGhost, act verifyAction) (inv, detail string) {
	prevArmed := m.armed
	prevPR := m.pr.Number
	prevHead := m.wt.Head
	prevGhost := *g
	prevSilent, _, _ := isSilentArmed(m)

	beforeComments := slices.Clone(m.rv.draft.Comments)
	beforeSummary := m.rv.draft.Summary
	beforeEdits := snapEdits(m.ed.list)
	beforeShow := editShowIdx(m)
	beforeSending := m.ag.busy["s1"] == "sending"
	beforeRev := m.ag.reviews["s1"]
	beforeDec, beforeDecHas := beforeRev.Decisions[0]
	beforeFindingText := beforeRev.Findings[0].Text
	beforeTextOn := m.ag.p.text.on

	var msg tea.Msg
	isKey := false
	keyName := ""
	switch act {
	case actKeyY:
		isKey, keyName = true, "Y"
		msg = verifyKeyPress("Y")
	case actKeyM:
		isKey, keyName = true, "M"
		msg = verifyKeyPress("M")
	case actKeyJ:
		isKey, keyName = true, "j"
		msg = verifyKeyPress("j")
	case actKeyCBlank:
		isKey, keyName = true, "c"
		msg = verifyKeyPress("c")
	case actKeyA:
		isKey, keyName = true, "A"
		msg = verifyKeyPress("A")
	case actKeyEnter:
		isKey, keyName = true, "enter"
		msg = verifyKeyPress("enter")
	case actKeyEsc:
		isKey, keyName = true, "esc"
		msg = verifyKeyPress("esc")
	case actKeySend:
		isKey, keyName = true, "S"
		msg = verifyKeyPress("S")
	case actSessionC:
		isKey, keyName = true, "c"
		msg = verifyKeyPress("c")
	case actSessionF:
		isKey, keyName = true, "f"
		msg = verifyKeyPress("f")
	case actSessionS:
		isKey, keyName = true, "s"
		msg = verifyKeyPress("s")
	case actSessionE:
		isKey, keyName = true, "e"
		msg = verifyKeyPress("e")
	case actKeyNextEdit:
		isKey, keyName = true, "E"
		msg = verifyKeyPress("E")
	case actKeyAcceptEdit:
		isKey, keyName = true, "a"
		msg = verifyKeyPress("a")
	case actKeyOpenDeliver:
		isKey, keyName = true, "D"
		msg = verifyKeyPress("D")
	case actKeyX:
		isKey, keyName = true, "X"
		msg = verifyKeyPress("X")
	case actDraftSavedErr:
		msg = draftSavedMsg{err: verifyErrDraft}
	case actThreadsErr:
		msg = threadsMsg{err: verifyErrThreads}
	case actNoteMsg:
		msg = noteMsg("background update")
	case actRefreshSame:
		msg = refreshedMsg{pr: m.pr, wt: m.wt}
	case actRefreshMoved:
		msg = refreshedMsg{pr: env.pr1h2, wt: env.wt1h2}
	case actRefreshErr:
		msg = refreshedMsg{err: verifyErrOffline}
	case actSessionsDone:
		msg = sessionsMsg{s: map[int][]app.AgentSession{
			1: {{Session: agent.Session{ID: "s1", State: "done"}, PR: 1, Preset: "review"}},
		}}
	case actSwitchPR2:
		msg = stackSwitchMsg{pr: env.pr2, wt: env.wt2}
	case actLoadedPR2:
		msg = loadedMsg{head: "h9", review: newVerifyReview()}
	case actSessionSent:
		sentRV := m.ag.reviews["s1"]
		sentRV.Sent = maps.Clone(sentRV.Sent)
		if sentRV.Sent == nil {
			sentRV.Sent = map[int]bool{}
		}
		sentRV.Sent[0] = true
		msg = sessionSentMsg{
			id:   "s1",
			pr:   g.sendPR,
			head: g.sendHead,
			rv:   sentRV,
			sent: app.Sent{
				Comments: []app.DraftComment{{Path: "a.go", Side: "RIGHT", Line: 1, Body: "from s1"}},
				Summary:  "summary from s1",
				Fixes:    []app.SentFix{{Finding: sentRV.Findings[0], Fix: repo.Fix{Subject: "Fix 1: s1", Patch: "diff --git a/a.go b/a.go\n"}}},
			},
		}
	case actEditApplied:
		msg = editAppliedMsg{head: g.applyHead, e: env.e1}
	case actEditReverted:
		msg = editRevertedMsg{head: g.revertHead, e: env.e1}
	case actLeftovers:
		msg = leftoversMsg{head: g.leftoverHead, diff: "+leftover\n"}
	}

	_, cmd := m.Update(msg)

	switch act {
	case actKeySend:
		if cmd != nil && m.ag.busy["s1"] == "sending" {
			g.sendInFlight, g.sendPR, g.sendHead = true, prevPR, prevHead
		}
	case actSessionSent:
		g.sendInFlight = false
	case actKeyAcceptEdit:
		if cmd != nil && m.ag.busy["edit-1"] == "applying" {
			g.applyInFlight, g.applyPR, g.applyHead = true, prevPR, prevHead
		}
	case actEditApplied:
		g.applyInFlight = false
	case actKeyX:
		if cmd != nil && m.ag.busy["edit-1"] == "discarding" {
			g.revertInFlight, g.revertPR, g.revertHead = true, prevPR, prevHead
		}
	case actEditReverted:
		g.revertInFlight = false
	case actLeftovers:
		g.leftoverInFlight = false
	}

	if act == actKeyY || act == actKeyM {
		// The press that arms has a command too: it only asks for the PR's Status.
		if cmd != nil && m.armed != keyName {
			if prevArmed != keyName || !prevGhost.armedFresh || prevGhost.armedPR != prevPR || prevGhost.armedHead != prevHead {
				return "NoApproveOrMergeOnStaleOrDisarmedHead [" + prevGhost.armedBreak + "]", fmt.Sprintf(
					"executed %s on PR #%d head %q with prevArmed=%q armedPR=%d armedHead=%q armedFresh=%t",
					keyName, prevPR, prevHead, prevArmed, prevGhost.armedPR, prevGhost.armedHead, prevGhost.armedFresh,
				)
			}
		}
	}

	if isKey && keyName != prevGhost.armedKey {
		if g.armedFresh {
			g.armedBreak = act.String()
		}
		g.armedFresh = false
	}
	if act == actRefreshSame || act == actRefreshMoved || act == actRefreshErr || act == actSwitchPR2 {
		if g.armedFresh {
			g.armedBreak = act.String()
		}
		g.armedFresh = false
	}
	if m.armed == "Y" || m.armed == "M" {
		if prevArmed != m.armed {
			g.armedKey, g.armedPR, g.armedHead, g.armedFresh, g.armedBreak = m.armed, m.pr.Number, m.wt.Head, true, ""
		}
	} else {
		g.armedKey, g.armedPR, g.armedHead, g.armedFresh, g.armedBreak = "", 0, "", false, ""
	}

	if act == actSessionSent {
		if prevPR != prevGhost.sendPR || prevHead != prevGhost.sendHead {
			if !slices.EqualFunc(beforeComments, m.rv.draft.Comments, draftCommentEqual) ||
				m.rv.draft.Summary != beforeSummary ||
				!slices.Equal(beforeEdits, snapEdits(m.ed.list)) {
				return "NoCrossPRSessionContamination", fmt.Sprintf(
					"sessionSentMsg for PR #%d head %q mutated PR #%d head %q (comments %d->%d, summary %q->%q, edits %v->%v)",
					prevGhost.sendPR, prevGhost.sendHead, prevPR, prevHead,
					len(beforeComments), len(m.rv.draft.Comments), beforeSummary, m.rv.draft.Summary, beforeEdits, snapEdits(m.ed.list),
				)
			}
		}
	}

	if act == actEditApplied || act == actEditReverted || act == actLeftovers {
		var origPR int
		var origHead string
		switch act {
		case actEditApplied:
			origPR, origHead = prevGhost.applyPR, prevGhost.applyHead
		case actEditReverted:
			origPR, origHead = prevGhost.revertPR, prevGhost.revertHead
		case actLeftovers:
			origPR, origHead = prevGhost.leftoverPR, prevGhost.leftoverHead
		}
		if prevPR != origPR || prevHead != origHead {
			afterEdits := snapEdits(m.ed.list)
			afterShow := editShowIdx(m)
			if !slices.Equal(beforeEdits, afterEdits) || beforeShow != afterShow {
				return "NoCrossPREditOrLeftoverContamination [" + act.String() + "]", fmt.Sprintf(
					"%s for PR #%d head %q mutated PR #%d head %q (edits %v->%v, show %d->%d)",
					act, origPR, origHead, prevPR, prevHead, beforeEdits, afterEdits, beforeShow, afterShow,
				)
			}
		}
	}

	if beforeSending && (act == actSessionC || act == actSessionF || act == actSessionS || act == actSessionE) {
		afterRev := m.ag.reviews["s1"]
		afterDec, afterDecHas := afterRev.Decisions[0]
		if beforeDecHas != afterDecHas || beforeDec != afterDec ||
			afterRev.Findings[0].Text != beforeFindingText ||
			m.ag.p.text.on != beforeTextOn {
			return "NoConcurrentMutationWhileSending", fmt.Sprintf(
				"%s while sending mutated s1 (decision %q(%t)->%q(%t), text %q->%q, text.on %t->%t)",
				act, beforeDec, beforeDecHas, afterDec, afterDecHas, beforeFindingText, afterRev.Findings[0].Text, beforeTextOn, m.ag.p.text.on,
			)
		}
	}

	if silent, plain, want := isSilentArmed(m); silent && !prevSilent {
		return "NoSilentArming [" + act.String() + "]", fmt.Sprintf(
			"m.armed=%q on PR #%d head %q but status %q lacks %q (armedNote=%q note=%q rv.err=%q th.err=%q)",
			m.armed, m.pr.Number, m.wt.Head, strings.TrimSpace(plain), want, m.armedNote, m.note, errText(m.rv.err), errText(m.th.err),
		)
	}

	return "", ""
}

func stateKey(m *Model, g verifyGhost) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d|%d|%s|%s|%s|%q|%s|%d|%d|%t|%d|%q|%q|%d|%q|%s|",
		m.screen, m.pr.Number, m.pr.HeadSHA, m.wt.Head, m.armed, m.armedNote, m.note,
		m.ov, m.nav.focus, m.review != nil, m.rv.phase, errText(m.rv.err), m.rv.note,
		len(m.rv.draft.Comments), m.rv.draft.Summary, m.rv.key)
	fmt.Fprintf(&b, "%q|%d|%t|%s|%t|%d|%d|%t|%q|",
		errText(m.th.err), editShowIdx(m), m.ed.dl.open, m.ag.p.page, m.ag.p.all,
		m.ag.p.sel, m.ag.p.fsel, m.ag.p.text.on, m.ag.p.confirm)
	for _, e := range m.ed.list {
		fmt.Fprintf(&b, "E(%d,%d,%q,%d,%q)", e.n, e.step, e.instr, e.via, e.noSug)
	}
	if ss := m.ag.sessions[1]; len(ss) > 0 {
		fmt.Fprintf(&b, "|S(%s)", ss[0].State)
	}
	for _, k := range slices.Sorted(maps.Keys(m.ag.busy)) {
		fmt.Fprintf(&b, "|B(%s=%s)", k, m.ag.busy[k])
	}
	if rv, ok := m.ag.reviews["s1"]; ok {
		dec, has := rv.Decisions[0]
		fmt.Fprintf(&b, "|R(%t,%s,%t,%q)", has, dec, rv.Sent[0], rv.Findings[0].Text)
	}
	fmt.Fprintf(&b, "|G(%s,%d,%s,%t,%s,%t,%d,%s,%t,%d,%s,%t,%d,%s,%t,%d,%s)",
		g.armedKey, g.armedPR, g.armedHead, g.armedFresh, g.armedBreak,
		g.sendInFlight, g.sendPR, g.sendHead,
		g.applyInFlight, g.applyPR, g.applyHead,
		g.revertInFlight, g.revertPR, g.revertHead,
		g.leftoverInFlight, g.leftoverPR, g.leftoverHead)
	return b.String()
}

func replay(tmp string, trace []verifyAction) (*verifyEnv, *Model, verifyGhost) {
	env, m, g := newVerifyEnv(tmp)
	for _, act := range trace {
		stepVerify(env, m, &g, act)
	}
	return env, m, g
}

func formatTrace(trace []verifyAction) string {
	var b strings.Builder
	for i, act := range trace {
		fmt.Fprintf(&b, "  %d. %s\n", i+1, act)
	}
	return b.String()
}

func TestVerifyReviewSafety(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("XDG_CACHE_HOME", tmp)
	t.Setenv("R3_NO_SPINNER", "1")

	type node struct {
		trace []verifyAction
	}

	_, m0, g0 := newVerifyEnv(tmp)
	seen := map[string]bool{stateKey(m0, g0): true}
	queue := []node{{}}
	transitions := 0
	maxDepth := 0
	violations := map[string]verifyViolation{}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if len(cur.trace) >= verifyMaxDepth {
			continue
		}
		_, cm, cg := replay(tmp, cur.trace)
		for _, act := range enabledActions(cm, cg) {
			nextTrace := make([]verifyAction, len(cur.trace)+1)
			copy(nextTrace, cur.trace)
			nextTrace[len(cur.trace)] = act

			env, nm, ng := replay(tmp, cur.trace)
			inv, detail := stepVerify(env, nm, &ng, act)
			transitions++
			if len(nextTrace) > maxDepth {
				maxDepth = len(nextTrace)
			}
			if inv != "" {
				if _, already := violations[inv]; !already {
					violations[inv] = verifyViolation{invariant: inv, detail: detail, trace: nextTrace}
				}
			}
			k := stateKey(nm, ng)
			if seen[k] || len(seen) >= verifyMaxStates {
				continue
			}
			seen[k] = true
			queue = append(queue, node{trace: nextTrace})
		}
	}

	t.Logf("BFS explored %d states, %d transitions, max depth %d (bounds: depth=%d, states=%d)",
		len(seen), transitions, maxDepth, verifyMaxDepth, verifyMaxStates)

	for _, k := range slices.Sorted(maps.Keys(violations)) {
		v := violations[k]
		t.Errorf("invariant %s violated: %s\nShortest counterexample:\n%s", v.invariant, v.detail, formatTrace(v.trace))
	}
}
