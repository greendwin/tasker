// This file is the merge round of tasker sync: diverged boards are merged by
// git-bug's entity merge on a scratch board seeded with the local tip, and
// the result lands as one board commit whose parents are both tips.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
)

// mergeRefKey is the key of the scratch board ref a merge runs on:
// refs/<scratch>/merge.
const mergeRefKey = "merge"

// duringMerge, when set, is called after the entity merge and before the
// board moves. Tests only.
var duringMerge func()

// merge merges the diverged boards local and remoteTip, moves the board to
// the merge and pushes it. done is false, with no error, when the board moved
// under the merge or the push lost to a faster pusher: the next round starts
// over.
func (s *syncer) merge(ctx context.Context, local, remoteTip repository.Hash) (res SyncResult, done bool, err error) {
	if err := s.refuseNewer(ctx); err != nil {
		return SyncResult{}, false, err
	}
	self, err := selfIdentity(s.objs.dir)
	if err != nil {
		return SyncResult{}, false, err
	}
	// Resolving the identity may have written it onto the board.
	now, err := optionalRef(ctx, s.objs.objects, boardRefNamespace, boardRefKey)
	if err != nil {
		return SyncResult{}, false, err
	}
	if now != local {
		rel, err := relate(s.objs.gitDir, now, remoteTip)
		if err != nil || rel != relDiverged {
			return SyncResult{}, false, err
		}
		local = now
	}

	scratchTree, err := s.mergeOnScratch(ctx, local, self)
	if err != nil {
		return SyncResult{}, false, err
	}
	if duringMerge != nil {
		duringMerge()
	}
	if ctx.Err() != nil {
		return SyncResult{}, false, ErrSyncInterrupted
	}
	// The merge read the remote's entities from the tracking ref; a commit
	// naming remoteTip as a parent must hold what remoteTip holds.
	tracking, err := optionalRef(ctx, s.objs.objects, s.trackingNS(), boardRefKey)
	if err != nil || tracking != remoteTip {
		return SyncResult{}, false, err
	}

	localTree, err := s.treeOf(ctx, local)
	if err != nil {
		return SyncResult{}, false, err
	}
	remoteTree, err := s.treeOf(ctx, remoteTip)
	if err != nil {
		return SyncResult{}, false, err
	}
	tree, warnings, err := mergedRoot(ctx, s.objs.objects, scratchTree, localTree, remoteTree, s.remote)
	if err != nil {
		return SyncResult{}, false, err
	}
	who, err := readIdentity(s.objs.dir)
	if err != nil {
		return SyncResult{}, false, err
	}
	board := openBoardRef(s.objs.objects, s.objs.gitDir, s.objs.dir)
	merged, err := board.commitParents(ctx, tree, []repository.Hash{local, remoteTip}, "Merge "+s.remote+"'s board\n", who)
	if err != nil {
		return SyncResult{}, false, err
	}
	err = board.move(ctx, local, merged)
	if errors.Is(err, repository.ErrRefChanged) {
		return SyncResult{}, false, nil
	}
	if err != nil {
		return SyncResult{}, false, fmt.Errorf("tasker: moving %s: %w", boardRefName, err)
	}

	moved, err := s.classify(ctx, local, remoteTip, merged)
	if err != nil {
		return SyncResult{}, false, err
	}
	moved.Landed, moved.Warnings = true, warnings
	s.add(moved)
	// What the push sends is already in Sent or Merged.
	return s.send(ctx, merged, remoteTip, SyncResult{})
}

// refuseNewer refuses a fetched remote board holding an identity or a task
// this build cannot read.
func (s *syncer) refuseNewer(ctx context.Context) error {
	fetched := newBoardStorage(s.objs.objects, openBoardRefAt(s.objs.objects, s.objs.gitDir, s.objs.dir, s.scratch, boardRefKey))
	for _, ns := range []string{identity.Namespace, bugsNamespace} {
		if _, err := fetched.ListRefs(ctx, ns); err != nil {
			return fmt.Errorf("tasker: listing the %s of %s's board: %w", ns, s.remote, err)
		}
		if len(fetched.hidden(ns)) > 0 {
			return &remoteNeedsNewerError{remote: s.remote}
		}
	}
	return nil
}

// selfIdentity is the id of the identity writes in dir are authored by,
// resolved, and written onto the board if need be, as every write does.
func selfIdentity(dir string) (id entity.Id, err error) {
	r, err := Open(dir)
	if err != nil {
		return "", err
	}
	defer func() {
		if cerr := r.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("tasker: closing the board: %w", cerr)
		}
	}()
	self, err := r.Identity()
	return entity.Id(self), err
}

