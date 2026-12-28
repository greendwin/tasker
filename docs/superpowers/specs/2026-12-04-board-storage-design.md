# Board storage on one ref — design

Date: 2026-12-04. Status: approved. Size: project. Story: storage, the first story split out
of f3/7a6f984.

This spec replaces the storage half of `2026-12-04-task-storage-and-sync-design.md` and the
plan `2026-12-04-board-storage-adapter.md` (p3/315e551). Sync, TUI sync and the journal are
not part of it: each becomes its own story with its own spec, after this one is finished.

## Intent

Tasks are git-bug entities, and git-bug keeps one ref per entity: `refs/bugs/<id>`,
`refs/identities/<id>`, and `refs/remotes/<remote>/bugs/<id>` for what a remote holds. In
this repository that is 134 refs. `git log --graph --all` shows each task as its own
disconnected little history, and Git Graph and `git branch -r` show hundreds of
`origin/bugs/<hash>` branches.

The fix is to keep the whole board in **one commit chain under one ref**. Every write is one
commit whose tree holds every entity. `git log --all` then shows one line of readable board
commits and nothing else.

### Why storage comes first, on its own

f3/7a6f984 bundled storage, migration, sync, TUI sync and the journal. Two independent
designs of it, and four reviews of those designs, found more than forty defects and gaps
between them. Almost all of them came from the storage rewrite and the migration, not from
sync. The user's direction: quality over speed, one thing at a time, so storage is designed,
built and polished first, and every later story builds on a storage layer that is already
proven.

### Facts this design rests on

Verified for the earlier specs, and still true for git-bug v0.12.0 as pinned in `go.mod`:

- **Fetch is incremental only over a commit chain.** With a 200-task board and one task
  changed, a ref pointing at a bare tree fetched the whole board (~2,200 objects), while a
  chain of commits with parents fetched 3 objects. This is why the board is a chain of
  commits and not a tree ref, even though sync is a later story.
- **git refuses trees deeper than `core.maxTreeDepth`** (default 4096). Entity histories must
  never be stored as nested parent subtrees; the layout below has constant depth.
- **Entity ids do not depend on storage.** git-bug derives an entity's id from its first
  operation, not from a git commit, so moving the data keeps every task id.
- **git-bug's commit hash is opaque to it.** It reads a commit only for its `TreeHash`,
  `Parents`, `SignedData` and `Signature`; only `entities/identity/identity.go` calls
  `ReadTree` with a commit hash. So a "commit" can be any object the adapter can map back to
  those.
- **git-bug's `GoGitRepo.UpdateRef(ctx, ns, key, old, new)`** already moves `refs/<ns>/<key>`
  with git's lock-file protocol and a compare-and-swap (`repository/gogit_refs.go`).
- **git-bug's `GoGitRepo.StoreCommit` writes commits with an empty author, committer and
  message** (`repository/gogit.go`), so it cannot write readable board commits.
- **git-bug ships conformance suites** for a storage layer: `repotest.RepoDataTest`,
  `RepoDataUpdateRefTest`, `RepoDataSignatureTest`.
- **git-bug's cache does not reliably reveal entities it cannot read.** A failed load leaves
  the entity as it was and only emits a warning event, which `NewRepoCacheNoEvents` discards;
  an entity already in the shared index appears in `AllIds` and fails only at `Resolve`. And
  on a fresh local storage, the clock rebuild (`EnsureClocks`) fails the whole open on the
  first entity it cannot read.
- **Reftable and SHA-256 repositories already fail to open today**: git-bug's go-git storage
  only accepts `refStorage=files` and `objectFormat=sha1`.

## Goals

- The whole board — tasks, categories, identities and their full operation history — lives
  in one commit chain at `refs/tasker/data`. No per-entity ref anywhere.
- git-bug stays the engine, un-forked and upgradeable. Its DAG, operations, merge, cache and
  index run unchanged; tasker replaces only the storage layer (`repository.RepoData`) through
  git-bug's public interfaces.
- Every write is safe against other processes writing at the same time (an agent and the TUI
  together is routine), with git-bug's own conflict handling still working.
- One board commit per user command, with a message a person can read.
- A task this build cannot read never breaks other commands and is never damaged.
- Existing boards move to the new storage with nothing lost, and with a backup (S4).

## Non-goals

- Sync, remote refs, TUI sync status, the journal — later stories.
- Compatibility with the `git bug` CLI: it will no longer see tasker's data. Decided earlier
  by the user and still holds.
