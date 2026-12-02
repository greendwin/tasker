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
	// "legacy:" + slug and its Name the slug.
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
	var rest []Snapshot
	for _, s := range snaps {
		m := ParseLabels(s.Labels)
		if m.Kind != KindCategory {
			rest = append(rest, s)
			continue
		}
		if s.Closed {
			b.ClosedCategories[s.ID] = true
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

// resolveCategoryIDs sets CatID on every root story, adding a legacy
// category for each slug no real category claims.
func resolveCategoryIDs(b *Board) {
	var slugs []string
	seen := make(map[string]bool)
	for _, t := range b.Roots {
		switch c := t.Cat; {
		case c == "":
		case b.CategoryByID[c] != nil:
			t.CatID = c
		case b.ClosedCategories[c], IsIDShaped(c):
			// Dangling or deleted category: uncategorized.
		default:
			t.CatID = legacyPrefix + c
			if !seen[c] {
				seen[c] = true
				slugs = append(slugs, c)
			}
		}
	}
	sort.Strings(slugs)
	for _, slug := range slugs {
		c := &Category{ID: legacyPrefix + slug, Name: slug, Legacy: true}
		b.Categories = append(b.Categories, c)
		b.CategoryByID[c.ID] = c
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
	for _, c := range b.Categories {
		if strings.EqualFold(c.ID, ref) {
			return c, nil
		}
	}
	lower := strings.ToLower(ref)
	exact := strings.TrimPrefix(lower, legacyPrefix)
	if c, err, ok := b.pickCategory(ref, func(n string) bool { return n == exact }); ok {
		return c, err
	}
	if len([]rune(lower)) >= minPrefixRunes {
		if c, err, ok := b.pickCategory(ref, func(n string) bool { return strings.HasPrefix(n, lower) }); ok {
			return c, err
		}
	}
	return nil, &CategoryNotFoundError{Ref: ref}
}

// pickCategory selects the live category whose lowercased name satisfies
// match. ok is false when none does; a second match is an ambiguity error.
func (b *Board) pickCategory(ref string, match func(name string) bool) (c *Category, err error, ok bool) {
	var ms []*Category
	for _, c := range b.Categories {
		if match(strings.ToLower(c.Name)) {
			ms = append(ms, c)
		}
	}
	switch len(ms) {
	case 0:
		return nil, nil, false
	case 1:
		return ms[0], nil, true
	}
	return nil, &AmbiguousCategoryError{Ref: ref, Matches: ms}, true
}
