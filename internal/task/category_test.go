package task

import (
	"errors"
	"strings"
	"testing"
)

func hexID(c byte) string { return strings.Repeat(string(c), 64) }

func catSnap(id, name, ord string, closed bool) Snapshot {
	return Snapshot{ID: id, Title: name, Closed: closed,
		Labels: []string{"t:kind:category", "t:ord:" + ord}}
}

func names(cs []*Category) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Name)
	}
	return out
}

func TestCategoryBugsAreNotTasks(t *testing.T) {
	b := NewBoard([]Snapshot{
		catSnap(hexID('a'), "Features", "a", false),
		{ID: "story", Title: "s", Labels: []string{"t:ord:a"}},
	})
	if len(b.Tasks) != 1 || b.Tasks["story"] == nil {
		t.Errorf("Tasks = %v, want only the story", b.Tasks)
	}
	if len(b.Roots) != 1 {
		t.Errorf("Roots = %d, want 1", len(b.Roots))
	}
	if len(b.Categories) != 1 || b.Categories[0].Name != "Features" {
		t.Errorf("Categories = %v, want [Features]", names(b.Categories))
	}
}

func TestCategoriesSortByOrdThenLegacyBySlug(t *testing.T) {
	b := NewBoard([]Snapshot{
		catSnap(hexID('a'), "A", "b", false),
		catSnap(hexID('b'), "B", "a", false),
		{ID: "s1", Labels: []string{"t:cat:zeta"}},
		{ID: "s2", Labels: []string{"t:cat:alpha"}},
	})
	got := strings.Join(names(b.Categories), ",")
	if got != "B,A,alpha,zeta" {
		t.Errorf("order = %s, want B,A,alpha,zeta", got)
	}
}

func TestStoryCatIDResolvesLiveCategory(t *testing.T) {
	id := hexID('c')
	b := NewBoard([]Snapshot{
		catSnap(id, "Features", "a", false),
		{ID: "s", Labels: []string{"t:cat:" + id}},
	})
	s := b.Tasks["s"]
	if s.CatID != id || s.Cat != id {
		t.Errorf("CatID, Cat = %q, %q, want %q", s.CatID, s.Cat, id)
	}
}

func TestLegacySlugBecomesLegacyCategory(t *testing.T) {
	b := NewBoard([]Snapshot{{ID: "s", Labels: []string{"t:cat:backend"}}})
	if got := b.Tasks["s"].CatID; got != "legacy:backend" {
		t.Errorf("CatID = %q, want legacy:backend", got)
	}
	c := b.CategoryByID["legacy:backend"]
	if c == nil || !c.Legacy || c.Name != "backend" {
		t.Errorf("legacy category = %+v", c)
	}
}

func TestClosedCategoryIsNotLive(t *testing.T) {
	id := hexID('d')
	b := NewBoard([]Snapshot{
		catSnap(id, "Gone", "a", true),
		{ID: "s", Labels: []string{"t:cat:" + id}},
	})
	if len(b.Categories) != 0 {
		t.Errorf("Categories = %v, want none", names(b.Categories))
	}
	if !b.ClosedCategories[id] {
		t.Errorf("ClosedCategories[%s] = false", id)
	}
	if b.Tasks["s"].CatID != "" {
		t.Errorf("CatID = %q, want empty", b.Tasks["s"].CatID)
	}
}

