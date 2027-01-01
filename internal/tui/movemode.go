package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// spotKind is where in the tree a spot puts the movers.
type spotKind int

const (
	// spotAttach makes the movers the first children of anchor.
	spotAttach spotKind = iota
	// spotAfter makes them siblings directly after anchor.
	spotAfter
	// spotFirstStory makes them the first stories of category cat ("" for
	// no category).
	spotFirstStory
	// spotAfterCategory puts the moved category after category cat, and
	// spotFirstCategory before every other.
	spotAfterCategory
	spotFirstCategory
)

// spot is one place the movers can go.
type spot struct {
	kind   spotKind
	anchor string // task id; spotAttach and spotAfter
	cat    string // group key; spotFirstStory and spotAfterCategory
}

// moveState is move mode: what is being moved, tasks or one category, and
// where the placeholder is.
type moveState struct {
	// movers are the top-most tasks to move, in tree order; none when a
	// category moves.
	movers []string
	// cat is the category being moved, "" when tasks are.
	cat string
	// gap is the placeholder's place: before line gap, len(lines) for the
	// end of the tree.
	gap int
	// level indexes spots(gap): 0 is the deepest.
	level int
	// keeps is set while the placeholder stands on the spot that leaves the
	// movers where they are, as on the board it was put there on (see
	// noteKeeps): a reload has already swapped the board when it asks.
	keeps bool
}

// noteKeeps records whether the placeholder stands on the spot that moves
// nothing. It runs whenever the placeholder is put somewhere, while the
// board is the one it was put there on.
func (m *Model) noteKeeps() {
	s, ok := m.currentSpot()
	m.move.keeps = ok && m.spotKeeps(s)
}

const placeholderRow = -2

// startMove enters move mode with the marked tasks, or the cursor's task.
// On a header with no marks it is the category that moves. Stubs are refused.
func (m *Model) startMove() {
	targets := m.targets()
	if len(targets) == 0 {
		if l := m.cursorLine(); m.isHeader(l) {
			m.startMoveCategory(l.Cat)
		}
		return
	}
	if m.refuseStubs(targets...) {
		return
	}
	set := make(map[string]bool, len(targets))
	for _, t := range targets {
		set[t.ID] = true
	}
	b := m.src.Board()
	var movers []string
	for _, t := range targets {
		if !underAny(b, t.ParentID, set) {
			movers = append(movers, t.ID)
		}
	}
	m.move = &moveState{movers: movers}
	if !m.startBefore() {
		gap, ok := m.gapByCursor()
		if !ok {
			m.move = nil
			m.setStatus("nowhere to move to", true)
			return
		}
		m.move.gap, m.move.level = gap, m.siblingLevel(gap)
	}
	m.mode = modeMove
	m.noteKeeps()
	m.scroll()
}

// startBefore puts the placeholder in the gap just before the first mover,
// at the spot there that leaves the movers where they are, and reports
// whether that gap has such a spot. It is where the mode opens even when the
// gap is not useful.
func (m *Model) startBefore() bool {
	gap := m.firstMoving()
	if gap < 0 {
		return false
	}
	for l, s := range m.spots(gap) {
		if m.spotKeeps(s) {
			m.move.gap, m.move.level = gap, l
			return true
		}
	}
	return false
}

// gapByCursor is the useful gap to open at when no spot keeps the movers where
// they are: right above the moving block the cursor is in, which has none right
// below it, else the nearest one from below the cursor.
func (m *Model) gapByCursor() (int, bool) {
	gap := min(m.cursor+1, len(m.lines))
	for gap > 0 && m.lineMoving(m.lines[gap-1]) {
		gap--
	}
	if m.gapUseful(gap) {
		return gap, true
	}
	return m.nearestGap(m.cursor + 1)
}

// siblingLevel is the level of gap that keeps the first mover under its parent,
// or in its category; 0 when there is none.
func (m *Model) siblingLevel(gap int) int {
	b := m.src.Board()
	first := b.Tasks[m.move.movers[0]]
	if first == nil {
		return 0
	}
	for l, s := range m.spots(gap) {
		switch s.kind {
		case spotAttach:
			if s.anchor == first.ParentID {
				return l
			}
		case spotAfter:
			if a := b.Tasks[s.anchor]; a != nil && a.ParentID == first.ParentID &&
				(a.ParentID != "" || a.CatToWrite() == first.CatToWrite()) {
				return l
			}
		}
	}
	return 0
}

