package task

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"time"
)

func cleaned(hash string, added, when int64) string {
	return CleanedMark{Hash: hash, Added: time.Unix(added, 0), When: time.Unix(when, 0)}.Label()
}

func TestCleanedMark(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("0f", 32)
	top := strconv.FormatInt(1<<40, 10)
	for label, want := range map[string]CleanedMark{
		"t:cleaned:" + hashA + ":5:9":                {Hash: hashA, Added: time.Unix(5, 0), When: time.Unix(9, 0)},
		"t:cleaned:" + long + ":0:" + top:            {Hash: long, Added: time.Unix(0, 0), When: time.Unix(1<<40, 0)},
		"t:cleaned:" + hashA + ":" + top + ":" + "0": {Hash: hashA, Added: time.Unix(1<<40, 0), When: time.Unix(0, 0)},
	} {
		if got := want.Label(); got != label {
			t.Errorf("Label() = %q, want %q", got, label)
		}
		if got, ok := ParseCleaned(label); !ok || got != want {
			t.Errorf("ParseCleaned(%q) = %+v, %v; want %+v", label, got, ok, want)
		}
	}

	over := strconv.FormatInt(1<<40+1, 10)
	refused := []string{
		"t:cleaned:",
		"t:cleaned:" + hashA,
		"t:cleaned:" + hashA + ":5",
		"t:cleaned:" + hashA + ":5:",
		"t:cleaned:" + hashA + "::9",
		"t:cleaned:" + hashA + ":5:9:1",
		"t:cleaned:" + hashA + ":-5:9",
		"t:cleaned:" + hashA + ":5:+9",
		"t:cleaned:" + hashA + ":5: 9",
		"t:cleaned:" + hashA[1:] + ":5:9",
		"t:cleaned:" + strings.ToUpper(hashA) + ":5:9",
		"t:cleaned:" + hashA + ":" + over + ":9",
		"t:cleaned:" + hashA + ":5:" + over,
		"t:cleaned:" + hashA + ":99999999999999999999:9",
		"t:cleaned:" + hashA + ":05:9",
		"t:cleaned:" + hashA + ":5:09",
		"t:file:" + hashA + ":5:9",
	}
	for _, label := range refused {
		if got, ok := ParseCleaned(label); ok {
			t.Errorf("ParseCleaned(%q) = %+v, want it refused", label, got)
		}
	}
	m := ParseLabels(append(refused, cleaned(hashA, 5, 9), "plain"))
	if len(m.Labels) != 1 || m.Labels[0] != "plain" || len(m.Dropped) != 0 || len(m.Cleaned) != 1 {
		t.Errorf("ParseLabels = labels %q, dropped %q, marks %+v; want the plain label and one mark", m.Labels, m.Dropped, m.Cleaned)
	}
}

func TestCleanedAt(t *testing.T) {
	t.Parallel()

	at4, at5 := testFile(1, hashA, 4, "z.png"), testFile(2, hashA, 5, "a.png")
	at6, other := testFile(3, hashA, 6, "b.png"), testFile(4, hashB, 5, "c.png")
	want := func(tk *Task, f File, when int64) {
		t.Helper()
		got, ok := tk.CleanedAt(f)
		if ok != (when != 0) || ok && got.Unix() != when {
			t.Errorf("CleanedAt(%s) = %d, %v; want %d", f.Name, got.Unix(), ok, when)
		}
	}
	_, tk := fileBoard(at4.Label(), at5.Label(), at6.Label(), other.Label(), cleaned(hashA, 5, 9))
	want(tk, at4, 0)
	want(tk, at5, 9)
	want(tk, at6, 0)
	want(tk, other, 0)

	// The latest mark that covers it counts, whichever comes first.
	for _, marks := range [][]string{
		{cleaned(hashA, 5, 8), cleaned(hashA, 5, 9), cleaned(hashA, 6, 10)},
		{cleaned(hashA, 6, 10), cleaned(hashA, 5, 9), cleaned(hashA, 5, 8)},
	} {
		_, tk := fileBoard(append(marks, at5.Label(), at6.Label())...)
		want(tk, at5, 9)
		want(tk, at6, 10)
	}

	renamed := at5
	renamed.Name = "new.png"
	_, tk = fileBoard(renamed.Label(), cleaned(hashA, 5, 9))
	want(tk, tk.Files[0], 9)

	// Held twice, number 1 stays with the older record; the other moves on.
	_, tk = fileBoard(testFile(1, hashB, 3, "b.png").Label(), testFile(1, hashA, 5, "a.png").Label(), cleaned(hashA, 5, 9))
	moved, _ := tk.FileNumbered(2)
	if moved.Hash != hashA {
		t.Fatalf("files = %+v, want the second renumbered", tk.Files)
	}
	want(tk, moved, 9)
}

