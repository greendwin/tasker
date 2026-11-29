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
