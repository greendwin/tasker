package app_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// act runs fn as one command and returns the step it made.
func act(t *testing.T, a *app.App, fn func() error) task.Step {
	t.Helper()
	if _, err := a.Command(func() (render.Summary, error) {
		return render.Summary{Verb: "act"}, fn()
	}); err != nil {
		t.Fatalf("act: %v", err)
	}
	return a.LastStep()
}

// revert reverts step in a command of its own, and returns the step that made.
func revert(t *testing.T, a *app.App, step task.Step) (*task.Reverted, task.Step) {
	t.Helper()
	var out *task.Reverted
	if _, err := a.Command(func() (render.Summary, error) {
		var err error
		out, err = a.Revert(step, 0)
		return render.Summary{Verb: "undo x"}, err
	}); err != nil {
		t.Fatalf("Revert: %v", err)
	}
	return out, a.LastStep()
}

// stateOf is everything on the board a revert restores, by id.
func stateOf(b *task.Board) map[string]any {
	out := map[string]any{}
	for id, t := range b.Tasks {
		c := *t
		if len(c.Labels) == 0 {
			c.Labels = nil
		}
		out[id] = c
	}
	for _, c := range b.Categories {
		out[c.ID] = *c
	}
	return out
}

func wantState(t *testing.T, what string, a *app.App, want map[string]any) {
	t.Helper()
	got := stateOf(a.Board())
	for id := range want {
		if !reflect.DeepEqual(got[id], want[id]) {
			t.Errorf("%s: %s = %+v, want %+v", what, id, got[id], want[id])
		}
	}
	if len(got) != len(want) {
		t.Errorf("%s: %d tasks and categories, want %d", what, len(got), len(want))
	}
}

func wantReverted(t *testing.T, got *task.Reverted, written []string, left ...task.Left) {
	t.Helper()
	if !slices.Equal(got.Written, written) {
		t.Errorf("Written = %v, want %v", got.Written, written)
	}
	if !slices.Equal(got.Left, left) {
		t.Errorf("Left = %v, want %v", got.Left, left)
	}
}

// secondApp is another process on the same repository.
func secondApp(t *testing.T, dir string) *app.App {
	t.Helper()
	b, err := app.Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { closeApp(t, b) })
	return b
}

// The writes below, for an act or for another's write between.

func edit(t *testing.T, a *app.App, id, title, description string) {
	t.Helper()
	if _, err := a.Edit(id, &title, &description); err != nil {
		t.Fatalf("Edit: %v", err)
	}
}

func setStatusIn(t *testing.T, a *app.App, s task.Status, force bool, ids ...string) {
	t.Helper()
	if _, err := a.SetStatuses(ids, s, force); err != nil {
		t.Fatalf("SetStatuses(%v): %v", s, err)
	}
}

func move(t *testing.T, a *app.App, id, parent string) {
	t.Helper()
	if _, _, err := a.Move(id, parent); err != nil {
		t.Fatalf("Move: %v", err)
	}
}

func label(t *testing.T, a *app.App, id string, add, remove []string) {
	t.Helper()
	if _, err := a.SetLabels(id, add, remove); err != nil {
		t.Fatalf("SetLabels: %v", err)
	}
}

func TestLastStep(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var child, storyB string
	withApp(t, dir, func(a *app.App) {
		storyA := mustCreate(t, a, "Story A", "")
		storyB = mustCreate(t, a, "Story B", "")
		child = mustCreate(t, a, "Child", storyA)
	})
	setRawLabels(t, dir, child, []string{task.ParentPrefix + storyB}, nil)

	withApp(t, dir, func(a *app.App) {
		if _, err := a.Command(func() (render.Summary, error) {
			_, err := a.SetStatuses([]string{child}, task.StatusDone, false)
			return render.Summary{Verb: "done", Named: []*task.Task{a.Board().Tasks[child]}}, err
		}); err != nil {
			t.Fatalf("Command: %v", err)
		}
		if subjects := boardSubjects(t, dir); subjects[1] != "tasker: heal" {
			t.Fatalf("test setup: subjects = %q, want a heal below the command", subjects)
		}
		tip, err := a.BoardTip()
		if err != nil {
			t.Fatal(err)
		}
		want := task.Step{Commits: []string{tip}, Subject: "done " + render.HeaderRef(a.Board().Tasks[child])}
		if got := a.LastStep(); !reflect.DeepEqual(got, want) {
			t.Errorf("LastStep = %+v, want %+v", got, want)
		}

		boom := errors.New("boom")
		_, err = a.Command(func() (render.Summary, error) {
			edit(t, a, child, "Renamed", "text")
			return render.Summary{Verb: "edit"}, boom
		})
		if !errors.Is(err, boom) {
			t.Fatalf("Command err = %v, want boom", err)
		}
		if got := a.LastStep(); len(got.Commits) != 2 || got.Subject != "edit" {
			t.Errorf("LastStep after a failure = %+v, want two commits of edit", got)
		}

		if got := act(t, a, func() error { return nil }); len(got.Commits) != 0 {
			t.Errorf("LastStep of a command that wrote nothing = %+v, want no commits", got)
		}
	})
}

// revertFixture is the ids of a board with something of everything: the story
// S in the category features with the task P beneath it, P's subtasks C1 and
// C2, the story Q outside any category, and the empty category bugs.
type revertFixture struct{ features, bugs, s, p, c1, c2, q string }

func newRevertFixture(t *testing.T, a *app.App) revertFixture {
	t.Helper()
	var f revertFixture
	f.features, f.bugs = newCat(t, a, "features"), newCat(t, a, "bugs")
	f.s = mustCreateCat(t, a, "S", "features")
	f.p = mustCreate(t, a, "P", f.s)
	f.c1, f.c2 = mustCreate(t, a, "C1", f.p), mustCreate(t, a, "C2", f.p)
	f.q = mustCreate(t, a, "Q", "")
	return f
}

