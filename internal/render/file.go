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
func MissingReason(m task.MissingFile) string {
	switch m.State {
	case task.FileAway:
		return "not on this machine; tasker sync gets it if the remote still has it"
	case task.FileCleaned:
		return "cleaned up " + m.Cleaned.Local().Format("2006-01-02")
	case task.FileTooLarge:
		if m.File.IsImage() {
			return "larger than the 1 MB an image may take"
		}
		return "larger than the 5 MB a file may take"
	}
	return ""
}

// FileLines is a line for each file of t in aligned columns: its number, name,
// size in pixels and bytes, and when it was added, or why it is not here. state
// is asked about those that were not cleaned up; nil says that they are here.
// Without a single name there is no such column, nor without a single picture
// one of pixels.
func FileLines(t *task.Task, state func(task.File) task.FileState) []string {
	type row struct{ number, name, pixels, size, rest string }
	rows := make([]row, len(t.Files))
	var number, name, pixels, size int // widths
	for i, f := range t.Files {
		r := row{number: strconv.Itoa(f.Number), name: StripControl(f.Name)}
		m := task.MissingFile{File: f}
		if when, ok := t.CleanedAt(f); ok {
			m.State, m.Cleaned = task.FileCleaned, when
		} else if state != nil {
			m.State = state(f)
		}
		if r.rest = MissingReason(m); r.rest == "" {
			if f.IsImage() {
				r.pixels = fmt.Sprintf("%dx%d", f.Width, f.Height)
			}
			r.size = picture.Size(f.Bytes)
			r.rest = localTime(f.Added)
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
		if r.size != "" {
			if pixels > 0 {
				line += fmt.Sprintf("%-*s  ", pixels, r.pixels)
			}
			line += fmt.Sprintf("%*s  ", size, r.size)
		}
		lines[i] = line + r.rest
	}
	return lines
}
