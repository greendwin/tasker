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
	b := newAliasedBoard([]Snapshot{{ID: "t", Title: "orphan", Labels: []string{"t:parent:gone", "t:ord:a"}}})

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
	b := newAliasedBoard([]Snapshot{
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
		{ID: "aaa", Labels: []string{"t:parent:bbb", "t:ord:a", "t:alias:x2"}},
		{ID: "bbb", Labels: []string{"t:parent:aaa", "t:ord:a", "t:alias:x3"}},
		{ID: "ccc", Labels: []string{"t:parent:missing", "t:ord:a", "t:alias:x4"}},
		{ID: "ddd", Labels: []string{"t:alias:x1", "t:ord:a"}},
		// eee loses x1 and is given a fresh alias: two repairs, one task.
		{ID: "eee", Labels: []string{"t:alias:x1", "t:ord:b"}},
	})

	if len(b.Repairs) != 4 {
		t.Fatalf("len(Repairs) = %d, want 3: %+v", len(b.Repairs), b.Repairs)
	}

	byTask := make(map[string]Repair, len(b.Repairs))
	for _, r := range b.Repairs {
		if len(r.Remove) > 0 {
			byTask[r.TaskID] = r
		}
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
	b := newAliasedBoard([]Snapshot{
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
	b := newAliasedBoard([]Snapshot{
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
	b := newAliasedBoard([]Snapshot{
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
	b := newAliasedBoard([]Snapshot{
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

func snapOf(id string, closed bool, labels ...string) Snapshot {
	return Snapshot{ID: id, Closed: closed, Labels: append([]string{"t:ord:a"}, labels...)}
}

func pending(id string) Snapshot    { return snapOf(id, false) }
func inProgress(id string) Snapshot { return snapOf(id, false, "t:status:in-progress") }
func inReview(id string) Snapshot   { return snapOf(id, false, "t:status:in-review") }
func done(id string) Snapshot       { return snapOf(id, true) }
func cancelled(id string) Snapshot  { return snapOf(id, true, "t:status:cancelled") }

func under(s Snapshot, parent string) Snapshot {
	s.Labels = append(s.Labels, "t:parent:"+parent)
	return s
}

// The status rule: a task is never further along than the work beneath it.
func TestHealPullsBackAParentAheadOfItsWork(t *testing.T) {
	cases := []struct {
		name   string
		parent Snapshot
		child  Snapshot
		want   Status
		reopen bool
	}{
		{"done over pending", done("ppp"), pending("ccc"), StatusInProgress, true},
		{"cancelled over in-progress", cancelled("ppp"), inProgress("ccc"), StatusInProgress, true},
		{"done over in-review", done("ppp"), inReview("ccc"), StatusInReview, true},
		{"in-review over pending", inReview("ppp"), pending("ccc"), StatusInProgress, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := newAliasedBoard([]Snapshot{c.parent, under(c.child, "ppp")})
			if got := b.Tasks["ppp"].Status; got != c.want {
				t.Errorf("parent is %v, want %v", got, c.want)
			}
			if len(b.Repairs) != 1 {
				t.Fatalf("repairs = %+v, want 1", b.Repairs)
			}
			_, label := StatusLabel(c.want)
			r := b.Repairs[0]
			if r.TaskID != "ppp" || !reflect.DeepEqual(r.Add, []string{"t:status:" + label}) ||
				!reflect.DeepEqual(r.Remove, StatusLabelsExcept(label)) ||
				r.Reopen != c.reopen || r.Close {
				t.Errorf("repair = %+v", r)
			}
		})
	}
}

func TestHealLeavesAParentInReviewOverClosedWork(t *testing.T) {
	b := newAliasedBoard([]Snapshot{inReview("ppp"), under(done("ccc"), "ppp")})
	if got := b.Tasks["ppp"].Status; got != StatusInReview {
		t.Errorf("parent is %v, want in-review", got)
	}
	if len(b.Repairs) != 0 {
		t.Errorf("repairs = %+v, want none", b.Repairs)
	}
}

func TestHealNeverTouchesAnOpenParent(t *testing.T) {
	for name, snaps := range map[string][]Snapshot{
		"pending over in-review": {pending("ppp"), under(inReview("ccc"), "ppp")},
		"in-progress over done":  {inProgress("ppp"), under(done("ccc"), "ppp")},
	} {
		b := newAliasedBoard(snaps)
		if len(b.Repairs) != 0 {
			t.Errorf("%s: repairs = %+v, want none", name, b.Repairs)
		}
	}
}

func TestHealSettlesAChainInOnePassWhateverTheIDs(t *testing.T) {
	for _, g := range []string{"aaa", "zzz"} {
		b := newAliasedBoard([]Snapshot{
			done(g), under(done("mmm"), g), under(pending("ccc"), "mmm"),
		})
		for _, id := range []string{"mmm", g} {
			if got := b.Tasks[id].Status; got != StatusInProgress {
				t.Errorf("%s: %s is %v, want in-progress", g, id, got)
			}
		}
		if len(b.Repairs) != 2 {
			t.Errorf("%s: repairs = %+v, want 2", g, b.Repairs)
		}

		b = newAliasedBoard([]Snapshot{
			done(g), under(inReview("mmm"), g), under(pending("ccc"), "mmm"),
		})
		for _, id := range []string{"mmm", g} {
			if got := b.Tasks[id].Status; got != StatusInProgress {
				t.Errorf("%s (review chain): %s is %v, want in-progress", g, id, got)
			}
		}
	}
}

// A closed parent pulled back is reopened, and its repair line says so; a
// parent in review is only set back.
func TestHealReopenMessageSaysReopened(t *testing.T) {
	cases := []struct {
		parent Snapshot
		want   string
	}{
		{done("ppp"), "task ppp: is ahead of the work beneath it, reopened and set to in-progress"},
		{inReview("ppp"), "task ppp: is ahead of the work beneath it, set to in-progress"},
	}
	for _, c := range cases {
		b := newAliasedBoard([]Snapshot{c.parent, under(pending("ccc"), "ppp")})
		if len(b.Repairs) != 1 || b.Repairs[0].Message != c.want {
			t.Errorf("repairs = %+v, want one with %q", b.Repairs, c.want)
		}
	}
}

// Heal writes closes before reopens, so a task carrying both would end up
// reopened. Only duplicate categories close and only task parents reopen, so
// no task ever carries both.
func TestNoRepairBothClosesAndReopensATask(t *testing.T) {
	loser := hexID('b')
	b := NewBoard([]Snapshot{
		catSnap(hexID('a'), "Features", "a", false),
		catSnap(loser, "features", "b", false),
		under(pending("orphan"), loser),
		done("ppp"), under(pending("ccc"), "ppp"),
	})
	closes, reopens := map[string]bool{}, map[string]bool{}
	for _, r := range b.Repairs {
		closes[r.TaskID] = closes[r.TaskID] || r.Close
		reopens[r.TaskID] = reopens[r.TaskID] || r.Reopen
	}
	if !closes[loser] || !reopens["ppp"] {
		t.Fatalf("fixture lost its close or reopen: %+v", b.Repairs)
	}
	for id := range closes {
		if closes[id] && reopens[id] {
			t.Errorf("task %s is both closed and reopened: %+v", id, b.Repairs)
		}
	}
}
