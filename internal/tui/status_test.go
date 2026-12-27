package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

// A batch whose write fails after part of it landed shows the part that
// landed, keeps every mark for a retry, and shows the error.
func TestBatchFailingPartWayShowsWhatLandedAndKeepsMarks(t *testing.T) {
	landed := standardSpecs()
	for i := range landed {
		if landed[i].id == idCJ5 {
			landed[i].status = task.StatusInProgress
		}
	}
	src := source(standardBoard(t), board(t, landed...))
	src.writeErr = errors.New("tasker: disk full")
	src.landedOnFail = true
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idCJ5, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "space", "s")
	if len(src.calls) != 1 {
		t.Fatalf("calls = %q", src.calls)
	}
	rows := plainScreen(m)
	var lint string
	for _, r := range rows {
		if strings.Contains(r, "Lint config") {
			lint = r
		}
	}
	if !strings.Contains(lint, "[~]") {
		t.Errorf("the write that landed is not shown: %q", lint)
	}
	if !strings.Contains(rows[len(rows)-1], "disk full") {
		t.Errorf("status row = %q", rows[len(rows)-1])
	}
	if !m.marked[idCJ5] || !m.marked[idZZ1] {
		t.Errorf("marks = %v", m.marked)
	}
}

func wantCalls(t *testing.T, src *fakeSource, want ...string) {
	t.Helper()
	if strings.Join(src.calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls = %q, want %q", src.calls, want)
	}
}

func statusRow(m *Model) string {
	s := plainScreen(m)
	return strings.TrimRight(s[len(s)-1], " ")
}

func TestStatusKeysCallSetStatuses(t *testing.T) {
	for key, status := range map[string]string{"s": "in-progress", "S": "in-review", "R": "pending", "x": "cancelled"} {
		src := source(standardBoard(t))
		m := sized(New(src, Options{}), 80, 12)
		cursorTo(t, m, idAE2, "")
		if key == "R" {
			cursorTo(t, m, idAD7, "")
		}
		send(m, key)
		// ae2 has an open subtask, so x and S ask first; the others write at once.
		if key == "x" || key == "S" {
			send(m, "y")
			wantCalls(t, src, "SetStatuses ["+idAE2+"] "+status+" force=true")
			continue
		}
		id := idAE2
		if key == "R" {
			id = idAD7
		}
		wantCalls(t, src, "SetStatuses ["+id+"] "+status+" force=false")
	}
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idZZ1, "")
	send(m, "d")
	wantCalls(t, src, "SetStatuses ["+idZZ1+"] done force=false")
}

func TestReviewOnAParentAsksForItsOpenSubtasks(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAE2, "")
	send(m, "S")
	wantCalls(t, src)
	if got := statusRow(m); got != "move 1 open subtask to review too? y/n" {
		t.Errorf("status row = %q", got)
	}
	send(m, "y")
	wantCalls(t, src, "SetStatuses ["+idAE2+"] in-review force=true")
}

// A descendant already in review is open work for a close, so closing asks
// about it, but it is no obstacle to review, so reviewing does not ask.
func TestInReviewDescendantCountsForCloseButNotForReview(t *testing.T) {
	src := source(board(t,
		taskSpec{id: idAB1, alias: "ab1", title: "Build authentication", ord: "a", cat: "backend", status: task.StatusInProgress},
		taskSpec{id: idAD7, alias: "ad7", title: "Implement JWT tokens", parent: idAB1, ord: "a", status: task.StatusInReview},
	))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "d")
	wantCalls(t, src)
	if got := statusRow(m); got != "close 1 unfinished subtask too? y/n" {
		t.Errorf("status row = %q", got)
	}
	send(m, "n")
	send(m, "S")
	if m.mode != modeNormal {
		t.Fatalf("review asked: %q", statusRow(m))
	}
	wantCalls(t, src, "SetStatuses ["+idAB1+"] in-review force=false")
}

