package task

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func repairFor(b *Board, id string) *Repair {
	for i := range b.Repairs {
		if b.Repairs[i].TaskID == id {
			return &b.Repairs[i]
		}
	}
	return nil
}

func TestLegacySlugMatchingLiveNameRepointsWithoutConversion(t *testing.T) {
	live := hexID('a')
	b := NewBoard([]Snapshot{
		catSnap(live, "Features", "a", false),
		{ID: "s", Labels: []string{"t:ord:a", "t:cat:features"}},
	})
	if got := b.Tasks["s"].CatID; got != live {
		t.Errorf("CatID = %q, want %q", got, live)
	}
	r := repairFor(b, "s")
	if r == nil || !reflect.DeepEqual(r.Remove, []string{"t:cat:features"}) ||
		!reflect.DeepEqual(r.Add, []string{"t:cat:" + live}) {
		t.Errorf("repair = %+v", r)
	}
	if len(b.Conversions) != 0 {
		t.Errorf("Conversions = %+v, want none", b.Conversions)
	}
	if len(b.Categories) != 1 {
		t.Errorf("Categories = %v, want only Features", names(b.Categories))
	}
}

func TestLegacySlugWithoutMatchNeedsConversion(t *testing.T) {
	b := NewBoard([]Snapshot{
		catSnap(hexID('a'), "Features", "a", false),
		{ID: "s1", Labels: []string{"t:ord:a", "t:cat:backend"}},
		{ID: "s2", Labels: []string{"t:ord:b", "t:cat:backend"}},
	})
	want := []Conversion{{Slug: "backend", Name: "backend", Ord: KeyAfter("a"), StoryIDs: []string{"s1", "s2"}}}
	if !reflect.DeepEqual(b.Conversions, want) {
		t.Errorf("Conversions = %+v, want %+v", b.Conversions, want)
	}
	if b.CategoryByID["legacy:backend"] == nil {
		t.Errorf("legacy category missing from Categories")
	}
}

func TestConversionsChainKeysInSlugOrder(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "s1", Labels: []string{"t:cat:zeta"}},
		{ID: "s2", Labels: []string{"t:cat:alpha"}},
	})
	k1 := KeyAfter("")
	k2 := KeyAfter(k1)
	if len(b.Conversions) != 2 || b.Conversions[0].Slug != "alpha" || b.Conversions[0].Ord != k1 ||
		b.Conversions[1].Slug != "zeta" || b.Conversions[1].Ord != k2 {
		t.Errorf("Conversions = %+v", b.Conversions)
	}
}

func TestDuplicateCategoryNamesMergeIntoOldest(t *testing.T) {
	older, newer := hexID('b'), hexID('a')
	old := catSnap(older, "Features", "a", false)
	old.CreatedAt = time.Unix(100, 0)
	nw := catSnap(newer, "features", "b", false)
	nw.CreatedAt = time.Unix(200, 0)
	b := NewBoard([]Snapshot{old, nw,
		{ID: "s", Labels: []string{"t:ord:a", "t:cat:" + newer}},
	})
	if len(b.Categories) != 1 || b.Categories[0].ID != older {
		t.Fatalf("Categories = %v, want only the older", names(b.Categories))
	}
	if b.CategoryByID[newer] != nil {
		t.Errorf("loser still addressable")
	}
	if got := b.Tasks["s"].CatID; got != older {
		t.Errorf("CatID = %q, want %q", got, older)
	}
	r := repairFor(b, "s")
	if r == nil || !reflect.DeepEqual(r.Remove, []string{"t:cat:" + newer}) ||
		!reflect.DeepEqual(r.Add, []string{"t:cat:" + older}) {
		t.Errorf("story repair = %+v", r)
	}
	if r := repairFor(b, newer); r == nil || !r.Close {
		t.Errorf("loser repair = %+v, want Close", r)
	}
}

func TestDuplicateCategoryNamesTieBreakOnLowestID(t *testing.T) {
	a, c := hexID('a'), hexID('c')
	b := NewBoard([]Snapshot{catSnap(c, "X", "a", false), catSnap(a, "x", "b", false)})
	if len(b.Categories) != 1 || b.Categories[0].ID != a {
		t.Errorf("survivor = %v, want lowest id", names(b.Categories))
	}
}

