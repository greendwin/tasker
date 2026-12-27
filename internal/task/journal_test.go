package task

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseSince(t *testing.T) {
	t.Parallel()

	zone := time.FixedZone("here", 3*3600)
	now := time.Date(2026, 12, 27, 10, 30, 0, 0, zone)
	for in, want := range map[string]time.Time{
		"2026-12-20": time.Date(2026, 12, 20, 0, 0, 0, 0, zone),
		"30m":        now.Add(-30 * time.Minute),
		"12h":        now.Add(-12 * time.Hour),
		"3d":         now.Add(-72 * time.Hour),
		"2w":         now.Add(-14 * 24 * time.Hour),
	} {
		got, err := ParseSince(in, now)
		if err != nil || !got.Equal(want) {
			t.Errorf("ParseSince(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if got, err := ParseSince("9999999h", now); err != nil || !got.Before(now) {
		t.Errorf("a very long age = %v, %v; want a time before now", got, err)
	}
	for _, in := range []string{"", "yesterday", "3", "d", "-3d", "1.5h", "2026-13-01", "3 d", "3y"} {
		if _, err := ParseSince(in, now); err == nil || !strings.Contains(err.Error(), "2026-12-20") {
			t.Errorf("ParseSince(%q) error = %v, want one naming the forms", in, err)
		}
	}
}

func TestNewJournalQuery(t *testing.T) {
	t.Parallel()

	b := NewBoard([]Snapshot{
		{ID: "aaaaaaa1", Title: "story", Labels: []string{"t:alias:a1"}},
		{ID: "bbbbbbb1", Title: "task", Labels: []string{"t:alias:b1", "t:parent:aaaaaaa1"}},
		{ID: "ccccccc1", Title: "sub", Labels: []string{"t:alias:c1", "t:parent:bbbbbbb1"}},
		{ID: "ddddddd1", Title: "other", Labels: []string{"t:alias:d1"}},
	})
	now := time.Now()
	n := func(i int) *int { return &i }

	q, err := NewJournalQuery(b, []string{"a1", "b1"}, "", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(q.IDs)
	if !slices.Equal(q.IDs, []string{"aaaaaaa1", "bbbbbbb1", "ccccccc1"}) {
		t.Errorf("IDs = %v, want the story and all below it, once each", q.IDs)
	}
	if q.Count != JournalCount {
		t.Errorf("default count = %d", q.Count)
	}
	if q, _ := NewJournalQuery(b, nil, "3d", nil, now); q.Count != 0 || q.Since.IsZero() || q.IDs != nil {
		t.Errorf("since alone = %+v, want no cap", q)
	}
	if q, _ := NewJournalQuery(b, nil, "3d", n(5), now); q.Count != 5 {
		t.Errorf("since with a count = %+v", q)
	}
	for _, c := range []int{0, -1} {
		if _, err := NewJournalQuery(b, nil, "", n(c), now); err == nil {
			t.Errorf("count %d accepted", c)
		}
	}
	if _, err := NewJournalQuery(b, []string{"zz9"}, "", nil, now); err == nil || !strings.Contains(err.Error(), "zz9") {
		t.Errorf("unknown ref error = %v", err)
	}
}
