// Package gitbug wraps the storage engine, git-bug's code copied into
// internal/gitbug/engine. It is the only package in tasker allowed to import
// it, so that the rest of the tree talks about tasks, not entities.
//
// Tasks live on the board (see open.go): a single ref, refs/tasker/data, that
// only tasker reads. git-bug's own refs, refs/bugs and refs/identities, are
// git-bug's data; tasker upgrade imports them (see import.go).
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/cache"
	"github.com/greendwin/tasker/internal/gitbug/engine/entities/bug"
	"github.com/greendwin/tasker/internal/gitbug/engine/entities/common"
	"github.com/greendwin/tasker/internal/gitbug/engine/entities/identity"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

	"github.com/greendwin/tasker/internal/task"
)

// Repo is an open handle on the task storage of one git repository.
type Repo struct {
	cache *cache.RepoCache
	// git is the repository under the cache, for what the cache does not
	// expose: the remote-tracking refs.
	git repository.Repo
	// board is the board storage under git. It is nil only for the Repo
	// mergeTracking opens over the git-bug namespace.
	board *boardStorage
	// snapshots is what Snapshots keeps from one process to the next. It is
	// nil where board is.
	snapshots *snapshotCache
	// unimported is UnimportedTickets, counted at open.
	unimported int
	// self is the identity every write is authored by, once author has
	// resolved it; authorMu guards it.
	authorMu sync.Mutex
	self     *cache.IdentityCache
	// changed and observer are set by OpenWatching alone.
	changed  chan struct{}
	observer *changeObserver
	// duringFileUses, when set, is called once FileUses has read the board and
	// before it checks that the board did not move. Tests only.
	duringFileUses func()
}

// changeObserver turns the cache's entity events into a coalescing signal.
type changeObserver struct{ ch chan struct{} }

// EntityEvent runs on the writer's or the sync worker's goroutine and must not
// block, so a signal that is already pending absorbs this one.
func (o *changeObserver) EntityEvent(cache.EntityEventType, string, string, entity.Id) {
	select {
	case o.ch <- struct{}{}:
	default:
	}
}

// Open discovers the git repository containing dir — searching dir and its
// parents — and opens the git-bug cache on top of it. The caller must Close
// the returned Repo.
func Open(dir string) (*Repo, error) {
	// A nil change source is what a one-shot command wants: the cache sees
	// every change made before it loaded, and does not watch for more.
	return open(dir, func(string) repository.ChangeSource { return nil })
}

// OpenWatching is Open for a long-lived reader: the cache follows the refs
// other processes write, watching them where the filesystem allows and
// polling every poll otherwise, and Changed signals each change it sees.
// git-bug takes no lock, so other processes keep writing meanwhile.
func OpenWatching(dir string, poll time.Duration) (*Repo, error) {
	return openWatching(dir, func(gitDir string) repository.ChangeSource {
		return repository.NewAutoSource(gitDir, poll)
	}, watchBackstop)
}

// openWatching is OpenWatching over any change source, so a test can stand in
// for the filesystem watcher. The board is compared every backstop besides.
func openWatching(dir string, source func(gitDir string) repository.ChangeSource, backstop time.Duration) (*Repo, error) {
	r, err := open(dir, func(gitDir string) repository.ChangeSource {
		return repository.Merge(source(gitDir), repository.Periodic(backstop))
	})
	if err != nil {
		return nil, err
	}
	r.changed = make(chan struct{}, 1)
	r.observer = &changeObserver{ch: r.changed}
	r.cache.Bugs().RegisterObserver("", r.observer)
	return r, nil
}

// Changed delivers a value after the tasks change, several changes in a row
// coalescing into one. It is nil for a Repo from Open, and it is never
// closed.
func (r *Repo) Changed() <-chan struct{} {
	if r.changed == nil {
		return nil
	}
	return r.changed
}

// UnimportedTickets is how many git-bug tickets the local refs/bugs held when
// the repository was opened without refs/tasker/data: tickets tasker does not
// show until tasker upgrade imports them. Once the board exists it is 0.
func (r *Repo) UnimportedTickets() int { return r.unimported }