// firstMoving is the line of the first mover, or of the moved category's
// header; -1 when it has none.
func (m *Model) firstMoving() int {
	if m.move.cat != "" {
		return m.find(lineKey{cat: m.move.cat})
	}
	return m.lineOf(m.move.movers[0])
}

// keepingSpot is the one spot that leaves every mover where it is, if any:
// the movers must be consecutive board siblings in tree order (hidden closed
// tasks count), and the spot is after the sibling before the first, or, when
// the first leads, first subtask of their parent or first story of their
// category. For a category it is the one right above its header.
func (m *Model) keepingSpot() (spot, bool) {
	if m.move.cat != "" {
		return m.categorySpot(m.firstMoving())
	}
	b := m.src.Board()
	first := b.Tasks[m.move.movers[0]]
	if first == nil {
		return spot{}, false
	}
	var sibs []*task.Task
	if first.ParentID != "" {
		sibs = b.Children[first.ParentID]
	} else {
		cat := first.CatToWrite()
		for _, r := range b.Roots {
			if r.CatToWrite() == cat {
				sibs = append(sibs, r)
			}
		}
	}
	i := slices.IndexFunc(sibs, func(t *task.Task) bool { return t.ID == first.ID })
	if i < 0 || i+len(m.move.movers) > len(sibs) {
		return spot{}, false
	}
	for k, id := range m.move.movers {
		if sibs[i+k].ID != id {
			return spot{}, false
		}
	}
	switch {
	case i > 0:
		return spot{kind: spotAfter, anchor: sibs[i-1].ID}, true
	case first.ParentID != "":
		return spot{kind: spotAttach, anchor: first.ParentID}, true
	default:
		return spot{kind: spotFirstStory, cat: first.CatToWrite()}, true
	}
}

// spotKeeps reports whether moving the movers to s leaves every one where
// it is.
func (m *Model) spotKeeps(s spot) bool {
	k, ok := m.keepingSpot()
	return ok && s == k
}

// gapUseful reports whether gap has a spot that moves something.
func (m *Model) gapUseful(gap int) bool {
	k, ok := m.keepingSpot()
	for _, s := range m.spots(gap) {
		if !ok || s != k {
			return true
		}
	}
	return false
}

// underAny reports whether id or one of its ancestors is in set.
func underAny(b *task.Board, id string, set map[string]bool) bool {
	for seen := 0; id != "" && seen <= len(b.Tasks); seen++ {
		if set[id] {
			return true
		}
		t := b.Tasks[id]
		if t == nil {
			return false
		}
		id = t.ParentID
	}
	return false
}

// moving reports whether id is a mover or inside a mover's subtree.
func (m *Model) moving(id string) bool {
	if m.move == nil {
		return false
	}
	set := make(map[string]bool, len(m.move.movers))
	for _, mv := range m.move.movers {
		set[mv] = true
	}
	return underAny(m.src.Board(), id, set)
}

// lineMoving reports whether l is a row of what is being moved.
func (m *Model) lineMoving(l render.Line) bool {
	if m.move != nil && m.move.cat != "" {
		return l.Cat == m.move.cat
	}
	return l.TaskID != "" && m.moving(l.TaskID)
}

// closeMove leaves move mode; the marks stay.
func (m *Model) closeMove() {
	m.mode, m.move = modeNormal, nil
	m.scroll()
}