// mergeOnScratch merges the remote's identities and then its tasks into a
// scratch board seeded with local, the identity self authoring any merge
// node, and returns the scratch board's tree.
func (s *syncer) mergeOnScratch(ctx context.Context, local repository.Hash, self entity.Id) (repository.Hash, error) {
	ref := openBoardRefAt(s.objs.objects, s.objs.gitDir, s.objs.dir, s.scratch, mergeRefKey)
	if err := ref.move(ctx, "", local); err != nil {
		return "", fmt.Errorf("tasker: creating %s: %w", ref.name(), err)
	}
	// git-bug's merge works on a repository.Repo: the sync's own, with the
	// scratch board as its data for the length of the merge.
	saved := s.objs.composed.RepoData
	s.objs.composed.RepoData = newBoardStorage(s.objs.objects, ref)
	defer func() { s.objs.composed.RepoData = saved }()
	repo := s.objs.composed

	if err := s.mergeResults(ctx, identity.MergeAll(ctx, repo, s.remote)); err != nil {
		return "", err
	}
	author, err := identity.Read(ctx, repo, self)
	if err != nil {
		return "", fmt.Errorf("tasker: reading identity %s: %w", self.Human(), err)
	}
	resolvers := entity.Resolvers{
		&identity.Identity{}: entity.NewCachedResolver(identity.NewSimpleResolver(repo)),
	}
	if err := s.mergeResults(ctx, bug.MergeAll(ctx, repo, resolvers, s.remote, author)); err != nil {
		return "", err
	}
	_, tree, err := ref.tip(ctx)
	return tree, err
}

// mergeResults drains one MergeAll's results, failing on the first entity
// that could not be merged. A cancelled context is the interrupt.
func (s *syncer) mergeResults(ctx context.Context, results <-chan entity.MergeResult) error {
	var failed error
	for r := range results {
		switch {
		case failed != nil:
		case r.Status == entity.MergeStatusInvalid, r.Status == entity.MergeStatusError:
			failed = fmt.Errorf("tasker: could not merge %s from %s's board: %s", r.Id.Human(), s.remote, r)
		}
	}
	if ctx.Err() != nil {
		return ErrSyncInterrupted
	}
	return failed
}

// treeOf is the tree of a board commit.
func (s *syncer) treeOf(ctx context.Context, commit repository.Hash) (repository.Hash, error) {
	c, err := s.objs.objects.ReadCommit(ctx, commit)
	if err != nil {
		return "", fmt.Errorf("tasker: board commit %s: %w", commit, err)
	}
	return c.TreeHash, nil
}

// mergedRoot is the root of a merged board: bugs and identities from the
// scratch board's root, every other entry from the local root, and every
// other entry only the remote's root has. An entry both roots have with
// different contents keeps the local one, with a warning naming remote.
func mergedRoot(ctx context.Context, s objectStore, scratchRoot, localRoot, remoteRoot repository.Hash, remote string) (root repository.Hash, warnings []string, err error) {
	read := func(h repository.Hash) ([]repository.TreeEntry, error) {
		if h == "" {
			return nil, nil
		}
		return s.ReadTree(ctx, h)
	}
	scratch, err := read(scratchRoot)
	if err != nil {
		return "", nil, err
	}
	local, err := read(localRoot)
	if err != nil {
		return "", nil, err
	}
	remoteEntries, err := read(remoteRoot)
	if err != nil {
		return "", nil, err
	}
	merged := slices.DeleteFunc(slices.Clone(scratch), func(e repository.TreeEntry) bool { return !entityRoot(e.Name) })
	for _, e := range local {
		if !entityRoot(e.Name) {
			merged = append(merged, e)
		}
	}
	for _, e := range remoteEntries {
		if entityRoot(e.Name) {
			continue
		}
		switch i := indexOf(local, e.Name); {
		case i < 0:
			merged = append(merged, e)
		case local[i].Hash != e.Hash || local[i].ObjectType != e.ObjectType:
			warnings = append(warnings, e.Name+" differs on "+remote+"'s board; kept this one")
		}
	}
	root, err = s.StoreTree(ctx, merged)
	if err != nil {
		return "", nil, err
	}
	return root, warnings, nil
}

// entityRoot reports whether a board root entry holds entities, which only
// the entity merge combines.
func entityRoot(name string) bool {
	return name == bugsNamespace || name == identity.Namespace
}

// classify sorts the tasks whose heads differ between the local and remote
// board commits by their head in the merged one: the remote's was received,
// the local one's sent, and any other merged. A task only one side has goes
// to that side's list.
func (s *syncer) classify(ctx context.Context, local, remote, merged repository.Hash) (SyncResult, error) {
	var res SyncResult
	lh, err := commitHeads(ctx, s.objs.objects, local)
	if err != nil {
		return res, err
	}
	rh, err := commitHeads(ctx, s.objs.objects, remote)
	if err != nil {
		return res, err
	}
	mh, err := commitHeads(ctx, s.objs.objects, merged)
	if err != nil {
		return res, err
	}
	ids := map[string]bool{}
	for id := range lh {
		ids[id] = true
	}
	for id := range rh {
		ids[id] = true
	}
	for id := range ids {
		switch l, r, m := lh[id], rh[id], mh[id]; {
		case l == r:
		case l == "", m == r:
			res.Received = append(res.Received, id)
		case r == "", m == l:
			res.Sent = append(res.Sent, id)
		default:
			res.Merged = append(res.Merged, id)
		}
	}
	return res, nil
}