func TestRevertFields(t *testing.T) {
	t.Parallel()

	rows := []struct {
		name string
		prep func(t *testing.T, a *app.App, f revertFixture)
		act  func(t *testing.T, a *app.App, f revertFixture)
	}{
		{name: "title", act: func(t *testing.T, a *app.App, f revertFixture) { edit(t, a, f.q, "Q2", "") }},
		{name: "description", act: func(t *testing.T, a *app.App, f revertFixture) { edit(t, a, f.q, "Q", "text") }},
		{name: "status", act: func(t *testing.T, a *app.App, f revertFixture) {
			setStatusIn(t, a, task.StatusInReview, false, f.q)
		}},
		{name: "cancel", act: func(t *testing.T, a *app.App, f revertFixture) {
			setStatusIn(t, a, task.StatusCancelled, false, f.q)
		}},
		{name: "labels", prep: func(t *testing.T, a *app.App, f revertFixture) {
			label(t, a, f.q, []string{"old", "kept"}, nil)
		}, act: func(t *testing.T, a *app.App, f revertFixture) {
			label(t, a, f.q, []string{"new"}, []string{"old"})
		}},
		{name: "todo", act: func(t *testing.T, a *app.App, f revertFixture) {
			label(t, a, f.q, []string{task.TodoLabel}, nil)
		}},
		{name: "order", act: func(t *testing.T, a *app.App, f revertFixture) {
			if _, err := a.OrderFront([]string{f.c2}); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "parent", act: func(t *testing.T, a *app.App, f revertFixture) { move(t, a, f.c1, f.q) }},
		{name: "parent pulled back by the move", prep: func(t *testing.T, a *app.App, f revertFixture) {
			setStatusIn(t, a, task.StatusDone, true, f.s)
		}, act: func(t *testing.T, a *app.App, f revertFixture) { move(t, a, f.q, f.p) }},
		{name: "out to the root", act: func(t *testing.T, a *app.App, f revertFixture) { move(t, a, f.p, "") }},
		{name: "category", act: func(t *testing.T, a *app.App, f revertFixture) {
			if _, err := a.MoveToCategory(f.s, "bugs"); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "category name", act: func(t *testing.T, a *app.App, f revertFixture) {
			if _, err := a.RenameCategory("bugs", "defects"); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "category order", act: func(t *testing.T, a *app.App, f revertFixture) {
			if _, err := a.OrderCategoriesFront([]string{"bugs"}); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "done with its subtasks", prep: func(t *testing.T, a *app.App, f revertFixture) {
			setStatusIn(t, a, task.StatusInProgress, false, f.c1)
			setStatusIn(t, a, task.StatusInReview, false, f.c2)
		}, act: func(t *testing.T, a *app.App, f revertFixture) {
			setStatusIn(t, a, task.StatusDone, true, f.s)
		}},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			withApp(t, testrepo.New(t), func(a *app.App) {
				f := newRevertFixture(t, a)
				if row.prep != nil {
					row.prep(t, a, f)
				}
				before := stateOf(a.Board())
				step := act(t, a, func() error { row.act(t, a, f); return nil })
				after := stateOf(a.Board())
				if reflect.DeepEqual(before, after) {
					t.Fatal("test setup: the action changed nothing")
				}

				undone, undo := revert(t, a, step)
				wantState(t, "undone", a, before)
				redone, _ := revert(t, a, undo)
				wantState(t, "redone", a, after)
				for _, r := range []*task.Reverted{undone, redone} {
					if len(r.Written) == 0 || len(r.Left) != 0 || len(r.Pulled) != 0 {
						t.Errorf("Reverted = %+v, want only Written", r)
					}
				}
				if len(undo.Commits) != 1 || undo.Subject != "undo x" {
					t.Errorf("the undo's step = %+v, want one commit", undo)
				}
			})
		})
	}
}

func TestRevertLeavesWhatChangedSince(t *testing.T) {
	t.Parallel()

	rows := []struct {
		name  string
		other func(t *testing.T, b *app.App, x, elsewhere string)
		want  func(x *task.Task, elsewhere string) // applied to X as it was
	}{
		{"title", func(t *testing.T, b *app.App, x, _ string) { edit(t, b, x, "theirs", "step") },
			func(x *task.Task, _ string) { x.Title = "theirs" }},
		{"description", func(t *testing.T, b *app.App, x, _ string) { edit(t, b, x, "X step", "theirs") },
			func(x *task.Task, _ string) { x.Description = "theirs" }},
		{"status", func(t *testing.T, b *app.App, x, _ string) { setStatusIn(t, b, task.StatusCancelled, false, x) },
			func(x *task.Task, _ string) { x.Status = task.StatusCancelled }},
		{"place", func(t *testing.T, b *app.App, x, elsewhere string) { move(t, b, x, elsewhere) },
			func(x *task.Task, elsewhere string) { x.ParentID = elsewhere }},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			dir := testrepo.New(t)
			withApp(t, dir, func(a *app.App) {
				home := mustCreate(t, a, "Home", "")
				away := mustCreate(t, a, "Away", "")
				elsewhere := mustCreate(t, a, "Elsewhere", "")
				x := mustCreate(t, a, "X", home)
				label(t, a, x, []string{"old"}, nil)
				want := *a.Board().Tasks[x]

				step := act(t, a, func() error {
					edit(t, a, x, "X step", "step")
					setStatusIn(t, a, task.StatusInProgress, false, x)
					move(t, a, x, away)
					label(t, a, x, []string{"new"}, []string{"old"})
					return nil
				})
				b := secondApp(t, dir)
				row.other(t, b, x, elsewhere)
				theirs := b.Board().Tasks[x]

				got, _ := revert(t, a, step)
				wantReverted(t, got, []string{x}, task.Left{ID: x, Reason: task.LeftChanged})
				row.want(&want, elsewhere)
				now := *secondApp(t, dir).Board().Tasks[x]
				if row.name == "place" {
					want.Ord = theirs.Ord
				}
				if !reflect.DeepEqual(now, want) {
					t.Errorf("X = %+v, want %+v", now, want)
				}
			})
		})
	}

	t.Run("label", func(t *testing.T) {
		t.Parallel()
		dir := testrepo.New(t)
		withApp(t, dir, func(a *app.App) {
			x := mustCreate(t, a, "X", "")
			label(t, a, x, []string{"old1", "old2"}, nil)
			step := act(t, a, func() error {
				label(t, a, x, []string{"new1", "new2"}, []string{"old1", "old2"})
				return nil
			})
			label(t, secondApp(t, dir), x, []string{"old1", "theirs"}, []string{"new1"})
			got, _ := revert(t, a, step)
			wantReverted(t, got, []string{x})
			if got, want := secondApp(t, dir).Board().Tasks[x].Labels, []string{"old1", "old2", "theirs"}; !slices.Equal(got, want) {
				t.Errorf("labels = %v, want %v", got, want)
			}
		})
	})
}

func replaceImage(t *testing.T, a *app.App, id string, number int, img picture.Prepared) {
	t.Helper()
	if _, err := a.ReplaceImage(id, number, img); err != nil {
		t.Fatalf("ReplaceImage: %v", err)
	}
}

func renameImage(t *testing.T, a *app.App, id string, number int, name string) {
	t.Helper()
	if _, err := a.RenameImage(id, number, name); err != nil {
		t.Fatalf("RenameImage: %v", err)
	}
}

func removeImages(t *testing.T, a *app.App, id string, numbers ...int) {
	t.Helper()
	if _, err := a.RemoveImages(id, numbers); err != nil {
		t.Fatalf("RemoveImages: %v", err)
	}
}

