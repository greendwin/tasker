package cli

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/testrepo"
	"github.com/greendwin/tasker/internal/tui"
)

// TestTUIHeldSignalLeavesQuittingToTheTUI: bubbletea quits on its own after
// the running update and restores the terminal, so a signal held during a TUI
// write neither exits nor prints; once the TUI returns, a held signal exits
// again. A TUI that fails to start still turns CallerExits off.
func TestTUIHeldSignalLeavesQuittingToTheTUI(t *testing.T) {
	cases := []struct {
		name     string
		tuiErr   error
		wantCode func(int) bool
		wantErr  string
	}{
		{"returns", nil, func(c int) bool { return c == 0 }, ""},
		{"fails to start", errors.New("tui failed"), func(c int) bool { return c != 0 }, "tui failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := testrepo.New(t)
			var exits []int
			send, restore := interrupt.FakeForTest(func(c int) { exits = append(exits, c) })
			defer restore()
			var notices bytes.Buffer
			defer interrupt.NoticesToForTest(&notices)()

			prev := runTUIProgram
			t.Cleanup(func() { runTUIProgram = prev })
			runTUIProgram = func(src tui.Source, o tui.Options, in io.Reader, out io.Writer) error {
				release := interrupt.Hold()
				send(os.Interrupt)
				release()
				return tc.tuiErr
			}

			var out, errOut bytes.Buffer
			asTerminal(t, &out)
			if code := Run([]string{"--color", "never", "tui"}, &out, &errOut, dir); !tc.wantCode(code) {
				t.Fatalf("exit %d, stderr %q", code, errOut.String())
			}
			if !strings.Contains(errOut.String(), tc.wantErr) {
				t.Errorf("stderr = %q, want %q", errOut.String(), tc.wantErr)
			}
			if len(exits) != 0 {
				t.Errorf("exits during the TUI = %v, want none", exits)
			}
			if notices.Len() != 0 {
				t.Errorf("a signal during a TUI write printed %q, want nothing", notices.String())
			}

			release := interrupt.Hold()
			send(os.Interrupt)
			release()
			if len(exits) != 1 || exits[0] != 130 {
				t.Errorf("exits after the TUI = %v, want [130]", exits)
			}
			if !strings.Contains(notices.String(), "tasker: interrupted after the write finished") {
				t.Errorf("notices after the TUI = %q, want the interrupted notice", notices.String())
			}
		})
	}
}

// A signal that ended the TUI ends tasker as it ends tasker mcp: with the
// signal's status and tasker's own message.
func TestTUIInterruptedExitStatus(t *testing.T) {
	prev := runTUIProgram
	t.Cleanup(func() { runTUIProgram = prev })
	for _, c := range []struct {
		sig  os.Signal
		code int
	}{{os.Interrupt, 130}, {syscall.SIGTERM, 143}} {
		runTUIProgram = func(tui.Source, tui.Options, io.Reader, io.Writer) error {
			return &tui.SignalError{Signal: c.sig}
		}
		var out, errOut bytes.Buffer
		asTerminal(t, &out)
		code := Run([]string{"--color", "never", "tui"}, &out, &errOut, testrepo.New(t))
		if code != c.code || errOut.String() != "tasker: interrupted\n" {
			t.Errorf("%v: exit %d, stderr %q; want %d and the interrupt", c.sig, code, errOut.String(), c.code)
		}
	}
}

// The key window shows the version `tasker --version` prints.
func TestTUIGetsTheVersion(t *testing.T) {
	dir := testrepo.New(t)
	prev, prevVersion := runTUIProgram, version
	t.Cleanup(func() { runTUIProgram, version = prev, prevVersion })
	version = "v1.2.3"
	var got string
	runTUIProgram = func(src tui.Source, o tui.Options, in io.Reader, out io.Writer) error {
		got = o.Version
		return nil
	}

	var out, errOut bytes.Buffer
	asTerminal(t, &out)
	if code := Run([]string{"tui"}, &out, &errOut, dir); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if got != "1.2.3" {
		t.Errorf("Options.Version = %q, want 1.2.3", got)
	}
}
