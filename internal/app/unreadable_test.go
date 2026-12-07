package app_test

import (
	"errors"
	"math/rand"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestReloadBuildsStubs(t *testing.T) {
	if !testrepo.BoardStorage() {
		t.Skip("board storage only")
	}
	dir := testrepo.New(t)
	var parent, child string
	withApp(t, dir, func(a *app.App) {
		parent = mustCreate(t, a, "Parent", "")
		child = mustCreate(t, a, "Child", parent)
	})
	testrepo.MakeNewer(t, dir, parent)

	b := boardOf(t, dir)
	stub := b.Tasks[parent]
	if stub == nil || stub.Unreadable == nil || !stub.Unreadable.Newer {
		t.Fatalf("parent = %+v, want a newer stub", stub)
	}
	kids := b.Children[parent]
	if len(kids) != 1 || kids[0].ID != child {
		t.Errorf("children of the stub = %v, want [%s]", kids, child)
	}
	if b.Tasks[child].ParentID != parent {
		t.Errorf("child's parent = %q, want %q", b.Tasks[child].ParentID, parent)
	}
}

// stubFixture is a story P with subtask K and K's own subtask L, P then made
// unreadable by a newer tasker.
func stubFixture(t *testing.T) (dir, p, k, l string) {
	t.Helper()
	if !testrepo.BoardStorage() {
		t.Skip("board storage only")
	}
	dir = testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		p = mustCreate(t, a, "P", "")
		k = mustCreate(t, a, "K", p)
		l = mustCreate(t, a, "L", k)
	})
	testrepo.MakeNewer(t, dir, p)
	return dir, p, k, l
}

func TestEveryWriteRefusesAStub(t *testing.T) {
	dir, p, k, _ := stubFixture(t)
	before := testrepo.BoardFolder(t, dir, p)

	writes := map[string]func(a *app.App) error{
		"SetStatuses": func(a *app.App) error { _, err := a.SetStatuses([]string{p}, task.StatusDone, false); return err },
		"Edit": func(a *app.App) error {
			s := "x"
			_, err := a.Edit(p, &s, nil)
			return err
		},
		"Move out":       func(a *app.App) error { _, _, err := a.Move(p, ""); return err },
		"Move under":     func(a *app.App) error { _, _, err := a.Move(k, p); return err },
		"Order anchor":   func(a *app.App) error { _, err := a.Order(p, []string{k}); return err },
		"Order moved":    func(a *app.App) error { _, err := a.Order(k, []string{p}); return err },
		"OrderFront":     func(a *app.App) error { _, err := a.OrderFront([]string{p}); return err },
		"Delete":         func(a *app.App) error { _, err := a.Delete(p, false); return err },
		"MoveToCategory": func(a *app.App) error { _, err := a.MoveToCategory(p, ""); return err },
		"RenameCategory": func(a *app.App) error { _, err := a.RenameCategory(p, "x"); return err },
		"RemoveCategory": func(a *app.App) error { return a.RemoveCategory(p) },
		"Create under":   func(a *app.App) error { _, err := a.Create("x", p, "", ""); return err },
	}
	for name, write := range writes {
		t.Run(name, func(t *testing.T) {
			withApp(t, dir, func(a *app.App) {
				if err := write(a); !errors.Is(err, task.ErrUnreadable) {
					t.Errorf("err = %v, want ErrUnreadable", err)
				}
			})
			if got := testrepo.BoardFolder(t, dir, p); got != before {
				t.Errorf("the stub's folder changed")
			}
		})
	}
}

func TestPullBackStopsAtAStub(t *testing.T) {
	dir, p, k, l := stubFixture(t)
	before := testrepo.BoardFolder(t, dir, p)

	withApp(t, dir, func(a *app.App) {
		if _, err := a.SetStatuses([]string{l}, task.StatusDone, true); err != nil {
			t.Fatalf("done L: %v", err)
		}
		if _, err := a.SetStatuses([]string{k}, task.StatusDone, true); err != nil {
			t.Fatalf("done K: %v", err)
		}
		if _, err := a.SetStatuses([]string{l}, task.StatusPending, false); err != nil {
			t.Fatalf("reopen L: %v", err)
		}
		if got := a.Board().Tasks[k].Status; got != task.StatusInProgress {
			t.Errorf("K = %v, want in-progress", got)
		}
	})
	if got := testrepo.BoardFolder(t, dir, p); got != before {
		t.Errorf("the stub's folder changed")
	}
}

