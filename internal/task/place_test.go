package task

import (
	"sort"
	"testing"
)

// mkTask builds a bare *Task carrying only the fields place.go cares about:
// its id, which is both its identity and the sortSiblings tiebreaker, and
// its t:ord: key.
func mkTask(id, ord string) *Task {
	return &Task{ID: id, Ord: ord}
}

// placementOf returns the Placement for id in got, and false if id has none
// — the common shape every test below needs, since a Placement slice is
// unordered with respect to which tasks it mentions.
func placementOf(got []Placement, id string) (Placement, bool) {
	for _, p := range got {
		if p.Task.ID == id {
			return p, true
		}
	}
	return Placement{}, false
}

func TestPlaceAfterPutsTheMovedTasksDirectlyAfterTheAnchor(t *testing.T) {
	a, b, c, d := mkTask("a", "a"), mkTask("b", "b"), mkTask("c", "c"), mkTask("d", "d")
	siblings := []*Task{a, b, c, d}

	got, err := PlaceAfter(siblings, c, []*Task{a})
	if err != nil {
		t.Fatalf("PlaceAfter: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d placements, want 1: %+v", len(got), got)
	}
	p := got[0]
	if p.Task != a {
		t.Fatalf("placement is for %s, want a", p.Task.ID)
	}
	if !(c.Ord < p.Ord && p.Ord < d.Ord) {
		t.Errorf("Ord %q is not strictly between %q and %q", p.Ord, c.Ord, d.Ord)
	}
}

func TestPlaceAfterKeepsTheGivenOrderOfSeveralMovedTasks(t *testing.T) {
	a, b, c, d := mkTask("a", "a"), mkTask("b", "b"), mkTask("c", "c"), mkTask("d", "d")
	siblings := []*Task{a, b, c, d}

	got, err := PlaceAfter(siblings, d, []*Task{c, a})
	if err != nil {
		t.Fatalf("PlaceAfter: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d placements, want 2: %+v", len(got), got)
	}
	pc, ok := placementOf(got, "c")
	if !ok {
		t.Fatalf("no placement for c: %+v", got)
	}
	pa, ok := placementOf(got, "a")
	if !ok {
		t.Fatalf("no placement for a: %+v", got)
	}
	if !(d.Ord < pc.Ord && pc.Ord < pa.Ord) {
		t.Errorf("want d.Ord < c's new Ord < a's new Ord, got d=%q c=%q a=%q", d.Ord, pc.Ord, pa.Ord)
	}
}

func TestPlaceAfterTouchesNothingButTheMovedTasks(t *testing.T) {
	a, b, c := mkTask("a", "a"), mkTask("b", "b"), mkTask("c", "c")
	siblings := []*Task{a, b, c}

	got, err := PlaceAfter(siblings, a, []*Task{c})
	if err != nil {
		t.Fatalf("PlaceAfter: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d placements, want 1: %+v", len(got), got)
	}
	if got[0].Task != c {
		t.Fatalf("placement is for %s, want c", got[0].Task.ID)
	}
	if b.Ord != "b" {
		t.Errorf("b.Ord changed to %q", b.Ord)
	}
}

func TestPlaceAfterSkipsTheMovedTasksWhenItLooksForTheNextNeighbour(t *testing.T) {
	a, b, c := mkTask("a", "a"), mkTask("b", "b"), mkTask("c", "c")
	siblings := []*Task{a, b, c}

	// b and c are already directly after a, in that order: moving them
	// "after a" again must be a no-op. A buggy implementation that looks
	// for the next neighbour in the original sibling list, rather than in
	// the target order with the moved tasks excluded, would try to place b
	// between a and b — itself — and either refuse or misorder.
	got, err := PlaceAfter(siblings, a, []*Task{b, c})
	if err != nil {
		t.Fatalf("PlaceAfter: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %d placements, want 0 (no-op): %+v", len(got), got)
	}
}

