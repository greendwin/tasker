package task

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const stubID = "5eb0000000000000000000000000000000000000"

func stubBoard(extra ...Snapshot) *Board {
	return NewBoardWith(aliased(extra), []Unreadable{{ID: stubID, Newer: true}})
}

func TestStubKeepsItsChildren(t *testing.T) {
	b := stubBoard(under(pending("k9"), stubID))
	s := b.Tasks[stubID]
	if s == nil || s.Unreadable == nil || !s.Unreadable.Newer {
		t.Fatalf("stub = %+v", s)
	}
	if got := idsOf(b.Children[stubID]); !reflect.DeepEqual(got, []string{"k9"}) {
		t.Errorf("children = %v", got)
	}
	if b.Tasks["k9"].ParentID != stubID {
		t.Errorf("parent = %q", b.Tasks["k9"].ParentID)
	}
	if len(b.Repairs) != 0 {
		t.Errorf("repairs = %v", b.Repairs)
	}
	if d := b.Depth("k9"); d != 2 {
		t.Errorf("depth = %d", d)
	}
	if got := b.Ancestors("k9"); len(got) != 1 || got[0] != s {
		t.Errorf("ancestors = %v", got)
	}
}

func TestStubIsAPendingRootWithNoKey(t *testing.T) {
	b := stubBoard(under(done("k9"), stubID), pending("a1"))
	s := b.Tasks[stubID]
	if !slices.Contains(b.Roots, s) {
		t.Errorf("stub not in roots")
	}
	if s.Status != StatusPending || s.Ord != "" || s.Alias != "" || s.Title != "" || s.ParentID != "" {
		t.Errorf("stub = %+v", s)
	}
	if len(b.Repairs) != 0 {
		t.Errorf("repairs = %v", b.Repairs)
	}
	if got := b.Stubs(); len(got) != 1 || got[0] != s {
		t.Errorf("Stubs = %v", got)
	}
}

func TestStoryFiledUnderAStub(t *testing.T) {
	b := stubBoard(snapOf("s1", false, "t:cat:"+stubID))
	story := b.Tasks["s1"]
	if got := b.FiledUnder[stubID]; len(got) != 1 || got[0] != story {
		t.Errorf("FiledUnder = %v", got)
	}
	if story.CatID != UnreadableGroup {
		t.Errorf("CatID = %q", story.CatID)
	}
	if len(b.Repairs) != 0 {
		t.Errorf("repairs = %v", b.Repairs)
	}
}

const stubID2 = "4ab0000000000000000000000000000000000000"

// filed is a root story with the given ord key filed under stub.
func filed(id, ord, stub string) Snapshot {
	return Snapshot{ID: id, Labels: []string{"t:ord:" + ord, "t:cat:" + stub}}
}

func TestFiledUnderOrdersSeveralStoriesUnderOneStub(t *testing.T) {
	b := stubBoard(filed("s3", "c", stubID), filed("s1", "a", stubID), filed("s2", "b", stubID))
	if got := idsOf(b.FiledUnder[stubID]); !reflect.DeepEqual(got, []string{"s1", "s2", "s3"}) {
		t.Errorf("FiledUnder = %v, want the stories in Ord order", got)
	}
}

func TestFiledUnderSortsSeveralStubs(t *testing.T) {
	b := NewBoardWith(
		[]Snapshot{filed("s1", "b", stubID), filed("s2", "a", stubID2), filed("s3", "a", stubID)},
		[]Unreadable{{ID: stubID, Newer: true}, {ID: stubID2, Newer: true}})
	if got := idsOf(b.FiledUnder[stubID]); !reflect.DeepEqual(got, []string{"s3", "s1"}) {
		t.Errorf("FiledUnder[%s] = %v, want [s3 s1]", stubID[:7], got)
	}
	if got := idsOf(b.FiledUnder[stubID2]); !reflect.DeepEqual(got, []string{"s2"}) {
		t.Errorf("FiledUnder[%s] = %v, want [s2]", stubID2[:7], got)
	}
	if got := idsOf(b.Stubs()); !reflect.DeepEqual(got, []string{stubID2, stubID}) {
		t.Errorf("Stubs = %v, want them sorted by id", got)
	}
}

func TestResolveRefusesAStub(t *testing.T) {
	b := stubBoard()
	for _, ref := range []string{stubID, stubID[:7], "/" + stubID} {
		_, err := b.Resolve(ref)
		if !errors.Is(err, ErrUnreadable) || err.Error() != "tasker: "+stubID[:7]+" needs a newer tasker" {
			t.Errorf("Resolve(%q) err = %v", ref, err)
		}
	}
	_, err := b.ResolveCategory(stubID)
	if !errors.Is(err, ErrUnreadable) || err.Error() != "tasker: "+stubID[:7]+" needs a newer tasker" {
		t.Errorf("ResolveCategory err = %v", err)
	}
	d := NewBoardWith(nil, []Unreadable{{ID: stubID}})
	_, err = d.Resolve(stubID)
	if !errors.Is(err, ErrUnreadable) || err.Error() != "tasker: "+stubID[:7]+" cannot be read" {
		t.Errorf("damaged err = %v", err)
	}
}

