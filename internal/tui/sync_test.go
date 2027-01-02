package tui

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/task"
)

// syncRig is a model with a clock the test moves and a sync and a count it
// answers itself: the commands are never run, their messages are sent by hand.
type syncRig struct {
	*Model
	src    *fakeSource
	at     time.Time
	counts int
}

func newSyncRig(t *testing.T) *syncRig {
	t.Helper()
	r := &syncRig{src: source(standardBoard(t)), at: time.Unix(1000, 0)}
	r.Model = sized(New(r.src, Options{
		Sync:     func() SyncResult { return SyncResult{Text: "ran"} },
		Unsynced: func() (string, int) { r.counts++; return "origin", 3 },
	}), 120, 12)
	r.now = func() time.Time { return r.at }
	return r
}

// right is the bar's right-hand text, without a spinner.
func (r *syncRig) right() string {
	s := strings.TrimRight(statusLine(r.Model), " ")
	if i := strings.LastIndex(s, "  "); i >= 0 {
		s = s[i+2:]
	}
	return strings.TrimPrefix(s, spinnerAt(0)+" ")
}

func (r *syncRig) finish(res SyncResult) { r.Update(syncedMsg{res}) }

func (r *syncRig) wantRight(t *testing.T, want string) {
	t.Helper()
	if got := r.right(); got != want {
		t.Errorf("right side = %q, want %q", got, want)
	}
}

func (r *syncRig) wantNoResult(t *testing.T, text string) {
	t.Helper()
	if s := statusLine(r.Model); strings.Contains(s, text) {
		t.Errorf("bar = %q, want no %q yet", s, text)
	}
}

func TestF5SyncsAndShowsTheResult(t *testing.T) {
	t.Parallel()
	r := newSyncRig(t)
	cmd := send(r.Model, "f5")
	if cmd == nil {
		t.Fatal("F5 started nothing")
	}
	r.wantRight(t, "syncing…")
	r.Update(unsyncedMsg{"origin", 3})
	r.wantRight(t, "syncing with origin…")

	r.Update(cmd())
	r.wantRight(t, "ran")

	r.at = r.at.Add(resultStays)
	send(r.Model, "f5")
	r.finish(SyncResult{Text: "a\nb\x1b[31m", Warn: true})
	r.wantRight(t, "a; b[31m")
	r.opts.Color = true
	if got, _ := r.statusRight(); got != r.styles().Warn("a; b[31m") {
		t.Errorf("right side = %q, want the warn style", got)
	}
}

func TestF5WithoutSyncDoesNothing(t *testing.T) {
	t.Parallel()
	m := sized(New(source(standardBoard(t)), Options{}), 120, 12)
	if cmd := send(m, "f5"); cmd != nil || strings.Contains(statusLine(m), "syncing") {
		t.Errorf("F5 acted without Options.Sync: %q", statusLine(m))
	}
}

func TestF5DuringASync(t *testing.T) {
	t.Parallel()
	r := newSyncRig(t)
	send(r.Model, "f5")
	if cmd := send(r.Model, "f5"); cmd != nil {
		t.Error("the second F5 started something")
	}
	r.wantRight(t, "already syncing")
	send(r.Model, "down")
	r.wantRight(t, "syncing…")
}

func TestSyncResultStaysTwoSeconds(t *testing.T) {
	t.Parallel()
	r := newSyncRig(t)
	send(r.Model, "f5")
	r.finish(SyncResult{Text: "synced"})
	r.at = r.at.Add(1900 * time.Millisecond)
	send(r.Model, "down")
	r.wantRight(t, "synced")
	r.at = r.at.Add(100 * time.Millisecond)
	shiftDown(r.Model)
	shiftUp(r.Model)
	r.wantRight(t, "synced")
	send(r.Model, "down")
	r.wantNoResult(t, "synced")
}

