package render

import (
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/greendwin/tasker/internal/task"
)

// annotationColumn is the rune offset at which the annotation column
// starts: column 58, counted from one, as the Global Constraints pin it.
const annotationColumn = 57

// markedWidth is the longest row that still moves its group's "<<<" column:
// one long title must not push every marker off the screen.
const markedWidth = 100

// highlightMark is the marker of a row a command changed.
const highlightMark = "<<<"

// uncategorizedHeader is the literal header the roots without a t:cat:
// label are grouped under.
const uncategorizedHeader = "(uncategorized)"

// Options configures a rendering.
type Options struct {
	// Color turns the palette on. With it false the output contains no
	// escape sequence at all.
	Color bool
	// Highlight is keyed by entity id and marks the rows that get "<<<",
	// lined up within each category group. A nil map highlights nothing.
	Highlight map[string]bool
	// FileState tells where a file of a task in full stands; nil says that
	// all are here.
	FileState func(task.File) task.FileState
	// Width is the cells of a line that a task in full has for a file, whose
	// name is cut to fit; 0 is no limit.
	Width int
}

// List renders the whole tree with closed tasks hidden.
func List(b *task.Board, o Options) string {
	return listing{b: b, vis: visible(b, Visibility{}), keep: Open}.tree(false, o)
}

// ListAll renders the whole tree with closed tasks included, which is also
// what makes pending markers visible.
func ListAll(b *task.Board, o Options) string {
	return listing{b: b, vis: visible(b, Visibility{All: true}), keep: Every, showPending: true, empties: true}.tree(false, o)
}

// Context renders the surroundings of the tasks a command just changed: each
// of them, the chain of ancestors that holds it, and those ancestors' open
// children — the union over every affected task, drawn once as one tree.
//
// It is the same tree List draws, down to the category headers, restricted to
// that set. Closed tasks stay hidden, except that an affected task is always
// shown: a verb that just closed one has to be able to show what it did.
//
// Marking is separate, in Options.Highlight, so a caller can show a task it did
// not change — a verb that found its task already in the asked-for status still
// has to draw it, and must not mark it.
func Context(b *task.Board, affected []*task.Task, o Options) string {
	return listing{b: b, vis: contextOf(b, affected), keep: Open}.tree(true, o)
}

// Line is one line of the tree: a category header or a task row.
type Line struct {
	// TaskID is the row's task, or "" for a category header.
	TaskID string
	// Cat is the category of the group the line belongs to, "" for the
	// uncategorised group. A subtask carries its group's category, not its
	// own (empty) t:cat:.
	Cat string
	// Text is the line styled per Options.Color, without a newline.
	Text string
	// TitleAt is the display column in Text where a task row's title
	// starts, or a header's name after its disclosure glyph: an overlay
	// (an edit box, a placeholder) cuts the row there.
	TitleAt int
	// Preview is the width of the status box drawn for Visibility.As, 0 for
	// none. The box ends one column before TitleAt.
	Preview int
	// Dim marks a row drawn only to place a match beneath it (see
	// Visibility.Match), also when Visibility.As has it drawn undimmed.
	Dim bool
}

// Visibility is what a Lines tree shows beyond the open tasks.
type Visibility struct {
	// All shows every task, with pending markers: list --all.
	All bool
	// TUI draws the TUI's tree: every header carries a disclosure glyph
	// and the TUI's header style.
	TUI bool
	// Folded names the categories whose rows are left out. Only a TUI
	// tree has any.
	Folded map[string]bool
	// Shown names the stories (root ids) whose closed tasks are drawn and
	// counted as if open.
	Shown map[string]bool
	// Kept names tasks drawn whatever their status, with their ancestors;
	// they change no count.
	Kept map[string]bool
	// As previews another status of tasks, by id: a task that does not have
	// it yet gets its status box, dimmed even with colour off, and its row is
	// not dimmed for Match. The rest of the row, which rows are drawn and every
	// count stay those of the real status.
	As map[string]task.Status
	// Match, when set, narrows the tree to the tasks it accepts among those
	// the other fields show. Their ancestors are drawn dimmed, categories
	// without a match are left out, and Folded is ignored.
	Match func(*task.Task) bool
}

