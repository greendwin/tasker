package cache

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/entities/identity"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
	"resenje.org/singleflight"
)

// Shared is the single loaded copy of an entity, holding its committed state and
// nothing else: what a caller stages lives in its view, see SubCache.Resolve.
type Shared interface {
	entity.Resolved
	// LastCommit returns the commit holding the committed state of the entity.
	LastCommit() repository.Hash
}

type getUserIdentityFunc func(ctx context.Context) (*IdentityCache, error)

// Actions expose a number of action functions on Entities, to give upper layers (cache) a way to normalize interactions.
// Note: ideally this wouldn't exist, the cache layer would assume that everything is an entity/dag, and directly use the
// functions from this package, but right now identities are not using that framework.
type Actions[SharedT Shared] struct {
	// ReadWithResolver reads an entity from the repository
	ReadWithResolver func(ctx context.Context, repo repository.Repo, resolvers entity.Resolvers, id entity.Id) (SharedT, error)
	// Refresh brings a loaded entity up to date with its reference, either in place
	// or by returning a replacement, which the cache then holds instead
	Refresh      func(ctx context.Context, repo repository.Repo, resolvers entity.Resolvers, shared SharedT) (SharedT, error)
	Remove       func(ctx context.Context, repo repository.Repo, id entity.Id) error
	RemoveAll    func(ctx context.Context, repo repository.Repo) error
	MergeAll     func(ctx context.Context, repo repository.Repo, resolvers entity.Resolvers, remote string, mergeAuthor identity.Interface) <-chan entity.MergeResult
	EnsureClocks func(ctx context.Context, repo repository.Repo) error
}

var _ cacheMgmt = &SubCache[Shared, entity.Resolved]{}

// SubCache holds the entities of one type: which ones there are, and a single
// loaded copy of each entity in use, see Shared. Callers get views of that copy,
// see Resolve. An entity is only read from git once it's resolved.
type SubCache[SharedT Shared, ViewT entity.Resolved] struct {
	repo      repository.Repo
	resolvers func() entity.Resolvers

	// ctx is the lifetime of the SubCache, cancelled by Close. The work done
	// for the SubCache itself rather than for a caller runs with it: Load, and
	// every sync, including the one following a commit, as the cache must
	// follow the references whatever happens to the caller.
	ctx    context.Context
	cancel context.CancelFunc

	getUserIdentity getUserIdentityFunc
	makeView        func(shared SharedT, onCommit func()) ViewT
	actions         Actions[SharedT]

	typename  string
	namespace string
	maxLoaded int

	// muSync serializes the syncs, see syncEntitiesLocked. Taken before muMaps.
	muSync sync.Mutex
	// muMaps protects the in-memory maps below, and is only held briefly.
	// seen is only written holding muSync too, so holding either is enough to
	// read it.
	muMaps sync.RWMutex
	// seen holds the commit each entity's reference was at as of the latest
	// sync: the entities the cache knows of, and what it notified of them. It is
	// nil once the SubCache is closed.
	seen map[entity.Id]repository.Hash
	// cached holds the single loaded copy of each entity in use, with its
	// committed state only, see Shared. Any of them can be evicted: a view keeps
	// working with the copy it holds.
	cached map[entity.Id]SharedT
	lru    lruIdCache
	// loading deduplicates the concurrent reads of an entity missing from
	// cached, see Resolve.
	loading singleflight.Group[entity.Id, SharedT]

	muObservers sync.RWMutex
	observers   map[Observer]string // observer --> repo name

	// syncTrigger asks the worker for a sync of what is pending, see
	// requestSync and startSyncWorker.
	syncTrigger    chan struct{}
	syncWorkerDone sync.WaitGroup
	// muSyncWorker guards the state of the worker below, and the cancellation
	// of ctx, for the worker not to start once closed. It is only held briefly.
	muSyncWorker sync.Mutex
	// syncWorkerPendingAll and syncWorkerPendingIds are what the next sync of
	// the worker covers: every entity, or those ids.
	syncWorkerPendingAll bool
	syncWorkerPendingIds map[entity.Id]struct{}
	// syncWorkerErr is the error of the latest sync of the worker, nil if it
	// succeeded.
	syncWorkerErr error
}

