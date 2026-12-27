// This file is u and U: they take back the session's actions, newest first,
// and make them again. Redo is the revert of the undo's own step.
package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// undoStep is a step to revert. tried is the commits of the tries that
// failed, and pulled the parents they pulled back: both are part of what the
// try that finishes it did.
type undoStep struct {
	task.Step
	tried  []string
	pulled []*task.Task
}

// reverting is u or U: the verb of its commit, and how the bar says it.
type reverting struct{ verb, done, notDone string }

var (
	undoing = reverting{"undo", "undid", "not undone"}
	redoing = reverting{"redo", "redid", "not redone"}
)

// steps is the list r takes its steps from and the one they then go to.
func (m *Model) steps(r reverting) (from, to *[]undoStep) {
	if r == redoing {
		return &m.redos, &m.undos
	}
	return &m.undos, &m.redos
}

// revertLast reverts the newest step of r's list. One with nothing to take
// back is dropped and the step before it reverted instead; one left alone
// whole is dropped too, with a warning. A failure, and any answer but y about
// the subtasks of a new task, keep the step. force is that y; it is for the
// newest step only.
func (m *Model) revertLast(r reverting, force bool) {
	from, to := m.steps(r)
	for ; len(*from) > 0; force = false {
		last := len(*from) - 1
		step := (*from)[last]
		rev := &task.Reverted{} // for a command that fails before it reverts
		err := m.run(func() (render.Summary, error) {
			var err error
			rev, err = m.src.Revert(step.Step, force)
			if !wrote(rev) {
				return render.Summary{}, err
			}
			return render.Summary{Verb: r.verb + " " + step.Subject}, err
		})
		m.rebuild()

		var open *task.OpenSubtasksError
		if errors.As(err, &open) {
			m.confirm(closeQuestion(open.Open), func() tea.Cmd {
				m.revertLast(r, true)
				return nil
			})
			return
		}
		made := slices.Concat(step.tried, m.src.LastStep().Commits)
		pulled := dedupe(slices.Concat(step.pulled, rev.Pulled))
		if err != nil && !(errors.Is(err, task.ErrReadBack) && wrote(rev)) {
			(*from)[last].tried, (*from)[last].pulled = made, pulled
			m.setError(err)
			m.appendRefs("landed", m.tasksByID(rev.Written))
			m.appendRefs("pulled back", rev.Pulled)
			return
		}
		*from = (*from)[:last]
		// Not judged by the commits: they may be a repair and nothing else.
		some := wrote(rev) || len(step.tried) > 0
		if some {
			*to = append(*to, undoStep{Step: task.Step{Commits: made, Subject: step.Subject}})
		} else if len(rev.Left) == 0 && rev.Instead == "" {
			continue
		}
		rev.Pulled = pulled
		m.showReverted(r, step.Subject, rev, some, err)
		return
	}
	m.setNotice("nothing to " + r.verb)
}

// wrote reports whether rev changed anything.
func wrote(rev *task.Reverted) bool { return len(rev.Written)+len(rev.Pulled) > 0 }

// showReverted puts the cursor on the first task or category rev wrote that
// has a row, and says what became of the step named subject. some is whether
// any of it was reverted, by this try or one before. err is that the board
// could not be read back.
func (m *Model) showReverted(r reverting, subject string, rev *task.Reverted, some bool, err error) {
	for _, id := range rev.Written {
		i := m.lineOf(id)
		if i < 0 {
			i = m.find(lineKey{cat: id})
		}
		if i >= 0 {
			m.moveTo(i)
			break
		}
	}
	if !some && rev.Instead == "" {
		m.setStatus(fitSubject(r.notDone+": ", subject, ": "+rev.Left[0].Reason, m.width), true)
		return
	}
	var rest string
	if rev.Instead != "" {
		rest += "; " + rev.Instead
	}
	if n := len(rev.Left); n > 0 {
		left := "1 task left as it is"
		if n > 1 {
			left = fmt.Sprintf("%d tasks left as they are", n)
		}
		rest += "; " + left + ": " + rev.Left[0].Reason
	}
	if len(rev.Pulled) > 0 {
		rest += "; pulled back " + headerRefs(rev.Pulled)
	}
	if err != nil {
		m.setError(err)
		m.reportLanded(err, m.tasksByID(rev.Written))
		if rest != "" {
			m.appendMsg(strings.TrimPrefix(rest, "; "))
		}
		return
	}
	room := m.width
	if m.msg != "" { // a warning, which setNotice appends to
		room -= ansi.StringWidth(m.msg + msgSep)
	}
	m.setNotice(fitSubject(r.done+": ", subject, rest, room))
}

// fitSubject is head, subject and rest, with subject cut so that they fit in w
// cells with all of rest shown.
func fitSubject(head, subject, rest string, w int) string {
	w -= ansi.StringWidth(head + rest)
	return head + ansi.Truncate(oneLine(subject), max(w, 1), "…") + rest
}

// undoHint and redoHint show while there is something to undo or redo.
func undoHint(m *Model) string {
	if len(m.undos) == 0 {
		return ""
	}
	return "undo"
}

func redoHint(m *Model) string {
	if len(m.redos) == 0 {
		return ""
	}
	return "redo"
}
