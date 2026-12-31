package render

import (
	"fmt"
	"slices"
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
	st := NewStyles(o.Color)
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
	fmt.Fprintf(&out, "%s   %*s   %s\n", st.Section("Board history"), width, sizes[0], st.Count("cannot be freed"))
	if len(here) > 0 {
		fmt.Fprintf(&out, "%s           %*s   %s\n", st.Section("Files"), width, sizes[1], st.Count(FileCount(len(here))))
	}

	if len(r.Files) == 0 && len(r.Unused) == 0 {
		out.WriteString("\nNo files on the board.\n")
	}
	if len(here) > 0 {
		out.WriteString("\n")
		writeCleanupTypes(&out, here, st)
	}
	if len(r.Unused) > 0 {
		var size int64
		for _, f := range r.Unused {
			size += f.Size
		}
		line := fmt.Sprintf("%s   %s, %s   %s", st.Section("On no task"), FileCount(len(r.Unused)), picture.SizeMB(size),
			st.Command("tasker cleanup --unused"))
		if r.HasRemote {
			line += st.Count(" (on this machine)")
		}
		out.WriteString("\n" + line + "\n")
		if r.Unreadable > 0 {
			out.WriteString(st.Warn(taskCount(r.Unreadable)+" this tasker cannot read might name them") + "\n")
		}
	}
	if away > 0 {
		verb := "are"
		if away == 1 {
			verb = "is"
		}
		out.WriteString("\n" + st.Count(fmt.Sprintf("%s %s not on this machine", FileCount(away), verb)) + "\n")
	}
	if r.Leftover > 0 {
		verb := "are"
		if r.Leftover == 1 {
			verb = "is"
		}
		out.WriteString("\n" + st.Count(fmt.Sprintf("%s cleaned up %s still here; the next cleanup or sync frees them", FileCount(r.Leftover), verb)) + "\n")
	}
	if len(here) > 0 {
		out.WriteString("\n" + st.Section("Largest") + "\n")
		writeLargest(&out, here[:min(len(here), largestShown)], hashLengths(r.Files, r.Unused), st)
	}
	return out.String()
}

