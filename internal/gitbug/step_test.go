package gitbug

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// tipOf is the board's tip commit.
func tipOf(t *testing.T, r *Repo) string {
	t.Helper()
	tip, _, err := r.board.ref.tip(t.Context())
	ok(t, err)
	return string(tip)
}

func snapshotOfTask(t *testing.T, r *Repo, id string) task.Snapshot {
	t.Helper()
	snaps, _, err := r.Snapshots()
	ok(t, err)
	for _, s := range snaps {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("task %s is not on the board", id)
	return task.Snapshot{}
}

func readStep(t *testing.T, r *Repo, commits []string) Step {
	t.Helper()
	s, err := r.ReadStep(commits)
	ok(t, err)
	return s
}

func endScope(t *testing.T, r *Repo, message string, good bool) {
	t.Helper()
	warning, err := r.End(message, good)
	if warning != nil || err != nil {
		t.Fatalf("End: %v, %v", warning, err)
	}
}

func TestScopeCommits(t *testing.T) {
	t.Parallel()

	t.Run("squashed", func(t *testing.T) {
		t.Parallel()
		r := openJournal(t, testrepo.New(t))
		a := create(t, r, "A")
		ok(t, r.Begin())
		ok(t, r.SetTitle(a, "A2"))
		ok(t, r.SetTitle(a, "A3"))
		endScope(t, r, "tasker: edit\n", true)
		if got := r.ScopeCommits(); !slices.Equal(got, []string{tipOf(t, r)}) {
			t.Errorf("ScopeCommits = %v, want the board tip %s", got, tipOf(t, r))
		}
	})

	t.Run("failed", func(t *testing.T) {
		t.Parallel()
		r := openJournal(t, testrepo.New(t))
		a := create(t, r, "A")
		ok(t, r.Begin())
		ok(t, r.SetTitle(a, "A2"))
		first := tipOf(t, r)
		ok(t, r.SetTitle(a, "A3"))
		endScope(t, r, "", false)
		if got := r.ScopeCommits(); !slices.Equal(got, []string{first, tipOf(t, r)}) {
			t.Errorf("ScopeCommits = %v, want [%s %s]", got, first, tipOf(t, r))
		}
	})

	t.Run("interleaved", func(t *testing.T) {
		t.Parallel()
		dir := testrepo.New(t)
		r, other := openJournal(t, dir), openJournal(t, dir)
		a := create(t, r, "A")
		b := create(t, r, "B")
		ok(t, r.Begin())
		ok(t, r.SetTitle(a, "A2"))
		first := tipOf(t, r)
		ok(t, other.SetTitle(b, "B2"))
		theirs := tipOf(t, other)
		ok(t, r.SetTitle(a, "A3"))
		endScope(t, r, "tasker: edit\n", true)
		got := r.ScopeCommits()
		if len(got) != 2 || got[0] != first || got[1] == theirs || got[1] != tipOf(t, r) {
			t.Errorf("ScopeCommits = %v, want [%s, the tip]", got, first)
		}
	})

	t.Run("nothing written", func(t *testing.T) {
		t.Parallel()
		r := openJournal(t, testrepo.New(t))
		a := create(t, r, "A")
		ok(t, r.Begin())
		endScope(t, r, "tasker: nothing\n", true)
		if got := r.ScopeCommits(); got != nil {
			t.Errorf("ScopeCommits = %v, want nil", got)
		}
		ok(t, r.Begin())
		ok(t, r.SetTitle(a, "A2"))
		endScope(t, r, "tasker: edit\n", true)
		if r.ScopeCommits() == nil {
			t.Fatal("ScopeCommits is nil after a scope that wrote")
		}
		ok(t, r.Begin())
		endScope(t, r, "tasker: nothing\n", true)
		if got := r.ScopeCommits(); got != nil {
			t.Errorf("ScopeCommits = %v after an empty scope, want nil", got)
		}
	})
}

func TestReadStepIsNetOverItsCommits(t *testing.T) {
	t.Parallel()

	r := openJournal(t, testrepo.New(t))
	a := create(t, r, "A")
	ok(t, r.Begin())
	ok(t, r.SetLabels(a, []string{"t:status:in-progress"}, nil))
	ok(t, r.SetLabels(a, []string{"t:status:in-review"}, []string{"t:status:in-progress"}))
	endScope(t, r, "", false)

	commits := r.ScopeCommits()
	if len(commits) != 2 {
		t.Fatalf("ScopeCommits = %v, want two", commits)
	}
	step := readStep(t, r, commits)
	if len(step.Changes) != 1 {
		t.Fatalf("changes = %+v, want one", step.Changes)
	}
	if c := step.Changes[0]; c.ID != a || c.Before.Status != task.StatusPending || c.After.Status != task.StatusInReview {
		t.Errorf("change = %+v", c)
	}
}

func TestReadStepLeavesOutOtherWriters(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, other := openJournal(t, dir), openJournal(t, dir)
	a := create(t, r, "A")
	b := create(t, r, "B")
	ok(t, r.Begin())
	ok(t, r.SetTitle(a, "A2"))
	ok(t, other.SetTitle(b, "B2"))
	ok(t, r.SetTitle(a, "A3"))
	endScope(t, r, "tasker: edit\n", true)

	step := readStep(t, r, r.ScopeCommits())
	if len(step.Changes) != 1 || step.Changes[0].ID != a || len(step.Removed) != 0 {
		t.Errorf("step = %+v, want a change of %s alone", step, a)
	}
}

func TestReadStepFindsRemovedTasks(t *testing.T) {
	t.Parallel()

	for _, squash := range []bool{true, false} {
		name := "unsquashed"
		if squash {
			name = "squashed"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := openJournal(t, testrepo.New(t))
			a := create(t, r, "A")
			b := create(t, r, "B")
			head, err := r.board.ResolveRef(t.Context(), bugsNamespace, b)
			ok(t, err)
			ok(t, r.Begin())
			ok(t, r.SetTitle(a, "A2"))
			ok(t, r.Remove(b))
			endScope(t, r, "tasker: rm\n", squash)

			step := readStep(t, r, r.ScopeCommits())
			if want := []Removal{{ID: b, Head: head.String()}}; !slices.Equal(step.Removed, want) {
				t.Errorf("Removed = %+v, want %+v", step.Removed, want)
			}
			if len(step.Changes) != 1 || step.Changes[0].ID != a {
				t.Errorf("Changes = %+v, want a change of %s alone", step.Changes, a)
			}
		})
	}
}