func TestRevertImages(t *testing.T) {
	t.Parallel()

	for name, row := range map[string]struct {
		had bool // the task has image 1 before the step
		act func(t *testing.T, a *app.App, x string)
	}{
		"attach":  {false, func(t *testing.T, a *app.App, x string) { attach(t, a, x, testPicture(t, "a.png", 1)) }},
		"another": {true, func(t *testing.T, a *app.App, x string) { attach(t, a, x, testPicture(t, "b.png", 2)) }},
		"replace": {true, func(t *testing.T, a *app.App, x string) { replaceImage(t, a, x, 1, testPicture(t, "", 2)) }},
		"rename":  {true, func(t *testing.T, a *app.App, x string) { renameImage(t, a, x, 1, "b") }},
		"remove":  {true, func(t *testing.T, a *app.App, x string) { removeImages(t, a, x, 1) }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := testrepo.New(t)
			withApp(t, dir, func(a *app.App) {
				x := mustCreate(t, a, "X", "")
				if row.had {
					attach(t, a, x, testPicture(t, "a.png", 1))
				}
				before, had := stateOf(a.Board()), imageLabels(t, dir, x)
				step := act(t, a, func() error { row.act(t, a, x); return nil })
				after, has := stateOf(a.Board()), imageLabels(t, dir, x)
				if slices.Equal(had, has) {
					t.Fatal("test setup: the action changed no image")
				}

				undone, undo := revert(t, a, step)
				wantReverted(t, undone, []string{x})
				wantState(t, "undone", a, before)
				if got := imageLabels(t, dir, x); !slices.Equal(got, had) {
					t.Errorf("undone: labels = %q, want %q", got, had)
				}
				redone, _ := revert(t, a, undo)
				wantReverted(t, redone, []string{x})
				wantState(t, "redone", a, after)
				if got := imageLabels(t, dir, x); !slices.Equal(got, has) {
					t.Errorf("redone: labels = %q, want %q", got, has)
				}
			})
		})
	}
}

// imageLabels is the image records of a task as they are stored.
func imageLabels(t *testing.T, dir, id string) []string {
	t.Helper()
	labels := slices.DeleteFunc(rawLabels(t, dir, id), func(l string) bool { return !strings.HasPrefix(l, task.ImagePrefix) })
	slices.Sort(labels)
	return labels
}

func TestRevertImageChangedSince(t *testing.T) {
	t.Parallel()

	for name, row := range map[string]struct {
		act, since func(t *testing.T, a *app.App, x string) // on a task with image 1
		want       []string
		silent     bool // it reads as before the step, which is nothing to report
	}{
		"attached, then renamed": {
			act:   func(t *testing.T, a *app.App, x string) { attach(t, a, x, testPicture(t, "b.png", 2)) },
			since: func(t *testing.T, a *app.App, x string) { renameImage(t, a, x, 2, "c") },
			want:  []string{"1 a.png", "2 c.png"},
		},
		"two attached, one removed": {
			act: func(t *testing.T, a *app.App, x string) {
				attach(t, a, x, testPicture(t, "b.png", 2), testPicture(t, "c.png", 3))
			},
			since: func(t *testing.T, a *app.App, x string) { removeImages(t, a, x, 2) },
			want:  []string{"1 a.png", "3 c.png"},
		},
		"attached, then removed": {
			act:    func(t *testing.T, a *app.App, x string) { attach(t, a, x, testPicture(t, "b.png", 2)) },
			since:  func(t *testing.T, a *app.App, x string) { removeImages(t, a, x, 2) },
			want:   []string{"1 a.png"},
			silent: true,
		},
		"replaced, then removed": {
			act:   func(t *testing.T, a *app.App, x string) { replaceImage(t, a, x, 1, testPicture(t, "", 2)) },
			since: func(t *testing.T, a *app.App, x string) { removeImages(t, a, x, 1) },
		},
		"renamed, then back": {
			act:    func(t *testing.T, a *app.App, x string) { renameImage(t, a, x, 1, "b") },
			since:  func(t *testing.T, a *app.App, x string) { renameImage(t, a, x, 1, "a") },
			want:   []string{"1 a.png"},
			silent: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			withApp(t, testrepo.New(t), func(a *app.App) {
				x := mustCreate(t, a, "X", "")
				attach(t, a, x, testPicture(t, "a.png", 1))
				step := act(t, a, func() error { row.act(t, a, x); return nil })
				row.since(t, a, x)

				got, _ := revert(t, a, step)
				var left []task.Left
				if !row.silent {
					left = append(left, task.Left{ID: x, Reason: task.LeftChanged})
				}
				wantReverted(t, got, nil, left...)
				wantImages(t, a, x, row.want...)
			})
		})
	}
}

// Another image, attached since, is no reason to leave the step's alone.
func TestRevertImageBesideAnother(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		x := mustCreate(t, a, "X", "")
		step := act(t, a, func() error { attach(t, a, x, testPicture(t, "a.png", 1)); return nil })
		attach(t, a, x, testPicture(t, "b.png", 2))
		got, _ := revert(t, a, step)
		wantReverted(t, got, []string{x})
		wantImages(t, a, x, "2 b.png")
	})
}

func TestRevertBrokenImageRecord(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var x string
	withApp(t, dir, func(a *app.App) { x = mustCreate(t, a, "X", "") })
	const broken = task.ImagePrefix + "1:broken"
	setRawLabels(t, dir, x, []string{broken, strangeImage(1, strings.Repeat("a", 40), "a.png").Label()}, nil)
	withApp(t, dir, func(a *app.App) {
		tip, err := a.BoardTip()
		if err != nil {
			t.Fatal(err)
		}
		got, _ := revert(t, a, task.Step{Commits: []string{tip}})
		wantReverted(t, got, []string{x})
		if got := imageLabels(t, dir, x); !slices.Equal(got, []string{broken}) {
			t.Errorf("labels = %q, want only the broken one, which nothing reads", got)
		}
	})
}

func TestRevertCreateWithImage(t *testing.T) {
	t.Parallel()

	create := func(t *testing.T, a *app.App) (x string, step task.Step) {
		t.Helper()
		step = act(t, a, func() error {
			x = mustCreate(t, a, "X", "")
			attach(t, a, x, testPicture(t, "a.png", 1), testPicture(t, "b.png", 2))
			return nil
		})
		return x, step
	}

	t.Run("as created", func(t *testing.T) {
		t.Parallel()
		withApp(t, testrepo.New(t), func(a *app.App) {
			x, step := create(t, a)
			after := stateOf(a.Board())
			undone, undo := revert(t, a, step)
			wantReverted(t, undone, []string{x})
			if undone.Instead != "" || a.Board().Tasks[x] != nil {
				t.Errorf("Reverted = %+v, want the task removed", undone)
			}
			redone, _ := revert(t, a, undo)
			wantReverted(t, redone, []string{x})
			wantState(t, "redone", a, after)
			files, missing, err := a.ImageFiles(x, nil)
			if err != nil || len(files) != 2 || len(missing) != 0 {
				t.Errorf("ImageFiles = %d files, %v, %v, want both images", len(files), missing, err)
			}
		})
	})

	for name, since := range map[string]func(t *testing.T, a *app.App, x string){
		"another attached": func(t *testing.T, a *app.App, x string) { attach(t, a, x, testPicture(t, "c.png", 3)) },
		"one renamed":      func(t *testing.T, a *app.App, x string) { renameImage(t, a, x, 1, "c") },
		"one removed":      func(t *testing.T, a *app.App, x string) { removeImages(t, a, x, 1) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			withApp(t, testrepo.New(t), func(a *app.App) {
				x, step := create(t, a)
				since(t, a, x)
				got, _ := revert(t, a, step)
				wantReverted(t, got, []string{x})
				if got.Instead != cancelChanged {
					t.Fatalf("Instead = %q, want %q", got.Instead, cancelChanged)
				}
				wantStatus(t, a.Board(), "X", x, task.StatusCancelled)
			})
		})
	}
}