// Close releases the cache and the underlying git repository.
func (r *Repo) Close() error {
	if r.observer != nil {
		// The channel stays open: the cache may still call the observer
		// while it shuts down.
		r.cache.Bugs().UnregisterObserver(r.observer)
	}
	if r.snapshots != nil {
		if _, tree, err := r.board.ref.tip(context.Background()); err == nil {
			r.snapshots.save(tree)
		}
	}
	return r.cache.Close()
}

// BoardTip is the commit refs/tasker/data points at, read from git and not
// from the cache: "" when there is no board. A reader that kept the board
// open compares it with LoadedTip to learn that another process wrote, without
// waiting for the cache to follow.
func (r *Repo) BoardTip() (string, error) {
	if r.board == nil {
		return "", nil
	}
	commit, _, err := r.board.ref.tip(context.Background())
	return string(commit), err
}

// LoadedTip is the board commit this Repo was opened at, moved on by its own
// writes for as long as nothing else wrote before them. Once another process
// has written it stays behind BoardTip, whatever this Repo writes on top.
func (r *Repo) LoadedTip() string {
	if r.board == nil {
		return ""
	}
	return string(r.board.loadedTip())
}

// Snapshots returns the current state of every task in the repository that
// this build can read, other processes' writes included, ordered by id. The
// order carries no meaning beyond being stable; callers that want a meaningful
// order sort for themselves.
//
// A task that cannot be read does not fail the read: it is listed, sorted by
// id, beside the snapshots. It is Newer when a newer tasker wrote it,
// and otherwise damaged, with the load error as Reason, or no Reason
// when the cache never held it. A task that vanished while reading is in
// neither.
//
// A task whose head has a snapshot in the cache (see snapshots.go) is not read
// from git, so damage to its stored data goes unnoticed here; a write to it
// still fails.
func (r *Repo) Snapshots() ([]task.Snapshot, []task.Unreadable, error) {
	ctx := context.Background()

	// Before the heads: a write in between makes the read look older, not newer.
	_, tree, _ := r.board.ref.tip(ctx)
	refs, err := r.board.ListRefs(ctx, bugsNamespace)
	hidden := r.board.hidden(bugsNamespace)
	if err != nil {
		return nil, nil, fmt.Errorf("tasker: listing tasks: %w", err)
	}

	indexed := map[string]bool{}
	for _, id := range r.cache.Bugs().AllIds() {
		indexed[id.String()] = true
	}

	caching := r.snapshots.serves(ctx, r.board)
	read := make(map[repository.Hash]task.Snapshot, len(refs))

	snaps := make([]task.Snapshot, 0, len(refs))
	var unreadable []task.Unreadable
	for key, head := range refs {
		if caching {
			if kept, ok := r.snapshots.at(head); ok && kept.ID == key {
				read[head] = kept
				snaps = append(snaps, kept)
				continue
			}
		}
		snap, at, err := r.taskAt(ctx, entity.Id(key), head)
		if errors.Is(err, errVanished) {
			continue
		}
		if err != nil {
			u := task.Unreadable{ID: key}
			if indexed[key] {
				u.Reason = err.Error()
			}
			unreadable = append(unreadable, u)
			continue
		}
		out := toTaskSnapshot(snap)
		read[at] = out
		snaps = append(snaps, out)
	}
	if caching {
		r.snapshots.keep(read, tree)
	}
	sort.Slice(snaps, func(i, j int) bool { return snaps[i].ID < snaps[j].ID })
	for _, id := range hidden {
		unreadable = append(unreadable, task.Unreadable{ID: id, Newer: true})
	}
	sort.Slice(unreadable, func(i, j int) bool { return unreadable[i].ID < unreadable[j].ID })
	return snaps, unreadable, nil
}

// errVanished is taskAt's error for a task that left the board while it was
// being read.
var errVanished = errors.New("the task is not on the board")

// taskAt is the state of a task whose head on the board is head, and the head
// it was read at, a later one if the task has moved on since. The cache does
// not follow another process's writes, or follows them late, so its copy is
// only used when it was read at head; otherwise the task is read from git. The
// snapshot must not be modified.
func (r *Repo) taskAt(ctx context.Context, id entity.Id, head repository.Hash) (*bug.Snapshot, repository.Hash, error) {
	cached, err := r.cache.Bugs().Resolve(ctx, id)
	if err == nil {
		// The copy can move on meanwhile, so head must be its head on both
		// sides of taking the snapshot.
		if cached.LastCommit() == head {
			if snap := cached.Snapshot(); cached.LastCommit() == head {
				return snap, head, nil
			}
		}
		var b *bug.Bug
		if b, err = bug.Read(ctx, r.git, id); err == nil {
			return b.Compile(), b.LastCommit(), nil
		}
	}
	if _, refErr := r.git.ResolveRef(ctx, bugsNamespace, id.String()); errors.Is(refErr, repository.ErrNotFound) {
		return nil, "", errVanished
	}
	return nil, "", err
}

