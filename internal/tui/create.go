package tui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/editor"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// create opens an empty edit row where the new task will land: a sibling of
// the cursor's task (c) or its child (C). A sibling of a root story is a
// story in the same category; on a header it is a story in that header's
// category, and on an empty tree an uncategorised one. A child needs a task
// to hang from. A folded category is unfolded so that the row has a place.
//
// Nothing is made on or under a stub, nor filed under one: such a create is
// refused before the row opens, with the message the source would give, and
// on the needs-a-newer-tasker header with the one every category action
// gives.
func (m *Model) create(child bool) {
	row, refuse := m.createSpot(child)
	if refuse != nil {
		refuse()
		return
	}
	if row.parentID == "" && m.folded[row.cat] {
		m.fold(row.cat, false)
	}
	m.mode = modeEdit
	m.edit = &inlineEdit{create: &row, line: newLineEdit("")}
	m.scroll()
}

// createSpot is where c (or C, with child) would put the new task. When the
// key does nothing there, refuse is not nil: it says why (or nothing, for C
// off a task). The c hint asks the same question, so it never offers a create
// that refuses.
func (m *Model) createSpot(child bool) (row newRow, refuse func()) {
	l := m.cursorLine()
	b := m.src.Board()
	t := b.Tasks[l.TaskID]
	if stubAmong(t) != nil {
		return newRow{}, func() { m.refuseStubs(t) }
	}
	switch {
	case child && t == nil:
		return newRow{}, func() {}
	case child:
		row.parentID = t.ID
	case t != nil && t.ParentID != "":
		row.parentID = t.ParentID
	case t != nil:
		row.cat = t.CatToWrite()
	case l.Cat == task.UnreadableGroup:
		return newRow{}, func() { m.setStatus(groupNotACategory, true) }
	default:
		row.cat = l.Cat // a header's category; "" on an empty tree
	}
	if p, c := b.Tasks[row.parentID], b.Tasks[row.cat]; stubAmong(p, c) != nil {
		return newRow{}, func() { m.refuseStubs(p, c) }
	}
	return row, nil
}

// createInEditor opens the editor on title, for a new task under parentID
// (or a story in cat), and creates it from what is saved. parentID and cat
// were fixed when c or C was pressed, because the cursor may move while the
// editor runs. The file is editor.TaskText: "# title", then the description.
// files go on the new task; the bar says when they did not, as the row that
// held them has closed by then. It is nil when the editor could not start.
func (m *Model) createInEditor(parentID, cat, title string, files []attachment.Prepared) tea.Cmd {
	lost := func() {
		if len(files) > 0 {
			m.appendMsg(notAttached(files))
		}
	}
	return m.editExternally(editor.TaskText(title, ""), func(text string) {
		title, _, description := editor.ParseTaskText(text)
		if title == "" {
			m.setStatus(createEmpty, false)
			lost()
			return
		}
		r := m.writeCreate(parentID, cat, title, description, files)
		m.showCreate(r)
		if r.created == nil {
			lost()
		}
	}, lost)
}

// createAfter is the line the create row is drawn after: the last line of
// the parent's visible subtree for a subtask; for a story, the last line of
// its category's group, or the header itself when the group shows no story;
// in a tree without headers, the last line. It is -1 when the row has no
// place: the parent or the header left the view (an uncategorised story's
// group is gone when other groups have headers), or the tree is empty, where
// the row is drawn first.
func (m *Model) createAfter() int {
	c := m.edit.create
	if c.parentID != "" {
		i := m.lineOf(c.parentID)
		if i < 0 {
			return -1
		}
		for i+1 < len(m.lines) && m.descends(m.lines[i+1].TaskID, c.parentID) {
			i++
		}
		return i
	}
	h := m.find(lineKey{"", c.cat})
	if h < 0 {
		if c.cat != "" || m.hasHeaders() {
			// A missing uncategorised group among headers is gone too: the
			// row after another group would read as a story in it.
			return -1
		}
		return len(m.lines) - 1 // a tree without headers is one group
	}
	i := h
	for i+1 < len(m.lines) && !m.isHeader(m.lines[i+1]) {
		i++
	}
	return i
}

// descends reports whether task id is below ancestor in the tree.
func (m *Model) descends(id, ancestor string) bool {
	b := m.src.Board()
	for t := b.Tasks[id]; t != nil && t.ParentID != ""; t = b.Tasks[t.ParentID] {
		if t.ParentID == ancestor {
			return true
		}
	}
	return false
}

// createIndent is the create row's indent: its parent's plus one level for a
// subtask, the stories' for a story.
func (m *Model) createIndent() int {
	c := m.edit.create
	if c.parentID != "" {
		if i := m.lineOf(c.parentID); i >= 0 {
			text := m.plain[i].Text
			return len(text) - len(strings.TrimLeft(text, " ")) + 2
		}
		return 0
	}
	if m.hasHeaders() {
		return 2 // headers shift the stories one level right
	}
	return 0
}

// hasHeaders reports whether the tree draws category headers.
func (m *Model) hasHeaders() bool {
	for _, l := range m.lines {
		if m.isHeader(l) {
			return true
		}
	}
	return false
}

// createMark stands where the new task's alias will be.
const createMark = "**: "

