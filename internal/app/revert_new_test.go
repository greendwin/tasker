package app_test

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

const (
	hasSubtasks   = "cancelled, it has subtasks"
	cancelPushed  = "cancelled, it is already pushed"
	cancelChanged = "cancelled, it has changed since"
	closePushed   = "closed, it is already pushed"
	closeChanged  = "closed, it has changed since"
)

// push syncs the board to a new remote, as another process.
func push(t *testing.T, dir string) {
	t.Helper()
	remote := t.TempDir()
	gitIn(t, remote, "init", "--bare")
	gitIn(t, dir, "remote", "add", "origin", remote)
	if _, err := gitbug.Sync(dir, gitbug.SyncOptions{Stderr: io.Discard}); err != nil {
		t.Fatal(err)
	}
}

// tryRevert is revert over open subtasks, with the error given to the caller.
func tryRevert(a *app.App, step task.Step, over int) (*task.Reverted, error) {
	var out *task.Reverted
	_, err := a.Command(func() (render.Summary, error) {
		var err error
		out, err = a.Revert(step, over)
		return render.Summary{Verb: "undo x"}, err
	})
	return out, err
}

// newTask is a board with an in-review parent and a step that created X
// beneath it, which pulled the parent back.
type newTask struct {
	revertFixture
	x             string
	step          task.Step
	before, after map[string]any
}

func newNewTask(t *testing.T, a *app.App) newTask {
	t.Helper()
	n := newTask{revertFixture: newRevertFixture(t, a)}
	setStatusIn(t, a, task.StatusInReview, true, n.p)
	n.before = stateOf(a.Board())
	n.step = act(t, a, func() error {
		c, err := a.Create("X", n.p, "text", "")
		if err == nil {
			n.x = c.Task.ID
		}
		return err
	})
	wantStatus(t, a.Board(), "P", n.p, task.StatusInProgress)
	n.after = stateOf(a.Board())
	return n
}

