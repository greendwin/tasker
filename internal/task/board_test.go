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
	b := NewBoard([]Snapshot{{ID: "t", Title: "orphan", Labels: []string{"t:parent:gone", "t:ord:a"}}})

	if len(b.Roots) != 1 {
		t.Errorf("len(Roots) = %d, want 1", len(b.Roots))
	}
	if b.Tasks["t"].ParentID != "" {
		t.Errorf("ParentID = %q, want empty", b.Tasks["t"].ParentID)
	}
	if len(b.Repairs) != 1 {
		t.Fatalf("len(Repairs) = %d, want 1: %v", len(b.Repairs), b.Repairs)
	}
	if !strings.Contains(b.Repairs[0].Message, "t") || !strings.Contains(b.Repairs[0].Message, "gone") {
		t.Errorf("Repairs[0].Message = %q, want it to mention %q and %q", b.Repairs[0].Message, "t", "gone")
	}
}

func TestBoardBreaksParentCycle(t *testing.T) { // Review Focus 1
	b := NewBoard([]Snapshot{
		{ID: "aaa", Labels: []string{"t:parent:bbb", "t:ord:a"}},
		{ID: "bbb", Labels: []string{"t:parent:ccc", "t:ord:a"}},
		{ID: "ccc", Labels: []string{"t:parent:aaa", "t:ord:a"}},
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

// A board with a parent link to a missing id, a two-task cycle, and two
// tasks claiming one alias. Each repair's Remove names the exact label
// string that caused it — "t:parent:<missing id>", "t:parent:<id>",
// "t:alias:<alias>" — and its TaskID is the task that carries it.
func TestRepairsCarryTheLabelsThatWouldFixThem(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "aaa", Labels: []string{"t:parent:bbb", "t:ord:a"}},
		{ID: "bbb", Labels: []string{"t:parent:aaa", "t:ord:a"}},
		{ID: "ccc", Labels: []string{"t:parent:missing", "t:ord:a"}},
		{ID: "ddd", Labels: []string{"t:alias:x1", "t:ord:a"}},
		{ID: "eee", Labels: []string{"t:alias:x1", "t:ord:b"}},
	})

	if len(b.Repairs) != 3 {
		t.Fatalf("len(Repairs) = %d, want 3: %+v", len(b.Repairs), b.Repairs)
	}

	byTask := make(map[string]Repair, len(b.Repairs))
	for _, r := range b.Repairs {
		byTask[r.TaskID] = r
	}

	// dropped parent link: ccc carries the label pointing at the missing id.
	if r, ok := byTask["ccc"]; !ok {
		t.Errorf("no repair for ccc: %+v", b.Repairs)
	} else if want := []string{"t:parent:missing"}; !reflect.DeepEqual(r.Remove, want) {
		t.Errorf("ccc.Remove = %v, want %v", r.Remove, want)
	}

	// broken cycle: bbb is the greater id of {aaa, bbb}, so bbb is the one
	// whose t:parent: label is actually cleared.
	if r, ok := byTask["bbb"]; !ok {
		t.Errorf("no repair for bbb: %+v", b.Repairs)
	} else if want := []string{"t:parent:aaa"}; !reflect.DeepEqual(r.Remove, want) {
		t.Errorf("bbb.Remove = %v, want %v", r.Remove, want)
	}

	// duplicate alias: ddd sorts lower than eee, so eee loses its alias.
	if r, ok := byTask["eee"]; !ok {
		t.Errorf("no repair for eee: %+v", b.Repairs)
	} else if want := []string{"t:alias:x1"}; !reflect.DeepEqual(r.Remove, want) {
		t.Errorf("eee.Remove = %v, want %v", r.Remove, want)
	}
}