// StoryOf is the id of the root of id's tree, "" for an id not on the board.
func StoryOf(b *task.Board, id string) string {
	t, ok := b.Tasks[id]
	if !ok {
		return ""
	}
	for t.ParentID != "" {
		p, ok := b.Tasks[t.ParentID]
		if !ok {
			break
		}
		t = p
	}
	return t.ID
}

// Lines is the tree List or ListAll draws, as one Line per output line and
// without the blank lines between category groups: the TUI's cursor walks
// these lines, and a blank one would be a row it could land on. Unlike the
// CLI's list, Lines also draws a header for a category without stories. v.Folded
// names the categories whose rows are left out; without v.TUI the headers
// carry no disclosure glyph, and with it every header starts with "▾ " or,
// when folded, "▸ ". The zero Visibility is List's tree, All is
// ListAll's.
func Lines(b *task.Board, v Visibility, o Options) []Line {
	vis, folded := visible(b, v), v.Folded
	if v.Match != nil {
		vis = MatchSet(b, v.matchIn(vis))
		folded = nil
	}
	l := listing{b: b, vis: vis, keep: v.filter(b), showPending: v.All, empties: v.Match == nil, tui: v.TUI, folded: folded, match: v.Match, as: v.As}
	return l.lines(o)
}

// Matches is the tasks Lines draws undimmed under v, whose Match is set, in no
// particular order.
func Matches(b *task.Board, v Visibility) []*task.Task {
	var out []*task.Task
	match := v.matchIn(visible(b, v))
	for _, t := range b.Tasks {
		if match(t) {
			out = append(out, t)
		}
	}
	return out
}

// matchIn is Match among the tasks of shown.
func (v Visibility) matchIn(shown map[string]bool) func(*task.Task) bool {
	return func(t *task.Task) bool { return shown[t.ID] && v.Match(t) }
}

// filter is what a row under v counts beneath it: everything with All,
// otherwise the open tasks and every task of a shown story.
func (v Visibility) filter(b *task.Board) Filter {
	if v.All {
		return Every
	}
	if len(v.Shown) == 0 {
		return Open
	}
	return func(t *task.Task) bool { return Open(t) || v.Shown[StoryOf(b, t.ID)] }
}

// Filter is the tasks a listing lets through: what expanding a row would
// show beneath it, and so what its "(+N subtasks)" counts.
type Filter func(*task.Task) bool

// Open lets through the tasks that are not closed: the default list.
func Open(t *task.Task) bool { return !t.Status.Closed() }

// Every lets through every task: list --all, and a view's subtask rows.
func Every(*task.Task) bool { return true }

// FilterFor is the filter a listing draws under: Every with --all, Open
// without it.
func FilterFor(all bool) Filter {
	if all {
		return Every
	}
	return Open
}

// listing is one tree to draw: the tasks of vis, grouped by category.
type listing struct {
	b   *task.Board
	vis map[string]bool
	// keep is the listing's filter, which the subtask counts are taken under.
	keep Filter
	// showPending mirrors --all's second effect: it opens the "[ ]" marker
	// that a pending row otherwise leaves blank.
	showPending bool
	// empties shows the categories that have no story, as bare headers.
	empties bool
	// tui draws the TUI's headers, and folded names those without their rows.
	tui    bool
	folded map[string]bool
	// match, when set, dims the rows it does not accept.
	match func(*task.Task) bool
	// as is Visibility.As.
	as map[string]task.Status
	// color is Options.Color.
	color bool

	starts map[string]int
}

// tree renders l as one indented tree. lead opens it with a blank line, which
// a context tree needs to stand apart from the headline above it and a bare
// list does not. Category groups are separated by one blank line.
func (l listing) tree(lead bool, o Options) string {
	var out strings.Builder
	if lead {
		out.WriteString("\n")
	}
	for i, line := range l.lines(o) {
		if i > 0 && line.TaskID == "" {
			out.WriteString("\n")
		}
		out.WriteString(line.Text)
		out.WriteString("\n")
	}
	return out.String()
}

