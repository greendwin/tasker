package app_test

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/dottasker"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// importTasker runs ImportTasker inside one Command, the way tasker upgrade
// does, and returns its result.
func importTasker(t *testing.T, dir string) app.TaskerResult {
	t.Helper()
	res, err := tryImportTasker(t, dir)
	if err != nil {
		t.Fatalf("ImportTasker: %v", err)
	}
	return res
}

// tryImportTasker is importTasker returning the error instead of failing.
func tryImportTasker(t *testing.T, dir string) (app.TaskerResult, error) {
	t.Helper()
	var res app.TaskerResult
	var err error
	withApp(t, dir, func(a *app.App) {
		_, err = a.Command(func() (render.Summary, error) {
			var ierr error
			res, ierr = a.ImportTasker(dir)
			if ierr != nil || !res.Found || res.Already {
				return render.Summary{}, ierr
			}
			return render.Summary{Verb: "upgrade", Words: []string{".tasker"}}, nil
		})
	})
	return res, err
}

// taskerRepo is a fresh repository holding a copy of dottasker's fixture
// tree at its root.
func taskerRepo(t *testing.T) string {
	t.Helper()
	dir := testrepo.New(t)
	src := filepath.Join("..", "dottasker", "testdata", "board")
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// writeTasker writes text to dir/.tasker/<rel>.
func writeTasker(t *testing.T, dir, rel, text string) {
	t.Helper()
	p := filepath.Join(dir, ".tasker", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// commitsOrNone is boardCommits, or 0 while the board ref does not exist.
func commitsOrNone(t *testing.T, dir string) int {
	t.Helper()
	if err := exec.Command("git", "-C", dir, "rev-parse", "--verify", "-q", "refs/tasker/data").Run(); err != nil {
		return 0
	}
	return boardCommits(t, dir)
}

// rowIDs is the old ids of rows, in order.
func rowIDs(rows []app.TaskerRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.OldID)
	}
	return out
}

// fixtureOrder is dottasker's fixture flattened: old id, status as it must
// land, depth. s03t01 is open under archive/, so it lands cancelled.
var fixtureOrder = []struct {
	id     string
	status task.Status
	depth  int
}{
	{"s02", task.StatusPending, 0},
	{"s02t01", task.StatusDone, 1},
	{"s02t02", task.StatusPending, 1},
	{"s02t0201", task.StatusPending, 2},
	{"s02t03", task.StatusPending, 1},
	{"s01", task.StatusInProgress, 0},
	{"s01t01", task.StatusPending, 1},
	{"s01t02", task.StatusInReview, 1},
	{"s01t03", task.StatusCancelled, 1},
	{"s01t04", task.StatusDone, 1},
	{"s03", task.StatusDone, 0},
	{"s03t01", task.StatusCancelled, 1},
	{"s10", task.StatusPending, 0},
}

func TestImportTaskerFixture(t *testing.T) {
	t.Parallel()

	dir := taskerRepo(t)
	before := commitsOrNone(t, dir)

	res := importTasker(t, dir)

	if !res.Found || res.Already {
		t.Fatalf("Found %v, Already %v; want found and imported", res.Found, res.Already)
	}
	if len(res.Rows) != len(fixtureOrder) {
		t.Fatalf("rows = %v, want %d", rowIDs(res.Rows), len(fixtureOrder))
	}
	b := boardOf(t, dir)
	byOld := map[string]*task.Task{}
	for i, w := range fixtureOrder {
		r := res.Rows[i]
		got := b.Tasks[r.Task.ID]
		byOld[r.OldID] = got
		if r.OldID != w.id || got.From != w.id || got.Status != w.status || r.Depth != w.depth {
			t.Errorf("row %d = %s %v depth %d (from %q); want %s %v depth %d",
				i, r.OldID, got.Status, r.Depth, got.From, w.id, w.status, w.depth)
		}
		if open := !got.Status.Closed(); open != (got.Alias != "") {
			t.Errorf("%s: status %v, alias %q; want an alias exactly when open", w.id, got.Status, got.Alias)
		}
		if got.Cat != "" {
			t.Errorf("%s: category %q, want none", w.id, got.Cat)
		}
	}
	if res.Open != 8 {
		t.Errorf("Open = %d, want 8", res.Open)
	}
	parents := map[string]string{
		"s02t01": "s02", "s02t02": "s02", "s02t0201": "s02t02", "s02t03": "s02",
		"s01t01": "s01", "s01t02": "s01", "s01t03": "s01", "s01t04": "s01", "s03t01": "s03",
	}
	for _, w := range fixtureOrder {
		want := ""
		if p := parents[w.id]; p != "" {
			want = byOld[p].ID
		}
		if got := byOld[w.id].ParentID; got != want {
			t.Errorf("%s: parent %q, want %q", w.id, got, want)
		}
	}
	if got := byOld["s01"]; got.Title != "Basic story" ||
		!strings.HasPrefix(got.Description, "Lead text.") || strings.Contains(got.Description, "## Subtasks") {
		t.Errorf("s01 = %q / %q", got.Title, got.Description)
	}
	for _, w := range fixtureOrder {
		todo := slices.Contains(byOld[w.id].Labels, task.TodoLabel)
		if todo != (w.id == "s01t01") {
			t.Errorf("%s: todo %v", w.id, todo)
		}
	}
	var stories []string
	for _, s := range res.Stories {
		stories = append(stories, s.From)
	}
	if !slices.Equal(stories, []string{"s02", "s01", "s10"}) {
		t.Errorf("Stories = %v, want the open roots s02 s01 s10", stories)
	}
	if n := commitsOrNone(t, dir) - before; n != 1 {
		t.Errorf("%d board commits, want 1", n)
	}
	if got := lastCommitSubject(t, dir); got != "tasker: upgrade .tasker" {
		t.Errorf("tip subject = %q", got)
	}
}

// TestImportTaskerPullsBackParentAheadOfWork: the board's rule that a task
// is never ahead of its children wins over the recorded status. The folded
// heal pulls the parent back inside the import's one commit.
func TestImportTaskerPullsBackParentAheadOfWork(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	writeTasker(t, dir, "s05-x.md",
		"---\nid: s05\nstatus: done\n---\n\n# X\n\n## Subtasks\n\n- [ ] s05t01: open\n")
	before := commitsOrNone(t, dir)

	res := importTasker(t, dir)

	b := boardOf(t, dir)
	if len(res.Rows) != 2 {
		t.Fatalf("rows = %v", rowIDs(res.Rows))
	}
	story, sub := b.Tasks[res.Rows[0].Task.ID], b.Tasks[res.Rows[1].Task.ID]
	if story.Status != task.StatusInProgress || story.Alias == "" {
		t.Errorf("s05 = %v, alias %q; want in-progress with an alias", story.Status, story.Alias)
	}
	if sub.Status != task.StatusPending || sub.ParentID != story.ID {
		t.Errorf("s05t01 = %v under %q; want pending under s05", sub.Status, sub.ParentID)
	}
	if closed, _ := statusLabelsOf(t, dir, story.ID); closed {
		t.Errorf("s05 is still closed in storage")
	}
	if len(res.PulledBack) != 1 || res.PulledBack[0].ID != story.ID || res.PulledBack[0].Status != task.StatusInProgress {
		t.Errorf("PulledBack = %v, want s05 in progress", res.PulledBack)
	}
	if n := commitsOrNone(t, dir) - before; n != 1 {
		t.Errorf("%d board commits, want 1", n)
	}
}

func TestImportTaskerRerunChangesNothing(t *testing.T) {
	t.Parallel()

	dir := taskerRepo(t)
	first := importTasker(t, dir)
	before := commitsOrNone(t, dir)
	writeTasker(t, dir, "s11-new.md", "---\nid: s11\nstatus: pending\n---\n\n# New after import\n")

	res := importTasker(t, dir)

	if !res.Already {
		t.Errorf("Already = false, want true")
	}
	if !slices.Equal(rowIDs(res.Rows), rowIDs(first.Rows)) || res.Open != first.Open {
		t.Errorf("rows = %v (open %d), want %v (open %d)", rowIDs(res.Rows), res.Open, rowIDs(first.Rows), first.Open)
	}
	if !slices.Equal(res.Missing, []string{"s11"}) {
		t.Errorf("Missing = %v, want the s11 the board lacks", res.Missing)
	}
	if res.Stories != nil {
		t.Errorf("Stories = %v, want nil on a rerun", res.Stories)
	}
	if n := commitsOrNone(t, dir); n != before {
		t.Errorf("board commits %d → %d, want unchanged", before, n)
	}
	for _, tk := range boardOf(t, dir).Tasks {
		if tk.Title == "New after import" {
			t.Errorf("s11 was imported on a rerun")
		}
	}
}

// A write that fails partway takes the import's earlier writes back, so the
// next run imports the whole tree.
func TestImportTaskerFailedMidwayLeavesTheBoardAsItWas(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name     string
		existing bool
	}{{"on a board", true}, {"with no board yet", false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			dir := taskerRepo(t)
			want := 0
			if c.existing {
				withApp(t, dir, func(a *app.App) { mustCreate(t, a, "Existing", "") })
				want = 1
			}
			before := commitsOrNone(t, dir)

			err := failingImport(t, dir, 5, func() {})
			if !errors.Is(err, errDiskFull) || !strings.Contains(err.Error(), "nothing was imported") {
				t.Errorf("err = %v, want %v and that nothing was imported", err, errDiskFull)
			}
			if got := len(boardOf(t, dir).Tasks); got != want {
				t.Errorf("%d tasks on the board after the failure, want %d", got, want)
			}
			if n := commitsOrNone(t, dir); c.existing && n != before {
				t.Errorf("board commits %d → %d, want unchanged", before, n)
			}

			res := importTasker(t, dir)
			if res.Already || len(res.Rows) != len(fixtureOrder) {
				t.Errorf("rerun: Already %v, %d rows; want the whole tree of %d", res.Already, len(res.Rows), len(fixtureOrder))
			}
		})
	}
}

