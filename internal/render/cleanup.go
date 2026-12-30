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
		writeLargest(&out, here[:min(len(here), largestShown)], hashLengths(r.Files, r.Unused))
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
// while another hash of the lists starts the same.
func hashLengths(lists ...[]task.CleanupFile) map[string]int {
	var all []string
	for _, fs := range lists {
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

// CleanupPlan lists the files that a cleanup is about to delete, all of them,
// for the user to agree to.
func CleanupPlan(p task.CleanupPlan, o Options) string {
	st := NewStyles(o.Color)
	lens := hashLengths(p.Files)
	var hashW, nameW, sizeW, away int
	var total int64
	names, sizes := make([]string, len(p.Files)), make([]string, len(p.Files))
	for i, f := range p.Files {
		names[i] = ansi.Truncate(StripControl(f.Name), cleanupNameWidth, "…")
		sizes[i] = picture.Size(int(f.Size))
		hashW, nameW, sizeW = max(hashW, lens[f.Hash]), max(nameW, ansi.StringWidth(names[i])), max(sizeW, len(sizes[i]))
		total += f.Size
		if !f.Here {
			away++
		}
	}
	var out strings.Builder
	for i, f := range p.Files {
		tickets := make([]string, len(f.Tickets))
		for j, t := range f.Tickets {
			tickets[j] = HeaderRef(t)
			if !t.Status.Closed() {
				tickets[j] += " " + st.Warn("(open)")
			}
		}
		fmt.Fprintf(&out, "  %-*s  %s  %*s  %s", hashW, f.Hash[:lens[f.Hash]],
			names[i]+strings.Repeat(" ", nameW-ansi.StringWidth(names[i])), sizeW, sizes[i], strings.Join(tickets, ", "))
		if !f.Here {
			out.WriteString("  not on this machine")
		}
		out.WriteString("\n")
		for _, name := range otherNames(f) {
			fmt.Fprintf(&out, "  %*s  also named %s\n", hashW, "", name)
		}
	}
	fmt.Fprintf(&out, "\n%s, %s\n", fileCount(len(p.Files)), picture.SizeMB(total))
	switch {
	case away == 1:
		out.WriteString("1 file is not on this machine; its size is as it was attached\n")
	case away > 1:
		fmt.Fprintf(&out, "%s are not on this machine; their sizes are as they were attached\n", fileCount(away))
	}
	out.WriteString("This cannot be undone.\n")
	return out.String()
}

// otherNames is the names of f on its tickets but for the one it is listed by.
func otherNames(f task.CleanupFile) []string {
	seen := map[string]bool{"": true, StripControl(f.Name): true}
	var out []string
	for _, t := range f.Tickets {
		for _, r := range t.Uncleaned(f.Hash) {
			if name := StripControl(r.Name); !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	return out
}

// CleanupSkipped is a line for each reason why --closed left files.
func CleanupSkipped(s task.CleanupSkipped) string {
	var out strings.Builder
	for _, r := range []struct {
		n   int
		why string
	}{
		{s.Shared, "on an open task too, or under a name of another type"},
		{s.TooLate, "closed or attached too lately"},
		{s.Unknown, "when their tasks were closed is not known"},
		{s.Unparsed, "also in a record this tasker cannot read"},
	} {
		if r.n > 0 {
			fmt.Fprintf(&out, "%s: %s\n", filesStay(r.n), r.why)
		}
	}
	return out.String()
}

// CleanupLeft names the files that stay because their tasks changed after the
// user agreed; "" for none.
func CleanupLeft(left []task.CleanupFile) string {
	if len(left) == 0 {
		return ""
	}
	its := "their"
	if len(left) == 1 {
		its = "its"
	}
	var out strings.Builder
	fmt.Fprintf(&out, "%s, as %s tasks changed meanwhile:\n", filesStay(len(left)), its)
	lens := hashLengths(left)
	for _, f := range left {
		fmt.Fprintf(&out, "  %s  %s\n", f.Hash[:lens[f.Hash]], ansi.Truncate(StripControl(f.Name), cleanupNameWidth, "…"))
	}
	return out.String()
}

// CleanupDone is what a cleanup of files says at its end.
func CleanupDone(files []task.CleanupFile) string {
	var total int64
	for _, f := range files {
		total += f.Size
	}
	return fmt.Sprintf("Cleaned up %s, %s\n", fileCount(len(files)), picture.SizeMB(total))
}

// CleanupFinished says that a cleanup with nothing new to do deleted the n
// files that an earlier one had left here.
func CleanupFinished(n int) string {
	return fmt.Sprintf("Nothing new to clean up. Finished an earlier cleanup of %s.\n", fileCount(n))
}

func filesStay(n int) string {
	if n == 1 {
		return "1 file stays"
	}
	return fileCount(n) + " stay"
}