// The last head counts: a task removed over several commits is one removal,
// and one put back is no removal.
func TestReadStepOfATaskRemovedAndPutBack(t *testing.T) {
	t.Parallel()

	r := openJournal(t, testrepo.New(t))
	id := create(t, r, "A")
	head, err := r.Head(id)
	ok(t, err)
	restore := func() { ok(t, r.Restore(id, head, nil, nil)) }

	ok(t, r.Begin())
	ok(t, r.RemoveAt(id, head))
	restore()
	endScope(t, r, "", false)
	if step := readStep(t, r, r.ScopeCommits()); len(step.Removed) != 0 || len(step.Missing) != 0 {
		t.Errorf("removed and put back = %+v, want no removal", step)
	}

	ok(t, r.Begin())
	ok(t, r.RemoveAt(id, head))
	restore()
	ok(t, r.RemoveAt(id, head))
	endScope(t, r, "", false)
	commits := r.ScopeCommits()
	if len(commits) != 3 {
		t.Fatalf("ScopeCommits = %v, want three", commits)
	}
	step := readStep(t, r, commits)
	if want := []Removal{{ID: id, Head: head}}; !slices.Equal(step.Removed, want) || len(step.Changes) != 0 || len(step.Missing) != 0 {
		t.Errorf("removed twice = %+v, want the removal %+v alone", step, want)
	}
}

// A write that lands between End's look at the tip and its squash keeps the
// command's commits apart, and ScopeCommits names them. Not parallel: it sets
// beforeSquash.
func TestScopeCommitsWhenTheSquashIsGivenUpLate(t *testing.T) {
	dir := testrepo.New(t)
	r, other := openJournal(t, dir), openJournal(t, dir)
	a := create(t, r, "A")
	b := create(t, r, "B")
	ok(t, r.Begin())
	ok(t, r.SetTitle(a, "A2"))
	first := tipOf(t, r)
	ok(t, r.SetTitle(a, "A3"))
	second := tipOf(t, r)
	SetBeforeSquashForTest(t, func() { ok(t, other.SetTitle(b, "B2")) })
	endScope(t, r, "tasker: edit\n", true)

	if got := r.ScopeCommits(); !slices.Equal(got, []string{first, second}) {
		t.Errorf("ScopeCommits = %v, want [%s %s]", got, first, second)
	}
	if from, to := r.Squashed(); from != "" || to != "" {
		t.Errorf("Squashed = %q, %q, want none", from, to)
	}
}

