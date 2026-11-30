package tui

import (
	"io"

	tea "charm.land/bubbletea/v2"
)

// Run shows the TUI over src, reading keys from in and drawing to out, until
// the user quits.
func Run(src Source, o Options, in io.Reader, out io.Writer) error {
	_, err := program(src, o, in, out).Run()
	return err
}

// program is the Bubble Tea program Run runs; tests pass extra options.
func program(src Source, o Options, in io.Reader, out io.Writer, opts ...tea.ProgramOption) *tea.Program {
	opts = append([]tea.ProgramOption{tea.WithInput(in), tea.WithOutput(out)}, opts...)
	return tea.NewProgram(New(src, o), opts...)
}
