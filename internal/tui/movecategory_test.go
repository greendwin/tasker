package tui

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

var threeCats = [][2]string{{catFeatures, "Features"}, {catOps, "Ops"}, {catDocs, "Docs"}}

// movingCategory starts move mode on the header of category cat.
func movingCategory(t *testing.T, src *fakeSource, cat string) *Model {
	t.Helper()
	m := sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, "", cat)
	send(m, "m")
	if m.mode != modeMove {
		t.Fatalf("mode %v msg %q", m.mode, m.msg)
	}
	return m
}

func TestMoveCategory(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		cat  string
		keys []string
		want []string
	}{
		"where it is":     {catOps, nil, nil},
		"up":              {catOps, []string{"k"}, []string{"OrderCategoriesFront [" + catOps + "]"}},
		"down":            {catOps, []string{"j"}, []string{"OrderCategories " + catDocs + " [" + catOps + "]"}},
		"up by one":       {catDocs, []string{"k"}, []string{"OrderCategories " + catFeatures + " [" + catDocs + "]"}},
		"to the top":      {catDocs, []string{"g"}, []string{"OrderCategoriesFront [" + catDocs + "]"}},
		"to the bottom":   {catFeatures, []string{"G"}, []string{"OrderCategories " + catDocs + " [" + catFeatures + "]"}},
		"past the top":    {catOps, []string{"k", "k"}, []string{"OrderCategoriesFront [" + catOps + "]"}},
		"past the bottom": {catOps, []string{"j", "j"}, []string{"OrderCategories " + catDocs + " [" + catOps + "]"}},
		"by ctrl+arrow":   {catOps, []string{"ctrl+down"}, []string{"OrderCategories " + catDocs + " [" + catOps + "]"}},
		"and up":          {catDocs, []string{"ctrl+up"}, []string{"OrderCategories " + catFeatures + " [" + catDocs + "]"}},
		"no level":        {catOps, []string{"j", "h", "l"}, []string{"OrderCategories " + catDocs + " [" + catOps + "]"}},
	} {
		// (uncategorized) stays last, whether it is there or not.
		for _, loose := range []bool{false, true} {
			src := source(catBoard(t, loose, threeCats...))
			m := movingCategory(t, src, c.cat)
			send(m, c.keys...)
			send(m, "enter")
			wantCalls(t, src, c.want...)
			if m.mode != modeNormal || m.move != nil {
				t.Errorf("%s: mode %v", name, m.mode)
			}
			if l := m.cursorLine(); l.TaskID != "" || l.Cat != c.cat {
				t.Errorf("%s: cursor on %+v", name, l)
			}
			if len(c.want) == 0 && m.msg != "nothing moved" {
				t.Errorf("%s: msg %q", name, m.msg)
			}
		}
	}
}

func TestMoveCategoryDrawing(t *testing.T) {
	t.Parallel()
	m := movingCategory(t, source(catBoard(t, true, threeCats...)), catOps)
	rows := func() []string {
		var out []string
		for _, r := range plainScreen(m)[:15] {
			out = append(out, strings.TrimSpace(r))
		}
		return out
	}
	check := func(when string, want ...string) {
		t.Helper()
		got := rows()
		for i, w := range want {
			if (w == "") != (got[i] == "") || !strings.Contains(got[i], w) {
				t.Errorf("%s: row %d = %q, want %q", when, i, got[i], w)
			}
		}
	}
	check("start", "Features", "Story a", "", "── here: after Features", "", "Ops", "Story b", "", "Docs", "Story c", "", "(uncategorized)", "Loose")
	for i, r := range rows() {
		if moving := strings.HasSuffix(r, " moving"); moving != (i == 5 || i == 6) {
			t.Errorf("row %d = %q, moving %t", i, r, moving)
		}
	}
	if got := statusLine(m); !strings.HasPrefix(got, "[MOVE]  j k place  enter move  esc cancel  q quit") {
		t.Errorf("status bar = %q", got)
	}
	send(m, "k")
	check("top", "── here: first category", "", "Features", "Story a", "", "Ops")
	send(m, "j")
	check("bottom", "Features", "Story a", "", "Ops", "Story b", "", "Docs", "Story c", "", "── here: after Docs", "", "(uncategorized)")
	send(m, "esc")
	if m.mode != modeNormal || placeholder(m) != "" {
		t.Errorf("after esc: mode %v", m.mode)
	}
}

func TestMoveCategoryScrollsAlong(t *testing.T) {
	t.Parallel()
	m := sized(New(source(catBoard(t, true, threeCats...)), Options{}), 80, 5)
	cursorTo(t, m, "", catFeatures)
	for _, k := range []string{"m", "G", "g", "pgdown"} {
		send(m, k)
		if placeholder(m) == "" {
			t.Errorf("%s: placeholder off screen", k)
		}
	}
}

