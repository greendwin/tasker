package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

var errDiskFull = errors.New("tasker: disk full")

// seedApp opens dir, runs seed against it and closes it, returning what seed
// returned: the commands under test open the repository themselves.
func seedApp[T any](t *testing.T, dir string, seed func(a *app.App) T) T {
	t.Helper()
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()
	return seed(a)
}

// mustCreate is a.Create for setup, failing the test on an error.
func mustCreate(t *testing.T, a *app.App, title, parent string) *task.Task {
	t.Helper()
	c, err := a.Create(title, parent, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return c.Task
}

// doneStory is a done story with one done child, and an open root beside it.
func doneStory(t *testing.T, dir string) (story, child, open *task.Task) {
	t.Helper()
	ts := seedApp(t, dir, func(a *app.App) []*task.Task {
		s := mustCreate(t, a, "Story", "")
		c := mustCreate(t, a, "Child", s.ID)
		o := mustCreate(t, a, "Loose", "")
		if _, err := a.SetStatuses([]string{s.ID}, task.StatusDone, true); err != nil {
			t.Fatal(err)
		}
		return []*task.Task{a.Board().Tasks[s.ID], a.Board().Tasks[c.ID], a.Board().Tasks[o.ID]}
	})
	return ts[0], ts[1], ts[2]
}

// testEnv is an env over dir whose commands get hook applied to the app they
// open.
func testEnv(dir string, hook func(a *app.App)) (*env, *bytes.Buffer) {
	var out, errOut bytes.Buffer
	return &env{dir: dir, stdout: &out, stderr: &errOut, colorMode: "never", onOpen: hook}, &out
}

// marked reports whether out holds a row for title ending in the highlight.
func marked(out, title string) bool {
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, title) && strings.HasSuffix(strings.TrimRight(line, " "), "<<<") {
			return true
		}
	}
	return false
}

// rowFor is the line of out carrying title, or "".
func rowFor(out, title string) string {
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, title) {
			return line
		}
	}
	return ""
}

func TestMoveFailingAfterThePullBackMarksThePulledParent(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, _, open := doneStory(t, dir)
	e, out := testEnv(dir, func(a *app.App) {
		a.SetPlaceForTest(func(string, func() error) error { return errDiskFull })
	})

	err := runMove(e, []string{open.ID}, moveDest{parentRef: story.ID})
	if !errors.Is(err, errDiskFull) {
		t.Fatalf("err = %v, want %v", err, errDiskFull)
	}
	if !marked(out.String(), "Story") {
		t.Errorf("the pulled-back story is not marked:\n%s", out)
	}
	if strings.Contains(out.String(), "moved under") {
		t.Errorf("the task that did not move has a headline:\n%s", out)
	}
}

func TestAddFailingAfterThePullBackMarksThePulledParent(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, _, _ := doneStory(t, dir)
	e, out := testEnv(dir, func(a *app.App) {
		a.SetPlaceForTest(func(string, func() error) error { return errDiskFull })
	})

	err := runCreate(e, story.ID, "New", "", "", "added", false)
	if !errors.Is(err, errDiskFull) {
		t.Fatalf("err = %v, want %v", err, errDiskFull)
	}
	if !marked(out.String(), "Story") {
		t.Errorf("the pulled-back story is not marked:\n%s", out)
	}
	if strings.Contains(out.String(), "added") || strings.Contains(out.String(), "New") {
		t.Errorf("the task that was not made is reported:\n%s", out)
	}
}

func TestOrderFailingPartWayMarksWhatLanded(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	_, child, first := doneStory(t, dir)
	second := seedApp(t, dir, func(a *app.App) *task.Task { return mustCreate(t, a, "Second", "") })
	e, out := testEnv(dir, func(a *app.App) {
		a.SetPlaceForTest(func(id string, next func() error) error {
			if id == second.ID {
				return errDiskFull
			}
			return next()
		})
	})

	err := runOrder(e, []string{child.ID, first.ID, second.ID}, false)
	if !errors.Is(err, errDiskFull) {
		t.Fatalf("err = %v, want %v", err, errDiskFull)
	}
	for _, title := range []string{"Loose", "Story"} {
		if !marked(out.String(), title) {
			t.Errorf("%s landed and is not marked:\n%s", title, out)
		}
	}
	if marked(out.String(), "Second") {
		t.Errorf("Second did not land and is marked:\n%s", out)
	}
}

