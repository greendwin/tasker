package app_test

import (
	"math/rand"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// Heal writes every repair the board found, one SetLabels call per repaired
// task, and leaves a board with no repairs untouched.
func TestHealWritesTheRepairsTheBoardFound(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var child, storyA, storyB string
	withApp(t, dir, func(a *app.App) {
		storyA = mustCreate(t, a, "Story A", "")
		storyB = mustCreate(t, a, "Story B", "")
		child = mustCreate(t, a, "Child", storyA)
	})

	// Put the repository in a state that needs repair: a second t:parent:
	// label on the child, written directly through the Repo the way a stray
	// write from another worktree would land.
	setRawLabels(t, dir, child, []string{task.ParentPrefix + storyB}, nil)

	before := testrepo.WriteCount(t, dir, child)

	withApp(t, dir, func(a *app.App) {
		if len(a.Board().Repairs) != 1 {
			t.Fatalf("Board().Repairs = %d before Heal, want 1", len(a.Board().Repairs))
		}

		repaired, err := a.Heal()
		if err != nil {
			t.Fatalf("Heal: %v", err)
		}
		if len(repaired) != 1 {
			t.Fatalf("Heal returned %d repairs, want 1", len(repaired))
		}
		if repaired[0].TaskID != child {
			t.Errorf("Heal repaired task %s, want %s", repaired[0].TaskID, child)
		}

		if len(a.Board().Repairs) != 0 {
			t.Errorf("Board().Repairs after Heal = %d, want 0", len(a.Board().Repairs))
		}
		if got := a.Board().Tasks[child].ParentID; got != storyB {
			t.Errorf("child's parent after Heal = %s, want %s (the surviving label)", got, storyB)
		}
	})

	labels := rawLabels(t, dir, child)
	if slices.Contains(labels, task.ParentPrefix+storyA) {
		t.Errorf("labels of %s still carry the losing %s: %v", child, task.ParentPrefix+storyA, labels)
	}
	if !slices.Contains(labels, task.ParentPrefix+storyB) {
		t.Errorf("labels of %s lost the surviving %s: %v", child, task.ParentPrefix+storyB, labels)
	}

	afterFirstHeal := testrepo.WriteCount(t, dir, child)
	if afterFirstHeal <= before {
		t.Fatalf("commit count did not grow across the healing Heal: before=%d after=%d", before, afterFirstHeal)
	}

	// A second Heal, against a board that already has no repairs, must not
	// write anything: no new commit appears.
	withApp(t, dir, func(a *app.App) {
		repaired, err := a.Heal()
		if err != nil {
			t.Fatalf("second Heal: %v", err)
		}
		if len(repaired) != 0 {
			t.Fatalf("second Heal returned %d repairs, want 0", len(repaired))
		}
	})

	afterSecondHeal := testrepo.WriteCount(t, dir, child)
	if afterSecondHeal != afterFirstHeal {
		t.Errorf("commit count changed on a no-op Heal: %d -> %d", afterFirstHeal, afterSecondHeal)
	}
}

// A task carrying two separate inconsistencies is healed by one SetLabels
// call: the commit count grows by exactly one across a Heal that fixes both,
// not by two.
func TestHealIsASingleOperationPerTask(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var child, storyA, storyB string
	var childOrd string
	withApp(t, dir, func(a *app.App) {
		storyA = mustCreate(t, a, "Story A", "")
		storyB = mustCreate(t, a, "Story B", "")
		child = mustCreate(t, a, "Child", storyA)
		childOrd = a.Board().Tasks[child].Ord
	})

	// Two inconsistencies on the same task: a second t:parent: label, and its
	// t:ord: label removed outright.
	setRawLabels(t, dir, child, []string{task.ParentPrefix + storyB}, nil)
	setRawLabels(t, dir, child, nil, []string{task.OrdPrefix + childOrd})

	before := testrepo.WriteCount(t, dir, child)

	withApp(t, dir, func(a *app.App) {
		if len(a.Board().Repairs) != 2 {
			t.Fatalf("Board().Repairs = %d, want 2 (dropped parent, missing order key)", len(a.Board().Repairs))
		}
		for _, r := range a.Board().Repairs {
			if r.TaskID != child {
				t.Fatalf("repair %+v is not about the one task carrying both faults", r)
			}
		}

		repaired, err := a.Heal()
		if err != nil {
			t.Fatalf("Heal: %v", err)
		}
		if len(repaired) != 1 {
			t.Fatalf("Heal returned %d repairs, want 1 (the task's two combined)", len(repaired))
		}
	})

	after := testrepo.WriteCount(t, dir, child)
	if got := after - before; got != 1 {
		t.Fatalf("commit count grew by %d across Heal, want exactly 1 (one SetLabels call for the one task)", got)
	}
}

// Every mutating command heals the board before it does anything else, so a
// correction lands the first time anybody edits anything.
func TestAMutatingCommandHealsFirst(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var id string
	var ord string
	withApp(t, dir, func(a *app.App) {
		id = mustCreate(t, a, "Needs an order key", "")
		ord = a.Board().Tasks[id].Ord
	})
	setRawLabels(t, dir, id, nil, []string{task.OrdPrefix + ord})

	withApp(t, dir, func(a *app.App) {
		if len(a.Board().Repairs) != 1 {
			t.Fatalf("Board().Repairs = %d before Edit, want 1", len(a.Board().Repairs))
		}

		newTitle := "Still needs an order key"
		changed, err := a.Edit(id, &newTitle, nil)
		if err != nil {
			t.Fatalf("Edit: %v", err)
		}
		if !changed {
			t.Fatalf("Edit reported no change")
		}

		if len(a.Board().Repairs) != 0 {
			t.Errorf("Board().Repairs after Edit = %d, want 0", len(a.Board().Repairs))
		}
	})

	labels := rawLabels(t, dir, id)
	found := false
	for _, l := range labels {
		if strings.HasPrefix(l, task.OrdPrefix) {
			found = true
		}
	}
	if !found {
		t.Errorf("task %s has no %s label after Edit, want one written by Heal", id, task.OrdPrefix)
	}
}

// A read is not a write: `tasker list` and `tasker view` report a repair but
// must never commit it. Board() alone must leave the stray label exactly
// where it was.
func TestAReadDoesNotHeal(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var id string
	var ord string
	withApp(t, dir, func(a *app.App) {
		id = mustCreate(t, a, "Needs an order key", "")
		ord = a.Board().Tasks[id].Ord
	})
	setRawLabels(t, dir, id, nil, []string{task.OrdPrefix + ord})

	before := testrepo.WriteCount(t, dir, id)
	beforeLabels := rawLabels(t, dir, id)

	withApp(t, dir, func(a *app.App) {
		if len(a.Board().Repairs) != 1 {
			t.Fatalf("Board().Repairs = %d, want 1", len(a.Board().Repairs))
		}
	})

	after := testrepo.WriteCount(t, dir, id)
	if after != before {
		t.Errorf("commit count changed across a read-only Board(): %d -> %d", before, after)
	}
	afterLabels := rawLabels(t, dir, id)
	if !slices.Equal(beforeLabels, afterLabels) {
		t.Errorf("labels of %s changed across a read-only Board(): %v -> %v", id, beforeLabels, afterLabels)
	}

	withApp(t, dir, func(a *app.App) {
		if len(a.Board().Repairs) != 1 {
			t.Fatalf("Board().Repairs after the read = %d, want still 1", len(a.Board().Repairs))
		}
	})
}

// A repository whose git user.email is unset must fail a healing write with
// git's own advice, before any of a multi-repair board is written. The
// repairs are made with identity configured — otherwise there would be
// nothing to create them with — and the identity is then withdrawn, the way
// a clone of the repository without the local git config would arrive.
//
// The fixture needs repairs on two distinct tasks, not one: with only one
// task in Heal's grouping loop, a test cannot tell an up-front Identity()
// gate apart from a buggy check made inside the loop on its first iteration
// — both would stop after writing nothing, here, by coincidence. A second
// task (whose own fault has nothing to do with the first's) is the one that
// tells them apart: this asserts neither task's labels nor its commit count
// moved, which a per-iteration check would have gotten right for the first
// task and wrong for the second.
func TestHealingFailsBeforeItStartsWithoutAnIdentity(t *testing.T) {
	t.Parallel()

	dir := testrepo.NewBare(t)
	gitConfig(t, dir, "user.name", "Test User")
	gitConfig(t, dir, "user.email", "test@example.com")

	var child, storyA, storyB, other string
	var otherOrd string
	withApp(t, dir, func(a *app.App) {
		storyA = mustCreate(t, a, "Story A", "")
		storyB = mustCreate(t, a, "Story B", "")
		child = mustCreate(t, a, "Child", storyA)
		other = mustCreate(t, a, "Other", "")
		otherOrd = a.Board().Tasks[other].Ord
	})
	// Two unrelated faults, on two different tasks: a duplicate t:parent: on
	// child, and a missing t:ord: on other.
	setRawLabels(t, dir, child, []string{task.ParentPrefix + storyB}, nil)
	setRawLabels(t, dir, other, nil, []string{task.OrdPrefix + otherOrd})

	// Withdraw the identity entirely: both the git config it was read from
	// and tasker's own record of which identity it acts as, which a config
	// change alone would not disturb.
	gitConfigUnsetAll(t, dir, "user.email")
	gitConfigUnsetAll(t, dir, "user.name")
	gitConfigUnsetAll(t, dir, "tasker.identity")

	childCommitsBefore := testrepo.WriteCount(t, dir, child)
	childLabelsBefore := rawLabels(t, dir, child)
	otherCommitsBefore := testrepo.WriteCount(t, dir, other)
	otherLabelsBefore := rawLabels(t, dir, other)

	a, err := app.OpenWithRand(dir, rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatalf("OpenWithRand: %v", err)
	}
	defer closeApp(t, a)

	if len(a.Board().Repairs) != 2 {
		t.Fatalf("Board().Repairs = %d, want 2 (one on each of two distinct tasks)", len(a.Board().Repairs))
	}

	if _, err := a.Heal(); !strings.HasSuffix(err.Error(), "user.email\n\nTo set your account's default identity:\n    git config --global user.email \"you@example.com\"") {
		t.Fatalf("Heal err = %v, want how to set user.email", err)
	}

	if got := testrepo.WriteCount(t, dir, child); got != childCommitsBefore {
		t.Errorf("commit count of %s changed on a Heal that should have failed before writing: %d -> %d", child, childCommitsBefore, got)
	}
	if got := rawLabels(t, dir, child); !slices.Equal(childLabelsBefore, got) {
		t.Errorf("labels of %s changed on a Heal that should have failed before writing: %v -> %v", child, childLabelsBefore, got)
	}
	if got := testrepo.WriteCount(t, dir, other); got != otherCommitsBefore {
		t.Errorf("commit count of %s changed on a Heal that should have failed before writing: %d -> %d", other, otherCommitsBefore, got)
	}
	if got := rawLabels(t, dir, other); !slices.Equal(otherLabelsBefore, got) {
		t.Errorf("labels of %s changed on a Heal that should have failed before writing: %v -> %v", other, otherLabelsBefore, got)
	}
}

// setRawLabels writes labels directly through the Repo, bypassing every
// command's own rules, which is how a stray write from another worktree is
// simulated.
func setRawLabels(t *testing.T, dir, id string, add, remove []string) {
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

	if err := r.SetLabels(id, add, remove); err != nil {
		t.Fatalf("SetLabels(%s, add=%v, remove=%v): %v", id, add, remove, err)
	}
}

// rawLabels reads one task's labels as they are actually stored, the way
// statusLabelsOf reads t:status: labels.
func rawLabels(t *testing.T, dir, id string) []string {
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

	snaps, _, err := r.Snapshots()
	if err != nil {
		t.Fatalf("Snapshots: %v", err)
	}
	for _, s := range snaps {
		if s.ID == id {
			return s.Labels
		}
	}
	t.Fatalf("task %s not found", id)
	return nil
}

func gitConfig(t *testing.T, dir, key, value string) {
	t.Helper()

	cmd := exec.Command("git", "config", key, value)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git config %s %s: %v\n%s", key, value, err, out)
	}
}

