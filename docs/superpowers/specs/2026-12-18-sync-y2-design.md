# Sync, second slice (Y2): merge diverged boards — design

Story: y2/d1552a7 (sync: share the board with a remote). Slice: c8/c025057. Folds in the
sync follow-ups g1/7caa9ae, j7/5fb05ee, m7/82cb939 and t9/f0d31a3 (under p4). Built on Y1
(`done/2026-12-14-sync-y1-design.md`) and its pre-merge fixes. Input:
`2026-12-04-task-storage-and-sync-design.md` §Sync steps 3-6 (input, not a decided design).

## Intent

Y1 syncs a board when only one side changed and refuses diverged boards ("Merging
diverged boards is not built yet"). Two people working on one remote diverge on every
sync, so without Y2 sync is a single-writer tool. Y2 merges diverged boards, including two
chains with no common commit, then pushes the result. When it finishes, the prototype
milestone is done.

## Goals

- `tasker sync` on diverged boards merges every task and identity with git-bug's own
  entity merge, writes one board merge commit with both tips as parents, heals the merged
  board and pushes, all in one run.
- A task that fails to merge never reaches the remote: nothing is pushed, what merged is
  kept locally, the failures are listed with what to do, and the exit status is non-zero.
- One summary for every outcome, saying what was received, sent and merged, naming the
  tasks that arrived (g1/7caa9ae, j7/5fb05ee).

## Non-goals

- A sync lock: each sync has its own scratch namespace and every ref move is a
  compare-and-swap, so two syncs racing in one clone stay correct (one does an extra
  round).
- Importing unmigrated remotes (a remote with git-bug refs and no board), `--prune-legacy`,
  interactive credentials, background sync, the TUI: they stay under p4/Y4/r8.
- Per-task actions in the summary (new/updated/merged per line, j7's "maybe"): a follow-up
  on top of the new layout.

## Anti-goals

- A push that overwrites a remote task version this side has not merged. No commit that
  names the remote tip as a parent may lack any of the remote's entity heads' history.
- A merge that leaves this build unable to open its own board.
- A half-merged live board: the live `refs/tasker/data` moves once per merge, by
  compare-and-swap, never entity by entity.

## Constraints

- Only `internal/gitbug` imports git-bug (TestOnlyGitbugPackageImportsGitBug).
- Windows: no shell, paths through `filepath` where they are files, git paths with `/`.
- Ctrl+C: every ref move is one write held under `interrupt.Hold`, as in Y1 (m3/862718f).
- The board ref, tracking ref and scratch refs keep Y1's names and the compare-and-swap
  rules (`setTracking`, `boardRef.move`).
- Never push when any entity fails to merge (storage spec reviews).

## Approaches

1. **Merge on a scratch board (chosen).** Seed a scratch board ref with the local tip and
   run git-bug's `identity.MergeAll` then `bug.MergeAll` over a `boardStorage` on that ref,
   the remote board being the tracking side. Then one board commit with the scratch tree and
   two parents is compare-and-swapped onto `refs/tasker/data`. It reuses the scratch
   `boardStorage` fast-forward already uses, `trackingTree` (git-bug reads the remote board
   as tracking refs) and `boardWithHead` (copies the remote's node trees in), and git-bug's
   dag merge does validation, clocks and the merge node. A race is just another round; the
   live board is never half merged.
2. `cache.MergeAll` on the live board, as the storage spec literally says: one board
   commit per merged entity, partial merges on the live board on failure, and scope squash
   makes one-parent commits.
3. Own tree-level merge: re-implements git-bug's operation validation and clock handling,
   which is where MergeStatusInvalid comes from.

## Design

### One round

Y1's round is unchanged up to `relate` (fetch into the scratch namespace, `setTracking`,
read the local tip). `relEqual`, `relBehind`, `relAhead` act as in Y1. Diverged (including
no common commit) now merges:

1. **Refuse what cannot be merged.** If the remote board holds an identity or a task this
   build cannot read (`hidden`, a newer format), refuse with `ErrRemoteNeedsNewer` as
   fast-forward does, changing nothing.
2. **The author.** The merge needs the user's identity for a task changed on both sides
   (git-bug's merge node has an author). Before merging, resolve it the way every write
   does (`Repo.author()`: the configured identity, else carried over, else created from
   git `user.name`/`user.email`). Creating it is an ordinary board write before the merge;
   the round then re-reads the local tip. A missing `user.email` fails the sync before
   anything is merged, with the existing message.
3. **Merge on scratch.** Create a scratch board ref `refs/<scratch>/merge` at the local tip.
   Over a `repository.Repo` whose `RepoData` is a `boardStorage` on that ref (the
   `ComposedRepo` the sync opened, clocks included), run `identity.MergeAll(ctx, repo,
   remote)` to the end, then `bug.MergeAll(ctx, repo, resolvers, remote, author)` to the
   end (identities first: tasks resolve their authors through them). The author is read from
   the scratch board after the identity merge. Each result is collected: id, status, reason.
   The tracking side is `refs/tasker/remotes/<remote>/data`, which `setTracking` has just
   moved to the fetched remote tip. Entities whose remote head is already in the local
   history come back as MergeStatusNothing and cost nothing.
4. **The merged tree.** The new board tree is the scratch tip's tree, plus every top-level
   entry other than `bugs` and `identities` from both sides (see Top level).
5. **Failures.** A cancelled context (Ctrl+C) during MergeAll is not a failure: the
   scratch ref is dropped, the board is not moved, and the sync ends with
   `ErrSyncInterrupted`. Otherwise, when any result is MergeStatusInvalid or
   MergeStatusError (or MergeAll reports an error without an id), the merge commit has **one** parent, the local tip, and
   the round ends after moving the board: nothing is pushed, the tracking ref stays at the
   remote tip, and `Sync` returns a `*MergeFailedError` (see Failures). The next sync sees the
   boards still diverged and merges only what is left.
6. **Commit and move.** Otherwise the commit has parents (local tip, remote tip), in that
   order. The board commit's message is `Merge <remote>'s board` and its author is the board
   writer identity from git config, as every board commit. `boardRef.move(local, merge)` is
   compare-and-swap under `interrupt.Hold`; when the board moved meanwhile, the round ends
   and the next round starts over (bounded by `maxSyncRounds`, ending in
   `syncKeptChangingError` as in Y1). The scratch merge ref is removed with the rest of the
   scratch namespace.
7. **Heal.** After a successful move, `SyncOptions.AfterMerge` runs, when set (see Heal).
8. **Push.** The round reads the local tip again (the merge, or a heal on top of it) and
   pushes it exactly as `relAhead` does, with `tracking` = the remote tip. A push lost to a
   faster pusher (`pushLost`) starts another round, which fetches, finds the boards diverged
   again or ahead, and goes on.

### Top level

The board root holds `bugs/`, `identities/` and whatever a newer tasker adds (a README
blob, other namespaces). The merged root is: `bugs` and `identities` from the scratch tip;
every other entry from the local root; every other entry the remote root has and the local
does not. An entry both roots have with different hashes keeps the local one and adds a
warning to the result: `<name> differs on <remote>'s board; kept this one`. A newer
tasker's marker that makes the board unreadable is already refused by step 1.

### Failures

`MergeFailedError{Remote string; Failed []MergeFailure; Merged SyncResult}`, with
`MergeFailure{ID, Namespace, Reason string}`, `Is(ErrMergeFailed)`. `Merged` says what the
one-parent commit received (step 5), so the CLI prints the summary first. Then:

```
tasker: 2 tasks from origin could not be merged, so nothing was sent:
  a1/abc1234  <git-bug reason>
  def5678     <git-bug reason>
What merged is kept here. Fix or remove those tasks on one side and sync again;
a task this tasker cannot read needs a newer tasker on this side.
```

Task names follow `nameChanged`'s rules (alias/id when the merged board has it, else the
short id); an identity is named `identity <short id>`. Exit status 1.

### Heal

`SyncOptions.AfterMerge func() error` is called by `gitbug.Sync` after the merge commit
lands and before the push. `app.Sync` sets it to: open the app on `dir` the ordinary way,
run `Heal`, close. Repairs after a merge are the board's usual ones (a done story with a
reopened child, duplicate categories, aliases), written as their own commits on top of the
merge. A failing `AfterMerge` does not stop the sync: the merge is pushed unhealed and the
error becomes a warning (`could not heal the merged board: ...`); the next writing command
heals as usual.

### Result and output

`SyncResult` becomes:

```go
type SyncResult struct {
	Remote   string
	Received []string // ids changed only on the remote side, now here
	Sent     []string // ids changed only here, now on the remote
	Merged   []string // ids changed on both sides, merged
	Landed   bool     // a push, fast-forward or merge moved a board
	Warnings []string
}
```

`SyncDirection` and `DivergedError` are removed. Fast-forward fills `Received`, push fills
`Sent`. A merge classifies each entity whose head differs between the local and remote
boards by its head on the merged board, entity by entity (so it is right with no common
commit too): merged head = the remote head → Received; = the local head → Sent; anything
else (git-bug wrote a merge node) → Merged. An entity only one side has goes to that
side's list. The push that follows a merge adds nothing to these lists: what it sends is
already in Sent or Merged. A sync that pushed in one round and fast-forwarded in a later
one keeps both (g1/7caa9ae). An id appears in one list only. The lists hold task ids (the `bugs` namespace), as Y1's `Changed` does.

**Anything that landed is reported.** Once a push, a fast-forward or a merge has landed,
every later error of the sync (a failed push after a merge, running out of rounds, Ctrl+C,
a close error) comes back as `PartialSyncError` carrying the `SyncResult` so far, so the CLI
prints the summary before the error. A failure before anything landed stays a plain error.

The CLI prints, to stdout:

```
Synced with origin: received 3 tasks, merged 2 tasks, sent 5 tasks.
  received  b4/1a2b3c4  Fix the login page
  received  c7/5d6e7f8  Write the migration guide
  merged    d2/9a8b7c6  Sync: merge diverged boards
```

- The first line lists the non-empty parts in the order received, merged, sent, each as
  `changedNames.summary()` (so categories and unreadable tasks are counted as today).
  Nothing in any list: `Up to date with origin.` (unchanged). Only an identity or other
  non-task change: `Synced with origin: board changes only.`
- Then one line per received or merged task, received first, each sorted by alias/id: the
  verb, the task as `render.HeaderRef`, two spaces, its title. At most 10 lines; more
  ends with `  … and N more`. Sent tasks are counted only. Unreadable tasks and categories
  are counted, never listed. A board that cannot open lists short ids without titles.
- `tasker sync -v` (`--verbose`) lists every received, merged and sent task, without the
  cap.
- Warnings follow on stderr as today.

l5/e43cca9 (nested parentheses in moved/diverged lines) goes away with these lines.

### Close errors (t9/f0d31a3)

`Sync`'s deferred close follows the rule above: a close failure after anything landed is a
`PartialSyncError` carrying the result.

### Cleanups (m7/82cb939)

- `scratchNS` (an alias of `s.scratch`) goes; the start-of-round `clearScratch` goes when
  each sync's namespace is fresh (the end-of-round clear stays).
- `s.sent []string` with nil as "not sent" becomes the accumulated `SyncResult`.
- `reportMoved`'s duplicated line expression goes with the new output.
- The missing test for push then fast-forward in one sync is the g1 test.

### Docs

README's sync section: diverged boards merge; what a failed merge means and what to do;
the summary and `-v`. CHANGELOG Unreleased: "tasker sync merges diverged boards" and the new
summary. `tasker sync --help` Long drops "merging them is not built yet" and says diverged
boards are merged, and that nothing is sent when a task cannot be merged.

## Testing

Each in `internal/gitbug` against two clones and a bare remote (Y1's test helpers),
unless named for the CLI:

- Diverged, different tasks changed on each side: one merge commit with parents (local,
  remote); both edits present on both sides afterwards; Received/Sent as expected.
- Diverged, the same task changed on both sides: Merged holds it, both operations present
  after the merge, the merge node authored by this side's identity.
- No common commit (two boards created independently): merges, both sets of tasks present.
- A new identity on each side (different ids), and a new identity on the remote only.
  (tasker never edits an identity after creating it, so an identity changed on both
  sides only comes from outside tasker; git-bug refuses that merge as
  MergeStatusInvalid, which is an ordinary failure under step 5. Not tested further.)
- A remote task that is invalid (a corrupted operation): `MergeFailedError` naming it;
  nothing pushed (remote ref unchanged); local board moved by a one-parent commit holding
  the other remote changes; the next sync, after the bad task is fixed remotely, merges and
  pushes.
- Remote holding a task this build cannot read: `ErrRemoteNeedsNewer`, local unchanged.
- The local board moves between the merge and the move (the `duringSyncRound` seam or a
  new one): the round reruns and the result holds the later write.
- Unknown top-level entries: one on the remote only, one on each side with different
  content (local kept, warning), and both kept after push.
- AfterMerge: called once after the merge and before the push; its commit is pushed; an
  error from it becomes a warning and the merge still pushes.
- A user without `user.email` and no identity: fails before merging, nothing changed.
- g1: push lands, then the remote moves and the next round fast-forwards: Sent and
  Received both reported.
- t9: a close error after a landed push comes out as a PartialSyncError with Sent.
- A merge lands, then the push fails: PartialSyncError carrying Received/Merged; the CLI
  prints the summary, then the error.
- Ctrl+C during the merge: board unchanged, ErrSyncInterrupted.
- Classification with no common commit: a task only one side changed is Received or
  Sent, not Merged.
- CLI: the summary line for each combination, the 10-line cap and `… and N more`, `-v`,
  the board-changes-only line, the failure message and exit status 1, titles absent when
  the board cannot open.

## Decisions (calls made in the conversation)

- Merge on a scratch board with git-bug's MergeAll; one two-parent commit, CAS-moved,
  bounded rerun (proposal 2).
- On any failed entity: push nothing, keep the rest locally as a one-parent commit, list
  failures, exit non-zero (3).
- Identity resolved before merging; unreadable remote entities refuse the merge (4).
- Top level is a union, local wins a clash with a warning (5).
- Heal through an AfterMerge hook before the push (6).
- One summary with received/merged/sent, titles for received and merged, `-v` for all;
  DivergedError and SyncDirection removed (7).
- g1, j7, m7, t9 folded in; l5 cancelled; lock and other open questions deferred (8).
- Execution: subagents for the merge and failure tasks, native for output, cleanups and
  docs (9B).

## Calls made after the builder check

- Merged means a merge node was written; classification is by the merged head per entity.
- Any error after something landed is a PartialSyncError with the result so far.
- Ctrl+C during the merge changes nothing.
- An identity changed on both sides is an ordinary merge failure; tasker does not merge
  identities itself.

## Left to the builder

- A two-parent variant of `boardRef.commit` (it takes one parent today).
- Step 1's check of the remote's unreadable tasks lists the fetched scratch board's refs
  (`ListTrackingRefs` does not filter them).
- Resolvers for `bug.MergeAll` outside the cache.

- How the scratch `ComposedRepo` is assembled for MergeAll (swapping `RepoData` on the
  sync's own `ComposedRepo`, as `openBoardOn` does, or a small wrapper), and how the
  author's `identity.Interface` is read from the scratch board.
- Whether step 2's identity write opens the full `Repo` or reuses the author logic without
  the cache.
- Exact wording of warnings and of the failure reasons git-bug returns.
- How the merge test fakes an invalid remote entity.
