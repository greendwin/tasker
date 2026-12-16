package task

import (
	"errors"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAliasSeq(t *testing.T) {
	cases := map[int]string{
		0: "a1", 8: "a9", 9: "a0", 10: "b1", 259: "z0",
		260: "aa1", 268: "aa9", 269: "aa0", 270: "ab1", 7019: "zz0",
	}
	for i, want := range cases {
		got := AliasSeq(i)
		if got != want {
			t.Errorf("AliasSeq(%d) = %q, want %q", i, got, want)
		}
		if !IsAlias(want) {
			t.Errorf("IsAlias(%q) = false, want true", want)
		}
	}

	seen := make(map[string]int, AliasSpace3)
	for i := 0; i < AliasSpace3; i++ {
		a := AliasSeq(i)
		if j, ok := seen[a]; ok {
			t.Fatalf("AliasSeq(%d) and AliasSeq(%d) both produced %q", j, i, a)
		}
		seen[a] = i
	}
}

func TestAliasSeqPanicsAboveTheSpace(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("AliasSeq(AliasSpace3) did not panic")
		}
	}()
	AliasSeq(AliasSpace3)
}

func TestIsAlias(t *testing.T) {
	yes := []string{"a1", "z0", "aa1", "zz0", "bc5"}
	no := []string{"", "a", "1", "ab", "abc1", "A1", "a1a", "1a", "-1", "a-1"}
	for _, s := range yes {
		if !IsAlias(s) {
			t.Errorf("IsAlias(%q) = false, want true", s)
		}
	}
	for _, s := range no {
		if IsAlias(s) {
			t.Errorf("IsAlias(%q) = true, want false", s)
		}
	}
}

// boardWithAliases builds a board with one open task per alias in aliases,
// each task's id derived from its alias so every task is distinct.
func boardWithAliases(aliases map[string]bool) *Board {
	snaps := make([]Snapshot, 0, len(aliases))
	for a := range aliases {
		snaps = append(snaps, Snapshot{
			ID:     "id-" + a,
			Labels: []string{AliasPrefix + a},
		})
	}
	return NewBoard(snaps)
}

func TestAllocateAliasNeverCollidesAndSpreadsOut(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	b := NewBoard(nil)
	seen := map[string]bool{}
	firstLetters := map[byte]bool{}
	for i := 0; i < 50; i++ {
		a, reclaimed, err := b.AllocateAlias(r)
		if err != nil {
			t.Fatalf("AllocateAlias: %v", err)
		}
		if reclaimed != nil {
			t.Fatalf("nothing to reclaim yet, got %v", reclaimed)
		}
		if seen[a] {
			t.Fatalf("allocated %q twice", a)
		}
		seen[a] = true
		firstLetters[a[0]] = true
		b = boardWithAliases(seen)
	}
	if len(firstLetters) <= 10 {
		t.Errorf("allocation looks sequential: only %d distinct first letters across 50 allocations", len(firstLetters))
	}
}

// The alias space is finite, and a board holding every one of its 7020 slots
// has nothing left to hand out. That is not a board anyone has today, but a
// command-line tool that panics is worse than one that says what happened, so
// exhaustion is an error the caller can act on.
func TestAllocateAliasReportsAnExhaustedSpace(t *testing.T) {
	all := make(map[string]bool, AliasSpace3)
	for i := 0; i < AliasSpace3; i++ {
		all[AliasSeq(i)] = true
	}
	b := boardWithAliases(all)

	alias, reclaimed, err := b.AllocateAlias(rand.New(rand.NewSource(1)))

	if !errors.Is(err, ErrAliasSpaceExhausted) {
		t.Fatalf("err = %v, want ErrAliasSpaceExhausted", err)
	}
	if alias != "" {
		t.Errorf("alias = %q, want none", alias)
	}
	if reclaimed != nil {
		t.Errorf("reclaimed = %v, want nil: every holder is open", reclaimed)
	}
}

// snapsWithAllTwoCharAliases returns one task per two-character alias slot.
// openIdx marks the indexes (into AliasSeq order) that should be open;
// every other index is closed, with its CreatedAt and Status as given by
// closedAt (keyed by alias).
func snapsWithAllTwoCharAliases(closedAt map[string]struct {
	at     time.Time
	status Status
}) []Snapshot {
	snaps := make([]Snapshot, 0, AliasSpace2)
	for i := 0; i < AliasSpace2; i++ {
		a := AliasSeq(i)
		s := Snapshot{
			ID:     "id-" + a,
			Labels: []string{AliasPrefix + a},
		}
		if c, ok := closedAt[a]; ok {
			s.Closed = true
			s.CreatedAt = c.at
			if c.status == StatusCancelled {
				s.Labels = append(s.Labels, StatusPrefix+"cancelled")
			}
		}
		snaps = append(snaps, s)
	}
	return snaps
}

