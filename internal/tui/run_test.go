package tui

import (
	"bytes"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestProgramDrawsTheTreeAndQuitsOnQ(t *testing.T) {
	var buf bytes.Buffer
	p := program(source(standardBoard(t)), Options{}, strings.NewReader("q"), &buf, tea.WithWindowSize(80, 10))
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
	if !strings.Contains(ansi.Strip(buf.String()), "Build authentication") {
		t.Errorf("output lacks ab1's title:\n%q", ansi.Strip(buf.String()))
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
