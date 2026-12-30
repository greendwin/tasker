package gitbug

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/git-bug/git-bug/entity"

	"github.com/greendwin/tasker/internal/testrepo"
)

// closeAt closes or reopens a task as if at the time at.
func closeAt(t *testing.T, r *Repo, id string, closed bool, at time.Time) {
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

// labelAt changes the labels of a task as if at the time at.
func labelAt(t *testing.T, r *Repo, id string, at time.Time, add, remove []string) {
	t.Helper()
	ctx := context.Background()
	author, err := r.author()
	ok(t, err)
	cached, err := r.cache.Bugs().Resolve(ctx, entity.Id(id))
	ok(t, err)
	_, _, err = cached.ChangeLabelsRaw(author, at.Unix(), add, remove, nil)
	ok(t, err)
	ok(t, cached.Commit(ctx))
}

func TestClosedAt(t *testing.T) {
	t.Parallel()

	const cancelled = "t:status:cancelled"
	at := func(day int64) time.Time { return time.Unix(1700000000+day*86400, 0) }
	r := openJournal(t, testrepo.New(t))
	for _, tc := range []struct {
		name string
		do   func(id string)
		want int64 // the day, -1 for none
	}{
		{"open", func(string) {}, -1},
		{"done", func(id string) { closeAt(t, r, id, true, at(3)) }, 3},
		{"reopened", func(id string) { closeAt(t, r, id, true, at(3)); closeAt(t, r, id, false, at(4)) }, -1},
		{"closed again", func(id string) {
			closeAt(t, r, id, true, at(3))
			closeAt(t, r, id, false, at(4))
			closeAt(t, r, id, true, at(5))
		}, 5},
		{"done, then cancelled", func(id string) {
			closeAt(t, r, id, true, at(3))
			labelAt(t, r, id, at(7), []string{cancelled}, nil)
		}, 7},
		{"cancelled, then done", func(id string) {
			labelAt(t, r, id, at(2), []string{cancelled}, nil)
			closeAt(t, r, id, true, at(3))
			labelAt(t, r, id, at(8), nil, []string{cancelled})
		}, 8},
		{"other labels since", func(id string) {
			closeAt(t, r, id, true, at(3))
			labelAt(t, r, id, at(9), []string{"plain"}, nil)
		}, 3},
		{"closed in two clones", func(id string) { closeAt(t, r, id, true, at(3)); closeAt(t, r, id, true, at(6)) }, 6},
		{"a clock that went back", func(id string) {
			closeAt(t, r, id, true, at(6))
			closeAt(t, r, id, false, at(6))
			closeAt(t, r, id, true, at(1))
		}, 6},
	} {
		id := create(t, r, tc.name)
		tc.do(id)
		got, found, err := r.ClosedAt(id)
		ok(t, err)
		if found != (tc.want >= 0) || found && !got.Equal(at(tc.want)) {
			t.Errorf("%s: %v, %v; want day %d", tc.name, got, found, tc.want)
		}
	}
	if _, _, err := r.ClosedAt("0123456789012345678901234567890123456789012345678901234567890123"); err == nil {
		t.Error("a task that is not there gave no error")
	}
}

func TestChangeManyAtWritesOnlyOnThatBoard(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openBulk(t, dir)
	ids := createTasks(t, r, 2)
	seen, err := r.BoardTip()
	ok(t, err)
	other := openBulk(t, dir)
	ok(t, other.SetTitle(ids[1], "renamed meanwhile"))
	moved, err := r.BoardTip()
	ok(t, err)

	add := []Change{{ID: ids[0], Add: []string{"new"}}}
	if err := r.ChangeManyAt(seen, add); !errors.Is(err, ErrBoardMoved) {
		t.Errorf("on a board that moved: %v, want ErrBoardMoved", err)
	}
	if tip, _ := r.BoardTip(); tip != moved {
		t.Error("the board was written")
	}
	ok(t, r.ChangeManyAt(moved, add))
	if got := bulkLabels(t, r)[ids[0]]; !slices.Equal(got, []string{"old", "new"}) {
		t.Errorf("labels = %v", got)
	}
}

func TestDropFilesNeedsTheBoard(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	create(t, r, "A")
	hash := storeFile(t, r, "a")
	seen, err := r.BoardTip()
	ok(t, err)
	create(t, r, "B")
	if err := r.DropFiles([]string{hash}, seen); !errors.Is(err, ErrBoardMoved) {
		t.Errorf("on a board that moved: %v, want ErrBoardMoved", err)
	}
	if err := r.DropFiles([]string{hash}, ""); err == nil {
		t.Error("without a board commit nothing may go")
	}
	if held := filesHeld(t, r); !slices.Equal(held, []string{hash}) {
		t.Errorf("held = %v, want the file", held)
	}
}
