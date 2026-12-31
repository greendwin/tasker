package app_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

var unusedChoice = task.CleanupChoice{Unused: true}

func opener(dir string) func() (*app.App, error) {
	return func() (*app.App, error) { return app.Open(dir) }
}

func planAsking(dir string, c task.CleanupChoice) (task.CleanupPlan, error) {
	return app.PlanCleanupAsking(dir, opener(dir), c, gitbug.SyncOptions{Stderr: io.Discard})
}

func planUnused(t *testing.T, dir string, c task.CleanupChoice) task.CleanupPlan {
	t.Helper()
	p, err := planAsking(dir, c)
	if err != nil {
		t.Fatalf("PlanCleanupAsking(%+v): %v", c, err)
	}
	return p
}

func deleteUnused(dir string, p task.CleanupPlan) (app.UnusedGone, error) {
	return app.DeleteUnused(dir, opener(dir), p, gitbug.SyncOptions{Stderr: io.Discard})
}

func mustDeleteUnused(t *testing.T, dir string, p task.CleanupPlan) app.UnusedGone {
	t.Helper()
	gone, err := deleteUnused(dir, p)
	if err != nil {
		t.Fatalf("DeleteUnused: %v", err)
	}
	return gone
}

func removeFile(t *testing.T, dir, id string, number int) {
	t.Helper()
	withApp(t, dir, func(a *app.App) {
		if _, err := a.RemoveFiles(id, []int{number}); err != nil {
			t.Fatal(err)
		}
	})
}

func wantUnused(t *testing.T, p task.CleanupPlan, want ...string) {
	t.Helper()
	got := names(p.Unused)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("planned %q, want %q", got, want)
	}
}

// unusedPair is two clones of a remote. All hold a file that was on a task, and
// the board that no longer names it.
func unusedPair(t *testing.T) (remote, a, b, id, hash string) {
	t.Helper()
	remote, a, b = syncPair(t)
	id, hash = taskWithFile(t, a, prepared(t, []byte("data"), "a.log"))
	syncApp(t, a)
	syncApp(t, b)
	removeFile(t, a, id, 1)
	syncApp(t, a)
	return remote, a, b, id, hash
}

func TestUnusedEverywhere(t *testing.T) {
	t.Parallel()

	remote, a, b, _, hash := unusedPair(t)
	p := planUnused(t, a, unusedChoice)
	wantUnused(t, p, "a.log")
	if len(p.Unused) == 1 && (!p.Unused[0].Here || !p.Unused[0].Remote) || p.Remote != "origin" {
		t.Errorf("plan = %+v, want the file here and on origin", p)
	}
	gone := mustDeleteUnused(t, a, p)
	if len(gone.Here) != 1 || len(gone.Remote) != 1 || len(gone.Left) != 0 {
		t.Errorf("gone = %+v", gone)
	}
	wantHeld(t, "a", a, hash, false)
	wantHeld(t, "remote", remote, hash, false)
	// b still holds it, and sends it to nobody.
	syncApp(t, b)
	syncApp(t, a)
	wantHeld(t, "remote after b's sync", remote, hash, false)
	wantHeld(t, "a after b's sync", a, hash, false)
	wantHeld(t, "b", b, hash, true)
	p = planUnused(t, b, unusedChoice)
	if len(p.Unused) != 1 || p.Unused[0].Remote {
		t.Errorf("b's plan = %+v, want its own copy alone", p.Unused)
	}
	mustDeleteUnused(t, b, p)
	wantHeld(t, "b", b, hash, false)
}

func TestUnusedOnlyOnRemote(t *testing.T) {
	t.Parallel()

	remote, _, _, _, hash := unusedPair(t)
	c := testrepo.New(t)
	gitIn(t, c, "remote", "add", "origin", remote)
	syncApp(t, c)
	wantHeld(t, "c", c, hash, false)
	p := planUnused(t, c, unusedChoice)
	wantUnused(t, p, "a.log")
	if f := p.Unused[0]; f.Here || !f.Remote || f.Size != 4 || f.Type != "log" {
		t.Errorf("file = %+v", f)
	}
	gone := mustDeleteUnused(t, c, p)
	if len(gone.Remote) != 1 || len(gone.Here) != 0 {
		t.Errorf("gone = %+v", gone)
	}
	wantHeld(t, "remote", remote, hash, false)
}

