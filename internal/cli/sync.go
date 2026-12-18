package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"syscall"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

// Seams for tests: syncBoard runs the sync, and syncSignals listens for the
// signals that stop it.
var (
	syncBoard   = app.Sync
	syncSignals = listenSignals
)

// listenSignals returns a context the first SIGINT or SIGTERM cancels, then
// stops listening, so a second signal has its default effect. got is the
// signal that cancelled it, nil if none did; stop ends the listening and
// waits for it to finish, so got is final once stop returns.
func listenSignals() (ctx context.Context, got func() os.Signal, stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	quit, finished := make(chan struct{}), make(chan struct{})
	var first os.Signal
	go func() {
		defer close(finished)
		select {
		case sig := <-ch:
			signal.Stop(ch)
			first = sig
			cancel()
		case <-quit:
			// select picks at random between ready cases: a signal already
			// waiting is still the one received.
			select {
			case sig := <-ch:
				first = sig
				cancel()
			default:
			}
		}
	}()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			signal.Stop(ch)
			close(quit)
			<-finished
			cancel()
		})
	}
	got = func() os.Signal {
		select {
		case <-finished:
			return first
		default:
			return nil
		}
	}
	return ctx, got, stop
}

func newSyncCmd(e *env) *cobra.Command {
	var remote string
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Share the board with a remote: push, fetch, fast-forward",
		Long: "Share the board, refs/tasker/data, with one remote: push it when the remote's\n" +
			"is behind, fast-forward this one when it is behind, and say what moved.\n\n" +
			"The remote is --remote, else the git config tasker.sync.remote, else origin\n" +
			"when it exists, else the only remote. The board stays out of plain git push\n" +
			"and git fetch; only sync moves it.\n\n" +
			"Boards that have both changed since they last matched are diverged, and sync\n" +
			"refuses them, changing nothing: merging them is not built yet.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// Sync handles SIGINT and SIGTERM itself: the first one stops it
			// and its scratch refs are still removed.
			defer interrupt.CallerExits()()
			ctx, got, stop := syncSignals()
			res, err := syncBoard(e.dir, gitbug.SyncOptions{
				Remote: remote, Stdin: cmd.InOrStdin(), Stderr: e.stderr, Context: ctx,
			})
			stop()
			sig := got()
			if err != nil {
				var p *gitbug.PartialSyncError
				if errors.As(err, &p) {
					// What went out is said even though the sync then failed.
					_ = e.reportMoved(p.Result, e.open)
				}
				var d *gitbug.DivergedError
				if errors.As(err, &d) {
					return e.divergedError(d)
				}
				// A terminal's Ctrl+C reaches git too, which can fail before
				// the signal cancels the sync: after a signal, any failure is
				// the interrupt.
				if sig != nil || errors.Is(err, gitbug.ErrSyncInterrupted) {
					return &exitStatusError{code: interrupt.ExitStatus(sig), err: gitbug.ErrSyncInterrupted}
				}
				return err
			}
			// The warnings follow the line that says how the sync went.
			defer func() {
				for _, w := range res.Warnings {
					printWarning(e, w)
				}
			}()
			if !res.Landed {
				fmt.Fprintf(e.stdout, "Up to date with %s.\n", res.Remote)
			} else if err := e.reportMoved(res, e.open); err != nil {
				return err
			}
			if sig != nil {
				// The signal came while the sync's last write was held.
				return &exitStatusError{code: interrupt.ExitStatus(sig),
					err: errors.New("tasker: interrupted after the sync finished")}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&remote, "remote", "",
		"the remote to sync with (default: git config tasker.sync.remote, origin, or the only remote)")
	return cmd
}

// reportMoved says what a sync that moved the board changed, naming tasks from
// the board open returns. A board that cannot open still gets the lines, with
// the changed ids as short ids, before the open error.
func (e *env) reportMoved(res gitbug.SyncResult, open func() (*app.App, error)) error {
	a, err := open()
	var board *task.Board
	if err == nil {
		board = a.Board()
	}
	for _, line := range movedLines(res, board) {
		fmt.Fprintln(e.stdout, line)
	}
	if err != nil {
		return err
	}
	err = a.Close()
	e.opened = nil
	return err
}

