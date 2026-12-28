// This file builds the commit message of one user command on the board
// storage.
package render

import (
	"strconv"
	"strings"

	"github.com/greendwin/tasker/internal/task"
)

// summaryNamedMax is how many named tasks the subject spells out; the rest
// are counted as "(+N more)" and listed in the body.
const summaryNamedMax = 3

// Summary is what one command did, as its commit message tells it.
type Summary struct {
	// Verb is the command: "done", "move", "new", "edit", "order", "cat new".
	Verb string
	// Named are the tasks the user named, in the order given.
	Named []*task.Task
	// Words are the non-task operands, already quoted where they need it: a
	// category name, a title.
	Words []string
	// Target is "under k5/77de310", "root", "to <category>", "after <ref>",
	// or "".
	Target string
	// Also lists tasks the command changed without being told to.
	Also []SummaryGroup
}

// SummaryGroup is a labelled list of tasks a command changed on the side:
// "also done", "pulled back", "removed".
type SummaryGroup struct {
	Label string
	Tasks []*task.Task
}

// AlsoGroups lists also, the tasks a status command wrote without being told
// to, for its summary: "also <changed>", or no group when there are none.
func AlsoGroups(changed string, also []*task.Task) []SummaryGroup {
	if len(also) == 0 {
		return nil
	}
	return []SummaryGroup{{Label: "also " + changed, Tasks: also}}
}

// Message is the commit message: "tasker: <verb> <tasks> <words> <target>",
// then, when there is something to list, a blank line and the tasks one per
// line. It ends in a newline. A summary with no Verb has no message: "".
func (s Summary) Message() string {
	if s.Verb == "" {
		return ""
	}
	parts := []string{"tasker:", s.Verb}
	for i, t := range s.Named {
		if i == summaryNamedMax {
			break
		}
		parts = append(parts, HeaderRef(t))
	}
	if more := len(s.Named) - summaryNamedMax; more > 0 {
		parts = append(parts, "(+"+strconv.Itoa(more)+" more)")
	}
	parts = append(parts, s.Words...)
	if s.Target != "" {
		parts = append(parts, s.Target)
	}

	var body strings.Builder
	if len(s.Named) > summaryNamedMax {
		for _, t := range s.Named {
			body.WriteString(TaskLine(t) + "\n")
		}
	}
	for _, g := range s.Also {
		for _, t := range g.Tasks {
			body.WriteString(g.Label + ": " + TaskLine(t) + "\n")
		}
	}

	msg := strings.Join(parts, " ") + "\n"
	if body.Len() > 0 {
		msg += "\n" + body.String()
	}
	return msg
}

// TaskLine is "alias/id title", one task as a commit message lists it.
func TaskLine(t *task.Task) string {
	return HeaderRef(t) + " " + StripControl(t.Title)
}
