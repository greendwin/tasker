package cache

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/greendwin/tasker/internal/gitbug/engine/entities/bug"
	"github.com/greendwin/tasker/internal/gitbug/engine/entities/identity"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
	"github.com/greendwin/tasker/internal/gitbug/engine/util/multierr"
)

// The maximum number of bugs loaded in memory. After that, eviction will be done.
const defaultMaxLoadedBugs = 1000

var _ repository.RepoConfig = &RepoCache{}
var _ repository.RepoKeyring = &RepoCache{}

// cacheMgmt is the expected interface for a sub-cache.
type cacheMgmt interface {
	Typename() string
	EnsureClocks() error
	// Load lists the entities of the repository.
	Load() error
	SetCacheSize(size int)
	RemoveAll(ctx context.Context) error
	MergeAll(ctx context.Context, remote string) <-chan entity.MergeResult
	GetNamespace() string
	RegisterObserver(repoName string, observer Observer)
	UnregisterObserver(observer Observer)
	// startSyncWorker starts the background syncs, once the cache is loaded.
	startSyncWorker()
	// requestSync asks for a sync of the given entities, or of every entity
	// if none is given, in the background.
	requestSync(ids ...entity.Id)
	Close() error
}

// RepoCache is a cache for a Repository. This cache has multiple functions:
//
//  1. After being loaded, a Bug is kept in memory in the cache, allowing for fast
//     access later.
//  2. The cache knows which entities there are, and notifies its observers of
//     their changes, without having to load them. It keeps nothing on disk.
//  3. The cache keeps a single copy of each loaded entity when possible. A copy
//     that got evicted or went stale keeps working: its commits never overwrite
//     newer data, as the copy is reloaded and the operations written again on top.
type RepoCache struct {
	// the underlying repo
	repo repository.Repo

	// resolvers for all known entities
	resolvers entity.Resolvers

	bugs       *RepoCacheBug
	identities *RepoCacheIdentity

	subcaches []cacheMgmt

	// the user identity's id, if known
	muUserIdentity sync.RWMutex
	userIdentityId entity.Id

	// changes, if not nil, is what tells the cache that the repository may
	// have changed outside of it, see followChanges.
	changes repository.ChangeSource
	// muChanges guards the state of the subscription below.
	muChanges           sync.Mutex
	changesClosed       bool
	stopChanges         context.CancelFunc
	changesFollowerDone sync.WaitGroup
}

// NewRepoCache create or open a cache on top of a raw repository.
// The caller is expected to read all returned events before the cache is considered
// ready to use.
//
// The cache follows the changes made to the repository outside of it, by
// another process or the git binary, as reported by changes. With a nil
// source, it only knows of the changes made through it, and of those made
// outside before it was loaded: a one-shot command needs nothing more, but a
// long-running process does.
func NewRepoCache(r repository.Repo, changes repository.ChangeSource) (*RepoCache, chan BuildEvent) {
	c := &RepoCache{
		repo:    r,
		changes: changes,
	}

	c.identities = NewRepoCacheIdentity(r, c.getResolvers, c.GetUserIdentity)
	c.subcaches = append(c.subcaches, c.identities)

	c.bugs = NewRepoCacheBug(r, c.getResolvers, c.GetUserIdentity)
	c.subcaches = append(c.subcaches, c.bugs)

	c.resolvers = entity.Resolvers{
		&IdentityCache{}: entity.ResolverFunc[*IdentityCache](c.identities.Resolve),
		&BugCache{}:      entity.ResolverFunc[*BugCache](c.bugs.Resolve),
	}

	// small buffer so that the functions below can emit an event without blocking
	events := make(chan BuildEvent)

	go func() {
		defer close(events)

		// The files of earlier versions: the excerpts, and the bleve indexes.
		// Nothing is lost, they only held what is in the repository.
		// TODO: remove a few releases after this one, once the users upgraded.
		_ = c.repo.LocalStorage().RemoveAll("cache")
		_ = c.repo.LocalStorage().RemoveAll("indexes")

		// Reading entities doesn't create their clocks, and an identity version
		// records every clock: make sure they all exist before anything is written.
		for _, subcache := range c.subcaches {
			err := subcache.EnsureClocks()
			if err != nil {
				events <- BuildEvent{Err: err}
				return
			}
		}

		// Subscribed before loading, so that a change made while loading isn't
		// missed: the syncs it requests wait for the sync workers, started at
		// the end of the load.
		c.followChanges(events)
		if !c.load(events) {
			c.stopFollowingChanges()
		}
	}()

	return c, events
}

