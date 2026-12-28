// This file is u and U: they take back the session's actions, newest first,
// and make them again. Redo is the revert of the undo's own step.
package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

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

// reverting is u or U: its key, the verb of its commit, and how the bar says it.
type reverting struct{ key, verb, done, notDone, partly string }

var (
	undoing = reverting{"u", "undo", "undid", "not undone", "partly undone"}
	redoing = reverting{"U", "redo", "redid", "not redone", "partly redone"}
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
// whole is dropped too, with a warning. A failure, and a question about the
// subtasks of a new task that is not answered yes, keep the step. over is
// how many subtasks that yes was for, 0 before it; it is for the newest step
// only.
func (m *Model) revertLast(r reverting, over int) {
	from, to := m.steps(r)
	for ; len(*from) > 0; over = 0 {
		last := len(*from) - 1
		step := (*from)[last]
		rev := &task.Reverted{} // for a command that fails before it reverts
		err := m.run(func() (render.Summary, error) {
			var err error
			rev, err = m.src.Revert(step.Step, over)
			if !wrote(rev) {
				return render.Summary{}, err
			}
			return render.Summary{Verb: r.verb + " " + step.Subject}, err
		})
		m.rebuild()

		var open *task.OpenSubtasksError
		if errors.As(err, &open) {
			m.askToRevert(r, open)
			return
		}
		made := slices.Concat(step.tried, m.src.LastStep().Commits)
		pulled := dedupe(slices.Concat(step.pulled, rev.Pulled))
		if err != nil && !(errors.Is(err, task.ErrReadBack) && wrote(rev)) {
			(*from)[last].tried, (*from)[last].pulled = made, pulled
			m.setError(err)
			if wrote(rev) {
				// Not all of what was written is a task on the board.
				partly := r.partly
				if ts := m.tasksByID(rev.Written); len(ts) > 0 {
					partly += ": " + headerRefs(ts)
				}
				m.appendMsg(partly)
			}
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
	stays := ""
	if r == undoing {
		stays = m.commentStays(r)
	}
	m.setNotice("nothing to " + r.verb + stays)
}

// askToRevert asks whether to take back the newest step of r's list over the
// open subtasks of what it created. The answer is for as many as the question
// says; with more by then it is asked again.
func (m *Model) askToRevert(r reverting, open *task.OpenSubtasksError) {
	// The revert may count otherwise than the board, as it also moves tasks
	// back. The question starts at its count and follows the board's.
	seen, _ := m.openBelow(open.New)
	over := open.Open
	m.confirm(&question{
		badge: strings.ToUpper(r.verb), style: m.styles().Mark, key: r.key,
		look: func() (string, map[string]task.Status, bool) {
			n, there := m.openBelow(open.New)
			over = max(open.Open+n-seen, 0)
			if over == 0 {
				return "no unfinished subtasks left", nil, there
			}
			return fmt.Sprintf("close %d unfinished %s too?", over, subtaskNoun(over)), nil, there
		},
		yes: func() { m.revertLast(r, over) },
	})
}

// openBelow is how many open tasks the board has below the tasks ids, not
// counting those, and whether it still has any of them.
func (m *Model) openBelow(ids []string) (open int, there bool) {
	b := m.src.Board()
	below := map[string]bool{}
	for _, id := range ids {
		if b.Tasks[id] == nil {
			continue
		}
		there = true
		for _, d := range b.Descendants(id) {
			if !d.Status.Closed() && !slices.Contains(ids, d.ID) {
				below[d.ID] = true
			}
		}
	}
	return len(below), there
}

// commentStays is what u says, once, of a comment added since the action it
// takes back, "" when there is none. A redone action is newer than the comment.
func (m *Model) commentStays(r reverting) string {
	was := m.commented
	m.commented = false
	if was && r == undoing {
		return "; the comment stays"
	}
	return ""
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
	done, rest := r.done, ""
	if !some { // someone else closed what the step created
		how, _, _ := strings.Cut(rev.Instead, ",")
		done = "already " + how
	} else if rev.Instead != "" {
		rest += "; " + rev.Instead
	}
	if len(rev.Left) > 0 {
		rest += "; " + leftAsIs(rev.Left)
	}
	if len(rev.Pulled) > 0 {
		rest += "; pulled back " + headerRefs(rev.Pulled)
	}
	rest += m.commentStays(r)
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
		m.msg = fitWarning(m.msg, done+": ", subject, rest, m.width)
		room -= ansi.StringWidth(m.msg + msgSep)
	}
	m.setNotice(fitSubject(done+": ", subject, rest, room))
}

// leftAsIs says how many tasks and categories were left alone, with the first
// reason.
func leftAsIs(left []task.Left) string {
	cats := 0
	for _, l := range left {
		if l.Category {
			cats++
		}
	}
	var what []string
	for _, k := range []struct {
		n         int
		one, many string
	}{{len(left) - cats, "task", "tasks"}, {cats, "category", "categories"}} {
		switch {
		case k.n == 1:
			what = append(what, "1 "+k.one)
		case k.n > 1:
			what = append(what, fmt.Sprintf("%d %s", k.n, k.many))
		}
	}
	as := "as it is"
	if len(left) > 1 {
		as = "as they are"
	}
	return strings.Join(what, " and ") + " left " + as + ": " + left[0].Reason
}

// minSubject is the cells of the subject a warning before it cannot take.
const minSubject = 4

// fitWarning cuts warning for head, subject and rest to stay on a bar of w
// cells after it: it gets what they leave free, or half the bar if that is
// more and head, rest and a bit of the subject still fit.
func fitWarning(warning, head, subject, rest string, w int) string {
	w -= ansi.StringWidth(msgSep)
	fixed, subj := ansi.StringWidth(head+rest), ansi.StringWidth(oneLine(subject))
	free, most := w-fixed-subj, w-fixed-min(subj, minSubject)
	return ansi.Truncate(warning, max(min(max(free, w/2), most), 1), "…")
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
