//go:build unix

package tui

import (
	"bytes"
	"errors"
	"io"
	"os"
	"syscall"
	"testing"
	"time"
)

// A signal ends the TUI with a SignalError naming it, which a quit by key is
// not. Serial: the signal goes to the whole test process.
func TestRunSaysWhichSignalEndedIt(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			in, keys := io.Pipe()
			defer keys.Close()
			var buf bytes.Buffer
			done := make(chan error, 1)
			go func() {
				done <- Run(source(standardBoard(t)), Options{Started: func() { _ = syscall.Kill(os.Getpid(), sig) }}, in, &buf)
			}()
			select {
			case err := <-done:
				var s *SignalError
				if !errors.As(err, &s) || s.Signal != sig {
					t.Errorf("Run = %v, want a SignalError for %v", err, sig)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the TUI did not quit on the signal")
			}
		})
	}
}
