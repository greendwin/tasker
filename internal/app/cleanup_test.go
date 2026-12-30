package app_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/render"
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

// board's own reading of the uses of files, as sync reads it.
func usesOn(t *testing.T, dir string) task.FileUses {
	t.Helper()
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	uses, err := r.FileUses()
	if err != nil {
		t.Fatal(err)
	}
	return uses
}

func TestCleanupReportCountsTicketsTheBoardHides(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		hidden := mustCreate(t, a, "Hidden", "")
		closedHidden := mustCreate(t, a, "Closed hidden", "")
		x, y := mustCreate(t, a, "X", ""), mustCreate(t, a, "Y", "")
		orphan := mustCreate(t, a, "Orphan", "")
		onHidden := attach(t, a, hidden, prepared(t, []byte("on a category"), "h.log"))[0]
		onClosed := attach(t, a, closedHidden, prepared(t, []byte("on a closed category"), "c.log"))[0]
		onCycle := attach(t, a, x, prepared(t, []byte("on a cycle"), "x.log"))[0]
		onOrphan := attach(t, a, orphan, prepared(t, []byte("under a parent that is gone"), "o.log"))[0]
		// The board takes these tickets out of its tree, or rebuilds it.
		setRawLabels(t, dir, hidden, []string{task.KindPrefix + task.KindCategory}, nil)
		setRawLabels(t, dir, closedHidden, []string{task.KindPrefix + task.KindCategory}, nil)
		if _, err := a.SetStatuses([]string{closedHidden}, task.StatusDone, false); err != nil {
			t.Fatal(err)
		}
		setRawLabels(t, dir, x, []string{task.ParentPrefix + y}, nil)
		setRawLabels(t, dir, y, []string{task.ParentPrefix + x}, nil)
		setRawLabels(t, dir, orphan, []string{task.ParentPrefix + strings.Repeat("ab", 32)}, nil)
		if err := a.Reload(); err != nil {
			t.Fatal(err)
		}

		r := cleanupReport(t, a)
		if len(r.Unused) != 0 {
			t.Fatalf("unused = %+v: a ticket the board hides names them", r.Unused)
		}
		for _, f := range []task.File{onHidden, onClosed, onCycle, onOrphan} {
			c, ok := cleanupByHash(r.Files, f.Hash)
			if !ok || len(c.Tickets) != 1 || c.Tickets[0] == nil || c.Tickets[0].ID == "" {
				t.Errorf("%s: %+v, want it on its ticket", f.Name, c)
			}
		}
		if c, _ := cleanupByHash(r.Files, onHidden.Hash); c.Closed {
			t.Error("a category ticket that is open counts as closed")
		}
		if c, _ := cleanupByHash(r.Files, onClosed.Hash); !c.Closed {
			t.Error("a category ticket that is done does not count as closed")
		}
		// Each of the four has a line that ends in its ticket and state.
		out := render.CleanupReport(r, render.Options{})
		for name, want := range map[string]struct{ id, state string }{
			"h.log": {hidden, "open"}, "c.log": {closedHidden, "done"}, "x.log": {x, "open"}, "o.log": {orphan, "open"},
		} {
			shown := false
			for line := range strings.Lines(out) {
				if strings.Contains(line, "  "+name+"  ") {
					shown = strings.Contains(line, want.id[:7]+"  ") && strings.HasSuffix(line, "  "+want.state+"\n")
				}
			}
			if !shown {
				t.Errorf("no line with %s, its ticket and %q in:\n%s", name, want.state, out)
			}
		}
		for _, f := range r.Files {
			if render.HeaderRef(f.Tickets[0]) == "" {
				t.Errorf("%s has an empty ref", f.Name)
			}
		}
	})
}

func TestCleanupReportAgreesWithSync(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		plain, cat := mustCreate(t, a, "Plain", ""), mustCreate(t, a, "Cat", "")
		files := attach(t, a, plain, prepared(t, []byte("wanted"), "w.log"), prepared(t, []byte("covered"), "c.log"),
			prepared(t, []byte("removed"), "r.log"), prepared(t, []byte("covered and broken"), "b.log"))
		onCat := attach(t, a, cat, prepared(t, []byte("on a category, covered"), "k.log"))[0]
		setRawLabels(t, dir, cat, []string{task.KindPrefix + task.KindCategory}, nil)
		markCleaned(t, dir, plain, files[1])
		markCleaned(t, dir, plain, files[3])
		markCleaned(t, dir, cat, onCat)
		setRawLabels(t, dir, plain, []string{task.FilePrefix + "9:" + files[3].Hash + ":broken"}, nil)
		if _, err := a.RemoveFiles(plain, []int{3}); err != nil {
			t.Fatal(err)
		}
		if err := a.Reload(); err != nil {
			t.Fatal(err)
		}

		r := cleanupReport(t, a)
		uses := usesOn(t, dir)
		for _, f := range r.Unused {
			if uses.Wanted[f.Hash] || uses.Cleaned[f.Hash] {
				t.Errorf("%s is unused here, but sync counts it as named", f.Hash)
			}
		}
		for _, f := range r.Files {
			if !uses.Wanted[f.Hash] {
				t.Errorf("%s is on a ticket here, but sync does not want it", f.Hash)
			}
		}
		held := 0
		for h := range uses.Cleaned {
			if fileHeld(t, dir, h) {
				held++
			}
		}
		if r.Leftover != held || held != 2 {
			t.Errorf("leftover = %d, sync's cleaned and held = %d, want 2", r.Leftover, held)
		}
		if len(r.Unused) != 1 || r.Unused[0].Hash != files[2].Hash {
			t.Errorf("unused = %+v, want the removed one only", r.Unused)
		}
	})
}

func TestCleanupReportMarkWithoutRecord(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "One", "")
		f := attach(t, a, id, prepared(t, []byte("marked"), "m.log"))[0]
		markCleaned(t, dir, id, f)
		setRawLabels(t, dir, id, nil, []string{f.Label()}) // the record goes, the mark stays
		if err := a.Reload(); err != nil {
			t.Fatal(err)
		}
		// Sync calls such a file one that no ticket names, so does the report.
		r := cleanupReport(t, a)
		uses := usesOn(t, dir)
		if uses.Wanted[f.Hash] || uses.Cleaned[f.Hash] || len(r.Unused) != 1 || r.Leftover != 0 || len(r.Files) != 0 {
			t.Errorf("unused = %+v, leftover = %d, files = %d; sync's uses = %+v", r.Unused, r.Leftover, len(r.Files), uses)
		}
	})
}

func TestCleanupReportFilesReadBeforeTheBoard(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "One", "")
		var attached task.File
		once := true
		a.SetCleanupScanForTest(func() {
			if !once {
				return
			}
			once = false
			// Another process attaches after the refs were read.
			withApp(t, dir, func(b *app.App) {
				attached = attach(t, b, id, prepared(t, []byte("late"), "late.log"))[0]
			})
		})
		r := cleanupReport(t, a)
		if len(r.Unused) != 0 {
			t.Errorf("unused = %+v: a file attached meanwhile is on a ticket", r.Unused)
		}
		if c, ok := cleanupByHash(r.Files, attached.Hash); !ok || !c.Here {
			t.Errorf("the file attached meanwhile = %+v, %v; want it here, on its ticket", c, ok)
		}
		tip, err := a.BoardTip()
		if err != nil || r.Board != tip {
			t.Errorf("report decided by board %q, the board is at %q (%v)", r.Board, tip, err)
		}
	})
}
