//go:build unix

package tui

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"
)

// A signal ends the TUI with a SignalError naming it, which a quit by key is
// not. Serial: the signal goes to the whole test process.
func TestRunSaysWhichSignalEndedIt(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			// Bubble Tea starts listening at a moment of its own, so the signal
			// is repeated until the TUI ends; caught here too, one that comes
			// before or after it listens does not kill the test process.
			caught := make(chan os.Signal, 1)
			signal.Notify(caught, sig)
			defer signal.Stop(caught)

			in, keys := io.Pipe()
			defer keys.Close()
			var buf bytes.Buffer
			done := make(chan error, 1)
			started := make(chan struct{})
			go func() {
				done <- Run(source(standardBoard(t)), Options{Started: func() { close(started) }}, in, &buf)
			}()
			<-started
			again := time.NewTicker(20 * time.Millisecond)
			defer again.Stop()
			timeout := time.After(5 * time.Second)
			for {
				select {
				case err := <-done:
					var s *SignalError
					if !errors.As(err, &s) || s.Signal != sig {
						t.Errorf("Run = %v, want a SignalError for %v", err, sig)
					}
					return
				case <-again.C:
					_ = syscall.Kill(os.Getpid(), sig)
				case <-timeout:
					t.Fatal("the TUI did not quit on the signal")
				}
			}
		})
	}
}