// FileCount is n files in words.
func FileCount(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

// writeCleanupTypes writes the table of types, the largest first.
func writeCleanupTypes(out *strings.Builder, files []task.CleanupFile, st Styles) {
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
			r.closedStr = FileCount(r.closed) + ", " + picture.SizeMB(r.closedSize)
		}
		typeW = max(typeW, ansi.StringWidth(r.typ))
		countW = max(countW, len(fmt.Sprint(r.n)))
		sizeW = max(sizeW, len(r.sizeText))
	}
	out.WriteString("  " + st.Count(fmt.Sprintf("%-*s  %*s   %*s   on closed tasks", typeW, "type", countW, "files", sizeW, "size")) + "\n")
	for _, r := range rows {
		closed := st.Done // what a cleanup could free
		if r.closed == 0 {
			closed = st.Count
		}
		fmt.Fprintf(out, "  %s  %*d   %*s   %s\n", padRight(r.typ, typeW, st.Cat), countW, r.n, sizeW, r.sizeText, closed(r.closedStr))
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
func writeLargest(out *strings.Builder, files []task.CleanupFile, hashLens map[string]int, st Styles) {
	type row struct{ hash, name, size, ticket, styledTicket, state string }
	rows := make([]row, len(files))
	var hashW, nameW, sizeW, ticketW int
	for i, f := range files {
		r := row{hash: f.Hash[:min(len(f.Hash), hashLens[f.Hash])], size: picture.Size(int(f.Size)), state: st.Progress("open")}
		r.name = ansi.Truncate(StripControl(f.Name), cleanupNameWidth, "…")
		if len(f.Tickets) > 0 {
			r.ticket = HeaderRef(f.Tickets[0])
			r.styledTicket = styleRef(f.Tickets[0], r.ticket, 0, st)
			if n := len(f.Tickets) - 1; n > 0 {
				more := fmt.Sprintf(" +%d", n)
				r.ticket += more
				r.styledTicket += st.Count(more)
			}
		}
		if f.Closed {
			r.state = st.Done("done")
		}
		rows[i] = r
		hashW, nameW = max(hashW, len(r.hash)), max(nameW, ansi.StringWidth(r.name))
		sizeW, ticketW = max(sizeW, len(r.size)), max(ticketW, ansi.StringWidth(r.ticket))
	}
	for _, r := range rows {
		fmt.Fprintf(out, "  %s  %s  %*s  %s  %s\n", padRight(r.hash, hashW, st.Command),
			padRight(r.name, nameW, plain), sizeW, r.size,
			r.styledTicket+strings.Repeat(" ", ticketW-ansi.StringWidth(r.ticket)), r.state)
	}
}

// padRight is s painted by paint and filled up to width cells.
func padRight(s string, width int, paint func(string) string) string {
	return paint(s) + strings.Repeat(" ", max(width-ansi.StringWidth(s), 0))
}

// CleanupPlan lists the files that a cleanup is about to delete, all of them,
// for the user to agree to.
func CleanupPlan(p task.CleanupPlan, o Options) string {
	st := NewStyles(o.Color)
	files := slices.Concat(p.Files, p.Unused)
	lens := hashLengths(files)
	var hashW, nameW, sizeW, away int
	var total int64
	names, sizes := make([]string, len(files)), make([]string, len(files))
	for i, f := range files {
		names[i], sizes[i] = shownName(f), "unknown"
		if f.Size >= 0 {
			sizes[i] = picture.Size(int(f.Size))
			total += f.Size
		}
		hashW, nameW, sizeW = max(hashW, lens[f.Hash]), max(nameW, ansi.StringWidth(names[i])), max(sizeW, len(sizes[i]))
		if !f.Here {
			away++
		}
	}
	var out strings.Builder
	for i, f := range files {
		fmt.Fprintf(&out, "  %s  %s  %*s  ", padRight(f.Hash[:lens[f.Hash]], hashW, st.Command),
			padRight(names[i], nameW, plain), sizeW, sizes[i])
		if i >= len(p.Files) {
			out.WriteString(st.Count("on no task, "+unusedPlace(f, p.Remote)) + "\n")
			continue
		}
		tickets := make([]string, len(f.Tickets))
		for j, t := range f.Tickets {
			tickets[j] = styleRef(t, HeaderRef(t), 0, st)
			if !t.Status.Closed() {
				tickets[j] += " " + st.Warn("(open)")
			}
		}
		out.WriteString(strings.Join(tickets, ", "))
		if !f.Here {
			out.WriteString(st.Count("  not on this machine"))
		}
		out.WriteString("\n")
		for _, name := range otherNames(f) {
			fmt.Fprintf(&out, "  %*s  %s\n", hashW, "", st.Count("also named "+name))
		}
	}
	fmt.Fprintf(&out, "\n%s\n", st.Section(FileCount(len(files))+", "+picture.SizeMB(total)))
	switch {
	case away == 1:
		out.WriteString("1 file is not on this machine; its size is as it was attached\n")
	case away > 1:
		fmt.Fprintf(&out, "%s are not on this machine; their sizes are as they were attached\n", FileCount(away))
	}
	out.WriteString(st.Warn("This cannot be undone.") + "\n")
	return out.String()
}

// shownName is the name of f in a list. A file on no task has no type when its
// name is not known.
func shownName(f task.CleanupFile) string {
	if f.Type == "" && f.Name == "" && len(f.Tickets) == 0 {
		return "(name unknown)"
	}
	return ansi.Truncate(StripControl(f.Name), cleanupNameWidth, "…")
}

// unusedPlace is where a file on no task is deleted.
func unusedPlace(f task.CleanupFile, remote string) string {
	switch {
	case f.Here && f.Remote:
		return "here and on " + remote
	case f.Remote:
		return "on " + remote
	}
	return "here"
}

// CleanupKept names the files of p that stay on the remote; "" for none.
func CleanupKept(p task.CleanupPlan) string {
	if len(p.Kept) == 0 {
		return ""
	}
	stay, them := "1 file stays", "it"
	if len(p.Kept) > 1 {
		stay, them = FileCount(len(p.Kept))+" stay", "them"
	}
	var out strings.Builder
	fmt.Fprintf(&out, "%s on %s: no commit of the board names %s, and another clone may be about to send the one that does:\n", stay, p.Remote, them)
	files := make([]task.CleanupFile, len(p.Kept))
	for i, h := range p.Kept {
		files[i].Hash = h
	}
	lens := hashLengths(files, p.Files, p.Unused)
	for _, h := range p.Kept {
		out.WriteString("  " + h[:lens[h]] + "\n")
	}
	return out.String()
}

// UnusedDone says which files on no task were deleted on remote and here, and
// which stay here as a task names them again.
func UnusedDone(remote string, there, here, left []task.CleanupFile) string {
	var out strings.Builder
	if len(there) > 0 {
		fmt.Fprintf(&out, "Deleted %s on %s\n", FileCount(len(there)), remote)
	}
	if len(here) > 0 {
		var total int64
		for _, f := range here {
			total += f.Size
		}
		fmt.Fprintf(&out, "Deleted %s here, %s\n", FileCount(len(here)), picture.SizeMB(total))
	}
	if len(left) == 0 {
		return out.String()
	}
	fmt.Fprintf(&out, "%s here, on a task again meanwhile:\n", filesStay(len(left)))
	lens, sent := hashLengths(left), false
	for _, f := range left {
		fmt.Fprintf(&out, "  %s  %s\n", f.Hash[:lens[f.Hash]], shownName(f))
		sent = sent || slices.ContainsFunc(there, func(t task.CleanupFile) bool { return t.Hash == f.Hash })
	}
	if sent {
		out.WriteString("The next tasker sync sends what is missing on " + remote + " again\n")
	}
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
		{s.TooLate, "closed or attached too recently"},
		{s.Unknown, "when their tasks were closed is not known"},
		{s.Unparsed, "also in a record this tasker cannot read"},
		{s.Nameless, "on no task, and their type is not known"},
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
	return fmt.Sprintf("Cleaned up %s, %s\n", FileCount(len(files)), picture.SizeMB(total))
}

// CleanupFinished says that a cleanup with nothing new to do deleted the n
// files that an earlier one had left here.
func CleanupFinished(n int) string {
	return fmt.Sprintf("Nothing new to clean up. Finished an earlier cleanup of %s.\n", FileCount(n))
}

func filesStay(n int) string {
	if n == 1 {
		return "1 file stays"
	}
	return FileCount(n) + " stay"
}
