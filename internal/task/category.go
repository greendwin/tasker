package task

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// legacyPrefix starts the id of an in-memory category standing in for a
// t:cat:<slug> slug that has not been converted to a category bug yet.
const legacyPrefix = "legacy:"

// minPrefixRunes is the shortest name prefix ResolveCategory accepts.
const minPrefixRunes = 3

// Category is a named group of root stories.
type Category struct {
	ID        string
	Name      string
	Ord       string
	CreatedAt time.Time
	// Legacy marks an in-memory category for an unconverted slug; its ID is
	// "legacy:" + the lowercased slug and its Name the slug.
	Legacy bool
}

// CategoryNotFoundError reports a ref that names no live category.
type CategoryNotFoundError struct{ Ref string }

func (e *CategoryNotFoundError) Error() string {
	return fmt.Sprintf("no category %q (create it with: tasker cat new <name>)", e.Ref)
}

// AmbiguousCategoryError reports a ref matching several categories.
type AmbiguousCategoryError struct {
	Ref     string
	Matches []*Category
}

func (e *AmbiguousCategoryError) Error() string {
	names := make([]string, len(e.Matches))
	for i, m := range e.Matches {
		names[i] = m.Name
	}
	return fmt.Sprintf("%q matches more than one category: %s", e.Ref, strings.Join(names, ", "))
}

