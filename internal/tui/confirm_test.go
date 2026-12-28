package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// again presses k once the open question takes it for an answer.
func again(m *Model, k string) tea.Cmd {
	at := m.now().Add(confirmDelay)
	m.now = func() time.Time { return at }
	return send(m, k)
}

// questionModel is a model over the standard board with a clock the test
// moves, and the cursor on ae2, which has one open subtask.
func questionModel(t *testing.T, o Options) (m *Model, src *fakeSource, after func(time.Duration)) {
	t.Helper()
	src = source(standardBoard(t))
	m = sized(New(src, o), 80, 14)
	at := time.Unix(1000, 0)
	m.now = func() time.Time { return at }
	cursorTo(t, m, idAE2, "")
	return m, src, func(d time.Duration) { at = at.Add(d) }
}

const ms = time.Millisecond

func TestQuestionRow(t *testing.T) {
	t.Parallel()
	for key, want := range map[string]string{
		"d": "[DONE]  1 unfinished subtask too?  d again  esc cancel",
		"x": "[CANCEL]  1 unfinished subtask too?  x again  esc cancel",
		"S": "[REVIEW]  1 open subtask too?  S again  esc cancel",
	} {
		m, src, _ := questionModel(t, Options{})
		send(m, key)
		if got := statusRow(m); got != want {
			t.Errorf("%s: status row = %q, want %q", key, got, want)
		}
		wantCalls(t, src)
	}
}

func TestQuestionTakesTheSameKeyOnceItWaited(t *testing.T) {
	t.Parallel()
	const done = "SetStatuses [" + idAE2 + "] done force=true"

	t.Run("a double press", func(t *testing.T) {
		t.Parallel()
		m, src, after := questionModel(t, Options{})
		send(m, "d")
		after(confirmDelay - ms)
		send(m, "d")
		if m.mode != modeConfirm {
			t.Fatalf("mode = %v, want the question open", m.mode)
		}
		// The early press starts the wait again.
		after(confirmDelay - ms)
		send(m, "d")
		wantCalls(t, src)
		after(confirmDelay)
		send(m, "d")
		wantCalls(t, src, done)
		if m.mode != modeNormal {
			t.Errorf("mode = %v after the answer", m.mode)
		}
	})
	t.Run("a held key", func(t *testing.T) {
		t.Parallel()
		m, src, after := questionModel(t, Options{})
		for range 100 {
			send(m, "d")
			after(30 * ms)
		}
		wantCalls(t, src)
	})
	t.Run("other keys", func(t *testing.T) {
		t.Parallel()
		m, src, after := questionModel(t, Options{})
		send(m, "d")
		after(time.Minute)
		for _, k := range []string{"y", "n", "q", "x", "enter", "space", "down"} {
			if cmd := send(m, k); cmd != nil || m.mode != modeConfirm {
				t.Errorf("%s: cmd = %v, mode = %v, want nothing to happen", k, cmd != nil, m.mode)
			}
		}
		wantCalls(t, src)
		send(m, "d")
		wantCalls(t, src, done)
	})
	t.Run("esc", func(t *testing.T) {
		t.Parallel()
		m, src, _ := questionModel(t, Options{})
		send(m, "d", "esc")
		if m.mode != modeNormal {
			t.Errorf("mode = %v after esc", m.mode)
		}
		wantCalls(t, src)
	})
	t.Run("ctrl+c", func(t *testing.T) {
		t.Parallel()
		m, src, _ := questionModel(t, Options{})
		send(m, "d", "ctrl+c")
		if !m.quitting {
			t.Error("ctrl+c did not quit")
		}
		wantCalls(t, src)
	})
}

// The key is dimmed until it answers, and the model wakes up to undim it.
func TestQuestionDimsItsKeyWhileItWaits(t *testing.T) {
	t.Parallel()
	st := render.NewStyles(true)
	dimmed, ready := st.Count("d again"), st.Command("d")+" again"
	m, _, after := questionModel(t, Options{Color: true})
	wantHint := func(when, want string) {
		t.Helper()
		if row := m.statusBar(); !strings.Contains(row, want) {
			t.Errorf("%s: status row = %q, want %q in it", when, row, want)
		}
	}
	if cmd := send(m, "d"); cmd == nil {
		t.Error("nothing wakes the model up after the question")
	}
	wantHint("asked", dimmed)
	after(confirmDelay)
	wantHint("waited", ready)
	after(-ms)
	if cmd := send(m, "d"); cmd == nil {
		t.Error("nothing wakes the model up after an early press")
	}
	wantHint("pressed early", dimmed)
}

// rowsWith is the tree's rows by task, as drawn.
func rowsWith(m *Model) map[string]string {
	out := map[string]string{}
	for _, l := range m.lines {
		if l.TaskID != "" {
			out[l.TaskID] = strings.TrimSpace(ansi.Strip(l.Text))
		}
	}
	return out
}

func TestQuestionShowsWhatWouldChange(t *testing.T) {
	t.Parallel()
	for key, want := range map[string]string{"d": "[x] ", "x": "[x] ", "S": "[~] **review** "} {
		m, src, _ := questionModel(t, Options{})
		before := rowsWith(m)
		send(m, key)
		asked := rowsWith(m)
		for id, row := range asked {
			changes := id == idAE2 || id == idAF9
			if changes && !strings.Contains(row, want) {
				t.Errorf("%s: row = %q, want %q in it", key, row, want)
			}
			if !changes && row != before[id] {
				t.Errorf("%s: row = %q, want it as before: %q", key, row, before[id])
			}
		}
		if len(asked) != len(before) {
			t.Errorf("%s: %d rows, want the %d from before", key, len(asked), len(before))
		}
		if got := m.cursorLine().TaskID; got != idAE2 {
			t.Errorf("%s: the cursor is on %s", key, got)
		}
		wantCalls(t, src)

		send(m, "esc")
		for id, row := range rowsWith(m) {
			if row != before[id] {
				t.Errorf("%s, esc: row = %q, want %q", key, row, before[id])
			}
		}
	}
}

// The question follows the board: a subtask finished meanwhile is not counted.
func TestQuestionFollowsTheBoard(t *testing.T) {
	t.Parallel()
	with := func(af9 task.Status) *task.Board {
		specs := standardSpecs()
		for i := range specs {
			if specs[i].id == idAF9 {
				specs[i].status = af9
			}
		}
		return board(t, specs...)
	}
	src := watched(with(task.StatusInProgress), with(task.StatusDone), with(task.StatusInReview))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAE2, "")
	send(m, "x")
	m.Update(changedMsg{})
	if got, want := statusRow(m), "[CANCEL]  no unfinished subtasks left  x again  esc cancel"; got != want {
		t.Errorf("status row = %q, want %q", got, want)
	}
	m.Update(changedMsg{})
	if got, want := statusRow(m), "[CANCEL]  1 unfinished subtask too?  x again  esc cancel"; got != want {
		t.Errorf("status row = %q, want %q", got, want)
	}
	if !slices.ContainsFunc(m.lines, func(l render.Line) bool { return l.TaskID == idAF9 }) {
		t.Error("the subtask's row is gone")
	}
}
