package tui

import (
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

// closedElsewhere is the standard board with the given tasks done, as after
// another process closed them: they leave the default view.
func closedElsewhere(t *testing.T, ids ...string) *task.Board {
	t.Helper()
	specs := standardSpecs()
	for i := range specs {
		for _, id := range ids {
			if specs[i].id == id {
				specs[i].status = task.StatusDone
			}
		}
	}
	return board(t, specs...)
}

// A task that leaves the view while a prompt is open is not written when the
// prompt is submitted; the other targets still are.
func TestPromptSkipsATargetThatLeftTheView(t *testing.T) {
	src := watched(standardBoard(t), closedElsewhere(t, idCJ5))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idCJ5, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "space", "#")
	m.Update(changedMsg{})
	send(m, "x", "enter")
	wantCalls(t, src, "MoveToCategory "+idZZ1+` "x"`)

	src = watched(standardBoard(t), closedElsewhere(t, idCJ5))
	m = sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idCJ5, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "space", "m")
	m.Update(changedMsg{})
	send(m, "enter")
	wantCalls(t, src, "CheckMove "+idZZ1+" ", "Move "+idZZ1+` ""`)
}

// When every target has left the view, the prompt writes nothing.
func TestPromptWithEveryTargetGoneWritesNothing(t *testing.T) {
	for _, key := range []string{"#", "m", "e"} {
		src := watched(standardBoard(t), closedElsewhere(t, idCJ5))
		m := sized(New(src, Options{}), 80, 12)
		cursorTo(t, m, idCJ5, "")
		send(m, key)
		if m.mode != modePrompt {
			t.Fatalf("%s: no prompt", key)
		}
		m.Update(changedMsg{})
		send(m, "x", "enter")
		if len(src.calls) != 0 {
			t.Errorf("%s: calls = %q", key, src.calls)
		}
	}
}

// The same holds for the confirm that closing open subtasks asks.
func TestConfirmSkipsATargetThatLeftTheView(t *testing.T) {
	src := watched(standardBoard(t), closedElsewhere(t, idAB1, idAD7, idAE2, idAF9))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "space", "d")
	if m.mode != modeConfirm {
		t.Fatal("no confirm")
	}
	m.Update(changedMsg{})
	send(m, "y")
	wantCalls(t, src, "SetStatuses ["+idZZ1+"] done force=true")
}
