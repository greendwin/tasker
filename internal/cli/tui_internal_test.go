package cli

import (
	"bytes"
	"io"
	"os"
	"testing"

	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/testrepo"
	"github.com/greendwin/tasker/internal/tui"
)

// TestTUIHeldSignalLeavesQuittingToTheTUI: bubbletea quits on its own after
// the running update and restores the terminal, so a signal held during a TUI
// write neither exits nor prints; once the TUI returns, a held signal exits
// again.
func TestTUIHeldSignalLeavesQuittingToTheTUI(t *testing.T) {
	dir := testrepo.New(t)
	var exits []int
	send, restore := interrupt.FakeForTest(func(c int) { exits = append(exits, c) })
	defer restore()

	prev := runTUIProgram
	t.Cleanup(func() { runTUIProgram = prev })
	runTUIProgram = func(src tui.Source, o tui.Options, in io.Reader, out io.Writer) error {
		release := interrupt.Hold()
		send(os.Interrupt)
		release()
		return nil
	}

	var out, errOut bytes.Buffer
	asTerminal(t, &out)
	if code := Run([]string{"--color", "never", "tui"}, &out, &errOut, dir); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if len(exits) != 0 {
		t.Errorf("exits during the TUI = %v, want none", exits)
	}

	release := interrupt.Hold()
	send(os.Interrupt)
	release()
	if len(exits) != 1 || exits[0] != 130 {
		t.Errorf("exits after the TUI = %v, want [130]", exits)
	}
}