- Changing git-bug's operation format, entity model or merge.

## Anti-goals

- Reimplementing git-bug's merge, operations or entity model. If the storage layer needs to
  understand operations, the approach has failed.
- A write that can be lost silently — from another local process, a crash, or a conflict.
- Touching an existing user's data before migration (S4) exists and has been proven.
- Reimplementing git's ref locking when git-bug already does it.
- A second go-git repository handle opened beside git-bug's: git-bug wraps go-git to work
  around worktree configs, some refspecs and packs added by other processes, and a raw
  handle loses those workarounds.

## Constraints

- Windows, Linux and macOS. Paths through `path/filepath`, no shell.
- Only `internal/gitbug` imports git-bug (`isolation_test.go` guards it). go-git, if imported
  directly, is held to the same package.
- Task state is global to the repository and shared by all worktrees: the board ref and the
  local storage live in the common git directory.
- This repository tracks its own work on the old storage and keeps working through S1–S3.

## Approaches

### Storage shape

Both earlier designs reached the same shape independently, and all four reviews accepted it:
the board as one commit chain, git-bug's commits stored as timestamp-free node trees, and
nodes kept flat per entity. Rejected alternatives, from those specs:

- **Keep per-entity refs, hide only the remote-tracking ones.** Half a fix: `git log --all`
  stays flooded.
- **One ref pointing at a bare tree.** Invisible to `git log --all`, but every future fetch
  downloads the whole board and every push must be forced. Rejected after measuring.

### Slicing (chosen by the user)

1. **New boards first, migration last (chosen).** S1 builds the storage for repositories with
   no old refs; existing boards keep the old storage untouched until S4. No existing data is
   at risk until the storage has been proven on scratch repositories. Cost: this repository
   keeps using the old storage until S4.
2. **Storage and migration together.** Dogfooding starts at once, but the first slice is
   twice as large and must get the riskiest code — the conversion that deletes old refs —
   right before anything else is proven.
3. **A no-change refactor first** (route today's storage through tasker's own layer). Very
   safe, but ships nothing visible and delays learning about the real layout.

## Design

### Which storage a repository uses

> Superseded by `2026-12-15-board-only-design.md`: the board is the only storage, `tasker.storage` is ignored, and `tasker upgrade` imports git-bug tickets instead.

**Opt-in until sync ships** (decided by the user). Git config `tasker.storage`, read with
git's normal precedence (so it can be set per repository or globally), picks the storage:

- **unset**: the **old storage**, exactly as today: same code path, same `<gitdir>/git-bug`
  index. A new board that cannot yet be shared is never created by default, and the README
  stays true.
- **`board`**: the **new storage**, refused while any old ref exists (under `refs/bugs/`,
  `refs/identities/`, `refs/remotes/*/bugs/` or `refs/remotes/*/identities/`, configured
  remote or not). The message lists the refs it found and both ways out: delete them if they
  are leftovers beside a real board, or unset the setting if they hold the repository's
  tasks (e7/ad406a3).
- **any other value**, an empty one, a bare key or a different case such as `Board`
  included: refused, naming the value and the config file that set it (x1/49aada6).

This rule holds until the sync story's Y5 (v1/0581be4). When it ships, the rule is
replaced: the new storage becomes the default for repositories without old refs, old
remote-tracking refs still count (so a clone that holds the team's old board only as tracking
refs never starts an empty new board beside it), and Y5 retires `tasker.storage` altogether.
No per-repository override is needed (d5/ddc335c): migration is explicit (§S4), so a
repository with old refs stays on them until `tasker upgrade` runs.

The decision is made once per `Open` and is invisible above `internal/gitbug`.

### The board ref

- `refs/tasker/data`, in the common git directory, pointing at a commit.
- Each board commit has the previous tip as its only parent; the first has none. (Merge
  commits with two parents arrive with sync, not here.)
- The ref is outside `refs/heads/`, `refs/remotes/` and `refs/tags/`, so it never shows as a
  branch, is never pushed by `git push --all`, and is never pruned.
- What the ref is called on remotes is decided in the sync story.

### Tree layout of a board commit