func TestUnusedNeedsTheSameBoard(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		change func(t *testing.T, remote, a, b, id string)
		why    string
	}{
		{"not synced", func(t *testing.T, _, a, _, _ string) {
			withApp(t, a, func(x *app.App) { mustCreate(t, x, "New", "") })
		}, "not the same"},
		{"the remote ahead", func(t *testing.T, _, _, b, _ string) {
			syncApp(t, b)
			withApp(t, b, func(x *app.App) { mustCreate(t, x, "New", "") })
			syncApp(t, b)
		}, "not the same"},
		{"out of reach", func(t *testing.T, remote, _, _, _ string) {
			if err := os.Rename(remote, remote+"-away"); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Rename(remote+"-away", remote) })
		}, "origin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			remote, a, b, id, hash := unusedPair(t)
			p := planUnused(t, a, unusedChoice)
			tc.change(t, remote, a, b, id)
			for _, c := range []task.CleanupChoice{unusedChoice, byHashes(hash)} {
				_, err := planAsking(a, c)
				if err == nil || !strings.Contains(err.Error(), "run tasker sync first") || !strings.Contains(err.Error(), tc.why) {
					t.Errorf("%+v: %v", c, err)
				}
			}
			// The same between the question and the deletion.
			gone, err := deleteUnused(a, p)
			if err == nil || !strings.Contains(err.Error(), "nothing was deleted here") || len(gone.Here)+len(gone.Remote) != 0 {
				t.Errorf("deleting: %+v, %v", gone, err)
			}
			wantHeld(t, "a", a, hash, true)
			if tc.name != "out of reach" {
				wantHeld(t, "remote", remote, hash, true)
			}
		})
	}
}

func TestUnusedRemoteMovesOn(t *testing.T) {
	t.Parallel()

	remote, a, b, _, hash := unusedPair(t)
	p := planUnused(t, a, unusedChoice)
	syncApp(t, b)
	withApp(t, b, func(x *app.App) {
		attach(t, x, mustCreate(t, x, "New", ""), prepared(t, []byte("data"), "again.log"))
	})
	syncApp(t, b)
	_, err := deleteUnused(a, p)
	if err == nil || !strings.Contains(err.Error(), "origin changed meanwhile: run tasker sync first; nothing was deleted here") {
		t.Errorf("error = %v", err)
	}
	wantHeld(t, "a", a, hash, true)
	wantHeld(t, "remote", remote, hash, true)

	// A file that is here alone needs the same board as well.
	p.Unused = []task.CleanupFile{{Hash: hash, Here: true}}
	if _, err := deleteUnused(a, p); err == nil {
		t.Error("the file that is here alone was deleted")
	}
	wantHeld(t, "a", a, hash, true)
}

func TestUnusedNeverNamed(t *testing.T) {
	t.Parallel()

	remote, a, _, _, _ := unusedPair(t)
	there, both, here := writeBlob(t, remote, "never there"), writeBlob(t, a, "never, twice"), writeBlob(t, a, "never here")
	gitIn(t, remote, "update-ref", fileRef(there), there)
	gitIn(t, a, "update-ref", fileRef(both), both)
	gitIn(t, a, "push", "origin", fileRef(both))
	gitIn(t, a, "update-ref", fileRef(here), here)

	p := planUnused(t, a, unusedChoice)
	want := []string{there, both}
	slices.Sort(want)
	if !slices.Equal(p.Kept, want) {
		t.Errorf("kept = %q, want %q", p.Kept, want)
	}
	unknown := 0
	for _, f := range p.Unused {
		if f.Name == "" {
			unknown++
			if f.Remote || !f.Here || f.Size <= 0 {
				t.Errorf("file of no known name = %+v", f)
			}
		}
	}
	if unknown != 2 || len(p.Unused) != 3 {
		t.Errorf("unused = %+v, want two of no known name and one with", p.Unused)
	}
	if _, err := planAsking(a, byHashes(there[:10])); err == nil || !strings.Contains(err.Error(), "stays on origin") {
		t.Errorf("by hash: %v", err)
	}
	mustDeleteUnused(t, a, p)
	wantHeld(t, "a", a, both, false)
	wantHeld(t, "a", a, here, false)
	wantHeld(t, "remote", remote, both, true)
	wantHeld(t, "remote", remote, there, true)
}