// A partial import that cannot be taken back, since another process wrote
// after it, is said to be one, by the failure and by the rerun.
func TestImportTaskerRerunNamesWhatAPartialImportMissed(t *testing.T) {
	t.Parallel()

	dir := taskerRepo(t)
	err := failingImport(t, dir, 5, func() {
		withApp(t, dir, func(a *app.App) { mustCreate(t, a, "Theirs", "") })
	})
	if !errors.Is(err, errDiskFull) || !strings.Contains(err.Error(), "partly imported") {
		t.Errorf("err = %v, want %v and that the import is partial", err, errDiskFull)
	}

	before := commitsOrNone(t, dir)
	res := importTasker(t, dir)
	var want []string
	for _, f := range fixtureOrder[4:] {
		want = append(want, f.id)
	}
	if !res.Already || len(res.Rows) != 4 || !slices.Equal(res.Missing, want) {
		t.Errorf("rerun: Already %v, rows %v, Missing %v; want 4 rows and %v missing", res.Already, rowIDs(res.Rows), res.Missing, want)
	}
	if n := commitsOrNone(t, dir); n != before {
		t.Errorf("board commits %d → %d, want unchanged", before, n)
	}
}

// failingImport is tryImportTasker whose nth create fails with errDiskFull,
// after before has run.
func failingImport(t *testing.T, dir string, nth int, before func()) (err error) {
	t.Helper()
	withApp(t, dir, func(a *app.App) {
		n := 0
		a.SetPlaceForTest(func(_ string, next func() error) error {
			if n++; n == nth {
				before()
				return errDiskFull
			}
			return next()
		})
		_, err = a.Command(func() (render.Summary, error) {
			_, err := a.ImportTasker(dir)
			return render.Summary{}, err
		})
	})
	return err
}