// lines is tree's content, one Line per output line.
func (l listing) lines(o Options) []Line {
	st := NewStyles(o.Color)

	groups := groupRoots(l.b, l.vis, l.empties)
	// Category headers shift the whole tree one level right, so a story
	// sits at column 2 beneath its header.
	headers := false
	for _, g := range groups {
		if g.cat != "" {
			headers = true
			break
		}
	}

	l.starts, l.color = uniqueStarts(l.b, o), o.Color
	var out []Line
	for _, g := range groups {
		level, folded := 0, l.folded[g.cat]
		if headers {
			glyph := ""
			if l.tui {
				glyph = "▾ "
				if folded {
					glyph = "▸ "
				}
			}
			out = append(out, Line{Cat: g.cat, Text: header(g, glyph, l.tui, folded, st), TitleAt: utf8.RuneCountInString(glyph)})
			level = 1
		}
		if folded {
			continue
		}
		draw := func(out []Line, st Styles) []Line {
			for _, root := range g.roots {
				out = l.appendTree(out, root, g.cat, level, st)
			}
			return out
		}
		first := len(out)
		out = draw(out, st)
		if len(o.Highlight) > 0 {
			markRows(out[first:], draw(nil, NewStyles(false)), o.Highlight, st)
		}
	}
	return out
}

// markRows appends the highlight marker to the rows of one group whose tasks
// are in marked, all in one column: past the longest marked row, but never
// before the annotation column. A row over markedWidth moves no other marker,
// and its own follows its text. unstyled is the same rows without colour,
// which their widths are counted on.
func markRows(rows, unstyled []Line, marked map[string]bool, st Styles) {
	column := annotationColumn
	for _, l := range unstyled {
		if n := utf8.RuneCountInString(l.Text); marked[l.TaskID] && n <= markedWidth {
			column = max(column, n+1)
		}
	}
	for i, l := range unstyled {
		if marked[l.TaskID] {
			gap := max(column-utf8.RuneCountInString(l.Text), 1)
			rows[i].Text += strings.Repeat(" ", gap) + st.Mark(highlightMark)
		}
	}
}

// appendTree appends t and its visible descendants in board order.
func (l listing) appendTree(out []Line, t *task.Task, cat string, level int, st Styles) []Line {
	if !l.vis[t.ID] {
		return out
	}
	dim := l.match != nil && !l.match(t)
	as, asked := l.as[t.ID]
	asked = asked && as != t.Status && t.Unreadable == nil
	faded := dim && !asked // the gray box would not show in a gray row
	text, at, preview := "", 2*level, 0
	rst := st
	if faded {
		rst = NewStyles(false) // one dim style over the whole row
	}
	if t.Unreadable != nil {
		text = stubRow(t, level, l.annotations(t, rst), rst)
	} else {
		box := statusBox(t.Status, l.showPending, rst)
		if asked {
			box = previewBox(as)
			preview = max(utf8.RuneCountInString(box.plain)-1, 0)
		}
		text, at = rowWith(t, box, Ref(t), true, level, l.starts[t.ID], l.annotations(t, rst), rst)
	}
	if faded {
		text = st.Count(text)
	}
	out = append(out, Line{TaskID: t.ID, Cat: cat, Text: text, TitleAt: at, Preview: preview, Dim: dim})
	for _, c := range subtasks(l.b, t) {
		out = l.appendTree(out, c, cat, level+1, st)
	}
	return out
}

// contextOf is the set of tasks a context tree draws: every affected task,
// every ancestor of one, and the open children of those ancestors. Including
// the whole ancestor chain is what keeps the set renderable — a row can only
// be drawn under the parent it nests beneath.
func contextOf(b *task.Board, affected []*task.Task) map[string]bool {
	vis := make(map[string]bool, len(affected))
	for _, t := range affected {
		withAncestors(b, vis, t)
		for _, a := range b.Ancestors(t.ID) {
			for _, c := range b.Children[a.ID] {
				if !c.Status.Closed() {
					vis[c.ID] = true
				}
			}
		}
	}
	return vis
}

