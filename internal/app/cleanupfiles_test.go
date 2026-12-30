package app_test

import (
	"crypto/sha1"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

const day = 24 * time.Hour

func planCleanup(t *testing.T, a *app.App, c task.CleanupChoice) task.CleanupPlan {
	t.Helper()
	p, err := a.PlanCleanup(c, &gitbug.RemoteFiles{})
	if err != nil {
		t.Fatalf("PlanCleanup(%+v): %v", c, err)
	}
	return p
}

func cleanUp(t *testing.T, a *app.App, p task.CleanupPlan) []task.CleanupFile {
	t.Helper()
	left, err := a.Cleanup(p)
	if err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	return left
}

func byHashes(hashes ...string) task.CleanupChoice { return task.CleanupChoice{Hashes: hashes} }

func finish(t *testing.T, a *app.App, s task.Status, ids ...string) {
	t.Helper()
	if _, err := a.SetStatuses(ids, s, false); err != nil {
		t.Fatal(err)
	}
}

func boardAt(t *testing.T, a *app.App) string {
	t.Helper()
	tip, err := a.BoardTip()
	if err != nil {
		t.Fatal(err)
	}
	return tip
}

// wantPlanned checks which files the plan has, by name.
func wantPlanned(t *testing.T, p task.CleanupPlan, want ...string) {
	t.Helper()
	got := names(p.Files)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("planned %q, want %q", got, want)
	}
}

func names(files []task.CleanupFile) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Name)
	}
	slices.Sort(out)
	return out
}

// marksOn is the marks stored on a ticket.
func marksOn(t *testing.T, dir, id string) []task.CleanedMark {
	t.Helper()
	return task.ParseLabels(rawLabels(t, dir, id)).Cleaned
}

// blobHash is the hash git gives data.
func blobHash(data string) string {
	return fmt.Sprintf("%x", sha1.Sum([]byte("blob "+strconv.Itoa(len(data))+"\x00"+data)))
}

// gitOutIn is what git prints in dir.
func gitOutIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

// samePrefix is two contents whose hashes share their first four characters.
func samePrefix(t *testing.T) (one, two string) {
	t.Helper()
	seen := map[string]string{}
	for i := range 5000 {
		data := strconv.Itoa(i)
		h := blobHash(data)
		if other, ok := seen[h[:4]]; ok {
			return other, data
		}
		seen[h[:4]] = data
	}
	t.Fatal("no two hashes start the same")
	return "", ""
}

func TestPlanCleanupByHash(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		open, done := mustCreate(t, a, "Open", ""), mustCreate(t, a, "Done", "")
		dupA, dupB := samePrefix(t)
		on := attach(t, a, open, prepared(t, []byte("on both"), "both.log"), prepared(t, []byte("cleaned"), "c.log"),
			prepared(t, []byte("dropped"), "d.log"), prepared(t, []byte(dupA), "a.log"), prepared(t, []byte(dupB), "b.log"))
		attach(t, a, done, prepared(t, []byte("on both"), "both.log"))
		finish(t, a, task.StatusDone, done)
		if _, err := a.RemoveFiles(open, []int{3}); err != nil {
			t.Fatal(err)
		}
		markCleaned(t, dir, open, on[1])
		before := boardAt(t, a)

		good := on[0].Hash
		p := planCleanup(t, a, byHashes(good[:4], strings.ToUpper(good[:9]), good))
		wantPlanned(t, p, "both.log")
		if f := p.Files[0]; !f.Here || f.Size <= 0 || f.Closed || len(f.Tickets) != 2 {
			t.Errorf("planned %+v, want it here, on both tickets, one open", f)
		}

		for _, tc := range []struct{ name, hash, want string }{
			{"short", good[:3], "4 to 40"},
			{"long", good + "0", "4 to 40"},
			{"not hex", "abcg", "4 to 40"},
			{"unknown", "0123456789", "no file"},
			{"ambiguous", blobHash(dupA)[:4], "more than one file"},
			{"cleaned up", on[1].Hash[:8], "already cleaned up"},
		} {
			_, err := a.PlanCleanup(byHashes(good, tc.hash), &gitbug.RemoteFiles{})
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), tc.hash) {
				t.Errorf("%s: %v, want an error with %q and %q", tc.name, err, tc.hash, tc.want)
			}
		}
		if boardAt(t, a) != before {
			t.Error("planning wrote to the board")
		}
	})
}