// IsIDShaped reports whether v is exactly 64 lowercase hex characters.
func IsIDShaped(v string) bool {
	if len(v) != 64 {
		return false
	}
	for _, r := range v {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// splitCategories builds the real categories from the category snapshots
// and returns the remaining (task) snapshots.
func (b *Board) splitCategories(snaps []Snapshot) []Snapshot {
	b.CategoryByID = make(map[string]*Category)
	b.ClosedCategories = make(map[string]bool)
	b.closedNames = make(map[string]string)
	var rest []Snapshot
	for _, s := range snaps {
		m := ParseLabels(s.Labels)
		if m.Kind != KindCategory {
			rest = append(rest, s)
			continue
		}
		for _, dropped := range m.Dropped {
			b.Repairs = append(b.Repairs, Repair{
				TaskID: s.ID,
				Remove: []string{dropped},
				Message: fmt.Sprintf(
					"category %s: reserved field set more than once, dropped %s", s.ID, dropped),
			})
		}
		if s.Closed {
			b.ClosedCategories[s.ID] = true
			b.closedNames[s.ID] = s.Title
			continue
		}
		c := &Category{ID: s.ID, Name: s.Title, Ord: m.Ord, CreatedAt: s.CreatedAt}
		b.Categories = append(b.Categories, c)
		b.CategoryByID[c.ID] = c
	}
	sort.Slice(b.Categories, func(i, j int) bool {
		x, y := b.Categories[i], b.Categories[j]
		return ordLess(x.Ord, x.ID, y.Ord, y.ID)
	})
	return rest
}

// StorySlug is one story under a legacy slug, with the slug spelled as the
// story carries it.
type StorySlug struct{ ID, Slug string }

// Conversion is one legacy category still needing a category bug: Heal
// creates it with Name and Ord and repoints Stories from their slug labels.
// Slugs that differ only in case are one Conversion.
type Conversion struct {
	Name, Ord string
	Stories   []StorySlug
}

// dropSubtaskCategories clears the category of every task under a parent,
// recording a repair for each: only a root story carries one, and a concurrent
// move, or data older than that rule, can leave a label behind. ids is walked
// in order, after the parent links are settled.
func dropSubtaskCategories(b *Board, ids []string) {
	for _, id := range ids {
		t := b.Tasks[id]
		if t.ParentID == "" || t.Cat == "" {
			continue
		}
		b.Repairs = append(b.Repairs, Repair{
			TaskID:  t.ID,
			Remove:  []string{CatPrefix + t.Cat},
			Message: fmt.Sprintf("task %s: a subtask has no category, dropped %s", t.ID, t.Cat),
		})
		t.Cat = ""
	}
}

// healCategories sets CatID on every root story and records the category
// repairs, in this order: legacy slugs matching a live name are repointed,
// stories of a duplicate-name loser are repointed and the loser closed,
// dangling references are removed, and categories missing an order key are
// given one. Slugs no live category claims become legacy categories with a
// Conversion each; an id-shaped unknown value is left alone.
func healCategories(b *Board) {
	winners := duplicateWinners(b) // lowercased name -> surviving category
	loserOf := func(id string) bool {
		c := b.CategoryByID[id]
		return c != nil && winners[strings.ToLower(c.Name)] != c
	}

	// repoint moves t to the category to: it records the repair and changes
	// t itself, so the passes after it and the board see the new category.
	repoint := func(t *Task, to *Category) {
		b.Repairs = append(b.Repairs, Repair{
			TaskID: t.ID,
			Remove: []string{CatPrefix + t.Cat},
			Add:    []string{CatPrefix + to.ID},
			Message: fmt.Sprintf(
				"task %s: category %s now points at %s (%s)", t.ID, t.Cat, to.ID, to.Name),
		})
		t.Cat, t.CatID = to.ID, to.ID
	}

	// Pass 1: a legacy slug naming a live category joins it.
	for _, t := range b.Roots {
		if t.Cat == "" || b.CategoryByID[t.Cat] != nil || b.ClosedCategories[t.Cat] || IsIDShaped(t.Cat) {
			continue
		}
		if w := winners[strings.ToLower(t.Cat)]; w != nil {
			repoint(t, w)
		}
	}
	// Pass 2: stories of a duplicate loser follow the winner; losers close.
	for _, t := range b.Roots {
		if loserOf(t.Cat) {
			repoint(t, winners[strings.ToLower(b.CategoryByID[t.Cat].Name)])
		}
	}
	live := b.Categories[:0]
	for _, c := range b.Categories {
		if winners[strings.ToLower(c.Name)] == c {
			live = append(live, c)
			continue
		}
		delete(b.CategoryByID, c.ID)
		b.Repairs = append(b.Repairs, Repair{
			TaskID: c.ID,
			Close:  true,
			Message: fmt.Sprintf(
				"category %s: duplicate of %q, merged and closed", c.ID, c.Name),
		})
	}
	b.Categories = live
	// Pass 3: references to closed categories follow a live namesake (a
	// merge elsewhere closed the one the story was filed under), else are
	// removed.
	for _, t := range b.Roots {
		if b.ClosedCategories[t.Cat] {
			if w := winners[strings.ToLower(b.closedNames[t.Cat])]; w != nil {
				repoint(t, w)
				continue
			}
			b.Repairs = append(b.Repairs, Repair{
				TaskID: t.ID,
				Remove: []string{CatPrefix + t.Cat},
				Message: fmt.Sprintf(
					"task %s: category %s was deleted, now uncategorized", t.ID, t.Cat),
			})
		}
	}
	// Pass 4: categories without an order key get one.
	fillOrderKeys(b, "category", len(b.Categories),
		func(i int) (string, string) { return b.Categories[i].ID, b.Categories[i].Ord },
		func(i int, key string) { b.Categories[i].Ord = key })

	addLegacyCategories(b)
}

// duplicateWinners maps each lowercased live category name to the category
// that survives a merge: the earliest CreatedAt, then the lowest id.
func duplicateWinners(b *Board) map[string]*Category {
	winners := make(map[string]*Category)
	for _, c := range b.Categories {
		key := strings.ToLower(c.Name)
		w := winners[key]
		if w == nil || c.CreatedAt.Before(w.CreatedAt) ||
			(c.CreatedAt.Equal(w.CreatedAt) && c.ID < w.ID) {
			winners[key] = c
		}
	}
	return winners
}

// addLegacyCategories sets CatID on the stories still under a slug, adds an
// in-memory legacy category per slug and records its Conversion, keyed
// after the last live category and chained in slug order. Slugs that differ
// only in case are one category, spelled as on the earliest-created story
// under them; a tie goes to the story with the lower id.
func addLegacyCategories(b *Board) {
	var keys []string
	first := make(map[string]*Task) // lowercased slug -> earliest story under it
	for _, t := range b.Roots {
		switch c := t.Cat; {
		case c == "":
		case b.CategoryByID[c] != nil:
			t.CatID = c
		case b.ClosedCategories[c], IsIDShaped(c):
			// Dangling or deleted category: uncategorized.
		default:
			key := strings.ToLower(c)
			t.CatID = legacyPrefix + key
			f, ok := first[key]
			if !ok {
				keys = append(keys, key)
			}
			if !ok || t.CreatedAt.Before(f.CreatedAt) ||
				(t.CreatedAt.Equal(f.CreatedAt) && t.ID < f.ID) {
				first[key] = t
			}
		}
	}
	sort.Strings(keys)
	last := ""
	for _, c := range b.Categories {
		last = c.Ord
	}
	for _, key := range keys {
		last = KeyAfter(last)
		name := first[key].Cat
		c := &Category{ID: legacyPrefix + key, Name: name, Legacy: true}
		b.Categories = append(b.Categories, c)
		b.CategoryByID[c.ID] = c
		conv := Conversion{Name: name, Ord: last}
		for _, t := range b.StoriesIn(c.ID) {
			conv.Stories = append(conv.Stories, StorySlug{ID: t.ID, Slug: t.Cat})
		}
		b.Conversions = append(b.Conversions, conv)
	}
}

// StoriesIn returns the root stories drawn under catID, open and closed, in
// root order.
func (b *Board) StoriesIn(catID string) []*Task {
	var out []*Task
	for _, t := range b.Roots {
		if t.CatID == catID {
			out = append(out, t)
		}
	}
	return out
}

// ResolveCategory finds a live category by ref, case-insensitively: exact
// id, then legacy:<slug>, then (for a legacy ref with no legacy category)
// the name <slug>, then exact name, then a unique name prefix of at least
// three runes.
func (b *Board) ResolveCategory(ref string) (*Category, error) {
	if t, ok := b.Tasks[ref]; ok && t.Unreadable != nil {
		return nil, &UnreadableError{Task: t}
	}
	for _, c := range b.Categories {
		if strings.EqualFold(c.ID, ref) {
			return c, nil
		}
	}
	lower := strings.ToLower(ref)
	exact := strings.TrimPrefix(lower, legacyPrefix)
	if c, err := b.pickCategory(ref, func(n string) bool { return n == exact }); c != nil || err != nil {
		return c, err
	}
	if len([]rune(lower)) >= minPrefixRunes {
		if c, err := b.pickCategory(ref, func(n string) bool { return strings.HasPrefix(n, lower) }); c != nil || err != nil {
			return c, err
		}
	}
	// A stub's id prefix is refused as its full id is: it may be the
	// category a newer tasker wrote.
	if t, err := b.Lookup(ref); err == nil && t.Unreadable != nil {
		return nil, &UnreadableError{Task: t}
	}
	return nil, &CategoryNotFoundError{Ref: ref}
}

// pickCategory selects the live category whose lowercased name satisfies
// match, nil when none does; a second match is an ambiguity error.
func (b *Board) pickCategory(ref string, match func(name string) bool) (*Category, error) {
	var ms []*Category
	for _, c := range b.Categories {
		if match(strings.ToLower(c.Name)) {
			ms = append(ms, c)
		}
	}
	switch len(ms) {
	case 0:
		return nil, nil
	case 1:
		return ms[0], nil
	}
	return nil, &AmbiguousCategoryError{Ref: ref, Matches: ms}
}