func TestNextAdded(t *testing.T) {
	t.Parallel()

	now := time.Unix(10, 999)
	for name, tc := range map[string]struct {
		labels []string
		want   int64
	}{
		"nothing":        {nil, 10},
		"other content":  {[]string{testFile(1, hashB, 50, "b").Label(), cleaned(hashB, 60, 60)}, 10},
		"older":          {[]string{testFile(1, hashA, 9, "a").Label(), cleaned(hashA, 9, 90)}, 10},
		"record":         {[]string{testFile(1, hashA, 10, "a").Label()}, 11},
		"mark":           {[]string{testFile(1, hashA, 10, "a").Label(), cleaned(hashA, 20, 5)}, 21},
		"latest records": {[]string{testFile(1, hashA, 30, "a").Label(), testFile(2, hashA, 12, "a").Label()}, 31},
		"at the cap":     {[]string{cleaned(hashA, 1<<40, 5)}, 1<<40 + 1},
	} {
		_, tk := fileBoard(tc.labels...)
		if got := tk.NextAdded(hashA, now); !got.Equal(time.Unix(tc.want, 0)) {
			t.Errorf("%s: %d, want %d", name, got.Unix(), tc.want)
		}
	}
	// A record from past the cap does not parse, so nobody writes one.
	if _, ok := ParseFile(testFile(1, hashA, 1<<40+1, "a").Label()); ok {
		t.Error("a record past the cap parses")
	}
	if _, ok := ParseFile(testFile(1, hashA, math.MaxInt64, "a").Label()); ok {
		t.Error("a record of the last second there is parses")
	}
}

func TestUsesOf(t *testing.T) {
	t.Parallel()

	rec, mark := testFile(1, hashA, 5, "a.png").Label(), cleaned(hashA, 5, 9)
	older := testFile(2, hashA, 4, "a.png").Label()
	ticket := func(closed bool, labels ...string) Snapshot { return Snapshot{Closed: closed, Labels: labels} }
	for name, tc := range map[string]struct {
		snaps           []Snapshot
		wanted, cleaned bool
	}{
		"no ticket":                        {nil, false, false},
		"open":                             {[]Snapshot{ticket(false, rec)}, true, false},
		"closed":                           {[]Snapshot{ticket(true, rec)}, true, false},
		"covered":                          {[]Snapshot{ticket(false, rec, mark)}, false, true},
		"a mark alone":                     {[]Snapshot{ticket(false, mark)}, false, false},
		"a mark elsewhere":                 {[]Snapshot{ticket(false, rec), ticket(false, mark)}, true, false},
		"covered on one of two":            {[]Snapshot{ticket(false, rec, mark), ticket(true, rec)}, true, false},
		"covered on the other of two":      {[]Snapshot{ticket(true, rec), ticket(false, rec, mark)}, true, false},
		"covered on both":                  {[]Snapshot{ticket(false, rec, mark), ticket(true, mark, rec)}, false, true},
		"attached again":                   {[]Snapshot{ticket(false, rec, mark, testFile(2, hashA, 6, "a").Label())}, true, false},
		"an older record unmarked":         {[]Snapshot{ticket(false, older, rec, mark)}, true, false},
		"a mark for each record":           {[]Snapshot{ticket(false, older, rec, mark, cleaned(hashA, 4, 9))}, false, true},
		"unreadable alone":                 {[]Snapshot{ticket(false, "t:file:new:"+hashA)}, false, false},
		"unreadable beside a covered one":  {[]Snapshot{ticket(false, rec, mark, "t:file:new:"+hashA)}, false, false},
		"unreadable on another, read last": {[]Snapshot{ticket(false, rec, mark), ticket(true, "t:file:new:"+hashA)}, false, false},
		"unreadable beside a wanted one":   {[]Snapshot{ticket(false, rec, "t:file:new:"+hashA)}, true, false},
	} {
		uses := UsesOf(tc.snaps, 0)
		if uses.Wanted[hashA] != tc.wanted || uses.Cleaned[hashA] != tc.cleaned || !uses.Settled {
			t.Errorf("%s: %+v, want wanted %v, cleaned %v and settled", name, uses, tc.wanted, tc.cleaned)
		}
	}
	if UsesOf(nil, 1).Settled {
		t.Error("settled with a ticket that cannot be read")
	}
}
