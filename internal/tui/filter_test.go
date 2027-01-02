package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/task"
)

// filterModel is a model over boards, wide enough for whole rows.
func filterModel(t *testing.T, boards ...*task.Board) *Model {
	t.Helper()
	if len(boards) == 0 {
		boards = []*task.Board{standardBoard(t)}
	}
	return sized(New(source(boards...), Options{}), 100, 20)
}

// typed sends s one key at a time.
func typed(m *Model, s string) {
	for _, r := range s {
		send(m, string(r))
	}
}

// taskRows is the ids of the drawn task rows.
func taskRows(m *Model) []string {
	var out []string
	for _, l := range m.lines {
		if l.TaskID != "" {
			out = append(out, l.TaskID)
		}
	}
	return out
}

func wantRows(t *testing.T, m *Model, ids ...string) {
	t.Helper()
	if got := taskRows(m); !slices.Equal(got, ids) {
		t.Errorf("rows %q, want %q", got, ids)
	}
}

func wantBadge(t *testing.T, m *Model, want string) {
	t.Helper()
	if got, _ := m.badge(); got != want {
		t.Errorf("badge %q, want %q", got, want)
	}
}

func TestSlashNarrowsAsTyped(t *testing.T) {
	t.Parallel()
	m := filterModel(t)
	send(m, "/")
	typed(m, "revo")
	wantRows(t, m, idAB1, idAE2, idAF9)
	if m.lines[0].TaskID != "" || len(m.lines) != 4 {
		t.Errorf("lines:\n%s", plainTree(m))
	}
	if got := statusRow(m); got != "[FILTER] revo" {
		t.Errorf("status row %q", got)
	}
	send(m, "enter")
	if m.mode != modeNormal || m.cursorLine().TaskID != idAF9 {
		t.Errorf("mode %v, cursor %+v", m.mode, m.cursorLine())
	}
	wantRows(t, m, idAB1, idAE2, idAF9)
	wantBadge(t, m, "[FILTER revo]")
}

func TestCtrlFOpensTheFilter(t *testing.T) {
	t.Parallel()
	m := filterModel(t)
	send(m, "ctrl+f")
	if got := statusRow(m); m.mode != modePrompt || got != "[FILTER]" {
		t.Errorf("mode %v, status row %q", m.mode, got)
	}
	typed(m, "revo")
	send(m, "ctrl+f", "ctrl+s", "ctrl+t", "ctrl+r") // no key of the table acts in a prompt
	if got := statusRow(m); got != "[FILTER] revo" {
		t.Errorf("status row %q", got)
	}
	wantRows(t, m, idAB1, idAE2, idAF9)
}

func TestFilterPromptNamesTheView(t *testing.T) {
	t.Parallel()
	m := filterModel(t, board(t, todoSpecs()...))
	send(m, "f4", "/")
	typed(m, "x")
	if got := statusRow(m); got != "[REVIEW] x" {
		t.Errorf("status row %q", got)
	}
}

// A plain space keeps the typed text off the highlighted marker; enter pulls
// the text into the highlight.
func TestFilterMarkerStandsApartInColour(t *testing.T) {
	t.Parallel()
	m := filterModel(t)
	m.opts.Color = true
	send(m, "/")
	typed(m, "revo")
	if got := ansi.Strip(m.statusBar()); !strings.HasPrefix(got, "   FILTER  revo") {
		t.Errorf("while typed: %q", got)
	}
	send(m, "enter")
	if got := ansi.Strip(m.statusBar()); !strings.HasPrefix(got, "   FILTER revo ") {
		t.Errorf("once kept: %q", got)
	}
}

func TestSlashPasteNarrows(t *testing.T) {
	t.Parallel()
	m := filterModel(t)
	send(m, "/")
	m.Update(tea.PasteMsg{Content: "lint"})
	wantRows(t, m, idCJ5)
}