func TestPlanCleanupRefusesARecordItCannotRead(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "One", "")
		f := attach(t, a, id, prepared(t, []byte("named twice"), "n.log"))[0]
		finish(t, a, task.StatusDone, id)
		setRawLabels(t, dir, id, []string{task.FilePrefix + "x:" + f.Hash + ":oops"}, nil)
		if _, err := a.PlanCleanup(byHashes(f.Hash), &gitbug.RemoteFiles{}); err == nil || !strings.Contains(err.Error(), "cannot read") {
			t.Errorf("by hash: %v, want a refusal", err)
		}
		p := planCleanup(t, a, task.CleanupChoice{Closed: true})
		if len(p.Files) != 0 || p.Skipped != (task.CleanupSkipped{Unparsed: 1}) {
			t.Errorf("--closed plans %q, skips %+v", names(p.Files), p.Skipped)
		}
	})
}

func TestPlanCleanupClosed(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		now := time.Now().Truncate(time.Second)
		ago := func(days int) time.Time { return now.Add(-time.Duration(days) * day) }
		a.SetFileNowForTest(ago(200))
		old, older, late := mustCreate(t, a, "Old", ""), mustCreate(t, a, "Older", ""), mustCreate(t, a, "Late", "")
		unknown, ahead, open := mustCreate(t, a, "Unknown", ""), mustCreate(t, a, "Ahead", ""), mustCreate(t, a, "Open", "")
		// file attaches one content to several tickets, under its own name or as.
		file := func(name string) func(id string, as ...string) {
			return func(id string, as ...string) {
				attach(t, a, id, prepared(t, []byte(name), slices.Concat(as, []string{name})[0]))
			}
		}
		file("plain.log")(old)
		file("PIC.PNG")(old)
		file("Makefile")(old)
		file("shared-open.log")(old)
		file("shared-open.log")(open)
		file("two-names.log")(old)
		file("two-names.log")(older, "two-names.txt")
		file("shared-marked.log")(old)
		file("shared-marked.log")(open)
		marked := a.Board().Tasks[open].Files[1]
		file("shared-late.log")(old)
		file("shared-late.log")(late)
		file("unknown.log")(unknown)
		file("ahead.log")(ahead)
		file("only-open.log")(open)
		a.SetFileNowForTest(ago(5))
		file("attached-late.log")(older)
		a.SetFileNowForTest(now)
		finish(t, a, task.StatusDone, old, older, late, unknown, ahead)
		markCleaned(t, dir, open, marked)
		a.SetClosedAtForTest(func(id string) (time.Time, bool, error) {
			switch id {
			case late:
				return ago(10), true, nil
			case unknown:
				return time.Time{}, false, nil
			case ahead:
				return ago(-1000), true, nil
			}
			return ago(100), true, nil
		})

		for _, tc := range []struct {
			name    string
			choice  task.CleanupChoice
			want    []string
			skipped task.CleanupSkipped
		}{
			{"log", task.CleanupChoice{Types: []string{"log"}},
				[]string{"plain.log", "shared-marked.log", "shared-late.log", "unknown.log", "ahead.log", "attached-late.log"},
				task.CleanupSkipped{Shared: 2}},
			{"png and none", task.CleanupChoice{Types: []string{"png", "none"}}, []string{"PIC.PNG", "Makefile"}, task.CleanupSkipped{}},
			{"no such type", task.CleanupChoice{Types: []string{"nope"}}, nil, task.CleanupSkipped{}},
			{"every type", task.CleanupChoice{},
				[]string{"plain.log", "PIC.PNG", "Makefile", "two-names.log", "shared-marked.log", "shared-late.log", "unknown.log", "ahead.log", "attached-late.log"},
				task.CleanupSkipped{Shared: 1}},
			{"log for 30 days", task.CleanupChoice{Types: []string{"log"}, OlderThan: 30 * day},
				[]string{"plain.log", "shared-marked.log"}, task.CleanupSkipped{Shared: 2, TooLate: 3, Unknown: 1}},
			{"log for 100 days", task.CleanupChoice{Types: []string{"log"}, OlderThan: 100 * day},
				nil, task.CleanupSkipped{Shared: 2, TooLate: 5, Unknown: 1}},
		} {
			tc.choice.Closed = true
			p := planCleanup(t, a, tc.choice)
			t.Log(tc.name)
			wantPlanned(t, p, tc.want...)
			if p.Skipped != tc.skipped {
				t.Errorf("%s: skipped %+v, want %+v", tc.name, p.Skipped, tc.skipped)
			}
		}
	})
}