// spots is where the movers can go from gap, deepest first: below a header,
// its first story; below a task row, the row's first child, then after the
// row, after its parent, and so on up to its story. Right below a moving row
// there is none, so the placeholder steps over a moving block whole: what such
// a gap could offer, the gap above the block does. The needs-a-newer-tasker
// group has none either. A category goes between categories only.
func (m *Model) spots(gap int) []spot {
	if gap < 0 || gap > len(m.lines) {
		return nil
	}
	if m.move.cat != "" {
		if s, ok := m.categorySpot(gap); ok {
			return []spot{s}
		}
		return nil
	}
	if gap == 0 {
		if len(m.lines) > 0 && m.isHeader(m.lines[0]) {
			return nil
		}
		return []spot{{kind: spotFirstStory}}
	}
	a := m.lines[gap-1]
	if a.Cat == task.UnreadableGroup || m.lineMoving(a) {
		return nil
	}
	if a.TaskID == "" {
		return []spot{{kind: spotFirstStory, cat: a.Cat}}
	}
	b := m.src.Board()
	t := b.Tasks[a.TaskID]
	if t == nil || t.Unreadable != nil {
		return nil
	}
	out := []spot{{kind: spotAttach, anchor: t.ID}}
	for x := t; x != nil; x = b.Tasks[x.ParentID] {
		out = append(out, spot{kind: spotAfter, anchor: x.ID})
		if x.ParentID == "" {
			break
		}
	}
	return out
}

// spotLabel is the placeholder's text for s.
func (m *Model) spotLabel(s spot) string {
	b := m.src.Board()
	switch s.kind {
	case spotAttach, spotAfter:
		t := b.Tasks[s.anchor]
		if t == nil {
			return "── here"
		}
		what := "after"
		if s.kind == spotAttach {
			what = "first subtask of"
		}
		return fmt.Sprintf("── here: %s %s %q", what, render.Ref(t), render.StripControl(t.Title))
	case spotAfterCategory:
		return "── here: after " + render.StripControl(m.categoryName(s.cat))
	case spotFirstCategory:
		return "── here: first category"
	}
	if s.cat == "" {
		return "── here: first story, no category"
	}
	name := s.cat
	if c := b.CategoryByID[s.cat]; c != nil {
		name = c.Name
	}
	return "── here: first story in " + render.StripControl(name)
}

// spotIndent is the indent, in cells, of the plain row a mover would get
// at s: the anchor's for after, one step deeper for attach, and story level
// for a first story.
func (m *Model) spotIndent(s spot) int {
	switch s.kind {
	case spotAttach, spotAfter:
		i := m.lineOf(s.anchor)
		if i < 0 {
			return 0
		}
		text := m.plain[i].Text
		n := len(text) - len(strings.TrimLeft(text, " "))
		if s.kind == spotAttach {
			n += 2
		}
		return n
	case spotAfterCategory, spotFirstCategory:
		return 0
	}
	if g := m.move.gap; g > 0 && m.isHeader(m.lines[g-1]) {
		return 2
	}
	return 0
}

// currentSpot is the spot the placeholder stands for, if any.
func (m *Model) currentSpot() (spot, bool) {
	s := m.spots(m.move.gap)
	if len(s) == 0 {
		return spot{}, false
	}
	return s[clamp(m.move.level, 0, len(s)-1)], true
}

// nearestGap is from when it is useful, else the nearest useful gap below
// it, else the nearest above.
func (m *Model) nearestGap(from int) (int, bool) {
	from = clamp(from, 0, len(m.lines))
	for g := from; g <= len(m.lines); g++ {
		if m.gapUseful(g) {
			return g, true
		}
	}
	for g := from - 1; g >= 0; g-- {
		if m.gapUseful(g) {
			return g, true
		}
	}
	return 0, false
}

// stepGap is the next useful gap from the current one in direction dir (+1
// or -1), at least n gaps away; it stops at the last such gap.
func (m *Model) stepGap(dir, n int) int {
	cur := m.move.gap
	best := cur
	for g := cur + dir; g >= 0 && g <= len(m.lines); g += dir {
		if !m.gapUseful(g) {
			continue
		}
		best = g
		if (g-cur)*dir >= n {
			break
		}
	}
	return best
}

// categoryGap is the gap of the first story of the next (+1) or previous (-1)
// category that moves something, or the current gap when there is none. A
// category moves from category to category anyway.
func (m *Model) categoryGap(dir int) int {
	if m.move.cat != "" {
		return m.stepGap(dir, 1)
	}
	for g := m.move.gap + dir; g > 0 && g <= len(m.lines); g += dir {
		if m.isHeader(m.lines[g-1]) && m.gapUseful(g) {
			return g
		}
	}
	return m.move.gap
}

