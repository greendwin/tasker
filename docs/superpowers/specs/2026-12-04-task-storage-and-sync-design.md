# Task storage on one board branch, and sync — design

> **Superseded in part (2026-12-04):** storage and migration are now designed in
> `2026-12-04-board-storage-design.md`. The sync and TUI sections here are input for the
> sync story's own design round, not a decided design.

Covers the storage half of f3/7a6f984 and its sync half. The journal part of f3/7a6f984 is unchanged from
`2026-11-27-tasker-go-rework-design.md` §Journal and is not repeated here. Where this
document disagrees with that one (§Sync, the refspec in §Migration, the "share data with
the git-bug CLI" comment in `internal/gitbug/repo.go`), this one wins.

## Intent

Tasks are git-bug entities, and git-bug keeps one ref per entity: `refs/bugs/<id>` and
`refs/identities/<id>` locally, `refs/remotes/<remote>/bugs/<id>` for what a remote holds.
On the user's side this is ugly:

- `git log --graph --all` walks every one of them: in this repository 133 task refs, 760
  commits shown instead of 164, each task a disconnected little history.
- VSCode's Git Graph, `git branch -r` and anything else reading `refs/remotes/` show the
  remote-tracking refs as remote branches — hundreds of `origin/bugs/<hash>`.
- f3/7a6f984 as first specified would have made it worse: its `tasker init` refspec creates the
  whole remote-tracking set on every plain `git fetch`.

The fix: the whole board lives in **one commit chain**. Locally it is `refs/tasker/board`;
on a remote it is an ordinary branch, `tasker/board`. Every tasker write is one commit whose
tree is the whole board. Users see a single line of board commits, labelled
`origin/tasker/board`, and nothing else.

> **Superseded for the remote placement (2026-12-06, z9/c5e15ca).** On a remote the board
> is the hidden ref `refs/tasker/data`, not a branch, tracked at
> `refs/tasker/remotes/<remote>/data` and updated only by `tasker sync`; locally it is
> `refs/tasker/data` too. The source is `2026-12-04-board-storage-design.md` §S4. The
> branch placement below and in §Goals is kept for its reasoning.

Other users of tasker must not be hurt by that branch, so it is built to be harmless when
checked out by accident, never pushed by accident, and easy to filter out.

### Verified before writing this

- **Fetch is incremental only over a commit chain.** A 200-task board, one task changed:
  a bare tree ref fetched ~2,200 objects (the whole board) — git's fetch negotiation only
  reasons about commits; a lone parentless commit per version also fetched everything; a
  chain with parents fetched 3 objects. Push was incremental in every case.
- GitHub accepts custom refs (`refs/tasker/probe` was accepted as a new reference).
- Git refuses trees nested deeper than `core.maxTreeDepth` (default 4096): a 5000-deep
  chain was rejected on push. The layout keeps tree depth constant.
- git-bug derives an entity's id from its first operation, not from a git commit
  (`entity/dag/entity.go`, `Entity.Id`; `entities/identity/version.go`), so changing the
  storage keeps every task id. Only `entities/identity/identity.go` passes a commit hash to
  `ReadTree`; `entity/dag/operation_pack.go` passes `Commit.TreeHash`, so `ReadCommit` on a
  node returns its `data` tree as `TreeHash` (`RepoDataTest` checks this).
- Today's board: 1,789 objects, ~240 KB packed.

## Goals

- One ref per place: `refs/tasker/board` locally, branch `tasker/board` on a remote,
  `refs/remotes/<remote>/tasker/board` as its tracking ref. No per-task ref anywhere.
  (Superseded for the ref names: see the note in §Intent.)
- git-bug stays the engine — its DAG, operations, merge, cache and index run unchanged —
  and tasker can move to newer git-bug versions. tasker replaces git-bug's storage and
  transport through the public interfaces git-bug defines for that (`repository.RepoData`,
  `repository.RepoRemote`, fields of `repository.ComposedRepo`), never by patching or
  forking git-bug.
- `tasker sync` moves tasks to and from a remote, incrementally, with ordinary
  fast-forward pushes. A plain `git fetch` also updates the tracking ref, which is all the
  unsynced count needs. (Superseded: the tracking ref is updated only by `tasker sync`;
  see the note in §Intent.)
- The TUI shows how many tasks are unsynced, syncs on F5 and optionally on a timer.
  (Superseded: no timer; see `2026-12-25-sync-completion-design.md`.)
- Existing boards migrate with every id, alias, parent link, status and order intact.

## Non-goals

- **Compatibility with the `git bug` CLI.** It will no longer see tasker's data, and tasker
  will no longer see bugs it creates. Decided by the user.
- **Plain `git push` carrying tasks.** Only `tasker sync` pushes. Decided by the user.
- Cleaning up `refs/bugs/*` already pushed to a remote. The README says how
  (`git push <remote> --delete ...`); tasker touches no remote ref but its branch.
- The journal (unchanged, see the parent spec) — though the board's commit messages make
  `git log origin/tasker/board` a rough one for free.

## Anti-goals

- Reimplementing git-bug's merge, operation format or entity model. If the adapter starts
  needing to understand operations, the approach has failed.
- A sync that can silently lose a write — from another local process, or from another
  machine.
- tasker writing to a ref a user can have checked out.
- Network access on the path of an ordinary command.

## Constraints

- Windows, Linux and macOS (as the parent spec). Paths through `path/filepath`.
- git-bug pinned in `go.mod`; only `internal/gitbug` imports it.
- Task state is global to the repository, shared by all worktrees.
- An agent and the TUI writing at the same time is routine, not exceptional.

## Approaches

1. **Remote-tracking refs only during a sync.** Keep git-bug's per-entity refs; delete the
   remote-tracking ones after each sync. Fixes Git Graph's remote branches, but local
   `refs/bugs/*` still flood `git log --all`. Rejected: half a fix.
2. **The board in one ref pointing at a bare tree.** Invisible to `git log --all`, but
   every sync downloads the whole board (fetch negotiation needs commits), pushes must be
   forced with a lease, and a pushed tree replaces the remote's wholesale. Rejected after
   measuring.
3. **The board as a commit chain on one branch** (chosen by the user). Incremental fetch
   and push, normal fast-forward pushes and git's own rejection of lost races, one visible
   line of history. Costs a visible branch on remotes, made harmless below.

## Storage layout

```
refs/tasker/board                   → commit (one per write), its tree:
├── README.md                       → what this branch is; do not merge; `git switch -`
├── bugs/
│   └── <entity-id>/
│       ├── head                    → blob: hex hash of the entity's current node
│       └── <node-hash>/            → tree: one node (stands in for one git-bug commit)
│           ├── tasker-node         → blob: format marker and version, e.g. "1"
│           ├── data                → git-bug's own tree for that commit, unchanged
│           ├── parents             → blob: parent node hashes, hex, one per line
│           └── signature           → blob, only when git-bug asked for a signed commit
└── identities/
    └── <entity-id>/ …              same shape
```

- **Board commits and entity nodes are different things.** Board commits form the branch's
  history; git-bug never sees them. Nodes form each entity's own DAG; they are trees, not
  commits, so they never show in `git log`.
- **Every node of an entity sits flat in the entity's folder**, so the tree depth is
  constant however long a task's history grows. Nested parent subtrees were rejected
  because they hit `core.maxTreeDepth`.
- **A node's hash is the hash of its node tree** — the "commit hash" git-bug sees.
  `ReadCommit(h)` reads tree `h` straight from the object store, no lookup table;
  `ListCommits` walks `parents`. Node hashes depend only on content, so migrating the same
  legacy entity on two machines yields the same nodes.
- **`ReadTree(h)`** on a node hash returns the entries of its `data` tree; on any other
  tree, that tree's entries. The `tasker-node` marker tells a node apart; git-bug's own trees
  never use that name.
- **Namespaces are open**: any namespace git-bug passes becomes a top-level folder
  (git-bug's conformance suites use others, such as `update-ref`).
- **No `.github/`, `.gitlab-ci.yml` or other tool files** ever appear in the board tree.
- Signatures: the adapter stores the signature git-bug produces and returns the node's
  canonical bytes as `SignedData`, enough for git-bug's signature conformance test. tasker
  does not sign; no existing entity is signed (checked).

## The board branch, made harmless

> **Superseded for the remote placement (2026-12-06, z9/c5e15ca).** On a remote the board
> is the hidden ref `refs/tasker/data`, not a branch, and tasker tracks each remote's board
> at `refs/tasker/remotes/<remote>/data`, updated only by `tasker sync`. The source is
> `2026-12-04-board-storage-design.md` §S4. The table and notes below are kept for their
> reasoning.

| | ref | written by |
|---|---|---|
| local board | `refs/tasker/board` | every tasker write |
| on a remote | `refs/heads/<branch>` | `tasker sync` only, fast-forward |
| tracking | `refs/remotes/<remote>/<branch>` | `tasker sync`, and any plain `git fetch` |

`<branch>` is `tasker.sync.branch`, default `tasker/board`.

- **Accidental checkout**: tasker never writes a ref under `refs/heads/`. `git switch
  tasker/board` creates the user's own local branch, which tasker ignores; the working tree
  shows only `README.md`, `bugs/` and `identities/`, and the README says how to get back.
- **Accidental push**: `git push --all` pushes local branches only; the board is not one.
  `git push --mirror` would delete the remote branch (no local `refs/heads/tasker/board`);
  the next `tasker sync` recreates it, since the local board is intact.
- **Accidental merge**: git refuses to merge it into a code branch ("unrelated histories")
  unless forced.
- **CI**: GitHub Actions and GitLab CI read pipeline definitions from the pushed commit;
  the board has none, so no CI runs.
- **Filtering**: one prefix, `tasker/**`, for rulesets ("require PR on all branches" must
  exclude it), Git Graph filters and scripts. The README of tasker documents this.
- **Name clash**: git cannot hold both a branch `tasker` and `tasker/board`. Sync reports
  the conflict and points at `tasker.sync.branch`.
- **Reflog**: git keeps reflogs for `refs/heads`, `refs/remotes` and `refs/notes` only by
  default, so per-write commits on `refs/tasker/board` do not grow a reflog.

## The adapter (`internal/gitbug`)

tasker opens git-bug with `repository.OpenDefault(gitDir, "tasker")` and replaces the
`RepoData` and `RepoRemote` fields of the returned `ComposedRepo`. Taking the rest from
`OpenDefault` (config, keyring, local storage, index, clocks) keeps details such as the
index file name in step with git-bug upgrades. The local storage directory moves from
`<gitdir>/git-bug` to `<gitdir>/tasker`, so a leftover git-bug index can never be mistaken
for current; the index rebuilds on first open.

**`RepoData`**

- `StoreData`, `StoreTree` write plain git objects (delegate to git-bug's go-git repo).
- `StoreCommit` / `StoreSignedCommit` write a node tree and return its hash. The node is not
  reachable until `UpdateRef`, like a loose commit in git.
- `ListRefs` / `ResolveRef` read `head` blobs from the tree of `refs/tasker/board`.
- `UpdateRef(ns, key, old, new)` keeps git-bug's compare-and-swap contract: if the entity's
  head in the current board is not `old`, return `ErrRefChanged`. Otherwise add `new` and
  every ancestor of `new` not yet in the entity's folder (walk `parents` until meeting known
  nodes — a merge brings remote nodes in this way), set `head`, write the new board tree,
  and a board commit with the current tip as its only parent, and move
  `refs/tasker/board` with a compare-and-swap from that tip.
- **Concurrent writers**: if the board ref moved underneath (another process wrote a
  different entity), rebuild on the new tip and retry; only a change to *this* entity's
  head reaches git-bug as `ErrRefChanged`. Retries are bounded and end with a clear
  message. go-git's `GoGitRepo.UpdateRef` (`repository/gogit_refs.go`) already does a
  cross-process compare-and-swap with git's lock-file protocol.
- `RemoveRef` drops the entity's folder (one board commit).
- Board commits are written with go-git directly (tasker opens its own go-git handle on the
  same repository, inside `internal/gitbug`), because git-bug's `StoreCommit` hard-codes an
  empty author, committer and message (`repository/gogit.go`) and the board's history is
  user-visible. A `git commit-tree` process per write was rejected for its cost on Windows.
  The handle only writes commit objects; everything else still goes through git-bug.
- Board commit metadata: author and committer from git's `user.name`/`user.email`, falling
  back to `tasker`. The message names what changed — at least the namespace and entity id;
  the app layer may pass a better line (`c4: start`) through the context, and a cascade
  that touches several tasks in one command may land as one board commit.
- Tracking-ref methods (`ListTrackingRefs`, `ResolveTrackingRef`, `RemoveTrackingRef`) read
  the tree of `refs/remotes/<remote>/<branch>`. `RemoveTrackingRef` is a no-op apart from
  the in-memory view: tasker never rewrites the tracking ref except by fetching.

**`RepoRemote`**

- `FetchRefs(remote, ns...)`: `git fetch <remote>
  +refs/heads/<branch>:refs/remotes/<remote>/<branch>` — an explicit refspec, so it works
  whatever the remote's configured fetch refspecs are. One ref carries every namespace. A
  remote without the branch is an empty board, not an error.
- `PushRefs(remote, ns...)`: `git push <remote> refs/tasker/board:refs/heads/<branch>`,
  never forced. A non-fast-forward rejection is reported as a distinct error. On success
  the tracking ref is set to what was pushed.
- Transport is the `git` binary, so SSH keys, credential helpers and Windows behave as they
  do for the user's own `git push`. git-bug's own git-binary wrapper cannot be reused (its
  runner is unexported and its refspecs are per-namespace globs), so tasker carries the
  same hardening: only configured remotes, `--end-of-options`, hooks off, no prompts
  (`GIT_TERMINAL_PROMPT=0`, ssh `BatchMode=yes`), `git-*` environment cleared, the right
  working directory for worktrees, cancellation through the context.

**Fresh clones**: when `refs/tasker/board` is absent and the sync remote's tracking ref
exists (a fresh clone after a plain fetch), opening the repository seeds the local board
from it — no network, and the first local write then extends the shared chain instead of
starting an unrelated one.

**Entities this build cannot read** (a newer git-bug format, a node marker version it does
not know): they stay on the board untouched; tasker's read path skips any entity git-bug
fails to load and warns once — "N tasks need a newer tasker" — instead of failing the whole
command (today `Snapshots` fails outright). The adapter does not judge git-bug's format; it
only passes through what git-bug rejects.

**Blobless and partial clones are not supported**: go-git has no lazy fetching, and a plain
`git fetch` of the board branch in such a clone leaves blobs missing that a later fetch will
not bring. tasker detects a partial clone (`extensions.partialClone`, `remote.*.promisor`)
and refuses with a clear message.

**Change watching** (the TUI's live refresh): tasker supplies its own
`repository.ChangeSource` that watches `refs/tasker/board` and
`refs/remotes/*/<branch>` — loose ref files and `packed-refs` in the common git directory,
fsnotify with git-bug's `Periodic` source as the backstop — and names the changed entities
by diffing the old and new board trees (compare `head` blob hashes).

## Sync

`tasker sync [--remote <name>]`:

1. **Fetch** (`FetchRefs`).
2. **Relate the tips.** Remote tip absent, or an ancestor of the local tip: go to 5.
   Local tip an ancestor of the remote tip: fast-forward `refs/tasker/board` to it (with
   the compare-and-swap; a local write in between sends us to 3 instead), done.
   Otherwise the boards diverged (including two unrelated chains, e.g. two machines that
   migrated separately): go on.
3. **Merge entities**: git-bug's `RepoCache.MergeAll(remote)`, unchanged. It reads local
   heads from the board and remote heads from the tracking ref, fast-forwards or writes
   merge nodes, and updates local heads with `UpdateRef` (each a board commit). git-bug has
   no public per-entity merge, so a result of `ErrRefChanged` (a local write landed
   meanwhile — routine with an agent running) reruns the whole `MergeAll`, bounded; it is
   cheap, since entities already in step return early.

   Before merging, sync makes sure the user's identity exists (a diverged task cannot be
   merged without one), so that failure does not happen in practice.
4. **Check the merge.** Every entity must now be in step: its local head contains the remote
   head, or the remote does not have it. git-bug reports failures two ways — as an error
   result (e.g. no identity) and as an Invalid status (an entity this version cannot read,
   a diverged identity) — and sync classifies both. **If any entity failed, sync stops
   here and pushes nothing**: the board branch cannot be pushed in part, and pushing a tree
   that keeps either side's head for that entity would lose the other side's edits from the
   live board. The entities that did merge stay merged locally. Sync lists the failures with
   git-bug's reason and what to do (upgrade tasker, set an identity) and exits non-zero.
   Nothing is lost on either side; the next sync retries.
5. **Merge commit**: write a board commit with two parents, the local tip and the remote
   tip. Its tree is the local board, plus every top-level entry from the remote this build
   does not know (a later namespace). Every remote entity is already in the local board
   after step 3 or step 4 would have stopped. Then self-heal, as after any read (parent
   spec §Self-healing).
6. **Push** (`PushRefs`). Rejected as non-fast-forward (someone pushed meanwhile): back to
   1. Give up after 3 rounds with an error saying someone else keeps pushing.

It prints a summary: tasks received, tasks sent, merges, tasks not synced and why.

**Remote choice**: `--remote`, else `tasker.sync.remote`, else `origin` if it exists, else
the only remote, else an error naming the remotes.

**Unsynced count**: entities whose `head` on the local board differs from (or is missing
on) the tracking ref's board. Local only; kept current by sync and by any plain `git fetch`.
(Superseded: only sync updates the tracking ref; see the note in §Intent.)

**TUI**: unsynced count in the status bar; F5 runs a sync in the background;
`tasker.sync.interval` (git duration string, unset = off) syncs on a timer (superseded: the
timer and this setting are dropped, see `2026-12-25-sync-completion-design.md`). Sync never
blocks the UI and failures show in the status bar, never a modal (as the parent spec).

**u1/b215855 answered**: a task counts as pushed if its entity exists on the tracking ref's board
for any remote. Tasks reach a remote only through `tasker sync`, which updates that ref, so
the gap u1/b215855 describes no longer exists. `move --delete` refuses such tasks, as today.

**Settings** in git config under `tasker.*`: `tasker.sync.remote`, `tasker.sync.branch`,
`tasker.sync.interval`. `tasker init` configures no refspec.

## Migration

`tasker upgrade` (r7/e6f8123) gains a storage step and runs it first; the `.tasker/` import then
writes into the new storage. A repository with legacy refs and no `refs/tasker/board` makes
every other command fail with "run `tasker upgrade`" — never a silent auto-migration, since
it rewrites all task data.

The storage step:

1. Back up: `git bundle create <gitdir>/tasker/legacy-refs.bundle` with every
   `refs/bugs/*`, `refs/identities/*` and `refs/remotes/*/bugs|identities/*`.
2. Merge legacy remote-tracking refs first: for each remote that has
   `refs/remotes/<remote>/bugs|identities/*`, run git-bug's `MergeAll` on the legacy storage,
   so tasks others pushed but this clone never merged are not lost. A failed merge stops the
   upgrade, nothing changed.
3. For every legacy entity, walk its commits oldest first and write one node per commit:
   `data` = the commit's tree, `parents` = the already-converted parent nodes. Signed
   commits are not expected; if one is met, stop and report it.
4. Verify: open the new board through git-bug and compare, per entity, the id, the number of
   operations and the derived task (title, status, labels) with the legacy storage. Any
   difference aborts with nothing deleted.
5. Write the board as one commit (no parent) on `refs/tasker/board`, then delete the legacy
   local refs, the legacy remote-tracking refs (`refs/remotes/*/bugs/*`,
   `refs/remotes/*/identities/*`) and the git-bug index directory.
6. Print a summary and the backup path, and say how to delete `refs/bugs/*` already on the
   remote.

Legacy remote-tracking refs are merged (step 2), not converted: the remote has no board
branch yet, and the first `tasker sync` creates it. Re-running reports there is nothing to migrate.

**Two machines** migrating separately produce two unrelated board chains with identical
nodes for shared history. The first machine's sync creates the remote branch; the second
machine's sync finds the chains diverged and merges them (§Sync steps 2–5).

**Legacy refs appearing after migration** (an old tasker binary or `git bug` still writing
`refs/bugs/*`): commands keep working on the board and print a one-line warning that legacy
refs exist and `tasker upgrade` will fold them in. `upgrade` converts them, merges them into
the board with git-bug's merge, and deletes them.

## Known limits

- **Write contention**: every write moves one ref, so concurrent writers to different tasks
  now retry where per-entity refs never collided. Bounded retry covers it.
- **Board growth**: every write adds a commit plus new root and namespace trees (the
  `bugs/` tree is ~10 KB at 133 tasks; packs delta-compress them). The builder may shard
  entity folders (`bugs/ab/<id>`) if a namespace tree grows large.
- **reftable**: go-git cannot read git's reftable ref format (expected to become the
  default in git 3.0). This already holds for git-bug today; the adapter should detect a
  reftable repository and either move the board ref with `git update-ref` or fail clearly.
- **Partial clones** are refused (see the adapter).
- **One stuck entity blocks pushing** the whole board until it is resolved (sync step 4).
  The common cause, a missing identity, is prevented up front; the others (a teammate on a
  newer tasker, a diverged identity) are rare and come with a clear instruction.

## Testing

- The `RepoData` adapter passes git-bug's conformance suites from `repository/repotest`
  (`RepoDataTest`, `RepoDataUpdateRefTest`, `RepoDataSignatureTest`) — also the upgrade
  check for storage: a newer git-bug brings newer suites.
- `RepoRemoteTest` cannot run against tasker's transport (it checks results through
  one-ref-per-entity storage), so the transport has its own tests, porting the cases that
  apply: `insteadOf`, `pushurl`, several remote URLs, unknown remote, option injection
  through a remote name, cancellation.
