package gitbug

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-billy/v5/osfs"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/go-git/go-git/v5/storage/filesystem/dotgit"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

	"github.com/greendwin/tasker/internal/interrupt"
)

const (
	boardRefNamespace = "tasker"
	boardRefKey       = "data"
	shortKeyLen       = 7
	boardRefName      = "refs/" + boardRefNamespace + "/" + boardRefKey
)

// commitIdentity is the author and committer of board commits.
type commitIdentity struct{ Name, Email string }

// sanitizeIdentity makes who safe to write into a commit header: git fsck
// rejects a name or email holding '<', '>' or a line break. Each part is
// trimmed, stripped of those characters and trimmed again; an empty part
// falls back to tasker / tasker@localhost.
func sanitizeIdentity(who commitIdentity) commitIdentity {
	clean := func(s, fallback string) string {
		s = strings.TrimSpace(s)
		s = strings.NewReplacer("<", "", ">", "", "\r", "", "\n", "").Replace(s)
		if s = strings.TrimSpace(s); s == "" {
			return fallback
		}
		return s
	}
	return commitIdentity{Name: clean(who.Name, "tasker"), Email: clean(who.Email, "tasker@localhost")}
}

// boardRef is a board's ref, refs/tasker/data for the ordinary board: the tip
// of the board's commit chain, and the means to write board commits.
type boardRef struct {
	git *repository.GoGitRepo
	// objects is write-only: it stores board commit objects.
	objects *filesystem.ObjectStorage
	// gitDir is the common git directory the ref lives in.
	gitDir string
	// configDir is the directory the git config is read from: the one given to
	// loadConfig, a worktree or a git directory.
	configDir string
	// ns and key name the ref: refs/<ns>/<key>.
	ns, key string
	// beforeUpdate, when set, is called before every UpdateRef of a move, and its
	// error taken for UpdateRef's. Tests only.
	beforeUpdate func() error

	// lastTip and lastTree are the board commit read last and its tree, under
	// tipMu: a commit never changes, so tip reads each only once.
	tipMu             sync.Mutex
	lastTip, lastTree repository.Hash
}

// openBoardRef prepares board commits and ref moves on refs/tasker/data. gitDir
// must be the common git directory (git rev-parse --git-common-dir), shared by
// every worktree, and the same one git was opened on. configDir is where the
// git config is read from (see loadConfig). No go-git repository is opened.
func openBoardRef(git *repository.GoGitRepo, gitDir, configDir string) *boardRef {
	return openBoardRefAt(git, gitDir, configDir, boardRefNamespace, boardRefKey)
}

// openBoardRefAt is openBoardRef for the ref refs/<ns>/<key>.
func openBoardRefAt(git *repository.GoGitRepo, gitDir, configDir, ns, key string) *boardRef {
	objects := filesystem.NewObjectStorage(dotgit.New(osfs.New(gitDir)), cache.NewObjectLRUDefault())
	return &boardRef{git: git, objects: objects, gitDir: gitDir, configDir: configDir, ns: ns, key: key}
}

// name is the full ref name, as error texts show it.
func (b *boardRef) name() string { return "refs/" + b.ns + "/" + b.key }

// resolveRef is git.ResolveRef for refs/<ns>/<key>, except that a ref whose file
// cannot be read is an error, after a wait of up to renameRetryWindow: Windows
// can refuse to open it for a moment while another process replaces it. go-git
// drops that error and answers from packed-refs, so a board there looked absent,
// and a write then replaced it with a new one.
func resolveRef(ctx context.Context, git *repository.GoGitRepo, gitDir, ns, key string) (repository.Hash, error) {
	path := filepath.Join(gitDir, "refs", filepath.FromSlash(ns), key)
	for giveUp := time.Now().Add(renameRetryWindow); ; {
		text, err := readShared(path)
		if h := strings.TrimSpace(text); err == nil && validHash(h) {
			return repository.Hash(h), ctx.Err()
		}
		if err == nil || errors.Is(err, os.ErrNotExist) {
			break // packed, absent, or a file for git-bug to judge
		}
		if info, statErr := os.Stat(path); statErr == nil && info.IsDir() {
			break // left empty by git, which allows a packed ref beside it
		}
		if time.Now().After(giveUp) {
			return "", err
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(renameRetryPause):
		}
	}
	return git.ResolveRef(ctx, ns, key)
}