// moveKey applies one key in move mode. Keys that mean nothing here are
// ignored.
func (m *Model) moveKey(k string) tea.Cmd {
	mv := m.move
	setGap := func(g int) {
		if g != mv.gap {
			mv.gap, mv.level = g, 0
		}
		m.scroll()
	}
	switch k {
	case "q", "ctrl+c":
		return m.quit()
	case "esc":
		m.closeMove()
	case "enter":
		m.applyMove()
	case "down", "j":
		setGap(m.stepGap(1, 1))
	case "up", "k":
		setGap(m.stepGap(-1, 1))
	case "ctrl+down":
		setGap(m.categoryGap(1))
	case "ctrl+up":
		setGap(m.categoryGap(-1))
	case "home", "g":
		if g, ok := m.nearestGap(0); ok {
			setGap(g)
		}
	case "end", "G":
		setGap(m.stepGap(1, len(m.lines)+1))
	case "pgdown":
		setGap(m.stepGap(1, max(m.treeHeight(), 1)))
	case "pgup":
		setGap(m.stepGap(-1, max(m.treeHeight(), 1)))
	case "left", "h":
		mv.level = min(mv.level+1, max(len(m.spots(mv.gap))-1, 0))
	case "right", "l":
		mv.level = max(mv.level-1, 0)
	}
	if m.move != nil {
		m.noteKeeps()
	}
	return nil
}

// placeholderLine is the placeholder row, w cells wide, in reverse video.
func (m *Model) placeholderLine(gutter string, w int) string {
	s, ok := m.currentSpot()
	if !ok {
		return ""
	}
	row := gutter + strings.Repeat(" ", m.spotIndent(s)) + m.spotLabel(s)
	return reverseOn + pad(ansi.Truncate(row, w, "…"), w) + reverseOff
}

// moverLine is a mover's row (or a row inside a mover): dimmed, tagged
// "moving" when the row has room for the tag.
func (m *Model) moverLine(idx int, gutter string, w int) string {
	const tag = " moving"
	rw := max(w-ansi.StringWidth(gutter), 0)
	text := m.plain[idx].Text
	if ansi.StringWidth(text)+len(tag) <= rw {
		text += tag
	} else {
		text = ansi.Truncate(text, rw, "…")
	}
	return ansi.Truncate(gutter+m.styles().Count(text), w, "")
}

// applyMove moves the movers to the placeholder's spot as one command. Every
// check runs before the first write, so a refusal writes nothing. On
// success the mode ends, the marks clear and the cursor goes to the first
// mover; a failure shows and the mode stays, so another spot can be chosen.
// A spot that changes nothing ends the mode with "nothing moved" and keeps
// the marks; a spot that leaves every mover where it is writes nothing.
func (m *Model) applyMove() {
	s, ok := m.currentSpot()
	if !ok {
		return
	}
	if m.spotKeeps(s) {
		m.closeMove()
		m.setStatus("nothing moved", false)
		return
	}
	if m.move.cat != "" {
		m.applyMoveCategory(s)
		return
	}
	b := m.src.Board()
	var movers []*task.Task
	for _, id := range m.move.movers {
		if t := b.Tasks[id]; t != nil {
			movers = append(movers, t)
		}
	}
	if len(movers) == 0 {
		m.closeMove()
		return
	}
	ids := idsOf(movers)

	// parent is what the movers are checked and moved under; root spots
	// write a category instead, cat.
	var parent, cat, orderAfter, target string
	root := false
	switch s.kind {
	case spotAttach:
		parent = s.anchor
	case spotAfter:
		x := b.Tasks[s.anchor]
		if x == nil {
			return
		}
		orderAfter = x.ID
		if x.ParentID != "" {
			parent = x.ParentID
		} else {
			root, cat = true, x.CatToWrite()
		}
	case spotFirstStory:
		root, cat = true, s.cat
	}
	if root {
		target = "to no category"
		if cat != "" {
			target = "to " + m.categoryName(cat)
		}
	} else {
		target = m.moveTarget(parent)
	}

	changed := false
	var landed []*task.Task
	err := m.command(func() (render.Summary, error) {
		for _, id := range ids {
			if err := m.src.CheckMove(id, parent); err != nil {
				return render.Summary{}, err
			}
		}
		summary := render.Summary{Verb: "move", Named: m.tasksByID(ids), Target: target}
		var pulledBack []*task.Task
		err := m.writeEach(movers, func(t *task.Task) error {
			var moved bool
			var err error
			if root {
				moved, err = m.src.MoveToCategory(t.ID, cat)
			} else {
				var pulled []*task.Task
				moved, pulled, err = m.src.Move(t.ID, parent)
				landed = append(landed, pulled...)
				pulledBack = append(pulledBack, pulled...)
			}
			if moved {
				changed = true
				landed = append(landed, t)
			}
			return err
		})
		if pulled := dedupe(pulledBack); len(pulled) > 0 {
			summary.Also = []render.SummaryGroup{{Label: "pulled back", Tasks: pulled}}
		}
		if err != nil {
			return summary, err
		}
		var ordered []*task.Task
		if orderAfter != "" {
			ordered, err = m.src.Order(orderAfter, ids)
		} else {
			ordered, err = m.src.OrderFront(ids)
		}
		if len(ordered) > 0 {
			changed = true
		}
		landed = append(landed, ordered...)
		return summary, err
	})
	if err != nil {
		m.rebuild()
		m.setError(err)
		m.reportLanded(err, landed)
		return
	}
	m.closeMove()
	if !changed {
		m.rebuild()
		m.setStatus("nothing moved", false)
		return
	}
	// A moved closed task keeps its row even where its new story hides
	// closed tasks: a row never disappears as a side effect.
	for _, id := range ids {
		m.kept[id] = true
	}
	m.finishWrite(nil)
	m.follow(ids, "")
}

