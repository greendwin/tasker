package task

import "unicode"

// Unjoined is s without its joiners, the invisible U+200C and U+200D, that
// have a character to work on: one standing between two visible characters
// outside ASCII, as in a joined emoji or a Persian word. What tasker refuses in
// text it refuses in Unjoined(text), so a joiner anywhere else is refused as
// the invisible character it is: beside ASCII it does nothing but make two
// texts that look the same differ.
func Unjoined(s string) string {
	rs := []rune(s)
	out := make([]rune, 0, len(rs))
	for i, r := range rs {
		if isJoiner(r) && i > 0 && i+1 < len(rs) && joins(rs[i-1]) && joins(rs[i+1]) {
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

func isJoiner(r rune) bool { return r == '\u200c' || r == '\u200d' }

func joins(r rune) bool {
	return r > unicode.MaxASCII && r != unicode.ReplacementChar && unicode.IsPrint(r)
}
