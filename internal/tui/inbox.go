package tui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/mpangrazzi/r3/internal/github"
	"github.com/mpangrazzi/r3/internal/repo"
)

// screen is the top-level screen. The zero value is the Review, so a Model
// built by Open needs no setup.
type screen int

const (
	reviewScreen screen = iota
	inboxScreen
)

type section struct {
	title string
	items []github.InboxItem
}

// inboxState is the Inbox screen's data and navigation. loaded is false until
// the searches return.
type inboxState struct {
	loaded   bool
	err      error
	in       github.Inbox
	progress map[int]progress // Reviewed progress of the PRs r3 has opened
	filter   string
	cursor   int
}

type inboxMsg struct {
	in       github.Inbox
	progress map[int]progress
	err      error
}

// openedMsg carries the full metadata of the PR the Reviewer chose, and its
// worktree when it comes from the cache.
type openedMsg struct {
	pr  github.PR
	wt  repo.Worktree
	err error
}

// OpenInbox checks git and returns a Model showing the Inbox of
// the clone containing dir.
// gh is checked by the Init command, because `gh auth status` takes ~350 ms
// and the first frame must not wait for it.
func OpenInbox(dir string, o Options) (*Model, error) {
	if err := repo.Check(); err != nil {
		return nil, err
	}
	r, err := repo.Find(dir)
	if err != nil {
		return nil, err
	}
	return &Model{repo: r, screen: inboxScreen, inbox: &inboxState{}, nav: nav{open: map[int]bool{0: true}}, hl: map[string]string{}, llm: llmState{opts: o}}, nil
}

// initInbox searches and prunes concurrently.
func (m *Model) initInbox() tea.Cmd {
	r := m.repo
	return tea.Batch(
		func() tea.Msg {
			if err := github.Check(); err != nil {
				return inboxMsg{err: err}
			}
			in, err := github.FetchInbox(r.Owner, r.Name)
			var nums []int
			for _, it := range slices.Concat(in.Direct, in.TeamOrDirect, in.Mine) {
				nums = append(nums, it.Number)
			}
			return inboxMsg{in, savedProgress(r.Owner, r.Name, nums), err}
		},
		prune(r, 0))
}

// sections splits the searches into the three Inbox sections. A PR requested
// both directly and through a team is only in the first.
func sections(in github.Inbox) []section {
	direct := map[int]bool{}
	for _, it := range in.Direct {
		direct[it.Number] = true
	}
	teams := slices.DeleteFunc(slices.Clone(in.TeamOrDirect), func(it github.InboxItem) bool { return direct[it.Number] })
	return []section{
		{"Requested from you", in.Direct},
		{"Requested from your teams", teams},
		{"Your PRs", in.Mine},
	}
}

// matches reports whether the filter's characters appear in order in the
// PR's number, title or author.
func matches(filter string, it github.InboxItem) bool {
	hay := strings.ToLower(fmt.Sprintf("#%d %s @%s", it.Number, it.Title, it.Author))
	for _, c := range strings.ToLower(filter) {
		i := strings.IndexRune(hay, c)
		if i < 0 {
			return false
		}
		hay = hay[i+len(string(c)):]
	}
	return true
}

// visible is the sections with the filter applied, empty ones dropped while filtering.
func (s *inboxState) visible() []section {
	var out []section
	for _, sec := range sections(s.in) {
		sec.items = slices.DeleteFunc(slices.Clone(sec.items), func(it github.InboxItem) bool { return !matches(s.filter, it) })
		if len(sec.items) > 0 || s.filter == "" {
			out = append(out, sec)
		}
	}
	return out
}

func (s *inboxState) flat() []github.InboxItem {
	var out []github.InboxItem
	for _, sec := range s.visible() {
		out = append(out, sec.items...)
	}
	return out
}