func TestUnusedWithoutSync(t *testing.T) {
	t.Parallel()

	for _, with := range []bool{false, true} {
		dir := testrepo.New(t)
		if with {
			remote := t.TempDir()
			gitIn(t, remote, "init", "--bare")
			gitIn(t, dir, "remote", "add", "origin", remote)
		}
		id, hash := taskWithFile(t, dir, prepared(t, []byte("data"), "a.log"))
		removeFile(t, dir, id, 1)
		p := planUnused(t, dir, unusedChoice)
		wantUnused(t, p, "a.log")
		if p.Remote != "" {
			t.Errorf("remote = %q, want none", p.Remote)
		}
		mustDeleteUnused(t, dir, p)
		wantHeld(t, "here", dir, hash, false)
	}
}

func TestUnusedByHash(t *testing.T) {
	t.Parallel()

	remote, a, _, _, hash := unusedPair(t)
	c := testrepo.New(t)
	gitIn(t, c, "remote", "add", "origin", remote)
	syncApp(t, c)
	id, used := taskWithFile(t, c, prepared(t, []byte("in use"), "used.log"))
	syncApp(t, c)

	if _, err := planAsking(c, byHashes("0000000")); err == nil || !strings.Contains(err.Error(), "no file here or on origin") {
		t.Errorf("a hash of nothing: %v", err)
	}
	// Only on the remote, mixed with one in use, and given twice.
	p := planUnused(t, c, byHashes(hash[:8], used[:8], hash))
	wantUnused(t, p, "a.log")
	wantPlanned(t, p, "used.log")
	mustDeleteUnused(t, c, p)
	withApp(t, c, func(x *app.App) { cleanUp(t, x, p) })
	wantHeld(t, "remote", remote, hash, false)
	wantHeld(t, "c", c, used, false)
	if len(marksOn(t, c, id)) != 1 {
		t.Error("the file in use has no mark")
	}
	syncApp(t, a)
	p = planUnused(t, a, byHashes(hash))
	mustDeleteUnused(t, a, p)
	wantHeld(t, "a", a, hash, false)
}

// A short hash that fits a file here and one on the remote names neither.
func TestUnusedAmbiguousHash(t *testing.T) {
	t.Parallel()

	one, two := samePrefix(t)
	dir := testrepo.New(t)
	id, hash := taskWithFile(t, dir, prepared(t, []byte(one), "a.log"))
	removeFile(t, dir, id, 1)
	rf := gitbug.RemoteFiles{Remote: "origin", Hashes: map[string]bool{blobHash(two): true}}
	withApp(t, dir, func(a *app.App) {
		rf.Board = boardAt(t, a)
		if _, err := a.PlanCleanup(byHashes(hash[:4]), &rf); err == nil || !strings.Contains(err.Error(), "more than one") {
			t.Errorf("error = %v", err)
		}
	})
}

// The remote is asked only when a choice needs it.
func TestUnusedAsksOnlyWhenNeeded(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitIn(t, dir, "remote", "add", "origin", filepath.Join(t.TempDir(), "nowhere"))
	_, used := taskWithFile(t, dir, prepared(t, []byte("in use"), "used.log"))
	wantPlanned(t, planUnused(t, dir, byHashes(used)), "used.log")
	planUnused(t, dir, task.CleanupChoice{Closed: true})
	for _, c := range []task.CleanupChoice{unusedChoice, byHashes("0000000")} {
		if _, err := planAsking(dir, c); err == nil || !strings.Contains(err.Error(), "run tasker sync first") {
			t.Errorf("%+v: %v", c, err)
		}
	}
	// What is wrong here is said without asking.
	if _, err := planAsking(dir, byHashes("0000000", "xyz")); err == nil || !strings.Contains(err.Error(), "is not a hash") {
		t.Errorf("a bad hash: %v", err)
	}
}

func TestUnusedType(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "One", "")
		attach(t, a, id, prepared(t, []byte("1"), "a.log"), prepared(t, []byte("2"), "b.md"), prepared(t, []byte("3"), "Makefile"))
		if _, err := a.RemoveFiles(id, []int{1, 2, 3}); err != nil {
			t.Fatal(err)
		}
	})
	blob := writeBlob(t, dir, "never")
	gitIn(t, dir, "update-ref", fileRef(blob), blob)
	for _, tc := range []struct {
		types []string
		want  []string
		stay  int
	}{
		{[]string{"log"}, []string{"a.log"}, 1},
		{[]string{"none"}, []string{"Makefile"}, 1},
		{nil, []string{"", "a.log", "b.md", "Makefile"}, 0},
	} {
		p := planUnused(t, dir, task.CleanupChoice{Unused: true, Types: tc.types})
		wantUnused(t, p, tc.want...)
		if p.Skipped.Nameless != tc.stay {
			t.Errorf("%q: %d of unknown type stay, want %d", tc.types, p.Skipped.Nameless, tc.stay)
		}
	}
}