// verbNamed is the status command called name.
func verbNamed(t *testing.T, name string) verb {
	t.Helper()
	for _, v := range verbs {
		if v.name == name {
			return v
		}
	}
	t.Fatalf("no verb %q", name)
	return verb{}
}

func TestOrderFrontFailingAfterThePullBackMarksThePulledParent(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	_, child, open := doneStory(t, dir)
	e, out := testEnv(dir, func(a *app.App) {
		a.SetPlaceForTest(func(string, func() error) error { return errDiskFull })
	})

	err := runOrder(e, []string{child.ID, open.ID}, true)
	if !errors.Is(err, errDiskFull) {
		t.Fatalf("err = %v, want %v", err, errDiskFull)
	}
	if !marked(out.String(), "Story") {
		t.Errorf("the pulled-back story is not marked:\n%s", out)
	}
	if marked(out.String(), "Loose") {
		t.Errorf("Loose did not land and is marked:\n%s", out)
	}
}

func TestOrderUnderADoneParentMarksThePulledAncestor(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	_, child, open := doneStory(t, dir)
	e, out := testEnv(dir, nil)

	if err := runOrder(e, []string{child.ID, open.ID}, false); err != nil {
		t.Fatal(err)
	}
	row := rowFor(out.String(), "Story")
	if !marked(out.String(), "Story") || !strings.Contains(row, "in progress") && !strings.Contains(row, "[~]") {
		t.Errorf("the story row = %q, want it marked and in progress:\n%s", row, out)
	}
}

// twoOpen is two open root stories.
func twoOpen(t *testing.T, dir string) (a1, b1 *task.Task) {
	t.Helper()
	ts := seedApp(t, dir, func(a *app.App) []*task.Task {
		return []*task.Task{mustCreate(t, a, "Alpha", ""), mustCreate(t, a, "Beta", "")}
	})
	return ts[0], ts[1]
}

func TestStatusFailingPartWayPrintsHeadlinesOnlyForWhatLanded(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	x, y := twoOpen(t, dir)
	e, out := testEnv(dir, func(a *app.App) {
		a.SetWriteForTest(func(id string, _ task.Status, next func() error) error {
			if id == y.ID {
				return errDiskFull
			}
			return next()
		})
	})

	err := runStatus(e, verbNamed(t, "done"), []string{x.ID, y.ID}, false, false)
	if !errors.Is(err, errDiskFull) {
		t.Fatalf("err = %v, want %v", err, errDiskFull)
	}
	if !strings.Contains(out.String(), "Task "+render.Ref(x)) {
		t.Errorf("no headline for the task that landed:\n%s", out)
	}
	if strings.Contains(out.String(), "Task "+render.Ref(y)) {
		t.Errorf("a headline for the task that did not land:\n%s", out)
	}
}

func TestStatusReloadFailureStillPrintsHeadlines(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	x, y := twoOpen(t, dir)
	e, out := testEnv(dir, func(a *app.App) {
		a.SetReloadForTest(func(func() error) error { return errDiskFull })
	})

	err := runStatus(e, verbNamed(t, "done"), []string{x.ID, y.ID}, false, false)
	if !errors.Is(err, errDiskFull) {
		t.Fatalf("err = %v, want %v", err, errDiskFull)
	}
	for _, tk := range []*task.Task{x, y} {
		if !strings.Contains(out.String(), "Task "+render.Ref(tk)) {
			t.Errorf("no headline for %s, which landed:\n%s", render.Ref(tk), out)
		}
	}
	if strings.Contains(out.String(), "<<<") {
		t.Errorf("a tree drawn off a board that could not be read back:\n%s", out)
	}
}

func TestLabelReadBackFailureHeadlinesOnlyChangedTasks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	p, q := twoOpen(t, dir)
	seedApp(t, dir, func(a *app.App) struct{} {
		if _, err := a.SetLabels(p.ID, []string{"x"}, nil); err != nil {
			t.Fatal(err)
		}
		return struct{}{}
	})
	// P's read-back works; Q's fails.
	e, out := testEnv(dir, func(a *app.App) {
		reads := 0
		a.SetReloadForTest(func(next func() error) error {
			if reads++; reads > 1 {
				return errDiskFull
			}
			return next()
		})
	})

	err := runLabel(e, []string{p.ID, q.ID}, []string{"x"}, nil)
	if !errors.Is(err, errDiskFull) {
		t.Fatalf("err = %v, want %v", err, errDiskFull)
	}
	if strings.Contains(out.String(), "Task "+render.Ref(p)) {
		t.Errorf("headline for %s, whose labels did not change:\n%s", render.Ref(p), out)
	}
	if !strings.Contains(out.String(), "Task "+render.Ref(q)+" labelled") {
		t.Errorf("no headline for %s, which changed:\n%s", render.Ref(q), out)
	}
}

