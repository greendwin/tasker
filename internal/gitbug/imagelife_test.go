package gitbug

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/git-bug/git-bug/entity"

	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

const day = 24 * time.Hour

// imageLabel is a ticket's record of the image hash.
func imageLabel(hash string) string {
	return task.Image{Number: 1, Hash: hash, Width: 2, Height: 3, Bytes: 4, Added: time.Unix(5, 0), Name: "a.png"}.Label()
}

// wantLife checks what the board in dir, freshly opened, says of hash at now.
func wantLife(t *testing.T, dir, hash string, now time.Time, want task.ImageLife) {
	t.Helper()
	r, err := Open(dir)
	ok(t, err)
	defer func() { _ = r.Close() }()
	lives, err := r.ImageLives([]string{hash}, now)
	ok(t, err)
	got, listed := lives[hash]
	if !listed || got != want {
		names := map[task.ImageLife]string{task.ImageUnknown: "unknown", task.ImageLive: "live", task.ImageSpare: "spare", task.ImageDead: "dead"}
		t.Errorf("%+.1f days from now: %s (listed %v), want %s", time.Until(now).Hours()/24, names[got], listed, names[want])
	}
}

// closeAt closes a task as if at the time at. The commit is of now.
func closeAt(t *testing.T, r *Repo, id string, at time.Time) {
	t.Helper()
	setClosedAt(t, r, id, true, at)
}

// setClosedAt closes or reopens a task as if at the time at.
func setClosedAt(t *testing.T, r *Repo, id string, closed bool, at time.Time) {
	t.Helper()
	ctx := context.Background()
	author, err := r.author()
	ok(t, err)
	cached, err := r.cache.Bugs().Resolve(ctx, entity.Id(id))
	ok(t, err)
	if closed {
		_, err = cached.CloseRaw(author, at.Unix(), nil)
	} else {
		_, err = cached.OpenRaw(author, at.Unix(), nil)
	}
	ok(t, err)
	ok(t, cached.Commit(ctx))
}

// commitAt commits the tree of rev as of the time at, on parents.
func commitAt(t *testing.T, dir, rev string, at time.Time, parents ...string) string {
	t.Helper()
	args := []string{"commit-tree", "-m", "tasker: test"}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	cmd := exec.Command("git", append(args, rev+"^{tree}")...)
	cmd.Dir = dir
	when := at.Format(time.RFC3339)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+when, "GIT_COMMITTER_DATE="+when)
	out, err := cmd.Output()
	ok(t, err)
	return strings.TrimSpace(string(out))
}

func TestImageLives(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		do   func(t *testing.T, r *Repo, id, label string)
		mid  task.ImageLife // at +13 days
		late task.ImageLife // at +15 days
	}{
		{"open", func(t *testing.T, r *Repo, id, label string) {
			ok(t, r.SetLabels(id, []string{label}, nil))
		}, task.ImageLive, task.ImageLive},
		{"in review", func(t *testing.T, r *Repo, id, label string) {
			ok(t, r.SetLabels(id, []string{label, "t:status:in-review"}, nil))
		}, task.ImageLive, task.ImageLive},
		{"closed", func(t *testing.T, r *Repo, id, label string) {
			ok(t, r.SetLabels(id, []string{label}, nil))
			ok(t, r.SetClosed(id, true))
		}, task.ImageLive, task.ImageDead},
		{"cancelled", func(t *testing.T, r *Repo, id, label string) {
			ok(t, r.SetLabels(id, []string{label, "t:status:cancelled"}, nil))
			ok(t, r.SetClosed(id, true))
		}, task.ImageLive, task.ImageDead},
		{"reopened", func(t *testing.T, r *Repo, id, label string) {
			ok(t, r.SetLabels(id, []string{label}, nil))
			ok(t, r.SetClosed(id, true))
			ok(t, r.SetClosed(id, false))
		}, task.ImageLive, task.ImageLive},
		{"label removed", func(t *testing.T, r *Repo, id, label string) {
			ok(t, r.SetLabels(id, []string{label}, nil))
			ok(t, r.SetLabels(id, nil, []string{label}))
		}, task.ImageSpare, task.ImageDead},
		{"attached to a closed task", func(t *testing.T, r *Repo, id, label string) {
			closeAt(t, r, id, time.Now().Add(-10*day))
			ok(t, r.SetLabels(id, []string{label}, nil))
		}, task.ImageLive, task.ImageDead},
		{"task deleted", func(t *testing.T, r *Repo, id, label string) {
			ok(t, r.SetLabels(id, []string{label}, nil))
			ok(t, r.Remove(id))
		}, task.ImageSpare, task.ImageDead},
		{"broken record on an open task", func(t *testing.T, r *Repo, id, label string) {
			ok(t, r.SetLabels(id, []string{label + "%zz"}, nil))
		}, task.ImageLive, task.ImageLive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := testrepo.New(t)
			r := openJournal(t, dir)
			hash := storeImage(t, r, "picture")
			tc.do(t, r, create(t, r, "A"), imageLabel(hash))
			wantLife(t, dir, hash, time.Now().Add(13*day), tc.mid)
			wantLife(t, dir, hash, time.Now().Add(15*day), tc.late)
		})
	}
}

