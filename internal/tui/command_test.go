package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

func headerRefOf(t *testing.T, src *fakeSource, id string) string {
	t.Helper()
	return render.HeaderRef(src.Board().Tasks[id])
}

func TestEachWritingActionIsOneCommand(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T) (*Model, *fakeSource)
		keys  []string
		// want is the summary message's subject, built once the board is known.
		want func(t *testing.T, src *fakeSource) string
	}{
		{"start", markedPair, []string{"s"}, func(t *testing.T, src *fakeSource) string {
			return "tasker: start " + headerRefOf(t, src, idCJ5) + " " + headerRefOf(t, src, idZZ1)
		}},
		{"review", markedPair, []string{"r"}, func(t *testing.T, src *fakeSource) string {
			return "tasker: review " + headerRefOf(t, src, idCJ5) + " " + headerRefOf(t, src, idZZ1)
		}},
		{"done", markedPair, []string{"d"}, func(t *testing.T, src *fakeSource) string {
			return "tasker: done " + headerRefOf(t, src, idCJ5) + " " + headerRefOf(t, src, idZZ1)
		}},
		{"cancel", markedPair, []string{"x"}, func(t *testing.T, src *fakeSource) string {
			return "tasker: cancel " + headerRefOf(t, src, idCJ5) + " " + headerRefOf(t, src, idZZ1)
		}},
		{"reset", markedPair, []string{"o"}, func(t *testing.T, src *fakeSource) string {
			return "tasker: reset " + headerRefOf(t, src, idCJ5) + " " + headerRefOf(t, src, idZZ1)
		}},
		{"move under", markedPair, []string{"m", "a", "b", "1", "enter"}, func(t *testing.T, src *fakeSource) string {
			return "tasker: move " + headerRefOf(t, src, idCJ5) + " " + headerRefOf(t, src, idZZ1) + " under " + headerRefOf(t, src, idAB1)
		}},
		{"move to root", markedPair, []string{"m", "enter"}, func(t *testing.T, src *fakeSource) string {
			return "tasker: move " + headerRefOf(t, src, idCJ5) + " " + headerRefOf(t, src, idZZ1) + " root"
		}},
		{"move to category", markedPair, []string{"#", "a", "p", "i", "enter"}, func(t *testing.T, src *fakeSource) string {
			return "tasker: move " + headerRefOf(t, src, idCJ5) + " " + headerRefOf(t, src, idZZ1) + " to api"
		}},
		{"order", cursorOn(idAD7), []string{"J"}, func(t *testing.T, src *fakeSource) string {
			return "tasker: order " + headerRefOf(t, src, idAD7) + " after " + headerRefOf(t, src, idAE2)
		}},
		{"order front", cursorOn(idAE2), []string{"K"}, func(t *testing.T, src *fakeSource) string {
			return "tasker: order " + headerRefOf(t, src, idAE2) + " first"
		}},
		{"new", cursorOn(idAB1), []string{"c", "h", "i", "enter"}, func(t *testing.T, src *fakeSource) string {
			return "tasker: new " + headerRefOf(t, src, idNW1) + ` "New story"`
		}},
		{"new under", cursorOn(idAB1), []string{"C", "h", "i", "enter"}, func(t *testing.T, src *fakeSource) string {
			return "tasker: new " + headerRefOf(t, src, idNW1) + ` "New story" under ` + headerRefOf(t, src, idAB1)
		}},
		{"edit", cursorOn(idCJ5), []string{"e", "!", "enter"}, func(t *testing.T, src *fakeSource) string {
			return "tasker: edit " + headerRefOf(t, src, idCJ5)
		}},
		{"cat new", cursorOn(idCJ5), []string{"N", "x", "enter"}, func(t *testing.T, src *fakeSource) string {
			return "tasker: cat new x"
		}},
		{"cat rename", cursorOn(idCJ5), []string{"up", "e", "enter"}, func(t *testing.T, src *fakeSource) string {
			return "tasker: cat rename tooling tooling"
		}},
		{"cat order", cursorOn(idCJ5), []string{"up", "K"}, func(t *testing.T, src *fakeSource) string {
			return "tasker: order tooling first"
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, src := tt.setup(t)
			send(m, tt.keys...)
			if src.commands != 1 {
				t.Fatalf("commands = %d, want 1 (calls %v)", src.commands, src.calls)
			}
			if len(src.outside) != 0 {
				t.Errorf("source calls outside the command: %v", src.outside)
			}
			subject := firstLine(src.summary.Message())
			if want := tt.want(t, src); subject != want {
				t.Errorf("subject = %q, want %q", subject, want)
			}
		})
	}
}

func firstLine(s string) string {
	for i, r := range s {
		if r == '\n' {
			return s[:i]
		}
	}
	return s
}

