package task

// orderAlphabet is the alphabet a t:ord: key is written in. Its characters
// are in ASCII order, so two keys compare with a plain string comparison and
// a sibling list sorts without decoding anything.
const orderAlphabet = "0123456789abcdefghijklmnopqrstuvwxyz"

// orderMid is appended when a key cannot be incremented in place, which is
// the only way past a key that is already all 'z'. It is the midpoint of the
// alphabet's letters rather than of the whole alphabet, so that the first
// key tasker ever writes leaves room on both sides of it for the KeyBetween
// that slice 3 adds.
const orderMid = 'm'

// KeyAfter returns a key that sorts strictly after prev, and the first key —
// "m" — when prev is empty.
//
// It increments the last character that has a successor in the alphabet and
// drops everything after it, which keeps a key short: "az" is followed by
// "b", not by "az0". Only when no character can be incremented, as in "zz",
// does the key grow, by one appended character.
//
// A character outside the alphabet is treated as whatever it compares as:
// the successor chosen is the smallest alphabet character strictly greater
// than it, and a character above 'z' has none. A t:ord: key written by hand
// or by another tool is therefore still appended after, never before.
func KeyAfter(prev string) string {
	for i := len(prev) - 1; i >= 0; i-- {
		if next, ok := afterChar(prev[i]); ok {
			return prev[:i] + string(next)
		}
	}
	return prev + string(orderMid)
}

// afterChar returns the smallest alphabet character strictly greater than c,
// and false when c is at or above the alphabet's last character.
func afterChar(c byte) (byte, bool) {
	for i := 0; i < len(orderAlphabet); i++ {
		if orderAlphabet[i] > c {
			return orderAlphabet[i], true
		}
	}
	return 0, false
}

// MaxKeyLen bounds how long a t:ord: key KeyBetween, KeyBefore or SpreadKeys
// will write. Repeatedly inserting at the same point can only be answered by
// a longer and longer key (there is no other way to make room), so without a
// limit a pathological sequence of inserts would grow a label without bound.
// Past this length the three refuse instead, pushing the caller to
// renormalise the whole sibling list with SpreadKeys rather than keep
// shaving off a smaller and smaller sliver of the same gap.
const MaxKeyLen = 12

// capLen refuses a candidate key once it grows past MaxKeyLen, rather than
// ever handing back a key that is correct but unbounded in length.
func capLen(key string) (string, bool) {
	if len(key) > MaxKeyLen {
		return "", false
	}
	return key, true
}

// midChar returns the smallest alphabet character strictly between lo and
// hi, and false when the alphabet has no character in that open interval —
// which happens whenever lo and hi are adjacent in the alphabet, or equal.
func midChar(lo, hi byte) (byte, bool) {
	for i := 0; i < len(orderAlphabet); i++ {
		if orderAlphabet[i] > lo && orderAlphabet[i] < hi {
			return orderAlphabet[i], true
		}
	}
	return 0, false
}

// countBelow returns how many alphabet characters sort strictly below c. For
// a character drawn from the alphabet this is exactly its index, so it
// doubles as a position to bisect: splitting it in two is how KeyBefore
// finds a character with room on both sides of it, rather than merely the
// one immediately below c.
func countBelow(c byte) int {
	n := 0
	for ; n < len(orderAlphabet) && orderAlphabet[n] < c; n++ {
	}
	return n
}