// The ages come from the tickets' own history.
func TestPlanCleanupAgeFromHistory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "One", "")
		attach(t, a, id, prepared(t, []byte("data"), "a.log"))
		finish(t, a, task.StatusDone, id)
		choice := task.CleanupChoice{Closed: true, OlderThan: 30 * day}
		if p := planCleanup(t, a, choice); len(p.Files) != 0 || p.Skipped.TooLate != 1 {
			t.Errorf("just closed: %q, %+v", names(p.Files), p.Skipped)
		}
		a.SetFileNowForTest(time.Now().Add(31 * day))
		wantPlanned(t, planCleanup(t, a, choice), "a.log")
	})
}

func TestPlanCleanupAway(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "One", "")
		f := attach(t, a, id, prepared(t, []byte("only a remote has it"), "g.log"))[0]
		finish(t, a, task.StatusDone, id)
		runGitIn(t, dir, "update-ref", "-d", fileRef(f.Hash))
		p := planCleanup(t, a, task.CleanupChoice{Closed: true})
		if len(p.Files) != 1 || p.Files[0].Here || p.Files[0].Size != int64(f.Bytes) {
			t.Fatalf("planned %+v, want it with the size of its record", p.Files)
		}
		if left := cleanUp(t, a, p); len(left) != 0 || len(marksOn(t, dir, id)) != 1 {
			t.Errorf("left %v, marks %v", left, marksOn(t, dir, id))
		}
	})
}