// showStub makes the stub a filed story hangs beneath visible, so the story
// can be drawn in the virtual group. withAncestors is how every subset
// (context, review, subtree) reaches it.
func showStub(b *task.Board, t *task.Task, vis map[string]bool) {
	if t.CatID == task.UnreadableGroup {
		if s, ok := b.Tasks[t.Cat]; ok {
			vis[s.ID] = true
		}
	}
}

// visible decides which tasks are rendered: with v.All, every task; without
// it, every open task, every task of a shown story and every kept task, plus
// the ancestors that hold one of those on screen.
func visible(b *task.Board, v Visibility) map[string]bool {
	vis := make(map[string]bool, len(b.Tasks))
	for id, t := range b.Tasks {
		if v.All || !t.Status.Closed() || v.Kept[id] || (len(v.Shown) > 0 && v.Shown[StoryOf(b, id)]) {
			vis[id] = true
		}
	}
	if v.All {
		return vis
	}
	// Walking Roots rather than the map keeps this independent of map
	// iteration order, though the result is a set either way.
	for _, t := range b.Roots {
		for _, d := range b.Descendants(t.ID) {
			if vis[d.ID] {
				for _, a := range b.Ancestors(d.ID) {
					vis[a.ID] = true
				}
			}
		}
	}
	return vis
}

// group is one category's worth of rendered roots.
type group struct {
	cat   string // category id, "" for the uncategorised group
	name  string
	roots []*task.Task
}

// groupRoots buckets the visible roots by category, in board category order
// with the category-less roots last. A category with no story at all
// produces a group only with empties, and one whose stories are all hidden,
// none: a finished milestone goes with its closed stories.
func groupRoots(b *task.Board, vis map[string]bool, empties bool) []group {
	byCat := make(map[string][]*task.Task)
	hidden := make(map[string]bool)
	var stubs []*task.Task
	for _, t := range b.Roots {
		// Stubs and the stories filed under one are drawn in the virtual
		// group only.
		if t.Unreadable != nil {
			if vis[t.ID] {
				stubs = append(stubs, t)
			}
			continue
		}
		if t.CatID == task.UnreadableGroup {
			continue
		}
		if vis[t.ID] {
			byCat[t.CatID] = append(byCat[t.CatID], t)
		} else {
			hidden[t.CatID] = true
		}
	}

	out := make([]group, 0, len(byCat))
	for _, c := range b.Categories {
		if roots, ok := byCat[c.ID]; ok || (empties && !hidden[c.ID]) {
			out = append(out, group{cat: c.ID, name: c.Name, roots: roots})
		}
	}
	if rest, ok := byCat[""]; ok {
		out = append(out, group{roots: rest})
	}
	if len(stubs) > 0 {
		sort.Slice(stubs, func(i, j int) bool { return stubs[i].ID < stubs[j].ID })
		out = append(out, group{cat: task.UnreadableGroup, name: task.UnreadableGroup, roots: stubs})
	}
	return out
}

// storyCount is "N stories", or "1 story".
func storyCount(n int) string {
	if n == 1 {
		return "1 story"
	}
	return fmt.Sprintf("%d stories", n)
}

// header renders a category header line: the glyph and the name at column 0.
// The glyph is plain text that annotate pads from, so it never moves the
// annotation. A tui header is the name alone when open, "Name (N stories)"
// when folded and annotated "empty" with no story; a list header carries
// its story count in the annotation column, and an empty one is bare.
func header(g group, glyph string, tui, folded bool, st Styles) string {
	name := StripControl(g.name)
	if g.cat == "" {
		name = uncategorizedHeader
	}
	n := len(g.roots)
	count := storyCount
	if g.cat == task.UnreadableGroup {
		count = taskCount
	}
	switch {
	case n == 0 && tui:
		return annotate(glyph+name, glyph+st.Cat(name), []string{st.Count("empty")})
	case n == 0:
		return glyph + st.Cat(name)
	case tui && folded:
		return glyph + st.Cat(name) + st.Count(" ("+count(n)+")")
	case tui:
		return glyph + st.Cat(name)
	}
	return annotate(glyph+name, glyph+st.Cat(name), []string{st.Count(count(n))})
}