func NewSubCache[SharedT Shared, ViewT entity.Resolved](
	repo repository.Repo,
	resolvers func() entity.Resolvers, getUserIdentity getUserIdentityFunc,
	makeView func(shared SharedT, onCommit func()) ViewT,
	actions Actions[SharedT],
	typename, namespace string,
	maxLoaded int) *SubCache[SharedT, ViewT] {
	ctx, cancel := context.WithCancel(context.Background())
	return &SubCache[SharedT, ViewT]{
		repo:            repo,
		ctx:             ctx,
		cancel:          cancel,
		resolvers:       resolvers,
		getUserIdentity: getUserIdentity,
		makeView:        makeView,
		actions:         actions,
		typename:        typename,
		namespace:       namespace,
		maxLoaded:       maxLoaded,
		seen:            make(map[entity.Id]repository.Hash),
		cached:          make(map[entity.Id]SharedT),
		syncTrigger:     make(chan struct{}, 1),
		lru:             newLRUIdCache(),
	}
}

func (sc *SubCache[SharedT, ViewT]) Typename() string {
	return sc.typename
}

// EnsureClocks makes sure that the clocks of the entities are usable, rebuilding
// them if not. See dag.EnsureClocks.
func (sc *SubCache[SharedT, ViewT]) EnsureClocks() error {
	return sc.actions.EnsureClocks(sc.ctx, sc.repo)
}

// Load lists the entities of the repository. The sync worker is to be started
// once every subcache loaded, see startSyncWorker.
func (sc *SubCache[SharedT, ViewT]) Load() error {
	return sc.syncAll()
}

func (sc *SubCache[SharedT, ViewT]) SetCacheSize(size int) {
	sc.muMaps.Lock()
	sc.maxLoaded = size
	sc.muMaps.Unlock()
	sc.evictIfNeeded()
}

func (sc *SubCache[SharedT, ViewT]) Close() error {
	sc.closeSyncWorker()

	sc.muSync.Lock()
	defer sc.muSync.Unlock()
	sc.muMaps.Lock()
	defer sc.muMaps.Unlock()
	// a nil map marks the SubCache as closed
	sc.seen = nil
	sc.cached = make(map[entity.Id]SharedT)
	return nil
}

func (sc *SubCache[SharedT, ViewT]) RegisterObserver(repoName string, observer Observer) {
	sc.muObservers.Lock()
	defer sc.muObservers.Unlock()
	if sc.observers == nil {
		sc.observers = make(map[Observer]string)
	}
	sc.observers[observer] = repoName
}

func (sc *SubCache[SharedT, ViewT]) UnregisterObserver(observer Observer) {
	sc.muObservers.Lock()
	defer sc.muObservers.Unlock()
	delete(sc.observers, observer)
}

// AllIds return all known bug ids
func (sc *SubCache[SharedT, ViewT]) AllIds() []entity.Id {
	sc.muMaps.RLock()
	defer sc.muMaps.RUnlock()

	return slices.Collect(maps.Keys(sc.seen))
}

// Resolve retrieve an entity matching the exact given id. Each call returns a new
// view of the single loaded copy of the entity: what a caller stages on it is its
// own until committed, while the committed state is shared.
func (sc *SubCache[SharedT, ViewT]) Resolve(ctx context.Context, id entity.Id) (ViewT, error) {
	sc.muMaps.RLock()
	shared, ok := sc.cached[id]
	if ok {
		// mark as recently used
		sc.lru.Get(id)
		sc.muMaps.RUnlock()
		return sc.newView(shared), nil
	}
	sc.muMaps.RUnlock()

	shared, _, err := sc.loading.Do(ctx, id, func(ctx context.Context) (SharedT, error) {
		return sc.load(ctx, id)
	})
	if err != nil {
		return *new(ViewT), err
	}
	return sc.newView(shared), nil
}