func TestSlashEscRestores(t *testing.T) {
	t.Parallel()
	m := filterModel(t)
	cursorTo(t, m, idCJ5, "")
	send(m, "up", "h")
	cursorTo(t, m, idAE2, "")
	send(m, "space")
	if m.cursorLine().TaskID != idAF9 {
		t.Fatalf("cursor on %+v", m.cursorLine())
	}
	before := plainTree(m)
	send(m, "/")
	typed(m, "zzzz")
	if got := strings.TrimSpace(plainScreen(m)[0]); got != "No tasks match" {
		t.Errorf("empty tree says %q", got)
	}
	send(m, "esc")
	if got := plainTree(m); got != before {
		t.Errorf("tree after esc:\n%s\nwant:\n%s", got, before)
	}
	if m.mode != modeNormal || m.cursorLine().TaskID != idAF9 || !m.marked[idAE2] || m.msg != "" {
		t.Errorf("mode %v, cursor %+v, marks %v, msg %q", m.mode, m.cursorLine(), m.marked, m.msg)
	}
	wantBadge(t, m, "[1 MARKED]")
}

func TestSlashReopensWithTheText(t *testing.T) {
	t.Parallel()
	m := filterModel(t)
	send(m, "/")
	typed(m, "revo")
	send(m, "enter", "/")
	if got := statusRow(m); got != "[FILTER] revo" {
		t.Errorf("status row %q", got)
	}
	send(m, "ctrl+u", "enter")
	wantRows(t, m, idAB1, idAD7, idAE2, idAF9, idCJ5, idZZ1)
	wantBadge(t, m, "")
}

func TestReloadUnderThePrompt(t *testing.T) {
	t.Parallel()
	more := board(t, append(standardSpecs(), taskSpec{id: idCJ6, alias: "cj6", title: "Revolve", parent: idCJ5, ord: "a"})...)
	m := filterModel(t, standardBoard(t), more)
	send(m, "/")
	typed(m, "revo")
	m.Update(changedMsg{})
	wantRows(t, m, idAB1, idAE2, idAF9, idCJ5, idCJ6)
	if m.mode != modePrompt || statusRow(m) != "[FILTER] revo" {
		t.Errorf("mode %v, status row %q", m.mode, statusRow(m))
	}
}

func TestFilterKeepsRows(t *testing.T) {
	t.Parallel()
	specs := standardSpecs()
	specs[4].title = "Drop on logout"
	m := filterModel(t, standardBoard(t), board(t, specs...))
	send(m, "/")
	typed(m, "revo")
	send(m, "enter")
	m.Update(changedMsg{})
	wantRows(t, m, idAB1, idAE2, idAF9)
	send(m, "/")
	typed(m, "k")
	wantRows(t, m)
	send(m, "backspace", "backspace") // "rev": only the refs of nothing left
	if _, ok := drawn(m, idAF9); ok {
		t.Errorf("af9 stayed after the text changed:\n%s", plainTree(m))
	}
}

func TestCreateUnderAFilterIsShown(t *testing.T) {
	t.Parallel()
	more := board(t, append(standardSpecs(), taskSpec{id: idCJ6, alias: "cj6", title: "Other", parent: idAE2, ord: "b"})...)
	src := source(standardBoard(t), more)
	src.createdID = idCJ6
	m := sized(New(src, Options{}), 100, 20)
	send(m, "/")
	typed(m, "revo")
	send(m, "enter", "c")
	typed(m, "Other")
	send(m, "enter")
	wantRows(t, m, idAB1, idAE2, idAF9, idCJ6)
	if m.cursorLine().TaskID != idCJ6 {
		t.Errorf("cursor on %+v", m.cursorLine())
	}
}

func TestClosedTasksUnderAFilter(t *testing.T) {
	t.Parallel()
	m := filterModel(t)
	send(m, "/")
	typed(m, "design")
	send(m, "enter")
	wantRows(t, m)
	send(m, "A")
	wantRows(t, m, idAB1, idAC3)
	send(m, "A")
	wantRows(t, m)
}

func TestEscClearsTheFilterThenTheMarks(t *testing.T) {
	t.Parallel()
	m := filterModel(t)
	send(m, "/")
	typed(m, "revo")
	send(m, "enter", "space")
	wantBadge(t, m, "[FILTER revo · 1 MARKED]")
	send(m, "esc")
	wantBadge(t, m, "[1 MARKED]")
	wantRows(t, m, idAB1, idAD7, idAE2, idAF9, idCJ5, idZZ1)
	send(m, "esc")
	wantBadge(t, m, "")
}