func TestRevertNewTask(t *testing.T) {
	t.Parallel()

	// since is what happened to X after the step; it returns the subtasks.
	rows := []struct {
		name    string
		since   func(t *testing.T, dir string, a *app.App, n newTask) []string
		instead string
		left    bool // left alone, and with it the whole step
		over    int  // the open subtasks it is cancelled over
	}{
		{name: "started", left: true, since: func(t *testing.T, _ string, a *app.App, n newTask) []string {
			setStatusIn(t, a, task.StatusInProgress, false, n.x)
			return nil
		}},
		{name: "started, then a subtask", left: true, since: func(t *testing.T, _ string, a *app.App, n newTask) []string {
			setStatusIn(t, a, task.StatusInProgress, false, n.x)
			mustCreate(t, a, "Sub", n.x)
			return nil
		}},
		{name: "closed subtasks", instead: hasSubtasks, since: func(t *testing.T, _ string, a *app.App, n newTask) []string {
			sub := mustCreate(t, a, "Sub", n.x)
			setStatusIn(t, a, task.StatusCancelled, false, sub)
			return []string{sub}
		}},
		{name: "open subtasks", instead: hasSubtasks, over: 2, since: func(t *testing.T, _ string, a *app.App, n newTask) []string {
			sub := mustCreate(t, a, "Sub", n.x)
			return []string{sub, mustCreate(t, a, "Subsub", sub)}
		}},
		{name: "pushed", instead: cancelPushed, since: func(t *testing.T, dir string, _ *app.App, _ newTask) []string {
			push(t, dir)
			return nil
		}},
		{name: "pushed and changed", instead: cancelPushed, since: func(t *testing.T, dir string, a *app.App, n newTask) []string {
			edit(t, a, n.x, "X2", "text")
			push(t, dir)
			return nil
		}},
		{name: "title", instead: cancelChanged, since: func(t *testing.T, _ string, a *app.App, n newTask) []string {
			edit(t, a, n.x, "X2", "text")
			return nil
		}},
		{name: "description", instead: cancelChanged, since: func(t *testing.T, _ string, a *app.App, n newTask) []string {
			edit(t, a, n.x, "X", "other")
			return nil
		}},
		{name: "label", instead: cancelChanged, since: func(t *testing.T, _ string, a *app.App, n newTask) []string {
			label(t, a, n.x, []string{"bug"}, nil)
			return nil
		}},
		{name: "parent", instead: cancelChanged, since: func(t *testing.T, _ string, a *app.App, n newTask) []string {
			move(t, a, n.x, n.s)
			return nil
		}},
		{name: "category", instead: cancelChanged, since: func(t *testing.T, _ string, a *app.App, n newTask) []string {
			if _, err := a.MoveToCategory(n.x, "bugs"); err != nil {
				t.Fatal(err)
			}
			return nil
		}},
		{name: "comment by another", instead: cancelChanged, since: func(t *testing.T, dir string, _ *app.App, n newTask) []string {
			if err := secondApp(t, dir).AddComment(n.x, "hello"); err != nil {
				t.Fatal(err)
			}
			return nil
		}},
		{name: "alias", since: func(t *testing.T, dir string, a *app.App, n newTask) []string {
			setRawLabels(t, dir, n.x, []string{task.AliasPrefix + "zz9"}, []string{task.AliasPrefix + a.Board().Tasks[n.x].Alias})
			return nil
		}},
		{name: "order", since: func(t *testing.T, _ string, a *app.App, n newTask) []string {
			if _, err := a.OrderFront([]string{n.x}); err != nil {
				t.Fatal(err)
			}
			return nil
		}},
		{name: "untouched", since: func(*testing.T, string, *app.App, newTask) []string { return nil }},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			dir := testrepo.New(t)
			withApp(t, dir, func(a *app.App) {
				n := newNewTask(t, a)
				subs := row.since(t, dir, a, n)
				if err := a.Reload(); err != nil {
					t.Fatal(err)
				}
				since, tip := stateOf(a.Board()), boardTip(t, dir)

				for less := range row.over {
					_, err := tryRevert(a, n.step, less)
					var open *task.OpenSubtasksError
					if !errors.Is(err, app.ErrNeedsForce) || !errors.As(err, &open) || open.Open != row.over || !slices.Equal(open.New, []string{n.x}) {
						t.Fatalf("over %d: err = %v, want ErrNeedsForce over %d open subtasks of X", less, err, row.over)
					}
					if boardTip(t, dir) != tip {
						t.Error("the question came after a write")
					}
				}
				got, err := tryRevert(a, n.step, row.over)
				if err != nil {
					t.Fatal(err)
				}
				undo := a.LastStep()
				if row.left {
					wantReverted(t, got, nil, task.Left{ID: n.x, Reason: task.LeftChanged})
					if boardTip(t, dir) != tip {
						t.Error("a creation left alone wrote something")
					}
					wantStatus(t, a.Board(), "P", n.p, task.StatusInProgress)
					return
				}

				if got.Instead != row.instead || len(got.Left) != 0 {
					t.Errorf("Instead = %q, Left = %v, want %q and none", got.Instead, got.Left, row.instead)
				}
				if len(undo.Commits) != 1 {
					t.Errorf("the undo made %d commits, want one", len(undo.Commits))
				}
				if row.instead == "" {
					wantState(t, "undone", a, n.before)
				} else {
					for _, id := range append(subs, n.x) {
						wantStatus(t, a.Board(), "X or a subtask", id, task.StatusCancelled)
					}
				}
				if row.name != "parent" && row.name != "category" {
					wantStatus(t, a.Board(), "P", n.p, task.StatusInReview)
				}
				for _, id := range append([]string{n.x, n.p}, subs...) {
					// The subtask in "closed subtasks" is cancelled already.
					want := row.name != "closed subtasks" || !slices.Contains(subs, id)
					if slices.Contains(got.Written, id) != want {
						t.Errorf("Written = %v, want %s in it: %v", got.Written, id, want)
					}
				}

				revert(t, a, undo)
				wantState(t, "redone", a, since)
			})
		})
	}
}