// A task whose labels name a parent twice — the state two worktrees that
// both reparented it leave behind. The board parents it by the label added
// last, and the repair removes the losing label in full, so writing the
// repair back actually resolves the duplicate instead of leaving the loser
// to be found again on the next read.
func TestADuplicateReservedLabelBecomesARepair(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "aaa", Labels: []string{"t:ord:a"}},
		{ID: "bbb", Labels: []string{"t:ord:b"}},
		{ID: "ccc", Labels: []string{"t:ord:c", "t:parent:bbb", "t:parent:aaa"}},
	})

	if len(b.Repairs) != 1 {
		t.Fatalf("len(Repairs) = %d, want 1: %+v", len(b.Repairs), b.Repairs)
	}
	r := b.Repairs[0]
	if r.TaskID != "ccc" {
		t.Errorf("TaskID = %q, want %q", r.TaskID, "ccc")
	}
	if want := []string{ParentPrefix + "bbb"}; !reflect.DeepEqual(r.Remove, want) {
		t.Errorf("Remove = %v, want %v", r.Remove, want)
	}
	if len(r.Add) != 0 {
		t.Errorf("Add = %v, want nothing added", r.Add)
	}
	if !strings.Contains(r.Message, "ccc") || !strings.Contains(r.Message, ParentPrefix) {
		t.Errorf("Message = %q, want it to name the task and the field", r.Message)
	}

	if got := b.Tasks["ccc"].ParentID; got != "aaa" {
		t.Errorf("ccc.ParentID = %q, want the last-added parent %q", got, "aaa")
	}
	if got := idsOf(b.Children["aaa"]); !reflect.DeepEqual(got, []string{"ccc"}) {
		t.Errorf("children of aaa = %v, want [ccc]", got)
	}
}

// Roots a:"a" b:"b" and c with no Ord at all. A repair for c adds a t:ord:
// label whose key sorts after "b", and c.Ord is that key on the board, so
// the tree is drawn in the order the repair would make permanent.
func TestAMissingOrderKeyIsRepairedToLast(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "a", Labels: []string{"t:ord:a"}},
		{ID: "b", Labels: []string{"t:ord:b"}},
		{ID: "c"},
	})

	if len(b.Repairs) != 1 {
		t.Fatalf("len(Repairs) = %d, want 1: %+v", len(b.Repairs), b.Repairs)
	}
	r := b.Repairs[0]
	if r.TaskID != "c" {
		t.Errorf("TaskID = %q, want %q", r.TaskID, "c")
	}
	wantKey := KeyAfter("b")
	if want := []string{OrdPrefix + wantKey}; !reflect.DeepEqual(r.Add, want) {
		t.Errorf("Add = %v, want %v", r.Add, want)
	}
	if got := b.Tasks["c"].Ord; got != wantKey {
		t.Errorf("c.Ord = %q, want %q", got, wantKey)
	}

	want := []string{"a", "b", "c"}
	if got := idsOf(b.Roots); !reflect.DeepEqual(got, want) {
		t.Errorf("Roots ids = %v, want %v", got, want)
	}
}

// Roots a:"a", plus b and c with no Ord. Two repairs, with keys that are
// distinct, both after "a", and ascending in (ID) order — the order the
// unkeyed tasks already sorted in.
func TestSeveralMissingOrderKeysGetDistinctAscendingKeys(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "a", Labels: []string{"t:ord:a"}},
		{ID: "b"},
		{ID: "c"},
	})

	if len(b.Repairs) != 2 {
		t.Fatalf("len(Repairs) = %d, want 2: %+v", len(b.Repairs), b.Repairs)
	}

	keyFor := make(map[string]string, len(b.Repairs))
	for _, r := range b.Repairs {
		if len(r.Add) != 1 {
			t.Fatalf("Add = %v, want exactly one label", r.Add)
		}
		keyFor[r.TaskID] = strings.TrimPrefix(r.Add[0], OrdPrefix)
	}

	if keyFor["b"] <= "a" {
		t.Errorf("b's key %q does not sort after %q", keyFor["b"], "a")
	}
	if keyFor["c"] <= keyFor["b"] {
		t.Errorf("c's key %q does not sort after b's key %q", keyFor["c"], keyFor["b"])
	}
	if b.Tasks["b"].Ord != keyFor["b"] || b.Tasks["c"].Ord != keyFor["c"] {
		t.Errorf("Ord fields do not match the repairs' Add keys")
	}
}

// fillMissingOrderKeys walks b.Children as well as b.Roots: a child with no
// t:ord: key at all is given one that sorts it last among its siblings,
// exactly as an unkeyed root is.
func TestAnUnkeyedChildGetsAnOrderKey(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "s", Labels: []string{"t:ord:a"}},
		{ID: "t1", Labels: []string{"t:parent:s", "t:ord:a"}},
		{ID: "t2", Labels: []string{"t:parent:s"}}, // no ord key
	})

	if len(b.Repairs) != 1 {
		t.Fatalf("len(Repairs) = %d, want 1: %+v", len(b.Repairs), b.Repairs)
	}
	r := b.Repairs[0]
	if r.TaskID != "t2" {
		t.Errorf("TaskID = %q, want %q", r.TaskID, "t2")
	}
	wantKey := KeyAfter("a")
	if want := []string{OrdPrefix + wantKey}; !reflect.DeepEqual(r.Add, want) {
		t.Errorf("Add = %v, want %v", r.Add, want)
	}
	if got := b.Tasks["t2"].Ord; got != wantKey {
		t.Errorf("t2.Ord = %q, want %q", got, wantKey)
	}

	want := []string{"t1", "t2"}
	if got := idsOf(b.Children["s"]); !reflect.DeepEqual(got, want) {
		t.Errorf("children of s = %v, want %v", got, want)
	}
}

