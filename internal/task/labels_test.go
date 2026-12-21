package task

import (
	"reflect"
	"testing"
)

func TestParseLabels(t *testing.T) {
	m := ParseLabels([]string{
		"security", "t:ord:m", "t:parent:abcdef0123", "crypto",
		"t:status:in-review", "t:alias:ad7", "t:cat:backend", "todo",
	})

	if m.Parent != "abcdef0123" {
		t.Errorf("Parent = %q, want %q", m.Parent, "abcdef0123")
	}
	if m.Ord != "m" {
		t.Errorf("Ord = %q, want %q", m.Ord, "m")
	}
	if m.Status != "in-review" {
		t.Errorf("Status = %q, want %q", m.Status, "in-review")
	}
	if m.Alias != "ad7" {
		t.Errorf("Alias = %q, want %q", m.Alias, "ad7")
	}
	if m.Cat != "backend" {
		t.Errorf("Cat = %q, want %q", m.Cat, "backend")
	}

	want := []string{"crypto", "security", "todo"}
	if !reflect.DeepEqual(m.Labels, want) {
		t.Errorf("Labels = %v, want %v", m.Labels, want)
	}
}

// TestARepeatedReservedFieldResolvesToTheLastOneAdded pins down the rule for
// a field two worktrees both wrote: the last occurrence wins, because
// Snapshot.Labels arrives in the order the operation log added them. The
// losers are reported in Dropped as whole labels, so a repair can remove
// exactly the labels that lost.
func TestARepeatedReservedFieldResolvesToTheLastOneAdded(t *testing.T) {
	cases := []struct {
		name        string
		raw         []string
		field       func(Meta) string
		want        string
		wantDropped []string
	}{
		{
			name:        "parent",
			raw:         []string{"t:parent:bbb", "t:parent:aaa"},
			field:       func(m Meta) string { return m.Parent },
			want:        "aaa",
			wantDropped: []string{"t:parent:bbb"},
		},
		{
			name:        "ord",
			raw:         []string{"t:ord:a", "t:ord:z"},
			field:       func(m Meta) string { return m.Ord },
			want:        "z",
			wantDropped: []string{"t:ord:a"},
		},
		{
			name:        "alias",
			raw:         []string{"t:alias:ad7", "t:alias:zz9"},
			field:       func(m Meta) string { return m.Alias },
			want:        "zz9",
			wantDropped: []string{"t:alias:ad7"},
		},
		{
			name:        "status",
			raw:         []string{"t:status:blocked", "t:status:in-review"},
			field:       func(m Meta) string { return m.Status },
			want:        "in-review",
			wantDropped: []string{"t:status:blocked"},
		},
		{
			name:        "cat",
			raw:         []string{"t:cat:backend", "t:cat:frontend"},
			field:       func(m Meta) string { return m.Cat },
			want:        "frontend",
			wantDropped: []string{"t:cat:backend"},
		},
		{
			name:        "three of the same field drop both losers, in order",
			raw:         []string{"t:parent:bbb", "t:parent:zzz", "t:parent:aaa"},
			field:       func(m Meta) string { return m.Parent },
			want:        "aaa",
			wantDropped: []string{"t:parent:bbb", "t:parent:zzz"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := ParseLabels(c.raw)
			if got := c.field(m); got != c.want {
				t.Errorf("field = %q, want the last one added, %q", got, c.want)
			}
			if !reflect.DeepEqual(m.Dropped, c.wantDropped) {
				t.Errorf("Dropped = %v, want %v", m.Dropped, c.wantDropped)
			}
		})
	}
}

// TestAFieldSetOnceDropsNothing pins down that the ordinary label set — every
// reserved field set at most once — reports no losers at all.
func TestAFieldSetOnceDropsNothing(t *testing.T) {
	m := ParseLabels([]string{
		"security", "t:ord:m", "t:parent:abcdef0123",
		"t:status:in-review", "t:alias:ad7", "t:cat:backend", "t:future:thing",
	})

	if m.Dropped != nil {
		t.Errorf("Dropped = %v, want nothing dropped", m.Dropped)
	}
}

// TestABareReservedLabelNeverDisplacesARealValue pins down the fix for a
// board a plain `git bug label new t:parent:` can produce: a bare reserved
// label carries no value to win with, so it must not be treated as "the last
// occurrence" and promote the task to root. The junk label itself — not the
// real value it failed to overwrite — is what Dropped names, and a field
// that merely repeats its own surviving value (two identical labels, or a
// bare one before any real value is seen) drops nothing: there is no loser.
func TestABareReservedLabelNeverDisplacesARealValue(t *testing.T) {
	cases := []struct {
		name        string
		raw         []string
		want        string
		wantDropped []string
	}{
		{
			name:        "a bare label after a real one is dropped, the real value survives",
			raw:         []string{"t:parent:X", "t:parent:"},
			want:        "X",
			wantDropped: []string{"t:parent:"},
		},
		{
			name:        "the same value twice drops nothing",
			raw:         []string{"t:parent:X", "t:parent:X"},
			want:        "X",
			wantDropped: nil,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := ParseLabels(c.raw)
			if m.Parent != c.want {
				t.Errorf("Parent = %q, want %q", m.Parent, c.want)
			}
			if !reflect.DeepEqual(m.Dropped, c.wantDropped) {
				t.Errorf("Dropped = %v, want %v", m.Dropped, c.wantDropped)
			}
		})
	}
}

// TestParseLabelsFrom covers t:from:, the old .tasker/ id an imported task
// carries: it parses to From, and a repeated one drops the first like any
// other reserved field.
func TestParseLabelsFrom(t *testing.T) {
	m := ParseLabels([]string{"t:from:s01"})
	if m.From != "s01" || len(m.Labels) != 0 {
		t.Errorf("From = %q, Labels = %v; want s01 and no plain labels", m.From, m.Labels)
	}

	m = ParseLabels([]string{"t:from:s01", "t:from:s02"})
	if m.From != "s02" || !reflect.DeepEqual(m.Dropped, []string{"t:from:s01"}) {
		t.Errorf("From = %q, Dropped = %v; want s02, [t:from:s01]", m.From, m.Dropped)
	}
}

func TestParseLabelsIgnoresUnknownReserved(t *testing.T) {
	m := ParseLabels([]string{"t:future:thing", "ok"})
	if len(m.Labels) != 1 || m.Labels[0] != "ok" {
		t.Errorf("unknown t: label must be hidden, not shown: %v", m.Labels)
	}
}

func TestIsReserved(t *testing.T) {
	cases := []struct {
		label string
		want  bool
	}{
		{"t:parent:abc", true},
		{"t:ord:m", true},
		{"t:status:done", true},
		{"t:cat:backend", true},
		{"t:alias:ad7", true},
		{"t:future:thing", true},
		{"security", false},
		{"t", false},
	}
	for _, c := range cases {
		if got := IsReserved(c.label); got != c.want {
			t.Errorf("IsReserved(%q) = %v, want %v", c.label, got, c.want)
		}
	}
}