// markedPair is the standard board with cj5 and zz1 marked.
func markedPair(t *testing.T) (*Model, *fakeSource) {
	src := newCommandSource(t)
	m := sized(New(src, Options{}), 80, 16)
	cursorTo(t, m, idCJ5, "")
	send(m, "space")
	cursorTo(t, m, idZZ1, "")
	send(m, "space")
	return m, src
}

func cursorOn(id string) func(t *testing.T) (*Model, *fakeSource) {
	return func(t *testing.T) (*Model, *fakeSource) {
		src := newCommandSource(t)
		m := sized(New(src, Options{}), 80, 16)
		cursorTo(t, m, id, "")
		return m, src
	}
}

// newCommandSource is the standard board, then the standard board with a new
// task idNW1, so that a create finds the task it made; Create returns it.
func newCommandSource(t *testing.T) *fakeSource {
	src := afterCreate(t, taskSpec{id: idNW1, alias: "nw1", title: "New story", ord: "z", status: task.StatusPending})
	src.newCategory = &task.Category{ID: "legacy:x", Name: "x"}
	return src
}

func TestWarningShowsInTheStatusBar(t *testing.T) {
	src := newCommandSource(t)
	src.commandWarning = "w"
	m := sized(New(src, Options{}), 80, 16)
	cursorTo(t, m, idZZ1, "")
	send(m, "s")
	if m.msg != "w" {
		t.Errorf("status = %q, want the warning", m.msg)
	}
}

func TestErrorWinsOverWarning(t *testing.T) {
	src := newCommandSource(t)
	src.commandWarning = "w"
	src.writeErr = errors.New("tasker: boom")
	m := sized(New(src, Options{}), 80, 16)
	cursorTo(t, m, idZZ1, "")
	send(m, "s")
	if m.msg == "w" || m.msg == "" {
		t.Errorf("status = %q, want the error", m.msg)
	}
}

func TestMoveSummaryListsPulledBackAncestors(t *testing.T) {
	src := newCommandSource(t)
	src.pulled = []*task.Task{src.Board().Tasks[idAB1]}
	m := sized(New(src, Options{}), 80, 16)
	cursorTo(t, m, idZZ1, "")
	send(m, "m", "a", "e", "2", "enter")
	want := "tasker: move " + headerRefOf(t, src, idZZ1) + " under " + headerRefOf(t, src, idAE2) +
		"\n\npulled back: " + render.TaskLine(src.Board().Tasks[idAB1]) + "\n"
	if got := src.summary.Message(); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func TestNewSummaryListsPulledBackAncestors(t *testing.T) {
	src := newCommandSource(t)
	src.pulled = []*task.Task{src.Board().Tasks[idAB1]}
	m := sized(New(src, Options{}), 80, 16)
	cursorTo(t, m, idAB1, "")
	send(m, "C", "h", "i", "enter")
	body := "\n\npulled back: " + render.TaskLine(src.Board().Tasks[idAB1]) + "\n"
	if got := src.summary.Message(); !strings.HasSuffix(got, body) {
		t.Errorf("message = %q, want it to end with %q", got, body)
	}
}

func TestMoveToACategoryNameIsNamedAsOne(t *testing.T) {
	src := newCommandSource(t)
	m := sized(New(src, Options{}), 80, 16)
	cursorTo(t, m, idZZ1, "")
	send(m, "m", "t", "o", "o", "l", "i", "n", "g", "enter")
	want := "tasker: move " + headerRefOf(t, src, idZZ1) + " to tooling"
	if got := firstLine(src.summary.Message()); got != want {
		t.Errorf("subject = %q, want %q", got, want)
	}
}

func TestFailedCreateReportsPulledBackAncestors(t *testing.T) {
	src := newCommandSource(t)
	src.pulled = []*task.Task{src.Board().Tasks[idAB1]}
	src.writeErr = errors.New("tasker: boom")
	m := sized(New(src, Options{}), 100, 16)
	cursorTo(t, m, idAD7, "")
	send(m, "C", "t", "enter")
	want := "pulled back: " + render.HeaderRef(src.Board().Tasks[idAB1])
	if !strings.Contains(m.msg, "boom") || !strings.Contains(m.msg, want) {
		t.Errorf("status = %q, want the error and %q", m.msg, want)
	}
}

func TestNoticeIsAppendedAfterAWarning(t *testing.T) {
	src := newCommandSource(t)
	src.commandWarning = "w"
	src.reclaimedFrom = &task.Task{ID: idCJ5, Alias: "old"}
	m := sized(New(src, Options{}), 100, 16)
	cursorTo(t, m, idZZ1, "")
	send(m, "c", "t", "enter")
	want := "w · alias nw1 reclaimed from closed " + render.Ref(src.reclaimedFrom)
	if m.msg != want {
		t.Errorf("status = %q, want %q", m.msg, want)
	}
	if !m.msgWarn {
		t.Error("the warning lost its style")
	}
}