// What a record that this tasker cannot read might name stays, and a task that
// it cannot read refuses everything. So do files of hidden tasks, and those
// that the board says are cleaned up.
func TestUnusedLeavesWhatMayBeNamed(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id, broken := taskWithFile(t, dir, prepared(t, []byte("broken"), "b.log"))
	removeFile(t, dir, id, 1)
	setRawLabels(t, dir, id, []string{task.FilePrefix + "x:" + broken + ":oops"}, nil)
	var cleaned, plain string
	var other string
	withApp(t, dir, func(a *app.App) {
		other = mustCreate(t, a, "Two", "")
		fs := attach(t, a, other, prepared(t, []byte("cleaned"), "c.log"), prepared(t, []byte("plain"), "p.log"))
		cleaned, plain = fs[0].Hash, fs[1].Hash
		markCleaned(t, dir, other, fs[0])
	})
	removeFile(t, dir, other, 2)
	p := planUnused(t, dir, unusedChoice)
	wantUnused(t, p, "p.log")
	if p.Leftover != 1 {
		t.Errorf("leftover = %d, want 1", p.Leftover)
	}
	testrepo.MakeNewer(t, dir, other)
	if _, err := planAsking(dir, unusedChoice); !errors.Is(err, task.ErrUnreadable) {
		t.Errorf("planning: %v", err)
	}
	if _, err := deleteUnused(dir, p); !errors.Is(err, task.ErrUnreadable) || !strings.Contains(err.Error(), "nothing was deleted here") {
		t.Errorf("deleting: %v", err)
	}
	for _, h := range []string{broken, cleaned, plain} {
		wantHeld(t, "here", dir, h, true)
	}
}

// A file that a task names again before the deletion stays.
func TestUnusedNamedMeanwhile(t *testing.T) {
	t.Parallel()

	again := func(t *testing.T, dir string) {
		withApp(t, dir, func(a *app.App) {
			attach(t, a, mustCreate(t, a, "New", ""), prepared(t, []byte("data"), "again.log"))
		})
	}
	t.Run("before the remote's", func(t *testing.T) {
		t.Parallel()

		remote, a, _, _, hash := unusedPair(t)
		p := planUnused(t, a, unusedChoice)
		again(t, a)
		if _, err := deleteUnused(a, p); err == nil || !strings.Contains(err.Error(), "the board here changed meanwhile") {
			t.Errorf("error = %v", err)
		}
		wantHeld(t, "a", a, hash, true)
		wantHeld(t, "remote", remote, hash, true)
	})
	t.Run("after the remote's", func(t *testing.T) {
		t.Parallel()

		remote, a, _, _, hash := unusedPair(t)
		p := planUnused(t, a, unusedChoice)
		gone, err := app.DeleteUnused(a, func() (*app.App, error) {
			again(t, a)
			return app.Open(a)
		}, p, gitbug.SyncOptions{Stderr: io.Discard})
		if err != nil || len(gone.Left) != 1 || len(gone.Here) != 0 || len(gone.Remote) != 1 {
			t.Errorf("gone = %+v, %v", gone, err)
		}
		wantHeld(t, "a", a, hash, true)
		wantHeld(t, "remote", remote, hash, false)
		// The next sync sends it again.
		syncMoves(t, a, 1, 0)
		wantHeld(t, "remote after a sync", remote, hash, true)
	})
	t.Run("between the check and the refs", func(t *testing.T) {
		t.Parallel()

		dir := testrepo.New(t)
		id, hash := taskWithFile(t, dir, prepared(t, []byte("data"), "a.log"))
		removeFile(t, dir, id, 1)
		p := planUnused(t, dir, unusedChoice)
		gone, err := app.DeleteUnused(dir, func() (*app.App, error) {
			a, err := app.Open(dir)
			if err == nil {
				done := false
				a.SetCleanupWriteForTest(func() {
					if !done {
						done = true
						again(t, dir)
					}
				})
			}
			return a, err
		}, p, gitbug.SyncOptions{})
		if err != nil || len(gone.Left) != 1 {
			t.Errorf("gone = %+v, %v", gone, err)
		}
		wantHeld(t, "here", dir, hash, true)
	})
}

