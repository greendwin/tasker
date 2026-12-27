package gitbug

import (
	"slices"
	"testing"

	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// A Repo from Open has a cache that does not follow another process's writes;
// what it reads and writes must follow them all the same.

func TestSnapshotsFollowAnotherWriter(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	kept, edited, gone := create(t, r, "Kept"), create(t, r, "Edited"), create(t, r, "Gone")
	damaged, newer := create(t, r, "Damaged"), create(t, r, "Newer")
	if _, _, err := r.Snapshots(); err != nil {
		t.Fatal(err)
	}

	other := openJournal(t, dir)
	ok(t, other.SetTitle(edited, "Theirs"))
	ok(t, other.SetLabels(edited, []string{"theirs"}, nil))
	ok(t, other.Remove(gone))
	added := create(t, other, "Added")
	testrepo.Damage(t, dir, damaged)
	testrepo.MakeNewer(t, dir, newer)

	snaps, unreadable, err := r.Snapshots()
	ok(t, err)
	got := map[string]string{}
	for _, s := range snaps {
		got[s.ID] = s.Title
	}
	if len(got) != 3 || got[kept] != "Kept" || got[edited] != "Theirs" || got[added] != "Added" {
		t.Errorf("tasks = %v, want Kept, Theirs and Added", got)
	}
	if got := snapshotOfTask(t, r, edited).Labels; !slices.Equal(got, []string{"theirs"}) {
		t.Errorf("labels = %v, want the other's", got)
	}
	if len(unreadable) != 2 {
		t.Fatalf("unreadable = %+v, want the damaged task and the newer one", unreadable)
	}
	for _, u := range unreadable {
		if u.ID != damaged && u.ID != newer || u.Newer != (u.ID == newer) || (u.Reason != "") != (u.ID == damaged) {
			t.Errorf("unreadable: %+v", u)
		}
	}
}

func TestReadStepFollowsAnotherWriter(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	kept, gone, damaged := create(t, r, "Kept"), create(t, r, "Gone"), create(t, r, "Damaged")
	ok(t, r.Begin())
	for _, id := range []string{kept, gone, damaged} {
		ok(t, r.SetTitle(id, "Edited"))
	}
	endScope(t, r, "", false)
	commits := r.ScopeCommits()

	ok(t, openJournal(t, dir).Remove(gone))
	testrepo.Damage(t, dir, damaged)

	step := readStep(t, r, commits)
	if want := []string{gone, damaged}; !slices.Equal(step.Missing, want) {
		t.Errorf("Missing = %v, want %v", step.Missing, want)
	}
	if len(step.Changes) != 1 || step.Changes[0].ID != kept {
		t.Errorf("Changes = %+v, want a change of %s alone", step.Changes, kept)
	}
}

// A write that says what the stale copy says already is still needed, and one
// must not undo the rest of what the other process wrote.
func TestWritesLandOnAnotherWritersChanges(t *testing.T) {
	t.Parallel()

	rows := []struct {
		name string
		// theirs is the other process's write, ours the one made after it.
		theirs, ours func(r *Repo, id string) error
		want         func(s *task.Snapshot) // applied to the task as it was
	}{
		{"title", func(r *Repo, id string) error { return r.SetTitle(id, "Theirs") },
			func(r *Repo, id string) error { return r.SetTitle(id, "A") },
			func(*task.Snapshot) {}},
		{"description", func(r *Repo, id string) error { return r.SetDescription(id, "theirs") },
			func(r *Repo, id string) error { return r.SetDescription(id, "") },
			func(*task.Snapshot) {}},
		{"state", func(r *Repo, id string) error { return r.SetClosed(id, true) },
			func(r *Repo, id string) error { return r.SetClosed(id, false) },
			func(*task.Snapshot) {}},
		{"label added", func(r *Repo, id string) error { return r.SetLabels(id, nil, []string{"old"}) },
			func(r *Repo, id string) error { return r.SetLabels(id, []string{"old"}, nil) },
			func(*task.Snapshot) {}},
		{"label removed", func(r *Repo, id string) error { return r.SetLabels(id, []string{"new", "theirs"}, nil) },
			func(r *Repo, id string) error { return r.SetLabels(id, nil, []string{"new"}) },
			func(s *task.Snapshot) { s.Labels = []string{"old", "theirs"} }},
		{"another field", func(r *Repo, id string) error { return r.SetTitle(id, "Theirs") },
			func(r *Repo, id string) error { return r.SetLabels(id, []string{"new"}, nil) },
			func(s *task.Snapshot) { s.Title, s.Labels = "Theirs", []string{"old", "new"} }},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			dir := testrepo.New(t)
			r := openJournal(t, dir)
			id := create(t, r, "A", "old")
			want := snapshotOfTask(t, r, id)

			ok(t, row.theirs(openJournal(t, dir), id))
			ok(t, row.ours(r, id))

			row.want(&want)
			// Opened again, to see what is stored.
			got := snapshotOfTask(t, openJournal(t, dir), id)
			if got.Title != want.Title || got.Description != want.Description ||
				got.Closed != want.Closed || !slices.Equal(got.Labels, want.Labels) {
				t.Errorf("stored = %+v, want %+v", got, want)
			}
		})
	}

	t.Run("needless", func(t *testing.T) {
		t.Parallel()
		dir := testrepo.New(t)
		r := openJournal(t, dir)
		id := create(t, r, "A")
		other := openJournal(t, dir)
		ok(t, other.SetTitle(id, "Same"))
		tip := tipOf(t, other)
		ok(t, r.SetTitle(id, "Same"))
		if got := tipOf(t, r); got != tip {
			t.Errorf("a title the task has already was written")
		}
	})

	t.Run("removed", func(t *testing.T) {
		t.Parallel()
		dir := testrepo.New(t)
		r := openJournal(t, dir)
		id := create(t, r, "A")
		other := openJournal(t, dir)
		ok(t, other.Remove(id))
		tip := tipOf(t, other)
		if r.SetTitle(id, "A") == nil || r.SetLabels(id, []string{"new"}, nil) == nil || r.AddComment(id, "text") == nil {
			t.Error("a write to a removed task reports no error")
		}
		if got := tipOf(t, r); got != tip {
			t.Errorf("a write to a removed task moved the board")
		}
	})
}
