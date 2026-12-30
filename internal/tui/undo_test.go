package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// undoModel is the standard board with the cursor on zz1, w cells wide.
func undoModel(t *testing.T, w int) (*Model, *fakeSource) {
	t.Helper()
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), w, 20)
	cursorTo(t, m, idZZ1, "")
	return m, src
}

// wantReverts fails the test unless the source was asked to revert the steps
// with these commits, in order.
func wantReverts(t *testing.T, src *fakeSource, want ...string) {
	t.Helper()
	if !slices.Equal(src.reverted, want) {
		t.Errorf("reverted %q, want %q", src.reverted, want)
	}
}

func wantMsg(t *testing.T, m *Model, want string, warn bool) {
	t.Helper()
	if m.msg != want || m.msgWarn != warn {
		t.Errorf("status = %q (warning: %v), want %q (%v)", m.msg, m.msgWarn, want, warn)
	}
}

// An action that failed is named as it would be had it succeeded, for the
// writes it made can be undone.
func TestFailedActionsNameTheirStep(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		act  func(m *Model)
		// failed is the subject of a failed run when it is not the success's.
		failed string
	}{
		{"new category", func(m *Model) { send(m, "N", "x", "enter") }, ""},
		{"rename", func(m *Model) { _ = m.writeRename("legacy:tooling", " toolingx ") }, ""},
		{"create", func(m *Model) { m.writeCreate("", "", "New story", "", nil) }, `tasker: new "New story"`},
		{"create under", func(m *Model) { m.writeCreate(idAB1, "", "New story", "", nil) }, `tasker: new "New story"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			run := func(err error) string {
				src := newCommandSource(t)
				src.writeErr = err
				tt.act(sized(New(src, Options{}), 80, 16))
				if src.commands != 1 {
					t.Fatalf("%d commands, want 1", src.commands)
				}
				return firstLine(src.summary.Message())
			}
			want := run(nil)
			if want == "" {
				t.Fatal("the success has no subject")
			}
			if tt.failed != "" {
				want = tt.failed
			}
			if got := run(errors.New("boom")); got != want {
				t.Errorf("subject = %q, want %q", got, want)
			}
		})
	}
}

func TestUndoLists(t *testing.T) {
	t.Parallel()

	t.Run("newest first and back", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		send(m, "s", "d", "S")
		send(m, "u", "u", "U", "u")
		// c4 undid c3, c5 undid c2 and c6 redid it.
		wantReverts(t, src, "c3", "c2", "c5", "c6")
		if len(src.outside) != 0 {
			t.Errorf("reverts outside a command: %q", src.outside)
		}
	})
	t.Run("a new action empties the redo list", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		send(m, "s", "u", "d", "U")
		wantReverts(t, src, "c1")
		wantMsg(t, m, "nothing to redo", false)
	})
	t.Run("an action without commits changes neither list", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		send(m, "s", "d", "u")
		src.writeErr, src.failAfter = errors.New("boom"), src.writeCount
		send(m, "x")
		send(m, "U", "u", "u")
		wantReverts(t, src, "c2", "c3", "c4", "c1")
	})
	t.Run("a command that never ran changes neither list", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		send(m, "s", "d", "u")
		src.commandErr = errReadBack // the heal's own
		send(m, "x", "u", "U")
		src.commandErr = nil
		send(m, "U", "u", "u")
		wantReverts(t, src, "c2", "c3", "c4", "c1")
	})
	t.Run("a failed action with commits is a step", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		src.writeErr, src.landedOnFail = errors.New("boom"), true
		send(m, "s", "u")
		wantReverts(t, src, "c1")
		wantMsg(t, m, "undid: start "+headerRefOf(t, src, idZZ1), false)
	})
}

// u passes over a comment, which cannot be taken back, and says so once.
func TestUndoSaysACommentStays(t *testing.T) {
	t.Parallel()
	model := func(t *testing.T) (*Model, *fakeSource, func()) {
		t.Helper()
		src := source(standardBoard(t))
		m := editorModel(t, src, &fakeEditor{saved: "note"})
		cursorTo(t, m, idAF9, "")
		return m, src, func() { edited(t, m, send(m, "n")) }
	}
	t.Run("before an action", func(t *testing.T) {
		m, src, comment := model(t)
		did := "undid: start " + headerRefOf(t, src, idAF9)
		send(m, "s")
		comment()
		send(m, "U") // nothing to redo
		send(m, "u")
		wantMsg(t, m, did+"; the comment stays", false)
		send(m, "U", "u")
		wantMsg(t, m, did, false)
	})
	t.Run("before another action", func(t *testing.T) {
		m, src, comment := model(t)
		comment()
		send(m, "s", "u")
		wantMsg(t, m, "undid: start "+headerRefOf(t, src, idAF9), false)
	})
	t.Run("alone", func(t *testing.T) {
		m, _, comment := model(t)
		comment()
		send(m, "u")
		wantMsg(t, m, "nothing to undo; the comment stays", false)
	})
	t.Run("redo", func(t *testing.T) {
		m, src, comment := model(t)
		send(m, "s", "u")
		comment()
		send(m, "U")
		wantMsg(t, m, "redid: start "+headerRefOf(t, src, idAF9), false)
	})
	t.Run("not written", func(t *testing.T) {
		m, src, comment := model(t)
		send(m, "s")
		src.writeErr, src.failAfter = errors.New("boom"), src.writeCount
		comment()
		src.writeErr = nil
		send(m, "u")
		wantMsg(t, m, "undid: start "+headerRefOf(t, src, idAF9), false)
	})
}

func TestUndoSubject(t *testing.T) {
	t.Parallel()
	m, src := undoModel(t, 80)
	done := "done " + headerRefOf(t, src, idZZ1)
	send(m, "d")
	for _, step := range []struct{ key, want string }{{"u", "undo " + done}, {"U", "redo " + done}, {"u", "undo " + done}} {
		send(m, step.key)
		if got := firstLine(src.summary.Message()); got != "tasker: "+step.want {
			t.Errorf("%s: subject = %q, want %q", step.key, got, "tasker: "+step.want)
		}
	}
}

func TestUndoPassesOver(t *testing.T) {
	t.Parallel()

	t.Run("nothing to take back", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		send(m, "s", "d")
		src.reverts = []fakeRevert{{}}
		send(m, "u")
		wantReverts(t, src, "c2", "c1")
		wantMsg(t, m, "undid: start "+headerRefOf(t, src, idZZ1), false)
		send(m, "u")
		wantMsg(t, m, "nothing to undo", false)
		send(m, "U", "U")
		wantReverts(t, src, "c2", "c1", "c3")
		wantMsg(t, m, "nothing to redo", false)
	})
	t.Run("nothing left after passing over", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		send(m, "s")
		src.reverts = []fakeRevert{{}}
		send(m, "u")
		wantReverts(t, src, "c1")
		wantMsg(t, m, "nothing to undo", false)
		if got := src.summary.Message(); got != "" {
			t.Errorf("message = %q, want none: nothing was written", got)
		}
	})
	t.Run("all left as it is", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		send(m, "s", "d")
		src.reverts = []fakeRevert{{rev: task.Reverted{Left: []task.Left{{ID: idZZ1, Reason: task.LeftChanged}}}}}
		send(m, "u")
		wantReverts(t, src, "c2")
		wantMsg(t, m, "not undone: done "+headerRefOf(t, src, idZZ1)+": changed since", true)
		if got := src.summary.Message(); got != "" {
			t.Errorf("message = %q, want none: nothing was written", got)
		}
		send(m, "U")
		wantMsg(t, m, "nothing to redo", false)
		send(m, "u")
		wantReverts(t, src, "c2", "c1")
	})
	// Another writer got between the command's heal and the revert's own: the
	// only commit is a repair, which is not the step's.
	t.Run("only a heal was written", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		send(m, "s", "d", "S")
		src.reverts = []fakeRevert{
			{commits: 1},
			{rev: task.Reverted{Left: []task.Left{{ID: idZZ1, Reason: task.LeftChanged}}}, commits: 1},
		}
		send(m, "u")
		wantReverts(t, src, "c3", "c2")
		wantMsg(t, m, "not undone: done "+headerRefOf(t, src, idZZ1)+": changed since", true)
		send(m, "U")
		wantMsg(t, m, "nothing to redo", false)
	})
	t.Run("cancelled by someone else", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 120)
		send(m, "s", "d")
		src.reverts = []fakeRevert{{rev: task.Reverted{Instead: "cancelled, it has changed since"}}}
		send(m, "u")
		wantReverts(t, src, "c2")
		wantMsg(t, m, "already cancelled: done "+headerRefOf(t, src, idZZ1), false)
		send(m, "U")
		wantMsg(t, m, "nothing to redo", false)
	})
}

func TestUndoFailsThenFinishes(t *testing.T) {
	t.Parallel()

	t.Run("an error keeps the step", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		send(m, "s", "d")
		src.reverts = []fakeRevert{
			{rev: task.Reverted{Written: []string{idZZ1}}, err: errors.New("tasker: boom"), commits: 2},
			{err: errors.New("tasker: again")},
		}
		send(m, "u")
		wantMsg(t, m, "boom · partly undone: "+headerRefOf(t, src, idZZ1), true)
		send(m, "U")
		wantMsg(t, m, "nothing to redo", false)
		send(m, "u")
		wantMsg(t, m, "again", true)
		send(m, "u", "U", "u")
		// c3 and c4 are the failed try's, c5 the one's that finished.
		wantReverts(t, src, "c2", "c2", "c2", "c3 c4 c5", "c6")
	})
	t.Run("a failed try says what it did", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 200)
		zz1, ae2, ab1 := headerRefOf(t, src, idZZ1), headerRefOf(t, src, idAE2), headerRefOf(t, src, idAB1)
		pulled := func(id string) []*task.Task { return []*task.Task{src.Board().Tasks[id]} }
		boom := errors.New("tasker: boom")
		send(m, "s")
		src.reverts = []fakeRevert{
			{rev: task.Reverted{Written: []string{idZZ1}, Pulled: pulled(idAE2)}, err: boom, commits: 2},
			{rev: task.Reverted{Pulled: pulled(idAB1)}, err: boom, commits: 1},
			{rev: task.Reverted{Written: []string{"gone"}}, err: boom, commits: 1}, // a removal
			{err: boom},
			{},
		}
		for _, want := range []string{
			"boom · partly undone: " + zz1 + " · pulled back: " + ae2,
			"boom · partly undone · pulled back: " + ab1,
			"boom · partly undone",
			"boom",
		} {
			send(m, "u")
			wantMsg(t, m, want, true)
		}
		send(m, "u")
		wantMsg(t, m, "undid: start "+zz1+"; pulled back "+ae2+", "+ab1, false)
	})
	t.Run("a failed redo says so", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		send(m, "s", "u")
		src.reverts = []fakeRevert{{rev: task.Reverted{Written: []string{"gone"}}, err: errors.New("tasker: boom"), commits: 1}}
		send(m, "U")
		wantMsg(t, m, "boom · partly redone", true)
	})
	t.Run("the failed try had done it all", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		send(m, "s", "d")
		src.reverts = []fakeRevert{
			{rev: task.Reverted{Written: []string{idZZ1}}, err: errors.New("tasker: boom"), commits: 1},
			{},
		}
		send(m, "u", "u")
		wantMsg(t, m, "undid: done "+headerRefOf(t, src, idZZ1), false)
		send(m, "U")
		wantReverts(t, src, "c2", "c2", "c3")
	})
	t.Run("a parent pulled back by a failed try is named", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 200)
		b := src.Board()
		ab1, ae2 := b.Tasks[idAB1], b.Tasks[idAE2]
		undid := "undid: start " + headerRefOf(t, src, idZZ1) + "; pulled back "
		for _, finish := range []struct {
			rev     task.Reverted
			commits int
			want    string
		}{
			{task.Reverted{}, 0, render.HeaderRef(ae2)},
			{task.Reverted{Written: []string{idZZ1}, Pulled: []*task.Task{ae2, ab1}}, 1,
				render.HeaderRef(ae2) + ", " + render.HeaderRef(ab1)},
		} {
			send(m, "s")
			src.reverts = []fakeRevert{
				{rev: task.Reverted{Pulled: []*task.Task{ae2}}, err: errors.New("tasker: boom"), commits: 1},
				{err: errors.New("tasker: again")},
				{rev: finish.rev, commits: finish.commits},
			}
			send(m, "u", "u", "u")
			wantMsg(t, m, undid+finish.want, false)
			// The step made is another one, which pulled nothing back.
			send(m, "U")
			wantMsg(t, m, "redid: start "+headerRefOf(t, src, idZZ1), false)
		}
	})
	t.Run("not read back is done", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 120)
		send(m, "s", "d")
		src.reverts = []fakeRevert{{rev: task.Reverted{Written: []string{idZZ1}}, err: errReadBack, commits: 1}}
		send(m, "u")
		wantLanded(t, m, src, idZZ1)
		send(m, "U", "u", "u")
		wantReverts(t, src, "c2", "c3", "c4", "c1")
	})
	t.Run("not read back says the rest too", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 200)
		send(m, "s")
		src.reverts = []fakeRevert{{rev: task.Reverted{
			Written: []string{idZZ1},
			Left:    []task.Left{{ID: idCJ5, Reason: task.LeftChanged}},
			Pulled:  []*task.Task{src.Board().Tasks[idAB1]},
			Instead: "cancelled, it is already pushed",
		}, err: errReadBack, commits: 1}}
		send(m, "u")
		wantLanded(t, m, src, idZZ1)
		want := " · cancelled, it is already pushed; 1 task left as it is: changed since; pulled back " + headerRefOf(t, src, idAB1)
		if !strings.HasSuffix(m.msg, want) {
			t.Errorf("status = %q, want it to end with %q", m.msg, want)
		}
	})
}

func TestUndoMessages(t *testing.T) {
	t.Parallel()
	b := standardBoard(t)
	ref := func(id string) string { return render.HeaderRef(b.Tasks[id]) }
	done := "done " + ref(idZZ1)
	changed := task.Left{ID: idCJ5, Reason: task.LeftChanged}
	open := task.Left{ID: idAB1, Reason: task.LeftOpen}
	cat := task.Left{ID: "c1", Reason: task.LeftNameTaken, Category: true}
	written := []string{idZZ1}
	for _, tt := range []struct {
		name string
		rev  task.Reverted
		// want follows "undid: " or "redid: ", or "not undone: " or
		// "not redone: " when warn.
		want string
		warn bool
	}{
		{"done", task.Reverted{Written: written}, done, false},
		{"partly", task.Reverted{Written: written, Left: []task.Left{changed}},
			done + "; 1 task left as it is: changed since", false},
		{"partly, several reasons", task.Reverted{Written: written, Left: []task.Left{open, changed}},
			done + "; 2 tasks left as they are: it has open subtasks", false},
		{"partly, a category", task.Reverted{Written: written, Left: []task.Left{cat}},
			done + "; 1 category left as it is: the name is taken", false},
		{"partly, categories", task.Reverted{Written: written, Left: []task.Left{cat, cat}},
			done + "; 2 categories left as they are: the name is taken", false},
		{"partly, both kinds", task.Reverted{Written: written, Left: []task.Left{cat, open, changed}},
			done + "; 2 tasks and 1 category left as they are: the name is taken", false},
		{"not at all", task.Reverted{Left: []task.Left{changed, open}}, done + ": changed since", true},
		{"pulled back", task.Reverted{Written: written, Pulled: []*task.Task{b.Tasks[idAE2], b.Tasks[idAB1]}},
			done + "; pulled back " + ref(idAE2) + ", " + ref(idAB1), false},
		{"partly and pulled back", task.Reverted{Written: written, Left: []task.Left{changed}, Pulled: []*task.Task{b.Tasks[idAB1]}},
			done + "; 1 task left as it is: changed since; pulled back " + ref(idAB1), false},
		{"cancelled, pushed", task.Reverted{Written: written, Instead: "cancelled, it is already pushed"},
			done + "; cancelled, it is already pushed", false},
		{"cancelled, changed", task.Reverted{Written: written, Instead: "cancelled, it has changed since"},
			done + "; cancelled, it has changed since", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m, src := undoModel(t, 200)
			send(m, "d")
			commits := 1
			if tt.warn {
				commits = 0
			}
			did, redid := "undid: ", "redid: "
			if tt.warn {
				did, redid = "not undone: ", "not redone: "
			}
			answer := fakeRevert{rev: tt.rev, commits: commits}
			src.reverts = []fakeRevert{answer}
			send(m, "u")
			wantMsg(t, m, did+tt.want, tt.warn)

			send(m, "d", "u")
			src.reverts = []fakeRevert{answer}
			send(m, "U")
			wantMsg(t, m, redid+tt.want, tt.warn)
		})
	}

	t.Run("nothing", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		send(m, "u")
		wantMsg(t, m, "nothing to undo", false)
		send(m, "U")
		wantMsg(t, m, "nothing to redo", false)
		if src.commands != 0 {
			t.Errorf("%d commands, want none", src.commands)
		}
	})
	t.Run("until the next key", func(t *testing.T) {
		t.Parallel()
		m, _ := undoModel(t, 80)
		send(m, "d", "u", "up")
		wantMsg(t, m, "", false)
	})
}

func TestUndoLongSubject(t *testing.T) {
	t.Parallel()
	title := strings.Repeat("long title ", 8)
	for _, tt := range []struct {
		name       string
		rev        task.Reverted
		commits    int
		head, tail string
	}{
		{"alone", task.Reverted{Written: []string{idZZ1}}, 1, `undid: new nw1/`, "…"},
		{"instead", task.Reverted{Written: []string{idZZ1}, Instead: "cancelled, it is already pushed"}, 1,
			`undid: new nw1/`, "…; cancelled, it is already pushed"},
		{"partly", task.Reverted{Written: []string{idZZ1}, Left: []task.Left{{ID: idCJ5, Reason: task.LeftChanged}}}, 1,
			`undid: new nw1/`, "…; 1 task left as it is: changed since"},
		{"not at all", task.Reverted{Left: []task.Left{{ID: idCJ5, Reason: task.LeftOpen}}}, 0,
			`not undone: new nw1/`, "…: it has open subtasks"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			src := afterCreate(t, taskSpec{id: idNW1, alias: "nw1", title: title, ord: "z", status: task.StatusPending})
			m := sized(New(src, Options{}), 60, 20)
			send(m, "c", "t", "enter")
			src.reverts = []fakeRevert{{rev: tt.rev, commits: tt.commits}}
			send(m, "u")
			got := statusRow(m)
			if !strings.HasPrefix(got, tt.head) || !strings.HasSuffix(got, tt.tail) {
				t.Errorf("status = %q, want %q...%q", got, tt.head, tt.tail)
			}
			if w := ansi.StringWidth(got); w != 60 {
				t.Errorf("status %q is %d cells, want all 60 used", got, w)
			}
		})
	}
}

// After a warning the subject makes room for that too.
func TestUndoLongSubjectAfterAWarning(t *testing.T) {
	t.Parallel()
	src := afterCreate(t, taskSpec{id: idNW1, alias: "nw1", title: strings.Repeat("long title ", 8), ord: "z", status: task.StatusPending})
	m := sized(New(src, Options{}), 60, 20)
	send(m, "c", "t", "enter")
	src.commandWarning = "gc failed"
	src.reverts = []fakeRevert{{rev: task.Reverted{Written: []string{idZZ1}, Left: []task.Left{{ID: idCJ5, Reason: task.LeftChanged}}}, commits: 1}}
	send(m, "u")
	got := statusRow(m)
	if !strings.HasPrefix(got, "gc failed · undid: n") || !strings.HasSuffix(got, "…; 1 task left as it is: changed since") {
		t.Errorf("status = %q", got)
	}
	if w := ansi.StringWidth(got); w != 60 {
		t.Errorf("status %q is %d cells, want all 60 used", got, w)
	}
}

// A long warning is cut, so that what the undo did stays on the bar.
func TestUndoAfterALongWarning(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		width int
		rev   task.Reverted
		tail  string
	}{
		{"half the bar", 60, task.Reverted{Written: []string{idZZ1}}, "… · undid: done "},
		{"a long rest", 60, task.Reverted{Written: []string{idZZ1}, Left: []task.Left{{ID: idCJ5, Reason: task.LeftChanged}}},
			"…; 1 task left as it is: changed since"},
		{"no room", 50, task.Reverted{Written: []string{idZZ1}, Left: []task.Left{{ID: idCJ5, Reason: task.LeftChanged}}},
			"…; 1 task left as it is: changed since"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m, src := undoModel(t, tt.width)
			send(m, "d")
			src.commandWarning = strings.Repeat("gc failed ", 12)
			src.reverts = []fakeRevert{{rev: tt.rev, commits: 1}}
			send(m, "u")
			if got := statusRow(m); !strings.Contains(got, " · undid: ") || !strings.Contains(got, tt.tail) || ansi.StringWidth(got) > tt.width {
				t.Errorf("status = %q, want %q in %d cells", got, tt.tail, tt.width)
			}
		})
	}
}

func TestUndoAlreadyClosed(t *testing.T) {
	t.Parallel()
	m, src := undoModel(t, 200)
	subject := "done " + headerRefOf(t, src, idZZ1)
	for _, tt := range []struct {
		rev  task.Reverted
		want string
	}{
		{task.Reverted{Instead: "closed, it is already pushed"}, "already closed: " + subject},
		{task.Reverted{Instead: "cancelled, it has subtasks", Left: []task.Left{{ID: idCJ5, Reason: task.LeftChanged}}},
			"already cancelled: " + subject + "; 1 task left as it is: changed since"},
	} {
		send(m, "d")
		src.reverts = []fakeRevert{{rev: tt.rev}}
		send(m, "u")
		wantMsg(t, m, tt.want, false)
	}
}

func TestUndoAsksAboutSubtasks(t *testing.T) {
	t.Parallel()
	refusal := func(n int) fakeRevert {
		return fakeRevert{err: fmt.Errorf("%w: %w", &task.OpenSubtasksError{Open: n, New: []string{idAE2}}, app.ErrNeedsForce)}
	}
	m, src := undoModel(t, 80)
	send(m, "s", "d")
	src.reverts = []fakeRevert{refusal(2), refusal(1)}

	send(m, "u")
	if got := statusRow(m); got != "[UNDO]  close 2 unfinished subtasks too?  u again  esc cancel" {
		t.Errorf("question = %q", got)
	}
	send(m, "esc")
	wantReverts(t, src, "c2")
	wantMsg(t, m, "", false)

	send(m, "u")
	if got := statusRow(m); got != "[UNDO]  close 1 unfinished subtask too?  u again  esc cancel" {
		t.Errorf("question = %q", got)
	}
	// The answer is for this step only: with nothing to take back in it, the
	// one before is not forced.
	src.reverts = []fakeRevert{{}}
	again(m, "u")
	wantReverts(t, src, "c2", "c2", "c2 over 1", "c1")

	send(m, "U")
	wantReverts(t, src, "c2", "c2", "c2 over 1", "c1", "c3")
}

// The question counts the subtasks as the board changes, and the answer closes
// no more than it said.
func TestUndoQuestionFollowsTheBoard(t *testing.T) {
	t.Parallel()
	with := func(af9 task.Status, extra ...taskSpec) *task.Board {
		return board(t, specsWith(map[string]task.Status{idAF9: af9}, extra...)...)
	}
	more := taskSpec{id: "more1", alias: "mo1", title: "One more", parent: idAE2, ord: "x"}
	gone := func() *task.Board {
		return board(t, slices.DeleteFunc(standardSpecs(), func(s taskSpec) bool { return s.id == idAE2 || s.id == idAF9 })...)
	}
	const keys = "  u again  esc cancel"
	// The refusal counts 2 where the board has 1: the plan of a revert may
	// see more subtasks than the board, and the difference stays.
	ask := func(t *testing.T, open int, next ...*task.Board) (*Model, *fakeSource) {
		t.Helper()
		src := watched(append([]*task.Board{with(task.StatusPending)}, next...)...)
		m := sized(New(src, Options{}), 100, 20)
		cursorTo(t, m, idCJ5, "")
		m.undos = []undoStep{{Step: task.Step{Commits: []string{"c1"}, Subject: "new ae2"}}}
		src.reverts = []fakeRevert{{err: fmt.Errorf("%w: %w", &task.OpenSubtasksError{Open: open, New: []string{idAE2}}, app.ErrNeedsForce)}}
		send(m, "u")
		return m, src
	}
	wantBar := func(t *testing.T, m *Model, want string) {
		t.Helper()
		if got := statusRow(m); got != want {
			t.Errorf("status row = %q, want %q", got, want)
		}
	}

	t.Run("more", func(t *testing.T) {
		t.Parallel()
		m, src := ask(t, 1, with(task.StatusPending, more))
		wantBar(t, m, "[UNDO]  close 1 unfinished subtask too?"+keys)
		m.Update(changedMsg{})
		wantBar(t, m, "[UNDO]  close 2 unfinished subtasks too?"+keys)
		again(m, "u")
		wantReverts(t, src, "c1", "c1 over 2")
	})
	t.Run("none left", func(t *testing.T) {
		t.Parallel()
		m, src := ask(t, 1, with(task.StatusDone))
		m.Update(changedMsg{})
		wantBar(t, m, "[UNDO]  no unfinished subtasks left"+keys)
		again(m, "u")
		wantReverts(t, src, "c1", "c1")
	})
	t.Run("the revert counts another", func(t *testing.T) {
		t.Parallel()
		m, src := ask(t, 2, with(task.StatusPending, more))
		wantBar(t, m, "[UNDO]  close 2 unfinished subtasks too?"+keys)
		m.Update(changedMsg{})
		again(m, "u")
		wantReverts(t, src, "c1", "c1 over 3")
	})
	t.Run("more than it said", func(t *testing.T) {
		t.Parallel()
		m, src := ask(t, 1)
		src.reverts = []fakeRevert{{err: fmt.Errorf("%w: %w", &task.OpenSubtasksError{Open: 3, New: []string{idAE2}}, app.ErrNeedsForce)}}
		again(m, "u")
		wantReverts(t, src, "c1", "c1 over 1")
		wantBar(t, m, "[UNDO]  close 3 unfinished subtasks too?"+keys)
	})
	t.Run("the new task is gone", func(t *testing.T) {
		t.Parallel()
		m, src := ask(t, 1, gone())
		m.Update(changedMsg{})
		wantMsg(t, m, questionGone, true)
		send(m, "u")
		wantReverts(t, src, "c1")
	})
}

func TestUndoCursor(t *testing.T) {
	t.Parallel()

	undone := func(t *testing.T, m *Model, src *fakeSource, written ...string) {
		t.Helper()
		send(m, "d")
		src.reverts = []fakeRevert{{rev: task.Reverted{Written: written}, commits: 1}}
		send(m, "u")
	}

	t.Run("first with a row", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		undone(t, m, src, "gone", idAE2, idAB1)
		if got := m.cursorLine().TaskID; got != idAE2 {
			t.Errorf("cursor on %q, want ae2", got)
		}
	})
	t.Run("a category", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		cat := src.Board().Tasks[idCJ5].CatID
		undone(t, m, src, cat, idAE2)
		if l := m.cursorLine(); l.TaskID != "" || l.Cat != cat {
			t.Errorf("cursor on %+v, want the header of tooling", l)
		}
	})
	t.Run("none with a row", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		undone(t, m, src, "gone")
		if got := m.cursorLine().TaskID; got != idZZ1 {
			t.Errorf("cursor on %q, want it to stay on zz1", got)
		}
	})
	t.Run("marks, folds and filter stay", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		cat := src.Board().Tasks[idCJ5].CatID
		send(m, "d")
		m.fold(cat, true)
		cursorTo(t, m, idAF9, "")
		send(m, "space")
		src.reverts = []fakeRevert{{rev: task.Reverted{Written: []string{idCJ5, idAB1}}, commits: 1}}
		send(m, "u")
		if !m.folded[cat] || !m.marked[idAF9] || len(m.marked) != 1 {
			t.Errorf("folded %v, marked %v", m.folded, m.marked)
		}
		if got := m.cursorLine().TaskID; got != idAB1 {
			t.Errorf("cursor on %q, want ab1: cj5 is folded away", got)
		}
	})
	t.Run("filter", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		send(m, "/")
		typeText(m, "tokens")
		send(m, "enter")
		cursorTo(t, m, idAD7, "")
		want := plainScreen(m)[:18]
		undone(t, m, src, idZZ1)
		if got := plainScreen(m)[:18]; !m.filter.on() || !slices.Equal(got, want) {
			t.Errorf("filter on: %v, tree\n%s\nwant\n%s", m.filter.on(), strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	})
}

func TestUndoKeys(t *testing.T) {
	t.Parallel()

	works := func(t *testing.T, m *Model, src *fakeSource) {
		t.Helper()
		send(m, "u", "U")
		wantReverts(t, src, "a", "c1")
	}
	step := undoStep{Step: task.Step{Commits: []string{"a"}, Subject: "done a1"}}
	t.Run("on a header", func(t *testing.T) {
		t.Parallel()
		m, src := undoModel(t, 80)
		cursorTo(t, m, "", "")
		m.undos = []undoStep{step}
		src.reverts = []fakeRevert{{rev: task.Reverted{Written: []string{"gone"}}, commits: 1}}
		if !m.isHeader(m.cursorLine()) {
			t.Fatal("not on a header")
		}
		works(t, m, src)
	})
	t.Run("on an empty board", func(t *testing.T) {
		t.Parallel()
		src := source(board(t))
		m := sized(New(src, Options{}), 80, 20)
		m.undos = []undoStep{step}
		works(t, m, src)
	})
	t.Run("on an unreadable row", func(t *testing.T) {
		t.Parallel()
		src := source(newerBoard(t))
		m := sized(New(src, Options{}), 200, 20)
		cursorTo(t, m, idNewer, "")
		m.undos = []undoStep{step}
		if got := lastHint(m); got != "u undo" {
			t.Errorf("last hint = %q, want u undo", got)
		}
		works(t, m, src)
	})
	t.Run("hints", func(t *testing.T) {
		t.Parallel()
		m, _ := undoModel(t, 200)
		wantHints := func(when string, plain, shifted bool) {
			t.Helper()
			if got := lastHint(m) == "u undo"; got != plain {
				t.Errorf("%s: last hint = %q, want u undo: %v", when, lastHint(m), plain)
			}
			shiftDown(m)
			if got := lastHint(m) == "U redo"; got != shifted {
				t.Errorf("%s: last hint with Shift = %q, want U redo: %v", when, lastHint(m), shifted)
			}
			shiftUp(m)
		}
		wantHints("at the start", false, false)
		send(m, "s", "d")
		wantHints("after two actions", true, false)
		send(m, "u")
		wantHints("after one undo", true, true)
		send(m, "u")
		wantHints("after both undone", false, true)
	})
}

// lastHint is the last hint of the bar as drawn, "u undo".
func lastHint(m *Model) string {
	h := m.hintEntries()
	if len(h) == 0 {
		return ""
	}
	return h[len(h)-1].key + " " + h[len(h)-1].word
}