// failReload makes every reload after a write fail.
func failReload(a *app.App) {
	a.SetReloadForTest(func(func() error) error { return errDiskFull })
}

func TestMoveReadBackFailurePrintsNoTree(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a1, b1 := twoOpen(t, dir)
	e, out := testEnv(dir, failReload)

	err := runMove(e, []string{b1.ID}, moveDest{parentRef: a1.ID})
	if !errors.Is(err, errDiskFull) {
		t.Fatalf("err = %v, want %v", err, errDiskFull)
	}
	if !strings.Contains(out.String(), "Task "+render.Ref(b1)) {
		t.Errorf("no headline for the task that moved:\n%s", out)
	}
	if strings.Contains(out.String(), "<<<") {
		t.Errorf("a tree drawn off a board that could not be read back:\n%s", out)
	}
}

func TestMoveOfSeveralRefsNamesTheOnesNotTried(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ts := seedApp(t, dir, func(a *app.App) []*task.Task {
		return []*task.Task{
			mustCreate(t, a, "Parent", ""), mustCreate(t, a, "One", ""),
			mustCreate(t, a, "Two", ""), mustCreate(t, a, "Three", ""),
		}
	})
	e, _ := testEnv(dir, failReload)

	refs := []string{ts[1].Alias, ts[2].Alias, ts[3].Alias}
	// The first task is named twice: it is neither moved again nor "not tried".
	err := runMove(e, append([]string{refs[0]}, refs...), moveDest{parentRef: ts[0].ID})
	if !errors.Is(err, errDiskFull) || !errors.Is(err, app.ErrReadBack) {
		t.Fatalf("err = %v, want %v and ErrReadBack", err, errDiskFull)
	}
	want := "not tried: " + refs[1] + ", " + refs[2]
	if !strings.HasSuffix(err.Error(), want) {
		t.Errorf("err = %q, want it to end with %q", err, want)
	}
}

// A move that fails before it lands (no read-back involved) also names the
// refs it did not try, as typed.
func TestMoveOfSeveralRefsNamesTheOnesNotTriedAfterAFailedWrite(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ts := seedApp(t, dir, func(a *app.App) []*task.Task {
		return []*task.Task{
			mustCreate(t, a, "Parent", ""), mustCreate(t, a, "One", ""),
			mustCreate(t, a, "Two", ""),
		}
	})
	e, out := testEnv(dir, func(a *app.App) {
		a.SetPlaceForTest(func(string, func() error) error { return errDiskFull })
	})

	refs := []string{ts[1].Alias, ts[2].Alias}
	err := runMove(e, refs, moveDest{parentRef: ts[0].ID})
	if !errors.Is(err, errDiskFull) || errors.Is(err, app.ErrReadBack) {
		t.Fatalf("err = %v, want %v and not ErrReadBack", err, errDiskFull)
	}
	if want := "not tried: " + refs[1]; !strings.HasSuffix(err.Error(), want) {
		t.Errorf("err = %q, want it to end with %q", err, want)
	}
	if strings.Contains(out.String(), "moved under") {
		t.Errorf("a move that failed has a headline:\n%s", out)
	}
}

func TestMoveReadBackFailureAfterAGoodPullBackReportsTheMove(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, _, open := doneStory(t, dir)
	calls := 0
	e, out := testEnv(dir, func(a *app.App) {
		// The pull-back's read-back succeeds; the read-back after the
		// move's own label write is the one that fails.
		a.SetReloadForTest(func(next func() error) error {
			calls++
			if calls == 1 {
				return next()
			}
			return errDiskFull
		})
	})

	err := runMove(e, []string{open.ID}, moveDest{parentRef: story.ID})
	if !errors.Is(err, errDiskFull) {
		t.Fatalf("err = %v, want %v", err, errDiskFull)
	}
	if !strings.Contains(out.String(), "Task "+render.Ref(open)+" moved under") {
		t.Errorf("no headline for the task that moved:\n%s", out)
	}
	if strings.Contains(out.String(), "<<<") {
		t.Errorf("a tree drawn:\n%s", out)
	}
}