// A write that lands between the look and the removal keeps the task.
func TestRevertNewTaskWrittenToMeanwhile(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		n := newNewTask(t, a)
		b := secondApp(t, dir)
		a.SetRemoveForTest(func(id string, next func(string) error) error {
			if err := b.AddComment(id, "wait"); err != nil {
				t.Fatal(err)
			}
			return next(id)
		})
		if _, err := tryRevert(a, n.step, 0); !errors.Is(err, gitbug.ErrWrittenSince) {
			t.Fatalf("err = %v, want ErrWrittenSince", err)
		}
		if x := a.Board().Tasks[n.x]; x == nil || len(x.Comments) != 1 {
			t.Fatalf("X = %+v, want it on the board with its comment", x)
		}

		a.SetRemoveForTest(nil)
		got, _ := revert(t, a, n.step)
		if got.Instead != cancelChanged {
			t.Errorf("Instead = %q, want %q", got.Instead, cancelChanged)
		}
		wantStatus(t, a.Board(), "P", n.p, task.StatusInReview)
	})
}

// A revert that failed anywhere can be run again, and the commits of both
// tries redo the whole.
func TestRevertNewTaskFailsMidway(t *testing.T) {
	t.Parallel()

	boom := errors.New("boom")
	t.Run("removal", func(t *testing.T) {
		withApp(t, testrepo.New(t), func(a *app.App) {
			n := newNewTask(t, a)
			a.SetRemoveForTest(func(string, func(string) error) error { return boom })
			if _, err := tryRevert(a, n.step, 0); !errors.Is(err, boom) {
				t.Fatalf("err = %v, want boom", err)
			}
			first := a.LastStep()
			a.SetRemoveForTest(nil)
			_, second := revert(t, a, n.step)
			wantState(t, "undone", a, n.before)
			revert(t, a, task.Step{Commits: append(first.Commits, second.Commits...)})
			wantState(t, "redone", a, n.after)
		})
	})
	t.Run("removal landed", func(t *testing.T) {
		withApp(t, testrepo.New(t), func(a *app.App) {
			n := newNewTask(t, a)
			a.SetRemoveForTest(func(id string, next func(string) error) error {
				if err := next(id); err != nil {
					t.Fatal(err)
				}
				return boom
			})
			if _, err := tryRevert(a, n.step, 0); !errors.Is(err, boom) {
				t.Fatalf("err = %v, want boom", err)
			}
			a.SetRemoveForTest(nil)
			got, _ := revert(t, a, n.step)
			wantReverted(t, got, nil)
			wantState(t, "undone", a, n.before)
		})
	})
	t.Run("status after a cancel", func(t *testing.T) {
		withApp(t, testrepo.New(t), func(a *app.App) {
			n := newNewTask(t, a)
			edit(t, a, n.x, "X2", "text")
			since := stateOf(a.Board())
			a.SetWriteForTest(func(id string, _ task.Status, next func() error) error {
				if id == n.p {
					return boom
				}
				return next()
			})
			if _, err := tryRevert(a, n.step, 0); !errors.Is(err, boom) {
				t.Fatalf("err = %v, want boom", err)
			}
			first := a.LastStep()
			wantStatus(t, a.Board(), "X", n.x, task.StatusCancelled)
			a.SetWriteForTest(nil)
			got, second := revert(t, a, n.step)
			wantReverted(t, got, []string{n.p})
			if got.Instead != cancelChanged {
				t.Errorf("Instead = %q, want %q", got.Instead, cancelChanged)
			}
			wantStatus(t, a.Board(), "P", n.p, task.StatusInReview)
			revert(t, a, task.Step{Commits: append(first.Commits, second.Commits...)})
			wantState(t, "redone", a, since)
		})
	})
}

// A cancel writes the label, then closes. One that stopped in between leaves
// a task that was not created pending reading as pending.
func TestRevertNewTaskHalfCancelled(t *testing.T) {
	t.Parallel()

	for _, status := range []task.Status{task.StatusPending, task.StatusInProgress, task.StatusInReview} {
		t.Run(status.String(), func(t *testing.T) {
			dir := testrepo.New(t)
			withApp(t, dir, func(a *app.App) {
				x := mustCreate(t, a, "X", "")
				if status != task.StatusPending {
					setStatusIn(t, a, status, false, x)
				}
				rm := act(t, a, func() error { _, err := a.Delete(x, false); return err })
				_, step := revert(t, a, rm) // X is created as status
				wantStatus(t, a.Board(), "X", x, status)
				edit(t, a, x, "X2", "")

				boom := errors.New("boom")
				a.SetWriteForTest(func(id string, to task.Status, _ func() error) error {
					_, name := task.StatusLabel(to)
					setRawLabels(t, dir, id, []string{task.StatusPrefix + name}, task.StatusLabelsExcept(name))
					return boom
				})
				if _, err := tryRevert(a, step, 0); !errors.Is(err, boom) {
					t.Fatalf("err = %v, want boom", err)
				}
				wantStatus(t, a.Board(), "X", x, task.StatusPending)

				a.SetWriteForTest(nil)
				got, _ := revert(t, a, step)
				wantReverted(t, got, []string{x})
				if got.Instead != cancelChanged {
					t.Errorf("Instead = %q, want %q", got.Instead, cancelChanged)
				}
				wantStatus(t, a.Board(), "X", x, task.StatusCancelled)
			})
		})
	}
}