func TestRevertPlace(t *testing.T) {
	t.Parallel()

	t.Run("reordered since", func(t *testing.T) {
		t.Parallel()
		withApp(t, testrepo.New(t), func(a *app.App) {
			f := newRevertFixture(t, a)
			mustCreate(t, a, "Q1", f.q)
			before := stateOf(a.Board())
			step := act(t, a, func() error { move(t, a, f.c1, f.q); return nil })
			moved := a.Board().Tasks[f.c1].Ord
			if _, err := a.OrderFront([]string{f.c1}); err != nil {
				t.Fatal(err)
			}
			if a.Board().Tasks[f.c1].Ord == moved {
				t.Fatal("test setup: the reorder changed nothing")
			}
			got, _ := revert(t, a, step)
			wantReverted(t, got, []string{f.c1})
			wantState(t, "undone", a, before)
		})
	})

	t.Run("only the order, reordered since", func(t *testing.T) {
		t.Parallel()
		withApp(t, testrepo.New(t), func(a *app.App) {
			f := newRevertFixture(t, a)
			c3 := mustCreate(t, a, "C3", f.p)
			step := act(t, a, func() error { _, err := a.OrderFront([]string{c3}); return err })
			if _, err := a.Order(f.c1, []string{c3}); err != nil {
				t.Fatal(err)
			}
			theirs := stateOf(a.Board())
			got, _ := revert(t, a, step)
			wantReverted(t, got, nil, task.Left{ID: c3, Reason: task.LeftChanged})
			wantState(t, "undone", a, theirs)
		})
	})

	// A place the step took X out of, and what became of it since.
	gone := []struct {
		name   string
		act    func(t *testing.T, a *app.App, f revertFixture)
		since  func(t *testing.T, dir string, a *app.App, f revertFixture)
		moved  func(f revertFixture) string
		reason string
	}{
		{"parent removed", func(t *testing.T, a *app.App, f revertFixture) { move(t, a, f.p, "") },
			func(t *testing.T, _ string, a *app.App, f revertFixture) {
				if _, err := a.Delete(f.s, false); err != nil {
					t.Fatal(err)
				}
			}, func(f revertFixture) string { return f.p }, task.LeftNoParent},
		{"parent unreadable", func(t *testing.T, a *app.App, f revertFixture) { move(t, a, f.p, "") },
			func(t *testing.T, dir string, _ *app.App, f revertFixture) { testrepo.MakeNewer(t, dir, f.s) },
			func(f revertFixture) string { return f.p }, task.LeftChanged},
		{"category removed", func(t *testing.T, a *app.App, f revertFixture) {
			if _, err := a.MoveToCategory(f.s, "bugs"); err != nil {
				t.Fatal(err)
			}
		}, func(t *testing.T, _ string, a *app.App, _ revertFixture) {
			if err := a.RemoveCategory("features"); err != nil {
				t.Fatal(err)
			}
		}, func(f revertFixture) string { return f.s }, task.LeftNoParent},
		{"parent below the task", func(t *testing.T, a *app.App, f revertFixture) { move(t, a, f.p, "") },
			func(t *testing.T, _ string, a *app.App, f revertFixture) { move(t, a, f.s, f.c1) },
			func(f revertFixture) string { return f.p }, task.LeftChanged},
	}
	for _, row := range gone {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			dir := testrepo.New(t)
			withApp(t, dir, func(a *app.App) {
				f := newRevertFixture(t, a)
				step := act(t, a, func() error { row.act(t, a, f); return nil })
				row.since(t, dir, a, f)
				theirs := stateOf(boardOf(t, dir)) // the revert has to reload by itself
				got, _ := revert(t, a, step)
				wantReverted(t, got, nil, task.Left{ID: row.moved(f), Reason: row.reason})
				wantState(t, "undone", a, theirs)
			})
		})
	}

	// Each goes back under what the other was under: no order of single
	// moves may find a loop that the whole does not have.
	t.Run("two tasks trading places", func(t *testing.T) {
		t.Parallel()
		withApp(t, testrepo.New(t), func(a *app.App) {
			f := newRevertFixture(t, a)
			before := stateOf(a.Board())
			step := act(t, a, func() error {
				move(t, a, f.p, "")
				move(t, a, f.s, f.p)
				return nil
			})
			after := stateOf(a.Board())
			_, undo := revert(t, a, step)
			wantState(t, "undone", a, before)
			revert(t, a, undo)
			wantState(t, "redone", a, after)
		})
	})
}

func TestRevertAlreadyBack(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		f := newRevertFixture(t, a)
		nothing := func(name string, step task.Step) {
			t.Helper()
			tip, err := a.BoardTip()
			if err != nil {
				t.Fatal(err)
			}
			got, _ := revert(t, a, step)
			if !reflect.DeepEqual(got, &task.Reverted{}) {
				t.Errorf("%s: Reverted = %+v, want nothing", name, got)
			}
			if now, err := a.BoardTip(); err != nil || now != tip {
				t.Errorf("%s: the board moved to %s, %v", name, now, err)
			}
		}

		step := act(t, a, func() error {
			edit(t, a, f.c1, "C1 step", "step")
			setStatusIn(t, a, task.StatusDone, false, f.c1)
			move(t, a, f.c2, f.q)
			label(t, a, f.c1, []string{"new"}, nil)
			return nil
		})
		edit(t, a, f.c1, "C1", "")
		setStatusIn(t, a, task.StatusPending, false, f.c1)
		label(t, a, f.c1, nil, []string{"new"})
		move(t, a, f.c2, f.p)
		nothing("put back by hand", step)

		step = act(t, a, func() error { return a.AddComment(f.c1, "a comment") })
		if len(step.Commits) == 0 {
			t.Fatal("test setup: the comment made no step")
		}
		nothing("comments only", step)
	})
}

func TestRevertStatusOverOpenSubtask(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		f := newRevertFixture(t, a)
		step := act(t, a, func() error { setStatusIn(t, a, task.StatusDone, true, f.p); return nil })
		_, undo := revert(t, a, step)
		mustCreate(t, a, "Theirs", f.p)

		got, _ := revert(t, a, undo)
		if !slices.Equal(got.Left, []task.Left{{ID: f.p, Reason: task.LeftOpen}}) {
			t.Errorf("Left = %v, want P over its open subtask", got.Left)
		}
		if len(got.Written) != 2 || !slices.Contains(got.Written, f.c1) || !slices.Contains(got.Written, f.c2) {
			t.Errorf("Written = %v, want C1 and C2", got.Written)
		}
		wantStatus(t, a.Board(), a.Board().Tasks[f.p].Title, f.p, task.StatusPending)
		wantStatus(t, a.Board(), a.Board().Tasks[f.c1].Title, f.c1, task.StatusDone)
		wantStatus(t, a.Board(), a.Board().Tasks[f.c2].Title, f.c2, task.StatusDone)
	})
}

