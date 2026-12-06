package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/testrepo"
)

// n4: a forced delete whose story fails to go, after its subtask went, still
// reports the subtask: it is gone from the repository.
func TestDeleteReportsSubtasksRemovedBeforeAFailure(t *testing.T) {
	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	s, err := a.Create("Story", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	c, err := a.Create("Child", s.Task.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	full := errors.New("tasker: disk full")
	a.SetRemoveForTest(func(id string, next func(string) error) error {
		if id == s.Task.ID {
			return full
		}
		return next(id)
	})

	var out, errOut bytes.Buffer
	e := &env{dir: dir, stdout: &out, stderr: &errOut, colorMode: "never"}
	if _, err := runDelete(e, a, []string{render.Ref(s.Task)}, true); !errors.Is(err, full) {
		t.Fatalf("err = %v, want %v", err, full)
	}
	if want := "Task " + render.Ref(c.Task) + " deleted\n"; !strings.Contains(out.String(), want) {
		t.Errorf("output = %q, want it to hold %q", out.String(), want)
	}
	if strings.Contains(out.String(), "Task "+render.Ref(s.Task)+" deleted") {
		t.Errorf("the story that failed to go is reported deleted:\n%s", out.String())
	}
}

// l0: a forced delete that fails on its second subtask reports only the one
// removed before the failure; the second subtask and the story stay stored.
func TestDeleteReportsTheSubtaskRemovedBeforeAMidwayFailure(t *testing.T) {
	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	s, err := a.Create("Story", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	ref := map[string]string{s.Task.ID: render.Ref(s.Task)}
	for _, title := range []string{"First", "Second"} {
		c, err := a.Create(title, s.Task.ID, "", "")
		if err != nil {
			t.Fatal(err)
		}
		ref[c.Task.ID] = render.Ref(c.Task)
	}
	full := errors.New("tasker: disk full")
	var calls []string
	a.SetRemoveForTest(func(id string, next func(string) error) error {
		calls = append(calls, id)
		if len(calls) == 2 {
			return full
		}
		return next(id)
	})

	var out, errOut bytes.Buffer
	e := &env{dir: dir, stdout: &out, stderr: &errOut, colorMode: "never"}
	if _, err := runDelete(e, a, []string{render.Ref(s.Task)}, true); !errors.Is(err, full) {
		t.Fatalf("err = %v, want %v", err, full)
	}
	if len(calls) != 2 || calls[0] == s.Task.ID || calls[1] == s.Task.ID {
		t.Fatalf("removal calls = %v, want the two subtasks", calls)
	}
	gone, failed := calls[0], calls[1]
	if want := "Task " + ref[gone] + " deleted\n"; !strings.Contains(out.String(), want) {
		t.Errorf("output = %q, want it to hold %q", out.String(), want)
	}
	for _, id := range []string{failed, s.Task.ID} {
		if strings.Contains(out.String(), "Task "+ref[id]+" deleted") {
			t.Errorf("%s is reported deleted:\n%s", ref[id], out.String())
		}
		if !testrepo.TaskStored(t, dir, id) {
			t.Errorf("%s is no longer stored", ref[id])
		}
	}
	if testrepo.TaskStored(t, dir, gone) {
		t.Errorf("the first subtask %s is still stored", ref[gone])
	}
}