func TestPlaceAfterIsEmptyWhenTheTasksAreAlreadyThere(t *testing.T) {
	a, b := mkTask("a", "a"), mkTask("b", "b")
	siblings := []*Task{a, b}

	got, err := PlaceAfter(siblings, a, []*Task{b})
	if err != nil {
		t.Fatalf("PlaceAfter: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %d placements, want 0 (no-op): %+v", len(got), got)
	}
}

func TestPlaceAfterRenormalisesWhenNoKeyFits(t *testing.T) {
	a, b, c := mkTask("a", "a"), mkTask("b", "b"), mkTask("c", "c")
	d := mkTask("d", "a") // shares a's key, as two worktrees inserting concurrently produce
	// Board order is (Ord, ID) ascending: a and d tie on "a", id a < d.
	siblings := []*Task{a, d, b, c}

	got, err := PlaceAfter(siblings, a, []*Task{c})
	if err != nil {
		t.Fatalf("PlaceAfter: %v", err)
	}
	if len(got) != 4 {
		t.Fatalf("got %d placements, want 4 (every sibling renormalised): %+v", len(got), got)
	}

	want := []string{"a", "c", "d", "b"} // target order: a, then c spliced after it, then d, b
	order := append([]*Task(nil), siblings...)
	for _, p := range got {
		for i, s := range order {
			if s == p.Task {
				order[i] = &Task{ID: s.ID, Ord: p.Ord}
			}
		}
	}
	byID := make(map[string]*Task, len(order))
	for _, s := range order {
		byID[s.ID] = s
	}
	for i := 1; i < len(want); i++ {
		prevOrd, curOrd := byID[want[i-1]].Ord, byID[want[i]].Ord
		if !(prevOrd < curOrd) {
			t.Errorf("want %s.Ord < %s.Ord, got %q and %q", want[i-1], want[i], prevOrd, curOrd)
		}
	}
}

func TestPlaceAfterRenormalisesAroundAnUnkeyedSibling(t *testing.T) {
	a, b := mkTask("a", "a"), mkTask("b", "")
	siblings := []*Task{a, b}

	got, err := PlaceAfter(siblings, b, []*Task{a})
	if err != nil {
		t.Fatalf("PlaceAfter: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d placements, want 2 (b needs a key too): %+v", len(got), got)
	}
	pb, ok := placementOf(got, "b")
	if !ok {
		t.Fatalf("no placement for b: %+v", got)
	}
	pa, ok := placementOf(got, "a")
	if !ok {
		t.Fatalf("no placement for a: %+v", got)
	}
	if !(pb.Ord < pa.Ord) {
		t.Errorf("want b's new Ord < a's new Ord, got b=%q a=%q", pb.Ord, pa.Ord)
	}
}

func TestPlaceFrontLeadsTheSiblingBlock(t *testing.T) {
	a, b, c := mkTask("a", "a"), mkTask("b", "b"), mkTask("c", "c")
	siblings := []*Task{a, b, c}

	got, err := PlaceFront(siblings, []*Task{c})
	if err != nil {
		t.Fatalf("PlaceFront: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d placements, want 1: %+v", len(got), got)
	}
	if got[0].Task != c {
		t.Fatalf("placement is for %s, want c", got[0].Task.ID)
	}
	if !(got[0].Ord < a.Ord) {
		t.Errorf("c's new Ord %q is not before a.Ord %q", got[0].Ord, a.Ord)
	}

	a2, b2, c2 := mkTask("a", "a"), mkTask("b", "b"), mkTask("c", "c")
	siblings2 := []*Task{a2, b2, c2}
	got2, err := PlaceFront(siblings2, []*Task{c2, b2})
	if err != nil {
		t.Fatalf("PlaceFront: %v", err)
	}
	if len(got2) != 2 {
		t.Fatalf("got %d placements, want 2: %+v", len(got2), got2)
	}
	pc, ok := placementOf(got2, "c")
	if !ok {
		t.Fatalf("no placement for c: %+v", got2)
	}
	pb, ok := placementOf(got2, "b")
	if !ok {
		t.Fatalf("no placement for b: %+v", got2)
	}
	if !(pc.Ord < pb.Ord && pb.Ord < a2.Ord) {
		t.Errorf("want c's new Ord < b's new Ord < a.Ord, got c=%q b=%q a=%q", pc.Ord, pb.Ord, a2.Ord)
	}
}