func TestSyncResultWaits(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ open, close string }{
		"prompt":   {"L", "esc"},
		"question": {"d", "esc"},
		"edit":     {"e", "esc"},
		"move":     {"m", "esc"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newSyncRig(t)
			cursorTo(t, r.Model, idAB1, "")
			send(r.Model, "f5", c.open)
			if r.mode == modeNormal {
				t.Fatalf("%s opened nothing", c.open)
			}
			r.finish(SyncResult{Text: "synced"})
			r.wantNoResult(t, "synced")
			r.at = r.at.Add(time.Minute)
			send(r.Model, c.close)
			if r.mode != modeNormal {
				t.Fatalf("%s did not close the mode", c.close)
			}
			r.wantRight(t, "synced")
			send(r.Model, "down")
			r.wantRight(t, "synced")
			r.at = r.at.Add(resultStays)
			send(r.Model, "down")
			r.wantNoResult(t, "synced")
		})
	}
	t.Run("message", func(t *testing.T) {
		t.Parallel()
		r := newSyncRig(t)
		send(r.Model, "f5", "f5")
		r.finish(SyncResult{Text: "synced"})
		r.wantRight(t, "already syncing")
		r.at = r.at.Add(time.Minute)
		send(r.Model, "down")
		r.wantRight(t, "synced")
	})
}

// A result already on the bar is hidden by a prompt, not used up by its keys.
func TestSyncResultSurvivesAPrompt(t *testing.T) {
	t.Parallel()
	r := newSyncRig(t)
	cursorTo(t, r.Model, idAB1, "")
	send(r.Model, "f5")
	r.finish(SyncResult{Text: "synced"})
	send(r.Model, "L")
	r.at = r.at.Add(time.Minute)
	send(r.Model, "esc")
	r.wantRight(t, "synced")
}

func TestF5ReplacesAnOldResult(t *testing.T) {
	t.Parallel()
	r := newSyncRig(t)
	send(r.Model, "f5")
	r.finish(SyncResult{Text: "old"})
	r.at = r.at.Add(resultStays)
	send(r.Model, "f5")
	r.wantRight(t, "syncing…")
}

func TestKeysWorkWhileSyncing(t *testing.T) {
	t.Parallel()
	r := newSyncRig(t)
	cursorTo(t, r.Model, idCJ5, "")
	send(r.Model, "f5", "s")
	if len(r.src.calls) != 1 || !strings.HasPrefix(r.src.calls[0], "SetStatuses") {
		t.Errorf("calls = %v, want the status write", r.src.calls)
	}
	r.wantRight(t, "syncing…")
}

// drain runs cmd and what it leads to, handing every message to the model.
// The source must have no change signal, whose command would block.
func (r *syncRig) drain(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			r.drain(c)
		}
		return
	}
	_, next := r.Update(msg)
	r.drain(next)
}

func TestUnsyncedCount(t *testing.T) {
	t.Parallel()
	r := newSyncRig(t)
	for i, step := range []struct {
		name string
		do   func() tea.Cmd
	}{
		{"init", r.Init},
		{"reload", func() tea.Cmd { _, cmd := r.Update(changedMsg{}); return cmd }},
		{"write", func() tea.Cmd { cursorTo(t, r.Model, idCJ5, ""); return send(r.Model, "s") }},
		{"sync", func() tea.Cmd { return send(r.Model, "f5") }},
	} {
		r.drain(step.do())
		if r.counts != i+1 {
			t.Errorf("after %s: %d counts, want %d", step.name, r.counts, i+1)
		}
		if step.name != "sync" { // its result is in front
			r.wantRight(t, "3 unsynced")
		}
	}
	r.at = r.at.Add(resultStays)
	send(r.Model, "down")
	r.wantRight(t, "3 unsynced")
	r.Update(unsyncedMsg{"origin", 0})
	if s := statusLine(r.Model); strings.Contains(s, "unsynced") {
		t.Errorf("bar = %q, want no count at 0", s)
	}
}

func TestUnsyncedCountsCollapse(t *testing.T) {
	t.Parallel()
	r := newSyncRig(t)
	first := r.requestCount()
	for range 3 {
		if r.requestCount() != nil {
			t.Fatal("a second count started beside the first")
		}
	}
	r.drain(first)
	if r.counts != 2 {
		t.Errorf("%d counts, want 2", r.counts)
	}
}

