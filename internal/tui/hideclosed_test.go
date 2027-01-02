package tui

import (
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

// closedRig is a syncRig whose af9 closed after it was drawn open, and whose
// ad7 closes at the next reload.
func closedRig(t *testing.T) *syncRig {
	t.Helper()
	first := map[string]task.Status{idAF9: task.StatusDone}
	second := map[string]task.Status{idAF9: task.StatusDone, idAD7: task.StatusDone}
	r := newSyncRig(t)
	r.src = source(standardBoard(t), board(t, specsWith(first)...), board(t, specsWith(second)...))
	r.Model = sized(New(r.src, r.opts), 120, 20)
	r.Update(changedMsg{})
	wantDrawn(t, r.Model, "the reload", idAF9, true)
	return r
}

func TestChangingTheViewHidesClosedTasks(t *testing.T) {
	t.Parallel()
	for name, keys := range map[string][]string{
		"a view":             {"f4"},
		"a view and its key": {"f4", "f4"},
		"a view and esc":     {"f4", "esc"},
		"a text and esc":     {"/", "r", "enter", "esc"},
		"from view to view":  {"f2", "f4", "f4"},
		"ctrl key and esc":   {"ctrl+s", "esc"},
	} {
		r := closedRig(t)
		send(r.Model, keys...)
		wantDrawn(t, r.Model, name, idAF9, false)
	}
}

func TestTypingAFilterKeepsClosedTasks(t *testing.T) {
	t.Parallel()
	r := closedRig(t)
	send(r.Model, "/", "r", "esc")
	wantDrawn(t, r.Model, "a text given up", idAF9, true)
}

func TestChangingTheViewKeepsWhatAShows(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"a", "A"} {
		r := closedRig(t)
		cursorTo(t, r.Model, idAB1, "")
		send(r.Model, k, "f4", "esc")
		wantDrawn(t, r.Model, k, idAF9, true)
		wantDrawn(t, r.Model, k, idAC3, true)
	}
}

// A task finished under a filter is hidden by esc, and the cursor goes back to
// where it was before the filter.
func TestEscReturnsToTheOldPlaceWhenTheTaskIsHidden(t *testing.T) {
	t.Parallel()
	specs := standardSpecs()
	for i := range specs {
		if specs[i].id == idCJ5 {
			specs[i].status = task.StatusDone
		}
	}
	m := filterModel(t, standardBoard(t), board(t, specs...))
	cursorTo(t, m, idCJ5, "")
	send(m, "up", "h") // folds the category of cj5
	cursorTo(t, m, idAE2, "")
	send(m, "/")
	typed(m, "lint")
	send(m, "enter", "d")
	wantRows(t, m, idCJ5)
	send(m, "esc")
	wantDrawn(t, m, "esc", idCJ5, false)
	if m.cursorLine().TaskID != idAE2 {
		t.Errorf("cursor on %+v", m.cursorLine())
	}
	if len(m.folded) != 1 {
		t.Errorf("folded %v: the category of a hidden task was opened", m.folded)
	}
}

func TestSyncHidesWhatWasClosedBeforeIt(t *testing.T) {
	t.Parallel()
	for name, reloadFirst := range map[string]bool{"reload first": true, "result first": false} {
		r := closedRig(t)
		send(r.Model, "f5")
		wantDrawn(t, r.Model, "F5, not finished", idAF9, true)
		if reloadFirst {
			r.Update(changedMsg{})
			r.finish(SyncResult{Text: "ran"})
		} else {
			r.finish(SyncResult{Text: "ran"})
			r.Update(changedMsg{})
		}
		wantDrawn(t, r.Model, name, idAF9, false)
		wantDrawn(t, r.Model, name, idAD7, true) // closed meanwhile
	}
}

func TestSyncKeepsATaskReopenedMeanwhile(t *testing.T) {
	t.Parallel()
	done := board(t, specsWith(map[string]task.Status{idAF9: task.StatusDone})...)
	r := newSyncRig(t)
	r.src = source(standardBoard(t), done, standardBoard(t), done)
	r.Model = sized(New(r.src, r.opts), 120, 20)
	r.Update(changedMsg{})
	send(r.Model, "f5")
	r.Update(changedMsg{})
	r.finish(SyncResult{Text: "ran"})
	r.Update(changedMsg{})
	wantDrawn(t, r.Model, "closing it again", idAF9, true)
}

func TestSyncHidesNothingUnderAnOpenEdit(t *testing.T) {
	t.Parallel()
	r := closedRig(t)
	cursorTo(t, r.Model, idAF9, "")
	send(r.Model, "f5", "enter")
	typed(r.Model, "x")
	r.finish(SyncResult{Text: "ran"})
	if r.mode != modeEdit {
		t.Fatalf("mode %v: the edit was dropped", r.mode)
	}
	wantDrawn(t, r.Model, "the sync, while editing", idAF9, true)
	send(r.Model, "esc", "esc")
	wantDrawn(t, r.Model, "the edit", idAF9, false)
}

func TestSyncLeavesWhatAShows(t *testing.T) {
	t.Parallel()
	r := closedRig(t)
	cursorTo(t, r.Model, idAB1, "")
	send(r.Model, "a", "f5")
	r.finish(SyncResult{Text: "ran"})
	wantDrawn(t, r.Model, "the sync", idAF9, true)
}
