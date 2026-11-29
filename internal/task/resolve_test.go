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