// The 14 days run from the closing, not from the last write of the label.
func TestImageLivesFromTheLastClosing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	hash := storeImage(t, r, "picture")
	id := create(t, r, "A", imageLabel(hash))
	closeAt(t, r, id, time.Now().Add(-40*day))
	ok(t, r.SetClosed(id, false))
	closeAt(t, r, id, time.Now().Add(10*day))
	wantLife(t, dir, hash, time.Now().Add(23*day), task.ImageLive)
	wantLife(t, dir, hash, time.Now().Add(25*day), task.ImageDead)
}

// Two clones closed the task before either saw the other's closing. Merged, the
// later closing finds the task closed already, and still counts.
func TestImageLivesFromTheLaterOfTwoClosings(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	ra := openJournal(t, a)
	hash := storeImage(t, ra, "picture")
	id := create(t, ra, "A", imageLabel(hash))
	syncOK(t, a)
	syncOK(t, b)

	now := time.Now()
	closeAt(t, ra, id, now.Add(1*day))
	rb := openJournal(t, b)
	ok(t, rb.SetTitle(id, "later")) // orders b's closing after a's
	closeAt(t, rb, id, now.Add(20*day))
	wantLife(t, b, hash, now.Add(33*day), task.ImageLive)
	syncOK(t, a)
	syncOK(t, b)
	syncOK(t, a)
	for _, dir := range []string{a, b} {
		wantLife(t, dir, hash, now.Add(33*day), task.ImageLive)
		wantLife(t, dir, hash, now.Add(35*day), task.ImageDead)
	}
}

// A reopening shows the task in use too, when a closing ordered after it has
// an earlier time.
func TestImageLivesFromAReopening(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	hash := storeImage(t, r, "picture")
	id := create(t, r, "A", imageLabel(hash))
	now := time.Now()
	closeAt(t, r, id, now.Add(1*day))
	setClosedAt(t, r, id, false, now.Add(20*day))
	closeAt(t, r, id, now.Add(2*day))
	wantLife(t, dir, hash, now.Add(33*day), task.ImageLive)
	wantLife(t, dir, hash, now.Add(35*day), task.ImageDead)
}

// A write that lands while the board is being read may use the image again.
// Serial: it sets duringImageLives.
func TestImageLivesWhenTheBoardMovesMeanwhile(t *testing.T) {
	dir := testrepo.New(t)
	r := openJournal(t, dir)
	hash := storeImage(t, r, "picture")
	id := create(t, r, "A", imageLabel(hash))
	ok(t, r.SetClosed(id, true))
	later := time.Now().Add(15 * day)
	wantLife(t, dir, hash, later, task.ImageDead)

	duringImageLives = func() { ok(t, r.SetClosed(id, false)) }
	t.Cleanup(func() { duringImageLives = nil })
	wantLife(t, dir, hash, later, task.ImageUnknown)
}

func TestImageOnTwoTasksLives(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	hash := storeImage(t, r, "picture")
	a, b := create(t, r, "A", imageLabel(hash)), create(t, r, "B", imageLabel(hash))
	ok(t, r.SetClosed(a, true))
	wantLife(t, dir, hash, time.Now().Add(15*day), task.ImageLive)
	ok(t, r.Remove(a))
	wantLife(t, dir, hash, time.Now().Add(15*day), task.ImageLive)
	ok(t, r.SetClosed(b, true))
	wantLife(t, dir, hash, time.Now().Add(15*day), task.ImageDead)
}

func TestImageNoBoardNamed(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	hash := storeImage(t, r, "picture")
	wantLife(t, dir, hash, time.Now().Add(99*day), task.ImageUnknown) // no board at all
	create(t, r, "A")
	wantLife(t, dir, hash, time.Now().Add(99*day), task.ImageUnknown)
	wantLife(t, dir, "--all", time.Now().Add(99*day), task.ImageUnknown)
}

