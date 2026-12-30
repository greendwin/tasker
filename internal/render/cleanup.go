package render

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/task"
)

const (
	// largestShown is how many files the report lists by name.
	largestShown = 10
	// cleanupNameWidth cuts a name that would wreck the table.
	cleanupNameWidth = 40
	// minHashLen is how much of a hash is shown.
	minHashLen = 7
)

// CleanupReport is what tasker cleanup says alone: what takes the space, and
// which files could go. Files not on this machine are only counted.
func CleanupReport(r task.CleanupReport, o Options) string {
	var here []task.CleanupFile
	away := 0
	for _, f := range r.Files {
		if f.Here {
			here = append(here, f)
		} else {
			away++
		}
	}

	var out strings.Builder
	sizes := []string{picture.SizeMB(r.History)}
	var total int64
	for _, f := range here {
		total += f.Size
	}
	if len(here) > 0 {
		sizes = append(sizes, picture.SizeMB(total))
	}
	width := 0
	for _, s := range sizes {
		width = max(width, len(s))
	}
	fmt.Fprintf(&out, "Board history   %*s   cannot be freed\n", width, sizes[0])
	if len(here) > 0 {
		fmt.Fprintf(&out, "Files           %*s   %s\n", width, sizes[1], fileCount(len(here)))
	}

	if len(r.Files) == 0 && len(r.Unused) == 0 {
		out.WriteString("\nNo files on the board.\n")
	}
	if len(here) > 0 {
		out.WriteString("\n")
		writeCleanupTypes(&out, here)
	}
	if len(r.Unused) > 0 {
		var size int64
		for _, f := range r.Unused {
			size += f.Size
		}
		line := fmt.Sprintf("On no task   %s, %s   tasker cleanup --unused", fileCount(len(r.Unused)), picture.SizeMB(size))
		if r.HasRemote {
			line += " (on this machine)"
		}
		out.WriteString("\n" + line + "\n")
		if r.Unreadable > 0 {
			fmt.Fprintf(&out, "%s this tasker cannot read might name them\n", taskCount(r.Unreadable))
		}
	}
	if away > 0 {
		verb := "are"
		if away == 1 {
			verb = "is"
		}
		fmt.Fprintf(&out, "\n%s %s not on this machine\n", fileCount(away), verb)
	}
	if r.Leftover > 0 {
		verb := "are"
		if r.Leftover == 1 {
			verb = "is"
		}
		fmt.Fprintf(&out, "\n%s cleaned up %s still here; the next cleanup or sync frees them\n", fileCount(r.Leftover), verb)
	}
	if len(here) > 0 {
		out.WriteString("\nLargest\n")
		writeLargest(&out, here[:min(len(here), largestShown)], hashLengths(r))
	}
	return out.String()
}

func fileCount(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

// writeCleanupTypes writes the table of types, the largest first.
func writeCleanupTypes(out *strings.Builder, files []task.CleanupFile) {
	type row struct {
		typ                 string
		n, closed           int
		size, closedSize    int64
		sizeText, closedStr string
	}
	byType := map[string]*row{}
	var rows []*row
	for _, f := range files {
		typ := StripControl(f.Type)
		if typ == "" {
			typ = "none"
		}
		r := byType[typ]
		if r == nil {
			r = &row{typ: typ}
			byType[typ], rows = r, append(rows, r)
		}
		r.n++
		r.size += f.Size
		if f.Closed {
			r.closed++
			r.closedSize += f.Size
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].size != rows[j].size {
			return rows[i].size > rows[j].size
		}
		return rows[i].typ < rows[j].typ
	})
	typeW, countW, sizeW := len("type"), len("files"), len("size")
	for _, r := range rows {
		r.sizeText = picture.SizeMB(r.size)
		r.closedStr = "-"
		if r.closed > 0 {
			r.closedStr = fileCount(r.closed) + ", " + picture.SizeMB(r.closedSize)
		}
		typeW = max(typeW, ansi.StringWidth(r.typ))
		countW = max(countW, len(fmt.Sprint(r.n)))
		sizeW = max(sizeW, len(r.sizeText))
	}
	fmt.Fprintf(out, "  %-*s  %*s   %*s   on closed tasks\n", typeW, "type", countW, "files", sizeW, "size")
	for _, r := range rows {
		fmt.Fprintf(out, "  %s  %*d   %*s   %s\n", r.typ+strings.Repeat(" ", typeW-ansi.StringWidth(r.typ)), countW, r.n, sizeW, r.sizeText, r.closedStr)
	}
}

// hashLengths is how much of each hash to show: seven characters, and more
// while another hash of the report starts the same.
func hashLengths(r task.CleanupReport) map[string]int {
	var all []string
	for _, fs := range [][]task.CleanupFile{r.Files, r.Unused} {
		for _, f := range fs {
			all = append(all, f.Hash)
		}
	}
	sort.Strings(all)
	common := func(a, b string) int {
		n := 0
		for n < len(a) && n < len(b) && a[n] == b[n] {
			n++
		}
		return n
	}
	lens := map[string]int{}
	for i, h := range all {
		n := minHashLen
		if i > 0 && all[i-1] != h {
			n = max(n, common(all[i-1], h)+1)
		}
		if i+1 < len(all) && all[i+1] != h {
			n = max(n, common(h, all[i+1])+1)
		}
		lens[h] = min(n, len(h))
	}
	return lens
}

// writeLargest lists files, a line each: hash, name, size, the first ticket
// naming it with how many more, and whether it is closed.
func writeLargest(out *strings.Builder, files []task.CleanupFile, hashLens map[string]int) {
	type row struct{ hash, name, size, ticket, state string }
	rows := make([]row, len(files))
	var hashW, nameW, sizeW, ticketW int
	for i, f := range files {
		r := row{hash: f.Hash[:min(len(f.Hash), hashLens[f.Hash])], size: picture.Size(int(f.Size)), state: "open"}
		r.name = ansi.Truncate(StripControl(f.Name), cleanupNameWidth, "…")
		if len(f.Tickets) > 0 {
			r.ticket = HeaderRef(f.Tickets[0])
			if n := len(f.Tickets) - 1; n > 0 {
				r.ticket += fmt.Sprintf(" +%d", n)
			}
		}
		if f.Closed {
			r.state = "done"
		}
		rows[i] = r
		hashW, nameW = max(hashW, len(r.hash)), max(nameW, ansi.StringWidth(r.name))
		sizeW, ticketW = max(sizeW, len(r.size)), max(ticketW, ansi.StringWidth(r.ticket))
	}
	for _, r := range rows {
		fmt.Fprintf(out, "  %-*s  %s  %*s  %s  %s\n", hashW, r.hash,
			r.name+strings.Repeat(" ", nameW-ansi.StringWidth(r.name)), sizeW, r.size,
			r.ticket+strings.Repeat(" ", ticketW-ansi.StringWidth(r.ticket)), r.state)
	}
}
