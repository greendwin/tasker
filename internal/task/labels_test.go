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

func TestParseLabelsDuplicateReservedIsDeterministic(t *testing.T) {
	m := ParseLabels([]string{"t:parent:bbb", "t:parent:aaa"})
	if m.Parent != "aaa" {
		t.Errorf("Parent = %q, want the lexicographically smallest", m.Parent)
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