func TestMarkedParentAndChildCloseWithoutAsking(t *testing.T) {
	for _, order := range [][]string{{idAE2, idAF9}, {idAF9, idAE2}} {
		src := source(standardBoard(t))
		m := sized(New(src, Options{}), 80, 12)
		for _, id := range order {
			cursorTo(t, m, id, "")
			send(m, "space")
		}
		send(m, "d")
		if m.mode != modeNormal {
			t.Fatalf("order %v: asked to confirm", order)
		}
		wantCalls(t, src, "SetStatuses ["+idAE2+" "+idAF9+"] done force=false")
		if len(m.marked) != 0 {
			t.Errorf("order %v: marks kept: %v", order, m.marked)
		}
	}
}

func TestStatusAppliesToTheMarkedSetInTreeOrder(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idZZ1, "")
	send(m, "space")
	cursorTo(t, m, idCJ5, "")
	send(m, "space", "s")
	wantCalls(t, src, "SetStatuses ["+idCJ5+" "+idZZ1+"] in-progress force=false")
	if len(m.marked) != 0 {
		t.Errorf("marks kept: %v", m.marked)
	}
}

func TestDoneWithOpenSubtasksAsksOnce(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "space", "d")
	wantCalls(t, src)
	if got := statusRow(m); got != "close 3 unfinished subtasks too? y/n" {
		t.Errorf("status row = %q", got)
	}
	send(m, "n")
	wantCalls(t, src)
	if m.mode != modeNormal || len(m.marked) != 2 {
		t.Errorf("after n: mode %v, marks %v", m.mode, m.marked)
	}
	send(m, "d", "y")
	wantCalls(t, src, "SetStatuses ["+idAB1+" "+idZZ1+"] done force=true")
}

func TestOpenSubtasksThatAreTargetsDoNotCount(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAE2, "")
	send(m, "space")
	cursorTo(t, m, idAF9, "")
	send(m, "space", "x")
	if m.mode != modeNormal {
		t.Fatal("asked to confirm")
	}
	// Every open descendant is a target, so the batch closes them all in one
	// call, which needs no force.
	wantCalls(t, src, "SetStatuses ["+idAE2+" "+idAF9+"] cancelled force=false")
	if strings.Contains(statusRow(m), "force") {
		t.Errorf("status row = %q", statusRow(m))
	}
}

func TestClosingAParentWithAllItsOpenSubtasksMarkedSucceeds(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "space")
	cursorTo(t, m, idAD7, "")
	send(m, "space", "space", "space", "d")
	if m.mode != modeNormal {
		t.Fatal("asked to confirm")
	}
	wantCalls(t, src, "SetStatuses ["+idAB1+" "+idAD7+" "+idAE2+" "+idAF9+"] done force=false")
	if len(m.marked) != 0 {
		t.Errorf("marks kept: %v", m.marked)
	}
}

func TestNonClosingStatusNeverForces(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAE2, "")
	send(m, "space", "space", "R")
	wantCalls(t, src, "SetStatuses ["+idAE2+" "+idAF9+"] pending force=false")
}

func TestConfirmSwallowsOtherKeys(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "d")
	if m.mode != modeConfirm {
		t.Fatal("no confirm")
	}
	if cmd := send(m, "q"); cmd != nil {
		t.Error("q quit from the confirm")
	}
	wantCalls(t, src)
	if m.mode != modeNormal {
		t.Error("q did not cancel")
	}
}

func TestConfirmRowFitsTheWidth(t *testing.T) {
	m := sized(New(source(standardBoard(t)), Options{}), 12, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "d")
	if w := len([]rune(statusRow(m))); w > 12 {
		t.Errorf("status row is %d wide", w)
	}
}

func TestStatusOnAHeaderWithNoMarksDoesNothing(t *testing.T) {
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, "", "legacy:backend")
	send(m, "s", "d", "x", "S", "R")
	wantCalls(t, src)
	if m.mode != modeNormal {
		t.Error("confirm opened on a header")
	}
}