func gitConfigUnsetAll(t *testing.T, dir, key string) {
	t.Helper()

	cmd := exec.Command("git", "config", "--unset-all", key)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git config --unset-all %s: %v\n%s", key, err, out)
	}
}

// Heal drops a parent only as far as its least advanced child: to in review
// over work in review, to in progress over open work.
func TestHealPullsBackToTheLeastAdvancedChild(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name          string
		parent, child task.Status
		want          task.Status
	}{
		{"done over in-review", task.StatusDone, task.StatusInReview, task.StatusInReview},
		{"in-review over open", task.StatusInReview, task.StatusInProgress, task.StatusInProgress},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := testrepo.New(t)
			var story, sub string
			withApp(t, dir, func(a *app.App) {
				story = mustCreate(t, a, "Story", "")
				sub = mustCreate(t, a, "Subtask", story)
				if _, err := a.SetStatuses([]string{story, sub}, c.parent, false); err != nil {
					t.Fatalf("seeding the parent: %v", err)
				}
			})
			// Lower the child behind git-bug's back, so the board breaks the
			// rule as data from an older tasker would.
			_, label := task.StatusLabel(c.child)
			r, err := gitbug.Open(dir)
			if err != nil {
				t.Fatalf("gitbug.Open: %v", err)
			}
			if c.parent.Closed() {
				if err := r.SetClosed(sub, false); err != nil {
					t.Fatalf("SetClosed: %v", err)
				}
			}
			if err := r.SetLabels(sub, []string{task.StatusPrefix + label}, task.StatusLabelsExcept(label)); err != nil {
				t.Fatalf("SetLabels: %v", err)
			}
			if err := r.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}

			withApp(t, dir, func(a *app.App) {
				if _, err := a.Heal(); err != nil {
					t.Fatalf("Heal: %v", err)
				}
			})
			b := boardOf(t, dir)
			if len(b.Repairs) != 0 {
				t.Errorf("repairs left after heal: %+v", b.Repairs)
			}
			if got := b.Tasks[story].Status; got != c.want {
				t.Errorf("story is %v, want %v", got, c.want)
			}
		})
	}
}