func TestResolveCategory(t *testing.T) {
	feat := hexID('1')
	b := NewBoard([]Snapshot{
		catSnap(feat, "Features", "a", false),
		catSnap(hexID('2'), "UI", "b", false),
		catSnap(hexID('3'), "Product", "c", false),
		catSnap(hexID('4'), "Profile", "d", false),
		{ID: "s", Labels: []string{"t:cat:backend"}},
		catSnap(hexID('5'), "Infra", "e", false),
	})
	tests := []struct {
		ref      string
		want     string
		notFound bool
		ambig    string
	}{
		{ref: "features", want: "Features"},
		{ref: "FEA", want: "Features"},
		{ref: "fe", notFound: true},
		{ref: "UI", want: "UI"},
		{ref: "pro", ambig: `"pro" matches more than one category: Product, Profile`},
		{ref: feat, want: "Features"},
		{ref: "legacy:backend", want: "backend"},
		{ref: "legacy:infra", want: "Infra"}, // R1: converted slug falls back to name
		{ref: "legacy:nothing", notFound: true},
		{ref: "nope", notFound: true},
	}
	for _, tt := range tests {
		t.Run(tt.ref, func(t *testing.T) {
			got, err := b.ResolveCategory(tt.ref)
			var nf *CategoryNotFoundError
			var am *AmbiguousCategoryError
			switch {
			case tt.notFound:
				if !errors.As(err, &nf) {
					t.Fatalf("err = %v, want not found", err)
				}
			case tt.ambig != "":
				if !errors.As(err, &am) || err.Error() != tt.ambig {
					t.Fatalf("err = %v, want %q", err, tt.ambig)
				}
			default:
				if err != nil || got.Name != tt.want {
					t.Fatalf("got %v, %v, want %s", got, err, tt.want)
				}
			}
		})
	}
	_, err := b.ResolveCategory("nope")
	if want := `no category "nope" (create it with: tasker cat new <name>)`; err.Error() != want {
		t.Errorf("Error() = %q, want %q", err.Error(), want)
	}
}

func TestStoriesInIncludesClosed(t *testing.T) {
	id := hexID('e')
	b := NewBoard([]Snapshot{
		catSnap(id, "Features", "a", false),
		{ID: "open", Labels: []string{"t:ord:a", "t:cat:" + id}},
		{ID: "done", Closed: true, Labels: []string{"t:ord:b", "t:cat:" + id}},
		{ID: "other", Labels: []string{"t:ord:c"}},
	})
	got := b.StoriesIn(id)
	if len(got) != 2 || got[0].ID != "open" || got[1].ID != "done" {
		t.Errorf("StoriesIn = %v, want open, done", got)
	}
}

func TestIsIDShaped(t *testing.T) {
	for v, want := range map[string]bool{
		hexID('a'):                  true,
		hexID('a')[:63]:             false,
		strings.ToUpper(hexID('a')): false,
		"features":                  false,
		strings.Repeat("g", 64):     false,
	} {
		if got := IsIDShaped(v); got != want {
			t.Errorf("IsIDShaped(%q) = %v, want %v", v, got, want)
		}
	}
}

// Only a root story carries a category: a t:cat: label on a subtask, a slug
// or an id, is repaired away. A task whose parent is unknown is a root and
// keeps its own.
func TestSubtaskCategoryIsRemoved(t *testing.T) {
	id := hexID('c')
	b := NewBoard([]Snapshot{
		catSnap(id, "Features", "a", false),
		{ID: "s", Labels: []string{"t:alias:a1", "t:ord:a", "t:cat:" + id}},
		{ID: "s-id", Labels: []string{"t:alias:a2", "t:ord:a", "t:parent:s", "t:cat:" + id}},
		{ID: "s-slug", Labels: []string{"t:alias:a3", "t:ord:b", "t:parent:s", "t:cat:infra"}},
		{ID: "lost", Labels: []string{"t:alias:a4", "t:ord:b", "t:parent:gone", "t:cat:" + id}},
	})

	removed := map[string][]string{}
	for _, r := range b.Repairs {
		removed[r.TaskID] = append(removed[r.TaskID], r.Remove...)
	}
	for id, want := range map[string]string{
		"s": "", "s-id": "t:cat:" + id, "s-slug": "t:cat:infra", "lost": "t:parent:gone",
	} {
		if got := strings.Join(removed[id], " "); got != want {
			t.Errorf("%s: removed %q, want %q", id, got, want)
		}
	}
	for _, id := range []string{"s-id", "s-slug"} {
		if got := b.Tasks[id].Cat; got != "" {
			t.Errorf("%s: Cat = %q, want none", id, got)
		}
	}
	if got := b.Tasks["lost"].CatID; got != id {
		t.Errorf("lost: CatID = %q, want %q", got, id)
	}
	if got := strings.Join(names(b.Categories), ","); got != "Features" {
		t.Errorf("categories = %s, want Features alone", got)
	}
}