func TestFailedBatchShowsTheErrorAndKeepsMarks(t *testing.T) {
	src := source(standardBoard(t))
	src.writeErr = errors.New("tasker: disk full")
	m := sized(New(src, Options{Color: true}), 80, 12)
	cursorTo(t, m, idCJ5, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "space", "s")
	if len(src.calls) != 1 {
		t.Fatalf("calls = %q", src.calls)
	}
	if row := plainScreen(m); !strings.Contains(row[len(row)-1], "disk full") || strings.Contains(row[len(row)-1], "tasker:") {
		t.Errorf("status row = %q", row[len(row)-1])
	}
	if !strings.Contains(m.screen(), m.styles().Warn("disk full")) {
		t.Error("error not in warn style")
	}
	if !m.marked[idCJ5] || !m.marked[idZZ1] {
		t.Errorf("marks = %v", m.marked)
	}
}

// A status key's result depends on the key and the status on screen alone:
// every cell, under every previous status the history can hold.
func TestStatusKeyTable(t *testing.T) {
	t.Parallel()
	const p, s, r, d, x = task.StatusPending, task.StatusInProgress, task.StatusInReview, task.StatusDone, task.StatusCancelled
	names := map[task.Status]string{p: "pending", s: "in-progress", r: "in-review", d: "done", x: "cancelled"}
	for key, sets := range map[string]task.Status{"s": s, "S": r, "d": d, "x": x, "R": p} {
		for cur := range names {
			for prev := range names {
				want := sets
				if cur == sets {
					want = p
				}
				src := source(board(t, taskSpec{id: idAB1, alias: "ab1", title: "T", ord: "a", status: cur, prev: prev}))
				m := sized(New(src, Options{}), 80, 12)
				send(m, "A")
				cursorTo(t, m, idAB1, "")
				send(m, key)
				if key == "R" && cur == p {
					wantCalls(t, src)
					continue
				}
				wantCalls(t, src, "SetStatuses ["+idAB1+"] "+names[want]+" force=false")
			}
		}
	}
}

// The parent is in review: board repairs a done one over open work.
func TestResettingAParentDoesNotAsk(t *testing.T) {
	t.Parallel()
	src := source(board(t,
		taskSpec{id: idAB1, alias: "ab1", title: "T", ord: "a", status: task.StatusInReview, prev: task.StatusDone},
		taskSpec{id: idAC3, alias: "ac3", title: "S", parent: idAB1, ord: "a", status: task.StatusInReview},
	))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "S")
	if m.mode != modeNormal {
		t.Fatalf("asked: %q", statusRow(m))
	}
	wantCalls(t, src, "SetStatuses ["+idAB1+"] pending force=false")
}

func TestResetOnPendingWithNoHistoryWritesNothing(t *testing.T) {
	t.Parallel()
	src := source(board(t, taskSpec{id: idAB1, alias: "ab1", title: "T", ord: "a", status: task.StatusPending}))
	m := sized(New(src, Options{}), 80, 12)
	send(m, "R")
	wantCalls(t, src)
	if m.msg != "" || m.mode != modeNormal {
		t.Errorf("msg %q mode %v", m.msg, m.mode)
	}
}

func TestMarkedStatusKeysOnlySet(t *testing.T) {
	t.Parallel()
	src := source(board(t,
		taskSpec{id: idAB1, alias: "ab1", title: "A", ord: "a", status: task.StatusInProgress, prev: task.StatusInReview},
		taskSpec{id: idCJ5, alias: "cj5", title: "B", ord: "b", status: task.StatusInProgress, prev: task.StatusInReview},
	))
	m := sized(New(src, Options{}), 80, 12)
	send(m, "space", "space", "s")
	wantCalls(t, src, "SetStatuses ["+idAB1+" "+idCJ5+"] in-progress force=false")
}

func TestRIsUnbound(t *testing.T) {
	t.Parallel()
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAE2, "") // has an open subtask: a review would ask
	send(m, "r")
	send(m, "space", "r")
	wantCalls(t, src)
	if m.mode != modeNormal || !m.marked[idAE2] {
		t.Errorf("mode %v, marks %v", m.mode, m.marked)
	}
}

func TestShiftedSReviews(t *testing.T) {
	t.Parallel()
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idZZ1, "")
	shiftDown(m)
	sendShifted(m, "S")
	wantCalls(t, src, "SetStatuses ["+idZZ1+"] in-review force=false")
}

func TestOIsUnbound(t *testing.T) {
	t.Parallel()
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAE2, "")
	send(m, "o")
	wantCalls(t, src)
}
