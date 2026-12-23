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
	t.Parallel()

	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()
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
	t.Parallel()

	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()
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

// d8: a forced delete of two stories that fails part-way through the second
// draws that story with what is left under it: its subtasks went in part,
// and nothing else would show what stayed.
func TestMoveDeleteFailedStoryIsDrawn(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()
	create := func(title, parent string) string {
		c, err := a.Create(title, parent, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return c.Task.ID
	}
	first := create("Story A", "")
	second := create("Story B", "")
	goneChild := create("Gone child", second)
	keptChild := create("Kept child", second)
	refA := render.Ref(a.Board().Tasks[first])
	refB := render.Ref(a.Board().Tasks[second])
	full := errors.New("tasker: disk full")
	inB := 0
	a.SetRemoveForTest(func(id string, next func(string) error) error {
		if id != first {
			inB++
			if inB == 2 {
				return full
			}
		}
		return next(id)
	})

	var out, errOut bytes.Buffer
	e := &env{dir: dir, stdout: &out, stderr: &errOut, colorMode: "never"}
	if _, err := runDelete(e, a, []string{refA, refB}, true); !errors.Is(err, full) {
		t.Fatalf("err = %v, want %v", err, full)
	}
	// Context draws the story folded: what is left shows as its count.
	for _, want := range []string{"Story B", "(+1 subtask)"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "Story A") {
		t.Errorf("Story A is drawn though it went:\n%s", out.String())
	}
	// The survivor is drawn as what is left, not headlined as deleted: the
	// headlines name Story A and the child that went, and nobody else.
	var survivor string
	for _, id := range []string{goneChild, keptChild} {
		if task, ok := a.Board().Tasks[id]; ok {
			survivor = "Task " + task.Alias + " "
		}
	}
	if survivor == "" {
		t.Fatal("neither child of Story B is left")
	}
	for _, line := range strings.Split(out.String(), "\n") {
		if strings.HasSuffix(line, " deleted") && strings.Contains(line, survivor) {
			t.Errorf("the surviving child is headlined as deleted: %q", line)
		}
	}
	if got := strings.Count(out.String(), " deleted\n"); got != 2 {
		t.Errorf("%d deleted headlines, want 2 (Story A and one child):\n%s", got, out.String())
	}
}