// What another has cancelled or closed is not to be taken for nothing there.
func TestRevertNewClosedByAnother(t *testing.T) {
	t.Parallel()

	cancel := func(t *testing.T, b *app.App, id string) { setStatusIn(t, b, task.StatusCancelled, true, id) }
	rmCat := func(t *testing.T, b *app.App, _ string) {
		if err := b.RemoveCategory("ideas"); err != nil {
			t.Fatal(err)
		}
	}
	rows := []struct {
		name    string
		cat     bool
		since   func(t *testing.T, dir string, b *app.App, id string)
		instead string
	}{
		{name: "task", instead: cancelChanged, since: func(t *testing.T, _ string, b *app.App, id string) { cancel(t, b, id) }},
		{name: "task with a subtask", instead: hasSubtasks, since: func(t *testing.T, _ string, b *app.App, id string) {
			mustCreate(t, b, "Sub", id)
			cancel(t, b, id)
		}},
		{name: "pushed task", instead: cancelPushed, since: func(t *testing.T, dir string, b *app.App, id string) {
			push(t, dir)
			cancel(t, b, id)
		}},
		{name: "category", cat: true, instead: closeChanged, since: func(t *testing.T, _ string, b *app.App, id string) { rmCat(t, b, id) }},
		{name: "pushed category", cat: true, instead: closePushed, since: func(t *testing.T, dir string, b *app.App, id string) {
			push(t, dir)
			rmCat(t, b, id)
		}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			dir := testrepo.New(t)
			withApp(t, dir, func(a *app.App) {
				var id string
				step := act(t, a, func() error {
					if row.cat {
						id = newCat(t, a, "ideas")
					} else {
						id = mustCreate(t, a, "X", "")
					}
					return nil
				})
				row.since(t, dir, secondApp(t, dir), id)
				tip := boardTip(t, dir)

				got, _ := revert(t, a, step)
				wantReverted(t, got, nil)
				if got.Instead != row.instead {
					t.Errorf("Instead = %q, want %q", got.Instead, row.instead)
				}
				if boardTip(t, dir) != tip {
					t.Error("the board moved")
				}
			})
		})
	}
}

