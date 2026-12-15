package github

import "testing"

func TestBuildStackOrdersBottomToTop(t *testing.T) {
	open := []StackPR{
		{Number: 12, Title: "Part 3", BaseRef: "feat/p2", HeadRef: "feat/p3"},
		{Number: 10, Title: "Part 1", BaseRef: "main", HeadRef: "feat/p1"},
		{Number: 11, Title: "Part 2", BaseRef: "feat/p1", HeadRef: "feat/p2"},
		{Number: 99, Title: "Unrelated", BaseRef: "main", HeadRef: "other"},
	}
	chain := BuildStack(open, open[2])
	if len(chain) != 3 {
		t.Fatalf("expected stack of 3, got %+v", chain)
	}
	if chain[0].Number != 10 || chain[1].Number != 11 || chain[2].Number != 12 {
		t.Errorf("unexpected order: %+v", chain)
	}
}

func TestBuildStackReturnsNilForStandalonePR(t *testing.T) {
	open := []StackPR{
		{Number: 10, Title: "Solo", BaseRef: "main", HeadRef: "feat/solo"},
	}
	if chain := BuildStack(open, open[0]); len(chain) != 0 {
		t.Errorf("expected nil stack for standalone PR, got %+v", chain)
	}
}
