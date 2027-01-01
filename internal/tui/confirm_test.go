package tui

import (
	"reflect"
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

// One press too many, or a key still held, must not act on the answer's result.
func TestTheAnswerSwallowsMorePressesOfItsKey(t *testing.T) {
	t.Parallel()
	const done = "SetStatuses [" + idAE2 + "] done force=true"
	m, src, after := questionModel(t, Options{})
	send(m, "d")
	after(confirmDelay)
	send(m, "d")
	said := statusRow(m)
	for range 100 {
		after(30 * ms)
		send(m, "d")
	}
	wantCalls(t, src, done)
	if got := statusRow(m); got != said {
		t.Errorf("status row = %q, want it to stay %q", got, said)
	}

	after(confirmDelay)
	send(m, "d")
	if m.mode != modeConfirm {
		t.Error("the key does nothing after it rested")
	}
}

func TestAnotherKeyEndsTheRestOfTheAnswersKey(t *testing.T) {
	t.Parallel()
	m, src, after := questionModel(t, Options{})
	send(m, "d")
	after(confirmDelay)
	send(m, "d", "k", "d")
	if len(src.calls) == 1 && m.mode != modeConfirm {
		t.Error("d does nothing on another row")
	}
}

// A task that leaves the tree takes its question along, and the key that was
// to answer does not act on the row the cursor went to.
func TestQuestionClosesWhenItsTaskLeavesTheTree(t *testing.T) {
	t.Parallel()
	without := func(edit func([]taskSpec) []taskSpec) *task.Board { return board(t, edit(standardSpecs())...) }
	for name, next := range map[string]*task.Board{
		"deleted": without(func(s []taskSpec) []taskSpec {
			return slices.DeleteFunc(s, func(s taskSpec) bool { return s.id == idAE2 || s.id == idAF9 })
		}),
		"in a folded category": without(func(s []taskSpec) []taskSpec {
			for i := range s {
				if s[i].id == idAB1 {
					s[i].cat = "tooling"
				}
			}
			return s
		}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := watched(standardBoard(t), next)
			m := sized(New(src, Options{}), 80, 14)
			at := time.Unix(1000, 0)
			m.now = func() time.Time { return at }
			m.fold("legacy:tooling", true)
			cursorTo(t, m, idAE2, "")
			send(m, "d")
			m.Update(changedMsg{})
			if m.mode != modeNormal || m.question != nil {
				t.Fatalf("mode = %v, want the question closed", m.mode)
			}
			if got := statusRow(m); !strings.Contains(got, questionGone) {
				t.Errorf("status row = %q, want %q in it", got, questionGone)
			}
			send(m, "d")
			wantCalls(t, src)
			if m.mode != modeNormal {
				t.Error("the answer asked about another row")
			}
		})
	}
}

// The keys are the only hint of how to answer, so a narrow window shortens the
// text before them.
func TestQuestionKeepsItsKeysInANarrowWindow(t *testing.T) {
	t.Parallel()
	const keys = "  d again  esc cancel"
	for w, want := range map[int]string{
		54: "[DONE]  1 unfinished subtask too?" + keys,
		53: "[DONE]  1 unfinished subtask to…" + keys,
		32: "[DONE]  1 …" + keys,
		29: "[DONE]" + keys,
		26: "d again  esc cancel",
		19: "d again  esc cancel",
		12: "d again  es…",
	} {
		m, _, _ := questionModel(t, Options{})
		sized(m, w, 14)
		send(m, "d")
		if got := ansi.Strip(m.questionBar(w)); got != want {
			t.Errorf("%d cells: %q, want %q", w, got, want)
		}
	}
}

// The tree cannot show what would change in a row the filter hides, so the
// question says that there are such rows.
func TestQuestionCountsTheSubtasksAFilterHides(t *testing.T) {
	t.Parallel()
	specs := append(standardSpecs(), taskSpec{id: "hidden1", alias: "hh1", title: "Out of sight", parent: idAE2, ord: "x"})
	for _, tt := range []struct{ filter, want string }{
		{"", "[DONE]  2 unfinished subtasks too?  d again  esc cancel"},
		{"revoke", "[DONE]  2 unfinished subtasks too, 1 hidden?  d again  esc cancel"},
	} {
		m := sized(New(source(board(t, specs...)), Options{}), 100, 20)
		if tt.filter != "" {
			send(m, "/")
			typeText(m, tt.filter)
			send(m, "enter")
		}
		cursorTo(t, m, idAE2, "")
		send(m, "d")
		if got := statusRow(m); got != tt.want {
			t.Errorf("filter %q: status row = %q, want %q", tt.filter, got, tt.want)
		}
	}
}