// load reads an entity from the repository and keeps it as its loaded copy,
// unless there is one already.
func (sc *SubCache[SharedT, ViewT]) load(ctx context.Context, id entity.Id) (SharedT, error) {
	shared, err := sc.actions.ReadWithResolver(ctx, sc.repo, sc.resolvers(), id)
	if err != nil {
		return *new(SharedT), err
	}

	sc.muMaps.Lock()
	if existing, ok := sc.cached[id]; ok {
		// loaded in the meantime, keep a single copy in memory and mark it as
		// recently used
		sc.lru.Get(id)
		sc.muMaps.Unlock()
		return existing, nil
	}
	// This copy can already be stale: if the reference moves while it's read,
	// a sync running meanwhile doesn't see it, as it's not loaded yet. The next
	// sync of the entity brings it up to date. Until then it's
	// still safe to use: a view works on any copy, and its commits reach the
	// repository all the same.
	sc.cached[id] = shared
	sc.lru.Add(id)
	sc.muMaps.Unlock()

	sc.evictIfNeeded()

	return shared, nil
}

// ResolvePrefix retrieve an entity matching an id prefix. It fails if multiple
// entities match.
func (sc *SubCache[SharedT, ViewT]) ResolvePrefix(ctx context.Context, prefix string) (ViewT, error) {
	id, err := sc.matchPrefix(prefix)
	if err != nil {
		return *new(ViewT), err
	}
	return sc.Resolve(ctx, id)
}

// idsWithPrefix returns the ids of the known entities starting with prefix.
func (sc *SubCache[SharedT, ViewT]) idsWithPrefix(prefix string) []entity.Id {
	sc.muMaps.RLock()
	defer sc.muMaps.RUnlock()

	var matching []entity.Id
	for id := range sc.seen {
		if id.HasPrefix(prefix) {
			matching = append(matching, id)
		}
	}
	return matching
}

// matchPrefix returns the id of the only known entity starting with prefix.
func (sc *SubCache[SharedT, ViewT]) matchPrefix(prefix string) (entity.Id, error) {
	matching := sc.idsWithPrefix(prefix)
	switch len(matching) {
	case 0:
		return entity.UnsetId, entity.NewErrNotFound(sc.typename)
	case 1:
		return matching[0], nil
	default:
		return entity.UnsetId, entity.NewErrMultipleMatch(sc.typename, matching)
	}
}

func (sc *SubCache[SharedT, ViewT]) Remove(ctx context.Context, prefix string) error {
	id, err := sc.matchPrefix(prefix)
	if err != nil {
		return err
	}

	// a failed Remove may have removed the local ref already
	err = sc.actions.Remove(ctx, sc.repo, id)
	// git is changed already: a failed sync is left to the worker, as in onCommit
	if syncErr := sc.sync(id); syncErr != nil {
		sc.requestSync(id)
	}
	return err
}

func (sc *SubCache[SharedT, ViewT]) RemoveAll(ctx context.Context) error {
	// a failed or cancelled RemoveAll may have removed some entities already
	err := sc.actions.RemoveAll(ctx, sc.repo)
	// git is changed already: a failed sync is left to the worker, as in onCommit
	if syncErr := sc.syncAll(); syncErr != nil {
		sc.requestSync()
	}
	return err
}

func (sc *SubCache[SharedT, ViewT]) MergeAll(ctx context.Context, remote string) <-chan entity.MergeResult {
	out := make(chan entity.MergeResult)

	// Intercept merge results to update the cache properly
	go func() {
		defer close(out)

		// the author is only needed for merge commits, so a user identity is optional
		user, err := sc.getUserIdentity(ctx)
		if err != nil && !errors.Is(err, identity.ErrNoIdentitySet) {
			out <- entity.NewMergeError(err, "")
			return
		}
		var author identity.Interface
		if err == nil {
			author = user
		}

		results := sc.actions.MergeAll(ctx, sc.repo, sc.resolvers(), remote, author)
		for result := range results {
			out <- result
		}

		// One listing of the refs rather than a lookup per merged entity, which
		// also picks up any change made outside since the last sync. Loaded
		// copies that are behind their reference are brought up to date there,
		// like any other, and nothing is loaded for a merge alone: a merge is not
		// a use of the entity.
		//
		// The merges are in git already, and reported: a failed sync is left to
		// the worker, as in onCommit.
		if err := sc.syncAll(); err != nil {
			sc.requestSync()
		}
	}()

	return out
}