// A status left alone counts for the tasks above it as it stays: C1 cannot
// be done again over a subtask in review, and so P, which could be in review
// over that subtask, cannot over C1.
func TestRevertStatusOverOneLeftAlone(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		f := newRevertFixture(t, a)
		step := act(t, a, func() error {
			setStatusIn(t, a, task.StatusDone, false, f.c1, f.c2)
			setStatusIn(t, a, task.StatusInReview, false, f.p)
			return nil
		})
		_, undo := revert(t, a, step)
		theirs := mustCreate(t, a, "Theirs", f.c1)
		setStatusIn(t, a, task.StatusInReview, false, theirs)

		got, _ := revert(t, a, undo)
		if len(got.Left) != 2 || !slices.Contains(got.Left, task.Left{ID: f.c1, Reason: task.LeftOpen}) ||
			!slices.Contains(got.Left, task.Left{ID: f.p, Reason: task.LeftOpen}) {
			t.Errorf("Left = %v, want C1 and P", got.Left)
		}
		if !slices.Equal(got.Written, []string{f.c2}) || len(got.Pulled) != 0 {
			t.Errorf("Reverted = %+v, want C2 written", got)
		}
	})
}

func TestRevertPullsBackClosedParent(t *testing.T) {
	t.Parallel()

	rows := []struct {
		name string
		act  func(t *testing.T, a *app.App, f revertFixture)
	}{
		{"undoing a done", func(t *testing.T, a *app.App, f revertFixture) {
			setStatusIn(t, a, task.StatusDone, false, f.c1)
		}},
		{"undoing a move", func(t *testing.T, a *app.App, f revertFixture) { move(t, a, f.c1, f.q) }},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			dir := testrepo.New(t)
			withApp(t, dir, func(a *app.App) {
				f := newRevertFixture(t, a)
				step := act(t, a, func() error { row.act(t, a, f); return nil })
				setStatusIn(t, a, task.StatusDone, false, f.c2, f.p, f.s)
				act(t, a, func() error { return nil }) // heals what the moves left
				closed := stateOf(a.Board())
				commits := len(boardSubjects(t, dir))

				got, undo := revert(t, a, step)
				wantReverted(t, got, []string{f.c1})
				if want := []string{f.p, f.s}; !slices.Equal(idsOf(got.Pulled), want) {
					t.Errorf("Pulled = %v, want %v", idsOf(got.Pulled), want)
				}
				for _, p := range got.Pulled {
					if p != a.Board().Tasks[p.ID] {
						t.Errorf("pulled %q is not the task as it reads now", p.Title)
					}
				}
				wantStatus(t, a.Board(), a.Board().Tasks[f.c1].Title, f.c1, task.StatusPending)
				wantStatus(t, a.Board(), a.Board().Tasks[f.c2].Title, f.c2, task.StatusDone)
				wantStatus(t, a.Board(), a.Board().Tasks[f.p].Title, f.p, task.StatusInProgress)
				wantStatus(t, a.Board(), a.Board().Tasks[f.s].Title, f.s, task.StatusInProgress)
				if a.Board().Tasks[f.c1].ParentID != f.p {
					t.Error("C1 is not back under P")
				}

				act(t, a, func() error { return nil })
				if n := len(boardSubjects(t, dir)); n != commits+1 {
					t.Errorf("%d commits, want one and no heal after it", n-commits)
				}
				revert(t, a, undo)
				wantState(t, "redone", a, closed)
			})
		})
	}
}

func TestRevertCategoryNameTaken(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		f := newRevertFixture(t, a)
		step := act(t, a, func() error { _, err := a.RenameCategory("bugs", "defects"); return err })
		newCat(t, a, "Bugs")
		theirs := stateOf(a.Board())
		got, _ := revert(t, a, step)
		wantReverted(t, got, nil, task.Left{ID: f.bugs, Reason: task.LeftNameTaken, Category: true})
		wantState(t, "undone", a, theirs)
	})
}

func TestRevertGoneCategory(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		f := newRevertFixture(t, a)
		step := act(t, a, func() error { _, err := a.RenameCategory("bugs", "defects"); return err })
		if err := a.RemoveCategory("defects"); err != nil {
			t.Fatal(err)
		}
		got, undo := revert(t, a, step)
		wantReverted(t, got, nil, task.Left{ID: f.bugs, Reason: task.LeftChanged, Category: true})
		if len(undo.Commits) != 0 {
			t.Errorf("the undo wrote %v", undo.Commits)
		}
	})
}

// A closed task whose alias another took gets a new one when an undo reopens
// it; the redo takes that back too, and the undo of the redo returns it
// unless it is taken.
func TestRevertAlias(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var x, other, alias string
	var step, undo, redo task.Step
	withApp(t, dir, func(a *app.App) {
		x, other = mustCreate(t, a, "X", ""), mustCreate(t, a, "Other", "")
		if x > other { // of two claims to an alias the lower id wins
			x, other = other, x
		}
		step = act(t, a, func() error { setStatusIn(t, a, task.StatusDone, false, x); return nil })
		alias = a.Board().Tasks[x].Alias
	})
	setRawLabels(t, dir, x, nil, []string{task.AliasPrefix + alias})
	withApp(t, dir, func(a *app.App) {
		_, undo = revert(t, a, step)
		if alias = a.Board().Tasks[x].Alias; alias == "" {
			t.Fatal("the reopened task has no alias")
		}
		if n := len(undo.Commits); n != 1 {
			t.Errorf("the undo made %d commits, want the alias folded into one", n)
		}
		_, redo = revert(t, a, undo)
		if got := a.Board().Tasks[x].Alias; got != "" {
			t.Errorf("alias = %q after the redo, want none", got)
		}
	})
	setRawLabels(t, dir, other, []string{task.AliasPrefix + alias},
		[]string{task.AliasPrefix + boardOf(t, dir).Tasks[other].Alias})
	withApp(t, dir, func(a *app.App) {
		got, _ := revert(t, a, redo)
		wantReverted(t, got, []string{x})
		if got := a.Board().Tasks[other].Alias; got != alias {
			t.Errorf("the other's alias = %q, want it to keep %q", got, alias)
		}
		if got := a.Board().Tasks[x].Alias; got == "" || got == alias {
			t.Errorf("alias = %q, want a new one", got)
		}
	})
}