func TestClearedFilterKeepsMarksInFoldedCategories(t *testing.T) {
	t.Parallel()
	m := filterModel(t)
	cursorTo(t, m, idCJ5, "")
	send(m, "up", "h", "/")
	typed(m, "lint")
	send(m, "enter", "space", "/", "ctrl+u")
	typed(m, "revo")
	send(m, "esc")
	if len(m.marked) != 1 || !m.marked[idCJ5] {
		t.Errorf("marks after esc in the prompt: %v", m.marked)
	}

	m = filterModel(t)
	cursorTo(t, m, idCJ5, "")
	send(m, "up", "h", "/")
	typed(m, "o")
	send(m, "enter")
	cursorTo(t, m, idCJ5, "")
	send(m, "space")
	cursorTo(t, m, idAF9, "")
	send(m, "space", "esc")
	wantBadge(t, m, "[2 MARKED]")
	wantRows(t, m, idAB1, idAD7, idAE2, idAF9, idCJ5, idZZ1)
}

func TestClearedFilterUnfoldsTheCursorsCategory(t *testing.T) {
	t.Parallel()
	m := filterModel(t)
	cursorTo(t, m, idCJ5, "")
	send(m, "up", "h", "home", "h")
	wantRows(t, m, idZZ1)
	send(m, "/")
	typed(m, "revo")
	send(m, "enter", "/", "ctrl+u", "enter")
	wantRows(t, m, idAB1, idAD7, idAE2, idAF9, idZZ1)
	if m.cursorLine().TaskID != idAF9 {
		t.Errorf("cursor on %+v", m.cursorLine())
	}

	// esc keeps the task, too; from a header nothing opens.
	send(m, "home", "h", "/")
	typed(m, "revo")
	send(m, "enter", "esc")
	wantRows(t, m, idAB1, idAD7, idAE2, idAF9, idZZ1)
	if m.cursorLine().TaskID != idAF9 {
		t.Errorf("cursor on %+v", m.cursorLine())
	}
	send(m, "home", "h", "/")
	typed(m, "revo")
	send(m, "enter", "home", "esc")
	wantRows(t, m, idZZ1)
	if m.cursor != 0 {
		t.Errorf("cursor on %+v", m.cursorLine())
	}
}

func TestFoldKeysUnderAFilter(t *testing.T) {
	t.Parallel()
	m := filterModel(t)
	send(m, "/")
	typed(m, "revo")
	send(m, "enter", "home", "h")
	if len(m.folded) != 0 || m.msg != filterOpensFolds {
		t.Errorf("folded %v, msg %q", m.folded, m.msg)
	}
}

func TestNewCategoryUnderAFilter(t *testing.T) {
	t.Parallel()
	src := source(standardBoard(t))
	src.newCategory = &task.Category{ID: "c1", Name: "infra"}
	m := sized(New(src, Options{}), 100, 20)
	send(m, "/")
	typed(m, "revo")
	send(m, "enter", "N")
	typed(m, "infra")
	send(m, "enter")
	if want := "infra is created; the filter hides it"; m.msg != want {
		t.Errorf("msg %q, want %q", m.msg, want)
	}
}

// todoSpecs is standardSpecs with af9 labelled todo and cj5 todo/ui.
func todoSpecs() []taskSpec {
	specs := standardSpecs()
	specs[4].labels = []string{"todo"}
	specs[5].labels = []string{"todo/ui"}
	return specs
}

func TestF2ShowsActive(t *testing.T) {
	t.Parallel()
	specs := standardSpecs()
	for i := range specs {
		specs[i].status = task.StatusPending
	}
	specs[2].status = task.StatusInReview   // ad7, under ab1
	specs[5].status = task.StatusInProgress // cj5
	m := filterModel(t, board(t, specs...))
	send(m, "f2")
	wantRows(t, m, idAB1, idAD7, idCJ5)
	if !m.lines[m.lineOf(idAB1)].Dim || m.lines[m.lineOf(idAD7)].Dim || m.lines[m.lineOf(idCJ5)].Dim {
		t.Errorf("only ab1 is to be dim:\n%s", plainTree(m))
	}
	wantBadge(t, m, "[ACTIVE]")
	send(m, "/")
	typed(m, "lint")
	send(m, "enter")
	wantRows(t, m, idCJ5)
	wantBadge(t, m, "[ACTIVE lint]")
	send(m, "f2", "esc", "f2", "f2")
	wantBadge(t, m, "")
}

