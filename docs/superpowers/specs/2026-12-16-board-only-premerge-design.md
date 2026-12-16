# Board-only: fixes before merge — design

Story: under y2/d1552a7, on branch `board-only` before it merges. Follows
`2026-12-15-board-only-design.md` (done). Tickets: k0/9b226b2, c1/6fc08fc, p1/c4e0622,
a6/4b0bc66, q0/486739a, s7/61c53b0, q8/421a09c, z5/2f91f24, c6/ff7fd1d, l4/9e693be.

## Intent

The git-bug import works, but what it leaves behind is not yet what a user expects:
imported tickets have no alias, tasker's identity setting breaks git-bug in the same
repository, and a handful of messages, tests and edge cases are loose. Fix them on the
branch so the import ships whole.

## Goals

- **Every open task has an alias (k0, user).** A task that is not closed and is not a
  category and has no `t:alias:` gets one; a closed task gets one when it is reopened.
- **tasker has its own identity setting (c1, user: option 1).** `tasker.identity`, not
  `git-bug.identity`; git-bug's commands keep working in a repository tasker uses.
- **Copy brings the authors along (p1).** No imported ticket names an author the board
  lacks.
- The hint, the move's merge, backup temporaries, messages and tests settled as below.

## Non-goals

- Changing how `create` allocates (random, reclaiming the oldest closed alias).
- Sync (Y1), and any shared/remote identity setting: git config stays local.

## Anti-goals

- Two clones showing different aliases for the same board, or `list` showing an alias
  that a later command then gives to another task.
- tasker writing git-bug's data (`refs/bugs`, `refs/identities`) or a `git-bug.identity`
  git-bug set, except after a move, which takes git-bug's data away (path 3 below).

## Design

### Aliases for open tasks (k0) — my call

A new repair in `task.NewBoard`, after `resolveAliasDuplicates`: each open task with no
alias (categories excluded, as `create` gives them none) gets the first free alias in
`AliasSeq` order, tasks taken oldest first (`CreatedAt`, then id). Deterministic, so a
read-only `list` shows the alias the next write will save, and two clones healing the same
board agree. It does not reclaim aliases from closed tasks (a repair never changes another
task); with the 2-character space full it moves into 3 characters; with all 7020 taken the
task stays without one, as `create` allows. Saved by `Heal` like every repair, so by the
next writing command; `tasker upgrade` heals right after the import so the tickets have
their aliases on the board at once. A reopened task (`reset`/`start` of a closed task)
whose alias was reclaimed gets one by the same repair.

### `tasker.identity` (c1) — user's choice, details my call

git-bug's cache reads and writes its user identity only under `git-bug.identity`
(`identityConfigKey` in git-bug's `entities/identity`). So tasker stops using the cache's
user identity: `Repo.Identity` resolves the identity itself and every write passes it as
the author through git-bug's `*Raw` operations (`Bugs().NewRaw`, `ForceChangeLabelsRaw`,
`OpenRaw`, `CloseRaw`, `SetTitleRaw`, `EditCreateCommentRaw`, with `time.Now().Unix()`);
identities are created with `Identities().NewFromGitUser` and never adopted through
`SetUserIdentity`, so tasker never writes `git-bug.identity` (my call, found while
planning: simpler than a config wrapper, which git-bug's immutable config snapshot makes
awkward). `Repo.Identity` then resolves, in order:

1. `tasker.identity` names an identity on the board → use it.
2. `git-bug.identity` names one under `refs/identities` → carry it onto the board (today's
   carry-over) and set `tasker.identity`; `git-bug.identity` stays.
3. `git-bug.identity` names one only on the board (tasker 0.5 created it there) → set
   `tasker.identity` to it and unset `git-bug.identity`: tasker wrote that value, and it
   is what breaks git-bug. This repository (`36e8eab…`) takes this path on its next write.
4. Otherwise create one from git config and set `tasker.identity` only.

All of it under the same interrupt hold and command scope as today. The git-bug-namespace
Repo used by `mergeTracking` and `checkUserIdentity` keeps reading `git-bug.identity`
(it is git-bug's data). A move deletes `refs/identities`, so the next write, usually the
move's own heal, takes path 3: `git-bug.identity` moves to `tasker.identity` and is
unset. Restoring the backup bundle then needs `git bug user adopt <id>`. README and
CHANGELOG say where tasker keeps its identity.

### Identities from tracking refs in copy mode (p1) — my call

Copy also imports identities found only under `refs/remotes/*/identities` (for an id
several remotes hold, the head of the first remote by name; local wins), counted with the
others. This writes only the
board. Tickets that exist only in tracking refs stay unimported, as the spec says.

### The hint (a6) — my call

- Shown until the board exists, the creating command included (the spec's "before the
  first write" is amended to match the code).
- A failure listing `refs/bugs` drops the hint instead of failing the command.
- The TUI shows it in its status bar at start, as a warning; the MCP server does not.

### A failed merge during a move (q0) — my call

No scratch merge. The spec's step 3 is reworded: a merge failure stops the move before
the import; remotes merged before the failure stay merged into `refs/bugs`, as with
`git bug pull`. The error names the remote that failed and the ones already merged.

### Backup temporaries (s7) — my call

A run removes its own temporary bundle (and lock) on failure; other `backup-*.tmp` and
`backup-*.tmp.lock` files are removed only when older than 24 hours.

### Easy fixes

- q8: `import.go` "listing the old tracking refs"; CHANGELOG's "a leftover
  `refs/tasker/upgrade` is deleted" (refused when it is the only copy); root `Short`,
  `cmd/tasker/main.go` doc, `oldrefs.go` merge doc: git-bug terms.
- z5: the prompt counts what will be imported (tickets, identities) and does not say
  "Copy 0 git-bug tickets"; when Import fails after removing the staging ref or importing,
  the CLI still prints what already happened.
- c6: `userIdentityError` with no ids says reading git config failed, with git's error.
- l4: move tests for outdated 40-hex refs surviving, tracking-only tickets, a ref created
  mid-move surviving, an interrupt at backup, an identity edited on the board after a
  copy, and the widened merge; gitbugtest Close/Label assertions; hint test exit codes;
  drop the redundant stale-config subtest and the duplicate ref-listing helper.

## Tests (beyond l4)

- Alias repair: an imported open ticket lists with an alias before any write and keeps it
  after one; a closed imported ticket has none until reopened; two boards with the same
  content get the same aliases; categories get none; the 2-character space full → 3.
- Identity: each of the four paths, checking both config keys afterwards; `git bug`'s own
  user lookup works after path 3 (git-bug.identity unset, so git-bug reports no identity
  rather than a missing one).
- Copy imports a tracking-only identity; the hint survives a listing error as no hint.

## Left to the builder

- Where `tasker.identity` is named once.
- Exact message wording within the rules above.
- Task split of the plan.