// When the files went from the remote alone, the error says so, and the next
// run does the rest.
func TestUnusedGoneFromTheRemoteAlone(t *testing.T) {
	t.Parallel()

	remote, a, _, _, hash := unusedPair(t)
	p := planUnused(t, a, unusedChoice)
	gone, err := app.DeleteUnused(a, func() (*app.App, error) { return nil, errors.New("tasker: no board today") }, p, gitbug.SyncOptions{Stderr: io.Discard})
	if err == nil || err.Error() != "tasker: no board today; 1 file was deleted on origin, but nothing here: run tasker cleanup --unused again to finish (it needs the same board here as on origin: run tasker sync first if it says they differ)" || len(gone.Remote) != 1 {
		t.Errorf("gone = %+v, %v", gone, err)
	}
	wantHeld(t, "a", a, hash, true)
	wantHeld(t, "remote", remote, hash, false)
	mustDeleteUnused(t, a, planUnused(t, a, unusedChoice))
	wantHeld(t, "a", a, hash, false)
}

func TestUnusedInterrupted(t *testing.T) {
	t.Parallel()

	remote, a, _, _, hash := unusedPair(t)
	p := planUnused(t, a, unusedChoice)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	o := gitbug.SyncOptions{Stderr: io.Discard, Context: ctx}
	if _, err := app.PlanCleanupAsking(a, opener(a), unusedChoice, o); !errors.Is(err, gitbug.ErrSyncInterrupted) {
		t.Errorf("planning: %v", err)
	}
	if _, err := app.DeleteUnused(a, opener(a), p, o); !errors.Is(err, gitbug.ErrSyncInterrupted) {
		t.Errorf("deleting: %v", err)
	}
	wantHeld(t, "a", a, hash, true)
	wantHeld(t, "remote", remote, hash, true)
}

// One search of the history serves all files. Serial: it sets the environment.
func TestUnusedSearchesOnce(t *testing.T) {
	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		id := mustCreate(t, a, "One", "")
		var numbers []int
		for i := range 50 {
			attach(t, a, id, prepared(t, []byte{'x', byte(i + 1)}, "a.log"))
			numbers = append(numbers, i+1)
		}
		if _, err := a.RemoveFiles(id, numbers); err != nil {
			t.Fatal(err)
		}
	})
	var p task.CleanupPlan
	trace := gitTrace(t, func() { p = planUnused(t, dir, unusedChoice) })
	if len(p.Unused) != 50 {
		t.Errorf("%d files, want 50", len(p.Unused))
	}
	if n := strings.Count(trace, "built-in: git log"); n != 1 {
		t.Errorf("%d searches, want one:\n%s", n, trace)
	}
}

// b names the file again, and its board lands on the remote while a deletes
// the file there. Whatever a held stays, and its next sync sends it; b is not
// heard of again.
func TestUnusedBoardMovesDuringThePush(t *testing.T) {
	t.Parallel()

	for _, here := range []bool{true, false} {
		t.Run(map[bool]string{true: "also here", false: "only there"}[here], func(t *testing.T) {
			t.Parallel()

			remote, a, b, _, hash := unusedPair(t)
			if !here {
				a = testrepo.New(t)
				gitIn(t, a, "remote", "add", "origin", remote)
				syncApp(t, a)
			}
			p := planUnused(t, a, unusedChoice)
			syncApp(t, b)
			withApp(t, b, func(x *app.App) {
				attach(t, x, mustCreate(t, x, "New", ""), prepared(t, []byte("data"), "again.log"))
			})
			gitIn(t, b, "push", "origin", "refs/tasker/data:refs/heads/next")
			next := strings.TrimSpace(gitOutIn(t, b, "rev-parse", "refs/tasker/data"))
			writeHook(t, remote, "pre-receive", "[ -e once ] || git update-ref refs/tasker/data "+next+" || exit 1\n: >once\n")

			gone, err := deleteUnused(a, p)
			want := "tasker: the board on origin changed meanwhile: run tasker sync first; 1 file was deleted on origin, but nothing here: run tasker cleanup --unused again to finish (it needs the same board here as on origin: run tasker sync first if it says they differ)"
			if err == nil || err.Error() != want || len(gone.Remote) != 1 || len(gone.Here) != 0 {
				t.Errorf("gone = %+v, %v", gone, err)
			}
			wantHeld(t, "a", a, hash, here)
			wantHeld(t, "remote", remote, hash, false)
			syncApp(t, a)
			wantHeld(t, "remote after a's sync", remote, hash, here)
		})
	}
}