func NewRepoCacheNoEvents(r repository.Repo, changes repository.ChangeSource) (*RepoCache, error) {
	cache, events := NewRepoCache(r, changes)
	for event := range events {
		if event.Err != nil {
			for range events {
			}
			return nil, event.Err
		}
	}
	return cache, nil
}

// Bugs gives access to the Bug entities
func (c *RepoCache) Bugs() *RepoCacheBug {
	return c.bugs
}

// Identities gives access to the Identity entities
func (c *RepoCache) Identities() *RepoCacheIdentity {
	return c.identities
}

func (c *RepoCache) getResolvers() entity.Resolvers {
	return c.resolvers
}

// setCacheSize change the maximum number of loaded bugs
func (c *RepoCache) setCacheSize(size int) {
	for _, subcache := range c.subcaches {
		subcache.SetCacheSize(size)
	}
}

// load lists the entities of the repository.
// It returns whether it succeeded.
func (c *RepoCache) load(events chan BuildEvent) bool {
	var failed atomic.Bool

	var wg sync.WaitGroup
	for _, subcache := range c.subcaches {
		wg.Go(func() {
			if err := subcache.Load(); err != nil {
				failed.Store(true)
				events <- BuildEvent{Typename: subcache.Typename(), Err: err}
			}
		})
	}
	wg.Wait()

	// only once every subcache loaded: a failed load leaves nothing running,
	// as the caller gets no cache to close
	if failed.Load() {
		return false
	}
	for _, subcache := range c.subcaches {
		subcache.startSyncWorker()
	}
	return true
}

// followChanges subscribes to the change source, if any, until
// stopFollowingChanges: each change it reports has the subcaches sync the
// entities it names, or every entity if it names none. A source that can't work
// here is reported as a warning: the cache works without it, only knowing less
// of the changes made outside.
func (c *RepoCache) followChanges(events chan BuildEvent) {
	if c.changes == nil {
		return
	}

	namespaces := make([]string, len(c.subcaches))
	for i, subcache := range c.subcaches {
		namespaces[i] = subcache.GetNamespace()
	}

	c.muChanges.Lock()
	if c.changesClosed {
		c.muChanges.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	changes, err := c.changes.Subscribe(ctx, namespaces)
	if changes == nil {
		cancel()
	} else {
		c.stopChanges = cancel
		c.changesFollowerDone.Go(func() {
			for change := range changes {
				if len(change.Keys) == 0 {
					for _, subcache := range c.subcaches {
						subcache.requestSync()
					}
					continue
				}
				for _, subcache := range c.subcaches {
					keys := change.Keys[subcache.GetNamespace()]
					ids := make([]entity.Id, 0, len(keys))
					for _, key := range keys {
						// not a ref of an entity: nothing to sync
						if id := entity.Id(key); id.Validate() == nil {
							ids = append(ids, id)
						}
					}
					if len(ids) > 0 {
						subcache.requestSync(ids...)
					}
				}
			}
		})
	}
	c.muChanges.Unlock()

	if err != nil {
		events <- BuildEvent{Event: BuildEventWarning, Warning: fmt.Errorf("following changes made outside: %w", err)}
	}
}

// stopFollowingChanges ends the subscription to the change source, and waits
// for the changes it reported to be passed on. It won't start again.
func (c *RepoCache) stopFollowingChanges() {
	c.muChanges.Lock()
	c.changesClosed = true
	if c.stopChanges != nil {
		c.stopChanges()
	}
	c.muChanges.Unlock()
	c.changesFollowerDone.Wait()
}

func (c *RepoCache) Close() error {
	c.stopFollowingChanges()

	var errWait multierr.ErrWaitGroup
	for _, mgmt := range c.subcaches {
		errWait.Go(mgmt.Close)
	}
	err := errWait.Wait()
	if err != nil {
		return err
	}

	return c.repo.Close()
}

func (c *RepoCache) registerObserver(repoName string, typename string, observer Observer) error {
	switch typename {
	case bug.Typename:
		c.bugs.RegisterObserver(repoName, observer)
	case identity.Typename:
		c.identities.RegisterObserver(repoName, observer)
	default:
		var allTypenames []string
		for _, subcache := range c.subcaches {
			allTypenames = append(allTypenames, subcache.Typename())
		}
		return fmt.Errorf("unknown typename `%s`, available types are [%s]", typename, strings.Join(allTypenames, ", "))
	}
	return nil
}

func (c *RepoCache) registerAllObservers(repoName string, observer Observer) {
	for _, subcache := range c.subcaches {
		subcache.RegisterObserver(repoName, observer)
	}
}

func (c *RepoCache) unregisterAllObservers(observer Observer) {
	for _, subcache := range c.subcaches {
		subcache.UnregisterObserver(observer)
	}
}