// GetNamespace expose the namespace in git where entities are located.
func (sc *SubCache[SharedT, ViewT]) GetNamespace() string {
	return sc.namespace
}

// newView wraps a copy of an entity for a caller, and has its commits go through
// onCommit.
func (sc *SubCache[SharedT, ViewT]) newView(shared SharedT) ViewT {
	return sc.makeView(shared, func() { sc.onCommit(shared) })
}

// onCommit syncs an entity after an entity has been committed from
// the given copy. With no copy of it loaded, as for a new entity or an evicted
// one, that copy becomes the loaded one if it holds what was synced.
//
// The commit is in git already, so a failed sync doesn't fail it: reporting it
// would have the caller commit again, a duplicate. The entity is left for the
// worker to sync instead.
func (sc *SubCache[SharedT, ViewT]) onCommit(shared SharedT) {
	// the id is only read now: the copy of a new entity has none before its
	// first commit
	id := shared.Id()

	// Under muSync until the copy is registered, so that a concurrent
	// removal comes either before, and the copy is not loaded, or after.
	changes, err := func() (map[entity.Id]EntityEventType, error) {
		sc.muSync.Lock()
		defer sc.muSync.Unlock()

		changes, err := sc.syncIdsLocked(sc.ctx, []entity.Id{id})
		if err != nil {
			return changes, err
		}
		// The copy can be behind what was synced: another writer moved the
		// reference since, or the view committed a copy of its own, as an
		// identity view does. The next Resolve reads it again then.
		if seen, ok := sc.seen[id]; !ok || shared.LastCommit() != seen {
			return changes, nil
		}

		sc.muMaps.Lock()
		if _, has := sc.cached[id]; !has {
			sc.cached[id] = shared
			sc.lru.Add(id)
		}
		sc.muMaps.Unlock()
		return changes, nil
	}()
	sc.notifyChanges(changes)
	if err != nil {
		sc.requestSync(id)
		return
	}

	sc.evictIfNeeded()
}

// notifyObservers notifies all the observers when something happening for an entity
func (sc *SubCache[SharedT, ViewT]) notifyObservers(event EntityEventType, id entity.Id) {
	sc.muObservers.RLock()
	for observer, repoName := range sc.observers {
		observer.EntityEvent(event, repoName, sc.typename, id)
	}
	sc.muObservers.RUnlock()
}

func (sc *SubCache[SharedT, ViewT]) notifyChanges(changes map[entity.Id]EntityEventType) {
	for id, event := range changes {
		sc.notifyObservers(event, id)
	}
}

// sync brings an entity up to date with its reference, see
// syncIdsLocked, and notifies the observers.
func (sc *SubCache[SharedT, ViewT]) sync(id entity.Id) error {
	return sc.syncIds([]entity.Id{id})
}

// syncIds brings the given entities up to date with their references, see syncIdsLocked, and notifies the observers.
func (sc *SubCache[SharedT, ViewT]) syncIds(ids []entity.Id) error {
	sc.muSync.Lock()
	changes, err := sc.syncIdsLocked(sc.ctx, ids)
	sc.muSync.Unlock()
	sc.notifyChanges(changes)
	return err
}

// syncAll brings every entity up to date with the references, see
// syncAllLocked, and notifies the observers.
func (sc *SubCache[SharedT, ViewT]) syncAll() error {
	sc.muSync.Lock()
	changes, err := sc.syncAllLocked(sc.ctx)
	sc.muSync.Unlock()
	sc.notifyChanges(changes)

	return err
}

// syncInterval is the shortest time between two syncs of the worker, see
// startSyncWorker. It bounds the cost of a source reporting changes in quick
// succession.
//
// TODO: shrink it, or drop it, once a sync that finds nothing to do is cheap.
// With 10k bugs, most of it is ListRefs, which takes ~30ms: it reads every
// loose ref file, on a worker per CPU. Levers, by expected gain:
//   - go-git keeping the refs it lists, and reading them again only when the
//     stat of their directory or of packed-refs changed: no read at all when
//     nothing changed;
//   - packing the refs: listing 10k packed refs takes ~3ms instead of ~30ms,
//     until new writes make them loose again.
const syncInterval = time.Second