func TestAddReadBackFailurePrintsTheCreatedTask(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, _, _ := doneStory(t, dir)
	calls := 0
	e, out := testEnv(dir, func(a *app.App) {
		// The pull-back's read-back succeeds; the final one fails.
		a.SetReloadForTest(func(next func() error) error {
			calls++
			if calls == 1 {
				return next()
			}
			return errDiskFull
		})
	})

	err := runCreate(e, story.ID, "Child", "", "", "added", false)
	if !errors.Is(err, errDiskFull) {
		t.Fatalf("err = %v, want %v", err, errDiskFull)
	}
	var added bool
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasPrefix(line, "Task ") && strings.HasSuffix(line, " added") {
			added = true
		}
	}
	if !added {
		t.Errorf("no headline for the created task:\n%s", out)
	}
	if !strings.Contains(out.String(), "Task "+render.Ref(story)+" pulled back") {
		t.Errorf("no headline for the pulled-back parent:\n%s", out)
	}
	if strings.Contains(out.String(), "<<<") {
		t.Errorf("a tree drawn:\n%s", out)
	}
}

// A create that took an alias from a closed task still says so when the
// board cannot be read back: the alias was reclaimed by the write.
func TestNewReadBackFailureStillSaysTheAliasWasReclaimed(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var closedID, closedAlias, closedTitle string
	a, err := app.OpenWithRand(dir, rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Command(func() (render.Summary, error) {
		for i := range task.AliasSpace2 {
			title := fmt.Sprintf("Story %d", i)
			c, err := a.Create(title, "", "", "")
			if err != nil {
				return render.Summary{}, err
			}
			if i == 0 {
				closedID, closedAlias, closedTitle = c.Task.ID, c.Task.Alias, title
			}
		}
		return render.Summary{Verb: "new"}, nil
	}); err != nil {
		t.Fatalf("seeding: %v", err)
	}
	if _, err := a.SetStatuses([]string{closedID}, task.StatusDone, false); err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}

	e, out := testEnv(dir, failReload)
	err = runCreate(e, "", "The story after the last alias", "", "", "created", false)
	if !errors.Is(err, errDiskFull) {
		t.Fatalf("err = %v, want %v", err, errDiskFull)
	}
	if !strings.Contains(out.String(), " created") {
		t.Errorf("no headline for the created task:\n%s", out)
	}
	want := fmt.Sprintf("%s reclaimed from %s (%s)", closedAlias, closedID[:7], closedTitle)
	if !strings.Contains(out.String(), want) {
		t.Errorf("output lacks the reclaim notice %q:\n%s", want, out)
	}
}

func TestOrderReadBackFailurePrintsNoTree(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a1, b1 := twoOpen(t, dir)
	e, out := testEnv(dir, failReload)

	err := runOrder(e, []string{b1.ID, a1.ID}, false)
	if !errors.Is(err, errDiskFull) {
		t.Fatalf("err = %v, want %v", err, errDiskFull)
	}
	if !strings.Contains(out.String(), "Grouping after "+render.Ref(b1)+": "+render.Ref(a1)) {
		t.Errorf("no report of the moved task:\n%s", out)
	}
	if strings.Contains(out.String(), "<<<") {
		t.Errorf("a tree drawn off a board that could not be read back:\n%s", out)
	}
}

var errUnreadable = errors.New("tasker: board unreadable")

// failWriteOf fails the status write of id; failReloadToo fails every reload
// after a write as well.
func failWriteOf(id string) func(a *app.App) {
	return func(a *app.App) {
		a.SetWriteForTest(func(wid string, _ task.Status, next func() error) error {
			if wid == id {
				return errDiskFull
			}
			return next()
		})
		a.SetReloadForTest(func(func() error) error { return errUnreadable })
	}
}

// noTree fails the test when out draws a row for any of titles: a headline
// names a task by its ref, so a title only shows up in a tree.
func noTree(t *testing.T, out string, titles ...string) {
	t.Helper()
	for _, title := range titles {
		if row := rowFor(out, title); row != "" {
			t.Errorf("a tree drawn off a board that could not be read back (%q):\n%s", row, out)
		}
	}
}

