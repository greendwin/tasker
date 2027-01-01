package tui

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// afterText is a terminal whose user waits for a text on the screen and then
// types keys, step by step. Without the wait a key can come before the
// window's size, and the last frame is then empty.
type afterText struct {
	// shown is closed once the last text was on the screen.
	shown chan struct{}
	keys  chan string

	mu    sync.Mutex
	steps []string // text, keys, text, keys, ...
	out   bytes.Buffer
	from  int // where in out the screen since the last step starts
}

func newAfterText(steps ...string) *afterText {
	return &afterText{steps: steps, keys: make(chan string, len(steps)), shown: make(chan struct{})}
}

func (a *afterText) Write(p []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.out.Write(p)
	if len(a.steps) > 0 && strings.Contains(ansi.Strip(a.out.String()[a.from:]), a.steps[0]) {
		a.from = a.out.Len()
		a.keys <- a.steps[1]
		if a.steps = a.steps[2:]; len(a.steps) == 0 {
			close(a.shown)
		}
	}
	return len(p), nil
}

func (a *afterText) Read(p []byte) (int, error) { return copy(p, <-a.keys), nil }

func TestProgramDrawsTheTreeAndQuitsOnQ(t *testing.T) {
	tty := newAfterText("Build authentication", "q")
	p := program(newBackground(source(standardBoard(t)), Options{}), tty, tty, tea.WithWindowSize(80, 10))
	done := make(chan error, 1)
	go func() {
		_, err := p.Run()
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(5 * time.Second):
		p.Kill()
		tty.mu.Lock()
		defer tty.mu.Unlock()
		t.Fatalf("no ab1 on the screen, or no quit on q:\n%q", ansi.Strip(tty.out.String()))
	}
}

// TestProgramCallsStartedOnce: Options.Started tells the caller the TUI is up
// and showing the board, once per run.
func TestProgramCallsStartedOnce(t *testing.T) {
	var buf bytes.Buffer
	calls := 0
	o := Options{Started: func() { calls++ }}
	p := program(newBackground(source(standardBoard(t)), o), strings.NewReader("q"), &buf, tea.WithWindowSize(80, 10))
	done := make(chan error, 1)
	go func() {
		_, err := p.Run()
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(5 * time.Second):
		p.Kill()
		t.Fatal("the program did not quit on q")
	}
	if calls != 1 {
		t.Errorf("Started called %d times, want 1", calls)
	}
}

// Quitting by key, from any mode, is no signal.
func TestRunQuitByKeyIsNoError(t *testing.T) {
	t.Parallel()
	for name, keys := range map[string]string{"q": "q", "ctrl+c": "\x03", "ctrl+c in the key window": "?\x03"} {
		var buf bytes.Buffer
		if err := Run(source(standardBoard(t)), Options{}, strings.NewReader(keys), &buf); err != nil {
			t.Errorf("%s: Run = %v, want nil", name, err)
		}
	}
}