// syncRetryMaxDelay is the longest the worker waits before retrying a failed
// sync, see startSyncWorker. It bounds the cost of a failure that lasts.
const syncRetryMaxDelay = time.Minute

// requestSync asks the worker for a sync of the given entities, or of every
// entity if none is given, to bring the cache up to date with changes made to
// the references outside of it, by another process or the git binary. It never
// waits, and any number of requests collapse into one sync, of every entity
// they named.
func (sc *SubCache[SharedT, ViewT]) requestSync(ids ...entity.Id) {
	sc.muSyncWorker.Lock()
	sc.addPendingLocked(ids...)
	sc.muSyncWorker.Unlock()

	select {
	case sc.syncTrigger <- struct{}{}:
	default:
	}
}

// addPendingLocked adds the given entities, or every entity if none is given,
// to what the next sync of the worker covers. muSyncWorker must be held.
func (sc *SubCache[SharedT, ViewT]) addPendingLocked(ids ...entity.Id) {
	switch {
	case len(ids) == 0:
		sc.syncWorkerPendingAll = true
		sc.syncWorkerPendingIds = nil
	case !sc.syncWorkerPendingAll:
		if sc.syncWorkerPendingIds == nil {
			sc.syncWorkerPendingIds = make(map[entity.Id]struct{}, len(ids))
		}
		for _, id := range ids {
			sc.syncWorkerPendingIds[id] = struct{}{}
		}
	}
}

// startSyncWorker starts the worker, until Close. It syncs in the background,
// one sync at a time, what requestSync asked for. A request received less than
// syncInterval after the latest sync ended is postponed until then, not
// dropped.
//
// A failed sync is kept in syncWorkerErr. The entities it was for stay pending,
// and are synced again with the next request, or else on their own, after a
// delay doubling with each failure, from syncInterval to syncRetryMaxDelay: with
// no source to report changes, nothing else would.
func (sc *SubCache[SharedT, ViewT]) startSyncWorker() {
	sc.muSyncWorker.Lock()
	defer sc.muSyncWorker.Unlock()
	if sc.ctx.Err() != nil {
		return
	}

	sc.syncWorkerDone.Go(func() {
		// started right after the sync of Load
		lastSync := time.Now()
		// postponed fires when a request received too soon after the latest
		// sync can be served, or a failed sync retried, nil if there is none
		var postponed <-chan time.Time
		// retryDelay is the delay before the latest retry, 0 if the latest
		// sync succeeded
		var retryDelay time.Duration

		for {
			select {
			case <-sc.ctx.Done():
				return
			case <-postponed:
			case <-sc.syncTrigger:
				if wait := syncInterval - time.Since(lastSync); wait > 0 {
					// replaces a retry, due later
					postponed = time.After(wait)
					continue
				}
			}

			// the sync serves any postponed request
			postponed = nil
			sc.muSyncWorker.Lock()
			all := sc.syncWorkerPendingAll
			ids := slices.Collect(maps.Keys(sc.syncWorkerPendingIds))
			sc.syncWorkerPendingAll = false
			sc.syncWorkerPendingIds = nil
			sc.muSyncWorker.Unlock()

			var err error
			switch {
			case all:
				err = sc.syncAll()
			case len(ids) > 0:
				err = sc.syncIds(ids)
			default:
				// served by the previous sync
				continue
			}
			lastSync = time.Now()

			sc.muSyncWorker.Lock()
			sc.syncWorkerErr = err
			if err != nil {
				// only the entities that failed, if the others were synced
				var failed syncEntitiesError
				if errors.As(err, &failed) {
					ids = slices.Collect(maps.Keys(failed))
				}
				// no ids for a sync of every entity
				sc.addPendingLocked(ids...)
			}
			sc.muSyncWorker.Unlock()

			if err != nil {
				retryDelay = min(max(2*retryDelay, syncInterval), syncRetryMaxDelay)
				postponed = time.After(retryDelay)
			} else {
				retryDelay = 0
			}
		}
	})
}

