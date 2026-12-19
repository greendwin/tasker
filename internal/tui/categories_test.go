package tui

import (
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
	if got := strings.TrimRight(plainScreen(m)[19], " "); got != "new category:" {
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
	if m.prompt == nil || m.prompt.label != "rename category: " || m.prompt.line.String() != "Features" {
		t.Fatalf("prompt = %+v", m.prompt)
	}
	send(m, "backspace", "backspace", "enter")
	wantCalls(t, src, `RenameCategory `+catFeatures+` "Featur"`)
}

func TestEditOnStoryStillEditsTitle(t *testing.T) {
	src := source(catBoard(t, false, [2]string{catFeatures, "Features"}))
	m := sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, "story-a", "")
	send(m, "e")
	if m.prompt == nil || m.prompt.label != "title: " {
		t.Fatalf("prompt = %+v", m.prompt)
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
