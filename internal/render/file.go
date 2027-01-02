package render

import (
	"fmt"
	"math"
	"slices"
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

// FileNoun names n files: "image" when all of them are images, else "file", in
// the plural unless n is 1.
func FileNoun(n int, images bool) string {
	name := "file"
	if images {
		name = "image"
	}
	if n == 1 {
		return name
	}
	return name + "s"
}

// fileCount is a TUI row's "(2 images)" or "(3 files)", without those that were
// cleaned up, or "" when t has none.
func fileCount(t *task.Task) string {
	files := t.KeptFiles()
	if len(files) == 0 {
		return ""
	}
	images := !slices.ContainsFunc(files, func(f task.File) bool { return !f.IsImage() })
	return fmt.Sprintf("(%d %s)", len(files), FileNoun(len(files), images))
}

// FileLines is a line for each file of t in aligned columns: its number, name,
// size in pixels and bytes, and when it was added, or why it is not here. state
// is asked about those that were not cleaned up; nil says that they are here.
// Without a single name there is no such column, nor without a single picture
// one of pixels. The number, which a command takes, is styled as a ref, and what
// follows the name is dimmed.
func FileLines(t *task.Task, state func(task.File) task.FileState, st Styles) []string {
	return FileLinesIn(t, state, st, math.MaxInt)
}

// shortestName is the fewest cells a file's name is cut to: less says nothing.
const shortestName = 4

// FileLinesIn is FileLines with the names cut, as far as that helps, so that
// the lines of the files that are here fit in w cells. Why a file is not here is
// too long for that.
func FileLinesIn(t *task.Task, state func(task.File) task.FileState, st Styles, w int) []string {
	type row struct{ number, name, pixels, size, rest string }
	rows := make([]row, len(t.Files))
	var number, name, pixels, size, added int // widths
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
			added = len(r.rest)
		}
		rows[i] = r
		number, name = max(number, len(r.number)), max(name, ansi.StringWidth(r.name))
		pixels, size = max(pixels, len(r.pixels)), max(size, len(r.size))
	}

	if added > 0 && name > shortestName {
		line := number + 2 + name + 2 + size + 2 + added
		if pixels > 0 {
			line += pixels + 2
		}
		if line > w {
			name = max(name-(line-w), shortestName)
		}
	}

	lines := make([]string, len(rows))
	for i, r := range rows {
		line := strings.Repeat(" ", number-len(r.number)) + st.Ref(r.number) + "  "
		if name > 0 {
			cut := ansi.Truncate(r.name, name, "…")
			line += cut + strings.Repeat(" ", name-ansi.StringWidth(cut)) + "  "
		}
		rest := ""
		if r.size != "" {
			if pixels > 0 {
				rest = fmt.Sprintf("%-*s  ", pixels, r.pixels)
			}
			rest += fmt.Sprintf("%*s  ", size, r.size)
		}
		lines[i] = line + st.Count(rest+r.rest)
	}
	return lines
}