func TestRestore(t *testing.T) {
	t.Parallel()

	r := openJournal(t, testrepo.New(t))
	id, err := r.Create("Task", "text", []string{"t:alias:a1"})
	ok(t, err)
	ok(t, r.AddComment(id, "a comment"))
	before := snapshotOfTask(t, r, id)
	head, err := r.board.ResolveRef(t.Context(), bugsNamespace, id)
	ok(t, err)

	ok(t, r.Remove(id))
	ok(t, r.Restore(id, head.String(), nil, nil))
	if got := snapshotOfTask(t, r, id); !reflect.DeepEqual(got, before) {
		t.Errorf("restored = %+v, want %+v", got, before)
	}
	tip := tipOf(t, r)
	step := readStep(t, r, []string{tip})
	if len(step.Changes) != 1 || !step.Changes[0].Created {
		t.Errorf("step of the restoring commit = %+v, want a creation", step)
	}

	ok(t, r.SetTitle(id, "Renamed"))
	if got := snapshotOfTask(t, r, id).Title; got != "Renamed" {
		t.Errorf("title = %q after SetTitle", got)
	}

	now := tipOf(t, r)
	ok(t, r.Restore(id, head.String(), nil, nil))
	if got := tipOf(t, r); got != now {
		t.Errorf("a second Restore moved the board from %s to %s", now, got)
	}
}

func TestReadStepNamesTasksItCannotRead(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	kept, gone := create(t, r, "Kept"), create(t, r, "Gone")
	newer, damaged := create(t, r, "Newer"), create(t, r, "Damaged")
	removed := create(t, r, "Removed by the step")
	ok(t, r.Begin())
	for _, id := range []string{kept, gone, newer, damaged, removed} {
		ok(t, r.SetTitle(id, "Edited"))
	}
	ok(t, r.Remove(removed))
	endScope(t, r, "", false) // apart, so that the edit of removed is seen too
	commits := r.ScopeCommits()
	ok(t, r.Remove(gone))
	testrepo.MakeNewer(t, dir, newer)
	testrepo.Damage(t, dir, damaged)

	step := readStep(t, r, commits)
	if want := []string{gone, newer, damaged}; !slices.Equal(step.Missing, want) {
		t.Errorf("Missing = %v, want %v", step.Missing, want)
	}
	if len(step.Changes) != 1 || step.Changes[0].ID != kept {
		t.Errorf("Changes = %+v, want a change of %s alone", step.Changes, kept)
	}
	if len(step.Removed) != 1 || step.Removed[0].ID != removed {
		t.Errorf("Removed = %+v, want %s", step.Removed, removed)
	}
}

func TestReadStepFindsCreatedTasks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	old := create(t, r, "Old")
	oldHead, err := r.Head(old)
	ok(t, err)

	ok(t, r.Begin())
	ids := []string{create(t, r, "Kept"), create(t, r, "Gone"), create(t, r, "Newer"), create(t, r, "Came and went")}
	kept, gone, newer, brief := ids[0], ids[1], ids[2], ids[3]
	ok(t, r.Remove(brief))
	ok(t, r.Remove(old))
	ok(t, r.Restore(old, oldHead, nil, nil))
	endScope(t, r, "", false)
	commits := r.ScopeCommits()
	ok(t, r.Remove(gone))
	testrepo.MakeNewer(t, dir, newer)

	step := readStep(t, r, commits)
	want := []string{kept, gone, newer}
	slices.Sort(want)
	if !slices.Equal(step.Created, want) {
		t.Errorf("Created = %v, want %v", step.Created, want)
	}
	if len(step.Removed) != 0 {
		t.Errorf("Removed = %+v, want none", step.Removed)
	}
	if !slices.Equal(step.Missing, []string{newer}) {
		t.Errorf("Missing = %v, want %s", step.Missing, newer)
	}
	if len(step.Changes) != 1 || step.Changes[0].ID != kept || !step.Changes[0].Created {
		t.Errorf("Changes = %+v, want the creation of %s alone", step.Changes, kept)
	}
}

func TestRestoreWithLabels(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	id, err := r.Create("Task", "text", []string{"t:alias:a1"})
	ok(t, err)
	head, err := r.Head(id)
	ok(t, err)
	ok(t, r.Remove(id))
	if now, err := r.Head(id); err != nil || now != "" {
		t.Errorf("Head of a removed task = %q, %v, want none", now, err)
	}
	if snap, err := r.SnapshotAt(id, head); err != nil || snap.ID != id || snap.Description != "text" {
		t.Errorf("SnapshotAt = %+v, %v", snap, err)
	}

	parent := tipOf(t, r)
	ok(t, r.Restore(id, head, []string{"t:alias:b2"}, []string{"t:alias:a1"}))
	if got := snapshotOfTask(t, r, id); !slices.Equal(got.Labels, []string{"t:alias:b2"}) || got.Title != "Task" {
		t.Errorf("restored = %+v, want it with the alias b2", got)
	}
	if got := runGit(t, dir, "rev-parse", tipOf(t, r)+"^"); got != parent {
		t.Errorf("the restore is on %s, want one commit on %s", got, parent)
	}
	ok(t, r.SetTitle(id, "Renamed"))

	tip := tipOf(t, r)
	ok(t, r.Restore(id, head, []string{"t:alias:c3"}, nil))
	if got := tipOf(t, r); got != tip {
		t.Error("a Restore of a task on the board wrote to it")
	}
}