func TestPlaceFrontRenormalisesWhenThereIsNoRoomBelow(t *testing.T) {
	// b's key is deliberately not "b": SpreadKeys(2) happens to hand back
	// "b" as its first key, and a b.Ord of "b" would then survive
	// renormalisation unchanged by coincidence, which is not what this test
	// is after.
	a, b := mkTask("a", "0"), mkTask("b", "m")
	siblings := []*Task{a, b}

	got, err := PlaceFront(siblings, []*Task{b})
	if err != nil {
		t.Fatalf("PlaceFront: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d placements, want 2 (every sibling renormalised): %+v", len(got), got)
	}
	pb, ok := placementOf(got, "b")
	if !ok {
		t.Fatalf("no placement for b: %+v", got)
	}
	pa, ok := placementOf(got, "a")
	if !ok {
		t.Fatalf("no placement for a: %+v", got)
	}
	if !(pb.Ord < pa.Ord) {
		t.Errorf("want b's new Ord < a's new Ord (b leads), got b=%q a=%q", pb.Ord, pa.Ord)
	}
}

func TestPlaceRefusesATaskOutsideTheSiblingSet(t *testing.T) {
	a, b, c := mkTask("a", "a"), mkTask("b", "b"), mkTask("c", "c")
	siblings := []*Task{a, b}
	outsider := mkTask("x", "x")
	_ = c

	if _, err := PlaceAfter(siblings, outsider, []*Task{b}); err != ErrNotSibling {
		t.Errorf("anchor outside siblings: got err %v, want ErrNotSibling", err)
	}
	if _, err := PlaceAfter(siblings, a, []*Task{outsider}); err != ErrNotSibling {
		t.Errorf("moved task outside siblings: got err %v, want ErrNotSibling", err)
	}
	if _, err := PlaceAfter(siblings, a, []*Task{a}); err != ErrNotSibling {
		t.Errorf("anchor also in moving: got err %v, want ErrNotSibling", err)
	}
	if _, err := PlaceFront(siblings, []*Task{outsider}); err != ErrNotSibling {
		t.Errorf("PlaceFront moved task outside siblings: got err %v, want ErrNotSibling", err)
	}
}

func TestPlaceFrontOfALoneSiblingWritesNothing(t *testing.T) {
	// "x" is not what KeyBetween("", "") would pick, but the sibling already leads.
	a := mkTask("a", "x")

	got, err := PlaceFront([]*Task{a}, []*Task{a})
	if err != nil {
		t.Fatalf("PlaceFront: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %+v, want no placements", got)
	}
}

func TestPlaceAfterWritesNothingWhenTheMoverFollowsTheAnchorWithAGap(t *testing.T) {
	a, b, c := mkTask("a", "a"), mkTask("b", "f"), mkTask("c", "z")

	got, err := PlaceAfter([]*Task{a, b, c}, a, []*Task{b})
	if err != nil {
		t.Fatalf("PlaceAfter: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %+v, want no placements", got)
	}
}

func TestPlaceFrontStillPlacesMoversGivenOutOfOrder(t *testing.T) {
	a, b, c := mkTask("a", "a"), mkTask("b", "b"), mkTask("c", "c")

	got, err := PlaceFront([]*Task{a, b, c}, []*Task{b, a})
	if err != nil {
		t.Fatalf("PlaceFront: %v", err)
	}
	if len(got) == 0 {
		t.Fatal("got no placements, want the movers re-keyed to b, a")
	}
	// Applied, the order is b, a, c: movers first, in the order given.
	for _, p := range got {
		p.Task.Ord = p.Ord
	}
	order := []*Task{a, b, c}
	sort.Slice(order, func(i, j int) bool { return order[i].Ord < order[j].Ord })
	if order[0] != b || order[1] != a || order[2] != c {
		t.Errorf("order = %s %s %s, want b a c", order[0].ID, order[1].ID, order[2].ID)
	}
}
