package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/task"
)

// slowBackground is a program's model, sized, whose first write hangs until
// release is called. Its patience is over at once.
func slowBackground(t *testing.T, width int) (b *background, src *fakeSource, release func()) {
	t.Helper()
	src = source(standardBoard(t))
	gate := make(chan struct{})
	src.heal = func() { <-gate }
	b = newBackground(src, Options{})
	b.patience = time.Minute
	b.Update(tea.WindowSizeMsg{Width: width, Height: 16})
	cursorTo(t, b.m, idAE2, "")
	b.View() // as the program draws after every update
	b.patience = time.Millisecond
	released := false
	release = func() {
		if !released {
			released = true
			close(gate)
		}
	}
	t.Cleanup(release)
	return b, src, release
}

func typeInto(b *background, keys ...string) {
	for _, k := range keys {
		b.Update(press(k))
	}
}

// settle hands b the messages of its own until nothing runs or waits.
func settle(t *testing.T, b *background) (last tea.Cmd) {
	t.Helper()
	b.patience = time.Minute
	for range 100 {
		switch {
		case b.running != nil:
			u := b.running
			select {
			case <-u.done:
			case <-time.After(5 * time.Second):
				t.Fatal("the update does not end")
			}
			_, last = b.Update(doneMsg{u})
		case b.next:
			_, last = b.Update(nextMsg{})
		default:
			return last
		}
	}
	t.Fatal("never settles")
	return nil
}

func bottom(b *background) string {
	rows := strings.Split(ansi.Strip(b.View().Content), "\n")
	return rows[len(rows)-1]
}

func TestAQuickUpdateShowsNoSpinner(t *testing.T) {
	t.Parallel()
	b := newBackground(source(standardBoard(t)), Options{})
	b.patience = time.Minute
	b.Update(tea.WindowSizeMsg{Width: 80, Height: 16})
	cursorTo(t, b.m, idAE2, "")
	typeInto(b, "s")
	if b.running != nil || strings.Contains(bottom(b), "saving") {
		t.Errorf("running %v, status bar %q", b.running, bottom(b))
	}
}

func TestASlowWriteSpins(t *testing.T) {
	t.Parallel()
	b, src, release := slowBackground(t, 80)
	before := strings.Split(b.View().Content, "\n")
	typeInto(b, "s")
	waitWriting(t, b)
	if got := bottom(b); !strings.HasSuffix(got, "  ⠋ saving…") || ansi.StringWidth(got) != 80 {
		t.Errorf("status bar = %q", got)
	}
	b.Update(spinMsg{b.running})
	if got := bottom(b); !strings.HasSuffix(got, "  ⠙ saving…") {
		t.Errorf("after a turn: status bar = %q", got)
	}
	after := strings.Split(b.View().Content, "\n")
	for i := range len(before) - 1 {
		if after[i] != before[i] {
			t.Errorf("row %d changed: %q, was %q", i, after[i], before[i])
		}
	}
	old := b.running
	release()
	settle(t, b)
	wantCalls(t, src, "SetStatuses ["+idAE2+"] in-progress force=false")
	if got := bottom(b); strings.Contains(got, "saving") {
		t.Errorf("after the write: status bar = %q", got)
	}
	if _, cmd := b.Update(spinMsg{old}); cmd != nil {
		t.Error("the spinner turns on after the write")
	}
}

// waitWriting waits until the running update is in its write.
func waitWriting(t *testing.T, b *background) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !b.writing.Load(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no write started")
		}
	}
}

func TestASlowReloadSaysLoading(t *testing.T) {
	t.Parallel()
	b, _, _ := slowBackground(t, 80)
	b.Update(press("s"))
	waitWriting(t, b)
	b.writing.Store(false) // as in an update that only reads
	if got := bottom(b); !strings.HasSuffix(got, "⠋ loading…") {
		t.Errorf("status bar = %q", got)
	}
}

func TestTheSpinnerFitsANarrowWindow(t *testing.T) {
	t.Parallel()
	b, _, _ := slowBackground(t, 6)
	typeInto(b, "s")
	waitWriting(t, b)
	if got := bottom(b); got != "⠋ sav…" {
		t.Errorf("status bar = %q", got)
	}
}

// What comes during a slow write is handled after it, in order.
func TestKeysWaitForASlowWrite(t *testing.T) {
	t.Parallel()
	b, src, release := slowBackground(t, 80)
	typeInto(b, "s")
	typeInto(b, "up", "d", "/", "x", "q")
	wantCalls(t, src)
	release()
	settle(t, b)
	wantCalls(t, src,
		"SetStatuses ["+idAE2+"] in-progress force=false",
		"SetStatuses ["+idAD7+"] done force=false")
	if b.m.mode != modePrompt || b.m.prompt.line.String() != "xq" {
		t.Errorf("mode %v prompt %+v, want the filter with xq", b.m.mode, b.m.prompt)
	}
}

