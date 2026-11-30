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