func TestRedoNewTask(t *testing.T) {
	t.Parallel()

	t.Run("back and forth", func(t *testing.T) {
		t.Parallel()
		withApp(t, testrepo.New(t), func(a *app.App) {
			n := newNewTask(t, a)
			step := n.step
			for range 3 {
				var got *task.Reverted
				got, step = revert(t, a, step)
				wantReverted(t, got, got.Written)
				wantState(t, "undone", a, n.before)
				got, step = revert(t, a, step)
				if !slices.Contains(got.Written, n.x) || len(got.Left) != 0 {
					t.Errorf("redo = %+v, want X written", got)
				}
				wantState(t, "redone", a, n.after)
				if len(step.Commits) != 1 {
					t.Errorf("the redo made %d commits, want one", len(step.Commits))
				}
			}
		})
	})

	// What rm took is brought back with its comments and subtasks.
	t.Run("removed by rm", func(t *testing.T) {
		t.Parallel()
		withApp(t, testrepo.New(t), func(a *app.App) {
			f := newRevertFixture(t, a)
			if err := a.AddComment(f.c1, "hello"); err != nil {
				t.Fatal(err)
			}
			setStatusIn(t, a, task.StatusDone, false, f.c2)
			before := stateOf(a.Board())
			step := act(t, a, func() error { _, err := a.Delete(f.p, true); return err })
			after := stateOf(a.Board())

			got, step := revert(t, a, step)
			if len(got.Written) != 3 || len(got.Left) != 0 {
				t.Errorf("undo = %+v, want three written", got)
			}
			wantState(t, "undone", a, before)
			got, step = revert(t, a, step)
			if len(got.Written) != 3 || got.Instead != "" {
				t.Errorf("redo = %+v, want three removed", got)
			}
			wantState(t, "redone", a, after)
			revert(t, a, step)
			wantState(t, "undone again", a, before)
		})
	})

	t.Run("beneath a parent closed since", func(t *testing.T) {
		t.Parallel()
		withApp(t, testrepo.New(t), func(a *app.App) {
			f := newRevertFixture(t, a)
			step := act(t, a, func() error { _, err := a.Delete(f.c1, false); return err })
			setStatusIn(t, a, task.StatusDone, true, f.p)
			got, undo := revert(t, a, step)
			wantReverted(t, got, []string{f.c1})
			if !slices.Equal(idsOf(got.Pulled), []string{f.p}) {
				t.Errorf("Pulled = %v, want P", idsOf(got.Pulled))
			}
			if len(undo.Commits) != 1 {
				t.Errorf("the undo made %d commits, want one", len(undo.Commits))
			}
			wantStatus(t, a.Board(), "P", f.p, task.StatusInProgress)
		})
	})

	t.Run("the parent is gone", func(t *testing.T) {
		t.Parallel()
		dir := testrepo.New(t)
		withApp(t, dir, func(a *app.App) {
			f := newRevertFixture(t, a)
			step := act(t, a, func() error { _, err := a.Delete(f.c1, false); return err })
			if _, err := a.Delete(f.p, true); err != nil {
				t.Fatal(err)
			}
			tip := boardTip(t, dir)
			got, _ := revert(t, a, step)
			wantReverted(t, got, nil, task.Left{ID: f.c1, Reason: task.LeftNoParent})
			if boardTip(t, dir) != tip {
				t.Error("the board moved")
			}
		})
	})

	t.Run("alias taken", func(t *testing.T) {
		t.Parallel()
		dir := testrepo.New(t)
		withApp(t, dir, func(a *app.App) {
			n := newNewTask(t, a)
			alias := a.Board().Tasks[n.x].Alias
			_, undo := revert(t, a, n.step)
			setRawLabels(t, dir, n.q, []string{task.AliasPrefix + alias}, []string{task.AliasPrefix + a.Board().Tasks[n.q].Alias})

			_, redo := revert(t, a, undo)
			if got := a.Board().Tasks[n.q].Alias; got != alias {
				t.Errorf("Q's alias = %q, want it to keep %q", got, alias)
			}
			if got := a.Board().Tasks[n.x].Alias; got == "" || got == alias {
				t.Errorf("X's alias = %q, want a new one", got)
			}
			if len(redo.Commits) != 1 {
				t.Errorf("the redo made %d commits, want one", len(redo.Commits))
			}
			_, undo = revert(t, a, redo)
			if a.Board().Tasks[n.x] != nil {
				t.Error("X is still there after the second undo")
			}
			revert(t, a, undo)
			if a.Board().Tasks[n.x] == nil {
				t.Error("X is not back after the second redo")
			}
		})
	})

	t.Run("on the board already", func(t *testing.T) {
		t.Parallel()
		dir := testrepo.New(t)
		withApp(t, dir, func(a *app.App) {
			n := newNewTask(t, a)
			_, undo := revert(t, a, n.step)
			revert(t, a, undo) // stands for a sync that brought it
			tip := boardTip(t, dir)
			got, _ := revert(t, a, undo)
			wantReverted(t, got, nil)
			if boardTip(t, dir) != tip {
				t.Error("the board moved")
			}
		})
	})
}