// tip returns the board commit and its tree; both are "" when the ref is absent.
func (b *boardRef) tip(ctx context.Context) (commit, tree repository.Hash, err error) {
	commit, err = resolveRef(ctx, b.git, b.gitDir, b.ns, b.key)
	if errors.Is(err, repository.ErrNotFound) {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("tasker: %s: %w", b.name(), err)
	}
	b.tipMu.Lock()
	defer b.tipMu.Unlock()
	if commit != b.lastTip {
		c, err := b.git.ReadCommit(ctx, commit)
		if err != nil {
			return "", "", fmt.Errorf("tasker: %s: %w", b.name(), err)
		}
		b.lastTip, b.lastTree = commit, c.TreeHash
	}
	return commit, b.lastTree, nil
}

// commit stores a board commit authored and committed by who on tree. An
// empty parent makes it a root commit.
func (b *boardRef) commit(ctx context.Context, tree, parent repository.Hash, msg string, who commitIdentity) (repository.Hash, error) {
	var parents []repository.Hash
	if parent != "" {
		parents = []repository.Hash{parent}
	}
	return b.commitParents(ctx, tree, parents, msg, who)
}

// commitParents is commit with any number of parents, in order; none makes
// a root commit.
func (b *boardRef) commitParents(ctx context.Context, tree repository.Hash, parents []repository.Hash, msg string, who commitIdentity) (repository.Hash, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	sig := object.Signature{Name: who.Name, Email: who.Email, When: time.Now()}
	c := object.Commit{
		Author:    sig,
		Committer: sig,
		Message:   msg,
		TreeHash:  plumbing.NewHash(tree.String()),
	}
	for _, p := range parents {
		c.ParentHashes = append(c.ParentHashes, plumbing.NewHash(p.String()))
	}
	obj := &plumbing.MemoryObject{}
	if err := c.Encode(obj); err != nil {
		return "", fmt.Errorf("tasker: encoding the board commit: %w", err)
	}
	h, err := b.objects.SetEncodedObject(obj)
	if err != nil {
		return "", fmt.Errorf("tasker: storing the board commit: %w", err)
	}
	return repository.Hash(h.String()), nil
}

// move points the board ref at next if it still points at old ("" means it
// must not exist). It fails with repository.ErrRefChanged otherwise. Ctrl+C
// is held while the ref moves, so it never leaves the ref's lock file behind.
// A rename Windows refuses while another process reads the ref is tried
// again for up to renameRetryWindow: each try compares old afresh under a new
// lock, so a retry is safe. A cancelled ctx ends the wait and is returned as
// ctx.Err().
//
// UpdateRef ignores that Windows can also refuse to remove its lock file, which
// would fail every later write, so a try that had the lock waits up to another
// renameRetryWindow until it is gone. One that is still there then is remembered
// (see leftLocks), and dropped by the next try that finds it in its way, in this
// move or a later one. UpdateRef gives up on a lock others hold
// after a second, which busy writers can exceed on a loaded machine; move goes
// on until the lock looks left behind (see lockWait). So a move can take many
// seconds.
//
// next must be a commit this process made or had: a lock that holds it is then
// this process's. See moveShared for others.
func (b *boardRef) move(ctx context.Context, old, next repository.Hash) error {
	return b.moveRef(ctx, old, next, true)
}

// moveShared is move for a next that another process may be moving the ref to
// as well, such as a fetched tip. A lock that holds it may be the other's, so
// moveShared keeps those moves apart with a lock of their own; when it cannot
// get that one, a lock file that Windows refused to remove stays.
func (b *boardRef) moveShared(ctx context.Context, old, next repository.Hash) error {
	defer interrupt.Hold()()
	release, alone := lockSharedMoves(ctx, b.gitDir)
	defer release()
	return b.moveRef(ctx, old, next, alone)
}

func (b *boardRef) moveRef(ctx context.Context, old, next repository.Hash, own bool) error {
	defer interrupt.Hold()()
	if duringMove != nil {
		duringMove()
	}
	lock := filepath.Join(b.gitDir, filepath.FromSlash(b.name())+".lock")
	others := lockWait{began: time.Now()}
	var deadline time.Time // of what Windows refuses, from the first
	for {
		err := b.updateRef(ctx, old, next)
		if err == nil {
			return nil
		}
		refused := lockRefused(err)
		if lockHeld(err) {
			deadline = time.Time{} // somebody else's turn, which others bounds
			if leftLocks.drop(lock) {
				continue
			}
			from := time.Now()
			held, readErr := readShared(lock)
			if !others.stale(from, time.Now(), held, readErr == nil) {
				continue // UpdateRef paused between its own tries
			}
			if beingDeleted(readErr) {
				return fmt.Errorf("can't update %s: %s was removed, but another program still has it open; try again when it has let go", b.name(), lock)
			}
		} else if !refused && own && !dropOwnLockSoon(lock, next) { // this try had the lock
			leftLocks.add(lock, next)
		}
		if !refused && !renameRefused(err) {
			return err
		}
		if deadline.IsZero() {
			deadline = time.Now().Add(renameRetryWindow)
		}
		if time.Now().After(deadline) {
			return err
		}
		if onRenameRefused != nil {
			onRenameRefused()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(renameRetryPause):
		}
	}
}