// A question that says something else has not been read yet, so its key waits
// again.
func TestAChangedQuestionWaitsAgain(t *testing.T) {
	t.Parallel()
	more := append(standardSpecs(), taskSpec{id: "more1", alias: "mo1", title: "One more", parent: idAE2, ord: "x"})
	src := watched(standardBoard(t), board(t, more...), board(t, more...))
	m := sized(New(src, Options{}), 80, 14)
	at := time.Unix(1000, 0)
	m.now = func() time.Time { return at }
	cursorTo(t, m, idAE2, "")
	send(m, "d")
	at = at.Add(confirmDelay)
	m.Update(changedMsg{})
	send(m, "d")
	wantCalls(t, src)
	if got, want := statusRow(m), "[DONE]  2 unfinished subtasks too?  d again  esc cancel"; got != want {
		t.Errorf("status row = %q, want %q", got, want)
	}
	// The same question on a changed board does not start over.
	at = at.Add(confirmDelay)
	m.Update(changedMsg{})
	send(m, "d")
	wantCalls(t, src, "SetStatuses ["+idAE2+"] done force=true")
}

// A subtask that arrives after the question was last drawn is not closed with
// the others: the question is asked again.
func TestAnAnswerCoversOnlyTheSubtasksShown(t *testing.T) {
	t.Parallel()
	m, src, after := questionModel(t, Options{})
	// As many as before: the one shown is done, and another is there.
	src.arrived = board(t, specsWith(map[string]task.Status{idAF9: task.StatusDone},
		taskSpec{id: "more1", alias: "mo1", title: "One more", parent: idAE2, ord: "x"})...)
	send(m, "d")
	after(confirmDelay)
	send(m, "d")
	wantCalls(t, src)
	if got, want := statusRow(m), "[DONE]  1 unfinished subtask too?  d again  esc cancel"; got != want {
		t.Errorf("status row = %q, want %q", got, want)
	}
	send(m, "d") // too early for the new question
	wantCalls(t, src)
	after(confirmDelay)
	send(m, "d")
	wantCalls(t, src, "SetStatuses ["+idAE2+"] done force=true")
	if want := [][]string{{idAF9}, {"more1"}}; !reflect.DeepEqual(src.shown, want) {
		t.Errorf("shown = %v, want %v", src.shown, want)
	}
}

// A question whose number stays while the subtasks differ waits again too.
func TestAQuestionAboutOtherSubtasksWaitsAgain(t *testing.T) {
	t.Parallel()
	other := board(t, specsWith(map[string]task.Status{idAF9: task.StatusDone},
		taskSpec{id: "more1", alias: "mo1", title: "One more", parent: idAE2, ord: "x"})...)
	src := watched(standardBoard(t), other)
	m := sized(New(src, Options{}), 80, 14)
	at := time.Unix(1000, 0)
	m.now = func() time.Time { return at }
	cursorTo(t, m, idAE2, "")
	send(m, "d")
	at = at.Add(confirmDelay)
	m.Update(changedMsg{})
	send(m, "d")
	wantCalls(t, src)
}

// dimBox is a status box as a question previews it: gray, whatever the
// status.
func dimBox(text string) string { return "\x1b[2m" + text + "\x1b[22m" }

// While a question is open only the box of a row it would change is new, and
// dim: the title stays as the task's real status draws it.
func TestQuestionDimsTheBoxesItWouldChange(t *testing.T) {
	t.Parallel()
	for key, want := range map[string]string{
		"d": dimBox("[x]") + " ",
		"x": dimBox("[x]") + " ",
		"S": dimBox("[~] **review**") + " ",
	} {
		m, _, _ := questionModel(t, Options{Color: true})
		send(m, key)
		seen := 0
		for _, l := range m.lines {
			if l.TaskID != idAE2 && l.TaskID != idAF9 {
				if strings.Contains(l.Text, "\x1b[2m[") {
					t.Errorf("%s: %q is dimmed", key, l.Text)
				}
				continue
			}
			seen++
			title := m.src.Board().Tasks[l.TaskID].Title
			if !strings.Contains(l.Text, want+title) {
				t.Errorf("%s: row = %q, want %q in it", key, l.Text, want+title)
			}
		}
		if seen != 2 {
			t.Errorf("%s: %d affected rows, want 2", key, seen)
		}
	}
}

