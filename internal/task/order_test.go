package task

import "testing"

func TestKeyAfter(t *testing.T) {
	cases := map[string]string{
		"":    "m",
		"m":   "n",
		"a":   "b",
		"az":  "b",
		"a9z": "aa",
		"z":   "zm",
		"zz":  "zzm",
	}
	for prev, want := range cases {
		got := KeyAfter(prev)
		if got != want {
			t.Errorf("KeyAfter(%q) = %q, want %q", prev, got, want)
		}
		if prev != "" && got <= prev {
			t.Errorf("KeyAfter(%q) = %q is not greater", prev, got)
		}
	}
}

// TestKeyAfterIsGreaterThanAForeignKey pins what happens to a key that was
// not written by tasker: a plain `git bug` user can put any text in a
// t:ord: label, and appending after it must still produce a key that sorts
// later rather than panicking or going backwards.
func TestKeyAfterIsGreaterThanAForeignKey(t *testing.T) {
	for _, prev := range []string{"A", "!", "a-b", "é", "~", "zzz~"} {
		if got := KeyAfter(prev); got <= prev {
			t.Errorf("KeyAfter(%q) = %q, want a greater key", prev, got)
		}
	}
}

// TestKeyAfterStaysOrderedOverManyInserts is the invariant the sibling order
// rests on: appending repeatedly never produces a key that sorts before the
// one it follows.
//
// The plan's sketch of this test also asked for len(keys[999]) <= 6. That is
// unreachable given the cases above: KeyAfter("z") is "zm" and KeyAfter("m")
// is "n", which together force the chain m, n, ... z, zm, zn, ... zz, zzm,
// growing one character per 13 appends. The bound asserted here is the one
// the algorithm actually holds to, and it is still far below the one
// character per append a naive scheme would cost.
func TestKeyAfterStaysOrderedOverManyInserts(t *testing.T) {
	const inserts = 1000

	keys := make([]string, 0, inserts)
	prev := ""
	for i := 0; i < inserts; i++ {
		prev = KeyAfter(prev)
		keys = append(keys, prev)
	}

	for i := 1; i < len(keys); i++ {
		if keys[i-1] >= keys[i] {
			t.Fatalf("key %d (%q) does not sort before key %d (%q)", i-1, keys[i-1], i, keys[i])
		}
	}
	if got, limit := len(keys[inserts-1]), inserts/13+1; got > limit {
		t.Errorf("key %d is %d characters long, want at most %d", inserts-1, got, limit)
	}
}
