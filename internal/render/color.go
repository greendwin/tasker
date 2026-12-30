// Package render turns a task.Board into the exact text tasker prints. It
// knows nothing about storage: it reads the model and returns strings, so
// every format decision is testable without a repository.
package render

import "github.com/fatih/color"

// Styles is the palette one rendering is painted with, one function per
// element of the mockup's <style> block. When colour is disabled every
// function returns its argument unchanged, so the output is byte-for-byte
// the plain rendering.
type Styles struct {
	// Ref styles a task's ref up to its alias's digit or, without an alias,
	// the part of the id that has to be typed (see styleRef).
	Ref func(string) string
	// RefDigit styles the alias's digit.
	RefDigit func(string) string
	// RefRest styles the rest of the ref, a hash: Ref's blue, dimmed.
	RefRest func(string) string
	// Pending styles the "[ ]" marker, which is deliberately undecorated.
	Pending func(string) string
	// Progress styles the "[~]" marker of in-progress and in-review tasks.
	Progress func(string) string
	// Done styles the "[x]" marker and the title of a done task.
	Done func(string) string
	// Cancelled styles the ref, marker and title of a cancelled task.
	Cancelled func(string) string
	// Review styles the "**review**" tag.
	Review func(string) string
	// Count styles what is said beside the point: a "(+N subtasks)"
	// annotation, a header's story count, a note under a heading.
	Count func(string) string
	// Cat styles a category header.
	Cat func(string) string
	// Mark styles the "<<<" highlight marker.
	Mark func(string) string
	// Section styles a view's section header: "Labels:", "Images:",
	// "Subtasks:" and "Comments:".
	Section func(string) string
	// Success styles the headline a mutating command opens with.
	Success func(string) string
	// Warn styles the headline of a refusal, a command that could have gone
	// ahead had it been asked for again, and the prefix of a warning.
	Warn func(string) string
	// Error styles the prefix of an error.
	Error func(string) string
	// Command styles a command to type, one in a help text, a key in the TUI,
	// and a file's content to paste.
	Command func(string) string
	// Label returns the style of one label's "#label" tag in a row.
	Label func(label string) func(string) string
}

// NewStyles builds the palette. With enabled false every function is the
// identity; with it true the colours come straight from the mockup.
func NewStyles(enabled bool) Styles {
	if !enabled {
		return Styles{
			Ref: plain, RefDigit: plain, RefRest: plain, Pending: plain, Progress: plain,
			Done: plain, Cancelled: plain, Review: plain, Count: plain,
			Cat: plain, Mark: plain, Section: plain, Success: plain,
			Warn: plain, Error: plain, Command: plain,
			Label: func(string) func(string) string { return plain },
		}
	}
	return Styles{
		Ref:       styleFunc(color.FgBlue),
		RefDigit:  styleFunc(steelBlue...),
		RefRest:   styleFunc(color.FgBlue, color.Faint),
		Pending:   plain,
		Progress:  styleFunc(color.FgHiBlue),
		Done:      styleFunc(color.FgGreen),
		Cancelled: styleFunc(color.Faint, color.CrossedOut),
		Review:    styleFunc(color.Bold, color.FgCyan),
		Count:     styleFunc(color.Faint),
		Cat:       styleFunc(color.FgHiYellow),
		Mark:      styleFunc(color.FgHiYellow),
		Section:   styleFunc(color.Bold),
		Success:   styleFunc(color.FgGreen),
		Warn:      styleFunc(color.FgHiYellow),
		Error:     styleFunc(color.FgRed),
		Command:   styleFunc(color.FgCyan),
		Label: func(label string) func(string) string {
			return styleFunc(labelAttr(label))
		},
	}
}

// steelBlue is colour 68 of the 256-colour palette, as SGR parameters:
// fatih/color has no 256-colour constructor.
var steelBlue = []color.Attribute{38, 5, 68}

func plain(s string) string { return s }

// styleFunc wraps a fatih/color attribute set as a string function. The
// Color is forced on because colour is decided by the caller's --color
// handling, not by whether this process happens to own a TTY: the renderer
// must produce the same bytes under test as it does in a terminal.
func styleFunc(attrs ...color.Attribute) func(string) string {
	c := color.New(attrs...)
	c.EnableColor()
	f := c.SprintFunc()
	return func(s string) string {
		if s == "" {
			return ""
		}
		return f(s)
	}
}
