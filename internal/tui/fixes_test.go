package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

// Hiding many closed lines above the cursor must not throw it down the tree:
// it lands on the nearest line that survives.
func TestHidingClosedLinesKeepsTheCursorNearItsTask(t *testing.T) {
	id := func(p string, i int) string { return fmt.Sprintf("%s%05d", p, i) + strings.Repeat("0", 33) }
	specs := []taskSpec{{id: id("x", 0), alias: "x00", title: "X", ord: "a"}}
	for i := 1; i <= 8; i++ {
		specs = append(specs, taskSpec{id: id("x", i), alias: fmt.Sprintf("x%02d", i), title: "done", parent: id("x", 0), ord: string(rune('a' + i)), status: task.StatusDone})
	}
	specs = append(specs,
		taskSpec{id: id("y", 0), alias: "y01", title: "Y", ord: "b"},
		taskSpec{id: id("y", 2), alias: "y02", title: "closed", parent: id("y", 0), ord: "a", status: task.StatusDone},
		taskSpec{id: id("y", 3), alias: "y03", title: "open", parent: id("y", 0), ord: "b"},
		taskSpec{id: id("z", 0), alias: "z01", title: "Z", ord: "c"},
		taskSpec{id: id("w", 0), alias: "w01", title: "W", ord: "d"},
		taskSpec{id: id("v", 0), alias: "v01", title: "V", ord: "e"},
	)
	m := sized(New(source(board(t, specs...)), Options{}), 80, 30)
	send(m, "a")
	cursorTo(t, m, id("y", 2), "")
	send(m, "a")
	if got := m.cursorLine().TaskID; got != id("y", 3) && got != id("y", 0) {
		t.Errorf("cursor on %q, want y01 or y03 beside the hidden y02", got)
	}
}

func TestStatusErrorIsOneLineWithoutEscapes(t *testing.T) {
	src := watched(standardBoard(t))
	src.err = errors.New("tasker: first part\nsecond\x1b[31mpart")
	m := sized(New(src, Options{}), 80, 10)
	m.Update(changedMsg{})
	s := m.screen()
	if n := len(strings.Split(s, "\n")); n != 10 {
		t.Errorf("screen has %d lines, want 10", n)
	}
	if strings.Contains(s, "\x1b[31m") {
		t.Error("the error's escape sequence reached the screen")
	}
	if !strings.Contains(statusLine(m), "first part; second") {
		t.Errorf("status bar = %q", statusLine(m))
	}
}

func TestPanelKeepsTabsAsSpace(t *testing.T) {
	specs := standardSpecs()
	specs[2].desc = "alpha\tbravo"
	m := sized(New(source(board(t, specs...)), Options{}), 100, 20)
	cursorTo(t, m, idAD7, "")
	send(m, "tab")
	if p := panelText(m); !strings.Contains(p, "alpha ") || strings.Contains(p, "alphabravo") {
		t.Errorf("tab lost in the panel:\n%s", p)
	}
}
