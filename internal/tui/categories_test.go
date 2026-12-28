package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

var (
	catFeatures = strings.Repeat("a", 64)
	catOps      = strings.Repeat("b", 64)
	catDocs     = strings.Repeat("c", 64)
)

type errString string

func (e errString) Error() string { return string(e) }

// catBoard builds a board with real categories, given as {id, name} in
// order, and one story per category ("story-a", "story-b", ...) plus, when
// loose is set, an uncategorised "story-loose". A name starting with "-"
// makes a category with no story.
func catBoard(t *testing.T, loose bool, cats ...[2]string) *task.Board {
	t.Helper()
	var snaps []task.Snapshot
	ord := byte('a')
	for _, c := range cats {
		snaps = append(snaps, task.Snapshot{ID: c[0], Title: strings.TrimPrefix(c[1], "-"),
			Labels: []string{"t:kind:category", "t:ord:" + string(ord)}})
		if !strings.HasPrefix(c[1], "-") {
			snaps = append(snaps, task.Snapshot{ID: "story-" + string(ord), Title: "Story " + string(ord),
				Labels: []string{"t:ord:" + string(ord), task.CatPrefix + c[0], task.AliasPrefix + "s" + string(rune('0'+ord-'a'))}})
		}
		ord++
	}
	if loose {
		snaps = append(snaps, task.Snapshot{ID: "story-loose", Title: "Loose", Labels: []string{"t:ord:z", task.AliasPrefix + "l1"}})
	}
	b := task.NewBoard(snaps)
	if len(b.Repairs) != 0 {
		t.Fatalf("repairs: %v", b.Repairs)
	}
	return b
}

func TestNewCategoryKey(t *testing.T) {
	b1 := catBoard(t, false, [2]string{catFeatures, "Features"}, [2]string{catOps, "Ops"})
	b2 := catBoard(t, false, [2]string{catFeatures, "Features"}, [2]string{catOps, "Ops"}, [2]string{catDocs, "-Docs"})
	src := source(b1, b2)
	src.newCategory = b2.CategoryByID[catDocs]
	m := sized(New(src, Options{}), 80, 20)
	send(m, "N")
	if got := statusRow(m); got != "new category:" {
		t.Fatalf("prompt = %q", got)
	}
	send(m, "D", "o", "c", "s", "enter")
	wantCalls(t, src, `NewCategory "Docs"`)
	if l := m.cursorLine(); l.TaskID != "" || l.Cat != catDocs {
		t.Errorf("cursor on %+v", l)
	}
}

func TestNewCategoryErrorShowsInStatusBar(t *testing.T) {
	src := source(catBoard(t, false, [2]string{catFeatures, "Features"}))
	src.writeErr = errString(`tasker: category "x" already exists`)
	m := sized(New(src, Options{}), 80, 20)
	send(m, "N", "x", "enter")
	if !m.msgWarn || m.msg != `category "x" already exists` {
		t.Errorf("msg = %q warn=%v", m.msg, m.msgWarn)
	}
}

func TestRenameCategoryOnHeader(t *testing.T) {
	src := source(catBoard(t, false, [2]string{catFeatures, "Features"}, [2]string{catOps, "Ops"}))
	m := sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, "", catFeatures)
	send(m, "e")
	if m.edit == nil || m.edit.cat != catFeatures || m.edit.line.String() != "Features" {
		t.Fatalf("edit = %+v", m.edit)
	}
	send(m, "backspace", "backspace", "enter")
	wantCalls(t, src, `RenameCategory `+catFeatures+` "Featur"`)
}

func TestEditOnStoryStillEditsTitle(t *testing.T) {
	src := source(catBoard(t, false, [2]string{catFeatures, "Features"}))
	m := sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, "story-a", "")
	send(m, "e")
	if m.edit == nil || m.edit.id != "story-a" {
		t.Fatalf("edit = %+v", m.edit)
	}
}

func TestReorderCategoryWithJ(t *testing.T) {
	src := source(catBoard(t, false, [2]string{catFeatures, "Features"}, [2]string{catOps, "Ops"}))
	m := sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, "", catFeatures)
	send(m, "J")
	wantCalls(t, src, "OrderCategories "+catOps+" ["+catFeatures+"]")
	if l := m.cursorLine(); l.TaskID != "" || l.Cat != catFeatures {
		t.Errorf("cursor on %+v", l)
	}
}

func TestReorderCategoryWithK(t *testing.T) {
	cats := [][2]string{{catFeatures, "Features"}, {catOps, "Ops"}, {catDocs, "Docs"}}
	run := func(on string, want ...string) {
		t.Helper()
		src := source(catBoard(t, false, cats...))
		m := sized(New(src, Options{}), 80, 20)
		cursorTo(t, m, "", on)
		send(m, "K")
		wantCalls(t, src, want...)
	}
	run(catDocs, "OrderCategories "+catFeatures+" ["+catDocs+"]")
	run(catOps, "OrderCategoriesFront ["+catOps+"]")
	run(catFeatures)
}