func TestRevertInterleaved(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		x, y := mustCreate(t, a, "X", ""), mustCreate(t, a, "Y", "")
		b := secondApp(t, dir)
		step := act(t, a, func() error {
			setStatusIn(t, a, task.StatusInProgress, false, x)
			edit(t, b, y, "Y theirs", "theirs")
			label(t, b, x, []string{"theirs"}, nil)
			setStatusIn(t, a, task.StatusDone, false, x)
			return nil
		})
		if len(step.Commits) != 3 { // a label, then a label and the closed state
			t.Fatalf("test setup: the step has %d commits, want 3 of its own", len(step.Commits))
		}
		got, undo := revert(t, a, step)
		wantReverted(t, got, []string{x})
		check := func(what string, s task.Status) {
			t.Helper()
			wantStatus(t, a.Board(), a.Board().Tasks[x].Title, x, s)
			if got := a.Board().Tasks[x].Labels; !slices.Equal(got, []string{"theirs"}) {
				t.Errorf("%s: X's labels = %v, want the other's", what, got)
			}
			if got := a.Board().Tasks[y]; got.Title != "Y theirs" || got.Description != "theirs" {
				t.Errorf("%s: Y = %+v, want the other's writes", what, got)
			}
		}
		check("undone", task.StatusPending)
		revert(t, a, undo)
		check("redone", task.StatusDone)
	})
}

func TestRevertGoneTask(t *testing.T) {
	t.Parallel()

	rows := map[string]func(t *testing.T, dir string, a *app.App, id string){
		"removed": func(t *testing.T, _ string, a *app.App, id string) {
			if _, err := a.Delete(id, false); err != nil {
				t.Fatal(err)
			}
		},
		"removed by another": func(t *testing.T, dir string, _ *app.App, id string) {
			if _, err := secondApp(t, dir).Delete(id, false); err != nil {
				t.Fatal(err)
			}
		},
		"newer":   func(t *testing.T, dir string, _ *app.App, id string) { testrepo.MakeNewer(t, dir, id) },
		"damaged": func(t *testing.T, dir string, _ *app.App, id string) { testrepo.Damage(t, dir, id) },
	}
	for name, lose := range rows {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := testrepo.New(t)
			withApp(t, dir, func(a *app.App) {
				x, y, z := mustCreate(t, a, "X", ""), mustCreate(t, a, "Y", ""), mustCreate(t, a, "Z", "")
				step := act(t, a, func() error {
					setStatusIn(t, a, task.StatusDone, false, x, y, z)
					return nil
				})
				lose(t, dir, a, y)

				got, _ := revert(t, a, step)
				if len(got.Written) != 2 || !slices.Contains(got.Written, x) || !slices.Contains(got.Written, z) {
					t.Errorf("Written = %v, want X and Z", got.Written)
				}
				if !slices.Equal(got.Left, []task.Left{{ID: y, Reason: task.LeftChanged}}) {
					t.Errorf("Left = %v, want Y", got.Left)
				}
				wantStatus(t, a.Board(), a.Board().Tasks[x].Title, x, task.StatusPending)
				wantStatus(t, a.Board(), a.Board().Tasks[z].Title, z, task.StatusPending)
			})
		})
	}
}

func TestRevertFailsMidway(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		f := newRevertFixture(t, a)
		before := stateOf(a.Board())
		step := act(t, a, func() error { setStatusIn(t, a, task.StatusDone, true, f.p); return nil })
		after := stateOf(a.Board())

		boom := errors.New("boom")
		writes := 0
		a.SetWriteForTest(func(_ string, _ task.Status, next func() error) error {
			if writes++; writes == 2 {
				return boom
			}
			return next()
		})
		var got *task.Reverted
		_, err := a.Command(func() (render.Summary, error) {
			var err error
			got, err = a.Revert(step, 0)
			return render.Summary{Verb: "undo x"}, err
		})
		if !errors.Is(err, boom) {
			t.Fatalf("Command err = %v, want boom", err)
		}
		wantReverted(t, got, []string{f.p})
		wantStatus(t, a.Board(), a.Board().Tasks[f.p].Title, f.p, task.StatusPending)
		first := a.LastStep()
		if len(first.Commits) == 0 || first.Subject != "undo x" {
			t.Errorf("LastStep = %+v, want the commits that landed", first)
		}

		a.SetWriteForTest(nil)
		got, second := revert(t, a, step)
		if len(got.Written) != 2 || len(got.Left) != 0 {
			t.Errorf("the second try = %+v, want C1 and C2 written", got)
		}
		wantState(t, "undone", a, before)

		both := task.Step{Commits: append(first.Commits, second.Commits...)}
		revert(t, a, both)
		wantState(t, "redone", a, after)
	})
}

// The write landed: the result is whole, the pulled parents as they were set.
func TestRevertFailedReadBack(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		f := newRevertFixture(t, a)
		step := act(t, a, func() error { setStatusIn(t, a, task.StatusDone, false, f.c1); return nil })
		setStatusIn(t, a, task.StatusDone, false, f.c2, f.p)

		a.SetReloadForTest(func(func() error) error { return errors.New("boom") })
		var got *task.Reverted
		_, err := a.Command(func() (render.Summary, error) {
			var err error
			got, err = a.Revert(step, 0)
			return render.Summary{Verb: "undo x"}, err
		})
		if !errors.Is(err, app.ErrReadBack) {
			t.Fatalf("Command err = %v, want ErrReadBack", err)
		}
		wantReverted(t, got, []string{f.c1})
		if len(got.Pulled) != 1 || got.Pulled[0].ID != f.p || got.Pulled[0].Status != task.StatusInProgress {
			t.Errorf("Pulled = %+v, want P in progress", got.Pulled)
		}
	})
}

// Moves go shallowest first, so one that fails leaves no loop behind it. With
// the reload failing too, the error must not say that everything landed.
func TestRevertFailsBetweenMoves(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		f := newRevertFixture(t, a)
		step := act(t, a, func() error {
			move(t, a, f.p, "")
			move(t, a, f.s, f.p)
			return nil
		})
		boom := errors.New("boom")
		moves := 0
		a.SetPlaceForTest(func(_ string, next func() error) error {
			if moves++; moves == 2 {
				return boom
			}
			return next()
		})
		a.SetReloadForTest(func(func() error) error { return errors.New("unreadable") })

		var got *task.Reverted
		_, err := a.Command(func() (render.Summary, error) {
			var err error
			got, err = a.Revert(step, 0)
			return render.Summary{Verb: "undo x"}, err
		})
		if !errors.Is(err, boom) || errors.Is(err, app.ErrReadBack) {
			t.Errorf("Command err = %v, want boom and not ErrReadBack", err)
		}
		wantReverted(t, got, []string{f.s})
		b := boardOf(t, dir)
		if len(b.Repairs) != 0 || b.Tasks[f.s].ParentID != "" || b.Tasks[f.p].ParentID != "" {
			t.Errorf("S is under %q and P under %q, want both at the root and nothing to repair: %+v",
				b.Tasks[f.s].ParentID, b.Tasks[f.p].ParentID, b.Repairs)
		}
	})
}

