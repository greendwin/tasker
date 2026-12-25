// This file is the merge round of tasker sync: diverged boards are merged by
// git-bug's entity merge on a scratch board seeded with the local tip, and
// the result lands as one board commit whose parents are both tips. When an
// entity fails to merge, what merged lands with the local tip as its only
// parent and nothing is pushed.
package gitbug

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"

	"github.com/greendwin/tasker/internal/interrupt"
)

// mergeRefKey is the key of the scratch board ref a merge runs on:
// refs/<scratch>/merge.
const mergeRefKey = "merge"

// duringMerge, when set, is called after the entity merge and before the
// board moves. Tests only.
var duringMerge func()

// afterPartial, when set, is called once keepPartial's commit has landed,
// before it is classified. Tests only.
var afterPartial func()

// merge merges the diverged boards local and remoteTip, moves the board to
// the merge and pushes it. done is false, with no error, when the board moved
// under the merge or the push lost to a faster pusher: the next round starts
// over. When an entity fails to merge, the board keeps what merged and the
// error is a *MergeFailedError: nothing is pushed.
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
		// If writing our identity moved the board and the boards are no
		// longer diverged, the round starts again from the new tip;
		// otherwise merge from the new tip.
		rel, err := relate(s.objs.gitDir, now, remoteTip)
		if err != nil || rel != relDiverged {
			return SyncResult{}, false, err
		}
		local = now
	}

	scratchTip, scratchTree, failed, err := s.mergeOnScratch(ctx, local, self)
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
	if len(failed) > 0 {
		return s.keepPartial(ctx, board, local, remoteTip, scratchTip, localTree, tree, warnings, who, failed)
	}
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

	moved, err := s.classify(ctx, local, remoteTip, merged, true)
	if err != nil {
		return SyncResult{}, false, err
	}
	// What the merge sends is recorded once git accepts the push.
	sent := moved.Sent
	moved.Sent, moved.Landed, moved.Warnings = nil, true, warnings
	s.add(moved)
	return s.heal(ctx, merged, remoteTip, sent)
}

// heal runs SyncOptions.AfterMerge on the merge that just landed, then
// pushes the board as it is now: the merge, or a heal on top of it. What the
// merge itself sends is sent; tasks the hook changed are sent too, and one the
// merge received becomes Merged, as add does with any id in both lists. Both
// are recorded only once git accepts the push. A failing hook is a warning:
// the merge is pushed unhealed.
func (s *syncer) heal(ctx context.Context, merged, remoteTip repository.Hash, sent []string) (SyncResult, bool, error) {
	if s.afterMerge != nil {
		if err := s.afterMerge(); err != nil {
			s.add(SyncResult{Warnings: []string{"could not heal the merged board: " + strings.TrimPrefix(err.Error(), "tasker: ")}})
		}
	}
	now, err := optionalRef(ctx, s.objs.objects, boardRefNamespace, boardRefKey)
	if err != nil {
		return SyncResult{}, false, err
	}
	if now == "" || now == merged {
		return s.send(ctx, merged, remoteTip, SyncResult{Sent: sent})
	}
	healed, err := changedHeads(ctx, s.objs.objects, now, merged)
	if err != nil {
		return SyncResult{}, false, err
	}
	return s.send(ctx, now, remoteTip, SyncResult{Sent: append(sent, healed...)})
}

// keepPartial lands a merge some entities failed: what merged, the scratch
// board at scratchTip with root tree, becomes a commit whose only parent is
// local, so the boards stay diverged and the next sync merges what is left.
// Nothing is pushed; the error is a *MergeFailedError naming failed. When
// the scratch board is still at local and the tree is local's, the board
// does not move. A merge where no entity merged but the root tree differs
// still lands the remote's top-level entries.
func (s *syncer) keepPartial(ctx context.Context, board *boardRef, local, remoteTip, scratchTip, localTree, tree repository.Hash,
	warnings []string, who commitIdentity, failed []MergeFailure) (SyncResult, bool, error) {
	if scratchTip != local || tree != localTree {
		partial, err := board.commitParents(ctx, tree, []repository.Hash{local}, "Merge "+s.remote+"'s board (partial)\n", who)
		if err != nil {
			return SyncResult{}, false, err
		}
		moved, err := s.landPartial(ctx, board, local, remoteTip, partial)
		if errors.Is(err, repository.ErrRefChanged) {
			return SyncResult{}, false, nil
		}
		if err != nil {
			return SyncResult{}, false, err
		}
		moved.Landed, moved.Warnings = true, warnings
		s.add(moved)
	} else {
		s.add(SyncResult{Warnings: warnings})
	}
	return SyncResult{}, false, &MergeFailedError{Remote: s.remote, Failed: failed, Merged: s.res}
}