func TestStatusWriteAndReadBackFailurePrintsNoTree(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	x, y := twoOpen(t, dir)
	e, out := testEnv(dir, failWriteOf(y.ID))

	err := runStatus(e, verbNamed(t, "done"), []string{x.ID, y.ID}, false, false)
	if !errors.Is(err, errDiskFull) || !errors.Is(err, app.ErrReadBack) {
		t.Fatalf("err = %v, want %v and ErrReadBack", err, errDiskFull)
	}
	if !strings.Contains(out.String(), "Task "+render.Ref(x)+" finished") {
		t.Errorf("no headline for the task that landed:\n%s", out)
	}
	noTree(t, out.String(), "Alpha", "Beta")
}

func TestOrderWriteAndReadBackFailureReportsOnlyWhatLanded(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, child, first := doneStory(t, dir)
	second := seedApp(t, dir, func(a *app.App) *task.Task { return mustCreate(t, a, "Second", "") })
	e, out := testEnv(dir, func(a *app.App) {
		a.SetPlaceForTest(func(id string, next func() error) error {
			if id == second.ID {
				return errDiskFull
			}
			return next()
		})
		// The pull-back's read-back succeeds; the one after the
		// placements fails.
		calls := 0
		a.SetReloadForTest(func(next func() error) error {
			calls++
			if calls == 1 {
				return next()
			}
			return errUnreadable
		})
	})

	err := runOrder(e, []string{child.ID, first.ID, second.ID}, false)
	if !errors.Is(err, errDiskFull) || !errors.Is(err, app.ErrReadBack) {
		t.Fatalf("err = %v, want %v and ErrReadBack", err, errDiskFull)
	}
	if !strings.Contains(out.String(), "Grouping after "+render.Ref(child)+": "+render.Ref(first)+"\n") {
		t.Errorf("no report of only the task that landed:\n%s", out)
	}
	if !strings.Contains(out.String(), "Task "+render.Ref(story)+" pulled back") {
		t.Errorf("no headline for the pulled-back story:\n%s", out)
	}
	noTree(t, out.String(), "Story", "Loose", "Second")
}

func TestStatusReadBackFailureReportsThePulledBackStory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, child, _ := doneStory(t, dir)
	e, out := testEnv(dir, failReload)

	err := runStatus(e, verbNamed(t, "start"), []string{child.ID}, false, false)
	if !errors.Is(err, app.ErrReadBack) {
		t.Fatalf("err = %v, want ErrReadBack", err)
	}
	if !strings.Contains(out.String(), "Task "+render.Ref(child)+" restarted") {
		t.Errorf("no headline for the named task:\n%s", out)
	}
	if !strings.Contains(out.String(), "Task "+render.Ref(story)+" pulled back") {
		t.Errorf("no headline for the pulled-back story:\n%s", out)
	}
}

func TestStatusReadBackFailureReportsForcedSubtasks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ts := seedApp(t, dir, func(a *app.App) []*task.Task {
		s := mustCreate(t, a, "Story", "")
		return []*task.Task{s, mustCreate(t, a, "Child", s.ID)}
	})
	story, child := ts[0], ts[1]
	e, out := testEnv(dir, failReload)

	err := runStatus(e, verbNamed(t, "done"), []string{story.ID}, true, false)
	if !errors.Is(err, app.ErrReadBack) {
		t.Fatalf("err = %v, want ErrReadBack", err)
	}
	if !strings.Contains(out.String(), "Task "+render.Ref(child)+" finished") {
		t.Errorf("no headline for the subtask --force finished:\n%s", out)
	}
	noTree(t, out.String(), "Story", "Child")
}

func TestDeleteReadBackFailurePrintsNoTree(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ts := seedApp(t, dir, func(a *app.App) []*task.Task {
		s := mustCreate(t, a, "Story", "")
		return []*task.Task{s, mustCreate(t, a, "Child", s.ID)}
	})
	child := ts[1]
	e, out := testEnv(dir, failReload)

	err := runMove(e, []string{child.ID}, moveDest{delete: true})
	if !errors.Is(err, app.ErrReadBack) {
		t.Fatalf("err = %v, want ErrReadBack", err)
	}
	if !strings.Contains(out.String(), "Task "+render.Ref(child)+" deleted") {
		t.Errorf("no headline for the deleted task:\n%s", out)
	}
	noTree(t, out.String(), "Story")
}