// A closed parent found over open work is reopened, not left closed.
func TestHealReopensAClosedParentOverOpenWork(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	var story string
	withApp(t, dir, func(a *app.App) {
		story = mustCreate(t, a, "Story", "")
		mustCreate(t, a, "Subtask", story)
	})

	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatalf("gitbug.Open: %v", err)
	}
	if err := r.SetClosed(story, true); err != nil {
		t.Fatalf("SetClosed: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	withApp(t, dir, func(a *app.App) {
		if _, err := a.Heal(); err != nil {
			t.Fatalf("Heal: %v", err)
		}
	})

	closed, labels := statusLabelsOf(t, dir, story)
	if closed || !slices.Equal(labels, []string{"t:status:in-progress"}) {
		t.Errorf("story closed=%v labels=%v, want open with in-progress", closed, labels)
	}
	if got := boardOf(t, dir).Tasks[story].Status; got != task.StatusInProgress {
		t.Errorf("story is %v, want in-progress", got)
	}
}

// The duplicate alias's loser is repaired in the same heal that gives it a
// fresh alias: one label operation, not a removal followed by an addition.
func TestHealGivesTheDuplicateLoserOneOperation(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	x := createRaw(t, dir, "X", task.OrdPrefix+"a", task.AliasPrefix+"a1")
	y := createRaw(t, dir, "Y", task.OrdPrefix+"b", task.AliasPrefix+"a1")
	loser := max(x, y)
	before := opCount(t, dir, loser)

	withApp(t, dir, func(a *app.App) {
		if _, err := a.Heal(); err != nil {
			t.Fatalf("Heal: %v", err)
		}
	})

	if got := opCount(t, dir, loser); got != before+1 {
		t.Errorf("loser ops %d -> %d, want one more", before, got)
	}
	labels := rawLabels(t, dir, loser)
	if !slices.Contains(labels, task.AliasPrefix+"a2") || slices.Contains(labels, task.AliasPrefix+"a1") {
		t.Errorf("loser labels = %v, want t:alias:a2 and no t:alias:a1", labels)
	}
}

