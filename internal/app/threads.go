package app

import (
	"math"
	"slices"

	"github.com/mpangrazzi/r3/internal/analysis"
	"github.com/mpangrazzi/r3/internal/github"
)

// ThreadPlacement is the threads shown under one Change: At[i] under line i,
// and Elsewhere in a block at the bottom.
type ThreadPlacement struct {
	At        map[int][]*github.Thread
	Elsewhere []*github.Thread
}

// Count returns the total number of threads placed on the Change.
func (p ThreadPlacement) Count() int {
	n := len(p.Elsewhere)
	for _, ts := range p.At {
		n += len(ts)
	}
	return n
}

func threadReach(c *analysis.Change, t *github.Thread) (dist, at int) {
	dist = math.MaxInt - 1
	for i, l := range c.Lines {
		n := NumOn(l, t.Side)
		if n == 0 {
			continue
		}
		if d := max(n-t.Line, t.Line-n); d < dist {
			dist = d
		}
		if n == t.Line {
			return 0, i
		}
	}
	return dist, -1
}

func indexChangesByFile(r *analysis.Review) map[string][]*analysis.Change {
	idx := make(map[string][]*analysis.Change)
	for _, c := range r.Changes {
		idx[c.File] = append(idx[c.File], c)
	}
	return idx
}

func threadHomeIn(changes []*analysis.Change, t *github.Thread) (id string, at int, ok bool) {
	best := math.MaxInt
	for _, c := range changes {
		if d, i := threadReach(c, t); d < best || d == best && c.ID < id {
			best, id, at, ok = d, c.ID, i, true
		}
	}
	return id, at, ok
}

// PlaceAllThreads anchors every thread in threads onto its home Change,
// indexing Changes by file once so callers avoid O(changes × threads) scans.
func PlaceAllThreads(r *analysis.Review, threads []github.Thread) map[string]ThreadPlacement {
	if r == nil || len(threads) == 0 {
		return nil
	}
	byFile := indexChangesByFile(r)
	out := make(map[string]ThreadPlacement)
	for i := range threads {
		t := &threads[i]
		id, at, ok := threadHomeIn(byFile[t.Path], t)
		if !ok {
			continue
		}
		p := out[id]
		if at < 0 {
			p.Elsewhere = append(p.Elsewhere, t)
		} else {
			if p.At == nil {
				p.At = map[int][]*github.Thread{}
			}
			p.At[at] = append(p.At[at], t)
		}
		out[id] = p
	}
	return out
}

// UnplacedThreads are the threads on files where r has no Change: they show
// under no Change, so only About has them.
func UnplacedThreads(r *analysis.Review, threads []github.Thread) (out []github.Thread) {
	if r == nil {
		return nil
	}
	byFile := indexChangesByFile(r)
	for _, t := range threads {
		if len(byFile[t.Path]) == 0 {
			out = append(out, t)
		}
	}
	return out
}

// PlaceThreads anchors threads belonging to c onto c's diff lines or Elsewhere.
func PlaceThreads(r *analysis.Review, threads []github.Thread, c *analysis.Change) ThreadPlacement {
	if r == nil || c == nil || len(threads) == 0 {
		return ThreadPlacement{}
	}
	var sameFile []*analysis.Change
	for _, x := range r.Changes {
		if x.File == c.File {
			sameFile = append(sameFile, x)
		}
	}
	var p ThreadPlacement
	for i := range threads {
		t := &threads[i]
		if t.Path != c.File {
			continue
		}
		id, at, ok := threadHomeIn(sameFile, t)
		if !ok || id != c.ID {
			continue
		}
		if at < 0 {
			p.Elsewhere = append(p.Elsewhere, t)
		} else {
			if p.At == nil {
				p.At = map[int][]*github.Thread{}
			}
			p.At[at] = append(p.At[at], t)
		}
	}
	return p
}

// UnresolvedSpots lists where r's unresolved threads sit, in tree order: a
// Change and the line index under which the thread shows, or Line -1 when
// it shows below the Change's diff.
func UnresolvedSpots(r *analysis.Review, threads []github.Thread) []SearchHit {
	if r == nil || len(threads) == 0 {
		return nil
	}
	byFile := indexChangesByFile(r)
	at := map[string][]int{}
	for i := range threads {
		if t := &threads[i]; !t.Resolved {
			if id, line, ok := threadHomeIn(byFile[t.Path], t); ok {
				at[id] = append(at[id], line)
			}
		}
	}
	var hs []SearchHit
	for ti, t := range r.Themes {
		for ci, id := range t.ChangeIDs {
			ls := at[id]
			slices.Sort(ls)
			for _, l := range slices.Compact(ls) {
				hs = append(hs, SearchHit{Theme: ti, Change: ci, Line: l})
			}
		}
	}
	return hs
}