func TestImportTaskerAppendsAfterExistingRoots(t *testing.T) {
	t.Parallel()

	dir := taskerRepo(t)
	var existing string
	withApp(t, dir, func(a *app.App) { existing = mustCreate(t, a, "Existing", "") })

	importTasker(t, dir)

	var got []string
	for _, r := range boardOf(t, dir).Roots {
		if r.ID == existing {
			got = append(got, "Existing")
		} else {
			got = append(got, r.From)
		}
	}
	if want := []string{"Existing", "s02", "s01", "s03", "s10"}; !slices.Equal(got, want) {
		t.Errorf("roots = %v, want %v", got, want)
	}
}

func TestImportTaskerRefusesBadTitleBeforeWriting(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	writeTasker(t, dir, "s01-a.md", "---\nid: s01\nstatus: pending\n---\n\n# Bad \x1b[31m title\n")
	before := commitsOrNone(t, dir)

	_, err := tryImportTasker(t, dir)

	var pe *dottasker.ProblemsError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v, want a *dottasker.ProblemsError", err)
	}
	if want := []string{".tasker/s01-a.md: s01: title must be printable text"}; !slices.Equal(pe.Problems, want) {
		t.Errorf("problems = %q, want %q", pe.Problems, want)
	}
	if n := commitsOrNone(t, dir); n != before {
		t.Errorf("board commits %d → %d, want unchanged", before, n)
	}
}

