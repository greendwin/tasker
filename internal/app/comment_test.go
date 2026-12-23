package app_test

import (
	"errors"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestAddCommentAppends(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	withApp(t, dir, func(a *app.App) {
		c, err := a.Create("Task", "", "the description", "")
		if err != nil {
			t.Fatal(err)
		}
		id := c.Task.ID
		for _, body := range []string{"first", "second\nline"} {
			if err := a.AddComment(id, body+"\n\n"); err != nil {
				t.Fatalf("AddComment: %v", err)
			}
		}
		got := a.Board().Tasks[id]
		if len(got.Comments) != 2 || got.Comments[0].Body != "first" || got.Comments[1].Body != "second\nline" {
			t.Errorf("Comments = %+v", got.Comments)
		}
		if got.Description != "the description" {
			t.Errorf("Description = %q", got.Description)
		}
	})
}

func TestAddCommentEmptyRefused(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var id string
	withApp(t, dir, func(a *app.App) { id = mustCreate(t, a, "Task", "") })
	before := boardTip(t, dir)
	withApp(t, dir, func(a *app.App) {
		if err := a.AddComment(id, "  \n"); !errors.Is(err, app.ErrEmptyComment) {
			t.Errorf("err = %v, want ErrEmptyComment", err)
		}
	})
	if got := boardTip(t, dir); got != before {
		t.Errorf("board moved: %s -> %s", before, got)
	}
}