// movedLines is what a sync that moved the board says: a line for what it
// sent and one for what it received, or only that the board changed when no
// task did (an identity moved).
func movedLines(res gitbug.SyncResult, board *task.Board) []string {
	var lines []string
	if len(res.Sent) > 0 {
		lines = append(lines, movedLine(false, res.Remote, nameChanged(board, res.Sent)))
	}
	if len(res.Received) > 0 {
		lines = append(lines, movedLine(true, res.Remote, nameChanged(board, res.Received)))
	}
	if len(lines) == 0 {
		lines = append(lines, fmt.Sprintf("Sent board changes to %s.", res.Remote))
	}
	return lines
}

// movedLine says what one direction of a sync moved.
func movedLine(received bool, remote string, n changedNames) string {
	verb, prep := "Sent", "to"
	if received {
		verb, prep = "Received", "from"
	}
	return fmt.Sprintf("%s %s %s %s%s.", verb, n.summary(), prep, remote, n.list())
}

// divergedError is the refusal for diverged boards, naming what each side
// changed from the board here. The board is opened only for the names; a
// board that cannot open leaves the ids as short ids.
func (e *env) divergedError(d *gitbug.DivergedError) error {
	var board *task.Board
	var here, there changedNames
	if a, err := e.open(); err == nil {
		board = a.Board()
		here, there = nameChanged(board, d.HereOnly), nameChanged(board, d.RemoteOnly)
		_ = a.Close()
		e.opened = nil
	} else {
		here, there = nameChanged(nil, d.HereOnly), nameChanged(nil, d.RemoteOnly)
	}
	hereLabel, thereLabel := "here only:", d.Remote+" only:"
	width := max(len(hereLabel), len(thereLabel))
	return fmt.Errorf("tasker: this board and %s's have both changed since they last matched.\n"+
		"  %-*s %s\n"+
		"  %-*s %s\n"+
		"Merging diverged boards is not built yet. Bring the changes on one side over to the\n"+
		"other by hand, or keep working on one side until sync can merge. Nothing was changed.",
		d.Remote, width, hereLabel, here.inParens(), width, thereLabel, there.inParens())
}

// changedNames is a set of changed ids sorted into what the board calls them.
type changedNames struct {
	named      []string // readable tasks, as alias/id, sorted
	unreadable int
	categories int
}

// nameChanged sorts ids against board: a readable task is named, a stub or a
// category counted. An id the board lacks is taken for a task and named by
// its first 7 characters: whether it is a task or a category cannot be told
// without the board it came from. A nil board names every id that way.
func nameChanged(board *task.Board, ids []string) changedNames {
	var n changedNames
	stubs := map[string]bool{}
	if board != nil {
		for _, s := range board.Stubs() {
			stubs[s.ID] = true
		}
	}
	for _, id := range ids {
		switch {
		case board == nil:
			n.named = append(n.named, shortOf(id))
		case board.Tasks[id] != nil:
			if stubs[id] {
				n.unreadable++
			} else {
				n.named = append(n.named, render.HeaderRef(board.Tasks[id]))
			}
		case board.CategoryByID[id] != nil || board.ClosedCategories[id]:
			n.categories++
		default:
			n.named = append(n.named, shortOf(id))
		}
	}
	sort.Strings(n.named)
	return n
}

func shortOf(id string) string {
	if len(id) > 7 {
		return id[:7]
	}
	return id
}

// summary is the counts: "2 tasks", "2 tasks (1 this tasker cannot read) and
// 1 category".
func (n changedNames) summary() string {
	var parts []string
	if t := len(n.named) + n.unreadable; t > 0 {
		s := count(t, "task")
		switch {
		case n.unreadable == t:
			s += " this tasker cannot read"
		case n.unreadable > 0:
			s += fmt.Sprintf(" (%d this tasker cannot read)", n.unreadable)
		}
		parts = append(parts, s)
	}
	if n.categories > 0 {
		parts = append(parts, count(n.categories, "category", "categories"))
	}
	if len(parts) == 0 {
		return "no tasks"
	}
	return strings.Join(parts, " and ")
}

// list is ": a1/abc1234, b2/def5678" for the named tasks, or "".
func (n changedNames) list() string {
	if len(n.named) == 0 {
		return ""
	}
	return ": " + strings.Join(n.named, ", ")
}

// inParens is the summary with the names after it in parentheses.
func (n changedNames) inParens() string {
	if len(n.named) == 0 {
		return n.summary()
	}
	return n.summary() + " (" + strings.Join(n.named, ", ") + ")"
}
