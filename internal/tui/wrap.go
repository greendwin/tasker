package tui

import (
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// wrapStyled wraps text to width, each line with its styling whole: a style
// that a line break falls into is closed before the break and opened again
// after it, since a line is drawn beside others and may be drawn without the
// one before it.
func wrapStyled(text string, width int) []string {
	lines := strings.Split(ansi.Wrap(text, width, ""), "\n")
	p := ansi.NewParser()
	var pen uv.Style
	for i, line := range lines {
		open := ""
		if !pen.IsZero() {
			open = pen.String()
		}
		var state byte
		for rest := line; rest != ""; {
			seq, _, n, next := ansi.DecodeSequence(rest, state, p)
			if ansi.HasCsiPrefix(seq) && p.Command() == 'm' {
				uv.ReadStyle(p.Params(), &pen)
			}
			rest, state = rest[n:], next
		}
		lines[i] = open + line
		if !pen.IsZero() {
			lines[i] += ansi.ResetStyle
		}
	}
	return lines
}
