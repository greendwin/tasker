package render

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/task"
)

// MissingReason says why a file is not here, "" for one that is.
func MissingReason(s task.FileState) string {
	switch s {
	case task.FileAway:
		return "not on this machine; tasker sync gets it if the remote still has it"
	case task.FileRemoved:
		return "removed"
	case task.FileTooLarge:
		return "larger than the 1 MB an image may take"
	}
	return ""
}

// FileLines is a line for each file in aligned columns: its number, name,
// size in pixels and bytes, and when it was added, or why it is not here. A nil
// state says that all are here. Without a single name there is no such column.
func FileLines(imgs []task.File, state func(task.File) task.FileState) []string {
	type row struct{ number, name, pixels, size, rest string }
	rows := make([]row, len(imgs))
	var number, name, pixels, size int // widths
	for i, im := range imgs {
		r := row{number: strconv.Itoa(im.Number), name: StripControl(im.Name)}
		if state != nil {
			r.rest = MissingReason(state(im))
		}
		if r.rest == "" {
			r.pixels = fmt.Sprintf("%dx%d", im.Width, im.Height)
			r.size = picture.Size(im.Bytes)
			r.rest = localTime(im.Added)
		}
		rows[i] = r
		number, name = max(number, len(r.number)), max(name, ansi.StringWidth(r.name))
		pixels, size = max(pixels, len(r.pixels)), max(size, len(r.size))
	}

	lines := make([]string, len(rows))
	for i, r := range rows {
		line := fmt.Sprintf("%*s  ", number, r.number)
		if name > 0 {
			line += r.name + strings.Repeat(" ", name-ansi.StringWidth(r.name)) + "  "
		}
		if r.pixels != "" {
			line += fmt.Sprintf("%-*s  %*s  ", pixels, r.pixels, size, r.size)
		}
		lines[i] = line + r.rest
	}
	return lines
}