func TestAmbiguousPrefixNamesAStub(t *testing.T) {
	b := stubBoard(pending("5eb1111"))
	_, err := b.Resolve("5eb")
	var amb *AmbiguousError
	if !errors.As(err, &amb) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(amb.Candidates(), stubID+" (needs a newer tasker)") {
		t.Errorf("candidates = %s", amb.Candidates())
	}
}

func TestPullChainStopsBeforeAStub(t *testing.T) {
	b := stubBoard(under(pending("p"), stubID), under(pending("k9"), "p"))
	if got := idsOf(b.PullChain("k9")); !reflect.DeepEqual(got, []string{"p"}) {
		t.Errorf("PullChain = %v", got)
	}
	n := NewBoard([]Snapshot{pending("r"), under(pending("p"), "r"), under(pending("k9"), "p")})
	if !reflect.DeepEqual(n.PullChain("k9"), n.Ancestors("k9")) {
		t.Errorf("PullChain != Ancestors without a stub")
	}
}

func TestCycleThroughStubLinksStillBreaks(t *testing.T) {
	b := stubBoard(under(pending("a"), "b"), under(pending("b"), "a"))
	if len(b.Repairs) != 1 || b.Repairs[0].TaskID != "b" {
		t.Errorf("repairs = %v", b.Repairs)
	}
}

func TestLookupReturnsAStubResolveRefuses(t *testing.T) {
	b := stubBoard(pending("a1"))
	for _, ref := range []string{stubID, stubID[:7], "/" + stubID} {
		got, err := b.Lookup(ref)
		if err != nil || got != b.Tasks[stubID] {
			t.Errorf("Lookup(%q) = %v, %v; want the stub", ref, got, err)
		}
	}
	if got, err := b.Lookup("a1"); err != nil || got != b.Tasks["a1"] {
		t.Errorf("Lookup(a1) = %v, %v", got, err)
	}
	if _, err := b.Lookup("zz"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Lookup(zz) err = %v, want ErrNotFound", err)
	}
}

func TestResolveCategoryRefusesAStubPrefix(t *testing.T) {
	b := stubBoard()
	_, err := b.ResolveCategory(stubID[:7])
	if !errors.Is(err, ErrUnreadable) || err.Error() != "tasker: "+stubID[:7]+" needs a newer tasker" {
		t.Errorf("ResolveCategory(prefix) err = %v", err)
	}
}

func TestCatToWrite(t *testing.T) {
	b := stubBoard(snapOf("s1", false, "t:cat:"+stubID), snapOf("s2", false, "t:cat:ops"), pending("s3"))
	for id, want := range map[string]string{"s1": stubID, "s2": b.Tasks["s2"].CatID, "s3": ""} {
		if got := b.Tasks[id].CatToWrite(); got != want {
			t.Errorf("%s CatToWrite = %q, want %q", id, got, want)
		}
	}
}

func TestUnreadableText(t *testing.T) {
	if got := (&Unreadable{Newer: true}).Text(); got != "needs a newer tasker" {
		t.Errorf("newer Text = %q", got)
	}
	if got := (&Unreadable{}).Text(); got != "cannot be read" {
		t.Errorf("damaged Text = %q", got)
	}
}

// TestUnreadableErrorText: the refusal starts with "tasker: ", like every
// other error value, so it reads correctly when wrapped.
func TestUnreadableErrorText(t *testing.T) {
	newer := &UnreadableError{Task: &Task{ID: "1a2b3c4d5e"}}
	if got, want := newer.Error(), "tasker: 1a2b3c4 needs a newer tasker"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	damaged := &UnreadableError{Task: &Task{ID: "1a2b3c4d5e", Unreadable: &Unreadable{ID: "1a2b3c4d5e"}}}
	if got, want := damaged.Error(), "tasker: 1a2b3c4 cannot be read"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

// A stub never stands between two siblings that have an order key: it is a
// root without one, and those sort last. So an order that holds among the
// readable siblings also holds on the screen.
func TestStubsSortAfterKeyedRoots(t *testing.T) {
	t.Parallel()

	b := NewBoardWith([]Snapshot{
		{ID: strings.Repeat("0", 64), Labels: []string{AliasPrefix + "a0", OrdPrefix + "a"}},
		{ID: strings.Repeat("f", 64), Labels: []string{AliasPrefix + "b0", OrdPrefix + "b"}},
	}, []Unreadable{{ID: strings.Repeat("1", 64), Newer: true}})
	if len(b.Roots) != 3 || !b.Roots[2].isStub() {
		t.Errorf("roots = %v, want the stub last", b.Roots)
	}
}