// The board is loaded again when another process wrote after the command began,
// whose write must read as changed since, and only then.
func TestRevertReloadsWhenAnotherWrote(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		x := mustCreate(t, a, "X", "")
		step := act(t, a, func() error { edit(t, a, x, "X2", ""); return nil })
		revertAfter := func(first func()) (got *task.Reverted, reloaded bool) {
			t.Helper()
			if _, err := a.Command(func() (render.Summary, error) {
				before := a.Board()
				first()
				var err error
				got, err = a.Revert(step, 0)
				reloaded = a.Board() != before
				return render.Summary{Verb: "undo x"}, err
			}); err != nil {
				t.Fatalf("Revert: %v", err)
			}
			return got, reloaded
		}

		got, reloaded := revertAfter(func() {
			withApp(t, dir, func(other *app.App) { edit(t, other, x, "Theirs", "") })
		})
		wantReverted(t, got, nil, task.Left{ID: x, Reason: task.LeftChanged})
		if title := a.Board().Tasks[x].Title; !reloaded || title != "Theirs" {
			t.Errorf("reloaded = %v, title = %q, want the other's", reloaded, title)
		}

		got, reloaded = revertAfter(func() {})
		wantReverted(t, got, nil, task.Left{ID: x, Reason: task.LeftChanged})
		if reloaded {
			t.Error("the board was loaded again though nobody wrote")
		}
	})
}

// A repair another process made necessary is no part of the undo.
func TestRevertOnAStaleBoardThatNeedsARepair(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		p, child, x := mustCreate(t, a, "P", ""), mustCreate(t, a, "Child", ""), mustCreate(t, a, "X", "")
		setStatusIn(t, a, task.StatusDone, false, p)
		step := act(t, a, func() error { edit(t, a, x, "X2", ""); return nil })
		setRawLabels(t, dir, child, []string{task.ParentPrefix + p}, nil)

		got, undo := revert(t, a, step)
		wantReverted(t, got, []string{x})
		if len(undo.Commits) != 1 {
			t.Errorf("the undo made %d commits, want 1", len(undo.Commits))
		}
		wantStatus(t, a.Board(), "P", p, task.StatusInProgress)

		got, _ = revert(t, a, undo)
		wantReverted(t, got, []string{x})
		wantStatus(t, a.Board(), "P", p, task.StatusInProgress)
	})
}

// Wherever a revert that moves work under a closed parent fails, no heal is
// needed after it, so the tries together redo to the board as it was.
func TestRevertFailsAroundAMove(t *testing.T) {
	t.Parallel()

	boom := errors.New("boom")
	cases := []struct {
		name string
		// step makes the step to revert: it puts the open C1 back under P,
		// which is closed, and so is S above it.
		step func(t *testing.T, a *app.App, f revertFixture) task.Step
	}{
		{"parents closed since", func(t *testing.T, a *app.App, f revertFixture) task.Step {
			step := act(t, a, func() error { move(t, a, f.c1, f.q); return nil })
			setStatusIn(t, a, task.StatusDone, false, f.c2, f.p, f.s)
			return step
		}},
		{"parents closed by the step", func(t *testing.T, a *app.App, f revertFixture) task.Step {
			move(t, a, f.c1, f.q)
			setStatusIn(t, a, task.StatusDone, false, f.c2, f.p, f.s)
			step := act(t, a, func() error { move(t, a, f.c1, f.p); return nil })
			_, undo := revert(t, a, step)
			return undo
		}},
	}
	fails := []struct {
		name string
		set  func(a *app.App)
	}{
		{"between the parents", func(a *app.App) {
			writes := 0
			a.SetWriteForTest(func(_ string, _ task.Status, next func() error) error {
				if writes++; writes == 2 {
					return boom
				}
				return next()
			})
		}},
		{"before the move", func(a *app.App) {
			a.SetPlaceForTest(func(string, func() error) error { return boom })
		}},
		{"after the move", func(a *app.App) {
			a.SetPlaceForTest(func(_ string, next func() error) error { return errors.Join(next(), boom) })
		}},
	}
	for _, c := range cases {
		for _, fail := range fails {
			t.Run(c.name+", "+fail.name, func(t *testing.T) {
				dir := testrepo.New(t)
				withApp(t, dir, func(a *app.App) {
					f := newRevertFixture(t, a)
					step := c.step(t, a, f)
					act(t, a, func() error { return nil }) // heals what the setup left
					after := stateOf(a.Board())
					subjects := len(boardSubjects(t, dir))

					fail.set(a)
					_, err := a.Command(func() (render.Summary, error) {
						_, err := a.Revert(step, 0)
						return render.Summary{Verb: "undo x"}, err
					})
					if !errors.Is(err, boom) {
						t.Fatalf("Command err = %v, want boom", err)
					}
					first := a.LastStep()
					if n := len(boardOf(t, dir).Repairs); n != 0 {
						t.Errorf("the failed try left %d repairs, want none", n)
					}

					a.SetWriteForTest(nil)
					a.SetPlaceForTest(nil)
					_, second := revert(t, a, step)
					wantStatus(t, a.Board(), "P", f.p, task.StatusInProgress)
					if got := a.Board().Tasks[f.c1].ParentID; got != f.p {
						t.Errorf("C1 is under %q, want P", got)
					}
					all := task.Step{Commits: slices.Concat(first.Commits, second.Commits)}
					if n := len(boardSubjects(t, dir)) - subjects; n != len(all.Commits) {
						t.Errorf("the tries made %d commits, want only their own %d", n, len(all.Commits))
					}

					revert(t, a, all)
					wantState(t, "redone", a, after)
				})
			})
		}
	}
}

// A parent the undo pulls back is reported as that alone, unless something
// else of it was left.
func TestRevertPullsBackATaskOfTheStep(t *testing.T) {
	t.Parallel()

	for _, renamed := range []bool{false, true} {
		name := "status alone"
		if renamed {
			name = "title changed since too"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			withApp(t, testrepo.New(t), func(a *app.App) {
				f := newRevertFixture(t, a)
				step := act(t, a, func() error {
					edit(t, a, f.p, "P2", "")
					setStatusIn(t, a, task.StatusDone, true, f.p)
					return nil
				})
				title, written := "P2", []string{f.p, f.c1, f.c2}
				var left []task.Left
				if renamed {
					title, written = "Theirs", []string{f.c1, f.c2}
					left = []task.Left{{ID: f.p, Reason: task.LeftChanged}}
				}
				edit(t, a, f.p, title, "")
				setStatusIn(t, a, task.StatusCancelled, false, f.p)

				got, _ := revert(t, a, step)
				slices.Sort(got.Written)
				slices.Sort(written)
				wantReverted(t, got, written, left...)
				if want := []string{f.p}; !slices.Equal(idsOf(got.Pulled), want) {
					t.Errorf("Pulled = %v, want P", idsOf(got.Pulled))
				}
				wantStatus(t, a.Board(), "P", f.p, task.StatusInProgress)
			})
		})
	}

	t.Run("nothing else written", func(t *testing.T) {
		t.Parallel()
		withApp(t, testrepo.New(t), func(a *app.App) {
			f := newRevertFixture(t, a)
			step := act(t, a, func() error { setStatusIn(t, a, task.StatusDone, true, f.p); return nil })
			setStatusIn(t, a, task.StatusCancelled, false, f.p)
			got, _ := revert(t, a, step)
			if slices.Contains(got.Written, f.p) || len(got.Written) != 2 || len(got.Left) != 0 {
				t.Errorf("Reverted = %+v, want C1 and C2 written and nothing left", got)
			}
			if want := []string{f.p}; !slices.Equal(idsOf(got.Pulled), want) {
				t.Errorf("Pulled = %v, want P", idsOf(got.Pulled))
			}
		})
	})
}