func TestCleanupMarks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		var ids []string
		for _, title := range []string{"One", "Two", "Three"} {
			ids = append(ids, mustCreate(t, a, title, ""))
		}
		a.SetFileNowForTest(time.Unix(1700000000, 0))
		same := func() task.File {
			return attach(t, a, ids[0], prepared(t, []byte("same"), "same.log"))[0]
		}
		first := same()
		attach(t, a, ids[1], prepared(t, []byte("same"), "same.log"))
		attach(t, a, ids[2], prepared(t, []byte("same"), "same.log"))
		// A second record of the content, as a merge of two clones brings.
		second := first
		second.Number, second.Added = 2, time.Unix(1700000500, 0)
		setRawLabels(t, dir, ids[0], []string{second.Label()}, nil)
		other := attach(t, a, ids[1], prepared(t, []byte("other"), "other.log"))[0]

		now := time.Unix(1750000000, 0)
		a.SetFileNowForTest(now)
		p := planCleanup(t, a, byHashes(first.Hash))
		before := boardAt(t, a)
		if _, err := a.Command(func() (render.Summary, error) {
			left, err := a.Cleanup(p)
			if len(left) != 0 {
				t.Errorf("left %q", names(left))
			}
			return render.Summary{Verb: "cleanup"}, err
		}); err != nil {
			t.Fatal(err)
		}

		want := map[string][]time.Time{ids[0]: {first.Added, second.Added}, ids[1]: {first.Added}, ids[2]: {first.Added}}
		for id, added := range want {
			var got []time.Time
			for _, m := range marksOn(t, dir, id) {
				if m.Hash != first.Hash || !m.When.Equal(now) {
					t.Errorf("mark %+v", m)
				}
				got = append(got, m.Added)
			}
			slices.SortFunc(got, time.Time.Compare)
			if !slices.EqualFunc(got, added, time.Time.Equal) {
				t.Errorf("marks for %v, want %v", got, added)
			}
		}
		if n := strings.TrimSpace(gitOutIn(t, dir, "rev-list", "--count", before+"..refs/tasker/data")); n != "1" {
			t.Errorf("%s board commits, want 1", n)
		}
		steps, err := a.Journal(task.JournalQuery{Count: 1})
		if err != nil || len(steps) != 1 || len(steps[0].Changes) != 3 {
			t.Fatalf("journal = %+v, %v; want one step on three tickets", steps, err)
		}
		if fileHeld(t, dir, first.Hash) || !fileHeld(t, dir, other.Hash) {
			t.Error("the ref of the file is here, or that of another is not")
		}
		if err := a.Reload(); err != nil {
			t.Fatal(err)
		}
		if _, err := a.PlanCleanup(byHashes(first.Hash), &gitbug.RemoteFiles{}); err == nil ||
			!strings.Contains(err.Error(), "already cleaned up") || strings.Contains(err.Error(), "still here") {
			t.Errorf("a second time: %v", err)
		}
	})
}

func TestCleanupAfterAChange(t *testing.T) {
	t.Parallel()

	const reopened, again, renamed, gone, moved, elsewhere = 0, 1, 2, 3, 4, 5
	for _, during := range []bool{false, true} {
		dir := testrepo.New(t)
		withApp(t, dir, func(a *app.App) {
			var ids []string
			var files []task.File
			for i, name := range []string{"reopened", "again", "renamed", "gone", "moved", "elsewhere"} {
				ids = append(ids, mustCreate(t, a, name, ""))
				files = append(files, attach(t, a, ids[i], prepared(t, []byte(name), name+".log"))...)
			}
			fresh := mustCreate(t, a, "fresh", "")
			finish(t, a, task.StatusDone, ids...)
			p := planCleanup(t, a, task.CleanupChoice{Closed: true, Types: []string{"log"}})
			if len(p.Files) != len(ids) {
				t.Fatalf("planned %q", names(p.Files))
			}

			change := func() {
				withApp(t, dir, func(b *app.App) {
					finish(t, b, task.StatusPending, ids[reopened])
					second := files[again]
					second.Number, second.Added = 2, second.Added.Add(time.Hour)
					setRawLabels(t, dir, ids[again], []string{second.Label()}, nil)
					if err := b.Reload(); err != nil {
						t.Fatal(err)
					}
					title := "another title"
					if _, err := b.Edit(ids[renamed], &title, nil); err != nil {
						t.Fatal(err)
					}
					if _, err := b.RemoveFiles(ids[gone], []int{1}); err != nil {
						t.Fatal(err)
					}
					later := files[moved]
					later.Added = later.Added.Add(time.Hour)
					setRawLabels(t, dir, ids[moved], []string{later.Label()}, []string{files[moved].Label()})
					if err := b.Reload(); err != nil {
						t.Fatal(err)
					}
					attach(t, b, fresh, prepared(t, []byte("elsewhere"), "e.log"))
				})
			}
			if during {
				once := true
				a.SetCleanupWriteForTest(func() {
					if once {
						once = false
						change()
					}
				})
			} else {
				change()
			}
			left := cleanUp(t, a, p)
			want := []string{"again.log", "elsewhere.log", "gone.log", "moved.log", "reopened.log"}
			if got := names(left); !slices.Equal(got, want) {
				t.Errorf("during %v: left %q, want %q", during, got, want)
			}
			for i, f := range files {
				if held := fileHeld(t, dir, f.Hash); held != (i != renamed) {
					t.Errorf("during %v: %s held = %v", during, f.Name, held)
				}
				if marks := marksOn(t, dir, ids[i]); (len(marks) > 0) != (i == renamed) {
					t.Errorf("during %v: marks on %s: %v", during, f.Name, marks)
				}
			}
		})
	}
}

