package task

import (
	"reflect"
	"strings"
	"testing"
)

func titlesOf(tasks []*Task) []string {
	titles := make([]string, len(tasks))
	for i, t := range tasks {
		titles[i] = t.Title
	}
	return titles
}

func idsOf(tasks []*Task) []string {
	ids := make([]string, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID
	}
	return ids
}

func TestBoardOrdersSiblingsByKeyThenID(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "ccc", Title: "third", Labels: []string{"t:ord:z"}},
		{ID: "aaa", Title: "second", Labels: []string{"t:ord:m"}},
		{ID: "bbb", Title: "first", Labels: []string{"t:ord:m"}}, // tie with aaa, loses on id
		{ID: "ddd", Title: "last", Labels: nil},                  // no ord key
	})

	want := []string{"second", "first", "third", "last"}
	got := titlesOf(b.Roots)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Roots titles = %v, want %v", got, want)
	}
}

func TestBoardNestsAndCapsDepth(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "s", Title: "story"},
		{ID: "t", Title: "task", Labels: []string{"t:parent:s"}},
		{ID: "u", Title: "subtask", Labels: []string{"t:parent:t"}},
	})

	if got := b.Depth("s"); got != 1 {
		t.Errorf("Depth(s) = %d, want 1", got)
	}
	if got := b.Depth("t"); got != 2 {
		t.Errorf("Depth(t) = %d, want 2", got)
	}
	if got := b.Depth("u"); got != 3 {
		t.Errorf("Depth(u) = %d, want 3", got)
	}

	wantAncestors := []string{"t", "s"}
	if got := idsOf(b.Ancestors("u")); !reflect.DeepEqual(got, wantAncestors) {
		t.Errorf("Ancestors(u) = %v, want %v", got, wantAncestors)
	}

	wantDescendants := []string{"t", "u"}
	if got := idsOf(b.Descendants("s")); !reflect.DeepEqual(got, wantDescendants) {
		t.Errorf("Descendants(s) = %v, want %v", got, wantDescendants)
	}

	if len(b.Roots) != 1 {
		t.Errorf("len(Roots) = %d, want 1", len(b.Roots))
	}
}

func TestBoardTreatsMissingParentAsRoot(t *testing.T) {
	b := NewBoard([]Snapshot{{ID: "t", Title: "orphan", Labels: []string{"t:parent:gone"}}})

	if len(b.Roots) != 1 {
		t.Errorf("len(Roots) = %d, want 1", len(b.Roots))
	}
	if b.Tasks["t"].ParentID != "" {
		t.Errorf("ParentID = %q, want empty", b.Tasks["t"].ParentID)
	}
	if len(b.Repairs) != 1 {
		t.Fatalf("len(Repairs) = %d, want 1: %v", len(b.Repairs), b.Repairs)
	}
	if !strings.Contains(b.Repairs[0], "t") || !strings.Contains(b.Repairs[0], "gone") {
		t.Errorf("Repairs[0] = %q, want it to mention %q and %q", b.Repairs[0], "t", "gone")
	}
}

func TestBoardBreaksParentCycle(t *testing.T) { // Review Focus 1
	b := NewBoard([]Snapshot{
		{ID: "aaa", Labels: []string{"t:parent:bbb"}},
		{ID: "bbb", Labels: []string{"t:parent:ccc"}},
		{ID: "ccc", Labels: []string{"t:parent:aaa"}},
	})

	if len(b.Roots) != 1 {
		t.Fatalf("len(Roots) = %d, want 1", len(b.Roots))
	}
	if b.Roots[0].ID != "ccc" {
		t.Errorf("Roots[0].ID = %q, want %q (greatest id in cycle)", b.Roots[0].ID, "ccc")
	}

	seen := map[string]int{}
	var walk func(ts []*Task)
	walk = func(ts []*Task) {
		for _, tk := range ts {
			seen[tk.ID]++
			walk(b.Children[tk.ID])
		}
	}
	walk(b.Roots)

	for _, id := range []string{"aaa", "bbb", "ccc"} {
		if seen[id] != 1 {
			t.Errorf("task %q reached %d times via Roots, want exactly 1", id, seen[id])
		}
	}

	if len(b.Repairs) != 1 {
		t.Errorf("len(Repairs) = %d, want 1: %v", len(b.Repairs), b.Repairs)
	}
}

func TestBoardCategoriesSortedAndDistinctExcludingEmpty(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "a", Labels: []string{"t:cat:backend"}},
		{ID: "b", Labels: []string{"t:cat:frontend"}},
		{ID: "c", Labels: []string{"t:cat:backend"}},
		{ID: "d"}, // no category
	})

	want := []string{"backend", "frontend"}
	if got := b.Categories(); !reflect.DeepEqual(got, want) {
		t.Errorf("Categories() = %v, want %v", got, want)
	}
}