func TestQuitWaitsForASlowWrite(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		keys        []string
		says, quits bool
	}{
		"q":                 {[]string{"q"}, true, true},
		"ctrl+c":            {[]string{"ctrl+c"}, true, true},
		"ctrl+c after keys": {[]string{"j", "ctrl+c"}, false, true},
		"q as text":         {[]string{"/", "q"}, false, false},
		"ctrl+c as cancel":  {[]string{"/", "ctrl+c"}, false, false},
		"no quit":           {[]string{"j"}, false, false},
	} {
		b, src, release := slowBackground(t, 80)
		typeInto(b, "s")
		waitWriting(t, b)
		typeInto(b, c.keys...)
		want := "⠋ saving…"
		if c.says {
			want = "⠋ saving, then quit…"
		}
		if got := bottom(b); !strings.HasSuffix(got, want) {
			t.Errorf("%s: status bar = %q, want %q", name, got, want)
		}
		typeInto(b, "x") // after the quit nothing is done any more
		release()
		settle(t, b)
		if b.m.quitting != c.quits {
			t.Errorf("%s: quitting %t", name, b.m.quitting)
		}
		if c.quits {
			wantCalls(t, src, "SetStatuses ["+idAE2+"] in-progress force=false")
		}
	}
}

// During a slow reload q and ctrl+c do what they do in the mode it came in: the
// status bar promises no quit where they only close or cancel something.
func TestTheSpinnerPromisesNoQuitElsewhere(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		open, key string
		quits     bool
	}{
		"tree":             {"", "q", true},
		"move mode":        {"m", "q", true},
		"filter":           {"/", "q", false},
		"filter, ctrl+c":   {"/", "ctrl+c", false},
		"edit box, ctrl+c": {"enter", "ctrl+c", false},
		"key window":       {"?", "q", false},
	} {
		src := watched(standardBoard(t), standardBoard(t))
		b := newBackground(src, Options{})
		b.patience = time.Minute
		b.Update(tea.WindowSizeMsg{Width: 80, Height: 16})
		cursorTo(t, b.m, idAE2, "")
		if c.open != "" {
			typeInto(b, c.open)
		}
		b.View()
		b.patience = 0
		b.Update(changedMsg{})
		if b.running == nil {
			// The reload was quicker than no patience at all.
			b.running = &update{done: make(chan struct{})}
			close(b.running.done)
		}
		typeInto(b, c.key)
		if got := strings.Contains(bottom(b), "then quit"); got != c.quits {
			t.Errorf("%s: %s: status bar %q", name, c.key, bottom(b))
		}
		settle(t, b)
		if b.m.quitting != c.quits {
			t.Errorf("%s: %s: quitting %t, want %t", name, c.key, b.m.quitting, c.quits)
		}
	}
}

func TestAPanicOfAnUpdateReachesTheLoop(t *testing.T) {
	t.Parallel()
	src := source(standardBoard(t))
	src.heal = func() { panic("boom") }
	b := newBackground(src, Options{})
	b.Update(tea.WindowSizeMsg{Width: 80, Height: 16})
	cursorTo(t, b.m, idAE2, "")
	defer func() {
		if r, _ := recover().(string); !strings.HasPrefix(r, "boom\n") || !strings.Contains(r, "background_test.go") {
			t.Errorf("recovered %q, want boom and where", r)
		}
	}()
	b.patience = time.Minute
	typeInto(b, "s")
	t.Error("no panic")
}

