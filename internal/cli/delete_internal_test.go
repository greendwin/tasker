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
	if err := runDelete(e, a, []string{render.Ref(s.Task)}, true); !errors.Is(err, full) {
		t.Fatalf("err = %v, want %v", err, full)
	}
	if want := "Task " + render.Ref(c.Task) + " deleted\n"; !strings.Contains(out.String(), want) {
		t.Errorf("output = %q, want it to hold %q", out.String(), want)
	}
	if strings.Contains(out.String(), "Task "+render.Ref(s.Task)+" deleted") {
		t.Errorf("the story that failed to go is reported deleted:\n%s", out.String())
	}
}