// Another process takes the alias of a closed task for a new one while this
// one has the old task cached: the next command here must not see the alias on
// both and give the new task another.
func TestHealKeepsAnAliasAnotherProcessReused(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		// Of two with one alias the lower id keeps it, so old must have that.
		old, x := mustCreate(t, a, "Old", ""), mustCreate(t, a, "X", "")
		old, x = min(old, x), max(old, x)
		setStatusIn(t, a, task.StatusDone, false, old)
		alias := a.Board().Tasks[old].Alias
		if err := a.Reload(); err != nil {
			t.Fatal(err)
		}

		b, added := secondApp(t, dir), ""
		for added < old {
			added = mustCreate(t, b, "New", "")
		}
		other := b.Board().Tasks[added].Alias
		setRawLabels(t, dir, old, nil, []string{task.AliasPrefix + alias})
		setRawLabels(t, dir, added, []string{task.AliasPrefix + alias}, []string{task.AliasPrefix + other})

		act(t, a, func() error { edit(t, a, x, "X2", ""); return nil })
		if got := a.Board().Tasks[added]; got == nil || got.Alias != alias {
			t.Errorf("the new task = %+v, want it with the alias %s", got, alias)
		}
		if got := rawLabels(t, dir, added); !slices.Contains(got, task.AliasPrefix+alias) {
			t.Errorf("the new task's labels = %v, want the alias %s", got, alias)
		}
	})
}