func TestAllocateAliasReclaimsFromTheOldestClosedTask(t *testing.T) {
	jan := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	feb := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	mar := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)

	closed := map[string]struct {
		at     time.Time
		status Status
	}{
		"a1": {jan, StatusDone},
		"a2": {feb, StatusCancelled},
		"a3": {mar, StatusDone},
	}
	b := NewBoard(snapsWithAllTwoCharAliases(closed))

	alias, reclaimed, err := b.AllocateAlias(rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatalf("AllocateAlias: %v", err)
	}
	if reclaimed == nil {
		t.Fatalf("want a reclaimed task, got nil")
	}
	if reclaimed.ID != "id-a1" {
		t.Errorf("reclaimed from %q, want %q", reclaimed.ID, "id-a1")
	}
	if alias != "a1" {
		t.Errorf("alias = %q, want %q", alias, "a1")
	}

	// Rebuild as if a1's label had been stripped, and retry.
	delete(closed, "a1")
	b2 := NewBoard(snapsWithAllTwoCharAliases(closed))
	alias2, reclaimed2, err := b2.AllocateAlias(rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatalf("AllocateAlias: %v", err)
	}
	if reclaimed2 == nil || reclaimed2.ID != "id-a2" {
		t.Fatalf("second reclaim = %v, want id-a2", reclaimed2)
	}
	if alias2 != "a2" {
		t.Errorf("alias2 = %q, want %q", alias2, "a2")
	}
}

func TestAllocateAliasFallsBackToThreeCharactersWhenAllHoldersAreOpen(t *testing.T) {
	b := NewBoard(snapsWithAllTwoCharAliases(nil))

	alias, reclaimed, err := b.AllocateAlias(rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatalf("AllocateAlias: %v", err)
	}
	if reclaimed != nil {
		t.Errorf("reclaimed = %v, want nil", reclaimed)
	}
	if len(alias) != 3 {
		t.Errorf("alias = %q, want 3 characters", alias)
	}
	if !IsAlias(alias) {
		t.Errorf("IsAlias(%q) = false, want true", alias)
	}
}

func TestDuplicateAliasLowestIDKeepsIt(t *testing.T) { // Review Focus 2
	b := NewBoard([]Snapshot{
		// bbb is closed, so losing c4 leaves it without an alias.
		{ID: "bbb", Closed: true, Labels: []string{"t:alias:c4", "t:ord:a"}},
		{ID: "aaa", Labels: []string{"t:alias:c4", "t:ord:a"}},
	})

	if got := b.Tasks["aaa"].Alias; got != "c4" {
		t.Errorf("aaa.Alias = %q, want %q", got, "c4")
	}
	if got := b.Tasks["bbb"].Alias; got != "" {
		t.Errorf("bbb.Alias = %q, want empty", got)
	}

	got, err := b.Resolve("c4")
	if err != nil {
		t.Fatalf("Resolve(c4) error: %v", err)
	}
	if got.ID != "aaa" {
		t.Errorf("Resolve(c4) = %q, want aaa", got.ID)
	}

	if len(b.Repairs) != 1 {
		t.Fatalf("len(Repairs) = %d, want 1: %v", len(b.Repairs), b.Repairs)
	}
	if !strings.Contains(b.Repairs[0].Message, "bbb") {
		t.Errorf("Repairs[0].Message = %q, want it to mention %q", b.Repairs[0].Message, "bbb")
	}

	// c4 counts as taken, so AllocateAlias never returns it.
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 500; i++ {
		a, _, _ := b.AllocateAlias(r)
		if a == "c4" {
			t.Fatalf("AllocateAlias returned claimed alias %q", a)
		}
	}
}

func repairsOf(b *Board, id string) []Repair {
	var out []Repair
	for _, r := range b.Repairs {
		if r.TaskID == id {
			out = append(out, r)
		}
	}
	return out
}