// A signal during a slow write ends the program only once the write is done.
func TestASignalWaitsForASlowWrite(t *testing.T) {
	t.Parallel()
	src := source(standardBoard(t))
	gate, writing := make(chan struct{}), make(chan struct{})
	src.heal = func() { close(writing); <-gate }
	b := newBackground(src, Options{})
	b.patience = time.Millisecond
	tty := newAfterText("Build authentication", "s", "never", "")
	p := program(b, tty, tty, tea.WithWindowSize(80, 10), tea.WithoutSignalHandler())
	ended := make(chan error, 1)
	go func() { ended <- run(b, p) }()
	<-writing
	p.Send(tea.InterruptMsg{})
	select {
	case err := <-ended:
		t.Fatalf("ended during the write: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(gate)
	var sig *SignalError
	if err := <-ended; !errors.As(err, &sig) {
		t.Errorf("run = %v, want a SignalError", err)
	}
	if len(src.calls) != 1 {
		t.Errorf("calls %v, want the write", src.calls)
	}
}

// The whole way: a slow write, its spinner on the screen, and q typed
// meanwhile, which quits after it.
func TestProgramShowsASlowWrite(t *testing.T) {
	t.Parallel()
	src := source(standardBoard(t))
	b := newBackground(src, Options{})
	b.patience = time.Millisecond
	// Only "sav": the terminal is sent what changed, and with so little patience
	// the bar may have said "loading…" before the write started.
	tty := newAfterText("Build authentication", "s", "sav", "q", "then quit", "")
	src.heal = func() { <-tty.shown }
	p := program(b, tty, tty, tea.WithWindowSize(80, 10))
	ended := make(chan error, 1)
	go func() { ended <- run(b, p) }()
	select {
	case err := <-ended:
		if err != nil {
			t.Errorf("run = %v", err)
		}
	case <-time.After(5 * time.Second):
		p.Kill()
		tty.mu.Lock()
		defer tty.mu.Unlock()
		t.Fatalf("no spinner on the screen, or no quit on q: waits for %q in\n%q", tty.steps, tty.out.String())
	}
	if len(src.calls) != 1 {
		t.Errorf("calls %v, want the write", src.calls)
	}
}

// turned hands b the next step of its spinner, which must be under way.
func turned(t *testing.T, b *background) tea.Cmd {
	t.Helper()
	if !b.animated {
		t.Fatal("no step of the spinner is under way")
	}
	_, cmd := b.Update(workMsg{})
	return cmd
}

func TestWorkInTheBackgroundSpins(t *testing.T) {
	t.Parallel()
	files := source(board(t, func() []taskSpec {
		specs := standardSpecs()
		specs[2].labels = append(specs[2].labels, testFile(1, "a.png").Label())
		return specs
	}()...))
	for _, c := range []struct {
		key, text string
		done      tea.Msg
	}{
		{"f5", "syncing…", syncedMsg{SyncResult{Text: "synced"}}},
		{"p", readingClipboard, clipboardMsg{err: errors.New("nothing there")}},
		{"o", "opening 1 image…", openedMsg{}},
	} {
		t.Run(c.key, func(t *testing.T) {
			b := newBackground(files, Options{
				Color:         true,
				Sync:          func() SyncResult { return SyncResult{} },
				ReadClipboard: func() ([]attachment.Prepared, error) { return nil, nil },
				OpenImages:    func([]task.FileContent) error { return nil },
			})
			b.patience = time.Minute
			b.Update(tea.WindowSizeMsg{Width: 120, Height: 16})
			cursorTo(t, b.m, idAD7, "")
			if _, cmd := b.Update(workMsg{}); cmd != nil || b.animated {
				t.Fatal("the spinner turns with nothing to do")
			}

			typeInto(b, c.key)
			if got := bottom(b); !strings.HasSuffix(got, "  ⠋ "+c.text) {
				t.Errorf("status bar = %q", got)
			}
			if want := b.m.styles().Progress("⠋ " + c.text); !strings.Contains(b.View().Content, want) {
				t.Errorf("no %q in the frame", want)
			}
			if turned(t, b) == nil {
				t.Error("the spinner stops while the work runs")
			}
			if got := bottom(b); !strings.HasSuffix(got, "  ⠙ "+c.text) {
				t.Errorf("after a turn: status bar = %q", got)
			}
			if _, cmd := b.Update(press("j")); cmd != nil {
				t.Error("a key starts a second spinner")
			}

			b.Update(c.done)
			if turned(t, b) != nil || b.animated {
				t.Error("the spinner turns on after the work")
			}
			if got := bottom(b); strings.Contains(got, c.text) {
				t.Errorf("after the work: status bar = %q", got)
			}
		})
	}
}

// An update that runs may touch the model, so the spinner only keeps going.
func TestWorkSpinnerOutlastsASlowWrite(t *testing.T) {
	t.Parallel()
	b, _, release := slowBackground(t, 80)
	b.m.opts.Sync = func() SyncResult { return SyncResult{} }
	b.patience = time.Minute
	typeInto(b, "f5")
	b.patience = time.Millisecond
	typeInto(b, "s")
	waitWriting(t, b)
	if turned(t, b) == nil {
		t.Error("the spinner stops for a write")
	}
	release()
	settle(t, b)
	if turned(t, b) == nil || b.m.spin != 1 {
		t.Errorf("after the write: %d turns, want 1 and more to come", b.m.spin)
	}
}