// KeyBetween returns a key that sorts strictly between prev and next, and
// false when no such key exists. Either bound may be empty, meaning no
// bound on that side: KeyBetween("", "") is the first key tasker ever
// writes, the same "m" that KeyAfter("") gives; KeyBetween(prev, "") is
// KeyAfter(prev); KeyBetween("", next) is KeyBefore(next). A prev that does
// not sort before next — including prev == next, which is what two
// worktrees inserting concurrently produce — is refused rather than
// silently reordered.
//
// Otherwise prev and next share a longest common prefix p; the answer
// always starts with p, because anything that starts lower than p's next
// character already sorts below prev, and anything that starts higher
// already sorts above next. What follows p is decided by the first place
// the two keys differ:
//
//   - prev is itself a prefix of next (its tail is empty): the only room
//     left is below next's remaining tail, so the answer is p followed by
//     KeyBefore of that tail. When next is prev plus exactly the alphabet's
//     smallest character, even that has no answer — "a" and "a0" have
//     nothing strictly between them — and KeyBetween refuses rather than
//     hand back a key that doesn't actually fit.
//   - the tails differ at their first character, ca < cb. An alphabet
//     character strictly between ca and cb, appended to p, is the answer.
//     When ca and cb are adjacent, there is no such character, so the
//     answer is p + ca + KeyAfter of the rest of prev's tail: still greater
//     than prev because of that suffix, and still less than next because it
//     starts with ca, which is below cb.
func KeyBetween(prev, next string) (string, bool) {
	if prev == "" && next == "" {
		return string(orderMid), true
	}
	if next == "" {
		return capLen(KeyAfter(prev))
	}
	if prev == "" {
		return KeyBefore(next)
	}
	if prev >= next {
		return "", false
	}

	i := 0
	for i < len(prev) && i < len(next) && prev[i] == next[i] {
		i++
	}
	p, ta, tb := prev[:i], prev[i:], next[i:]

	if ta == "" {
		before, ok := KeyBefore(tb)
		if !ok {
			return "", false
		}
		return capLen(p + before)
	}

	ca, cb := ta[0], tb[0]
	if c, ok := midChar(ca, cb); ok {
		return capLen(p + string(c))
	}
	return capLen(p + string(ca) + KeyAfter(ta[1:]))
}

// KeyBefore returns a key that sorts strictly before next, and false when
// next is already at the bottom of the key space — next is empty, or every
// character in it is the alphabet's smallest.
//
// With next[0] above the alphabet's first character, the answer is a
// single character: not the one immediately below next[0], which would
// leave no room for a later KeyBefore of the result, but the one halfway
// between the alphabet's first character and next[0]. When next[0] is only
// one step above the first character, that halfway point isn't a whole
// character, so the answer instead steps down to the first character and
// recurses — one level deeper, with the same halfway reasoning — to carve
// out the room a single step can't give.
//
// With next[0] already at the first character, nothing can sort below it in
// a single position, so the answer is that same character followed by a
// recursive KeyBefore of the rest of next — which is how "00m" is found
// below "01".
func KeyBefore(next string) (string, bool) {
	if next == "" {
		return "", false
	}

	c := next[0]
	n := countBelow(c)
	switch {
	case n >= 2:
		return capLen(string(orderAlphabet[n/2]))
	case n == 1:
		return capLen(string(orderAlphabet[0]) + string(orderMid))
	default:
		rest, ok := KeyBefore(next[1:])
		if !ok {
			return "", false
		}
		return capLen(string(c) + rest)
	}
}

// SpreadKeys returns n ascending keys, suitable for renormalising a whole
// sibling list at once rather than threading KeyBetween through it one
// insert at a time. n <= 0 returns nil.
//
// All n keys share the shortest fixed length whose alphabet space — that
// length's worth of base-len(orderAlphabet) digits — holds at least n+2
// points, and they are the n points of that space picked evenly, excluding
// the very first and very last point. Reserving those two points, rather
// than spreading across the whole space, is what leaves room for a
// KeyBefore of the first key and a KeyAfter of the last one, exactly as if
// this were an ordinary gap between two siblings instead of the two edges
// of the space.
func SpreadKeys(n int) []string {
	if n <= 0 {
		return nil
	}

	base := len(orderAlphabet)
	length := 1
	total := base
	for total < n+2 {
		length++
		total *= base
	}

	keys := make([]string, n)
	for i := 0; i < n; i++ {
		idx := (i + 1) * (total - 1) / (n + 1)
		keys[i] = encodeBase(idx, length, base)
	}
	return keys
}

// encodeBase renders idx as a fixed-width, zero-padded base-len(orderAlphabet)
// number using orderAlphabet as its digits, most significant digit first —
// the same digit order the alphabet itself sorts in, so keys of the same
// length compare correctly as plain strings.
func encodeBase(idx, length, base int) string {
	buf := make([]byte, length)
	for i := length - 1; i >= 0; i-- {
		buf[i] = orderAlphabet[idx%base]
		idx /= base
	}
	return string(buf)
}