```text
<board commit tree>
├── bugs/
│   └── <id[0:2]>/
│       └── <64-hex entity id>/
│           ├── head                   blob: "<node hash>\n"
│           └── nodes/
│               └── <node hash>/       tree: one node, standing in for one git-bug commit
│                   ├── tasker-node    blob: "1\n" — format marker and version
│                   ├── data           tree: git-bug's own tree for that commit, unchanged
│                   ├── parents        blob: parent node hashes, one per line; absent on a root
│                   └── signature      blob: only when git-bug asked for a signed commit
└── identities/
    └── <id[0:2]>/<64-hex entity id>/  same shape
```

- **Board commits and nodes are different things.** Board commits are the ref's history;
  git-bug never sees them. Nodes form each entity's own DAG; they are trees, so they never
  appear in `git log`.
- **Nodes are flat** under `nodes/`, so tree depth is constant however long a task's
  history grows.
- **A node's hash is the hash of its node tree**, and it is the "commit hash" git-bug sees.
  Nodes hold no timestamp or author (git-bug keeps those inside its operations), so the same
  git-bug commit always yields the same node hash — on any machine. Migration (S4) and sync
  rely on that.
- **Sharding** by the first two hex characters of the id keeps each write's rewritten trees
  small with thousands of entities, so the layout never needs to change for scale.
- **The `tasker-node` marker** is how a tree is recognised as a node, and its version lets a
  later tasker change the node format: a node with an unknown version is never read as valid
  (see S3). **Rule:** the version is raised not only when tasker's node envelope changes but
  also whenever a git-bug upgrade changes the format of what git-bug stores in `data`. So
  "written by a newer tasker" is always visible from the marker alone, without asking
  git-bug to read the entity.
- **Namespaces are open**: any namespace git-bug passes becomes a top-level folder (its
  conformance suites use others). Sharding applies to every namespace.
- **No other files** ever appear in the board tree.

### The storage layer (`internal/gitbug`)

tasker opens git-bug with `repository.OpenDefault(gitDir, "tasker")` and replaces the
`RepoData` part of the returned `ComposedRepo` with its own. Taking everything else from
`OpenDefault` (config, keyring, local storage, index, clocks) keeps details like the index
file name in step with git-bug upgrades. Local storage moves from `<gitdir>/git-bug` to
`<gitdir>/tasker`, so the old index is never mistaken for the new board; the index rebuilds
on first open.

How tasker's `RepoData` maps git-bug's calls:

| git-bug call | new storage |
|---|---|
| `StoreData`, `ReadData`, `StoreTree` | delegate to git-bug's `GoGitRepo` |
| `ReadTree(h)` | if `h` is a node, the entries of its `data` tree; otherwise the tree's entries |
| `StoreCommit`, `StoreSignedCommit` | write the node tree, return its hash; unreachable until `UpdateRef`, like a loose commit |
| `ReadCommit(h)` | read the node: `TreeHash` = its `data` tree, parents, signature |
| `ListCommits(h)` | walk `parents`, in the order git-bug's `GoGitRepo` returns |
| `ListRefs`, `ResolveRef` | read `head` blobs from the board tree at `refs/tasker/data` |
| `UpdateRef(ns, key, old, new)` | see below |
| `RemoveRef(ns, key)` | drop the entity's folder, as one board write |
| tracking-ref calls | no tracking data yet: list returns empty, resolve returns not-found, remove is a no-op |

**`UpdateRef` keeps git-bug's compare-and-swap contract.** If the entity's `head` in the
current board is not `old`, return `ErrRefChanged` — git-bug's cache then repairs and
retries the write itself. Otherwise copy `new` and every ancestor of `new` not yet in the
entity's `nodes/` (walk `parents` until meeting known nodes), set `head`, write the new
board tree and a board commit on the current tip, and move `refs/tasker/data` from that tip
with `GoGitRepo.UpdateRef(ctx, "tasker", "data", tip, commit)`.

**Concurrent writers.** If the board ref moved underneath (another process wrote), re-read
the new tip: if this entity's `head` there is still `old`, rebuild on the new tip and try
again; if it changed, return `ErrRefChanged`. Retries are bounded and end with a clear error.
The conflict is detected inside the `UpdateRef` call, never later, so git-bug never believes
a write landed that did not.

**Writing board commits.** git-bug's `StoreCommit` leaves author, committer and message
empty, and the board's history is meant to be read. tasker encodes each board commit with
go-git's object encoder and writes only that object into the repository's object store
(as a loose object). Everything else — blobs, trees, nodes, refs — goes through git-bug.
This replaces both earlier plans' second go-git repository handle. A `git commit-tree`
process per write was rejected earlier for its cost on Windows.