// wantHeadlineOnly checks a command whose board could not be read back: the
// error is returned, the headline of what landed is printed, and no tree is.
func wantHeadlineOnly(t *testing.T, err error, out *bytes.Buffer, headline string) {
	t.Helper()
	if !errors.Is(err, errDiskFull) || !errors.Is(err, app.ErrReadBack) {
		t.Fatalf("err = %v, want ErrReadBack wrapping %v", err, errDiskFull)
	}
	if !strings.Contains(out.String(), headline) {
		t.Errorf("no headline %q:\n%s", headline, out)
	}
	if strings.Contains(out.String(), "<<<") {
		t.Errorf("a tree drawn off a board that could not be read back:\n%s", out)
	}
}

func TestCatCommandsHeadlineOnFailedReadBack(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		run      func(e *env) error
		headline string
	}{
		{"new", func(e *env) error { return runRoot(e, "cat", "new", "Fresh") }, "Category Fresh created"},
		{"rename", func(e *env) error { return runRoot(e, "cat", "rename", "Alpha", "Gamma") }, "Category Alpha renamed to Gamma"},
		{"rm", func(e *env) error { return runRoot(e, "cat", "rm", "Alpha") }, "Category Alpha removed"},
		{"order", func(e *env) error { return runRoot(e, "order", "Beta", "Alpha") }, "Categories reordered"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := testrepo.New(t)
			seedApp(t, dir, func(a *app.App) struct{} {
				for _, n := range []string{"Alpha", "Beta"} {
					if _, err := a.NewCategory(n); err != nil {
						t.Fatal(err)
					}
				}
				return struct{}{}
			})
			e, out := testEnv(dir, failReload)
			wantHeadlineOnly(t, tt.run(e), out, tt.headline)
		})
	}
}

// A category order whose second write fails and whose read-back fails too
// names the category that landed, and only it.
func TestCategoryOrderWriteAndReadBackFailureNamesWhatLanded(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ids := seedApp(t, dir, func(a *app.App) map[string]string {
		ids := map[string]string{}
		for _, n := range []string{"One", "Two", "Three", "Four"} {
			c, err := a.NewCategory(n)
			if err != nil {
				t.Fatal(err)
			}
			ids[n] = c.ID
		}
		return ids
	})
	e, out := testEnv(dir, func(a *app.App) {
		a.SetPlaceForTest(func(id string, next func() error) error {
			if id == ids["Four"] {
				return errDiskFull
			}
			return next()
		})
		a.SetReloadForTest(func(func() error) error { return errUnreadable })
	})

	err := runRoot(e, "order", "One", "Three", "Four")
	if !errors.Is(err, errDiskFull) || !errors.Is(err, app.ErrReadBack) {
		t.Fatalf("err = %v, want %v and ErrReadBack", err, errDiskFull)
	}
	if got := out.String(); got != "Categories reordered: Three\n" {
		t.Errorf("output = %q, want only the category that landed", got)
	}
}

func TestEditHeadlinesOnFailedReadBack(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	tk := seedApp(t, dir, func(a *app.App) *task.Task { return mustCreate(t, a, "Old", "") })
	e, out := testEnv(dir, failReload)

	title := "New"
	err := runEdit(e, tk.ID, &title, nil)
	wantHeadlineOnly(t, err, out, "Task "+render.Ref(tk)+" updated")
}

// runRoot runs one command line through the real command tree of e.
func runRoot(e *env, args ...string) error {
	cmd := newRootCmd(e)
	cmd.SetArgs(args)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	return cmd.Execute()
}

