# Board storage S3: tasks this build cannot read — design

Date: 2026-12-07. Status: approved. Size: project.
Story: k7/0c85d8f under f3/7a6f984. Parent spec: `2026-12-04-board-storage-design.md` §S3,
§Testing; decisions from h0/82c91d3.

## Intent

A board can hold an entity this build cannot load: one written by a newer tasker (a newer node
version, or a newer git-bug format inside the node), or a damaged one. Today one such entity
fails every command. S3 makes this build skip such entities without touching them, keep the
links that readable tasks have to them, and show them so the user sees what is missing. It has
to be in place before sync (y2/…) and migration (S4, h9/e1deb09) bring in boards written by
other builds.

## Goals

1. One unreadable entity never breaks a command or the TUI, and never makes the board unusable.
2. Nothing this build writes changes an unreadable entity: its folder in the board tree is
   carried forward byte for byte.
3. Readable tasks that point at an unreadable entity (as parent, or as category) keep that
   link through every write and every self-heal.
4. The user sees the unreadable entities, and the readable tasks linked to them, in one place.
5. A fresh clone (no `<gitdir>/tasker/` yet) opens a board with newer-format entities on it.

## Non-goals

- Reading any part of an unreadable entity (title, status, alias): its format is unknown by
  definition.
- Reserving the aliases of unreadable entities (h0/82c91d3: an alias may be reused; a newer
  build clears the higher-id claimant's alias with the existing duplicate repair).
- Newer-format detection on the old storage: it has no version marker. Only the damaged-entity
  handling applies there.
- Changing the board layout or the node format; raising the node version.
- z6/978a86f, g5/25ee985, s1/865c399, q7/f6ddc3b (other f3 tickets), S4, sync.

## Anti-goals

- Any write that modifies, removes or re-creates an unreadable entity's folder.
- A self-heal that strips `t:parent:<id>` pointing at an unreadable entity (today
  `dropUnknownParents` would). An id-shaped `t:cat:` naming no category is already left alone;
  for categories S3 only changes where such stories are drawn.
- A nil parent anywhere in `task.Board` (h0/82c91d3 found `breakParentCycles`, `Depth`,
  `Ancestors` would dereference one).
- git-bug seeing a newer-format entity at all: it would try to load, index, or rebuild clocks
  from it.
- An automatic status change (pull-back, reopen) written to an unreadable entity.

## Constraints

- Windows, Linux, macOS; only `internal/gitbug` imports git-bug and go-git.
- Each CLI command opens its own App; the TUI keeps one watching App.
- Suite under both storages: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`.
- Lasting text (commit messages, task descriptions) names tasks as `alias/id`; a stub has no
  alias, so it is named by its short id.

## What is known about an unreadable entity

Only its id (the folder name on the board, or the id git-bug failed to load). Its type (task,
category) is unknown too. Readable tasks add what they say about it: which of them name it as
parent (`t:parent:<id>`), and which stories are filed under it (`t:cat:<id>`, so it was a
category).

## Approaches

- **A. Stubs in `task.Board` (chosen by the user).** `task.NewBoard` is given the unreadable
  ids next to the snapshots and adds one stub `*Task` per id, flagged `Unreadable`, with no
  title, alias or order. Every tree walk (depth, ancestors, cycle breaking, nesting) works on
  stubs unchanged, so no nil parent can occur. Writes are refused where a ref resolves to a
  task; automatic status changes skip stubs.
- **B. Unreadable ids kept beside the board, no stub.** Links are kept, but every walk needs a
  nil guard; this is exactly the crash set h0/82c91d3 found. Dropped.

## Design

### Finding unreadable entities (`internal/gitbug`)

- **Newer format (board storage only).** While listing heads (`ListRefs`, `ResolveRef`, and
  the heads `boardSource` compares), the storage reads the `tasker-node` marker of each
  entity's head node. A version other than this build's (`1`) marks the entity unreadable:
  it is left out of what is reported to git-bug (`ListRefs` omits it, `ResolveRef` returns
  `ErrNotFound`), and its id is recorded. The check result is cached by head hash, so an
  unchanged entity costs one map lookup after the first read. A missing marker is not this
  case: it is damage (below).
- Because git-bug never sees these entities, it never loads, indexes or rebuilds clocks from
  them, and a fresh clone opens. Since every write copies the board tree and edits one entity
  folder, the hidden folder is carried forward untouched. The change watcher reports only
  heads git-bug can see, so a hidden entity's change is not passed on either.
- **Damaged (both storages).** git-bug v0.12 handles a damaged entity two ways, and both
  must reach the unreadable set:
  - *Never loaded* (an entity whose first head is already bad, on a repository whose clock
    files exist): git-bug's cache build drops it with a warning that `NewRepoCacheNoEvents`
    discards, so it is missing from `AllIds()`. `Repo.Snapshots` therefore compares the ids that have a ref
    (the storage's `ListRefs` for `bugs`, which already omits newer-format entities) with
    `AllIds()`: every id with a ref but no cache entry is damaged, reason "cannot be read"
    with no further detail (my call: option (b) of the builder check — it works on both
    storages and needs no change to how the cache is opened).
    When a clock file is missing or corrupt (a fresh clone included), tasker rebuilds the
    clocks before git-bug opens, skipping entities it cannot read, so a damaged entity is a
    stub on a fresh cache too (f2/80d82cf).
  - *Damaged after indexing*: the id is in `AllIds()` and `Resolve` fails. `Snapshots`
    catches that per id instead of failing the whole read, and records the load error.
- **Identities.** An identity in the newer format refuses to open the board:
  `ErrNeedsNewer` ("tasker: this board needs a newer tasker: identity <id7> …"). A damaged
  identity fails as today.
- `Repo` exposes the combined set: each unreadable id with its reason (newer format, or the
  load error), sorted by id.

### The board (`internal/task`)

- `NewBoard(snaps, unreadable)` adds one stub per unreadable id: `Unreadable: true`, empty
  title and alias, a non-closed status, no parent, no category. Stubs are roots.
- `dropUnknownParents` keeps a parent link to a stub. A readable task under a stub is its
  child. The category heal keeps `t:cat:<id>` when `<id>` is a stub; such a story stays a
  root with its category link, and is drawn beneath the stub (below).
- `breakParentCycles`, `Depth`, `Ancestors`, `Descendants`, `nestAndSort` need no change:
  stubs are ordinary nodes. Stubs have no order key; they sort by id among themselves, and
  `fillMissingOrderKeys` does not give them one (no repair is ever recorded for a stub).
- `healAheadParents` never records a repair for a stub: its status is unknown.
- `Resolve` and `ResolveCategory` that land on a stub return an error that wraps
  `ErrUnreadable`: "<id7> needs a newer tasker" (or, for a damaged one, the load error).
  This is the one place writes are refused. A stub is never an ambiguity candidate's title
  problem: `AmbiguousError` names it as `<id> (needs a newer tasker)`.
- Alias allocation ignores stubs (they hold no alias).

### Commands (`internal/app`)

- Status commands, `edit`, `move` (as the task moved or as the destination), `order`,
  `delete`, and category commands refuse a stub through `Resolve`, before anything is written.
- Automatic changes skip stubs and stop there: a pull-back that walks up the ancestors stops
  at a stub (nothing above it is known to need a change); a heal repair never targets a stub.
- A readable task under a stub stays fully usable, and can be moved out (that writes only the
  moved task's labels). A task taken out to the root beside a story filed under a stub (`move
  --root`, `order`) is filed under the same stub: its `t:cat:` is the stub's id, never the
  group's name.
- `App` exposes the unreadable set from the last reload, for the warning.

### Showing them (`internal/render`, CLI, TUI)

One virtual category, **`needs a newer tasker`**, after every real category and after
`(uncategorized)`, shown only when the board has stubs:

```text
needs a newer tasker                                     3 tasks
  ?? 1a2b3c4
    k9: subtask
  ?? 9f8e7d6
    m2: story
  ?? 5c4b3a2 cannot be read
```

Here `1a2b3c4` is a newer-format entity with a readable subtask `k9`, `9f8e7d6` a
newer-format entity with a story `m2` filed under it (so it was a category), and `5c4b3a2`
a damaged entity with nothing under it.

- Every stub is one dimmed `?? <id7>` row there, in id order, whatever it is.
- Beneath a stub: its readable children (parent links), then the readable stories whose
  `t:cat:` names it, each in its own (Ord, ID) order. Their own subtrees follow as usual.
- Stubs are never closed, so the group shows in `list` and `list --all` alike; filters apply
  to the readable rows beneath as usual.
- **`view <stub>`** prints `?? <id7>: needs a newer tasker` (or the load error) and the readable
  rows beneath it; nothing else is known.
- **Delete:** only the CLI's `cat rm` deletes a category, and it refuses the group through
  `ResolveCategory`: a stub's id is refused with the text of its `UnreadableError` (`needs a
  newer tasker` or the load error), and the group's name resolves to no category.
- **TUI:** the group is drawn like a category and can be folded, but it is not a category:
  rename, reorder and moving into it are refused like on `(uncategorized)`. Status
  keys, edit, move and order on a `??` row are refused with the same message; marks may
  include a stub only to be refused when the batch runs (the whole batch is refused, as for
  any refused ref); a key that would prompt or confirm refuses before it asks. `c` beside a
  story filed under a stub would file a new story under the stub, which `new --cat` refuses,
  so it is refused the same way. The detail panel shows the stub's line and message.
- A damaged stub's row reads `?? <id7> cannot be read` instead of a bare `?? <id7>` (my
  call); it sits in the same group.
- **Warning**, once per command, in every command including reads: `tasker: warning: N tasks
  need a newer tasker`, counting newer-format entities only (my call), on stderr in the CLI (after the command's own output), in the TUI's
  status bar after a load or reload that finds some (a notice or error of the same action
  wins over it). Damaged entities add one line each: `tasker: warning: task <id7> cannot be
  read: <error>` (or without `: <error>` when git-bug never loaded it); a board whose only
  unreadable entities are damaged prints no count line.

## Testing

- **Helper:** a test helper writes a node with marker `2` (and one with no marker) into a
  board, as head of a new or an existing entity.
- Storage: a newer-format entity is absent from `ListRefs`/`ResolveRef`, recorded as
  unreadable, and its folder survives later writes to other entities byte for byte; the
  marker check is cached by head hash; the watcher does not report it.
- A fresh clone (empty `<gitdir>/tasker/`) with a newer-format entity opens and lists.
- A newer-format identity refuses to open with `ErrNeedsNewer`.
- Damaged, on both storages: an entity whose first head is bad (never loaded) and one
  damaged after indexing both become stubs with their warning lines; the readable tasks
  under them keep their parent links through a heal.
- Board: stubs nest children; `t:parent:` and `t:cat:` links to a stub survive `NewBoard` with
  no repair recorded, and survive a write and a heal on the board storage; no repair ever
  names a stub; a cycle among readable tasks beside a stub still breaks (a stub has no
  parent, so no cycle can pass through one).
- Commands: every write path refuses a stub by id and by prefix; a pull-back stops at a stub;
  a readable subtask under a stub can change status and be moved out.
- Alias reuse: the alias of a hidden entity may be allocated; with the entity readable again
  (marker back to `1`), the duplicate repair clears the alias of the higher-id claimant (the task is addressed by its id).
- Render: the virtual group after `(uncategorized)`, its rows and order, in CLI list and TUI
  lines; `view` of a stub; the warning line in CLI and TUI.
- Old storage: unchanged except the damaged-entity path.

## Left to the builder

- Names and exact shapes: the unreadable-set type, `ErrUnreadable`, `ErrNeedsNewer`, the stub
  status value.
- Where the head-hash cache lives and how big it may grow (one entry per head seen).
- How the damaged-entity error is made in tests (a node whose `data` tree git-bug rejects).
- Exact wording of the TUI refusal for the virtual group.
