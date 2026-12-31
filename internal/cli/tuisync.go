package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/tui"
)

// stopNoticeAfter is how long the TUI's sync may take to stop before tasker
// says what it waits for.
const stopNoticeAfter = time.Second

// tuiSync runs the TUI's syncs. The TUI abandons what it runs in the
// background when it quits, so this owns the sync's context, and stop waits
// for the sync. It opens the board itself: the TUI's app is not for another
// goroutine.
type tuiSync struct {
	dir    string
	sync   func(o gitbug.SyncOptions) (gitbug.SyncResult, error)
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	stopped bool
	// done is closed when the running sync has ended, and is nil when none
	// runs. end is how it ended, to be read once done is closed.
	done chan struct{}
	end  syncEnd
}

// syncEnd is how a sync of the TUI ended: its status line, and what it moved.
type syncEnd struct {
	line        tui.SyncResult
	summary     string // the summary line of what moved, "" when nothing did
	interrupted bool
	failed      bool // the line is an error, not a warning
}

func newTUISync(e *env) *tuiSync {
	ctx, cancel := context.WithCancel(context.Background())
	return &tuiSync{dir: e.dir, sync: e.sync, ctx: ctx, cancel: cancel}
}

// run syncs with the default remote, without ever prompting, and returns the
// status line. After stop it does nothing.
func (s *tuiSync) run() tui.SyncResult {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return tui.SyncResult{}
	}
	done := make(chan struct{})
	s.done = done
	s.mu.Unlock()

	check := startUpdateCheck(s.ctx, s.dir)
	res, err := s.sync(gitbug.SyncOptions{NoPrompt: true, Context: s.ctx})
	end := tuiSyncEnd(s.dir, res, err)
	// What a check finds is kept; the TUI asks for it once the sync is over.
	if err != nil {
		check.drop()
	} else {
		check.wait()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.end = end
	if !s.stopped {
		s.done = nil // stop has nothing to wait for or to say
	}
	close(done)
	return end.line
}

// stop cancels a running sync and waits until it has ended; no other starts.
// It is called with the TUI's screen closed, and prints only what the user
// would otherwise miss: that a sync which moved a board did so, and that
// tasker still waits when git takes long to stop.
func (s *tuiSync) stop(e *env) {
	s.mu.Lock()
	s.stopped = true
	done := s.done
	s.mu.Unlock()
	s.cancel()
	if done == nil {
		return
	}
	notice := stopNoticeAfter
	if e.stopNotice != 0 {
		notice = e.stopNotice
	}
	select {
	case <-done:
	case <-time.After(notice):
		fmt.Fprintln(e.stderr, "tasker: stopping the sync…")
		<-done
	}
	switch {
	case s.end.summary == "":
	case s.end.interrupted || !s.end.line.Warn:
		fmt.Fprintln(e.stdout, render.NewStyles(e.color()).Success(s.end.summary))
	case s.end.failed:
		printError(e, errors.New(s.end.line.Text))
	default:
		fmt.Fprintln(e.stderr, "tasker: "+s.end.line.Text)
	}
}

// tuiSyncEnd words what a sync of the board in dir returned.
func tuiSyncEnd(dir string, res gitbug.SyncResult, err error) syncEnd {
	var partial *gitbug.PartialSyncError
	var merge *gitbug.MergeFailedError
	switch {
	case errors.As(err, &merge):
		res = merge.Merged
	case errors.As(err, &partial):
		res = partial.Result
	}
	moved := ""
	if res.Moved() || err == nil {
		_ = readBoard(func() (*app.App, error) { return app.Open(dir) }, func(b *task.Board) {
			moved = syncMoved(res, b)
		})
	}
	end := syncEnd{failed: err != nil, interrupted: errors.Is(err, gitbug.ErrSyncInterrupted)}
	if res.Moved() {
		end.summary = syncSummary(res, moved)
	}
	if err == nil {
		text := strings.Join(append([]string{syncStatusText(res, moved)}, res.Warnings...), " · ")
		end.line = tui.SyncResult{Text: text, Warn: len(res.Warnings) > 0}
		return end
	}
	text := tuiSyncError(err)
	if res.Moved() {
		text = moved + ", then: " + text
	}
	end.line = tui.SyncResult{Text: text, Warn: true}
	return end
}

// tuiSyncError is err as the status bar says it: where the command's error
// has several lines, what happened and where to read them, then what the sync
// said of the files.
func tuiSyncError(err error) string {
	var merge *gitbug.MergeFailedError
	var old *gitbug.OldTicketsError
	var mended *gitbug.MendedError
	switch {
	case errors.As(err, &merge):
		them := "them"
		if len(merge.Failed) == 1 {
			them = "it"
		}
		text := strings.Replace(merge.Summary(), " from "+merge.Remote, "", 1) + "; run tasker sync to see " + them
		return strings.Join(append([]string{text}, merge.Merged.Warnings...), " · ")
	case errors.As(err, &old):
		text := old.Remote + " has old tickets; run tasker sync to see how to import them"
		if errors.As(err, &mended) {
			text = strings.Join(append([]string{text}, mended.Mended...), " · ")
		}
		return text
	}
	return strings.TrimPrefix(err.Error(), "tasker: ")
}

// tuiUnsynced is how many tasks and categories the default remote was not
// sent, and its name. A count that fails, as without a remote, is "", 0: F5
// says why.
func tuiUnsynced(dir string) (remote string, n int) {
	res, err := app.Unsynced(dir, "")
	if err != nil {
		return "", 0
	}
	return res.Remote, len(res.IDs)
}