// OperationCount returns the number of operations in one task's log: the
// create operation plus every label, title, description or state change
// written since. It exists for tests that need to assert that a command wrote
// exactly one operation against a task — internal/gitbug is the only package
// that can see the operation log, so the count cannot be taken anywhere
// else.
func (r *Repo) OperationCount(id string) (int, error) {
	ctx := context.Background()

	_, now, err := r.toWrite(ctx, id)
	if err != nil {
		return 0, err
	}
	return len(now.Operations), nil
}

// toTaskSnapshot maps a git-bug snapshot onto the storage-independent model.
// git-bug models the create message as the first comment; tasker models it as
// the description, so it is lifted out and not repeated in Comments.
func toTaskSnapshot(snap *bug.Snapshot) task.Snapshot {
	out := task.Snapshot{
		ID:        snap.Id().String(),
		Title:     snap.Title,
		Closed:    snap.Status == common.ClosedStatus,
		CreatedAt: snap.CreateTime,
	}

	out.Labels = labelsInAdditionOrder(snap)

	// A Comment does not expose its own timestamp; the matching timeline item
	// does, keyed by the same combined id.
	times := commentTimes(snap)
	for i, comment := range snap.Comments {
		if i == 0 {
			out.Description = comment.Message
			continue
		}
		out.Comments = append(out.Comments, task.Comment{
			Author: displayName(comment.Author),
			Body:   comment.Message,
			At:     times[comment.CombinedId()],
		})
	}

	return out
}

// labelsInAdditionOrder is snap's labels ordered by the operation that last
// added each of them, which is what task.Snapshot.Labels promises. git-bug
// keeps snap.Labels as a lexicographically sorted set, which says nothing
// about which of two writes of the same reserved field is the newer one;
// snap.Operations is the entity's operation DAG already linearised, which
// git-bug derives from the operations' Lamport clocks with the operation id
// as the tiebreak, so it is the same sequence on every machine that reads
// the same refs.
//
// A label is keyed by its *latest* addition, not its first, so a label
// removed and added again sorts where the re-addition put it. A label no
// operation added should not exist — the create operation carries no labels,
// so every label on an entity arrived through a LabelChangeOperation — but
// if one ever did it keeps its existing position ahead of every label an
// operation added, rather than being dropped from the snapshot entirely.
func labelsInAdditionOrder(snap *bug.Snapshot) []string {
	addedAt := make(map[string]int, len(snap.Labels))
	for i, op := range snap.Operations {
		change, ok := op.(*bug.LabelChangeOperation)
		if !ok {
			continue
		}
		for _, label := range change.Added {
			addedAt[label.String()] = i
		}
	}

	var labels []string
	for _, label := range snap.Labels {
		labels = append(labels, label.String())
	}
	sort.SliceStable(labels, func(i, j int) bool {
		ai, oki := addedAt[labels[i]]
		aj, okj := addedAt[labels[j]]
		if oki != okj {
			return okj
		}
		return ai < aj
	})
	return labels
}

func commentTimes(snap *bug.Snapshot) map[entity.CombinedId]time.Time {
	times := make(map[entity.CombinedId]time.Time, len(snap.Comments))
	// CommentTimelineItem is never in the timeline on its own: it is embedded by
	// value in the two items that carry a comment, so each concrete type has to
	// be named.
	for _, item := range snap.Timeline {
		switch it := item.(type) {
		case *bug.CreateTimelineItem:
			times[it.CombinedId()] = it.CreatedAt.Time()
		case *bug.AddCommentTimelineItem:
			times[it.CombinedId()] = it.CreatedAt.Time()
		}
	}
	return times
}

func displayName(author identity.Interface) string {
	if author == nil {
		return ""
	}
	return author.DisplayName()
}