// fillAliases has open tasks hold every two-character alias but one.
func fillAliases(t *testing.T, dir string) {
	t.Helper()
	// So many objects start a gc, which goes on behind the test's back.
	gitIn(t, dir, "config", "gc.auto", "0")
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for i := range task.AliasSpace2 - 1 {
		if _, err := r.Create("Filler", "", []string{task.AliasPrefix + task.AliasSeq(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
}

// Bringing a task back takes no alias from a closed task.
func TestRestoreReclaimsNoAlias(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	fillAliases(t, dir)
	withApp(t, dir, func(a *app.App) {
		x := mustCreate(t, a, "X", "")
		alias := a.Board().Tasks[x].Alias
		step := act(t, a, func() error { _, err := a.Delete(x, false); return err })
		closed := mustCreate(t, a, "Closed", "")
		setStatusIn(t, a, task.StatusDone, false, closed)
		if got := a.Board().Tasks[closed].Alias; got != alias {
			t.Fatalf("the closed task holds %q, want %q", got, alias)
		}

		got, undo := revert(t, a, step)
		wantReverted(t, got, []string{x})
		if got := a.Board().Tasks[closed].Alias; got != alias {
			t.Errorf("the closed task holds %q, want it to keep %q", got, alias)
		}
		if got := a.Board().Tasks[x].Alias; len(got) != 3 {
			t.Errorf("X holds %q, want one of three characters", got)
		}
		if len(undo.Commits) != 1 {
			t.Errorf("the undo made %d commits, want one", len(undo.Commits))
		}
	})
}

func TestRevertNewTaskAlias(t *testing.T) {
	t.Parallel()

	for _, cancels := range []bool{false, true} {
		name := "removed"
		if cancels {
			name = "cancelled"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := testrepo.New(t)
			// Every two-character alias is held, and one of them by a closed task.
			fillAliases(t, dir)
			withApp(t, dir, func(a *app.App) {
				closed := mustCreate(t, a, "Closed", "")
				setStatusIn(t, a, task.StatusDone, false, closed)
				alias := a.Board().Tasks[closed].Alias
				before := stateOf(a.Board())
				var x string
				step := act(t, a, func() error {
					c, err := a.Create("X", "", "", "")
					if err == nil {
						x = c.Task.ID
					}
					return err
				})
				holds := func(what, closedAlias, xAlias string) {
					t.Helper()
					if got := a.Board().Tasks[closed].Alias; got != closedAlias {
						t.Errorf("%s: the closed task holds %q, want %q", what, got, closedAlias)
					}
					if got := a.Board().Tasks[x].Alias; got != xAlias {
						t.Errorf("%s: X holds %q, want %q", what, got, xAlias)
					}
				}
				holds("created", "", alias)
				after := stateOf(a.Board())

				if cancels {
					label(t, a, x, []string{"bug"}, nil)
					got, undo := revert(t, a, step)
					wantReverted(t, got, []string{x})
					if got.Instead != cancelChanged {
						t.Errorf("Instead = %q", got.Instead)
					}
					holds("cancelled", "", alias)
					revert(t, a, undo)
					holds("reopened", "", alias)
					return
				}
				for range 2 {
					var got *task.Reverted
					got, step = revert(t, a, step)
					wantReverted(t, got, got.Written)
					wantState(t, "undone", a, before)
					_, step = revert(t, a, step)
					wantState(t, "redone", a, after)
				}
			})
		})
	}
}

// A task given an alias by another between the plan and the write keeps it: the
// one it had before would be its second.
func TestRevertGivesNoSecondAlias(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	fillAliases(t, dir)
	withApp(t, dir, func(a *app.App) {
		closed := mustCreate(t, a, "Closed", "")
		setStatusIn(t, a, task.StatusDone, false, closed)
		step := act(t, a, func() error { _, err := a.Create("X", "", "", ""); return err })
		if got := a.Board().Tasks[closed].Alias; got != "" {
			t.Fatalf("the closed task holds %q, want none", got)
		}

		theirs := task.AliasPrefix + "zzz"
		a.SetRemoveForTest(func(id string, next func(string) error) error {
			r, err := gitbug.Open(dir)
			if err != nil {
				return err
			}
			if err := errors.Join(r.SetLabels(closed, []string{theirs}, nil), r.Close()); err != nil {
				return err
			}
			return next(id)
		})
		revert(t, a, step)
		if got := aliasLabels(t, dir, closed); !slices.Equal(got, []string{theirs}) {
			t.Errorf("the closed task's aliases = %q, want the other's alone", got)
		}
	})
}

// aliasLabels is the alias labels stored on a task.
func aliasLabels(t *testing.T, dir, id string) []string {
	t.Helper()
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	head, err := r.Head(id)
	if err != nil {
		t.Fatal(err)
	}
	now, err := r.SnapshotAt(id, head)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range now.Labels {
		if strings.HasPrefix(l, task.AliasPrefix) {
			out = append(out, l)
		}
	}
	return out
}

func TestRevertNewCategory(t *testing.T) {
	t.Parallel()

	rows := []struct {
		name    string
		since   func(t *testing.T, dir string, a *app.App)
		instead string
		left    string
	}{
		{name: "untouched", since: func(*testing.T, string, *app.App) {}},
		{name: "ordered", since: func(t *testing.T, _ string, a *app.App) {
			if _, err := a.OrderCategoriesFront([]string{"ideas"}); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "pushed", instead: closePushed, since: func(t *testing.T, dir string, _ *app.App) { push(t, dir) }},
		{name: "renamed", instead: closeChanged, since: func(t *testing.T, _ string, a *app.App) {
			if _, err := a.RenameCategory("ideas", "plans"); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "with a story", left: task.LeftStories, since: func(t *testing.T, _ string, a *app.App) {
			mustCreateCat(t, a, "Story", "ideas")
		}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			dir := testrepo.New(t)
			withApp(t, dir, func(a *app.App) {
				newRevertFixture(t, a)
				before := stateOf(a.Board())
				var id string
				step := act(t, a, func() error { id = newCat(t, a, "ideas"); return nil })
				row.since(t, dir, a)
				since, tip := stateOf(a.Board()), boardTip(t, dir)

				got, undo := revert(t, a, step)
				if row.left != "" {
					wantReverted(t, got, nil, task.Left{ID: id, Reason: row.left, Category: true})
					if boardTip(t, dir) != tip {
						t.Error("the board moved")
					}
					return
				}
				wantReverted(t, got, []string{id})
				if got.Instead != row.instead {
					t.Errorf("Instead = %q, want %q", got.Instead, row.instead)
				}
				wantState(t, "undone", a, before)
				if stored := testrepo.TaskStored(t, dir, id); stored != (row.instead != "") {
					t.Errorf("stored = %v after %q", stored, got.Instead)
				}

				got, redo := revert(t, a, undo)
				wantReverted(t, got, []string{id})
				wantState(t, "redone", a, since)
				revert(t, a, redo)
				wantState(t, "undone again", a, before)
			})
		})
	}
}

// Neither a removed nor a closed category comes back over another of its name.
func TestRedoNewCategoryNameTaken(t *testing.T) {
	t.Parallel()

	for _, pushed := range []bool{false, true} {
		name := "removed"
		if pushed {
			name = "closed"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := testrepo.New(t)
			withApp(t, dir, func(a *app.App) {
				var id string
				step := act(t, a, func() error { id = newCat(t, a, "ideas"); return nil })
				if pushed {
					push(t, dir)
				}
				_, undo := revert(t, a, step)
				newCat(t, a, "Ideas")
				tip := boardTip(t, dir)
				got, _ := revert(t, a, undo)
				wantReverted(t, got, nil, task.Left{ID: id, Reason: task.LeftNameTaken, Category: true})
				if boardTip(t, dir) != tip {
					t.Error("the board moved")
				}
			})
		})
	}
}

// Undo and redo of a step that made a category and removed it again leave the
// board as it is.
func TestRevertCategoryCreatedAndRemoved(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		newRevertFixture(t, a)
		before := stateOf(a.Board())
		step := act(t, a, func() error {
			newCat(t, a, "ideas")
			return a.RemoveCategory("ideas")
		})
		wantState(t, "done", a, before)
		_, undo := revert(t, a, step)
		wantState(t, "undone", a, before)
		revert(t, a, undo)
		wantState(t, "redone", a, before)
	})
}

func TestRevertRemovedCategory(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		f := newRevertFixture(t, a)
		before := stateOf(a.Board())
		step := act(t, a, func() error { return a.RemoveCategory("bugs") })
		after := stateOf(a.Board())
		got, undo := revert(t, a, step)
		wantReverted(t, got, []string{f.bugs})
		wantState(t, "undone", a, before)
		_, again := revert(t, a, undo)
		wantState(t, "redone", a, after)

		// Closing it again would take it from under a story.
		_, undo = revert(t, a, again)
		mustCreateCat(t, a, "Story", "bugs")
		got, _ = revert(t, a, undo)
		wantReverted(t, got, nil, task.Left{ID: f.bugs, Reason: task.LeftStories, Category: true})
	})
}
