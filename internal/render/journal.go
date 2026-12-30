package render

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/task"
)

// journalTitleWidth is where a journal cuts a title, so that what changed
// stays in sight.
const journalTitleWidth = 52

// journalIndent sets the lines of an entry under its headline's text.
const journalIndent = "           "

// genericSubject is the commit subject of a write no command named: of one
// task, or of many at once.
var genericSubject = regexp.MustCompile(`^tasker: (bugs [0-9a-f]+|[0-9]+ bugs)$`)

// Journal is entries, newest first, under a heading for each day: a headline
// per entry and a line for each task it changed. b names the parents and
// categories the changes mention. A line names its task when the headline
// does not say which it is, or always with refs.
func Journal(b *task.Board, entries []task.JournalEntry, refs bool, o Options) string {
	if len(entries) == 0 {
		return "No journal entries.\n"
	}
	s := NewStyles(o.Color)
	authors := map[string]bool{}
	for _, e := range entries {
		authors[e.Author] = true
	}

	var out strings.Builder
	day := ""
	for _, e := range entries {
		at := e.At.Local()
		if d := at.Format(time.DateOnly); d != day {
			if day != "" {
				out.WriteString("\n")
			}
			day = d
			out.WriteString(s.Section(d) + "\n")
		}
		headline := journalHeadline(e)
		out.WriteString("  " + s.Count(at.Format("15:04")) + "  " + headline)
		if len(authors) > 1 {
			out.WriteString("  " + s.Count("("+StripControl(e.Author)+")"))
		}
		out.WriteString("\n")

		lines, reordered := journalLines(b, e.Changes, headline)
		for _, l := range lines {
			out.WriteString(journalIndent)
			c := l.change
			switch {
			case c.After.Category:
				out.WriteString("category ")
			case refs || len(lines) > 1 || !strings.Contains(headline, journalID(c.ID)):
				t := journalTask(c)
				out.WriteString(styleRef(t, HeaderRef(t), 0, s) + "  ")
			}
			out.WriteString(journalTitle(c.After.Title) + s.Count(" · ") + strings.Join(l.what, s.Count(" · ")) + "\n")
		}
		if reordered > 0 {
			out.WriteString(journalIndent + s.Count("("+taskCount(reordered)+" reordered)") + "\n")
		}
	}
	return out.String()
}

// journalLine is a change with the words for it.
type journalLine struct {
	change task.TaskChange
	what   []string
}

// journalLines is the changes of cs worth a line, and how many more tasks only
// moved in the order: a command that has to spread the order keys anew writes
// many it does not name.
func journalLines(b *task.Board, cs []task.TaskChange, headline string) (lines []journalLine, reordered int) {
	for _, c := range journalOrder(cs, headline) {
		what := journalWhat(b, c)
		if len(what) == 0 && c.Before.Ord != c.After.Ord {
			if !c.After.Category && !strings.Contains(headline, journalID(c.ID)) {
				reordered++
				continue
			}
			what = []string{"reordered"}
		}
		if len(what) > 0 {
			lines = append(lines, journalLine{c, what})
		}
	}
	if len(lines) == 0 && reordered == 0 {
		// Nothing else to say of the entry, as when it only freed an alias.
		for _, c := range cs {
			if from, to := c.Before.Alias, c.After.Alias; from != to {
				lines = append(lines, journalLine{c, []string{"alias " + orNone(from) + " → " + orNone(to)}})
			}
		}
	}
	return lines, reordered
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return StripControl(s)
}

// journalHeadline is what the entry's command was: its commit's subject, or
// for a write no command named, words made from what changed.
func journalHeadline(e task.JournalEntry) string {
	subject := StripControl(e.Subject)
	if (subject == "" || genericSubject.MatchString(subject)) && len(e.Changes) > 0 {
		verb := "new"
		for _, c := range e.Changes {
			if !c.Created {
				verb = "change"
			}
		}
		parts := []string{verb}
		for i, c := range e.Changes {
			if i == summaryNamedMax {
				parts = append(parts, "(+"+strconv.Itoa(len(e.Changes)-i)+" more)")
				break
			}
			if c.After.Category {
				parts = append(parts, "category "+journalTitle(c.After.Title))
				continue
			}
			parts = append(parts, HeaderRef(journalTask(c)))
		}
		return strings.Join(parts, " ")
	}
	// An import of git-bug tickets says its count itself, after "tasker upgrade:".
	if rest, ok := strings.CutPrefix(subject, "tasker: "); ok {
		if e.Imported > 0 {
			rest += " (" + taskCount(e.Imported) + ")"
		}
		return rest
	}
	return strings.TrimPrefix(subject, "tasker ")
}

