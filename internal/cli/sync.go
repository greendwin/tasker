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

// syncSignals listens for the signals that stop the sync; a variable so tests
// can replace it.
var syncSignals = listenSignals

// sync is app.Sync, or syncBoard when set.
func (e *env) sync(o gitbug.SyncOptions) (gitbug.SyncResult, error) {
	if e.syncBoard != nil {
		return e.syncBoard(e.dir, o)
	}
	return app.Sync(e.dir, o)
}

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
	var verbose, status bool
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Share the board with a remote: send, receive, merge",
		Long: "Share the board, refs/tasker/data, with one remote: push it when the remote's\n" +
			"is behind, fast-forward this one when it is behind, and say what moved.\n\n" +
			"The remote is --remote, else the git config tasker.sync.remote, else origin\n" +
			"when it exists, else the only remote. The board stays out of plain git push\n" +
			"and git fetch; only sync moves it.\n\n" +
			"Boards that have both changed since they last matched are merged, task by task, and\n" +
			"the merge is sent. When a task cannot be merged, nothing is sent: what merged is kept\n" +
			"here and the tasks that failed are listed.\n\n" +
			"A remote that has no board yet but has git-bug tickets this board lacks gets\n" +
			"nothing: sync says how to import them first.\n\n" +
			"--status only says what has not been sent, compared with what the last sync saw.\n" +
			"It does not contact the remote.\n\n" +
			"In tasker tui, F5 does the same in the background, without prompting.\n\n" +
			"In a terminal, sync also asks GitHub at most once an hour whether a newer tasker is\n" +
			"released. git config --global tasker.updateCheck false turns that off.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if status {
				return e.syncStatus(remote, verbose)
			}
			// Sync handles SIGINT and SIGTERM itself: the first one stops it
			// and its scratch refs are still removed.
			defer interrupt.CallerExits()()
			// Only a terminal's user sees the hint, so only then is it asked for.
			var check *updateCheck
			if e.isTerminal(e.stderr) {
				check = startUpdateCheck(context.Background(), e.dir)
			}
			hint := false
			defer func() {
				switch {
				case check == nil:
				case !hint:
					check.drop()
				default:
					if v := check.wait(); v != "" {
						st := render.NewStyles(e.colorFor(e.stderr))
						fmt.Fprintf(e.stderr, "tasker %s is available (this is %s)\n%s",
							st.Success(v), st.Warn(newUpdateChecker(e.dir).Current),
							howTo(st, "update", howToUpdate()))
					}
				}
			}()
			ctx, got, stop := syncSignals()
			res, err := e.sync(gitbug.SyncOptions{
				Remote: remote, Stdin: cmd.InOrStdin(), Stderr: e.stderr,
				Progress: e.isTerminal(e.stderr), Context: ctx,
			})
			stop()
			sig := got()
			if err != nil {
				orig := err // what sync returned, before the reports replace it
				var p *gitbug.PartialSyncError
				var m *gitbug.MergeFailedError
				var failed error
				switch {
				case errors.As(err, &m):
					// What merged is said, then which tasks did not.
					err = e.reportMergeFailed(m, verbose, e.open)
					failed = err
					for _, w := range m.Merged.Warnings {
						printWarning(e, w)
					}
				case errors.As(err, &p):
					// What went out is said even though the sync then failed.
					_ = e.reportSync(p.Result, verbose, e.open)
				}
				// A terminal's Ctrl+C reaches git too, which can fail before
				// the signal cancels the sync: after a signal, any failure is
				// the interrupt.
				if sig != nil || errors.Is(orig, gitbug.ErrSyncInterrupted) {
					// The tasks that failed to merge are said before the interrupt.
					if failed != nil {
						fmt.Fprintln(e.stderr, failed)
					}
					return &exitStatusError{code: interrupt.ExitStatus(sig), err: gitbug.ErrSyncInterrupted}
				}
				return err
			}
			// The warnings follow the lines that say how the sync went.
			defer func() {
				for _, w := range res.Warnings {
					printWarning(e, w)
				}
			}()
			if err := e.reportSync(res, verbose, e.open); err != nil {
				return err
			}
			if sig != nil {
				// The signal came while the sync's last write was held.
				return &exitStatusError{code: interrupt.ExitStatus(sig),
					err: errors.New("tasker: interrupted after the sync finished")}
			}
			hint = true // printed last, after the warnings
			return nil
		},
	}
	cmd.Flags().StringVar(&remote, "remote", "",
		"the remote to sync with (default: git config tasker.sync.remote, origin, or the only remote)")
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false,
		"list every task received, merged and sent; with --status, not sent")
	cmd.Flags().BoolVar(&status, "status", false,
		"say what has not been sent, without contacting the remote")
	return cmd
}