func TestMoveTheOnlyCategory(t *testing.T) {
	t.Parallel()
	src := source(catBoard(t, true, [2]string{catFeatures, "Features"}))
	m := sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, "", catFeatures)
	send(m, "m")
	if m.mode != modeNormal || m.move != nil || m.msg != "nowhere to move to" || !m.msgWarn {
		t.Errorf("mode %v msg %q", m.mode, m.msg)
	}
}

// Marks win over the cursor, as for every key that acts on them.
func TestMOnAHeaderWithMarksMovesTheMarks(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 80, 20)
	cursorTo(t, m, idAD7, "")
	send(m, "space")
	cursorTo(t, m, "", "legacy:backend")
	send(m, "m")
	if m.mode != modeMove || m.move.cat != "" || len(m.move.movers) != 1 || m.move.movers[0] != idAD7 {
		t.Errorf("mode %v move %+v", m.mode, m.move)
	}
}

func TestMoveCategoryFailureStays(t *testing.T) {
	t.Parallel()
	src := source(catBoard(t, false, threeCats...))
	src.writeErr = errString("tasker: boom")
	m := movingCategory(t, src, catOps)
	send(m, "j")
	gap := m.move.gap
	send(m, "enter")
	if m.mode != modeMove || m.move.gap != gap || m.msg != "boom" || !m.msgWarn {
		t.Errorf("mode %v move %+v msg %q", m.mode, m.move, m.msg)
	}
}

func TestMoveCategoryReload(t *testing.T) {
	t.Parallel()
	two := [][2]string{{catFeatures, "Features"}, {catOps, "Ops"}}
	for name, c := range map[string]struct {
		after [][2]string
		keys  []string
		msg   string
		spot  spot
	}{
		"nothing changed":    {threeCats, nil, "", spot{kind: spotAfterCategory, cat: catFeatures}},
		"the spot is kept":   {[][2]string{{catDocs, "Docs"}, {catFeatures, "Features"}, {catOps, "Ops"}}, []string{"j"}, "", spot{kind: spotAfterCategory, cat: catDocs}},
		"the anchor left":    {two, []string{"j"}, "", spot{kind: spotFirstCategory}},
		"the category left":  {[][2]string{{catFeatures, "Features"}, {catDocs, "Docs"}}, []string{"j"}, movedCategoryLeft, spot{}},
		"no other is left":   {[][2]string{{catOps, "Ops"}}, []string{"j"}, nowhereLeft, spot{}},
		"it moved meanwhile": {[][2]string{{catOps, "Ops"}, {catFeatures, "Features"}, {catDocs, "Docs"}}, nil, "", spot{kind: spotFirstCategory}},
	} {
		m := movingCategory(t, watched(catBoard(t, true, threeCats...), catBoard(t, true, c.after...)), catOps)
		send(m, c.keys...)
		m.Update(changedMsg{})
		if c.msg != "" {
			if m.mode != modeNormal || m.move != nil || m.msg != c.msg || !m.msgWarn {
				t.Errorf("%s: mode %v msg %q", name, m.mode, m.msg)
			}
			continue
		}
		if m.mode != modeMove {
			t.Fatalf("%s: mode %v msg %q", name, m.mode, m.msg)
		}
		if s, _ := m.currentSpot(); s != c.spot {
			t.Errorf("%s: spot %+v, want %+v", name, s, c.spot)
		}
	}
}

// Categories the tree leaves out are no stops: the moved one goes right after
// the one shown above the placeholder.
func TestMoveCategoryPastAHiddenOne(t *testing.T) {
	t.Parallel()
	src := source(hiddenCategoryBoard(t))
	m := movingCategory(t, src, catOps)
	if p := placeholder(m); !strings.Contains(p, "after Features") {
		t.Errorf("placeholder %q", p)
	}
	send(m, "enter")
	wantCalls(t, src)
}

// hiddenCategoryBoard is Features, Docs with one closed story, which hides it,
// and Ops.
func hiddenCategoryBoard(t *testing.T) *task.Board {
	t.Helper()
	cat := func(id, name, ord string) task.Snapshot {
		return task.Snapshot{ID: id, Title: name, Labels: []string{"t:kind:category", task.OrdPrefix + ord}}
	}
	return task.NewBoard([]task.Snapshot{
		cat(catFeatures, "Features", "a"), cat(catDocs, "Docs", "b"), cat(catOps, "Ops", "c"),
		{ID: "story-closed", Title: "Closed", Closed: true, Labels: []string{task.OrdPrefix + "a", task.CatPrefix + catDocs, task.AliasPrefix + "s1"}},
	})
}
