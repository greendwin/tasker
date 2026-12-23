package app_test

import (
	"errors"
	"math/rand"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestReloadBuildsStubs(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

	dir := testrepo.New(t)
	var p, k, k2 string
	withApp(t, dir, func(a *app.App) {
		p = mustCreate(t, a, "P", "")
		k = mustCreate(t, a, "K", p)
		k2 = mustCreate(t, a, "K2", p)
	})
	testrepo.MakeNewer(t, dir, p)
	before := testrepo.BoardFolder(t, dir, p)
	wantOrder := func(step string, want ...string) {
		t.Helper()
		if got := idsOf(boardOf(t, dir).Children[p]); !slices.Equal(got, want) {
			t.Errorf("after %s children = %v, want %v", step, got, want)
		}
	}
	wantOrder("setup", k, k2)

	withApp(t, dir, func(a *app.App) {
		written, err := a.Order(k2, []string{k})
		if err != nil || len(written) == 0 {
			t.Fatalf("Order = %v, %v; want a write", written, err)
		}
	})
	wantOrder("Order K2 K", k2, k)
	withApp(t, dir, func(a *app.App) {
		written, err := a.OrderFront([]string{k})
		if err != nil || len(written) == 0 {
			t.Fatalf("OrderFront = %v, %v; want a write", written, err)
		}
	})
	wantOrder("OrderFront K", k, k2)
	if got := testrepo.BoardFolder(t, dir, p); got != before {
		t.Errorf("the stub's folder changed")
	}
}

// filedFixture is a category C holding story S with subtasks K and J, then C
// made unreadable: S is filed under the stub.
func filedFixture(t *testing.T) (dir, c, s, k, j string) {
	t.Helper()
	dir = testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		c = newCat(t, a, "C")
		s = mustCreateCat(t, a, "S", "C")
		k = mustCreate(t, a, "K", s)
		j = mustCreate(t, a, "J", s)
	})
	testrepo.MakeNewer(t, dir, c)
	if got := boardOf(t, dir).Tasks[s].CatID; got != task.UnreadableGroup {
		t.Fatalf("S's CatID = %q, want it filed under the stub", got)
	}
	return dir, c, s, k, j
}

// A task taken out to the root beside a story filed under a stub joins the
// same stub: its t:cat: is the stub's id, never the virtual group's name.
func TestLeavingAFiledStoryKeepsTheStub(t *testing.T) {
	t.Parallel()

	for name, run := range map[string]func(a *app.App, s, k string) error{
		"Move root": func(a *app.App, s, k string) error { _, _, err := a.Move(k, ""); return err },
		"Order":     func(a *app.App, s, k string) error { _, err := a.Order(s, []string{k}); return err },
		"OrderFront": func(a *app.App, s, k string) error {
			_, err := a.OrderFront([]string{s, k})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir, c, s, k, _ := filedFixture(t)
			before := testrepo.BoardFolder(t, dir, c)
			withApp(t, dir, func(a *app.App) {
				if err := run(a, s, k); err != nil {
					t.Fatalf("write: %v", err)
				}
			})
			b := boardOf(t, dir)
			moved := b.Tasks[k]
			if moved.ParentID != "" || moved.Cat != c || moved.CatID != task.UnreadableGroup {
				t.Errorf("K parent=%q cat=%q catID=%q, want a root filed under %s",
					moved.ParentID, moved.Cat, moved.CatID, c)
			}
			if !slices.Contains(b.FiledUnder[c], moved) {
				t.Errorf("K is not filed under the stub")
			}
			if len(b.Categories) != 0 || len(b.Conversions) != 0 {
				t.Errorf("categories = %v, conversions = %v; want none", b.Categories, b.Conversions)
			}
			if got := testrepo.BoardFolder(t, dir, c); got != before {
				t.Errorf("the stub's folder changed")
			}
		})
	}
}