// When the pull-back's own read-back fails, nothing after it ran: each
// command reports the ancestor it pulled back, and no task it made or moved.
func TestPullBackReadBackFailurePrintsPulledBackHeadlines(t *testing.T) {
	t.Parallel()

	pulledBack := func(t *testing.T, out *bytes.Buffer, story *task.Task, notWanted string) {
		t.Helper()
		if !strings.Contains(out.String(), "Task "+render.Ref(story)+" pulled back") {
			t.Errorf("no pulled back headline for the story:\n%s", out)
		}
		if strings.Contains(out.String(), notWanted) {
			t.Errorf("output holds %q, which did not happen:\n%s", notWanted, out)
		}
		if strings.Contains(out.String(), "<<<") {
			t.Errorf("a tree drawn off a board that could not be read back:\n%s", out)
		}
	}

	t.Run("move", func(t *testing.T) {
		dir := testrepo.New(t)
		story, _, open := doneStory(t, dir)
		e, out := testEnv(dir, failReload)
		err := runMove(e, []string{open.ID}, moveDest{parentRef: story.ID})
		if !errors.Is(err, errDiskFull) {
			t.Fatalf("err = %v, want %v", err, errDiskFull)
		}
		pulledBack(t, out, story, "moved under")
	})

	t.Run("order", func(t *testing.T) {
		dir := testrepo.New(t)
		story, child, open := doneStory(t, dir)
		e, out := testEnv(dir, failReload)
		err := runOrder(e, []string{child.ID, open.ID}, false)
		if !errors.Is(err, errDiskFull) {
			t.Fatalf("err = %v, want %v", err, errDiskFull)
		}
		pulledBack(t, out, story, "Grouping after")
	})

	t.Run("order --front", func(t *testing.T) {
		dir := testrepo.New(t)
		story, child, open := doneStory(t, dir)
		e, out := testEnv(dir, failReload)
		err := runOrder(e, []string{child.ID, open.ID}, true)
		if !errors.Is(err, errDiskFull) {
			t.Fatalf("err = %v, want %v", err, errDiskFull)
		}
		pulledBack(t, out, story, "Moved to the front")
	})

	t.Run("add", func(t *testing.T) {
		dir := testrepo.New(t)
		story, _, _ := doneStory(t, dir)
		e, out := testEnv(dir, failReload)
		err := runCreate(e, story.ID, "Child", "", "", "added", false)
		if !errors.Is(err, errDiskFull) {
			t.Fatalf("err = %v, want %v", err, errDiskFull)
		}
		pulledBack(t, out, story, " added")
	})
}

// A --force close carries a subtask along; when the read-back fails its
// headline says it was finished, not pulled back (i1).
func TestStatusReadBackFailureHeadlinesAForcedTaskWithTheVerb(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ts := seedApp(t, dir, func(a *app.App) []*task.Task {
		x := mustCreate(t, a, "Root", "")
		s := mustCreate(t, a, "Middle", x.ID)
		return []*task.Task{x, s, mustCreate(t, a, "Leaf", s.ID)}
	})
	x, s, y := ts[0], ts[1], ts[2]
	e, out := testEnv(dir, failReload)

	err := runStatus(e, verbNamed(t, "done"), []string{x.ID, y.ID}, true, false)
	if !errors.Is(err, app.ErrReadBack) {
		t.Fatalf("err = %v, want ErrReadBack", err)
	}
	if !strings.Contains(out.String(), "Task "+render.Ref(s)+" finished") {
		t.Errorf("no finished headline for the forced task:\n%s", out)
	}
	if strings.Contains(out.String(), render.Ref(s)+" pulled back") {
		t.Errorf("the forced task is headlined pulled back:\n%s", out)
	}
}

// Two roots sharing a key leave Placement no room: it re-keys a sibling that
// was not named. When the read-back fails that sibling gets no headline (i1).
func TestOrderReadBackFailureLeavesReKeyedSiblingsOut(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	p := createWithOrd(t, dir, "P", "m")
	q := createWithOrd(t, dir, "Q", "m")
	if q < p {
		p, q = q, p
	}
	w := seedApp(t, dir, func(a *app.App) *task.Task { return mustCreate(t, a, "W", "") })
	e, out := testEnv(dir, failReload)

	err := runOrder(e, []string{p, w.ID}, false)
	if !errors.Is(err, app.ErrReadBack) {
		t.Fatalf("err = %v, want ErrReadBack", err)
	}
	if strings.Contains(out.String(), "pulled back") {
		t.Errorf("a re-keyed sibling is headlined pulled back:\n%s", out)
	}
}

// An order whose final placement re-keys only the neighbours of what it
// moved (the moved task already holds the key a renormalisation gives it) and
// then fails its read-back still headlines the moved task: it is in place.
func TestOrderReadBackFailureHeadlinesAMovedTaskThatKeptItsKey(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	// A and B share a key, so no key fits between them and the order
	// renormalises; C already holds the middle key of the spread.
	spread := task.SpreadKeys(3)
	createWithOrd(t, dir, "Alpha", spread[0])
	createWithOrd(t, dir, "Beta", spread[0])
	c := createWithOrd(t, dir, "Gamma", spread[1])
	// The tie has no fixed order: the anchor is whichever of the two sorts
	// first.
	anchor := seedApp(t, dir, func(a *app.App) string { return a.Board().Roots[0].ID })
	e, out := testEnv(dir, failReload)

	err := runOrder(e, []string{anchor, c}, false)
	if !errors.Is(err, app.ErrReadBack) {
		t.Fatalf("err = %v, want ErrReadBack", err)
	}
	if !strings.Contains(out.String(), "Grouping after ") {
		t.Errorf("no headline for the order that landed:\n%s", out)
	}
	noTree(t, out.String(), "Alpha", "Beta", "Gamma")
}

