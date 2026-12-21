package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// lineEdit is one line of editable text with a cursor: the bottom prompts
// and the in-place title edit share it. pos is a rune index, 0..len(text).
// off is the first rune view drew: the window moves only when the cursor
// leaves it.
type lineEdit struct {
	text []rune
	pos  int
	off  int
}

// cutMark stands in for the text cut off at an edge of the window.
const cutMark = "…"

// newLineEdit starts an edit of s, made fit for one line, with the cursor at
// the end.
func newLineEdit(s string) lineEdit {
	t := promptText(s)
	return lineEdit{text: t, pos: len(t)}
}

func (e lineEdit) String() string { return string(e.text) }

// insert puts s, made fit for one line, at the cursor: typing and paste.
func (e *lineEdit) insert(s string) {
	r := promptText(s)
	e.text = append(e.text[:e.pos:e.pos], append(r, e.text[e.pos:]...)...)
	e.pos += len(r)
}

// key applies one editing key and reports whether k was one.
func (e *lineEdit) key(k string) bool {
	switch k {
	case "left":
		e.pos = max(e.pos-1, 0)
	case "right":
		e.pos = min(e.pos+1, len(e.text))
	case "home", "ctrl+a":
		e.pos = 0
	case "end":
		e.pos = len(e.text)
	case "alt+b":
		e.pos = e.wordStart()
	case "alt+f":
		e.pos = e.wordEnd()
	case "backspace":
		if e.pos > 0 {
			e.cut(e.pos-1, e.pos)
		}
	case "delete":
		if e.pos < len(e.text) {
			e.cut(e.pos, e.pos+1)
		}
	case "ctrl+w":
		e.cut(e.wordStart(), e.pos)
	case "ctrl+k":
		e.text = e.text[:e.pos]
	case "ctrl+u":
		e.text, e.pos = nil, 0
	default:
		return false
	}
	return true
}

// cut removes the runes [from, to) and leaves the cursor at from.
func (e *lineEdit) cut(from, to int) {
	e.text = append(e.text[:from:from], e.text[to:]...)
	e.pos = from
}

// wordStart is where alt+b goes: back over spaces, then over the word.
func (e *lineEdit) wordStart() int {
	i := e.pos
	for i > 0 && e.text[i-1] == ' ' {
		i--
	}
	for i > 0 && e.text[i-1] != ' ' {
		i--
	}
	return i
}

// wordEnd is where alt+f goes: on over spaces, then over the word.
func (e *lineEdit) wordEnd() int {
	i := e.pos
	for i < len(e.text) && e.text[i] == ' ' {
		i++
	}
	for i < len(e.text) && e.text[i] != ' ' {
		i++
	}
	return i
}

// view draws the text in at most w cells: a window of it that holds the
// cursor, which is drawn in reverse video over its rune, or over a space at
// the end of the text. The window stays where the last view left it while
// the cursor is inside, and moves just enough to show the cursor when it is
// not. An edge where text is cut shows cutMark, when w leaves room for it.
func (e *lineEdit) view(w int) string {
	// The space after the text is a cell only while the cursor is on it.
	cells := e.text
	if e.pos == len(e.text) {
		cells = append(append([]rune(nil), e.text...), ' ')
	}
	width := func(r rune) int { return ansi.StringWidth(string(r)) }
	if width(cells[e.pos]) > w {
		return ""
	}
	// Marks need room for themselves and the widest cursor cell: 1 + 2 + 1.
	marks := w >= 4
	// window is the runes [off, end) that fit from off, and whether either
	// edge is cut.
	window := func(off int) (end int, left, right bool) {
		left = marks && off > 0
		used := 0
		if left {
			used = 1
		}
		end = off
		for end < len(cells) && used+width(cells[end]) <= w {
			used += width(cells[end])
			end++
		}
		if marks && end < len(cells) {
			right = true
			for end > off && used+1 > w {
				end--
				used -= width(cells[end])
			}
		}
		return end, left, right
	}
	shows := func(off int) bool {
		end, _, _ := window(off)
		return off <= e.pos && e.pos < end
	}
	e.off = min(e.off, e.pos)
	// Text that shrank leaves room on the right: the window moves back over it.
	for e.off > 0 {
		if end, _, right := window(e.off - 1); right || end < e.pos+1 {
			break
		}
		e.off--
	}
	for e.off < e.pos && !shows(e.off) {
		e.off++
	}
	end, left, right := window(e.off)
	var out strings.Builder
	if left {
		out.WriteString(cutMark)
	}
	for i := e.off; i < end; i++ {
		if i == e.pos {
			out.WriteString(reverseOn + string(cells[i]) + reverseOff)
		} else {
			out.WriteRune(cells[i])
		}
	}
	if right {
		out.WriteString(cutMark)
	}
	return out.String()
}
