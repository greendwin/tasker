package tui

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// afterText is a terminal whose user types keys once text is on the screen.
// Without the wait a key can come before the window's size, and the last frame
// is then empty.
type afterText struct {
	text  string
	keys  io.Reader
	shown chan struct{}

	mu  sync.Mutex
	out bytes.Buffer
}

func newAfterText(text, keys string) *afterText {
	return &afterText{text: text, keys: strings.NewReader(keys), shown: make(chan struct{})}
}

func (a *afterText) Write(p []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.out.Write(p)
	select {
	case <-a.shown:
	default:
		if strings.Contains(ansi.Strip(a.out.String()), a.text) {
			close(a.shown)
		}
	}
	return len(p), nil
}

func (a *afterText) Read(p []byte) (int, error) {
	<-a.shown
	return a.keys.Read(p)
}

func TestProgramDrawsTheTreeAndQuitsOnQ(t *testing.T) {
	tty := newAfterText("Build authentication", "q")
	p := program(source(standardBoard(t)), Options{}, tty, tty, tea.WithWindowSize(80, 10))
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
	p := program(source(standardBoard(t)), o, strings.NewReader("q"), &buf, tea.WithWindowSize(80, 10))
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