// createWithOrd creates a root task with the given t:ord: key, bypassing
// tasker's own key choice.
func createWithOrd(t *testing.T, dir, title, ord string) string {
	t.Helper()
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatalf("gitbug.Open: %v", err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()
	id, err := r.Create(title, "", []string{task.OrdPrefix + ord})
	if err != nil {
		t.Fatalf("Create(%q): %v", title, err)
	}
	return id
}

// A pending story start raised is headlined "started" when the read-back
// fails, never "pulled back" (v3, i1).
func TestStatusReadBackFailureHeadlinesARaisedAncestorAsStarted(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ts := seedApp(t, dir, func(a *app.App) []*task.Task {
		s := mustCreate(t, a, "Story", "")
		return []*task.Task{s, mustCreate(t, a, "Child", s.ID)}
	})
	story, child := ts[0], ts[1]
	e, out := testEnv(dir, failReload)

	err := runStatus(e, verbNamed(t, "start"), []string{child.ID}, false, false)
	if !errors.Is(err, app.ErrReadBack) {
		t.Fatalf("err = %v, want ErrReadBack", err)
	}
	if !strings.Contains(out.String(), "Task "+render.Ref(story)+" started") {
		t.Errorf("no started headline for the raised story:\n%s", out)
	}
	if strings.Contains(out.String(), "pulled back") {
		t.Errorf("a raised story is headlined pulled back:\n%s", out)
	}
}

// reset --force carries a closed subtask down; when the read-back fails its
// headline says it was reset, not pulled back: only ancestors are pulled back
// (final review).
func TestResetForceReadBackFailureHeadlinesASubtaskAsReset(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ts := seedApp(t, dir, func(a *app.App) []*task.Task {
		r := mustCreate(t, a, "Root", "")
		l := mustCreate(t, a, "Leaf", r.ID)
		if _, err := a.SetStatuses([]string{r.ID, l.ID}, task.StatusDone, false); err != nil {
			t.Fatal(err)
		}
		return []*task.Task{r, l}
	})
	r, l := ts[0], ts[1]
	e, out := testEnv(dir, failReload)

	err := runStatus(e, verbNamed(t, "reset"), []string{r.ID}, true, false)
	if !errors.Is(err, app.ErrReadBack) {
		t.Fatalf("err = %v, want ErrReadBack", err)
	}
	if strings.Contains(out.String(), render.Ref(l)+" pulled back") {
		t.Errorf("the carried subtask is headlined pulled back:\n%s", out)
	}
}

// A story a close returned to review is headlined "back in review" when the
// read-back fails, never as closed itself (k0).
func TestStatusReadBackFailureHeadlinesAReturnedParent(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ts := seedApp(t, dir, func(a *app.App) []*task.Task {
		s := mustCreate(t, a, "Story", "")
		c := mustCreate(t, a, "Child", s.ID)
		for _, step := range []struct {
			id string
			to task.Status
		}{{c.ID, task.StatusInReview}, {s.ID, task.StatusInReview}, {c.ID, task.StatusInProgress}} {
			if _, err := a.SetStatuses([]string{step.id}, step.to, false); err != nil {
				t.Fatalf("SetStatuses: %v", err)
			}
		}
		return []*task.Task{s, c}
	})
	story, child := ts[0], ts[1]
	e, out := testEnv(dir, failReload)

	err := runStatus(e, verbNamed(t, "done"), []string{child.ID}, false, false)
	if !errors.Is(err, app.ErrReadBack) {
		t.Fatalf("err = %v, want ErrReadBack", err)
	}
	if !strings.Contains(out.String(), "Task "+render.Ref(story)+" back in review") {
		t.Errorf("no back in review headline for the story:\n%s", out)
	}
}

// A labelling that fails part way names the tasks it did label.
func TestLabelFailingPartWayNamesWhatLanded(t *testing.T) {
	dir := testrepo.New(t)
	a1, b1 := twoOpen(t, dir)
	e, out := testEnv(dir, failWriteOf(b1.ID))
	if err := runRoot(e, "label", a1.ID, b1.ID, "--add", "x"); err == nil {
		t.Fatal("label succeeded")
	}
	if want := "Task " + render.Ref(a1) + " labelled\n"; out.String() != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
}