// closeSyncWorker cancels ctx, which interrupts a sync in progress and stops the
// worker, and waits for it to end. It won't start again.
func (sc *SubCache[SharedT, ViewT]) closeSyncWorker() {
	sc.muSyncWorker.Lock()
	sc.cancel()
	sc.muSyncWorker.Unlock()
	sc.syncWorkerDone.Wait()
}

// syncEntitiesError is the failure of a sync to bring some entities up to date,
// by id, the others being synced all the same, see syncEntitiesLocked.
type syncEntitiesError map[entity.Id]error

func (e syncEntitiesError) Error() string {
	ids := slices.Sorted(maps.Keys(e))
	msgs := make([]string, len(ids))
	for i, id := range ids {
		msgs[i] = fmt.Sprintf("%s: %v", id.Human(), e[id])
	}
	return fmt.Sprintf("failed to sync %d entities: %s", len(e), strings.Join(msgs, "; "))
}

// syncIdsLocked brings the given entities up to date with their references, see
// syncEntitiesLocked.
func (sc *SubCache[SharedT, ViewT]) syncIdsLocked(ctx context.Context, ids []entity.Id) (map[entity.Id]EntityEventType, error) {
	if sc.seen == nil {
		// closed
		return nil, nil
	}

	refs := make(map[string]repository.Hash, len(ids))
	candidates := make(map[entity.Id]struct{}, len(ids))
	for _, id := range ids {
		ref, err := sc.repo.ResolveRef(ctx, sc.namespace, id.String())
		switch {
		case err == nil:
			refs[id.String()] = ref
		case !errors.Is(err, repository.ErrNotFound):
			return nil, err
		}
		candidates[id] = struct{}{}
	}

	return sc.syncEntitiesLocked(ctx, candidates, refs)
}

// syncAllLocked brings every entity up to date with the references, see
// syncEntitiesLocked: those with a reference, known already, or with a loaded
// copy.
func (sc *SubCache[SharedT, ViewT]) syncAllLocked(ctx context.Context) (map[entity.Id]EntityEventType, error) {
	if sc.seen == nil {
		// closed
		return nil, nil
	}

	refs, err := sc.repo.ListRefs(ctx, sc.namespace)
	if err != nil {
		return nil, err
	}

	candidates := make(map[entity.Id]struct{}, len(refs))
	for key := range refs {
		candidates[entity.Id(key)] = struct{}{}
	}
	for id := range sc.seen {
		candidates[id] = struct{}{}
	}
	// A loaded copy can exist for an entity not seen yet, created outside and
	// resolved before any sync: it is dropped too if its reference is gone.
	sc.muMaps.RLock()
	for id := range sc.cached {
		candidates[id] = struct{}{}
	}
	sc.muMaps.RUnlock()

	return sc.syncEntitiesLocked(ctx, candidates, refs)
}