func TestImageLivesWithAnUnreadableTask(t *testing.T) {
	t.Parallel()

	for name, spoil := range map[string]func(t *testing.T, dir, id string){
		"newer":   func(t *testing.T, dir, id string) { testrepo.MakeNewer(t, dir, id) },
		"damaged": testrepo.Damage,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := testrepo.New(t)
			r := openJournal(t, dir)
			hash, others := storeImage(t, r, "picture"), storeImage(t, r, "another")
			a, other := create(t, r, "A", imageLabel(hash)), create(t, r, "Other", imageLabel(others))
			ok(t, r.SetClosed(a, true))
			wantLife(t, dir, hash, time.Now().Add(15*day), task.ImageDead)
			spoil(t, dir, other)
			wantLife(t, dir, hash, time.Now().Add(13*day), task.ImageLive)
			wantLife(t, dir, hash, time.Now().Add(15*day), task.ImageUnknown)
			// Named by the unreadable task alone: neither sent nor deleted.
			wantLife(t, dir, others, time.Now(), task.ImageSpare)
			wantLife(t, dir, others, time.Now().Add(15*day), task.ImageUnknown)
		})
	}
}

// A clock that was behind on one machine, or a branch that git log lists
// first, must not hide a later use.
func TestImageLivesByTheLatestCommit(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	hash := storeImage(t, r, "picture")
	id := create(t, r, "A")
	base := refOf(t, dir, boardRefName)
	ok(t, r.SetLabels(id, []string{imageLabel(hash)}, nil))
	attached := refOf(t, dir, boardRefName)
	ok(t, r.SetLabels(id, nil, []string{imageLabel(hash)}))
	removed := refOf(t, dir, boardRefName)

	now := time.Now()
	c := commitAt(t, dir, base, now.Add(-50*day))
	c = commitAt(t, dir, attached, now.Add(-1*day), c)
	c = commitAt(t, dir, removed, now.Add(-30*day), c)
	runGit(t, dir, "update-ref", boardRefName, c)
	wantLife(t, dir, hash, now, task.ImageSpare)
	wantLife(t, dir, hash, now.Add(14*day), task.ImageDead)
}

// A record that reached the board by a merge counts from the merge, whatever
// the user's git config makes of git log.
func TestImageLivesFromAMerge(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	hash := storeImage(t, r, "picture")
	id := create(t, r, "A")
	closeAt(t, r, id, time.Now().Add(-50*day))
	base := refOf(t, dir, boardRefName)
	ok(t, r.SetLabels(id, []string{imageLabel(hash)}, nil))
	attached := refOf(t, dir, boardRefName)

	now := time.Now()
	root := commitAt(t, dir, base, now.Add(-50*day))
	ours := commitAt(t, dir, base, now.Add(-29*day), root)
	theirs := commitAt(t, dir, attached, now.Add(-30*day), root)
	merged := commitAt(t, dir, attached, now.Add(-2*day), ours, theirs)
	runGit(t, dir, "update-ref", boardRefName, merged)
	check := func() {
		t.Helper()
		wantLife(t, dir, hash, now.Add(11*day), task.ImageLive)
		wantLife(t, dir, hash, now.Add(13*day), task.ImageDead)
	}
	check()
	for _, kv := range []string{"log.diffMerges=off", "log.showRoot=false", "log.showSignature=true", "log.follow=true",
		"color.ui=always", "diff.renames=copies", "log.date=relative"} {
		k, v, _ := strings.Cut(kv, "=")
		runGit(t, dir, "config", k, v)
	}
	check()
}

// A view takes the word of tasks closed long ago whose records are old too, and
// asks the board's history, as a deletion always does, in any doubt.
func TestImageLivesToShow(t *testing.T) {
	t.Parallel()

	record := func(added time.Time) func(hash string) string {
		return func(hash string) string {
			return task.Image{Number: 1, Hash: hash, Width: 2, Height: 3, Bytes: 4, Added: added}.Label()
		}
	}
	now := time.Now()
	for name, tc := range map[string]struct {
		label func(hash string) string
		want  task.ImageLife
	}{
		"old":        {record(now.Add(-20 * day)), task.ImageDead},
		"recent":     {record(now), task.ImageLive},
		"future":     {record(now.Add(20 * day)), task.ImageLive},
		"unreadable": {func(hash string) string { return task.ImagePrefix + "new:" + hash }, task.ImageLive},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := testrepo.New(t)
			r, err := Open(dir)
			ok(t, err)
			hash := storeImage(t, r, "picture")
			closeAt(t, r, create(t, r, "A", tc.label(hash)), now.Add(-15*day))
			ok(t, r.Close())
			wantLife(t, dir, hash, now, task.ImageLive) // the label is of today

			r, err = Open(dir)
			ok(t, err)
			defer func() { _ = r.Close() }()
			lives, err := r.ImageLivesToShow([]string{hash}, now)
			ok(t, err)
			if lives[hash] != tc.want {
				t.Errorf("to show: %v, want %v", lives[hash], tc.want)
			}
		})
	}
}
