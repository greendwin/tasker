package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// lineEdit is one line of editable text with a cursor: the bottom prompts
// and the in-place title edit share it. pos is a rune index, 0..len(text).
type lineEdit struct {
	text []rune
	pos  int
}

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
// the end of the text.
func (e lineEdit) view(w int) string {
	cells := append(append([]rune(nil), e.text...), ' ')
	width := func(r rune) int { return ansi.StringWidth(string(r)) }
	// Start as far left as still shows the cursor cell.
	start, used := e.pos, width(cells[e.pos])
	if used > w {
		return ""
	}
	for start > 0 && used+width(cells[start-1]) <= w {
		start--
		used += width(cells[start])
	}
	end := e.pos + 1
	for end < len(cells)-1 && used+width(cells[end]) <= w {
		used += width(cells[end])
		end++
	}
	var out strings.Builder
	for i := start; i < end; i++ {
		if i == e.pos {
			out.WriteString(reverseOn + string(cells[i]) + reverseOff)
		} else {
			out.WriteRune(cells[i])
		}
	}
	return out.String()
}
