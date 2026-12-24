package task

import (
	"errors"
	"strings"
	"testing"
)

func TestResolve(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "abc123def", Title: "one", Labels: []string{"t:alias:a1"}},
		{ID: "abc999fff", Title: "two", Labels: []string{"t:alias:a2"}},
		{ID: "ffffffff0", Title: "three"},
	})

	got, err := b.Resolve("a2")
	if err != nil || got.ID != "abc999fff" {
		t.Errorf("Resolve(a2) = %v, %v, want abc999fff, nil", got, err)
	}

	got, err = b.Resolve("abc123def")
	if err != nil || got.ID != "abc123def" {
		t.Errorf("Resolve(abc123def) = %v, %v, want abc123def, nil", got, err)
	}

	got, err = b.Resolve("abc1")
	if err != nil || got.ID != "abc123def" {
		t.Errorf("Resolve(abc1) = %v, %v, want abc123def, nil", got, err)
	}

	_, err = b.Resolve("abc")
	var ambiguous *AmbiguousError
	if !errors.As(err, &ambiguous) {
		t.Fatalf("Resolve(abc) error = %v, want *AmbiguousError", err)
	}
	if !errors.Is(err, ErrAmbiguous) {
		t.Errorf("errors.Is(err, ErrAmbiguous) = false, want true")
	}
	if !strings.Contains(err.Error(), "one") || !strings.Contains(err.Error(), "two") {
		t.Errorf("error message = %q, want it to mention %q and %q", err.Error(), "one", "two")
	}

	_, err = b.Resolve("zz")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("Resolve(zz) error = %v, want ErrNotFound", err)
	}

	_, err = b.Resolve("")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("Resolve(\"\") error = %v, want ErrNotFound", err)
	}
}

func TestResolvePrefersAliasOverIDPrefix(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "a10000000", Title: "by id"},
		{ID: "bbbbbbbbb", Title: "by alias", Labels: []string{"t:alias:a1"}},
	})

	got, err := b.Resolve("a1")
	if err != nil {
		t.Fatalf("Resolve(a1) error: %v", err)
	}
	if got.ID != "bbbbbbbbb" {
		t.Errorf("Resolve(a1) = %q, want bbbbbbbbb", got.ID)
	}
}

// slashBoard is TestResolve's board: a1 and a2 share the id prefix "abc",
// and the third task has no alias.
func slashBoard() *Board {
	return NewBoard([]Snapshot{
		{ID: "abc123def", Title: "one", Labels: []string{"t:alias:a1"}},
		{ID: "abc999fff", Title: "two", Labels: []string{"t:alias:a2"}},
		{ID: "ffffffff0", Title: "three"},
	})
}

func wantResolved(t *testing.T, b *Board, ref, id string) {
	t.Helper()
	got, err := b.Resolve(ref)
	if err != nil || got.ID != id {
		t.Errorf("Resolve(%q) = %v, %v, want %s, nil", ref, got, err, id)
	}
}

func wantNotFound(t *testing.T, b *Board, ref string) {
	t.Helper()
	if got, err := b.Resolve(ref); !errors.Is(err, ErrNotFound) {
		t.Errorf("Resolve(%q) = %v, %v, want ErrNotFound", ref, got, err)
	}
}

func TestResolveAliasSlashID(t *testing.T) {
	b := slashBoard()
	wantResolved(t, b, "a1/abc123d", "abc123def")
	wantResolved(t, b, "a1/abc123def", "abc123def")
}

func TestResolveAliasSlashIDIgnoresARecycledAlias(t *testing.T) {
	wantResolved(t, slashBoard(), "a2/abc123d", "abc123def")
}

func TestResolveAliasSlashIDUnknownIDFails(t *testing.T) {
	wantNotFound(t, slashBoard(), "a1/fff0000")
}

func TestResolveAliasSlashIDMalformed(t *testing.T) {
	b := slashBoard()
	wantNotFound(t, b, "a1/")
	wantNotFound(t, b, "/")
	wantResolved(t, b, "/abc123d", "abc123def")
}

func TestResolveAliasSlashIDAmbiguous(t *testing.T) {
	_, err := slashBoard().Resolve("a1/abc")
	var ambiguous *AmbiguousError
	if !errors.As(err, &ambiguous) {
		t.Fatalf("Resolve(a1/abc) error = %v, want *AmbiguousError", err)
	}
}

// Only an alias-shaped part (or nothing) before the slash makes alias/id: a
// category name such as "ops/abc" must not resolve to a task by its suffix.
func TestResolveSlashWithoutAnAliasIsNotATaskRef(t *testing.T) {
	wantNotFound(t, slashBoard(), "ops/abc123d")
}

// The unique start is the shortest prefix Lookup resolves to the task itself:
// closed tasks and stubs count, and so does an alias that shadows a prefix.
func TestUniqueStarts(t *testing.T) {
	b := NewBoardWith([]Snapshot{
		{ID: "abc123def", Title: "one"},
		{ID: "abc999fff", Title: "closed", Closed: true},
		{ID: "k1000000a", Title: "k1 is another task's alias"},
		{ID: "k2000000b", Title: "two"},
		{ID: "ccccccccc", Title: "holder", Labels: []string{"t:alias:k1"}},
		{ID: "ddddddd01", Title: "same seven"},
		{ID: "ddddddd02", Title: "same seven"},
		{ID: "e10000000", Title: "shares e with a stub"},
		{ID: "f10000000", Title: "its own alias is a prefix", Labels: []string{"t:alias:f1"}},
		{ID: "f20000000", Title: "next to it"},
	}, []Unreadable{{ID: "e20000000", Newer: true}})
	got := b.UniqueStarts()
	for id, want := range map[string]int{
		"abc123def": 4, "abc999fff": 4, "k1000000a": 3, "k2000000b": 2,
		"ddddddd01": 0, "ddddddd02": 0, "e10000000": 2, "e20000000": 2,
		"f10000000": 2, "f20000000": 2,
	} {
		if got[id] != want {
			t.Errorf("start of %s = %d, want %d", id, got[id], want)
		}
		if want > 0 {
			if f, err := b.Lookup(id[:want]); err != nil || f.ID != id {
				t.Errorf("Lookup(%q) = %v, %v", id[:want], f, err)
			}
			if f, err := b.Lookup(id[:want-1]); err == nil && f.ID == id {
				t.Errorf("%q already resolves to %s", id[:want-1], id)
			}
		}
	}
}