func TestSyncHint(t *testing.T) {
	t.Parallel()
	r := newSyncRig(t)
	r.width = 200
	hinted := func() bool { return strings.Contains(statusLine(r.Model), "F5 sync") }
	if hinted() {
		t.Error("F5 is hinted with nothing unsynced")
	}
	r.Update(unsyncedMsg{"origin", 3})
	if !hinted() {
		t.Errorf("F5 is not hinted with 3 unsynced: %q", statusLine(r.Model))
	}
	send(r.Model, "f5")
	if hinted() {
		t.Error("F5 is hinted during a sync")
	}
	r.Update(unsyncedMsg{"origin", 0})
	sized(r.Model, 120, 40)
	send(r.Model, "?")
	if s := strings.Join(plainScreen(r.Model), "\n"); !strings.Contains(s, "sync the board") {
		t.Errorf("the key window lacks F5:\n%s", s)
	}
}

func TestStatusBarOrder(t *testing.T) {
	t.Parallel()
	r := newSyncRig(t)
	b := stubBoard(t, task.Unreadable{ID: "8ff0000000000000000000000000000000000ff0"})
	b.Repairs = make([]task.Repair, 2)
	r.src.boards = []*task.Board{b}
	r.rebuild()
	r.Update(newVersionMsg("0.8.0"))
	r.sync.unsynced, r.sync.running, r.status = 3, true, "reload failed: x"
	r.setStatus("message", false)
	for _, step := range []struct {
		want   string
		remove func()
	}{
		{"message", r.clearMsg},
		{"reload failed: x", func() { r.status = "" }},
		{"syncing…", func() { r.sync.running = false }},
		{"1 cannot be read", func() {
			fine := standardBoard(t)
			fine.Repairs = b.Repairs
			r.src.boards = []*task.Board{fine}
		}},
		{"3 unsynced", func() { r.sync.unsynced = 0 }},
		{"2 repaired for display", func() { r.src.boards = []*task.Board{standardBoard(t)} }},
		{"0.8.0 available", func() {}},
	} {
		if got, _ := r.statusRight(); !strings.Contains(got, step.want) {
			t.Errorf("right side = %q, want %q", got, step.want)
		}
		step.remove()
	}
}

// The newer version is asked for at the start and after each sync.
func TestNewVersionIsAskedFor(t *testing.T) {
	t.Parallel()
	asked := 0
	m := sized(New(source(standardBoard(t)), Options{NewVersion: func() string {
		asked++
		return "0.8.0"
	}}), 120, 12)
	for i, cmd := range []tea.Cmd{m.Init(), m.synced(SyncResult{})} {
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				// The source's change channel never fires; only the answer counts.
				got := make(chan tea.Msg, 1)
				go func() { got <- c() }()
				select {
				case m := <-got:
					if _, ok := m.(newVersionMsg); ok {
						msg = m
					}
				case <-time.After(100 * time.Millisecond):
				}
			}
		}
		if _, ok := msg.(newVersionMsg); !ok || asked != i+1 {
			t.Fatalf("round %d: message %T, asked %d times", i, msg, asked)
		}
		m.Update(msg)
	}
	m.sync.result = nil // it goes before the version
	if s := statusLine(m); !strings.HasSuffix(strings.TrimRight(s, " "), "0.8.0 available") {
		t.Errorf("bar = %q", s)
	}
}

// TestQuitDoesNotWaitForASync: the caller, which can cancel it, does.
func TestQuitDoesNotWaitForASync(t *testing.T) {
	t.Parallel()
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	in, keys := io.Pipe()
	defer keys.Close()
	var buf bytes.Buffer
	p := program(newBackground(source(standardBoard(t)), Options{Sync: func() SyncResult {
		close(started)
		<-release
		return SyncResult{}
	}}), in, &buf, tea.WithWindowSize(80, 10))
	done := make(chan error, 1)
	go func() {
		_, err := p.Run()
		done <- err
	}()
	go func() {
		_, _ = io.WriteString(keys, "\x1b[15~") // F5
		<-started
		_, _ = io.WriteString(keys, "q")
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(5 * time.Second):
		p.Kill()
		t.Fatal("the program did not quit during a sync")
	}
}