// landPartial moves the board to the partial merge and classifies it, under
// one hold and the classifying on its own context: a cancel after the move
// must not cost the caller the MergeFailedError, which is what tells the user
// what failed. It fails with repository.ErrRefChanged when the board is no
// longer at local.
func (s *syncer) landPartial(ctx context.Context, board *boardRef, local, remoteTip, partial repository.Hash) (SyncResult, error) {
	defer interrupt.Hold()()
	err := board.move(ctx, local, partial)
	if errors.Is(err, repository.ErrRefChanged) {
		return SyncResult{}, err
	}
	if err != nil {
		return SyncResult{}, fmt.Errorf("tasker: moving %s: %w", boardRefName, err)
	}
	if afterPartial != nil {
		afterPartial()
	}
	return s.classify(context.Background(), local, remoteTip, partial, false)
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
// node, and returns the scratch board's tip and tree and the entities that
// failed to merge, sorted by namespace and then id.
func (s *syncer) mergeOnScratch(ctx context.Context, local repository.Hash, self entity.Id) (tip, tree repository.Hash, failed []MergeFailure, err error) {
	ref := openBoardRefAt(s.objs.objects, s.objs.gitDir, s.objs.dir, s.scratch, mergeRefKey)
	if err := ref.move(ctx, "", local); err != nil {
		return "", "", nil, fmt.Errorf("tasker: creating %s: %w", ref.name(), err)
	}
	// git-bug's merge works on a repository.Repo: the sync's own, with the
	// scratch board as its data for the length of the merge.
	saved := s.objs.composed.RepoData
	s.objs.composed.RepoData = newBoardStorage(s.objs.objects, ref)
	defer func() { s.objs.composed.RepoData = saved }()
	repo := s.objs.composed

	failed, err = mergeResults(ctx, identity.Namespace, identity.MergeAll(ctx, repo, s.remote))
	if err != nil {
		return "", "", nil, err
	}
	author, err := identity.Read(ctx, repo, self)
	if err != nil {
		return "", "", nil, fmt.Errorf("tasker: reading identity %s: %w", self.Human(), err)
	}
	resolvers := entity.Resolvers{
		&identity.Identity{}: entity.NewCachedResolver(identity.NewSimpleResolver(repo)),
	}
	bugs, err := mergeResults(ctx, bugsNamespace, bug.MergeAll(ctx, repo, resolvers, s.remote, author))
	if err != nil {
		return "", "", nil, err
	}
	failed = append(failed, bugs...)
	slices.SortFunc(failed, func(a, b MergeFailure) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.ID, b.ID))
	})
	tip, tree, err = ref.tip(ctx)
	return tip, tree, failed, err
}

// mergeResults drains one MergeAll's results over namespace and returns the
// entities that could not be merged, with git-bug's reasons. A cancelled
// context is the interrupt, not a failure.
func mergeResults(ctx context.Context, namespace string, results <-chan entity.MergeResult) ([]MergeFailure, error) {
	var failed []MergeFailure
	for r := range results {
		if r.Status != entity.MergeStatusInvalid && r.Status != entity.MergeStatusError && r.Err == nil {
			continue
		}
		reason := r.Reason
		if r.Err != nil {
			reason = r.Err.Error()
		}
		failed = append(failed, MergeFailure{ID: r.Id.String(), Namespace: namespace, Reason: reason})
	}
	if ctx.Err() != nil {
		return nil, ErrSyncInterrupted
	}
	return failed, nil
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
// to that side's list. When sending is false the merge is not pushed: a task
// whose head is still the local one was neither sent nor received.
func (s *syncer) classify(ctx context.Context, local, remote, merged repository.Hash, sending bool) (SyncResult, error) {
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
		case !sending && m == l:
		case !sending && m == r:
			res.Received = append(res.Received, id)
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