func TestReorderSkipsUncategorized(t *testing.T) {
	src := source(catBoard(t, true, [2]string{catFeatures, "Features"}, [2]string{catOps, "Ops"}))
	m := sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, "", catOps)
	send(m, "J")
	wantCalls(t, src)
	cursorTo(t, m, "", "")
	send(m, "J", "K")
	wantCalls(t, src)
}

func TestHashUnknownCategoryShowsError(t *testing.T) {
	src := source(catBoard(t, false, [2]string{catFeatures, "Features"}))
	src.writeErr = errString(`tasker: no category "nope" (create it with: tasker cat new <name>)`)
	m := sized(New(src, Options{Color: true}), 80, 20)
	cursorTo(t, m, "story-a", "")
	send(m, "#", "ctrl+u", "n", "o", "p", "e", "enter")
	wantCalls(t, src, `MoveToCategory story-a "nope"`)
	if !m.msgWarn || m.msg != `no category "nope" (create it with: tasker cat new <name>)` {
		t.Errorf("msg = %q warn=%v", m.msg, m.msgWarn)
	}
}

func TestHashEmptyUngroups(t *testing.T) {
	src := source(catBoard(t, false, [2]string{catFeatures, "Features"}))
	m := sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, "story-a", "")
	send(m, "#")
	if got := m.prompt.line.String(); got != "Features" {
		t.Errorf("prefill = %q", got)
	}
	send(m, "ctrl+u", "enter")
	wantCalls(t, src, `MoveToCategory story-a ""`)
}

func TestBlankRowBetweenGroupsIsNotACursorStop(t *testing.T) {
	src := source(catBoard(t, true, [2]string{catFeatures, "Features"}, [2]string{catOps, "Ops"}))
	m := sized(New(src, Options{}), 80, 20)
	scr := plainScreen(m)
	for i, want := range []string{"Features", "Story a", "", "Ops", "Story b", "", "(uncategorized)", "Loose"} {
		got := strings.TrimSpace(scr[i])
		if (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("row %d = %q, want %q", i, got, want)
		}
	}
	if len(m.lines) != 6 {
		t.Errorf("lines = %d, want 6 cursor stops", len(m.lines))
	}
	cursorTo(t, m, "story-a", "")
	send(m, "j")
	if l := m.cursorLine(); l.TaskID != "" || l.Cat != catOps {
		t.Errorf("j landed on %+v", l)
	}
	send(m, "k")
	if m.cursorLine().TaskID != "story-a" {
		t.Errorf("k did not return to story-a")
	}
}

func TestScrollCountsBlankRows(t *testing.T) {
	src := source(catBoard(t, true, [2]string{catFeatures, "Features"}, [2]string{catOps, "Ops"}))
	// Display rows: 0 Features, 1 story, 2 blank, 3 Ops, 4 story, 5 blank,
	// 6 uncategorized, 7 Loose. Four tree rows.
	m := sized(New(src, Options{}), 80, 5)
	send(m, "G")
	if m.top != 4 {
		t.Errorf("top = %d, want 4", m.top)
	}
	if scr := plainScreen(m); !strings.Contains(scr[3], "Loose") {
		t.Errorf("cursor row not visible:\n%s", strings.Join(scr, "\n"))
	}
	send(m, "g")
	if m.top != 0 {
		t.Errorf("top = %d after home", m.top)
	}
}

func TestEmptyCategoryAlwaysShown(t *testing.T) {
	src := source(catBoard(t, false, [2]string{catFeatures, "Features"}, [2]string{catOps, "-Ops"}))
	m := sized(New(src, Options{}), 80, 20)
	for _, row := range plainScreen(m) {
		if strings.Contains(row, "Ops") && strings.Contains(row, "empty") {
			return
		}
	}
	t.Errorf("empty category not shown:\n%s", strings.Join(plainScreen(m), "\n"))
}

// h8: category actions on the (uncategorized) group say why they do nothing.
func TestCategoryActionsOnUncategorizedSayWhy(t *testing.T) {
	for _, key := range []string{"e", "J", "K"} {
		src := source(standardBoard(t))
		m := sized(New(src, Options{}), 80, 14)
		cursorTo(t, m, "", "")
		send(m, key)
		if m.mode != modeNormal {
			t.Errorf("%s opened a prompt", key)
		}
		wantCalls(t, src)
		if m.msg != "(uncategorized) is not a category" || !m.msgWarn {
			t.Errorf("%s: status = %q warn=%t", key, m.msg, m.msgWarn)
		}
	}
}