func TestDanglingCategoryReferenceIsRemoved(t *testing.T) {
	gone := hexID('d')
	b := NewBoard([]Snapshot{
		catSnap(gone, "Gone", "a", true),
		{ID: "s", Labels: []string{"t:ord:a", "t:cat:" + gone}},
	})
	if got := b.Tasks["s"].CatID; got != "" {
		t.Errorf("CatID = %q", got)
	}
	r := repairFor(b, "s")
	if r == nil || !reflect.DeepEqual(r.Remove, []string{"t:cat:" + gone}) || len(r.Add) != 0 {
		t.Errorf("repair = %+v", r)
	}
}

func TestUnknownIDShapedCategoryIsLeftAlone(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "s", Labels: []string{"t:ord:a", "t:cat:" + strings.Repeat("e", 64)}},
	})
	if got := b.Tasks["s"].CatID; got != "" {
		t.Errorf("CatID = %q", got)
	}
	if r := repairFor(b, "s"); r != nil {
		t.Errorf("repair = %+v, want none", r)
	}
	if len(b.Conversions) != 0 {
		t.Errorf("Conversions = %+v", b.Conversions)
	}
}

func TestCategoryWithoutOrderKeyGetsOne(t *testing.T) {
	b := NewBoard([]Snapshot{
		catSnap(hexID('a'), "A", "m", false),
		{ID: hexID('b'), Title: "B", Labels: []string{"t:kind:category"}},
	})
	r := repairFor(b, hexID('b'))
	if r == nil || !reflect.DeepEqual(r.Add, []string{"t:ord:" + KeyAfter("m")}) {
		t.Errorf("repair = %+v", r)
	}
	if b.CategoryByID[hexID('b')].Ord != KeyAfter("m") {
		t.Errorf("Ord not set in memory")
	}
}

func TestCategoryDroppedLabelsAreRepaired(t *testing.T) {
	s := Snapshot{ID: hexID('a'), Title: "A",
		Labels: []string{"t:kind:category", "t:ord:a", "t:ord:b"}}
	b := NewBoard([]Snapshot{s})
	r := repairFor(b, hexID('a'))
	if r == nil || !reflect.DeepEqual(r.Remove, []string{"t:ord:a"}) {
		t.Errorf("repair = %+v", r)
	}
	if b.Categories[0].Ord != "b" {
		t.Errorf("Ord = %q, want b", b.Categories[0].Ord)
	}
}

func TestStoryInClosedCategoryFollowsLiveNamesake(t *testing.T) {
	live, closed := hexID('a'), hexID('b')
	b := NewBoard([]Snapshot{
		catSnap(live, "Features", "a", false),
		catSnap(closed, "features", "b", true),
		{ID: "s", Labels: []string{"t:ord:a", "t:cat:" + closed}},
	})
	if got := b.Tasks["s"].CatID; got != live {
		t.Errorf("CatID = %q, want %q", got, live)
	}
	r := repairFor(b, "s")
	if r == nil || !reflect.DeepEqual(r.Remove, []string{"t:cat:" + closed}) ||
		!reflect.DeepEqual(r.Add, []string{"t:cat:" + live}) {
		t.Errorf("repair = %+v", r)
	}
}

func TestStoryInClosedCategoryWithoutNamesakeIsUncategorized(t *testing.T) {
	closed := hexID('b')
	b := NewBoard([]Snapshot{
		catSnap(hexID('a'), "Features", "a", false),
		catSnap(closed, "Gone", "b", true),
		{ID: "s", Labels: []string{"t:ord:a", "t:cat:" + closed}},
	})
	r := repairFor(b, "s")
	if r == nil || !reflect.DeepEqual(r.Remove, []string{"t:cat:" + closed}) || len(r.Add) != 0 {
		t.Errorf("repair = %+v", r)
	}
	if got := b.Tasks["s"].CatID; got != "" {
		t.Errorf("CatID = %q, want empty", got)
	}
}
