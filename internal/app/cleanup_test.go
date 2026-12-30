package app_test

import (
	"os/exec"
	"slices"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func cleanupReport(t *testing.T, a *app.App) task.CleanupReport {
	t.Helper()
	r, err := a.CleanupReport()
	if err != nil {
		t.Fatalf("CleanupReport: %v", err)
	}
	return r
}

func cleanupByHash(files []task.CleanupFile, hash string) (task.CleanupFile, bool) {
	for _, f := range files {
		if f.Hash == hash {
			return f, true
		}
	}
	return task.CleanupFile{}, false
}

func TestCleanupReportContent(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		one, two := mustCreate(t, a, "One", ""), mustCreate(t, a, "Two", "")
		shared := prepared(t, []byte("shared log"), "run.log")
		onOne := attach(t, a, one, shared, testPicture(t, "A.PNG", 1), prepared(t, []byte("all:"), "Makefile"), testPicture(t, "", 2))
		onTwo := attach(t, a, two, prepared(t, []byte("shared log"), "other.txt"))

		r := cleanupReport(t, a)
		if len(r.Files) != 4 || len(r.Unused) != 0 || r.Leftover != 0 {
			t.Fatalf("report = %d files, %d unused, %d leftover; want 4, 0, 0", len(r.Files), len(r.Unused), r.Leftover)
		}
		if r.History <= 0 {
			t.Errorf("history = %d, want more than 0", r.History)
		}
		f, _ := cleanupByHash(r.Files, onOne[0].Hash)
		if f.Name != "run.log" || f.Type != "log" || !f.Here || f.Size <= 0 || f.Closed ||
			len(f.Tickets) != 2 || f.Tickets[0].ID != one || f.Tickets[1].ID != two {
			t.Errorf("the shared content = %+v, want run.log, log, once, on both tickets, open", f)
		}
		if onTwo[0].Hash != onOne[0].Hash {
			t.Fatal("the contents differ")
		}
		for i, want := range []string{"png", "none", "png"} {
			if f, _ := cleanupByHash(r.Files, onOne[i+1].Hash); f.Type != want {
				t.Errorf("type of %q = %q, want %q", f.Name, f.Type, want)
			}
		}
		if !slices.IsSortedFunc(r.Files, func(x, y task.CleanupFile) int { return int(y.Size - x.Size) }) {
			t.Errorf("files are not largest first: %+v", r.Files)
		}

		// Closed only when both tickets are.
		finish := func(id string) {
			t.Helper()
			if _, err := a.SetStatuses([]string{id}, task.StatusDone, false); err != nil {
				t.Fatal(err)
			}
		}
		finish(two)
		if f, _ := cleanupByHash(cleanupReport(t, a).Files, onOne[0].Hash); f.Closed {
			t.Error("closed with one ticket open")
		}
		finish(one)
		if f, _ := cleanupByHash(cleanupReport(t, a).Files, onOne[0].Hash); !f.Closed {
			t.Error("not closed with both tickets done")
		}
	})
}

func TestCleanupReportUnusedAndCleaned(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "One", "")
		files := attach(t, a, id, prepared(t, []byte("kept"), "k.log"), prepared(t, []byte("dropped"), "d.log"), prepared(t, []byte("cleaned"), "c.log"))
		if _, err := a.RemoveFiles(id, []int{2}); err != nil {
			t.Fatal(err)
		}
		markCleaned(t, dir, id, files[2])
		if err := a.Reload(); err != nil {
			t.Fatal(err)
		}

		r := cleanupReport(t, a)
		if len(r.Files) != 1 || r.Files[0].Hash != files[0].Hash {
			t.Errorf("files = %+v, want only the kept one", r.Files)
		}
		if len(r.Unused) != 1 || r.Unused[0].Hash != files[1].Hash || r.Unused[0].Size <= 0 || !r.Unused[0].Here {
			t.Errorf("unused = %+v, want the dropped one", r.Unused)
		}
		if r.Leftover != 1 {
			t.Errorf("leftover = %d, want the cleaned one", r.Leftover)
		}
		if r.HasRemote || r.Unreadable != 0 {
			t.Errorf("report = %+v", r)
		}
	})
}

func TestCleanupReportAway(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "One", "")
		files := attach(t, a, id, prepared(t, []byte("gone"), "g.log"))
		runGitIn(t, dir, "update-ref", "-d", fileRef(files[0].Hash))
		r := cleanupReport(t, a)
		if len(r.Files) != 1 || r.Files[0].Here || r.Files[0].Size != -1 {
			t.Errorf("files = %+v, want one that is not here", r.Files)
		}
	})
}

func runGitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestCleanupReportBrokenRecordNamesFile(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "One", "")
		hash := writeBlob(t, dir, "named by a record this tasker cannot read")
		runGitIn(t, dir, "update-ref", fileRef(hash), hash)
		setRawLabels(t, dir, id, []string{task.FilePrefix + "x:" + hash + ":oops"}, nil)
		if err := a.Reload(); err != nil {
			t.Fatal(err)
		}
		if r := cleanupReport(t, a); len(r.Unused) != 0 {
			t.Errorf("unused = %+v, want none: a record that cannot be read names it", r.Unused)
		}
	})
}
