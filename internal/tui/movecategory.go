package tui

import (
	"github.com/greendwin/tasker/internal/render"
)

// startMoveCategory enters move mode with category cat. The groups that are
// no category are refused, and so is the only category there is.
func (m *Model) startMoveCategory(cat string) {
	if why := notACategoryMsg(cat); why != "" {
		m.setStatus(why, true)
		return
	}
	m.move = &moveState{cat: cat}
	if _, ok := m.nearestGap(0); !ok || !m.startBefore() {
		m.move = nil
		m.setStatus("nowhere to move to", true)
		return
	}
	m.mode = modeMove
	m.noteKeeps()
	m.scroll()
}

// categorySpot is where the moved category can go from gap, if anywhere: just
// above a header or at the end of the tree, after the category above. Below
// its own rows there is no spot, as below moving tasks (see spots), nor below
// (uncategorized) and the needs-a-newer-tasker group, which stay last.
// Categories the tree leaves out do not count: the spots are what is seen.
func (m *Model) categorySpot(gap int) (spot, bool) {
	if gap < 0 || gap > len(m.lines) || gap < len(m.lines) && !m.isHeader(m.lines[gap]) {
		return spot{}, false
	}
	if gap == 0 {
		return spot{kind: spotFirstCategory}, true
	}
	above := m.lines[gap-1]
	if notACategoryMsg(above.Cat) != "" || m.lineMoving(above) {
		return spot{}, false
	}
	return spot{kind: spotAfterCategory, cat: above.Cat}, true
}

// applyMoveCategory moves the category to s as one command. On success the
// mode ends with the cursor still on the header; a failure shows and the mode
// stays.
func (m *Model) applyMoveCategory(s spot) {
	moved := []string{m.move.cat}
	err := m.command(func() (render.Summary, error) {
		summary := render.Summary{Verb: "order", Words: []string{m.categoryName(moved[0])}, Target: "first"}
		if s.kind == spotFirstCategory {
			_, err := m.src.OrderCategoriesFront(moved)
			return summary, err
		}
		summary.Target = "after " + m.categoryName(s.cat)
		_, err := m.src.OrderCategories(s.cat, moved)
		return summary, err
	})
	if err == nil {
		m.closeMove()
	}
	m.rebuild()
	if err != nil {
		m.setError(err)
	}
}

// movedCategoryLeft says why move mode ended on a reload.
const movedCategoryLeft = "nothing moved: the category left the view"

// replaceCategoryAfterRebuild is replaceAfterRebuild for a moved category: the
// placeholder goes back to its spot, else to the nearest gap that moves the
// category. With the category gone, or no other left, the mode ends and says
// so.
func (m *Model) replaceCategoryAfterRebuild(p movePlace) {
	end := func(why string) {
		m.mode, m.move = modeNormal, nil
		m.setStatus(why, true)
	}
	if m.firstMoving() < 0 {
		end(movedCategoryLeft)
		return
	}
	near, ok := m.nearestGap(p.gap)
	if !ok {
		end(nowhereLeft)
		return
	}
	if p.keeps && m.startBefore() {
		return
	}
	for g := range len(m.lines) + 1 {
		if s, ok := m.categorySpot(g); ok && s == p.spot && m.gapUseful(g) {
			near = g
		}
	}
	m.move.gap, m.move.level = near, 0
}
