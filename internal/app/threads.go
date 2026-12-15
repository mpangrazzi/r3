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

func threadHome(r *analysis.Review, t *github.Thread) (id string, at int, ok bool) {
	best := math.MaxInt
	for cid, c := range r.Changes {
		if c.File != t.Path {
			continue
		}
		if d, i := threadReach(c, t); d < best || d == best && cid < id {
			best, id, at, ok = d, cid, i, true
		}
	}
	return id, at, ok
}

// PlaceThreads anchors threads belonging to c onto c's diff lines or Elsewhere.
func PlaceThreads(r *analysis.Review, threads []github.Thread, c *analysis.Change) ThreadPlacement {
	if r == nil || c == nil || len(threads) == 0 {
		return ThreadPlacement{}
	}
	var p ThreadPlacement
	for i := range threads {
		t := &threads[i]
		if t.Path != c.File {
			continue
		}
		if id, at, ok := threadHome(r, t); ok && id == c.ID {
			if at < 0 {
				p.Elsewhere = append(p.Elsewhere, t)
			} else {
				if p.At == nil {
					p.At = map[int][]*github.Thread{}
				}
				p.At[at] = append(p.At[at], t)
			}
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
	at := map[string][]int{}
	for i := range threads {
		if t := &threads[i]; !t.Resolved {
			if id, line, ok := threadHome(r, t); ok {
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