// A ticket reopened and closed again during the question is closed as before,
// but the age is no longer what was asked for.
func TestCleanupAfterAnotherClosing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		now := time.Now()
		a.SetFileNowForTest(now.Add(-100 * day))
		id := mustCreate(t, a, "One", "")
		attach(t, a, id, prepared(t, []byte("data"), "a.log"))
		finish(t, a, task.StatusDone, id)
		a.SetFileNowForTest(now)
		at := now.Add(-50 * day)
		a.SetClosedAtForTest(func(string) (time.Time, bool, error) { return at, true, nil })
		p := planCleanup(t, a, task.CleanupChoice{Closed: true, OlderThan: 30 * day})
		wantPlanned(t, p, "a.log")
		at = now.Add(-time.Hour)
		if left := cleanUp(t, a, p); len(left) != 1 || len(marksOn(t, dir, id)) != 0 {
			t.Errorf("left %q, marks %v; want it left", names(left), marksOn(t, dir, id))
		}
	})
}

func TestCleanupUnreadable(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id, other := mustCreate(t, a, "One", ""), mustCreate(t, a, "Two", "")
		f := attach(t, a, id, prepared(t, []byte("data"), "a.log"))[0]
		finish(t, a, task.StatusDone, id)
		p := planCleanup(t, a, byHashes(f.Hash))
		testrepo.MakeNewer(t, dir, other)
		before := boardAt(t, a)
		refused := func(what string, err error) {
			t.Helper()
			if !errors.Is(err, task.ErrUnreadable) || !strings.Contains(err.Error(), other[:7]) {
				t.Errorf("%s: %v, want an error that names %s", what, err, other[:7])
			}
		}
		_, err := a.Cleanup(p)
		refused("Cleanup", err)
		_, err = a.PlanCleanup(byHashes(f.Hash), &gitbug.RemoteFiles{})
		refused("by hash", err)
		_, err = a.PlanCleanup(task.CleanupChoice{Closed: true}, &gitbug.RemoteFiles{})
		refused("closed", err)
		if boardAt(t, a) != before || !fileHeld(t, dir, f.Hash) {
			t.Error("something was written")
		}
	})
}

func TestCleanupFinishesACrash(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "One", "")
		on := attach(t, a, id, prepared(t, []byte("crashed"), "c.log"), prepared(t, []byte("next"), "n.log"), prepared(t, []byte("kept"), "k.log"))
		markCleaned(t, dir, id, on[0])
		if _, err := a.PlanCleanup(byHashes(on[0].Hash), &gitbug.RemoteFiles{}); err == nil ||
			!strings.Contains(err.Error(), "already cleaned up, but is still here: the next cleanup or sync frees it") {
			t.Errorf("the crashed one again: %v", err)
		}
		p := planCleanup(t, a, byHashes(on[1].Hash))
		if p.Leftover != 1 {
			t.Errorf("leftover = %d, want 1", p.Leftover)
		}
		cleanUp(t, a, p)
		for i, want := range []bool{false, false, true} {
			if fileHeld(t, dir, on[i].Hash) != want {
				t.Errorf("%s held = %v, want %v", on[i].Name, !want, want)
			}
		}
	})
}

