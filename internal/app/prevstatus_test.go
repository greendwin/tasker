package app_test

import (
	"testing"

	"github.com/greendwin/tasker/internal/app"

	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestPrevStatusFromAppWrites(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		path []task.Status
		want task.Status
	}{
		{"start then done", []task.Status{task.StatusInProgress, task.StatusDone}, task.StatusInProgress},
		{"review then cancel", []task.Status{task.StatusInReview, task.StatusCancelled}, task.StatusInReview},
		{"cancel then reset", []task.Status{task.StatusCancelled, task.StatusPending}, task.StatusCancelled},
		{"done, reset, done", []task.Status{task.StatusDone, task.StatusPending, task.StatusDone}, task.StatusPending},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			dir := testrepo.New(t)
			var id string
			withApp(t, dir, func(a *app.App) { id = mustCreate(t, a, "A task", "") })
			for _, s := range c.path {
				setStatus(t, dir, id, s, false)
			}
			if got := boardOf(t, dir).Tasks[id].PrevStatus; got != c.want {
				t.Errorf("PrevStatus = %v, want %v", got, c.want)
			}
		})
	}
}