// syncStatus says what the board has that remote was not sent: one line, then
// the tasks when verbose.
func (e *env) syncStatus(remote string, verbose bool) error {
	res, err := app.Unsynced(e.dir, remote)
	if err != nil {
		return err
	}
	st := render.NewStyles(e.color())
	if len(res.IDs) == 0 {
		fmt.Fprintln(e.stdout, st.Success("Nothing to send to "+res.Remote+"."))
		return nil
	}
	return e.withBoard(e.open, func(board *task.Board) {
		n := nameChanged(board, res.IDs)
		if res.Never {
			fmt.Fprintf(e.stdout, "Never synced with %s: %s not sent.\n", res.Remote, n.summary())
		} else {
			fmt.Fprintf(e.stdout, "%s not sent to %s.\n", n.summary(), res.Remote)
		}
		if !verbose {
			return
		}
		paint := refPainter(board, st, e.color())
		for _, c := range n.named {
			fmt.Fprintln(e.stdout, strings.TrimRight("  "+paint(c)+"  "+c.title, " "))
		}
	})
}

// maxSyncItems is how many task lines a sync prints without --verbose.
const maxSyncItems = 10

// reportSync says what a sync did: one summary line, then a line for each
// task received or merged (sent too when verbose), naming tasks from the
// board open returns. A board that cannot open still gets the lines, with
// the changed ids as short ids, before the open error. A sync that moved
// nothing does not open the board.
func (e *env) reportSync(res gitbug.SyncResult, verbose bool, open func() (*app.App, error)) error {
	if len(res.Received)+len(res.Merged)+len(res.Sent) == 0 {
		for _, line := range syncLines(res, nil, verbose, e.color()) {
			fmt.Fprintln(e.stdout, line)
		}
		return nil
	}
	return e.withBoard(open, func(board *task.Board) {
		for _, line := range syncLines(res, board, verbose, e.color()) {
			fmt.Fprintln(e.stdout, line)
		}
	})
}

// reportMergeFailed says what a merge that failed kept, when it kept
// anything, and returns the error naming the tasks that failed.
func (e *env) reportMergeFailed(m *gitbug.MergeFailedError, verbose bool, open func() (*app.App, error)) error {
	var msg error
	_ = e.withBoard(open, func(board *task.Board) {
		if m.Merged.Moved() {
			for _, line := range syncLines(m.Merged, board, verbose, e.color()) {
				fmt.Fprintln(e.stdout, line)
			}
		}
		msg = mergeFailedError(m, board)
	})
	return msg
}

// withBoard calls f with the board open returns, or nil when it cannot open,
// then closes it. The error is open's, or Close's.
func (e *env) withBoard(open func() (*app.App, error), f func(*task.Board)) error {
	defer func() { e.opened = nil }()
	return readBoard(open, f)
}

// readBoard is withBoard for a goroutine that must leave the env alone.
func readBoard(open func() (*app.App, error), f func(*task.Board)) error {
	a, err := open()
	if err != nil {
		f(nil)
		return err
	}
	f(a.Board())
	return a.Close()
}

// syncLists is the changed ids of a sync by what happened to them.
func syncLists(res gitbug.SyncResult) []syncList {
	return []syncList{{"received", res.Received}, {"merged", res.Merged}, {"sent", res.Sent}}
}

type syncList struct {
	verb string
	ids  []string
}

// syncMoved says what a sync moved: "received 3 tasks, sent 1 task, sent 2
// images", or "board changes only" when no task, category or image was among
// it.
func syncMoved(res gitbug.SyncResult, board *task.Board) string {
	var parts []string
	for _, l := range syncLists(res) {
		if len(l.ids) > 0 {
			parts = append(parts, l.verb+" "+nameChanged(board, l.ids).summary())
		}
	}
	for _, l := range []struct {
		verb string
		n    int
	}{{"sent", res.ImagesSent}, {"received", res.ImagesReceived}} {
		switch l.n {
		case 0:
		case 1:
			parts = append(parts, l.verb+" 1 image")
		default:
			parts = append(parts, fmt.Sprintf("%s %d images", l.verb, l.n))
		}
	}
	if len(parts) == 0 {
		return "board changes only"
	}
	return strings.Join(parts, ", ")
}

