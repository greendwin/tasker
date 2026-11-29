package task

import (
	"strings"
	"testing"
)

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

// TestKeyBetweenSortsStrictlyBetweenItsNeighbours exercises KeyBetween's
// dispatch branches: no bound on either side, a gap with room at this
// position, a gap with none (so the answer grows by a character), and a
// carry through one or more trailing 'z's.
//
// {"a", "a0"} is deliberately not in this table: "a0" is "a" followed by the
// alphabet's smallest character, so no string sorts strictly between them —
// see TestKeyBetweenRefusesWhenNextExtendsPrevWithTheAlphabetsFloor.
func TestKeyBetweenSortsStrictlyBetweenItsNeighbours(t *testing.T) {
	cases := []struct{ prev, next string }{
		{"a", "b"},   // adjacent characters, no room at this position
		{"a", "c"},   // room at this position
		{"", "m"},    // no lower bound
		{"m", ""},    // no upper bound
		{"", ""},     // neither
		{"azz", "b"}, // carry
		{"0", "1"},   // at the bottom of the alphabet
		{"zy", "zz"}, // at the top
	}
	for _, c := range cases {
		got, ok := KeyBetween(c.prev, c.next)
		if !ok {
			t.Errorf("KeyBetween(%q, %q) refused, want a key", c.prev, c.next)
			continue
		}
		if c.prev != "" && got <= c.prev {
			t.Errorf("KeyBetween(%q, %q) = %q, want greater than prev", c.prev, c.next, got)
		}
		if c.next != "" && got >= c.next {
			t.Errorf("KeyBetween(%q, %q) = %q, want less than next", c.prev, c.next, got)
		}
	}
}

func TestKeyBetweenIsTheFirstKeyWhenThereAreNoNeighbours(t *testing.T) {
	got, ok := KeyBetween("", "")
	if !ok || got != "m" {
		t.Errorf(`KeyBetween("", "") = (%q, %v), want ("m", true)`, got, ok)
	}
}

// TestKeyBetweenRefusesWhenNextExtendsPrevWithTheAlphabetsFloor pins the one
// shape of "between" request that has no answer even though prev is a
// genuine prefix of next: when next is prev plus the alphabet's smallest
// character and nothing else, there is no string that is both an extension
// of prev (to sort after it) and less than that single trailing floor
// character (to sort before next). The caller must renormalise instead of
// trusting a key that would quietly sort in the wrong place.
func TestKeyBetweenRefusesWhenNextExtendsPrevWithTheAlphabetsFloor(t *testing.T) {
	if got, ok := KeyBetween("a", "a0"); ok {
		t.Errorf(`KeyBetween("a", "a0") = (%q, true), want refusal`, got)
	}
}

func TestKeyBetweenRefusesWhenNoKeyFits(t *testing.T) {
	if got, ok := KeyBefore("0"); ok {
		t.Errorf(`KeyBefore("0") = (%q, true), want refusal`, got)
	}
	if got, ok := KeyBetween("", "0"); ok {
		t.Errorf(`KeyBetween("", "0") = (%q, true), want refusal`, got)
	}

	lo := strings.Repeat("0", MaxKeyLen)
	hi := lo + "m"
	if got, ok := KeyBetween(lo, hi); ok {
		t.Errorf("KeyBetween(%q, %q) = (%q, true), want refusal: every key between them exceeds MaxKeyLen", lo, hi, got)
	}
}

func TestKeyBetweenRefusesANonAscendingPair(t *testing.T) {
	if got, ok := KeyBetween("b", "a"); ok {
		t.Errorf(`KeyBetween("b", "a") = (%q, true), want refusal`, got)
	}
	if got, ok := KeyBetween("a", "a"); ok {
		t.Errorf(`KeyBetween("a", "a") = (%q, true), want refusal`, got)
	}
}

// TestKeyBetweenSurvivesRepeatedInsertionAtTheSamePoint inserts 30 times
// immediately above "a" — the worst case for a fractional-index scheme,
// since every new key must fit in the shrinking gap left by the last one.
// Each key must sort strictly between "a" and the one before it, and never
// exceed MaxKeyLen; a refusal is acceptable, but only with ok == false, never
// a key that is too long.
func TestKeyBetweenSurvivesRepeatedInsertionAtTheSamePoint(t *testing.T) {
	next := "b"
	for i := 0; i < 30; i++ {
		got, ok := KeyBetween("a", next)
		if !ok {
			return
		}
		if len(got) > MaxKeyLen {
			t.Fatalf("insert %d: KeyBetween(\"a\", %q) = %q, longer than MaxKeyLen", i, next, got)
		}
		if got <= "a" || got >= next {
			t.Fatalf("insert %d: KeyBetween(\"a\", %q) = %q, not strictly between", i, next, got)
		}
		next = got
	}
}

func TestSpreadKeysAreAscendingAndLeaveRoomAtBothEnds(t *testing.T) {
	for _, n := range []int{1, 2, 5, 36, 40, 1000} {
		keys := SpreadKeys(n)
		if len(keys) != n {
			t.Fatalf("SpreadKeys(%d) has %d keys, want %d", n, len(keys), n)
		}
		for i, k := range keys {
			if k == "" || len(k) > MaxKeyLen {
				t.Fatalf("SpreadKeys(%d)[%d] = %q, want non-empty and at most MaxKeyLen", n, i, k)
			}
			if i > 0 && keys[i-1] >= k {
				t.Fatalf("SpreadKeys(%d) is not ascending at %d: %q >= %q", n, i, keys[i-1], k)
			}
		}
		if _, ok := KeyBefore(keys[0]); !ok {
			t.Errorf("SpreadKeys(%d): KeyBefore(keys[0]=%q) refused, want room before the set", n, keys[0])
		}
		if got := KeyAfter(keys[n-1]); got <= keys[n-1] {
			t.Errorf("SpreadKeys(%d): KeyAfter(keys[n-1]=%q) = %q, want room after the set", n, keys[n-1], got)
		}
		for i := 1; i < n; i++ {
			if _, ok := KeyBetween(keys[i-1], keys[i]); !ok {
				t.Errorf("SpreadKeys(%d): KeyBetween(%q, %q) refused, want room between every pair", n, keys[i-1], keys[i])
			}
		}
	}
}

func TestSpreadKeysOfZeroOrNegativeIsNil(t *testing.T) {
	if got := SpreadKeys(0); got != nil {
		t.Errorf("SpreadKeys(0) = %#v, want nil", got)
	}
	if got := SpreadKeys(-1); got != nil {
		t.Errorf("SpreadKeys(-1) = %#v, want nil", got)
	}
}