// annotations assembles a row's annotation column, already styled: in the TUI's
// tree the files of the task, and then the subtask count or, in that tree, how
// many closed subtasks are hidden when no other is. The highlight marker is
// added by markRows.
func (l listing) annotations(t *task.Task, st Styles) []string {
	var out []string
	if l.tui {
		if s := fileCount(t); s != "" {
			out = append(out, st.Count(s))
		}
		if n := l.closedHidden(t); n > 0 {
			return append(out, st.Count(fmt.Sprintf("(+%d closed)", n)))
		}
	}
	if a := subtaskCount(expandCount(l.b, t, l.vis, l.keep), st); a != "" {
		out = append(out, a)
	}
	return out
}

// closedHidden is how many of t's direct subtasks are not drawn, when all of
// those are closed ones that the listing leaves out, and 0 otherwise.
func (l listing) closedHidden(t *task.Task) int {
	n := 0
	for _, c := range subtasks(l.b, t) {
		if l.vis[c.ID] {
			continue
		}
		if l.keep(c) {
			return 0
		}
		n++
	}
	return n
}

// subtasks is the tasks drawn right beneath t: its children and, for a stub,
// the stories filed under it after them.
func subtasks(b *task.Board, t *task.Task) []*task.Task {
	kids := b.Children[t.ID]
	if t.Unreadable != nil {
		kids = append(append([]*task.Task(nil), kids...), b.FiledUnder[t.ID]...)
	}
	return kids
}

// subtaskCount is the styled "(+N subtasks)" annotation, "(+1 subtask)" for
// one, shared with view. It is empty for a count of zero, which is how a row
// says nothing is hidden beneath it.
func subtaskCount(n int, st Styles) string {
	switch {
	case n <= 0:
		return ""
	case n == 1:
		return st.Count("(+1 subtask)")
	}
	return st.Count(fmt.Sprintf("(+%d subtasks)", n))
}

// expandCount is what a row's "(+N subtasks)" says: how many of its direct
// subtasks that pass the listing's filter keep are not drawn beneath it. A row
// none of whose subtasks passes keep, with none of them drawn either, counts
// them all rather than say "(+0 subtasks)": a story whose work is all closed
// still has work beneath it. vis nil means nothing beneath the row is drawn.
func expandCount(b *task.Board, t *task.Task, vis map[string]bool, keep Filter) int {
	kids := subtasks(b, t)
	hidden, passes, drawn := 0, false, false
	for _, c := range kids {
		if vis[c.ID] {
			drawn = true
		}
		if keep(c) {
			passes = true
			if !vis[c.ID] {
				hidden++
			}
		}
	}
	if !passes && !drawn {
		return len(kids)
	}
	return hidden
}

// Row renders one task as a single line, shared with view and Context.
//
// level is pure indentation — two spaces per level — and is independent of
// the task's depth on the board: view prints its header task at level 0 and
// its subtasks at level 1, and category headers push everything one level
// right. start is the task's entry in Board.UniqueStarts, 0 when it has none;
// it colours the ref of a task without an alias (see styleRef).
//
// showPending mirrors --all: with it false a pending task has no marker at
// all, and its title follows the ref directly. annots are placed in the
// annotation column in the order given, separated by one space, already
// styled by the caller; with none the row has no trailing whitespace.
func Row(t *task.Task, level int, start int, showPending bool, annots []string, s Styles) string {
	text, _ := row(t, Ref(t), true, level, start, showPending, annots, s)
	return text
}