// syncSummary is the line a sync that moved what moved says ends with.
func syncSummary(res gitbug.SyncResult, moved string) string {
	s := syncStatusText(res, moved)
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

// syncStatusText is syncSummary as the TUI's status bar words it: in lower
// case and without the period, like its other messages.
func syncStatusText(res gitbug.SyncResult, moved string) string {
	if len(res.Received)+len(res.Merged)+len(res.Sent) == 0 && !res.Moved() {
		return "up to date with " + res.Remote
	}
	return fmt.Sprintf("synced with %s: %s", res.Remote, moved)
}

// refPainter paints the ref of a changed task as a row of the list does. A
// task the board lacks has only its short id, painted whole.
func refPainter(board *task.Board, st render.Styles, color bool) func(changedTask) string {
	if board == nil {
		return func(c changedTask) string { return st.Ref(c.ref) }
	}
	paint := render.HeaderRefPainter(board, render.Options{Color: color})
	return func(c changedTask) string {
		if c.task == nil {
			return st.Ref(c.ref)
		}
		return paint(c.task)
	}
}

// syncLines is what a sync says: the summary line, then the task lines.
func syncLines(res gitbug.SyncResult, board *task.Board, verbose, color bool) []string {
	st := render.NewStyles(color)
	paint := refPainter(board, st, color)
	var items []string
	for _, l := range syncLists(res) {
		if l.verb == "sent" && !verbose {
			continue
		}
		for _, c := range nameChanged(board, l.ids).named {
			items = append(items, strings.TrimRight(fmt.Sprintf("  %-8s  %s  %s", l.verb, paint(c), c.title), " "))
		}
	}
	if !verbose && len(items) > maxSyncItems {
		more := len(items) - maxSyncItems
		items = append(items[:maxSyncItems], "  "+st.Count(fmt.Sprintf("… and %d more", more)))
	}
	return append([]string{st.Success(syncSummary(res, syncMoved(res, board)))}, items...)
}

// mergeFailedError is the error a merge that failed ends with: which tasks
// failed and why, and what to do.
func mergeFailedError(m *gitbug.MergeFailedError, board *task.Board) error {
	names := make([]string, len(m.Failed))
	width := 0
	for i, f := range m.Failed {
		switch {
		case f.ID == "":
			names[i] = "(merge)"
		case f.Namespace == "identities":
			names[i] = "identity " + shortOf(f.ID)
		default:
			if n := nameChanged(board, []string{f.ID}).named; len(n) == 1 {
				names[i] = n[0].ref
			} else {
				names[i] = shortOf(f.ID)
			}
		}
		width = max(width, len(names[i]))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "tasker: %s, so nothing was sent:\n", m.Summary())
	for i, f := range m.Failed {
		fmt.Fprintf(&b, "  %-*s  %s\n", width, names[i], f.Reason)
	}
	b.WriteString("What merged is kept here. A task damaged on " + m.Remote + " is fixed there, one damaged\n")
	b.WriteString("here is fixed here: fix or remove it on that side and sync again. A task this\n")
	b.WriteString("tasker cannot read needs a newer tasker on this side.")
	return errors.New(b.String())
}

// changedNames is a set of changed ids sorted into what the board calls them.
type changedNames struct {
	named      []changedTask // readable tasks, sorted by ref
	unreadable int
	categories int
}

// changedTask is a changed task as a sync names it.
type changedTask struct {
	ref   string     // alias/id, or the short id
	title string     // "" when the board lacks the task
	task  *task.Task // nil when the board lacks the task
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
			n.named = append(n.named, changedTask{ref: shortOf(id)})
		case board.Tasks[id] != nil:
			if stubs[id] {
				n.unreadable++
			} else {
				t := board.Tasks[id]
				n.named = append(n.named, changedTask{ref: render.HeaderRef(t), title: render.StripControl(t.Title), task: t})
			}
		case board.CategoryByID[id] != nil || board.ClosedCategories[id]:
			n.categories++
		default:
			n.named = append(n.named, changedTask{ref: shortOf(id)})
		}
	}
	sort.Slice(n.named, func(i, j int) bool { return n.named[i].ref < n.named[j].ref })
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