func TestSubtaskOfAStubCanBeMovedOut(t *testing.T) {
	dir, p, k, _ := stubFixture(t)
	before := testrepo.BoardFolder(t, dir, p)

	withApp(t, dir, func(a *app.App) {
		if _, _, err := a.Move(k, ""); err != nil {
			t.Fatalf("Move: %v", err)
		}
	})
	if got := boardOf(t, dir).Tasks[k].ParentID; got != "" {
		t.Errorf("K's parent = %q, want root", got)
	}
	if got := testrepo.BoardFolder(t, dir, p); got != before {
		t.Errorf("the stub's folder changed")
	}
}

func TestHealNeverTouchesAStub(t *testing.T) {
	dir, p, k, _ := stubFixture(t)
	before := testrepo.BoardFolder(t, dir, p)

	for range 2 {
		withApp(t, dir, func(a *app.App) {
			_, err := a.Command(func() (render.Summary, error) { return render.Summary{}, nil })
			if err != nil {
				t.Fatalf("Command: %v", err)
			}
		})
	}
	if got := testrepo.BoardFolder(t, dir, p); got != before {
		t.Errorf("the stub's folder changed")
	}
	if got := boardOf(t, dir).Tasks[k].ParentID; got != p {
		t.Errorf("K's parent = %q, want %q", got, p)
	}
}

func TestOrderNeverReparentsUnderAStub(t *testing.T) {
	dir, p, k, _ := stubFixture(t)
	var x string
	withApp(t, dir, func(a *app.App) { x = mustCreate(t, a, "X", "") })
	before := testrepo.BoardFolder(t, dir, p)

	for name, run := range map[string]func(a *app.App) error{
		"Order":      func(a *app.App) error { _, err := a.Order(k, []string{x}); return err },
		"OrderFront": func(a *app.App) error { _, err := a.OrderFront([]string{k, x}); return err },
	} {
		t.Run(name, func(t *testing.T) {
			withApp(t, dir, func(a *app.App) {
				if err := run(a); !errors.Is(err, task.ErrUnreadable) {
					t.Errorf("err = %v, want ErrUnreadable", err)
				}
			})
			if got := boardOf(t, dir).Tasks[x].ParentID; got != "" {
				t.Errorf("X's parent = %q, want root", got)
			}
			if got := testrepo.BoardFolder(t, dir, p); got != before {
				t.Errorf("the stub's folder changed")
			}
		})
	}
}

func TestSiblingsOfAStubCanBeReordered(t *testing.T) {
	if !testrepo.BoardStorage() {
		t.Skip("board storage only")
	}
	dir := testrepo.New(t)
	var p, k, k2 string
	withApp(t, dir, func(a *app.App) {
		p = mustCreate(t, a, "P", "")
		k = mustCreate(t, a, "K", p)
		k2 = mustCreate(t, a, "K2", p)
	})
	testrepo.MakeNewer(t, dir, p)
	before := testrepo.BoardFolder(t, dir, p)

	withApp(t, dir, func(a *app.App) {
		if _, err := a.Order(k2, []string{k}); err != nil {
			t.Fatalf("Order: %v", err)
		}
		if _, err := a.OrderFront([]string{k2}); err != nil {
			t.Fatalf("OrderFront: %v", err)
		}
	})
	if got := boardOf(t, dir).Children[p]; len(got) != 2 || got[0].ID != k2 {
		t.Errorf("children = %v, want K2 first", got)
	}
	if got := testrepo.BoardFolder(t, dir, p); got != before {
		t.Errorf("the stub's folder changed")
	}
}