func (b *boardRef) updateRef(ctx context.Context, old, next repository.Hash) error {
	if b.beforeUpdate != nil {
		if err := b.beforeUpdate(); err != nil {
			return err
		}
	}
	return b.git.UpdateRef(ctx, b.ns, b.key, old, next)
}

// dropOwnLockSoon is dropOwnLock tried for up to renameRetryWindow, whatever
// the move's ctx says: a lock left behind is worse. It reports whether the lock
// is gone or another's.
func dropOwnLockSoon(lock string, next repository.Hash) bool {
	for giveUp := time.Now().Add(renameRetryWindow); dropOwnLock(lock, next) != nil; {
		if time.Now().After(giveUp) {
			return false
		}
		time.Sleep(renameRetryPause)
	}
	return true
}

// leftLocks are the lock files this process could not remove.
var leftLocks lockLeftovers

// lockLeftovers is, by path, what the lock files left behind hold.
type lockLeftovers struct {
	mu sync.Mutex
	m  map[string][]repository.Hash
}

func (l *lockLeftovers) add(lock string, next repository.Hash) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string][]repository.Hash{}
	}
	if !slices.Contains(l.m[lock], next) {
		l.m[lock] = append(l.m[lock], next)
	}
}

// drop removes the lock file at lock if it is one left behind. It reports
// whether there was one to remove and none is left.
func (l *lockLeftovers) drop(lock string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.m[lock]) == 0 {
		return false
	}
	for _, next := range l.m[lock] {
		if !dropOwnLockSoon(lock, next) {
			return false
		}
	}
	delete(l.m, lock)
	return true
}

// lockWait tells a lock left behind from one that writers take in turn. A lock
// holds the commit its writer moves the ref to, so another content is another
// writer. Time alone does not tell: on a loaded Windows machine one file
// operation can take seconds, the holder's as well as ours.
type lockWait struct {
	began time.Time
	// since is when held was first read, zero while no lock is known.
	since time.Time
	held  string
}

// stale takes in a look at the lock, made between from and to, which read held;
// ok is false when there was no lock to read. It reports whether to give up:
// the same lock was there lockWaitWindow ago, or the wait took lockWaitMost.
func (w *lockWait) stale(from, to time.Time, held string, ok bool) bool {
	switch {
	case !ok:
		w.since = time.Time{}
	case w.since.IsZero() || held != w.held:
		w.since, w.held = to, held
	case from.Sub(w.since) >= lockWaitWindow:
		return true
	}
	return from.Sub(w.began) >= lockWaitMost
}

// lockHeld reports whether err is UpdateRef giving up on a lock file that
// stayed. git-bug has no error value for it.
func lockHeld(err error) bool {
	return strings.Contains(err.Error(), ".lock exists: another process is updating refs")
}

const (
	// lockWaitWindow is how long one and the same lock may stay before move
	// takes it for left behind; the error that names it is delayed by as much.
	lockWaitWindow = 5 * time.Second
	// lockWaitMost bounds how long move waits while others take the lock in turn.
	lockWaitMost = 30 * time.Second
	// renameRetryWindow bounds how long move waits out a refused rename; a
	// reader holds the ref for microseconds, so running out means it stays
	// refused (a read-only ref, say). It is as long for a lock file that
	// cannot be made.
	renameRetryWindow = time.Second
	// renameRetryPause is the wait between tries of what was refused.
	renameRetryPause = 5 * time.Millisecond
)

// duringMove, when set, is called by every move while the move is held. Tests only.
var duringMove func()

// onRenameRefused, when set, is called before every wait for a refused rename
// or lock.
// Tests only.
var onRenameRefused func()

// boardMessagePrefix opens the message of every board commit but a merge's and
// an import's.
const boardMessagePrefix = "tasker: "

// boardMessage is the commit message for a change to one entity: the namespace
// and the first 7 characters of its key, or the whole key when shorter. It
// ends in a newline, as git's own commit messages do.
func boardMessage(ns, key string) string {
	if len(key) > shortKeyLen {
		key = key[:shortKeyLen]
	}
	return boardMessagePrefix + ns + " " + key + "\n"
}