func TestQuestionDimsTheBoxesWithoutColour(t *testing.T) {
	t.Parallel()
	m, _, _ := questionModel(t, Options{})
	send(m, "d")
	for _, l := range m.lines {
		if l.TaskID == idAF9 && !strings.Contains(l.Text, dimBox("[x]")) {
			t.Errorf("row = %q, want a dim box", l.Text)
		}
	}
}

// The bar of the cursor row goes on through the box, which is gray in it with
// colour on.
func TestQuestionKeepsTheBoxInTheCursorRow(t *testing.T) {
	t.Parallel()
	for _, color := range []bool{false, true} {
		for _, width := range []int{80, 14, 11, 5} {
			m, _, _ := questionModel(t, Options{Color: color})
			sized(m, width, 14)
			before := ansi.Strip(m.treeLines(width)[m.cursor-m.top])
			send(m, "d")
			row := m.treeLines(width)[m.cursor-m.top]
			if got := ansi.StringWidth(row); got != width-1 || ansi.StringWidth(before) != got {
				t.Errorf("width %d: the row is %d cells: %q", width, got, row)
			}
			if width < 80 {
				continue
			}
			if !strings.HasPrefix(row, reverseOn) || strings.Index(row, reverseOff) != len(row)-len(reverseOff) {
				t.Errorf("row = %q, want one bar without a gap", row)
			}
			box := "[x]"
			if color {
				box = "\x1b[48;5;244m[x]\x1b[49m"
			}
			if !strings.Contains(row, ": "+box+" ") || strings.Contains(row, "\x1b[2m") {
				t.Errorf("row = %q, want %q in it and nothing faint", row, box)
			}
		}
	}
}

// A marked task that has the status already is not changed, so its box is not
// dimmed.
func TestQuestionLeavesATaskThatHasTheStatus(t *testing.T) {
	t.Parallel()
	specs := standardSpecs()
	for i := range specs {
		if specs[i].id == idZZ1 {
			specs[i].status = task.StatusInReview
		}
	}
	m := sized(New(source(board(t, specs...)), Options{Color: true}), 80, 14)
	cursorTo(t, m, idZZ1, "")
	before := m.cursorLine().Text
	send(m, "space")
	cursorTo(t, m, idAE2, "")
	send(m, "space", "S")
	if m.mode != modeConfirm {
		t.Fatal("no question")
	}
	for _, l := range m.lines {
		if l.TaskID == idZZ1 && l.Text != before {
			t.Errorf("row = %q, want it as before: %q", l.Text, before)
		}
	}
}

// A parent that a filter draws dimmed is drawn like any other row while the
// question would change it: its box is gray, so it is the row that stands out.
func TestQuestionLightsTheDimmedParentsItWouldChange(t *testing.T) {
	t.Parallel()
	for _, color := range []bool{false, true} {
		m, _, _ := questionModel(t, Options{Color: color})
		send(m, "d")
		want := m.lines[m.lineOf(idAE2)].Text
		send(m, "esc", "/")
		send(m, strings.Split(m.src.Board().Tasks[idAF9].Title, "")...)
		send(m, "enter")
		cursorTo(t, m, idAE2, "")
		dimmed := m.lines[m.lineOf(idAE2)]
		if !dimmed.Dim {
			t.Fatal("the parent is not dimmed by the filter")
		}
		send(m, "d")
		if l := m.lines[m.lineOf(idAE2)]; l.Text != want || !l.Dim {
			t.Errorf("color %v: row = %q, dim %v, want %q, still no match", color, l.Text, l.Dim, want)
		}
		if color && !strings.HasPrefix(m.lines[m.lineOf(idAB1)].Text, "\x1b[2m") {
			t.Errorf("row = %q, want a parent it leaves alone dimmed", m.lines[m.lineOf(idAB1)].Text)
		}
		send(m, "esc")
		if l := m.lines[m.lineOf(idAE2)]; l.Text != dimmed.Text {
			t.Errorf("color %v: after esc the row is %q, want %q", color, l.Text, dimmed.Text)
		}
	}
}
