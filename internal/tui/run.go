package tui

import (
	"errors"
	"io"
	"os"
	"syscall"

	tea "charm.land/bubbletea/v2"
)

// SignalError is a TUI ended by a signal instead of by its user.
type SignalError struct{ Signal os.Signal }

func (e *SignalError) Error() string { return "tasker: interrupted" }

// Run shows the TUI over src, reading keys from in and drawing to out, until
// the user quits. Ended by SIGINT or SIGTERM instead, it returns a
// SignalError, with the running update finished and the terminal restored.
func Run(src Source, o Options, in io.Reader, out io.Writer) error {
	end, err := program(src, o, in, out).Run()
	if errors.Is(err, tea.ErrInterrupted) {
		return &SignalError{Signal: os.Interrupt}
	}
	// On SIGTERM the program quits as if asked to; only the model tells that
	// the user did not ask.
	if m, ok := end.(*Model); err == nil && ok && !m.quitting {
		return &SignalError{Signal: syscall.SIGTERM}
	}
	return err
}

// program is the Bubble Tea program Run runs; tests pass extra options.
func program(src Source, o Options, in io.Reader, out io.Writer, opts ...tea.ProgramOption) *tea.Program {
	opts = append([]tea.ProgramOption{tea.WithInput(in), tea.WithOutput(out)}, opts...)
	return tea.NewProgram(New(src, o), opts...)
}
