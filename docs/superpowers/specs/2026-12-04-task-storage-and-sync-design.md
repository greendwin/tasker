# Task storage under one ref, and sync — design

Covers the storage half of f3 and its sync half. The journal part of f3 is unchanged from
`2026-11-27-tasker-go-rework-design.md` §Journal and is not repeated here. Where this
document disagrees with that one (§Sync, the refspec in §Migration, the "share data with
the git-bug CLI" comment in `internal/gitbug/repo.go`), this one wins.

## Intent

Tasks are git-bug entities, and git-bug keeps one ref per entity: `refs/bugs/<id>` and
`refs/identities/<id>` locally, `refs/remotes/<remote>/bugs/<id>` for what a remote holds.
On the user's side this is ugly:

- `git log --graph --all` walks every one of them. In this repository that is 133 task refs,
  760 commits shown instead of 164, each task a disconnected little history.
- VSCode's Git Graph, `git branch -r` and anything else that reads `refs/remotes/` show the
  remote-tracking refs as remote branches — hundreds of `origin/bugs/<hash>`.
- f3 as first specified would have made it worse: its `tasker init` refspec creates the
  whole remote-tracking set on every plain `git fetch`.

The fix is to store the whole board under **one ref that points at a git tree, not a
commit**. git tools that walk history (`git log --all`, Git Graph) follow commits only, so
the board disappears from them; it is still reachable, so `git gc` keeps it and `git
push`/`git fetch` carry it.

Verified before writing this:

- A ref pointing at a tree is invisible to `git log --all` and `--graph --decorate`, survives
  `git gc --prune=now`, and pushes and fetches between local repositories.
- GitHub accepts it: a tree pushed to `refs/tasker/probe` on `origin` was accepted as a new
  reference.
- Git refuses trees nested deeper than `core.maxTreeDepth` (default 4096): a 5000-deep
  chain was rejected on push with `unpacker error`. The layout below keeps depth constant.
- git-bug derives an entity's id from its first operation, not from a git commit
  (`entity/dag/entity.go`, `Entity.Id`), so rewriting storage keeps every task id.

## Goals

- No tasker ref is visible to history-walking git tools or under `refs/remotes/`.
- git-bug stays the engine — its DAG, operations, merge, cache and index run unchanged —
  and tasker can move to newer git-bug versions. tasker replaces git-bug's storage and
  transport through the public interfaces git-bug defines for exactly that
  (`repository.RepoData`, `repository.RepoRemote`, assembled with
  `repository.ComposedRepo`), never by patching or forking git-bug.
- `tasker sync` moves tasks to and from a remote: fetch, merge, push, retry on a lost race.
- The TUI shows how many tasks are unsynced, syncs on F5 and optionally on a timer.
- Existing boards (local `refs/bugs/*`, `refs/identities/*`) migrate with every id, alias,
  parent link, status and order intact.

## Non-goals

- **Compatibility with the `git bug` CLI.** It will no longer see tasker's data, and tasker
  will no longer see bugs it creates. Decided by the user.
- **Plain `git fetch` / `git push` carrying tasks.** `tasker sync` is the only way tasks
  travel. Decided by the user. `tasker init` therefore configures no refspec.
- Cleaning up `refs/bugs/*` already pushed to a remote. The README says how to delete them
  (`git push <remote> --delete ...`); tasker does not touch remote refs outside its own.
- The journal (unchanged, see the parent spec).

## Anti-goals

- Reimplementing git-bug's merge, operation format or entity model. If the adapter starts
  needing to understand operations, the approach has failed.
- A sync that can silently lose a write — from another process locally, or from another
  machine pushing between our fetch and our push.
- Network access on the path of an ordinary command.

## Constraints

- Windows, Linux and macOS (as the parent spec). Paths through `path/filepath`.
- git-bug pinned in `go.mod`; only `internal/gitbug` imports it.
- Task state is global to the repository, shared by all worktrees.
- An agent and the TUI writing at the same time is routine, not exceptional.

## Approaches

1. **Remote-tracking refs only during a sync.** Keep git-bug's storage; `tasker sync`
   creates `refs/remotes/<r>/bugs/*`, merges, pushes, and deletes them, recording the synced
   heads in a file. Fixes Git Graph's remote branches, but local `refs/bugs/*` still flood
   `git log --all`. Rejected: fixes half the problem.
2. **Move git-bug's remote-tracking refs elsewhere** by intercepting ref calls. Same half-fix,
   with more wrapping. Rejected.
3. **The whole board in one tree ref** (chosen by the user). A `RepoData` adapter maps
   git-bug's refs and commits onto entries of one git tree; a `RepoRemote` adapter fetches
   and pushes that one ref. Fixes both halves. Costs an adapter around a git-bug interface
   and a one-time migration.

## Storage layout

```
refs/tasker/data                    → tree (the board)
├── bugs/
│   └── <entity-id>/
│       ├── head                    → blob: hex hash of the entity's current node
│       └── <node-hash>/            → tree: one node (stands in for one git commit)
│           ├── tasker-node         → blob: format marker and version, e.g. "1"
│           ├── data                → git-bug's own tree for that commit, unchanged
│           ├── parents             → blob: parent node hashes, hex, one per line
│           └── signature           → blob, only when git-bug asked for a signed commit
└── identities/
    └── <entity-id>/ …              same shape

refs/tasker/remotes/<remote>        → tree, same shape: the board as last fetched from
                                      or pushed to <remote>
```

- **Every node of an entity sits flat in the entity's folder**, so the tree depth is
  constant (root/namespace/entity/node/data…) however long a task's history grows. Nested
  parent subtrees were rejected because they hit `core.maxTreeDepth`.
- **A node's hash is the hash of its node tree.** That is the "commit hash" git-bug sees.
  `ReadCommit(h)` reads tree `h` straight from the object store: no index or lookup table is
  needed, and `ListCommits` walks `parents`.
- **`ReadTree(h)`** on a node hash returns the entries of its `data` tree (git-bug passes
  commit hashes there); on any other tree, that tree's entries. The `tasker-node` marker is
  what tells a node apart; git-bug's own trees never contain that name.
- Commit signatures: the adapter stores the signature git-bug produces and returns the
  node's canonical bytes as `SignedData`, enough to pass git-bug's signature conformance
  test. tasker itself does not sign; no existing entity is signed (checked).

## The adapter (`internal/gitbug`)

tasker opens git-bug with `repository.OpenDefault(gitDir, "tasker")` and replaces two
fields of the returned `ComposedRepo`. Taking the rest from `OpenDefault` (config, keyring,
local storage, index, clocks) keeps details such as the index file name in step with
git-bug upgrades; copying that setup by hand would not.

**`RepoData`** — storage, as above.

- `StoreData`, `StoreTree` write plain git objects (delegate to git-bug's go-git repo).
- `StoreCommit` / `StoreSignedCommit` write a node tree and return its hash. The node is not
  reachable yet; that is the same as a loose commit in git and is fine.
- `ListRefs` / `ResolveRef` read `head` blobs under `refs/tasker/data`.
- `UpdateRef(ns, key, old, new)` keeps git-bug's compare-and-swap contract: if the entity's
  current head is not `old`, return `ErrRefChanged`. Otherwise it adds `new` and every
  ancestor of `new` not already in the entity's folder (walking `parents` until it meets
  known nodes — a merge brings in remote nodes this way), sets `head`, writes a new root tree,
  and moves `refs/tasker/data` with a compare-and-swap on the root ref itself.
- **Concurrent writers.** If the root ref moved underneath (another process wrote a
  *different* entity), rebuild on the new root and retry the root swap; only a change to
  *this* entity's head is reported to git-bug as `ErrRefChanged`. Retries are bounded and
  fail with a clear message.
- `RemoveRef` drops the entity's folder.
- Namespaces are not limited to `bugs` and `identities`: any namespace git-bug passes is a
  top-level folder (git-bug's conformance suites use others, e.g. `update-ref`).
- The root ref swap can use go-git's `GoGitRepo.UpdateRef` (`repository/gogit_refs.go`),
  which already does a cross-process compare-and-swap with git's lock-file protocol.
- Tracking-ref methods (`ListTrackingRefs`, `ResolveTrackingRef`, `RemoveTrackingRef`) read
  and edit `refs/tasker/remotes/<remote>` the same way.

**`RepoRemote`**

- `FetchRefs(remote, ns...)`:
  `git fetch <remote> +refs/tasker/data:refs/tasker/remotes/<remote>`. One ref carries both
  namespaces, so the namespaces argument just selects nothing extra. A remote with no
  `refs/tasker/data` yet is an empty board, not an error.
- `PushRefs(remote, ns...)`: push `refs/tasker/data` to the remote's `refs/tasker/data`
  with `--force-with-lease=refs/tasker/data:<hash of our tracking ref>` (or "must not
  exist" when we have none). Tree refs have no fast-forward, so the push is forced, and the
  lease is what keeps another machine's push from being overwritten. On success the
  tracking ref is set to what was pushed. A lease failure is reported as a distinct error.
- Transport: the `git` binary, so SSH keys, credential helpers and Windows behave as they do
  for the user's own `git push`. (go-git's transport is a frequent source of auth failures.)
  git-bug's own git-binary wrapper cannot be reused (its runner is unexported and its
  refspecs are per-namespace globs), so tasker carries the same hardening itself: only
  configured remotes, `--end-of-options`, hooks off, no prompts (`GIT_TERMINAL_PROMPT=0`,
  ssh `BatchMode=yes`), `git-*` environment cleared, the right working directory for
  worktrees, cancellation through the context.

**Change watching** (the TUI's live refresh): the board is one ref now. tasker supplies its
own `repository.ChangeSource` that watches `refs/tasker/data` — the loose ref file and
`packed-refs` in the common git directory, fsnotify with git-bug's `Periodic` source as the
backstop — and names the changed entities by diffing the old and new root trees (cheap:
compare `head` blob hashes).

**Local storage directory**: tasker's index and clocks move from `<gitdir>/git-bug` to
`<gitdir>/tasker`, so a leftover git-bug index can never be mistaken for current. The index
rebuilds itself on first open.

## Sync

`tasker sync [--remote <name>]`:

1. Fetch (`FetchRefs`).
2. Merge: git-bug's `RepoCache.MergeAll(remote)`, unchanged. It reads local heads from
   `refs/tasker/data` and remote heads from `refs/tasker/remotes/<remote>` through the
   adapter, fast-forwards or writes merge nodes, and updates local heads with `UpdateRef`.
   A merge result of `ErrRefChanged` (a local write landed during the merge, routine with
   an agent running) reruns the merge for that entity, bounded.
3. Self-heal, as after any read (parent spec §Self-healing).
4. Push (`PushRefs`). On a lease failure, go back to 1. Give up after 3 rounds with an error
   saying someone else keeps pushing.

**A push never drops what the remote holds.** Pushing a tree ref replaces the remote's
tree wholesale, and the lease only proves nobody pushed since our fetch — not that our
tree contains everything the fetched one did. So the pushed tree is built, not just the
local ref sent:

- Per entity: push the local head only when it contains the remote head (the remote head is
  among its nodes). Otherwise — merge failed, entity unreadable by this version (newer
  format, reported Invalid), identity diverged, no user identity to sign a merge with —
  keep the remote's entry as it is.
- Entities only the remote has: kept, whether or not they were merged.
- Top-level entries this build does not know (a later namespace, a node marker version it
  does not read): kept from the remote.
- Every entity kept this way is reported in the sync summary as not synced, with git-bug's
  reason, and sync exits non-zero. It never fails silently, and it never blocks the
  entities that did merge.

It prints what changed: tasks received, tasks sent, merges, and any conflicts git-bug
reported (`MergeResult` statuses).

**Remote choice**: `--remote`, else `tasker.sync.remote`, else `origin` if it exists, else
the only remote, else an error naming the remotes.

**Unsynced count**: entities whose `head` in `refs/tasker/data` differs from (or is missing
in) `refs/tasker/remotes/<remote>`. Pure local computation, no network.

**TUI**: unsynced count in the status bar; F5 runs a sync in the background;
`tasker.sync.interval` (git duration string, unset = off) syncs on a timer. Sync never
blocks the UI and failures show in the status bar, never a modal (as the parent spec).

**u1 answered**: a task counts as pushed if its entity exists in
`refs/tasker/remotes/<remote>` for any remote. Since tasks travel only through `tasker
sync`, which always updates that ref, the gap u1 describes (pushed by plain `git push`,
never fetched back) no longer exists. `move --delete` refuses such tasks, as today.

**Settings** in git config under `tasker.*`: `tasker.sync.remote`, `tasker.sync.interval`.

## Migration

`tasker upgrade` (r7) gains a storage step and runs it first; the `.tasker/` import then
writes into the new storage. A repository with legacy refs and no `refs/tasker/data` makes
every other command fail with "run `tasker upgrade`" — never a silent auto-migration, since
it rewrites all task data.

The storage step:

1. Back up: `git bundle create <gitdir>/tasker/legacy-refs.bundle` with every
   `refs/bugs/*`, `refs/identities/*` and `refs/remotes/*/bugs|identities/*`.
2. For every legacy entity, walk its commits oldest first and write one node per commit:
   `data` = the commit's tree, `parents` = the already-converted parent nodes. Signed
   commits are not expected; if one is met, stop and report it.
3. Migrate remote-tracking refs into `refs/tasker/remotes/<remote>` the same way, so the
   unsynced count and u1 stay correct straight after migrating.
4. Verify: open both storages through git-bug and compare, per entity, the id, the number
   of operations and the derived task (title, status, labels). Any difference aborts with
   nothing deleted.
5. Write `refs/tasker/data` and `refs/tasker/remotes/*`, then delete the legacy local refs,
   the legacy remote-tracking refs (`refs/remotes/*/bugs/*`, `refs/remotes/*/identities/*`)
   and the git-bug index directory.
6. Print a summary and the backup path, and say how to delete `refs/bugs/*` already on the
   remote.

Re-running reports there is nothing to migrate.

**Legacy refs appearing after migration** (an old tasker binary or `git bug` still writing
`refs/bugs/*`): commands keep working on `refs/tasker/data` and print a one-line warning
that legacy refs exist and `tasker upgrade` will fold them in. `upgrade` then converts them
and merges them into the board with git-bug's merge, treating them like a remote, and
deletes them as in step 5.

**Two machines**: if one machine migrates and syncs, another un-migrated machine running the
new tasker is told to run `upgrade` first; it migrates its own local refs, then `tasker sync`
merges the two boards with git-bug's normal merge (same entity ids on both sides).

## Testing

- The `RepoData` adapter passes git-bug's own conformance suites from
  `repository/repotest` (`RepoDataTest`, `RepoDataUpdateRefTest`, `RepoDataSignatureTest`).
  This is also the upgrade check for storage: a newer git-bug brings newer suites.
- `RepoRemoteTest` cannot run against tasker's transport (it checks results through
  one-ref-per-entity storage), so the transport has its own tests, porting the suite's
  cases that apply: `insteadOf`, `pushurl`, several remote URLs, unknown remote, option
  injection through a remote name, cancellation.
- Sync never drops remote data: a remote entity that fails to merge (diverged with no
  identity, newer format, diverged identity), a local write during the merge, and an
  unknown top-level entry all survive a push intact.
- Two-process tests: concurrent writes to different entities both land; to the same entity,
  one gets `ErrRefChanged`.
- Sync between two clones and a bare remote, including a push race (lease failure → refetch
  → merge → push).
- Migration of a fixture board: ids, aliases, parents, order, statuses identical; backup
  bundle restorable.
- `git log --all` in a migrated repository shows no task commits; `git for-each-ref
  refs/remotes` shows no task refs.

## Suggested slicing

1. **Storage adapter** — `RepoData` over `refs/tasker/data`, conformance suites, concurrency,
   change source; tasker opens through it. (Behind the scenes until 2 lands.)
2. **Migration** — the storage step of `tasker upgrade`; legacy detection on open.
3. **Sync** — `RepoRemote`, `tasker sync`, remote choice, u1's pushed check.
4. **TUI sync** — unsynced count, F5, timer.
5. **Journal** — as in the parent spec.

## Left to the builder

- The exact retry bounds and back-off for the root ref compare-and-swap.
- Whether to cache the root tree between calls within one process, and how to invalidate it.
- How the node canonical bytes for `SignedData` are laid out.
- Whether `tasker init` still has anything to do (it no longer sets a refspec).
- Output format of `tasker sync`'s summary.