// createLine is the create row as drawn: the indent and createMark, then the
// edit box over the rest of the w cells, in reverse video like the cursor
// row. On a narrow row the box keeps at least half of it: the indent is cut
// first, then the mark.
func (m *Model) createLine(gutter string, w int) string {
	rw := max(w-ansi.StringWidth(gutter), 0)
	room := rw - (rw+1)/2
	mark := createMark[:min(len(createMark), room)]
	head := strings.Repeat(" ", min(m.createIndent(), room-len(mark))) + mark
	box := m.edit.line.view(rw - len(head))
	box = strings.NewReplacer(reverseOn, reverseOff, reverseOff, reverseOn).Replace(box)
	row := ansi.Truncate(gutter+head, w, "") + box
	return reverseOn + pad(row, w) + reverseOff
}

// createResult is what a create write returned: the task made, the closed
// task its alias came from, the ancestors pulled back, and the error.
type createResult struct {
	created, reclaimed *task.Task
	pulled             []*task.Task
	err                error

	// files is what the task was to get and attached those it got. With
	// attachErr the task was made and only that failed; with err and no
	// attached they were not tried.
	files     []attachment.Prepared
	attached  []task.File
	attachErr error
}

// writeCreate is one create command, files included. created is set when the
// task was made, even when err says the board could not be read back after.
func (m *Model) writeCreate(parentRef, cat, title, description string, files []attachment.Prepared) createResult {
	r := createResult{files: files}
	err := m.command(func() (render.Summary, error) {
		var target string
		if p := m.src.Board().Tasks[parentRef]; p != nil {
			target = "under " + render.HeaderRef(p)
		}
		var err error
		r.created, r.reclaimed, r.pulled, err = m.src.Create(title, parentRef, description, cat)
		summary := render.Summary{Verb: "new", Words: []string{strconv.Quote(title)}}
		if r.created != nil {
			summary.Named, summary.Words, summary.Target = []*task.Task{r.created}, []string{strconv.Quote(r.created.Title)}, target
		}
		if len(r.pulled) > 0 {
			summary.Also = []render.SummaryGroup{{Label: "pulled back", Tasks: r.pulled}}
		}
		if err == nil && r.created != nil && len(files) > 0 {
			r.attached, r.attachErr = m.src.AttachFiles(r.created.ID, files)
			err = r.attachErr
		}
		return summary, err
	})
	if r.attachErr == nil {
		r.err = err
	}
	return r
}

// filesText says what became of the files of a create that failed in part,
// "" when it had none.
func (r *createResult) filesText() string {
	switch {
	case len(r.files) == 0:
		return ""
	case len(r.attached) == 0:
		return notAttached(r.files)
	}
	return attachedText(r.attached, render.HeaderRef(r.created))
}

func notAttached(files []attachment.Prepared) string {
	return fmt.Sprintf("%d %s not attached", len(files), noun(len(files), allImages(files, attachment.Prepared.IsImage)))
}

// showCreate puts the cursor on the task a create made. The board has
// reloaded by then; a folded category is unfolded first so that the new task
// has a line to stand on. A reclaimed alias is a notice, not an error.
func (m *Model) showCreate(r createResult) {
	created, reclaimed, pulled, err := r.created, r.reclaimed, r.pulled, r.err
	if created != nil && m.filter.on() {
		m.keepInFilter(created.ID)
	}
	if err != nil {
		m.rebuild()
		m.setError(err)
		if created != nil {
			m.reportLanded(err, []*task.Task{created})
			if text := r.filesText(); text != "" {
				m.appendMsg(text)
			}
		}
		m.appendRefs("pulled back", pulled)
		if created != nil && reclaimed != nil {
			// The alias was taken though the board could not be read back.
			m.setNotice(reclaimedNotice(created, reclaimed))
		}
		return
	}
	if created != nil {
		delete(m.folded, m.rootCat(created.ID))
	}
	m.rebuild()
	if created != nil {
		if i := m.lineOf(created.ID); i >= 0 {
			m.moveTo(i)
		}
	}
	if r.attachErr != nil {
		m.setError(r.attachErr)
		m.appendMsg(r.filesText())
	}
	if created != nil && reclaimed != nil {
		m.setNotice(reclaimedNotice(created, reclaimed))
	}
}

// reclaimedNotice says which closed task the new task's alias came from.
func reclaimedNotice(created, reclaimed *task.Task) string {
	return "alias " + created.Alias + " reclaimed from closed " + render.Ref(reclaimed)
}

// rootCat is the group key of the root story that id belongs to: a stub
// root, like a story filed under one, is drawn in the unreadable group.
func (m *Model) rootCat(id string) string {
	b := m.src.Board()
	t := b.Tasks[id]
	for t != nil && t.ParentID != "" {
		t = b.Tasks[t.ParentID]
	}
	if t == nil {
		return ""
	}
	if t.Unreadable != nil {
		return task.UnreadableGroup
	}
	return t.CatID
}

// lineOf is the index of the line for task id, or -1.
func (m *Model) lineOf(id string) int {
	for i, l := range m.lines {
		if l.TaskID == id {
			return i
		}
	}
	return -1
}

// writeEdit is one edit command: a title, a description, or both.
func (m *Model) writeEdit(id string, title, description *string) error {
	return m.command(func() (render.Summary, error) {
		summary := render.Summary{Verb: "edit", Named: m.tasksByID([]string{id})}
		_, err := m.src.Edit(id, title, description)
		return summary, err
	})
}