// moversLeft says why move mode ended on a reload.
const moversLeft = "nothing moved: the tasks left the view"

// nowhereLeft says why move mode ended on a reload that left the movers no
// place to go.
const nowhereLeft = "nothing moved: nowhere left to move to"

// movePlace is where the placeholder was before a rebuild: the row above
// its gap (when there is one), the spot it stood for, and whether that spot
// left the movers where they are.
type movePlace struct {
	above    lineKey
	hasAbove bool
	gap      int
	spot     spot
	keeps    bool
}

// placeBeforeRebuild remembers where the placeholder is.
func (m *Model) placeBeforeRebuild() movePlace {
	p := movePlace{gap: m.move.gap}
	if g := m.move.gap; g > 0 && g <= len(m.lines) {
		p.above, p.hasAbove = keyOf(m.lines[g-1]), true
	}
	p.spot, _ = m.currentSpot()
	p.keeps = m.move.keeps
	return p
}

// replaceAfterRebuild puts the placeholder back after a rebuild: movers
// that left the view are dropped, and with none left the mode ends. A
// placeholder on the spot that moves nothing, as move mode opens, goes back
// to that spot. Otherwise below the same row, with the same spot when it is
// still offered, when that gap is still useful; else at the same gap index,
// clamped, or the nearest useful gap, or, with none, the gap move mode opens
// at. With not even that, the mode ends and says so.
func (m *Model) replaceAfterRebuild(p movePlace) {
	if m.move.cat != "" {
		m.replaceCategoryAfterRebuild(p)
		return
	}
	mv := m.move
	b := m.src.Board()
	set := make(map[string]bool, len(mv.movers))
	for _, id := range mv.movers {
		if m.lineOf(id) >= 0 {
			set[id] = true
		}
	}
	var movers []string
	for _, id := range mv.movers {
		if set[id] && !underAny(b, b.Tasks[id].ParentID, set) {
			movers = append(movers, id)
		}
	}
	mv.movers = movers
	if len(movers) == 0 {
		m.mode, m.move = modeNormal, nil
		m.setStatus(moversLeft, true)
		return
	}
	if p.keeps && m.startBefore() {
		return
	}
	if p.hasAbove {
		if i := m.find(p.above); i >= 0 && m.gapUseful(i+1) {
			mv.gap, mv.level = i+1, 0
			for l, s := range m.spots(i + 1) {
				if s == p.spot {
					mv.level = l
				}
			}
			return
		}
	}
	g, ok := m.nearestGap(p.gap)
	if !ok {
		if !m.startBefore() {
			m.mode, m.move = modeNormal, nil
			m.setStatus(nowhereLeft, true)
		}
		return
	}
	mv.gap, mv.level = g, 0
}