// Renormalising the roots never writes to a stub among them.
func TestRenormalisingRootsSkipsAStub(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	p := createWithOrd(t, dir, "P", "m")
	q := createWithOrd(t, dir, "Q", "m")
	if q < p {
		p, q = q, p
	}
	var w, x string
	withApp(t, dir, func(a *app.App) {
		w = mustCreate(t, a, "W", "")
		x = mustCreate(t, a, "X", "")
	})
	testrepo.MakeNewer(t, dir, x)
	before := testrepo.BoardFolder(t, dir, x)

	withApp(t, dir, func(a *app.App) {
		if _, err := a.Order(p, []string{w}); err != nil {
			t.Fatalf("Order: %v", err)
		}
	})
	b := boardOf(t, dir)
	var readable []string
	for _, r := range b.Roots {
		if r.Unreadable == nil {
			readable = append(readable, r.ID)
		}
	}
	if want := []string{p, w, q}; !slices.Equal(readable, want) {
		t.Errorf("readable roots = %v, want %v", readable, want)
	}
	if got := testrepo.BoardFolder(t, dir, x); got != before {
		t.Errorf("the stub's folder changed")
	}
}

// lastCommitSubject is the subject of the newest commit on the board's data
// ref.
func lastCommitSubject(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "log", "-1", "--format=%s", "refs/tasker/data").Output()
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func TestNewerTaskSurvivesAWriteAndAHealByteForByte(t *testing.T) {
	t.Parallel()

	dir, p, k, l := stubFixture(t)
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
	var x string
	withApp(t, dir, func(a *app.App) { x = mustCreate(t, a, "X", "") })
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
	// Give the heal something to write: two parents on X, one of them K.
	setRawLabels(t, dir, x, []string{task.ParentPrefix + k, task.ParentPrefix + l}, nil)
	withApp(t, dir, func(a *app.App) {
		if len(a.Board().Repairs) == 0 {
			t.Fatal("no repair to heal")
		}
		if _, err := a.Command(func() (render.Summary, error) { return render.Summary{}, nil }); err != nil {
			t.Fatalf("Command: %v", err)
		}
	})
	unchanged("a heal")
	if subject := lastCommitSubject(t, dir); !strings.HasPrefix(subject, "tasker: heal") {
		t.Errorf("last commit on the board = %q, want the heal's own", subject)
	}
	if got := boardOf(t, dir).Tasks[k].ParentID; got != "" {
		t.Errorf("K's parent = %q, want root", got)
	}
}

func TestHiddenAliasMayBeReusedAndIsRepairedLater(t *testing.T) {
	t.Parallel()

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
	// The duplicate repair keeps the alias on one task and gives the other a
	// fresh one.
	if (pt.Alias == pAlias) == (qt.Alias == pAlias) {
		t.Errorf("want exactly one of P=%q, Q=%q to keep %q", pt.Alias, qt.Alias, pAlias)
	}
	if pt.Alias == "" || qt.Alias == "" || pt.Alias == qt.Alias {
		t.Errorf("want two distinct aliases: P=%q Q=%q", pt.Alias, qt.Alias)
	}
}

func TestFreshCloneWithNewerTaskListsAndWrites(t *testing.T) {
	t.Parallel()

	dir, p, _, _ := stubFixture(t)
	testrepo.DropCache(t, dir)

	withApp(t, dir, func(a *app.App) {
		if st := a.Board().Tasks[p]; st == nil || st.Unreadable == nil {
			t.Fatalf("P = %+v, want a stub", st)
		}
		mustCreate(t, a, "Y", "")
	})
}

// The raise stops at a stub: start L under K under stub P raises K and leaves
// P's folder byte for byte.
func TestStartRaiseStopsAtAStub(t *testing.T) {
	t.Parallel()

	dir, p, k, l := stubFixture(t)
	before := testrepo.BoardFolder(t, dir, p)

	withApp(t, dir, func(a *app.App) {
		if _, err := a.SetStatuses([]string{l}, task.StatusInProgress, false); err != nil {
			t.Fatalf("SetStatuses: %v", err)
		}
	})

	if got := boardOf(t, dir).Tasks[k].Status; got != task.StatusInProgress {
		t.Errorf("K = %v, want it raised to in-progress", got)
	}
	if got := testrepo.BoardFolder(t, dir, p); got != before {
		t.Errorf("the stub's folder changed")
	}
}