func TestRemoveAt(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, other := openJournal(t, dir), openJournal(t, dir)
	id := create(t, r, "Task")
	head, err := r.Head(id)
	ok(t, err)
	ok(t, other.AddComment(id, "written meanwhile"))
	if err := r.RemoveAt(id, head); !errors.Is(err, ErrWrittenSince) {
		t.Fatalf("RemoveAt = %v, want ErrWrittenSince", err)
	}
	if got := snapshotOfTask(t, r, id); len(got.Comments) != 1 {
		t.Errorf("task = %+v, want it kept with its comment", got)
	}

	head, err = r.Head(id)
	ok(t, err)
	ok(t, r.RemoveAt(id, head))
	if snaps, unreadable, err := r.Snapshots(); err != nil || len(snaps)+len(unreadable) != 0 {
		t.Errorf("Snapshots = %+v, %+v, %v, want none", snaps, unreadable, err)
	}
	// In one session a task can go and come back any number of times.
	for range 2 {
		ok(t, r.Restore(id, head, nil, nil))
		if got := snapshotOfTask(t, r, id); len(got.Comments) != 1 {
			t.Errorf("restored = %+v", got)
		}
		ok(t, r.RemoveAt(id, head))
	}
}

func TestEditIf(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r, other := openJournal(t, dir), openJournal(t, dir)
	id := create(t, r, "Task")
	title, text, closed := "Title", "text", true
	all := Edit{Title: &title, Description: &text, Add: []string{"b"}, Closed: &closed}

	tip := tipOf(t, r)
	ok(t, r.EditIf(id, all, func(now task.Snapshot) bool { return now.Title == "Task" }))
	got := snapshotOfTask(t, r, id)
	if got.Title != title || got.Description != text || !got.Closed || !slices.Contains(got.Labels, "b") {
		t.Errorf("task = %+v, want all of the edit", got)
	}
	if parent := runGit(t, dir, "rev-parse", tipOf(t, r)+"^"); parent != tip {
		t.Errorf("the edit is on %s, want one commit on %s", parent, tip)
	}

	tip = tipOf(t, r)
	ok(t, r.EditIf(id, all, func(task.Snapshot) bool { return true }))
	if tipOf(t, r) != tip {
		t.Error("an edit with no effect wrote to the task")
	}
	err := r.EditIf(id, Edit{Title: new(string)}, func(task.Snapshot) bool { return false })
	if !errors.Is(err, ErrWrittenSince) || tipOf(t, r) != tip {
		t.Errorf("EditIf = %v, want ErrWrittenSince and nothing written", err)
	}
	// Short, for the TUI's bar has more to say after it.
	if err != nil && !strings.HasSuffix(err.Error(), ": "+id[:7]) {
		t.Errorf("EditIf = %v, want it to end with the short id %s", err, id[:7])
	}

	// A write that lands after the check is checked in turn.
	mine, theirs := "Mine", "Theirs"
	var seen []string
	err = r.EditIf(id, Edit{Title: &mine}, func(now task.Snapshot) bool {
		seen = append(seen, now.Title)
		if len(seen) == 1 {
			ok(t, other.SetTitle(id, theirs))
		}
		return now.Title == title
	})
	if !errors.Is(err, ErrWrittenSince) || !slices.Equal(seen, []string{title, theirs}) {
		t.Errorf("EditIf = %v after seeing %q", err, seen)
	}
	if got := snapshotOfTask(t, r, id); got.Title != theirs {
		t.Errorf("title = %q, want the other's", got.Title)
	}

	// One that does not matter to the check stays, under the edit.
	n := 0
	ok(t, r.EditIf(id, Edit{Title: &mine}, func(now task.Snapshot) bool {
		if n++; n == 1 {
			ok(t, other.AddComment(id, "meanwhile"))
		}
		return now.Title == theirs
	}))
	if got := snapshotOfTask(t, r, id); got.Title != mine || len(got.Comments) != 1 {
		t.Errorf("task = %+v, want both writes", got)
	}
}
