// Package app binds storage to the model: it opens one repository and keeps
// the board built from it. Commands talk to an App rather than to gitbug, so
// the command layer never has to know how a task is stored.
package app

import (
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/task"
)

// App is one open repository and the board currently read from it.
type App struct {
	repo  *gitbug.Repo
	board *task.Board
	// rand is where alias allocation draws from. It is a field rather than
	// the global source so that a test can seed it and get the same aliases
	// every run.
	rand *rand.Rand
	// remove, when set, wraps each removal of a task or category:
	// SetRemoveForTest's seam for one that fails part-way through a run.
	remove func(id string, next func(string) error) error
	// writeHook, when set, wraps each status write: SetWriteForTest's seam
	// for a status write that fails part-way.
	writeHook func(id string, to task.Status, next func() error) error
	// placeHook, when set, wraps each placement write (a move's or order's
	// SetLabels, a create's Create): SetPlaceForTest's seam.
	placeHook func(id string, next func() error) error
	// reloadHook, when set, wraps every reload that follows a write
	// (reloadAfterWrite): SetReloadForTest's seam.
	reloadHook func(next func() error) error
	// fileLabelsHook, when set, wraps the label write of an attach or a
	// replace: SetFileLabelsForTest's seam.
	fileLabelsHook func(next func() error) error
	// fileNow, when set, replaces the clock for files: SetFileNowForTest's seam.
	fileNow func() time.Time
	// heldFiles is the files held here, nil until asked for, and heldAt when
	// they were listed; RefreshFiles forgets both.
	heldFiles map[string]int64
	heldAt    time.Time
	// cleanupScan, when set, is called after CleanupReport read the files held
	// here and before it reads the board: SetCleanupScanForTest's seam.
	cleanupScan func()
	// cleanupWrite, when set, runs in Cleanup before the marks are written, and
	// closedAt replaces when a ticket was closed. Tests only.
	cleanupWrite func()
	closedAt     func(id string) (at time.Time, ok bool, err error)
	// closeHook, when set, wraps Close. Tests only.
	closeHook func(next func() error) error
	// scope is which command scope Command has open, scopeNone outside one.
	scope scopeKind
	// lastStep is what LastStep returns.
	lastStep task.Step
	// snaps is what the board was built from: Heal trims its repairs against
	// the stored state the board was read from, without reading it again.
	// Conversions write before the repairs are trimmed, so snaps predates
	// them. That is sound because no repair touches the t:cat:<slug> label a
	// conversion swaps on the same story: repoint and the deleted-category
	// pass act on slugs naming a live, closed or loser category, while
	// conversions cover only slugs no live category claims. netRepairs's trim
	// against the stored snapshot relies on this. Repairs are trimmed,
	// conversions are not: a conversion always writes.
	snaps []task.Snapshot
	// tip is the board's tip from just before snaps was read, so a write that
	// landed meanwhile shows as a moved tip; or the commit that tip was then
	// squashed into (see end).
	tip string
}

// place runs one placement write through placeHook when a test set one.
func (a *App) place(id string, write func() error) error {
	if a.placeHook != nil {
		return a.placeHook(id, write)
	}
	return write()
}

// Open discovers the repository containing dir — searching dir and its
// parents, so tasker works from anywhere inside a checkout — and loads its
// board. The caller must Close the returned App.
func Open(dir string) (*App, error) {
	return OpenWithRand(dir, rand.New(rand.NewSource(time.Now().UnixNano())))
}

// OpenWithRand is Open with the randomness alias allocation uses supplied by
// the caller, which is what makes a created task's alias predictable under
// test.
func OpenWithRand(dir string, r *rand.Rand) (*App, error) {
	repo, err := gitbug.Open(dir)
	if err != nil {
		return nil, err
	}

	a := &App{repo: repo, rand: r}
	if err := a.Reload(); err != nil {
		_ = repo.Close()
		return nil, err
	}
	return a, nil
}

// watchPoll is how often a watching App polls the refs on a filesystem where
// they cannot be watched.
const watchPoll = 2 * time.Second

// OpenWatching is Open for a long-lived reader such as the TUI: Changed
// signals when another process changes the tasks, after which Reload sees it.
func OpenWatching(dir string) (*App, error) {
	repo, err := gitbug.OpenWatching(dir, watchPoll)
	if err != nil {
		return nil, err
	}
	a := &App{repo: repo, rand: rand.New(rand.NewSource(time.Now().UnixNano()))}
	if err := a.Reload(); err != nil {
		_ = repo.Close()
		return nil, err
	}
	return a, nil
}

// Changed delivers a value after the tasks change in the repository; it is
// nil on an App from Open.
func (a *App) Changed() <-chan struct{} { return a.repo.Changed() }

// BoardTip is the commit the board ref points at now, "" with no board.
func (a *App) BoardTip() (string, error) { return a.repo.BoardTip() }

// LoadedTip is the commit BoardTip gives while only this App has written
// since it was opened.
func (a *App) LoadedTip() string { return a.repo.LoadedTip() }

// LetGo lets Ctrl+C act again before a Command that has already written waits
// for the user; its next write holds it again.
func (a *App) LetGo() { a.repo.LetGo() }

// Close releases the repository.
func (a *App) Close() error {
	if a.closeHook != nil {
		return a.closeHook(a.repo.Close)
	}
	return a.repo.Close()
}

// UnimportedTickets is how many git-bug tickets are not on the board: those
// under refs/bugs when the repository was opened without a board, 0 once the
// board exists.
func (a *App) UnimportedTickets() int { return a.repo.UnimportedTickets() }

// Board is the board as of the last load. It is never nil on an App that
// Open returned.
func (a *App) Board() *task.Board {
	return a.board
}

// ErrReadBack is the errors.Is target for a write that landed but whose
// board could not be read back afterwards. The cause is wrapped alongside it,
// so errors.Is finds both. It is task.ErrReadBack, which is where a package
// that only recognises it looks.
var ErrReadBack = task.ErrReadBack

// reloadAfterWrite is the Reload every command makes after it has written,
// through reloadHook when a test set one. A failure is ErrReadBack wrapping
// the cause: the write itself landed, and the caller reports what it set.
func (a *App) reloadAfterWrite() error {
	reload := a.Reload
	if a.reloadHook != nil {
		reload = func() error { return a.reloadHook(a.Reload) }
	}
	if err := reload(); err != nil {
		return fmt.Errorf("%w: %w", ErrReadBack, readBackCause{err})
	}
	return nil
}

// readBackCause is the cause of a failed read-back, named inside the
// ErrReadBack message: its text drops the cause's own "tasker: " prefix, which
// the message already carries, and the cause stays wrapped for errors.Is/As.
type readBackCause struct{ err error }

func (c readBackCause) Error() string {
	return strings.TrimPrefix(c.err.Error(), "tasker: ")
}

func (c readBackCause) Unwrap() error { return c.err }

// Reload rebuilds the board from the repository, replacing the one Board
// returns. A command that writes calls it to see its own writes.
func (a *App) Reload() error {
	a.RefreshFiles()
	tip, err := a.repo.BoardTip()
	if err != nil {
		return err
	}
	snaps, unreadable, err := a.repo.Snapshots()
	if err != nil {
		return err
	}
	a.board = task.NewBoardWith(snaps, unreadable)
	a.snaps = snaps
	a.tip = tip
	return nil
}

// reloadIfMoved is Reload when the board's tip moved since the last load.
func (a *App) reloadIfMoved() error {
	tip, err := a.repo.BoardTip()
	if err != nil || tip == a.tip {
		return err
	}
	return a.Reload()
}