// row is Row with the ref given: a list row passes Ref, a view's header
// passes HeaderRef. A view's header passes withLabels false: the view has
// its own "Labels:" line. Everything else about the line is the same. It
// also returns the column the title starts at.
func row(t *task.Task, r string, withLabels bool, level int, start int, showPending bool, annots []string, s Styles) (string, int) {
	return rowWith(t, statusBox(t.Status, showPending, s), r, withLabels, level, start, annots, s)
}

// box is what a row says of a status before its title, "[~] **review** " at
// its longest, plain and styled. It ends with a space unless it is empty.
type box struct{ plain, styled string }

func (b *box) add(text string, style func(string) string) {
	b.plain += text + " "
	b.styled += style(text) + " "
}

// statusBox is the box of a task in status.
func statusBox(status task.Status, showPending bool, s Styles) box {
	style := s.Pending
	switch status {
	case task.StatusInProgress, task.StatusInReview:
		style = s.Progress
	case task.StatusDone:
		style = s.Done
	case task.StatusCancelled:
		style = s.Cancelled
	}
	var b box
	if mark := marker(status, showPending); mark != "" {
		b.add(mark, style)
	}
	if status == task.StatusInReview {
		b.add(reviewTag, s.Review)
	}
	return b
}

// previewBox is the box of a status a task does not have yet: statusBox's in
// gray, faint without a colour, whatever the status.
func previewBox(status task.Status) box {
	b := statusBox(status, true, NewStyles(false))
	if b.plain != "" {
		b.styled = faintOn + strings.TrimSuffix(b.plain, " ") + faintOff + " "
	}
	return b
}

// Faint on and off. It is not a colour, so a preview has it with colour
// disabled too.
const (
	faintOn  = "\x1b[2m"
	faintOff = "\x1b[22m"
)

// rowWith is row with bx as its status box.
func rowWith(t *task.Task, bx box, r string, withLabels bool, level int, start int, annots []string, s Styles) (string, int) {
	ref := styleRef(t, r, start, s)
	titleStyle := plain
	switch t.Status {
	case task.StatusDone:
		titleStyle = s.Done
	case task.StatusCancelled:
		ref, titleStyle = s.Cancelled(r), s.Cancelled
	}

	var plainText, styled strings.Builder
	add := func(p, st string) {
		plainText.WriteString(p)
		styled.WriteString(st)
	}

	indent := strings.Repeat("  ", level)
	add(indent, indent)

	add(r, ref)
	add(": ", ": ")

	add(bx.plain, bx.styled)

	titleAt := utf8.RuneCountInString(plainText.String())
	title := StripControl(t.Title)
	add(title, titleStyle(title))

	var tags []string
	if withLabels {
		tags = labelTags(t.Labels)
	}
	for _, tag := range tags {
		add(" ", " ")
		add(tag, labelTagStyle(t, tag, s)(tag))
	}

	return annotate(plainText.String(), styled.String(), annots), titleAt
}

// styleRef is r, the Ref or HeaderRef of t, coloured. An alias is Ref up to
// its digit and RefDigit from there; one without a digit, which only another
// client writes, is Ref to its end. Without an alias, Ref covers the first
// start characters, which are all that has to be typed; with start 0 nothing
// shorter is known to work, so the id is Ref as a whole. What is left of the
// hash is RefRest.
func styleRef(t *task.Task, r string, start int, s Styles) string {
	if t.Alias != "" {
		alias := Ref(t)
		cut := strings.IndexAny(alias, "0123456789")
		if cut < 0 {
			cut = len(alias)
		}
		return s.Ref(r[:cut]) + s.RefDigit(r[cut:len(alias)]) + s.RefRest(r[len(alias):])
	}
	if start <= 0 || start > len(r) {
		start = len(r)
	}
	return s.Ref(r[:start]) + s.RefRest(r[start:])
}

// labelTagStyle styles one tag from labelTags: a cancelled row dims every
// tag, the "+N" overflow count is a count, and a label gets its own colour.
func labelTagStyle(t *task.Task, tag string, s Styles) func(string) string {
	switch {
	case t.Status == task.StatusCancelled:
		return s.Cancelled
	case strings.HasPrefix(tag, "+"):
		return s.Count
	}
	return s.Label(strings.TrimPrefix(tag, "#"))
}