func TestNewerTaskSurvivesAWriteAndAHealByteForByte(t *testing.T) {
	dir, p, k, _ := stubFixture(t)
	before := testrepo.BoardFolder(t, dir, p)
	unchanged := func(step string) {
		t.Helper()
		if got := testrepo.BoardFolder(t, dir, p); got != before {
			t.Errorf("after %s the newer task's folder changed", step)
		}
	}

	withApp(t, dir, func(a *app.App) {
		if _, err := a.SetStatuses([]string{k}, task.StatusDone, true); err != nil {
			t.Fatalf("done K: %v", err)
		}
	})
	unchanged("done K")
	withApp(t, dir, func(a *app.App) { mustCreate(t, a, "X", "") })
	unchanged("new X")
	if got := boardOf(t, dir).Tasks[k].ParentID; got != p {
		t.Errorf("K's parent = %q, want %q kept until the move", got, p)
	}
	withApp(t, dir, func(a *app.App) {
		if _, _, err := a.Move(k, ""); err != nil {
			t.Fatalf("move K: %v", err)
		}
	})
	unchanged("move K")
	withApp(t, dir, func(a *app.App) {
		if _, err := a.Command(func() (render.Summary, error) { return render.Summary{}, nil }); err != nil {
			t.Fatalf("Command: %v", err)
		}
	})
	unchanged("a heal")
	if got := boardOf(t, dir).Tasks[k].ParentID; got != "" {
		t.Errorf("K's parent = %q, want root", got)
	}
}

func TestHiddenAliasMayBeReusedAndIsRepairedLater(t *testing.T) {
	if !testrepo.BoardStorage() {
		t.Skip("board storage only")
	}
	dir := testrepo.New(t)
	var p, pAlias string
	withApp(t, dir, func(a *app.App) {
		p = mustCreate(t, a, "P", "")
		pAlias = a.Board().Tasks[p].Alias
	})
	restore := testrepo.MakeNewer(t, dir, p)

	// Find a seed whose first allocation, while P is hidden, is P's alias.
	var seed int64 = -1
	b := boardOf(t, dir)
	for s := int64(0); s < 100000; s++ {
		alias, _, err := b.AllocateAlias(rand.New(rand.NewSource(s)))
		if err != nil {
			t.Fatal(err)
		}
		if alias == pAlias {
			seed = s
			break
		}
	}
	if seed < 0 {
		t.Fatal("no seed hands out the hidden alias")
	}
	a, err := app.OpenWithRand(dir, rand.New(rand.NewSource(seed)))
	if err != nil {
		t.Fatal(err)
	}
	c, err := a.Create("Q", "", "", "")
	closeApp(t, a)
	if err != nil {
		t.Fatal(err)
	}
	q := c.Task.ID
	if got := c.Task.Alias; got != pAlias {
		t.Fatalf("Q's alias = %q, want the hidden %q", got, pAlias)
	}

	restore()
	var repairs int
	withApp(t, dir, func(a *app.App) { repairs = len(a.Board().Repairs) })
	if repairs == 0 {
		t.Error("no repair recorded for the duplicate alias")
	}
	b = boardOf(t, dir)
	pt, qt := b.Tasks[p], b.Tasks[q]
	// The duplicate repair keeps the alias on one task and clears it from the
	// other, which is then addressed by its id.
	if (pt.Alias == pAlias) == (qt.Alias == pAlias) {
		t.Errorf("want exactly one of P=%q, Q=%q to keep %q", pt.Alias, qt.Alias, pAlias)
	}
	if pt.Alias != "" && qt.Alias != "" {
		t.Errorf("both still hold an alias: P=%q Q=%q", pt.Alias, qt.Alias)
	}
}

func TestFreshCloneWithNewerTaskListsAndWrites(t *testing.T) {
	dir, p, _, _ := stubFixture(t)
	testrepo.DropCache(t, dir)

	withApp(t, dir, func(a *app.App) {
		if st := a.Board().Tasks[p]; st == nil || st.Unreadable == nil {
			t.Fatalf("P = %+v, want a stub", st)
		}
		mustCreate(t, a, "Y", "")
	})
}