Board commit metadata: author and committer from git's `user.name` / `user.email`, trimmed
and stripped of `<`, `>` and line breaks so `git fsck` accepts the commit, falling back to
`tasker` / `tasker@localhost` when empty. The message ends in a newline. In S1 the message
names the namespace and short entity id (`tasker: bugs 1a2b3c4`); S2 replaces it with the
command's own line. S2 reads the author once per command, at the start of its scope, so every
commit of a command has the same author and a `git config` change takes effect on the next
command (z1/8713cee).

**Loose objects (c5/3ff66d7).** Every board commit leaves loose objects, and a squash leaves
dangling ones. After a command that wrote, the board storage reads `gc.auto` (default 6700;
`0` disables), counts the entries of `objects/17` and, past `ceil(gc.auto / 256)` (git's own
estimate), runs `git gc --auto` and waits for it. Git for Windows cannot detach gc
(`gc.autoDetach`), so there `git gc --auto` runs in the foreground and the command waits for
it, as `git commit` does. A gc failure never fails the command: it is a warning, one stderr
line in the CLI and the status bar in the TUI. The old storage is untouched.

**Change watching** for the TUI's live refresh: a `repository.ChangeSource` that watches
`refs/tasker/data` (loose ref file and `packed-refs` in the common git directory) with
fsnotify, git-bug's periodic source as backstop, and names the changed entities by comparing
`head` blob hashes between the old and new board trees. S1 ships fsnotify (with polling only
where fsnotify is unavailable); the periodic backstop shipped in S2 (h4/96a20e8): a 30-second
periodic source merged into the watcher, so a missed fsnotify event is caught within 30
seconds. It applies to the board storage only.

**Repositories refused up front**, with a clear message. The check reads git config only and
runs before anything else on open — before listing refs and before `OpenDefault`, which
already fails on two of these with an opaque error:

- partial or blobless clones (`extensions.partialClone`, `remote.*.promisor`): go-git has no
  lazy fetching;
- reftable ref storage (`extensions.refStorage`): go-git cannot read it;
- SHA-256 repositories (`extensions.objectFormat`): go-git v5 does not support them.

This applies to both storages: today reftable and SHA-256 fail opaquely, and partial clones
are not supported by go-git either.

Shallow clones are not refused: `refs/tasker/data` is its own commit chain, so S1–S3 work in
them; sync must fetch `refs/tasker/data` unshallowed.

**`move --delete` and "pushed".** With no tracking data, `Repo.Pushed` reports false for
every task on the new storage. That is true while there is no sync: nothing can be pushed
yet. The sync story restores the check.

### S2: one board commit per command

A command such as `done o2` with a cascade, or a marked TUI batch, makes several git-bug
writes and so several board commits under S1. S2 folds them into one (z1/8713cee):

- **`App.Command`** wraps every user command, in the CLI and the TUI, and `cat rm` is one
  too. It first heals the board in its own scope, committed as `tasker: heal` with a body
  listing the repaired tasks as `alias/id title`, so repairs never hide inside a user's
  command. A heal error returns before the command runs. It then opens one command scope
  around the whole command (`done a b c`, `move`, a TUI batch): `Repo.Begin` /
  `Repo.End(message, ok)`, with `Repo.Unsquashable` to keep a command's commits apart.
- Each write inside a scope still commits and moves the ref at once, exactly as in S1, so the
  conflict contract above is untouched.
- **When to squash (g8/8797cc3, n9/a5c367b).** Every write records its parent commit. At
  `End`, the command's commits are replaced by **one** commit with the same final tree, the
  parent of the command's *first write* as its parent and the summary as its message, moved
  in with a compare-and-swap from the last write. This happens only when the command
  succeeded, each write sits directly on the previous one, and the tip is still the last
  write. Anything else (a failure, an interleaved write from another process, a lost swap)
  keeps the separate commits: correct, just less tidy. Squashing on the first write's parent
  rather than the tip at `Begin` lets a command that waits in `$EDITOR` still squash.
- The subject is `tasker: <verb> <tasks> <words> <target>` and names only the tasks the
  user named (up to three, then `(+N more)` with the full list in the body); tasks changed on
  the side (cascade, pulled-back ancestors, removed subtasks) are listed in the body under a
  label (`render.Summary`; z1/8713cee, q0/34e920b, r3/a0accc9).
- A fresh repository's identity commit is a write like any other and folds into the
  command's commit; a single-write command's one commit is rewritten to carry the summary.