// Others write to the board after the marks: a file that a ticket names again
// stays and is reported, and any other write changes nothing.
func TestCleanupWhenTheBoardMovesAfterTheMarks(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		times      int // how many of the reads find the board moved
		attach     bool
		left, held bool
		fails      bool
	}{
		{name: "named again", times: 1, attach: true, left: true, held: true},
		{name: "another write", times: 1},
		{name: "a busy board", times: 1 << 30, held: true, fails: true},
		{name: "a busy board that names it again", times: 1 << 30, attach: true, left: true, held: true, fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dir := testrepo.New(t)
			withApp(t, dir, func(a *app.App) {
				id, other := mustCreate(t, a, "One", ""), mustCreate(t, a, "Two", "")
				on := attach(t, a, id, prepared(t, []byte("data"), "a.log"), prepared(t, []byte("more"), "b.log"))
				p := planCleanup(t, a, byHashes(on[0].Hash, on[1].Hash))
				reads := 0
				a.SetReloadForTest(func(next func() error) error {
					err := next()
					if reads++; reads <= tc.times {
						withApp(t, dir, func(b *app.App) {
							if tc.attach && reads == 1 {
								attach(t, b, other, prepared(t, []byte("data"), "a.log"))
							} else {
								mustCreate(t, b, "Unrelated", "")
							}
						})
					}
					return err
				})
				left, err := a.Cleanup(p)
				var kept *app.NotDroppedError
				if errors.As(err, &kept) != tc.fails || !tc.fails && err != nil {
					t.Errorf("error = %v", err)
				}
				if tc.fails && err != nil && !strings.Contains(err.Error(), "the next cleanup or sync frees them") {
					t.Errorf("error = %v", err)
				}
				if tc.left != (len(left) == 1 && left[0].Hash == on[0].Hash) || !tc.left && len(left) != 0 {
					t.Errorf("left %q", names(left))
				}
				if n := len(marksOn(t, dir, id)); n != 2 {
					t.Errorf("%d marks, want 2", n)
				}
				if fileHeld(t, dir, on[0].Hash) != tc.held || fileHeld(t, dir, on[1].Hash) != tc.fails {
					t.Errorf("held = %v, %v", fileHeld(t, dir, on[0].Hash), fileHeld(t, dir, on[1].Hash))
				}
			})
		})
	}
}

// A file whose data git lost keeps no other from going, and goes itself.
func TestCleanupPastALostFile(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "One", "")
		on := attach(t, a, id, prepared(t, []byte("lost"), "l.log"), prepared(t, []byte("good"), "g.log"))
		object := filepath.Join(dir, ".git", "objects", on[0].Hash[:2], on[0].Hash[2:])
		_ = os.Chmod(object, 0o644) // Windows does not remove a read-only file
		if err := os.Remove(object); err != nil {
			t.Fatal(err)
		}
		refs := func() string {
			return gitOutIn(t, dir, "for-each-ref", "--format=%(refname)", "refs/tasker/files")
		}
		cleanUp(t, a, planCleanup(t, a, byHashes(on[1].Hash)))
		if got := refs(); strings.Contains(got, on[1].Hash) || !strings.Contains(got, on[0].Hash) {
			t.Errorf("refs = %q, want the lost file's alone", got)
		}
		// Marked by a cleanup that got no further, it is a leftover as any other.
		markCleaned(t, dir, id, on[0])
		if err := a.Reload(); err != nil {
			t.Fatal(err)
		}
		if _, err := a.PlanCleanup(byHashes(on[0].Hash), nil); err == nil || !strings.Contains(err.Error(), "still here") {
			t.Errorf("by hash: %v, want that it is still here", err)
		}
		p := planCleanup(t, a, task.CleanupChoice{Closed: true})
		if len(p.Files) != 0 || p.Leftover != 1 {
			t.Errorf("%d files and %d leftovers, want the lost file alone to be left", len(p.Files), p.Leftover)
		}
		cleanUp(t, a, p)
		if got := strings.TrimSpace(refs()); got != "" {
			t.Errorf("refs = %q, want none", got)
		}
	})
}

