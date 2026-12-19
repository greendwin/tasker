package tui

import (
	"slices"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

// deletedElsewhere is the standard board without the given tasks, as after
// another process deleted them: they leave the view. (A closed task keeps
// its row for the session, so closing no longer takes one out.)
func deletedElsewhere(t *testing.T, ids ...string) *task.Board {
	t.Helper()
	var specs []taskSpec
	for _, s := range standardSpecs() {
		if !slices.Contains(ids, s.id) {
			specs = append(specs, s)
		}
	}
	return board(t, specs...)
}

// A task that leaves the view while a prompt is open is not written when the
// prompt is submitted; the other targets still are.
func TestPromptSkipsATargetThatLeftTheView(t *testing.T) {
	src := watched(standardBoard(t), deletedElsewhere(t, idCJ5))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idCJ5, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "space", "#")
	m.Update(changedMsg{})
	send(m, "x", "enter")
	wantCalls(t, src, "MoveToCategory "+idZZ1+` "x"`)

	src = watched(standardBoard(t), deletedElsewhere(t, idCJ5))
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
		src := watched(standardBoard(t), deletedElsewhere(t, idCJ5))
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
	src := watched(standardBoard(t), deletedElsewhere(t, idAB1, idAC3, idAD7, idAE2, idAF9))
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