func TestFoldedEmptyHeaderStaysAnEmptyHeader(t *testing.T) {
	t.Parallel()
	src := source(catBoard(t, false, [2]string{catFeatures, "Features"}, [2]string{catOps, "-Ops"}))
	m := sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, "", catOps)
	send(m, "left")
	if !m.folded[catOps] {
		t.Fatalf("Ops did not fold: %v", m.folded)
	}
	if l := m.cursorLine(); l.TaskID != "" || l.Cat != catOps {
		t.Errorf("cursor on %+v, want the folded header", l)
	}
	var row string
	for _, r := range plainScreen(m) {
		if strings.Contains(r, "Ops") {
			row = strings.TrimSpace(r)
		}
	}
	if !strings.HasPrefix(row, "▸ Ops") || !strings.HasSuffix(row, "empty") || strings.Contains(row, "stor") {
		t.Errorf("folded empty header = %q", row)
	}
	send(m, "up", "down")
	if l := m.cursorLine(); l.Cat != catOps || l.TaskID != "" {
		t.Errorf("cursor on %+v after up/down, want Ops", l)
	}
	send(m, "right")
	if m.folded[catOps] {
		t.Error("Ops still folded")
	}
}

// catDone holds one closed story, catFeatures an open one and catOps none.
func doneCategoryBoard(t *testing.T, more ...task.Snapshot) *task.Board {
	t.Helper()
	b := task.NewBoard(append([]task.Snapshot{
		{ID: catDone, Title: "Done milestone", Labels: []string{"t:kind:category", "t:ord:a"}},
		{ID: catFeatures, Title: "Features", Labels: []string{"t:kind:category", "t:ord:b"}},
		{ID: catOps, Title: "Ops", Labels: []string{"t:kind:category", "t:ord:c"}},
		{ID: "story-a", Title: "Old story", Closed: true,
			Labels: []string{"t:ord:a", task.CatPrefix + catDone, task.AliasPrefix + "s0"}},
		{ID: "story-b", Title: "Story b",
			Labels: []string{"t:ord:b", task.CatPrefix + catFeatures, task.AliasPrefix + "s1"}},
	}, more...))
	if len(b.Repairs) != 0 {
		t.Fatalf("repairs: %v", b.Repairs)
	}
	return b
}

const catDone = "category-done"

// headers is the headers on screen, in order.
func headers(m *Model) []string {
	var out []string
	for _, l := range m.plain {
		if l.TaskID == "" {
			out = append(out, strings.Join(strings.Fields(l.Text), " "))
		}
	}
	return out
}

func TestCategoryWithOnlyClosedStoriesIsHidden(t *testing.T) {
	t.Parallel()
	wantHeaders := func(t *testing.T, m *Model, want ...string) {
		t.Helper()
		if got := headers(m); !slices.Equal(got, want) {
			t.Errorf("headers = %q, want %q", got, want)
		}
	}
	src := watched(doneCategoryBoard(t), doneCategoryBoard(t, task.Snapshot{ID: "story-c", Title: "New story",
		Labels: []string{"t:ord:c", task.CatPrefix + catDone, task.AliasPrefix + "s2"}}))
	m := sized(New(src, Options{}), 80, 12)
	wantHeaders(t, m, "▾ Features", "▾ Ops empty")
	send(m, "A")
	wantHeaders(t, m, "▾ Done milestone", "▾ Features", "▾ Ops empty")
	send(m, "A")
	wantHeaders(t, m, "▾ Features", "▾ Ops empty")
	m.Update(changedMsg{})
	wantHeaders(t, m, "▾ Done milestone", "▾ Features", "▾ Ops empty")
}

// Its last story closed in this session keeps its row, and so its category.
func TestCategoryStaysWhenItsLastStoryCloses(t *testing.T) {
	t.Parallel()
	closed := task.NewBoard([]task.Snapshot{
		{ID: catFeatures, Title: "Features", Labels: []string{"t:kind:category", "t:ord:b"}},
		{ID: "story-b", Title: "Story b", Closed: true,
			Labels: []string{"t:ord:b", task.CatPrefix + catFeatures, task.AliasPrefix + "s1"}},
	})
	m := sized(New(watched(doneCategoryBoard(t), closed), Options{}), 80, 12)
	m.Update(changedMsg{})
	if got := headers(m); len(m.lines) != 2 || !slices.Equal(got, []string{"▾ Features"}) {
		t.Errorf("headers = %q over %d lines, want Features and its story", got, len(m.lines))
	}
}

func TestNewCategoryWhileTheCursorCategoryIsFolded(t *testing.T) {
	t.Parallel()
	b1 := catBoard(t, false, [2]string{catFeatures, "Features"}, [2]string{catOps, "Ops"})
	b2 := catBoard(t, false, [2]string{catFeatures, "Features"}, [2]string{catOps, "Ops"}, [2]string{catDocs, "-Docs"})
	src := source(b1, b2)
	src.newCategory = b2.CategoryByID[catDocs]
	m := sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, "", catFeatures)
	send(m, "left")
	if !m.folded[catFeatures] {
		t.Fatal("Features did not fold")
	}
	send(m, "N", "D", "o", "c", "s", "enter")
	wantCalls(t, src, `NewCategory "Docs"`)
	if l := m.cursorLine(); l.TaskID != "" || l.Cat != catDocs {
		t.Errorf("cursor on %+v, want the new category", l)
	}
	if !m.folded[catFeatures] {
		t.Error("Features unfolded by the new category")
	}
}