- Two-process tests: concurrent writes to different entities both land; to the same entity,
  one gets `ErrRefChanged`.
- Sync between two clones and a bare remote: fast-forward both ways, diverged boards,
  unrelated chains, a push race (rejected → refetch → merge → push).
- Sync never drops data: a remote entity that fails to merge stops the push with both
  sides intact; a local write during the merge is kept; an unknown top-level entry survives
  the merge commit.
- An unreadable entity on the board is skipped with a warning by reads, not fatal.
- A fresh clone after `git fetch` seeds the local board and extends the shared chain.
- A partial clone is refused with a clear message.
- Incremental transfer: after one task changes, fetch and push move a handful of objects,
  not the board.
- Migration of a fixture board: ids, aliases, parents, order, statuses identical; backup
  bundle restorable.
- In a migrated repository: `git log --all` shows the board as one chain and no per-task
  commits; `git for-each-ref refs/remotes` shows only the board branch.

## Suggested slicing

1. **Storage adapter** — `RepoData` over `refs/tasker/board`, conformance suites,
   concurrency, change source; tasker opens through it.
2. **Migration** — the storage step of `tasker upgrade`; legacy detection on open.
3. **Sync** — `RepoRemote`, `tasker sync` with the merge commit, remote and branch choice,
   u1/b215855's pushed check.
4. **TUI sync** — unsynced count, F5, timer (superseded: no timer).
5. **Journal** — as in the parent spec.

## Left to the builder

- Retry bounds and back-off for the board ref compare-and-swap and for entity re-merges.
- Whether to cache the board tree between calls within one process, and how to invalidate
  it.
- The canonical node bytes for `SignedData`.
- How the app layer passes a commit message line through, and whether a multi-task command
  lands as one board commit or several.
- Whether `tasker init` still has anything to do.
- Output format of `tasker sync`'s summary.
- The README text in the board tree.