// The ordinary case: every task keyed, parented and aliased — len(Repairs)
// == 0. A board that repairs itself on every read would make every command
// write.
func TestAKeyedBoardNeedsNoRepairs(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "aaa", Labels: []string{"t:ord:a", "t:alias:x1"}},
		{ID: "bbb", Labels: []string{"t:ord:b", "t:alias:x2", "t:parent:aaa"}},
	})

	if len(b.Repairs) != 0 {
		t.Errorf("len(Repairs) = %d, want 0: %+v", len(b.Repairs), b.Repairs)
	}
}

// p4: a parent is never in review; one found there is repaired to in progress.
func TestAParentInReviewIsRepaired(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "ppp", Labels: []string{"t:ord:a", "t:status:in-review"}},
		{ID: "ccc", Labels: []string{"t:ord:a", "t:parent:ppp"}},
	})
	if got := b.Tasks["ppp"].Status; got != StatusInProgress {
		t.Errorf("parent is %v, want in-progress", got)
	}
	if len(b.Repairs) != 1 {
		t.Fatalf("repairs = %+v, want 1", b.Repairs)
	}
	r := b.Repairs[0]
	if r.TaskID != "ppp" || !reflect.DeepEqual(r.Add, []string{"t:status:in-progress"}) ||
		!reflect.DeepEqual(r.Remove, []string{"t:status:in-review"}) || r.Close {
		t.Errorf("repair = %+v", r)
	}
}

// Review Focus 2: over closed children only, the parent is done instead.
func TestAParentInReviewOverClosedChildrenIsRepairedToDone(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "ppp", Labels: []string{"t:ord:a", "t:status:in-review"}},
		{ID: "ccc", Closed: true, Labels: []string{"t:ord:a", "t:parent:ppp"}},
	})
	if got := b.Tasks["ppp"].Status; got != StatusDone {
		t.Errorf("parent is %v, want done", got)
	}
	if len(b.Repairs) != 1 {
		t.Fatalf("repairs = %+v, want 1", b.Repairs)
	}
	r := b.Repairs[0]
	if r.TaskID != "ppp" || len(r.Add) != 0 ||
		!reflect.DeepEqual(r.Remove, []string{"t:status:in-review"}) || !r.Close {
		t.Errorf("repair = %+v", r)
	}
}

// Final review: the result does not depend on ids — a grandparent in review
// over a parent in review over closed work heals to done either way.
func TestReviewHealIsBottomUp(t *testing.T) {
	for _, g := range []string{"aaa", "zzz"} {
		b := NewBoard([]Snapshot{
			{ID: g, Labels: []string{"t:ord:a", "t:status:in-review"}},
			{ID: "mmm", Labels: []string{"t:ord:a", "t:parent:" + g, "t:status:in-review"}},
			{ID: "ccc", Closed: true, Labels: []string{"t:ord:a", "t:parent:mmm"}},
		})
		if got := b.Tasks[g].Status; got != StatusDone {
			t.Errorf("grandparent %s is %v, want done", g, got)
		}
	}
}

// Final review: a parent healed to done closes an open ancestor left with
// only closed work beneath it, as a close does.
func TestReviewHealClosesAFinishedAncestor(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "ggg", Labels: []string{"t:ord:a", "t:status:in-progress"}},
		{ID: "ppp", Labels: []string{"t:ord:a", "t:parent:ggg", "t:status:in-review"}},
		{ID: "ccc", Closed: true, Labels: []string{"t:ord:a", "t:parent:ppp"}},
	})
	if got := b.Tasks["ggg"].Status; got != StatusDone {
		t.Fatalf("grandparent is %v, want done", got)
	}
	var r *Repair
	for i := range b.Repairs {
		if b.Repairs[i].TaskID == "ggg" {
			r = &b.Repairs[i]
		}
	}
	if r == nil || !r.Close || !reflect.DeepEqual(r.Remove, []string{"t:status:in-progress"}) {
		t.Errorf("grandparent repair = %+v", r)
	}
}
