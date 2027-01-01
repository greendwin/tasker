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
	b := newBackground(src, o)
	return run(b, program(b, in, out))
}

func run(b *background, p *tea.Program) error {
	_, err := p.Run()
	b.wait()
	if errors.Is(err, tea.ErrInterrupted) {
		return &SignalError{Signal: os.Interrupt}
	}
	// On SIGTERM the program quits as if asked to; only the model tells that
	// the user did not ask.
	if err == nil && !b.m.quitting {
		return &SignalError{Signal: syscall.SIGTERM}
	}
	return err
}

// program is the Bubble Tea program Run runs; tests pass extra options.
func program(b *background, in io.Reader, out io.Writer, opts ...tea.ProgramOption) *tea.Program {
	opts = append([]tea.ProgramOption{tea.WithInput(in), tea.WithOutput(out)}, opts...)
	return tea.NewProgram(b, opts...)
}
