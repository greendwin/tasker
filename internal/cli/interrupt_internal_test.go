package cli

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/testrepo"
)

// boardSubjects are the subjects of the board's commits, newest first.
func boardSubjects(t *testing.T, dir string) []string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "log", "--format=%s", "refs/tasker/data").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(out)), "\n")
}

// interruptible opens a board of one task and returns its env, its app, the
// task's id and send, which delivers a signal as the OS would. An exit from
// under the command fails the test.
func interruptible(t *testing.T) (e *env, a *app.App, id string, send func(os.Signal)) {
	t.Helper()
	send, restore := interrupt.FakeForTest(func(code int) { t.Errorf("exit(%d) from under the command", code) })
	t.Cleanup(restore)
	dir := testrepo.New(t)
	e = &env{dir: dir, stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}, colorMode: "never"}
	a, err := e.open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	c, err := a.Create("first", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	return e, a, c.Task.ID, send
}

// A signal between two writes of a command lets both land and be squashed;
// the command then ends with the signal's status.
func TestSignalLetsTheWholeCommandFinish(t *testing.T) {
	for _, c := range []struct {
		sig  os.Signal
		code int
	}{{os.Interrupt, 130}, {syscall.SIGTERM, 143}} {
		t.Run(c.sig.String(), func(t *testing.T) {
			e, a, id, send := interruptible(t)
			before := len(boardSubjects(t, e.dir))
			title, desc := "renamed", "described"
			err := e.command(a, func() (render.Summary, error) {
				if _, err := a.Edit(id, &title, nil); err != nil {
					return render.Summary{}, err
				}
				send(c.sig)
				_, err := a.Edit(id, nil, &desc)
				return render.Summary{Verb: "both"}, err
			})
			var st *exitStatusError
			if !errors.As(err, &st) || st.code != c.code || err.Error() != "tasker: interrupted after the write finished" {
				t.Errorf("command = %v, want the interrupt with status %d", err, c.code)
			}
			if got := a.Board().Tasks[id]; got.Title != title || got.Description != desc {
				t.Errorf("task = %q, %q; want both edits", got.Title, got.Description)
			}
			if got := boardSubjects(t, e.dir); len(got) != before+1 || got[0] != "tasker: both" {
				t.Errorf("board commits = %q, want one more, the squash", got)
			}
			if interrupt.Held() {
				t.Error("a hold is still open after the command")
			}
		})
	}
}

// A command that fails after the signal says why, and still ends with the
// signal's status.
func TestSignalDoesNotHideTheCommandsError(t *testing.T) {
	e, a, id, send := interruptible(t)
	failed := errors.New("tasker: no such thing")
	title := "renamed"
	err := e.command(a, func() (render.Summary, error) {
		if _, err := a.Edit(id, &title, nil); err != nil {
			return render.Summary{}, err
		}
		send(os.Interrupt)
		return render.Summary{}, failed
	})
	var st *exitStatusError
	if !errors.As(err, &st) || st.code != 130 || !errors.Is(err, failed) {
		t.Errorf("command = %v, want the failure with status 130", err)
	}
}

// new -e lets go of the signals while the editor is open, and holds them
// again for the write that follows.
func TestSignalsAreNotHeldInTheEditor(t *testing.T) {
	e, a, _, _ := interruptible(t)
	opened := false
	StubEditor(t, true, func(_, text string) (string, error) {
		opened = true
		if interrupt.Held() {
			t.Error("the signals are held while the editor is open")
		}
		return "edited\n", nil
	})
	before := len(boardSubjects(t, e.dir))
	err := e.command(a, func() (render.Summary, error) {
		c, err := a.Create("second", "", "", "")
		if err != nil {
			return render.Summary{}, err
		}
		err = editCreated(e, a, c.Task.ID)
		if !interrupt.Held() {
			t.Error("the signals are not held after the edit")
		}
		return render.Summary{Verb: "new"}, err
	})
	if err != nil || !opened {
		t.Fatalf("command = %v, editor opened %v", err, opened)
	}
	if got := boardSubjects(t, e.dir); len(got) != before+1 {
		t.Errorf("board commits = %q, want one more", got)
	}
}

// A signal that came before the editor opens keeps it closed: the task made
// is kept as it is and the command ends.
func TestSignalBeforeTheEditorKeepsItClosed(t *testing.T) {
	e, a, _, send := interruptible(t)
	StubEditor(t, true, func(_, text string) (string, error) {
		t.Error("the editor opened after the signal")
		return text, nil
	})
	err := e.command(a, func() (render.Summary, error) {
		c, err := a.Create("second", "", "", "")
		if err != nil {
			return render.Summary{}, err
		}
		send(os.Interrupt)
		return render.Summary{Verb: "new"}, editCreated(e, a, c.Task.ID)
	})
	var st *exitStatusError
	if !errors.As(err, &st) || st.code != 130 {
		t.Errorf("command = %v, want the interrupt with status 130", err)
	}
	if got := boardSubjects(t, e.dir); got[0] != "tasker: new" {
		t.Errorf("board commits = %q, want the squash on top", got)
	}
}
