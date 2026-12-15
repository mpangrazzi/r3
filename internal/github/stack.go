package github

import "slices"

// StackPR is one pull request in a stacked PR chain.
type StackPR struct {
	Number  int
	Title   string
	BaseRef string
	HeadRef string
}

// BuildStack extracts the ordered chain containing current (bottom-to-top) from
// a list of open PRs. Returns nil if current has neither parent nor child PRs.
func BuildStack(open []StackPR, current StackPR) []StackPR {
	byHead := map[string]StackPR{}
	byBase := map[string][]StackPR{}
	for _, p := range open {
		byHead[p.HeadRef] = p
		byBase[p.BaseRef] = append(byBase[p.BaseRef], p)
	}

	seen := map[int]bool{current.Number: true}
	// Walk down toward trunk (parent PR whose HeadRef == cur.BaseRef).
	var down []StackPR
	cur := current
	for {
		parent, ok := byHead[cur.BaseRef]
		if !ok || seen[parent.Number] {
			break
		}
		seen[parent.Number] = true
		down = append(down, parent)
		cur = parent
	}
	slices.Reverse(down)

	// Walk up toward stack tip (child PR whose BaseRef == cur.HeadRef).
	var up []StackPR
	cur = current
	for {
		children := byBase[cur.HeadRef]
		var next *StackPR
		for i := range children {
			if !seen[children[i].Number] {
				next = &children[i]
				break
			}
		}
		if next == nil {
			break
		}
		seen[next.Number] = true
		up = append(up, *next)
		cur = *next
	}

	if len(down) == 0 && len(up) == 0 {
		return nil
	}
	chain := make([]StackPR, 0, len(down)+1+len(up))
	chain = append(chain, down...)
	chain = append(chain, current)
	chain = append(chain, up...)
	return chain
}