### S3: tasks this build cannot read

A board may hold an entity this build cannot load: a newer node version, a newer git-bug
format, damaged data. Today one such entity fails every command.

- **Finding them** (two sources, both owned by tasker, not inferred from git-bug's cache):
  - *Newer format*: an entity whose head node has a marker version this build does not know.
    The storage layer sees this itself while reading the board, records the id, and **leaves
    the entity out of what it lists to git-bug** (`ListRefs`, `ResolveRef` report it as
    absent). git-bug therefore never tries to load it, index it, or rebuild clocks from it,
    so a fresh clone opens fine. The entity's folder stays in the board tree, and since every
    write copies the tree and changes only one entity's folder, it is carried forward
    untouched.
  - *Damaged data* (a current-version node git-bug still fails to load): `Snapshots` catches
    the failure per id instead of failing the whole command. This is rare and best-effort:
    on a fresh clone the clock rebuild may still fail on such an entity, with a message
    naming it.
  - The storage layer exposes the combined set of unreadable ids to the rest of tasker.
- **Reads** skip them and warn once per command: `N tasks need a newer tasker`.
- **They stay on the board untouched**; nothing rewrites or removes them.
- **Self-heal must not damage them or their neighbours.** Today `dropUnknownParents` would
  strip `t:parent:<id>` from the subtasks of an unreadable parent on the next write. The
  board learns the set of unreadable ids:
  parent links pointing at them are kept, and those subtasks show under a placeholder
  unreadable task that `task.Board` provides, so no subtask is left with a nil parent.
  Category links get the same protection.
- **Aliases may be reused (h0/82c91d3).** The alias of a newer-format entity is not
  reserved: it is hidden, so this build may hand it out again. A newer build that later sees
  two tasks with one alias has the higher-id claimant's alias cleared (the task is then
  addressed by its id), through the existing duplicate repair. Lasting text names tasks by
  `alias/id`, so a reused alias misleads no one.
- **Unreadable identities** are not skipped: a board with an identity this build cannot read
  refuses to open, with the same "needs a newer tasker" message. The board layout does not
  change for any of this.
- A clone with no `<gitdir>/tasker/` yet opens with newer-format entities on the board,
  because git-bug never sees them (above).
- Writing to an unreadable task (by id) is refused with the same "needs a newer
  tasker" message. Hiding the entity from git-bug must never let git-bug create a second
  entity in its place, which it cannot since ids come from the first operation.

**How S3 was built** (details: `2026-12-07-board-storage-s3-design.md`; k7/0c85d8f):

- Unreadable entities are stubs in `task.Board` (`Task.Unreadable`, holding no alias). They
  render in a virtual `needs a newer tasker` group after `(uncategorized)`; stories filed
  under a stub are drawn beneath it.
- The board storage hides newer-format entities from git-bug (marker check cached per head
  hash); a newer identity refuses to open (`ErrNeedsNewer`).
- Damaged entities are found by comparing refs with the ids git-bug loaded (never loaded: no
  reason) plus per-id load failures (with a reason).
- Warnings count newer entities only; damaged ones are named, one per line.
- Commands refuse stubs and never write to them; `order` refuses to reparent under a stub and
  the pull-back walk stops before one. The duplicate-alias repair keeps the alias on the
  lowest id and clears the higher-id claimant's (no fresh alias is given), and never names a
  stub.
- When a clock file is missing or corrupt, tasker rebuilds the clocks before git-bug opens,
  skipping entities it cannot read, so a damaged entity is a stub on a fresh cache too
  (f2/80d82cf).
- Known limit: tasks are kept in `<gitdir>/tasker/snapshots-v1` by head hash, so a command
  replays only the tasks that changed (x1). A task whose stored objects are lost after that
  still shows its last good state; a head that git-bug cannot read is still a stub, and
  writes read the task from git and fail.
- Known limit: in a watching TUI, an entity damaged after the board was loaded keeps its
  stale snapshot until the TUI restarts; writes stay safe.

### S4: migrating an existing board (outline)

> Superseded by `2026-12-15-board-only-design.md`: the board is the only storage, `tasker.storage` is ignored, and `tasker upgrade` imports git-bug tickets instead.

Designed in detail when S1–S3 are done; this spec fixes only what it must keep:

- **Explicit (decided).** Migration runs only through `tasker upgrade`, which brings any old
  format onto the board: git-bug refs (this slice) and the Python `.tasker/` tree
  (r7/e6f8123). Until it runs, every command, reads and writes, keeps working on the old
  storage. After Y5, commands print a one-line hint to run `tasker upgrade`.
- **Order (z9/c5e15ca):**
  1. A **backup** of every old ref before anything changes (a git bundle in
     `<gitdir>/tasker/`).
  2. **Merge**: each remote's old tracking refs (`refs/remotes/<r>/{bugs,identities}/*`) are
     merged into the local old refs with git-bug's merge. Any failure aborts before anything
     is deleted.
  3. **Convert**: each entity's commits are walked parents first (a post-order walk of the
     commit DAG, not git-bug's `ListCommits` order), writing one node per commit, so two
     machines converting the same history produce identical nodes.
  4. A **check** before deleting anything: open the converted board through git-bug and
     compare everything a task shows (id, title, description, status, labels, parent,
     category, comments, timestamps, authors and operation count) with the old storage. Any
     difference aborts with nothing deleted.
- **Where a remote's board lives (z9/c5e15ca).** On a remote the board is the same hidden
  ref, `refs/tasker/data`, not a branch. tasker keeps each remote's board at
  `refs/tasker/remotes/<remote>/data`, updated only by `tasker sync`.
- **"Already pushed" state** survives: the old remote-tracking refs are converted into
  `refs/tasker/remotes/<remote>/data`, not dropped, so `move --delete` keeps refusing tasks
  others already have (u1/b215855).
- **Old refs appearing later** (an old binary, a teammate on 0.4) are refused with the
  way out, never ignored silently (see 2026-12-09-board-storage-s4-design.md).
- Before S4 lands on this repository, back up its board by hand
  (`git bundle create … --glob=refs/bugs --glob=refs/identities`).

## Testing

- The new `RepoData` passes git-bug's `repotest.RepoDataTest`, `RepoDataUpdateRefTest` and
  `RepoDataSignatureTest`. This is also how a git-bug upgrade is checked.
- The whole existing test suite runs against both storages where it opens a repository.
- Without `tasker.storage=board`, a fresh repository still gets today's storage; with it, the
  new one; with it and old refs present, the refusal.
- Layout: tree depth stays constant after hundreds of writes to one task; the same git-bug
  history gives the same node hashes in two repositories; a node with an unknown marker
  version is not read as valid.
- Concurrency (goroutines in S1; two processes in S2, u5/a225176): writes to different
  entities both land, as a linear chain; writes to the same entity end with git-bug's retry,
  nothing lost; the cache never holds a write that did not reach the ref.
- The first board commit has no parent; every later one has exactly the previous tip.
- `git log --all` in a new-storage repository shows one chain of board commits with real
  authors and messages, and `git for-each-ref` shows only `refs/tasker/data` for tasks.
- Partial-clone, reftable and SHA-256 repositories are refused with the clear message.
- Linked worktrees share one board.
- S2: a cascading command writes one board commit with the summary; a concurrent write
  during a command leaves the separate commits and loses nothing; heal gets its own commit.
- S3: a newer-version entity is skipped with one warning and survives later writes byte
  for byte; its subtasks keep their parent link through a write and self-heal, and show under
  the placeholder unreadable task; its alias may be reused, and a newer build that reads it
  repairs the duplicate; first open of a fresh clone with such an entity succeeds; a damaged
  current-version entity fails only itself in `Snapshots`.
- The old storage still behaves exactly as today in a repository with `refs/bugs/*`.
- Cross-OS builds (`GOOS=windows`, `GOOS=darwin`).

## Slices

| Slice | Delivers | Ships when |
|---|---|---|
| S1 | New storage behind `tasker.storage=board`; conformance; concurrency; watching; refused repo types | a fresh repository with the setting uses `refs/tasker/data` end to end |
| S2 | One commit per command; heal separate | `git log` reads as a list of commands |
| S3 | Unreadable entities skipped and protected | one bad entity never breaks or damages the board |
| S4 | Migration (own design round first) | this repository runs on the new storage |

Each slice gets its own plan, executed and reviewed before the next is planned.

## Left to the builder

- Retry bounds and back-off for the board compare-and-swap.
- Whether to cache the current board tree within one process, and how to invalidate it.
- The canonical bytes returned as `SignedData` for signed nodes.
- How git-bug's `ComposedRepo` is reached from `OpenDefault` (it returns the `Repo`
  interface).
- The exact text of refusal and warning messages.