func TestF3ShowsTodo(t *testing.T) {
	t.Parallel()
	m := filterModel(t, board(t, todoSpecs()...))
	send(m, "f3")
	wantRows(t, m, idAB1, idAE2, idAF9, idCJ5)
	wantBadge(t, m, "[TODO]")
	send(m, "f3")
	wantRows(t, m, idAB1, idAD7, idAE2, idAF9, idCJ5, idZZ1)
	wantBadge(t, m, "")
}

func TestF4ShowsReview(t *testing.T) {
	t.Parallel()
	m := filterModel(t, board(t, todoSpecs()...))
	send(m, "f3", "f4")
	wantRows(t, m, idAB1, idAD7)
	wantBadge(t, m, "[REVIEW]")
}

func TestCtrlKeysSwitchTheViews(t *testing.T) {
	t.Parallel()
	m := filterModel(t, board(t, todoSpecs()...))
	send(m, "ctrl+s")
	wantBadge(t, m, "[ACTIVE]")
	send(m, "ctrl+t")
	wantBadge(t, m, "[TODO]")
	send(m, "ctrl+r")
	wantBadge(t, m, "[REVIEW]")
	send(m, "f4")
	wantBadge(t, m, "")
}

func TestTextNarrowsAView(t *testing.T) {
	t.Parallel()
	m := filterModel(t, board(t, todoSpecs()...))
	send(m, "f3", "/")
	typed(m, "revo")
	send(m, "enter")
	wantRows(t, m, idAB1, idAE2, idAF9)
	wantBadge(t, m, "[TODO revo]")
	send(m, "/", "esc")
	wantRows(t, m, idAB1, idAE2, idAF9, idCJ5)
	send(m, "/")
	typed(m, "revo")
	send(m, "enter", "esc")
	wantRows(t, m, idAB1, idAD7, idAE2, idAF9, idCJ5, idZZ1)
}

func TestReviewedRowStaysUnderF4(t *testing.T) {
	t.Parallel()
	specs := standardSpecs()
	specs[2].status = task.StatusDone
	m := filterModel(t, standardBoard(t), board(t, specs...))
	send(m, "f4")
	cursorTo(t, m, idAD7, "")
	send(m, "d")
	wantRows(t, m, idAB1, idAD7)
	if l := m.lines[m.lineOf(idAD7)]; l.Dim || !strings.Contains(l.Text, "[x]") {
		t.Errorf("ad7 drawn as %+v", l)
	}
	send(m, "f4", "f4")
	wantRows(t, m)
}

func TestLeavingAnEmptyViewReturnsHome(t *testing.T) {
	t.Parallel()
	m := filterModel(t)
	cursorTo(t, m, idCJ5, "")
	send(m, "f3")
	if got := strings.TrimSpace(plainScreen(m)[0]); got != noMatch {
		t.Errorf("empty tree says %q", got)
	}
	send(m, "f3")
	if m.cursorLine().TaskID != idCJ5 {
		t.Errorf("cursor on %+v", m.cursorLine())
	}
}

// tagSpecs is standardSpecs with labels: ae2 plan, af9 plan and ui,
// cj5 prepare, zz1 todo/ui, and past on ac3, which is done.
func tagSpecs() []taskSpec {
	specs := standardSpecs()
	specs[1].labels = []string{"past"}
	specs[3].labels = []string{"plan"}
	specs[4].labels = []string{"plan", "ui"}
	specs[5].labels = []string{"prepare"}
	specs[6].labels = []string{"todo/ui"}
	return specs
}

func TestTagNarrows(t *testing.T) {
	t.Parallel()
	m := filterModel(t, board(t, tagSpecs()...))
	send(m, "/")
	typed(m, "#")
	wantRows(t, m, idAB1, idAE2, idAF9, idCJ5, idZZ1)
	typed(m, "pl")
	wantRows(t, m, idAB1, idAE2, idAF9)
	typed(m, " logout")
	wantRows(t, m, idAB1, idAE2, idAF9) // ae2 is now only af9's dimmed ancestor
	send(m, "enter")
	wantBadge(t, m, "[FILTER #pl logout]")
	if m.cursorLine().TaskID != idAF9 {
		t.Errorf("cursor on %+v", m.cursorLine())
	}
}