// The alias a reopened task got goes when the task is closed again, and not
// before: an open task has one.
func TestRevertKeepsTheAliasOfAnOpenTask(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T, a *app.App, dir string) (x string, undo task.Step) {
		x = mustCreate(t, a, "X", "")
		step := act(t, a, func() error { setStatusIn(t, a, task.StatusDone, false, x); return nil })
		setRawLabels(t, dir, x, nil, []string{task.AliasPrefix + a.Board().Tasks[x].Alias})
		_, undo = revert(t, a, step)
		return x, undo
	}

	t.Run("status changed since", func(t *testing.T) {
		dir := testrepo.New(t)
		withApp(t, dir, func(a *app.App) {
			x, undo := setup(t, a, dir)
			setStatusIn(t, a, task.StatusInProgress, false, x)
			alias := a.Board().Tasks[x].Alias

			got, _ := revert(t, a, undo)
			wantReverted(t, got, nil, task.Left{ID: x, Reason: task.LeftChanged})
			if now := a.Board().Tasks[x].Alias; now != alias {
				t.Errorf("alias = %q, want %q kept", now, alias)
			}
		})
	})

	t.Run("closing it fails", func(t *testing.T) {
		dir := testrepo.New(t)
		withApp(t, dir, func(a *app.App) {
			_, undo := setup(t, a, dir)
			a.SetWriteForTest(func(string, task.Status, func() error) error { return errors.New("boom") })
			if _, err := a.Command(func() (render.Summary, error) {
				_, err := a.Revert(undo, 0)
				return render.Summary{Verb: "redo x"}, err
			}); err == nil {
				t.Fatal("Command err = nil, want boom")
			}
			if b := boardOf(t, dir); len(b.Repairs) != 0 {
				t.Errorf("repairs = %+v, want none", b.Repairs)
			}
		})
	})
}

// A write that fails may have landed in part, so the board is read again.
func TestRevertReloadsAfterItsFirstWriteFails(t *testing.T) {
	t.Parallel()

	withApp(t, testrepo.New(t), func(a *app.App) {
		x := mustCreate(t, a, "X", "")
		step := act(t, a, func() error { setStatusIn(t, a, task.StatusDone, false, x); return nil })
		boom := errors.New("boom")
		a.SetWriteForTest(func(_ string, _ task.Status, next func() error) error { return errors.Join(next(), boom) })
		_, err := a.Command(func() (render.Summary, error) {
			_, err := a.Revert(step, 0)
			return render.Summary{Verb: "undo x"}, err
		})
		if !errors.Is(err, boom) {
			t.Fatalf("Command err = %v, want boom", err)
		}
		wantStatus(t, a.Board(), "X", x, task.StatusPending)
	})
}

// A write by another between the plan and the revert's own write stays, and
// the next try leaves that field alone.
func TestRevertFieldWrittenToMeanwhile(t *testing.T) {
	t.Parallel()

	text := func(s string) *string { return &s }
	rows := map[string]struct {
		step, other func(t *testing.T, a *app.App, x, r string)
		theirs      func(b *task.Board, x *task.Task) bool
	}{
		"title": {
			func(t *testing.T, a *app.App, x, _ string) { edit(t, a, x, "X2", "") },
			func(t *testing.T, a *app.App, x, _ string) { edit(t, a, x, "Theirs", "") },
			func(_ *task.Board, x *task.Task) bool { return x.Title == "Theirs" },
		},
		"description": {
			func(t *testing.T, a *app.App, x, _ string) { edit(t, a, x, "X", "mine") },
			func(t *testing.T, a *app.App, x, _ string) {
				if _, err := a.Edit(x, nil, text("theirs")); err != nil {
					t.Fatal(err)
				}
			},
			func(_ *task.Board, x *task.Task) bool { return x.Description == "theirs" },
		},
		"place": {
			func(t *testing.T, a *app.App, x, _ string) { move(t, a, x, "") },
			func(t *testing.T, a *app.App, x, r string) { move(t, a, x, r) },
			func(b *task.Board, x *task.Task) bool {
				return b.Tasks[x.ParentID] != nil && b.Tasks[x.ParentID].Title == "R"
			},
		},
		"status": {
			func(t *testing.T, a *app.App, x, _ string) { setStatusIn(t, a, task.StatusInProgress, false, x) },
			func(t *testing.T, a *app.App, x, _ string) { setStatusIn(t, a, task.StatusInReview, false, x) },
			func(_ *task.Board, x *task.Task) bool { return x.Status == task.StatusInReview },
		},
	}
	for name, row := range rows {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := testrepo.New(t)
			withApp(t, dir, func(a *app.App) {
				q, r := mustCreate(t, a, "Q", ""), mustCreate(t, a, "R", "")
				first, x := mustCreate(t, a, "First", ""), mustCreate(t, a, "X", "")
				move(t, a, x, q)
				step := act(t, a, func() error {
					move(t, a, first, q)
					row.step(t, a, x, r)
					return nil
				})

				b, wrote := secondApp(t, dir), false
				a.SetPlaceForTest(func(id string, next func() error) error {
					if id == first && !wrote {
						wrote = true
						row.other(t, b, x, r)
					}
					return next()
				})
				if _, err := tryRevert(a, step, 0); !errors.Is(err, gitbug.ErrWrittenSince) {
					t.Fatalf("err = %v, want ErrWrittenSince", err)
				}
				if board := a.Board(); !row.theirs(board, board.Tasks[x]) {
					t.Errorf("X = %+v, want the other's write", board.Tasks[x])
				}
				got, _ := revert(t, a, step)
				wantReverted(t, got, nil, task.Left{ID: x, Reason: task.LeftChanged})
				if board := a.Board(); !row.theirs(board, board.Tasks[x]) {
					t.Errorf("X = %+v after another try, want the other's write", board.Tasks[x])
				}
			})
		})
	}
}

// What another writes to the rest of a task is no reason to refuse.
func TestRevertBesideAnothersWrite(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		q, x := mustCreate(t, a, "Q", ""), mustCreate(t, a, "X", "")
		step := act(t, a, func() error { move(t, a, x, q); return nil })
		b := secondApp(t, dir)
		a.SetPlaceForTest(func(_ string, next func() error) error {
			edit(t, b, x, "Theirs", "theirs")
			return next()
		})
		got, _ := revert(t, a, step)
		wantReverted(t, got, []string{x})
		if now := a.Board().Tasks[x]; now.ParentID != "" || now.Title != "Theirs" {
			t.Errorf("X = %+v, want it at the root with the other's title", now)
		}
	})
}