// The error says what the next cleanup can do.
func TestNotDroppedError(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id, other := mustCreate(t, a, "One", ""), mustCreate(t, a, "Two", "")
		on := attach(t, a, id, prepared(t, []byte("one"), "1.log"), prepared(t, []byte("two"), "2.log"))
		markCleaned(t, dir, id, on[0])
		wantText := func(err error, want string) {
			t.Helper()
			var kept *app.NotDroppedError
			if !errors.As(err, &kept) || !strings.HasSuffix(err.Error(), want) {
				t.Errorf("error = %v, want one that ends with %q", err, want)
			}
		}
		// Only the leftover is to go.
		p := planCleanup(t, a, task.CleanupChoice{Closed: true})
		moves := 0
		move := func() { moves++; setRawLabels(t, dir, other, []string{"x" + strconv.Itoa(moves)}, nil) }
		a.SetCleanupWriteForTest(move)
		a.SetReloadForTest(func(next func() error) error {
			err := next()
			move()
			return err
		})
		_, err := a.Cleanup(p)
		a.SetCleanupWriteForTest(nil)
		wantText(err, "; files of an earlier cleanup are still here: the next cleanup or sync frees them")

		p = planCleanup(t, a, byHashes(on[1].Hash))
		made := false
		a.SetReloadForTest(func(next func() error) error {
			if !made {
				made = true
				testrepo.MakeNewer(t, dir, other)
			}
			return next()
		})
		_, err = a.Cleanup(p)
		wantText(err, "; the files are marked as cleaned up, but still here, and stay while a task cannot be read")
	})
}

func TestCleanupMarksTicketsTheBoardHides(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		hidden, x, y := mustCreate(t, a, "Hidden", ""), mustCreate(t, a, "X", ""), mustCreate(t, a, "Y", "")
		onHidden := attach(t, a, hidden, prepared(t, []byte("hidden"), "h.log"))[0]
		onCycle := attach(t, a, x, prepared(t, []byte("cycle"), "x.log"))[0]
		finish(t, a, task.StatusDone, hidden, x, y)
		setRawLabels(t, dir, hidden, []string{task.KindPrefix + task.KindCategory}, nil)
		setRawLabels(t, dir, x, []string{task.ParentPrefix + y}, nil)
		setRawLabels(t, dir, y, []string{task.ParentPrefix + x}, nil)

		p := planCleanup(t, a, task.CleanupChoice{Closed: true})
		wantPlanned(t, p, "h.log", "x.log")
		if left := cleanUp(t, a, p); len(left) != 0 {
			t.Errorf("left %q", names(left))
		}
		for id, f := range map[string]task.File{hidden: onHidden, x: onCycle} {
			if m := marksOn(t, dir, id); len(m) != 1 || !m[0].Covers(f) || fileHeld(t, dir, f.Hash) {
				t.Errorf("%s: marks %v, held %v", f.Name, m, fileHeld(t, dir, f.Hash))
			}
		}
	})
}

// Undoing a cleanup changes nothing and does not say it did: the data is gone.
func TestRevertOfACleanup(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "One", "")
		f := attach(t, a, id, prepared(t, []byte("data"), "a.log"))[0]
		p := planCleanup(t, a, byHashes(f.Hash))
		if _, err := a.Command(func() (render.Summary, error) {
			_, err := a.Cleanup(p)
			return render.Summary{Verb: "cleanup"}, err
		}); err != nil {
			t.Fatal(err)
		}
		before, step := boardAt(t, a), a.LastStep()
		if len(step.Commits) == 0 {
			t.Fatal("the cleanup is no step")
		}
		if _, err := a.Command(func() (render.Summary, error) {
			rev, err := a.Revert(step, 0)
			if len(rev.Written) != 0 || len(rev.Left) != 0 {
				t.Errorf("reverted = %+v, want nothing", rev)
			}
			return render.Summary{}, err
		}); err != nil {
			t.Fatal(err)
		}
		if boardAt(t, a) != before || len(marksOn(t, dir, id)) != 1 {
			t.Error("the mark did not stay")
		}
	})
}