// Every title and description the board refuses is reported in one go.
func TestImportTaskerCollectsEveryBadText(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	writeTasker(t, dir, "s01-a.md", "---\nid: s01\n---\n\n# Bad \x1b title\n\nBad \x1b text.\n")
	writeTasker(t, dir, "s02-b.md", "---\nid: s02\n---\n\n# Fine\n\n## Subtasks\n\n- [ ] s02t01: Bad \x1b child\n")
	before := commitsOrNone(t, dir)

	_, err := tryImportTasker(t, dir)

	var pe *dottasker.ProblemsError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v, want a *dottasker.ProblemsError", err)
	}
	want := []string{
		".tasker/s01-a.md: s01: title must be printable text",
		".tasker/s01-a.md: s01: description must be printable text",
		".tasker/s02-b.md: s02t01: title must be printable text",
	}
	if !slices.Equal(pe.Problems, want) {
		t.Errorf("problems = %q, want %q", pe.Problems, want)
	}
	if n := commitsOrNone(t, dir); n != before {
		t.Errorf("board commits %d → %d, want unchanged", before, n)
	}
}

func TestImportTaskerNoDir(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	before := commitsOrNone(t, dir)

	res := importTasker(t, dir)

	if res.Found || len(res.Rows) != 0 {
		t.Errorf("result = %+v, want nothing found", res)
	}
	if n := commitsOrNone(t, dir); n != before {
		t.Errorf("board commits %d → %d, want unchanged", before, n)
	}
}

// A task recorded done above open work and listed in .todo is open after the
// import's heal, so it gets todo like any other open listed task.
func TestImportTaskerTodoOnPulledBackParent(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	writeTasker(t, dir, "s05-x.md",
		"---\nid: s05\nstatus: done\n---\n\n# X\n\n## Subtasks\n\n- [ ] s05t01: open\n")
	writeTasker(t, dir, ".todo", "s05\n")
	before := commitsOrNone(t, dir)

	res := importTasker(t, dir)

	b := boardOf(t, dir)
	story := b.Tasks[res.Rows[0].Task.ID]
	if story.Status.Closed() || !slices.Contains(story.Labels, task.TodoLabel) {
		t.Errorf("s05 = %v, labels %v; want open with todo", story.Status, story.Labels)
	}
	if n := commitsOrNone(t, dir) - before; n != 1 {
		t.Errorf("%d board commits, want 1", n)
	}
}
