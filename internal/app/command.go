// This file is where one user command becomes one board commit: Command
// heals the board in a commit of its own, then runs the command in a scope
// that squashes its writes into one commit with the command's message.
package app

import (
	"errors"
	"strings"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// ErrCommandOpen reports a Command called while another is running.
var ErrCommandOpen = errors.New("tasker: a command is already running")

// scopeKind is which board scope an App has open, if any.
type scopeKind int

const (
	scopeNone scopeKind = iota
	scopeHeal
	scopeCommand
)

// Command runs fn as one user command. The board is healed first, in a
// commit of its own ("tasker: heal"); a heal error returns before fn runs.
// A board written to since it was loaded is loaded again before that, so that
// a repair those writes need is in the heal's commit and not in fn's.
// fn's writes then become one commit carrying the summary fn returns, when
// fn succeeds and nothing else wrote to the board meanwhile; fn's error is
// returned as is, its writes staying as separate commits.
//
// warning joins what the two commits' garbage collections reported, "" when
// neither reported anything.
func (a *App) Command(fn func() (render.Summary, error)) (warning string, err error) {
	if a.scope != scopeNone {
		return "", ErrCommandOpen
	}
	defer func() { a.scope = scopeNone }()
	a.lastStep = task.Step{}

	if err := a.reloadIfMoved(); err != nil {
		return "", err
	}
	a.scope = scopeHeal
	if err := a.repo.Begin(); err != nil {
		return "", err
	}
	repairs, err := a.Heal()
	healWarn, endErr := a.end(healMessage(a.board, repairs), err == nil)
	if err != nil {
		return joinWarnings(healWarn, nil), err
	}
	if endErr != nil {
		return joinWarnings(healWarn, nil), endErr
	}

	a.scope = scopeCommand
	if err := a.repo.Begin(); err != nil {
		return joinWarnings(healWarn, nil), err
	}
	ferr, cmdWarn, endErr := a.runScoped(fn)
	warning = joinWarnings(healWarn, cmdWarn)
	if ferr != nil {
		return warning, ferr
	}
	return warning, endErr
}

// runScoped runs fn inside the open command scope and ends it. The scope is
// closed even when fn panics: the writes stay as separate commits, and the
// panic goes on.
func (a *App) runScoped(fn func() (render.Summary, error)) (ferr, warning, endErr error) {
	open := true
	defer func() {
		if open {
			_, _ = a.repo.End("", false)
		}
	}()
	summary, ferr := fn()
	open = false
	message := summary.Message()
	warning, endErr = a.end(message, ferr == nil && message != "")
	subject, _, _ := strings.Cut(message, "\n")
	a.lastStep = task.Step{
		Commits: a.repo.ScopeCommits(),
		Subject: strings.TrimPrefix(subject, "tasker: "),
	}
	return ferr, warning, endErr
}

// end closes the board scope. A squash of the very commit the board was loaded
// at leaves the board as it is, so the next command need not load it again.
// Any other tip may hold a write the board lacks, and a.tip then stays behind.
func (a *App) end(message string, ok bool) (warning, err error) {
	warning, err = a.repo.End(message, ok)
	if from, to := a.repo.Squashed(); to != "" && from == a.tip {
		a.tip = to
	}
	return warning, err
}

// healMessage is the commit message of a heal: "tasker: heal", then the
// repaired tasks one per line when there are any.
func healMessage(b *task.Board, repairs []task.Repair) string {
	var body strings.Builder
	seen := map[string]bool{}
	for _, r := range repairs {
		t := b.Tasks[r.TaskID]
		if t == nil || seen[r.TaskID] {
			continue
		}
		seen[r.TaskID] = true
		body.WriteString(render.TaskLine(t) + "\n")
	}
	if body.Len() == 0 {
		return "tasker: heal\n"
	}
	return "tasker: heal\n\n" + body.String()
}

// joinWarnings is the messages of the non-nil warnings joined with "; ".
func joinWarnings(ws ...error) string {
	var msgs []string
	for _, w := range ws {
		if w != nil {
			msgs = append(msgs, w.Error())
		}
	}
	return strings.Join(msgs, "; ")
}