// reviewTag is printed literally: Go has no console markup, so the
// asterisks the mockup shows are part of the output.
const reviewTag = "**review**"

// Ref is how a task is addressed on screen: its alias, or the first seven
// characters of its id when reclamation has left it without one.
//
// An alias is a t:alias: label, and a label another git-bug client wrote is
// one nothing validated, so it is filtered like any other stored text: a ref
// reaches every row, every headline and every refusal block.
func Ref(t *task.Task) string {
	if t.Alias != "" {
		return StripControl(t.Alias)
	}
	return shortID(t)
}

// HeaderRef is how a view names its task: alias/shortid, the form lasting
// text (commit messages, specs, task descriptions) uses, because an alias
// alone can be reused. A task without an alias shows its short id once.
func HeaderRef(t *task.Task) string {
	if t.Alias != "" {
		return StripControl(t.Alias) + "/" + shortID(t)
	}
	return shortID(t)
}

// shortID is the first seven characters of a task's id, the length the
// README uses for an id prefix.
func shortID(t *task.Task) string {
	if len(t.ID) > 7 {
		return t.ID[:7]
	}
	return t.ID
}

// marker is the three-column status field. A pending task has none unless
// --all was given: marker returns "" and Row leaves the field out.
func marker(s task.Status, showPending bool) string {
	switch s {
	case task.StatusInProgress, task.StatusInReview:
		return "[~]"
	case task.StatusDone, task.StatusCancelled:
		return "[x]"
	default:
		if showPending {
			return "[ ]"
		}
		return ""
	}
}

// annotate appends annots to styled at the annotation column, padding from
// the width of plainText so escape sequences never shift a visible column.
// Padding counts runes, not bytes; double-width characters are out of
// scope. A line already at or past the column gets a single space instead.
func annotate(plainText, styled string, annots []string) string {
	if len(annots) == 0 {
		return styled
	}
	if n := utf8.RuneCountInString(plainText); n < annotationColumn {
		styled += strings.Repeat(" ", annotationColumn-n)
	} else {
		styled += " "
	}
	return styled + strings.Join(annots, " ")
}

// StripControl removes the control characters from a single-line field: the
// C0 range and DEL, and the C1 range U+0080-U+009F with them, where U+009B is
// a single-byte CSI that some terminals act on exactly as they act on
// "ESC [". The invisible format characters go too (see invisible): a bidi mark
// would reorder the rest of the line. Such a field is otherwise printed
// literally — there is no markup to escape — but it must never be able to emit
// an escape sequence of its own.
//
// It is exported so that every renderer of stored text, such as the MCP
// server's, filters by this one rule.
func StripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if isControl(r) || invisible(r) {
			return -1
		}
		return r
	}, s)
}

// StripControlMultiline is StripControl for text that is written across more
// than one line: a description or a comment body. It keeps the newline and
// the tab, which such text lays itself out with, and removes every other
// control character — the same rule, for the same reason, as StripControl.
func StripControlMultiline(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if isControl(r) || invisible(r) {
			return -1
		}
		return r
	}, s)
}

// invisible reports whether r is a format character (Unicode Cf) that prints
// nothing and only acts on the text around it: bidi controls, zero-width marks,
// tags. The line and paragraph separators, U+2028 and U+2029, count as such.
// The two joiners, U+200C and U+200D, are not among them, since scripts and
// emoji sequences are written with them, nor are the Arabic number signs, which
// do print.
func invisible(r rune) bool {
	return r == 0x2028 || r == 0x2029 || unicode.Is(unicode.Cf, r) && r != 0x200c && r != 0x200d &&
		!unicode.Is(unicode.Prepended_Concatenation_Mark, r)
}

// isControl reports whether r drives the terminal rather than printing on it:
// C0 and DEL, and the C1 range that follows them.
func isControl(r rune) bool { return r < 0x20 || (r >= 0x7f && r <= 0x9f) }