// journalOrder is cs with those the headline names first, in its order.
func journalOrder(cs []task.TaskChange, headline string) []task.TaskChange {
	cs = slices.Clone(cs)
	place := func(c task.TaskChange) int {
		if i := strings.Index(headline, journalID(c.ID)); i >= 0 {
			return i
		}
		return len(headline)
	}
	sort.SliceStable(cs, func(i, j int) bool { return place(cs[i]) < place(cs[j]) })
	return cs
}

// journalWhat lists what c changed. An alias or a place in the order is not
// among it: a new task that takes over an alias changes the old holder too.
func journalWhat(b *task.Board, c task.TaskChange) []string {
	var what []string
	from, to := c.Before, c.After
	// value is a field's change, its new value alone on a created task.
	value := func(name, from, to string) {
		if from == to {
			return
		}
		if c.Created {
			what = append(what, name+to)
			return
		}
		what = append(what, name+orNone(from)+" → "+orNone(to))
	}

	if c.Created {
		what = append(what, "created")
	} else if from.Title != to.Title {
		what = append(what, "was "+strconv.Quote(journalTitle(from.Title)))
	}
	switch {
	case !to.Category:
		value("", from.Status.String(), to.Status.String())
	case !from.Status.Closed() && to.Status.Closed():
		what = append(what, "deleted")
	case !c.Created && from.Status.Closed() && !to.Status.Closed():
		what = append(what, "restored")
	}
	value("parent ", journalParent(b, from.ParentID), journalParent(b, to.ParentID))
	value("category ", journalCategory(b, from.Cat), journalCategory(b, to.Cat))
	for _, l := range c.LabelsAdded {
		what = append(what, "+"+StripControl(l))
	}
	for _, l := range c.LabelsRemoved {
		what = append(what, "-"+StripControl(l))
	}
	what = append(what, journalFiles(c)...)
	if !c.Created && from.Description != to.Description {
		what = append(what, "description edited")
	}
	switch {
	case c.Comments == 1:
		what = append(what, "comment added")
	case c.Comments > 1:
		what = append(what, fmt.Sprintf("%d comments added", c.Comments))
	}
	return what
}

// journalFiles lists what c did to each file, by number. A file keeps its
// number when it is replaced or renamed, so that one is on both sides.
func journalFiles(c task.TaskChange) []string {
	byNumber := func(labels []string) map[int]task.File {
		files := map[int]task.File{}
		for _, l := range labels {
			if im, ok := task.ParseFile(l); ok {
				files[im.Number] = im
			}
		}
		return files
	}
	added, removed := byNumber(c.FilesAdded), byNumber(c.FilesRemoved)
	did := map[int][]string{}
	for n := range removed {
		did[n] = []string{"removed"}
	}
	for n, im := range added {
		old, had := removed[n]
		switch {
		case !had:
			did[n] = []string{"added"}
		case old.Hash == im.Hash && old.Name != im.Name:
			did[n] = []string{"renamed"}
		default:
			did[n] = []string{"replaced"}
		}
	}
	for _, n := range c.FilesCleaned {
		did[n] = append(did[n], "cleaned up")
	}
	var what []string
	for _, n := range slices.Sorted(maps.Keys(did)) {
		for _, d := range did[n] {
			what = append(what, fmt.Sprintf("file %d %s", n, d))
		}
	}
	return what
}

// journalTask is c's task as HeaderRef wants it, with the alias it had then.
func journalTask(c task.TaskChange) *task.Task {
	return &task.Task{ID: c.ID, Alias: c.After.Alias}
}

func journalID(id string) string { return shortID(&task.Task{ID: id}) }

func journalTitle(title string) string {
	return ansi.Truncate(strings.Join(strings.Fields(StripControlMultiline(title)), " "), journalTitleWidth, "…")
}

// journalParent names a parent as it is known now, by its id when it is gone.
func journalParent(b *task.Board, id string) string {
	if t := b.Tasks[id]; t != nil {
		return HeaderRef(t)
	}
	return StripControl(journalID(id))
}

// journalCategory is journalParent for a t:cat: value; a deleted category
// shows its short id, a legacy slug itself.
func journalCategory(b *task.Board, cat string) string {
	if c := b.CategoryByID[cat]; c != nil {
		return StripControl(c.Name)
	}
	if task.IsIDShaped(cat) {
		return journalID(cat)
	}
	return StripControl(cat)
}