// syncEntitiesLocked brings the candidates up to date with their references,
// given in refs, a candidate without one being removed, along with its loaded
// copy. A loaded copy behind its reference is refreshed, see refresh. Nothing is
// read for an entity that isn't loaded: where its reference is, is all the cache
// keeps of it, so one that can't be read is known too, and fails when resolved.
//
// A loaded entity that can't be refreshed is left as it was, and the sync goes
// on with the others: one broken entity doesn't hold back the rest. Those
// failures are returned together, as a syncEntitiesError, once everything else
// is applied. An interruption ends the sync.
//
// It runs under muSync, so that each sync applies a state at least as recent as
// the previous one. A reference moving after that is followed by a sync of its
// own, from the commit callback.
//
// It returns the changes that were applied, even on error, for the caller to
// notify once muSync is released.
func (sc *SubCache[SharedT, ViewT]) syncEntitiesLocked(ctx context.Context, candidates map[entity.Id]struct{}, refs map[string]repository.Hash) (map[entity.Id]EntityEventType, error) {
	changes := make(map[entity.Id]EntityEventType)
	behind := make(map[entity.Id]SharedT)

	sc.muMaps.RLock()
	for id := range candidates {
		if loaded, ok := sc.cached[id]; ok {
			behind[id] = loaded
		}
	}
	sc.muMaps.RUnlock()
	// without muMaps: LastCommit waits for a commit in progress, which would hold
	// back the readers of every other entity
	maps.DeleteFunc(behind, func(id entity.Id, loaded SharedT) bool {
		ref := refs[id.String()]
		return ref == "" || loaded.LastCommit() == ref
	})

	sc.muMaps.Lock()
	for id := range candidates {
		ref := refs[id.String()]
		_, isBehind := behind[id]
		switch {
		case ref == "":
			sc.removeLocked(id, changes)
		case !isBehind:
			sc.seeLocked(id, ref, changes)
		}
	}
	sc.muMaps.Unlock()

	failed := make(syncEntitiesError)
	for id, loaded := range behind {
		commit, err := sc.refresh(ctx, id, loaded)
		// a read interrupted is no failure of the entity
		if err != nil && ctx.Err() != nil {
			return changes, ctx.Err()
		}
		if err != nil {
			failed[id] = err
			continue
		}
		sc.muMaps.Lock()
		if commit == "" {
			sc.removeLocked(id, changes)
		} else {
			sc.seeLocked(id, commit, changes)
		}
		sc.muMaps.Unlock()
	}

	if len(failed) > 0 {
		return changes, failed
	}
	return changes, nil
}

// seeLocked records the commit an entity is at, and the change it makes, if
// any, in changes. muSync and muMaps must be held.
func (sc *SubCache[SharedT, ViewT]) seeLocked(id entity.Id, commit repository.Hash, changes map[entity.Id]EntityEventType) {
	previous, known := sc.seen[id]
	if known && previous == commit {
		return
	}
	sc.seen[id] = commit
	if known {
		changes[id] = EntityEventUpdated
	} else {
		changes[id] = EntityEventCreated
	}
}

// removeLocked forgets an entity and its loaded copy, and records the removal in
// changes if the entity was known. muSync and muMaps must be held.
func (sc *SubCache[SharedT, ViewT]) removeLocked(id entity.Id, changes map[entity.Id]EntityEventType) {
	if _, known := sc.seen[id]; known {
		changes[id] = EntityEventRemoved
	}
	delete(sc.seen, id)
	delete(sc.cached, id)
	sc.lru.Remove(id)
}

// refresh brings a loaded copy up to date with its reference, see
// Actions.Refresh, and returns the commit it is at then, or none if the
// reference is gone. A refresh that returns a replacement has it loaded instead
// of the previous copy.
func (sc *SubCache[SharedT, ViewT]) refresh(ctx context.Context, id entity.Id, loaded SharedT) (repository.Hash, error) {
	refreshed, err := sc.actions.Refresh(ctx, sc.repo, sc.resolvers(), loaded)
	if entity.IsErrNotFound(err) {
		// not found can also come from a missing dependency, such as the
		// author identity: only a missing reference is a removal
		_, refErr := sc.repo.ResolveRef(ctx, sc.namespace, id.String())
		if errors.Is(refErr, repository.ErrNotFound) {
			return "", nil
		}
	}
	if err != nil {
		return "", err
	}

	commit := refreshed.LastCommit()
	sc.muMaps.Lock()
	// unless evicted in the meantime, and maybe loaded again since
	if current, still := sc.cached[id]; still && any(current) == any(loaded) {
		sc.cached[id] = refreshed
	}
	sc.muMaps.Unlock()
	return commit, nil
}

// evictIfNeeded drops the least recently used loaded copies until the cache is
// under its size. A loaded copy holds committed state only, so any of them can
// go: a view keeps working with the copy it holds, and its commits reach the
// repository all the same.
func (sc *SubCache[SharedT, ViewT]) evictIfNeeded() {
	sc.muMaps.Lock()
	defer sc.muMaps.Unlock()

	for sc.lru.Len() > sc.maxLoaded {
		id, ok := sc.lru.GetOldest()
		if !ok {
			return
		}
		sc.lru.Remove(id)
		delete(sc.cached, id)
	}
}