// updateInbox handles messages for the Inbox. handled is false for messages
// the Review should see.
func (m *Model) updateInbox(msg tea.Msg) (cmd tea.Cmd, handled bool) {
	s := m.inbox
	switch msg := msg.(type) {
	case inboxMsg:
		s.loaded, s.in, s.progress, s.err = true, msg.in, msg.progress, msg.err
		return nil, true
	case openedMsg:
		if msg.err != nil {
			s.err = msg.err
			return nil, true
		}
		m.Close()
		m.pr, m.wt, m.review, m.err, m.screen = msg.pr, msg.wt, nil, nil, reviewScreen
		m.th, m.full, m.expand, m.hl = threadState{}, map[string]bool{}, map[string]int{}, map[string]string{}
		m.nav = nav{open: map[int]bool{0: true}}
		return m.Init(), true
	case tea.KeyPressMsg:
		if m.screen != inboxScreen {
			return nil, false
		}
		items := s.flat()
		switch k := msg.String(); k {
		case "ctrl+c":
			return tea.Quit, true
		case "q":
			if s.filter == "" {
				return tea.Quit, true
			}
			s.filter += k
		case "esc":
			if s.filter == "" {
				return tea.Quit, true
			}
			s.filter = ""
		case "backspace":
			if r := []rune(s.filter); len(r) > 0 {
				s.filter = string(r[:len(r)-1])
			}
		case "down", "ctrl+n":
			s.cursor++
		case "up", "ctrl+p":
			s.cursor--
		case "enter":
			if len(items) > 0 {
				n, r := items[clamp(s.cursor, 0, len(items)-1)].Number, m.repo
				if lo, ok := loadLastOpen(r, n); ok {
					return func() tea.Msg { return openedMsg{pr: lo.PR, wt: lo.WT} }, true
				}
				return func() tea.Msg {
					pr, err := github.FetchPR(r.Owner, r.Name, n)
					return openedMsg{pr: pr, err: err}
				}, true
			}
		default:
			if msg.Text != "" {
				s.filter += msg.Text
			}
		}
		s.cursor = clamp(s.cursor, 0, len(s.flat())-1)
		return nil, true
	}
	return nil, false
}

func (m *Model) inboxView() string {
	s := m.inbox
	lines := []string{bold.Render(fmt.Sprintf(" r3 · %s/%s", m.repo.Owner, m.repo.Name)), " filter: " + s.filter + "▏", ""}
	cur := 0
	switch {
	case s.err != nil:
		lines = append(lines, wrap("Could not load the Inbox: "+s.err.Error(), m.w-2)...)
	case !s.loaded:
		lines = append(lines, dim.Render(" Loading…"))
	default:
		i := 0
		for _, sec := range s.visible() {
			lines = append(lines, bold.Render(fmt.Sprintf(" %s  %d", sec.title, len(sec.items))))
			for _, it := range sec.items {
				if i == s.cursor {
					cur = len(lines)
				}
				lines = append(lines, inboxRow(it, i == s.cursor, s.progress[it.Number]))
				i++
			}
			if len(sec.items) == 0 {
				lines = append(lines, dim.Render("   none"))
			}
		}
		if i == 0 && s.filter != "" {
			lines = append(lines, dim.Render(" No PR matches."))
		}
	}
	body := window(lines, cur, m.h-1)
	for len(body) < m.h-1 {
		body = append(body, "")
	}
	for i, l := range body {
		body[i] = ansi.Truncate(l, m.w, "…")
	}
	status := dim.Render(ansi.Truncate(" type to filter · up/down move · enter open · esc clear/quit", m.w, "…"))
	return strings.Join(append(body, status), "\n")
}

func inboxRow(it github.InboxItem, on bool, p progress) string {
	done := ""
	if p.Total > 0 {
		done = fmt.Sprintf(" · %d/%d reviewed", p.Done, p.Total)
	}
	return cursor(on, fmt.Sprintf("#%d %s", it.Number, it.Title)) +
		dim.Render(fmt.Sprintf("  @%s · %s · +%d -%d%s", it.Author, age(it.Created), it.Additions, it.Deletions, done))
}

func age(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d.Hours())) + "h"
	}
	return strconv.Itoa(int(d.Hours()/24)) + "d"
}
