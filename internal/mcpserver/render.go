package mcpserver

import (
	"fmt"
	"strings"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// maxTitle is the longest title a compact line shows; longer ones are cut.
const maxTitle = 60

// commentTimeLayout is how a comment's date is printed, in local time, as
// tasker view prints it.
const commentTimeLayout = "2006-01-02 15:04"

// taskRef names a task as alias/id, the form that outlives an alias reuse.
func taskRef(t *task.Task) string { return render.HeaderRef(t) }

// sign is the one-character status marker of a compact line.
func sign(s task.Status) string {
	switch s {
	case task.StatusInProgress:
		return "~"
	case task.StatusInReview:
		return "?"
	case task.StatusDone:
		return "x"
	case task.StatusCancelled:
		return "-"
	}
	return "."
}

// compactTitle is title stripped of control characters and cut to maxTitle
// characters on a word boundary, with "..." in place of the rest.
func compactTitle(title string) string {
	r := []rune(render.StripControl(title))
	if len(r) <= maxTitle {
		return string(r)
	}
	cut := maxTitle - 3
	for i := cut; i > 0; i-- {
		if r[i] == ' ' {
			cut = i
			break
		}
	}
	return strings.TrimRight(string(r[:cut]), " ") + "..."
}

// Line is the compact line of t: "<sign> <alias>/<id>  <title>", with " (...)"
// after a title when the task has a description that view_tasks would show:
// one of only control characters shows nothing, so it gets no marker.
func Line(t *task.Task) string {
	if t.Unreadable != nil {
		return "! " + taskRef(t) + "  (" + t.Unreadable.Text() + ")"
	}
	line := sign(t.Status) + " " + taskRef(t) + "  " + compactTitle(t.Title)
	if strings.TrimSpace(render.StripControlMultiline(t.Description)) != "" {
		line += " (...)"
	}
	return line
}

// group is the root stories of one category, in board order.
type group struct {
	name  string
	roots []*task.Task
}

// groups buckets the roots that keep admits by category: the categories in
// board order, then the uncategorised ones as "(no category)". Empty groups
// are left out.
func groups(b *task.Board, keep func(*task.Task) bool) []group {
	byCat := map[string][]*task.Task{}
	for _, t := range b.Roots {
		if t.Unreadable == nil && keep(t) {
			id := t.CatID
			if _, ok := b.CategoryByID[id]; !ok {
				id = ""
			}
			byCat[id] = append(byCat[id], t)
		}
	}
	var out []group
	for _, c := range b.Categories {
		if roots := byCat[c.ID]; len(roots) > 0 {
			out = append(out, group{render.StripControl(c.Name), roots})
		}
	}
	if roots := byCat[""]; len(roots) > 0 {
		out = append(out, group{"(no category)", roots})
	}
	return out
}

// joinGroups is the groups as "## name" headings over their lines, apart by
// a blank line.
func joinGroups(gs []group, lines func(*task.Task) []string) string {
	blocks := make([]string, len(gs))
	for i, g := range gs {
		ls := []string{"## " + g.name}
		for _, t := range g.roots {
			ls = append(ls, lines(t)...)
		}
		blocks[i] = strings.Join(ls, "\n")
	}
	return strings.Join(blocks, "\n\n")
}

// listText is the root stories, the open ones only unless all, under their
// category headings, or "No tasks", then the unreadable warnings.
func listText(b *task.Board, all bool) string {
	gs := groups(b, func(t *task.Task) bool { return all || !t.Status.Closed() })
	if len(gs) == 0 {
		return withWarnings(b, "No tasks")
	}
	return withWarnings(b, joinGroups(gs, func(t *task.Task) []string { return []string{Line(t)} }))
}

// withWarnings is text followed by the warnings the CLI prints for the tasks
// the board could not read, one "warning: " line each, so an agent knows
// they exist though no list shows them.
func withWarnings(b *task.Board, text string) string {
	ws := render.UnreadableWarnings(b)
	if len(ws) == 0 {
		return text
	}
	return text + "\n\nwarning: " + strings.Join(ws, "\nwarning: ")
}

// treeText is the tasks match accepts, each with its ancestors, as a tree
// under the category headings, or empty, then the unreadable warnings.
func treeText(b *task.Board, match func(*task.Task) bool, empty string) string {
	set := render.MatchSet(b, match)
	gs := groups(b, func(t *task.Task) bool { return set[t.ID] })
	if len(gs) == 0 {
		return withWarnings(b, empty)
	}
	var tree func(t *task.Task, depth int) []string
	tree = func(t *task.Task, depth int) []string {
		out := []string{strings.Repeat("  ", depth) + Line(t)}
		for _, c := range b.Children[t.ID] {
			if set[c.ID] {
				out = append(out, tree(c, depth+1)...)
			}
		}
		return out
	}
	return withWarnings(b, joinGroups(gs, func(t *task.Task) []string { return tree(t, 0) }))
}

// resolve is b.Resolve with the wording every front end uses.
func resolve(b *task.Board, ref string) (*task.Task, error) {
	t, err := b.Resolve(ref)
	if err != nil {
		return nil, task.RefError(ref, err)
	}
	return t, nil
}

// unreadableBlock is the block of a task that cannot be read:
// "# <id>: <what>", with git-bug's reason for a damaged one.
func unreadableBlock(t *task.Task) string {
	line := "# " + t.ID + ": " + t.Unreadable.Text()
	if r := oneLine(render.StripControl(t.Unreadable.Reason)); r != "" && !t.Unreadable.Newer {
		line += ": " + r
	}
	return line
}

// oneLine is s on one line: its whitespace runs, newlines included, become
// single spaces.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// viewBlock is one task in full; state tells where its files stand, nil for
// all here.
func viewBlock(b *task.Board, t *task.Task, state func(task.File) task.FileState) string {
	var out strings.Builder
	fmt.Fprintf(&out, "# %s: %s\nstatus: %s\n", taskRef(t), render.StripControl(t.Title), t.Status)
	if p, ok := b.Tasks[t.ParentID]; ok {
		fmt.Fprintf(&out, "parent: %s\n", taskRef(p))
	} else if c, ok := b.CategoryByID[t.CatID]; ok {
		fmt.Fprintf(&out, "category: %s\n", render.StripControl(c.Name))
	}
	if len(t.Labels) > 0 {
		labels := make([]string, len(t.Labels))
		for i, l := range t.Labels {
			labels[i] = render.StripControl(l)
		}
		fmt.Fprintf(&out, "labels: %s\n", strings.Join(labels, ", "))
	}
	if desc := strings.TrimRight(render.StripControlMultiline(t.Description), " \t\n"); desc != "" {
		fmt.Fprintf(&out, "\n%s\n", desc)
	}
	if len(t.Files) > 0 {
		out.WriteString("\n## Files\n")
		for _, line := range render.FileLines(t, state, render.NewStyles(false)) {
			out.WriteString(line + "\n")
		}
	}
	if kids := b.Children[t.ID]; len(kids) > 0 {
		out.WriteString("\n## Subtasks\n")
		for _, c := range kids {
			out.WriteString(Line(c) + "\n")
		}
	}
	if len(t.Comments) > 0 {
		out.WriteString("\n## Comments\n")
		for i, c := range t.Comments {
			if i > 0 {
				out.WriteString("\n")
			}
			body := strings.TrimRight(render.StripControlMultiline(c.Body), " \t\n")
			fmt.Fprintf(&out, "%s, %s:\n%s\n", render.StripControl(c.Author),
				c.At.Local().Format(commentTimeLayout), body)
		}
	}
	return strings.TrimRight(out.String(), "\n")
}

// viewText is a block per ref, apart by a rule. A ref that names no task is a
// one-line block with the reason, and so is a task that cannot be read: its
// id and why, in the words tasker view uses.
func viewText(b *task.Board, refs []string, state func(task.File) task.FileState) string {
	blocks := make([]string, len(refs))
	for i, ref := range refs {
		t, err := b.Lookup(ref)
		if err != nil {
			blocks[i] = "# " + render.StripControl(ref) + ": " + render.StripControl(oneLine(task.RefError(ref, err).Error()))
			continue
		}
		if t.Unreadable != nil {
			blocks[i] = unreadableBlock(t)
			continue
		}
		blocks[i] = viewBlock(b, t, state)
	}
	return strings.Join(blocks, "\n\n---\n\n")
}
