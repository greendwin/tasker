// This file watches the board for moves made by other processes.
package gitbug

import (
	"context"
	"slices"
	"time"

	"github.com/git-bug/git-bug/repository"
)

// watchBackstop is how often the board is compared with what the cache holds
// whether or not a filesystem event arrived: fsnotify can miss events.
const watchBackstop = 30 * time.Second

// backstopPeriod is watchBackstop, a variable so a test can shorten it.
var backstopPeriod = watchBackstop

// withBackstop merges a periodic source into inner.
func withBackstop(inner repository.ChangeSource) repository.ChangeSource {
	return repository.Merge(inner, repository.Periodic(backstopPeriod))
}

// boardSource turns moves of refs/tasker/data into Changes naming the entities
// whose head changed, appeared or vanished.
type boardSource struct {
	inner   repository.ChangeSource // withBackstop(repository.NewAutoSource(gitDir, poll))
	storage *boardStorage
}

var _ repository.ChangeSource = boardSource{}

// Subscribe watches the board ref through inner and remembers the heads of the
// requested namespaces. An event in which none of them changed is dropped; one
// after which the board cannot be read is an empty Change, "compare everything".
func (s boardSource) Subscribe(ctx context.Context, namespaces []string) (<-chan repository.Change, error) {
	in, err := s.inner.Subscribe(ctx, []string{boardRefNamespace})
	if err != nil {
		return nil, err
	}
	// last stays nil while the baseline is unknown; the next event is then
	// reported as a change it cannot name.
	last := s.heads(ctx, namespaces)

	out := make(chan repository.Change)
	go func() {
		defer close(out)
		for range in {
			now := s.heads(ctx, namespaces)
			var change repository.Change
			if now == nil || last == nil {
				last = now
			} else {
				change.Keys = diffHeads(last, now)
				last = now
				if len(change.Keys) == 0 {
					continue
				}
			}
			select {
			case <-ctx.Done():
				// in is closed once ctx is done, which ends the loop.
			case out <- change:
			}
		}
	}()
	return out, nil
}

// heads reads the heads of the namespaces, nil when the board cannot be read.
func (s boardSource) heads(ctx context.Context, namespaces []string) map[string]map[string]repository.Hash {
	all := make(map[string]map[string]repository.Hash, len(namespaces))
	for _, ns := range namespaces {
		refs, err := s.storage.ListRefs(ctx, ns)
		if err != nil {
			return nil
		}
		all[ns] = refs
	}
	return all
}

// diffHeads names, per namespace, the keys whose head differs between a and b.
func diffHeads(a, b map[string]map[string]repository.Hash) map[string][]string {
	keys := map[string][]string{}
	for ns, now := range b {
		before := a[ns]
		var changed []string
		for k, h := range now {
			if old, ok := before[k]; !ok || old != h {
				changed = append(changed, k)
			}
		}
		for k := range before {
			if _, ok := now[k]; !ok {
				changed = append(changed, k)
			}
		}
		if len(changed) > 0 {
			slices.Sort(changed)
			keys[ns] = changed
		}
	}
	return keys
}