func TestOpenTaskWithoutAliasGetsTheFirstFreeOne(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "a1id", Labels: []string{"t:alias:a1", "t:ord:a"}},
		{ID: "xxx", Labels: []string{"t:ord:b"}},
		{ID: "yyy", Closed: true, Labels: []string{"t:ord:c"}},
	})

	if got := b.Tasks["xxx"].Alias; got != "a2" {
		t.Errorf("X.Alias = %q, want a2", got)
	}
	if got := b.Tasks["yyy"].Alias; got != "" {
		t.Errorf("closed Y.Alias = %q, want none", got)
	}
	got := repairsOf(b, "xxx")
	if len(got) != 1 || len(got[0].Add) != 1 || got[0].Add[0] != "t:alias:a2" {
		t.Errorf("repairs of X = %+v, want one adding t:alias:a2", got)
	}
	if len(b.Repairs) != 1 {
		t.Errorf("len(Repairs) = %d, want 1: %v", len(b.Repairs), b.Repairs)
	}
}

func TestMissingAliasesGoOldestFirst(t *testing.T) {
	jan := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	snaps := []Snapshot{
		{ID: "ccc", CreatedAt: jan.Add(time.Hour), Labels: []string{"t:ord:a"}},
		{ID: "bbb", CreatedAt: jan, Labels: []string{"t:ord:b"}},
		{ID: "aaa", CreatedAt: jan, Labels: []string{"t:ord:c"}},
	}
	for run := 0; run < 2; run++ {
		b := NewBoard(snaps)
		for id, want := range map[string]string{"aaa": "a1", "bbb": "a2", "ccc": "a3"} {
			if got := b.Tasks[id].Alias; got != want {
				t.Errorf("run %d: %s.Alias = %q, want %q", run, id, got, want)
			}
		}
	}
}

func TestMissingAliasSkipsStubsAndTakenAliases(t *testing.T) {
	b := NewBoardWith([]Snapshot{
		{ID: "old", Closed: true, Labels: []string{"t:alias:a1", "t:ord:a"}},
		{ID: "new", Labels: []string{"t:ord:b"}},
	}, []Unreadable{{ID: "stub"}})

	if got := b.Tasks["old"].Alias; got != "a1" {
		t.Errorf("closed holder lost its alias: %q", got)
	}
	if got := b.Tasks["new"].Alias; got != "a2" {
		t.Errorf("new.Alias = %q, want a2", got)
	}
	if got := b.Tasks["stub"].Alias; got != "" {
		t.Errorf("stub.Alias = %q, want none", got)
	}
	if len(repairsOf(b, "stub")) != 0 {
		t.Errorf("stub was repaired: %v", b.Repairs)
	}
}

func TestMissingAliasMovesToThreeCharacters(t *testing.T) {
	var snaps []Snapshot
	for i := 0; i < AliasSpace2; i++ {
		snaps = append(snaps, Snapshot{ID: "id-" + AliasSeq(i), Labels: []string{AliasPrefix + AliasSeq(i), "t:ord:a"}})
	}
	snaps = append(snaps, Snapshot{ID: "zzz", Labels: []string{"t:ord:b"}})

	if got := NewBoard(snaps).Tasks["zzz"].Alias; got != "aa1" {
		t.Errorf("Alias = %q, want aa1", got)
	}
}

func TestDuplicateLoserGetsAFreshAlias(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "aaa", Labels: []string{"t:alias:a1", "t:ord:a"}},
		{ID: "bbb", Labels: []string{"t:alias:a1", "t:ord:b"}},
	})

	if got := b.Tasks["bbb"].Alias; got != "a2" {
		t.Fatalf("bbb.Alias = %q, want a2", got)
	}
	var add, remove []string
	for _, r := range repairsOf(b, "bbb") {
		add = append(add, r.Add...)
		remove = append(remove, r.Remove...)
	}
	if len(add) != 1 || add[0] != "t:alias:a2" || len(remove) != 1 || remove[0] != "t:alias:a1" {
		t.Errorf("repairs of bbb: add %v remove %v, want add t:alias:a2 remove t:alias:a1", add, remove)
	}
}

// aliased gives every open task without an alias one of the three-character
// aliases, so a test of some other repair is not also a test of the alias
// repair. Snapshots that already carry an alias, and closed ones, are as they were.
func aliased(snaps []Snapshot) []Snapshot {
	out := make([]Snapshot, len(snaps))
	for i, s := range snaps {
		out[i] = s
		if s.Closed || slices.ContainsFunc(s.Labels, func(l string) bool { return strings.HasPrefix(l, AliasPrefix) }) {
			continue
		}
		out[i].Labels = append(slices.Clone(s.Labels), AliasPrefix+AliasSeq(AliasSpace2+i))
	}
	return out
}

func newAliasedBoard(snaps []Snapshot) *Board { return NewBoard(aliased(snaps)) }

func newAliasedBoardWith(snaps []Snapshot, unreadable []Unreadable) *Board {
	return NewBoardWith(aliased(snaps), unreadable)
}
