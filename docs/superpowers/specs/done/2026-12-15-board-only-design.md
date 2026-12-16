# The board is the only storage; `tasker upgrade` imports git-bug tickets — design

Story: under y2/d1552a7 (sync), ahead of Y1 (j2/4d4452e); it takes over Y5 (v1/0581be4,
with w1/64bdfaf) and most of Y3 (g7/dce5b92). Input: `2026-12-04-board-storage-design.md`
§Which storage a repository uses and §S4; `2026-12-09-board-storage-s4-design.md` (done).
Sync Y1 is designed in `2026-12-14-sync-y1-design.md` and is built after this.

## Intent

The board (`refs/tasker/data`) was opt-in behind `tasker.storage=board` while it was
proven and while this repository moved onto it. It is proven, and this repository has
moved. Keeping the old storage costs a second open path, a storage switch checked in about
20 files, a test suite that runs twice, and a 1,500-line upgrade (backup, staging,
resume, parity) built to move tasker's own old boards safely, a job that is done.

So: the board is the only storage. What is left of `tasker upgrade` is a way to bring
**git-bug tickets** (`refs/bugs`) onto the board, as top-level stories, for repositories
that used git-bug (or an old tasker).

## Goals

- Every repository opens the board; no config, no switch. A fresh clone with no board
  starts one on its first write (and, after Y1, on its first sync).
- `tasker upgrade` imports the git-bug tickets under `refs/bugs` onto the board, each
  exactly as it is: same entity id, full history (comments, authors, timestamps,
  labels), plus the identities they reference. A ticket with no `t:parent:` label is a
  top-level story by the board's ordinary rules.
- The user chooses **copy** (leave `refs/bugs` and `refs/identities` as they are) or
  **move** (delete them after the import). Asked at run time on a terminal; `--copy` /
  `--move` choose without asking.
- Rerunning is safe: a ticket whose id is already on the board is skipped and reported.

## Non-goals

- The `.tasker/` tree importer (r7/e6f8123).
- Sync (Y1 onward).
- Making old-storage tasker binaries (0.4, 0.5 without the config) see the board.

## Anti-goals

- Losing a git-bug ticket: in move mode nothing is deleted until the import has landed,
  and a backup is kept.
- Touching git-bug's data in copy mode.
- Duplicate stories from a rerun.

## Constraints

- git-bug v0.12 entity format; the board stores those entities as nodes (`node.go`),
  converted by the existing `convert.go` with deterministic hashes.
- Windows: no shell, no path assumptions; git runs as a subprocess like today.
- Signed git-bug history cannot be kept on the board (`ErrSignedHistory`).

## Approaches

1. **Carry each ticket over as it is (chosen).** Reuse `convert.go`'s per-entity
   conversion; same ids; history intact; rerun is idempotent by id; old tasker boards keep
   their hierarchy and categories because their `t:` labels come across unchanged.
2. **Recreate each ticket as a new story.** New ids, title, description, status; authorship
   and timestamps lost; comments lost until `tasker comment`; a marker label for reruns.
   Rejected: loses history and builds a second import path beside existing code.

Copy vs move: the user chose to ask each time (see Goals).

## Design

### Opening a repository

- `open` always takes the board path. `usesBoard`, `ErrUnknownStorage`, the old-storage
  branch of `open` (`repository.OpenDefault(gitDir, "git-bug")` + `openCache`), and
  `oldRefsError` / `ErrOldRefsOnBoard` go. `tasker.storage` is no longer read; any value
  is ignored (my call: a leftover `board` in someone's config is harmless, and refusing
  it would break this repository).
- `refs/bugs` / `refs/identities` beside a board are no longer refused: they are git-bug's
  data, which tasker leaves alone. When the board does not exist yet and `refs/bugs` holds
  tickets, commands print one line on stderr: `tasker: N git-bug tickets are not on the
  board; tasker upgrade imports them.` (my call: shown only before the first board write,
  so it is not noise on every command once you have chosen; a cheap ref listing).
- The partial-clone, reftable and SHA-256 refusals, the newer-identity refusal, the clock
  rebuild and the S3 unreadable handling stay as they are.

### `tasker upgrade`

1. **Nothing to import** (no `refs/bugs` entities): `No git-bug tickets to import.`; exit 0.
   Named 40-hex refs (git-bug's outdated id format) are still listed and left alone.
2. **Choose copy or move.** `--copy` or `--move`; both is a usage error. Neither, on a
   terminal: ask `Copy N git-bug tickets onto the board and keep refs/bugs, or move them
   (delete refs/bugs afterwards)? [c/m/q]`. Neither, not on a terminal: refuse naming both
   flags; nothing changed.
3. **Merge fetched remote edits** (move mode only, my call): git-bug's merge of each remote's
   tracking refs into the local `refs/bugs`, as the S4 upgrade does today, so edits fetched
   but never merged are not lost when the refs are deleted. A failure stops the move before
   the import; remotes merged before it stay merged into `refs/bugs`, as with
   `git bug pull`, and the error names the failure and the remotes merged already
   (amended by 2026-12-16-board-only-premerge-design.md §q0). Copy mode skips it: it
   deletes nothing, and the user's git-bug workflow owns those refs.
4. **Signed history**: refused as today, listing the tickets; nothing changed.
5. **Import** in one board commit: for each ticket id under the local `refs/bugs` that is
   not on the board, convert its history into node trees and add its folder; the same for
   **every** identity under `refs/identities` not on the board (my call: as `convert` does
   today, so move mode deletes nothing that was not imported, the user's own
   `git-bug.identity` included). An identity already on the board is kept as the board has
   it, and reported if its head differs. Tickets already on the board are skipped and
   counted; those whose `refs/bugs` head differs from the board's are listed as changed
   since an earlier import (my call: the board's version wins; carrying newer git-bug
   history onto an existing board entity would be merge work this design does not take
   on).
   Input is the local refs only (my call). In copy mode, tickets that exist only in a
   remote's tracking refs (fetched, never merged) are not imported; the report counts them
   and says `git bug pull` merges them first. Move mode merged them in step 3.
   The write is the board ref's compare-and-swap move, retried like any board write; the
   commit message `tasker upgrade: N tickets, M identities from refs/bugs`.
6. **Move mode, after the import landed:** if any ticket or identity under the old refs
   has a head that differs from the board's (changed in git-bug after an earlier copy, or
   after an interrupted move), refuse the deletion and list them; the import stays, and
   nothing is deleted (my call: deleting would lose those edits but for the bundle).
   Otherwise write the backup bundle of the old refs to
   `<gitdir>/tasker/backup-<date>.bundle` (the existing `backupOldRefs`; my call: cheap
   insurance before deleting another tool's data), then delete `refs/bugs/*`,
   `refs/identities/*` and their `refs/remotes/*/bugs|identities` tracking refs in one
   `update-ref` transaction. Interrupted between 5 and 6: a rerun finds every ticket
   already on the board, skips them, and deletes — no staging ref or resume state needed.
7. **Report**: `Imported N tickets and M identities (K already on the board).`, then in
   move mode `Deleted refs/bugs and refs/identities; backup in <path>.`

What goes: the staging ref `refs/tasker/upgrade` and its resume logic (`planRun`,
`finishUpgrade`, `carryOver`), the parity check (`parity.go`), the tracking boards built
from old remote refs (my call: a remote's board now comes only from sync; `move --delete`
on an imported ticket that a git-bug remote holds removes it from the board only, and in
copy mode `refs/bugs` still has it), `ErrBoardBesideOldRefs`, `ErrOldStorageChanged` where
only resume needed it, `AlreadyOnBoard` / `Finished` states, and the setting of
`tasker.storage`. `convert.go`'s per-entity conversion, identity reading, 40-hex detection
and the backup bundle stay.

A rerun brings back a ticket the user deleted from the board after an earlier copy
(my call, documented: rerun safety is by id, and recording deletions would be a board
format change; `move --delete` exists for tasks created by accident, not imported ones).

### Identity in a git-bug repository

Today `Repo.Identity` treats a `git-bug.identity` the board lacks as unset, creates a new
identity on the board and rewrites `git-bug.identity`. With the board the only storage,
that would happen on the first write in every git-bug repository, repointing git-bug's own
config at an identity git-bug does not have. Instead (my call): when `git-bug.identity`
names an identity that exists under `refs/identities` but not on the board, the first
write carries that one identity onto the board (the same per-entity conversion the import
uses) and leaves the config as it is. Only when the config is unset, or names an identity
found nowhere, does tasker create one and set it, as today.

A leftover `refs/tasker/upgrade` from a 0.5 run is deleted by the first upgrade run that
sees it (my call), with a one-line notice.

### Tests

- The `TASKER_TEST_STORAGE` switch and the second suite run go; `CLAUDE.md` §Testing
  becomes `go test ./...`. Tests that built an old-storage repository to test the old
  storage go; tests that build one as git-bug data for the import stay (`newOldRepo`
  keeps its job under a clearer name).
- Import: copy keeps `refs/bugs` byte-identical; move deletes it and keeps a bundle that
  restores it; rerun after copy imports nothing new; rerun after an interrupted move
  deletes without importing twice; a board with other tasks gets the tickets beside them;
  a ticket already on the board with a different head is skipped and reported; a ticket
  carrying tasker `t:` labels keeps its parent and category; signed history refused;
  non-terminal without a flag refused; both flags refused; fetched-but-unmerged remote
  edits survive a move.
- Identity: in a git-bug repository whose `git-bug.identity` is set, the first write
  carries that identity onto the board and leaves the config unchanged.
- Move refused when a ticket changed in git-bug after an earlier copy; copy reports
  tracking-only tickets without importing them.
- Open: a repository with `tasker.storage=old-value` opens the board; `refs/bugs` beside a
  board is not refused; the hint shows only until the board exists (the command that creates it included), a
  listing failure shows none, and the TUI shows it in its status bar at start.

### Docs and tickets

- README: "Where the tasks live" says the board is the storage; "Moving onto the board"
  becomes "Importing git-bug tickets" (copy/move, rerun, backup in move mode); the
  `tasker.storage` text goes. `internal/cli/root.go` help stops mentioning `refs/bugs` as
  tasker's storage (w1/64bdfaf). CHANGELOG Unreleased: **Breaking** — the old storage is
  gone; repositories still on it run tasker 0.5's `tasker upgrade` first, or import their
  tickets with this one (which flattens nothing but drops the old storage's tracking
  boards).
- `2026-12-04-board-storage-design.md` gets a superseded note on §Which storage a
  repository uses and §S4.
- Board: the upgrade tickets this makes moot (t8/c976083, x3/22e3df5, s5/19b5d77,
  i0/493812f, e9/899bb76, v4/dda9a24, s7/61c53b0, i9/4322d8f, c6/ff7fd1d) are re-checked
  against the new code by the plan and cancelled or kept; v1/0581be4 and w1/64bdfaf close
  with this work; g7/dce5b92 is re-scoped to "a remote whose board is missing but which
  has git-bug refs" or cancelled, decided in the sync design.

## Decisions (calls made in the conversation)

- Board only; `upgrade` imports git-bug tickets as top-level stories (user).
- Copy or move, asked at run time (user); flags for no terminal (my call).
- Carry tickets as they are, `t:` labels kept (user, approach 1).
- `tasker.storage` ignored, not refused (my call).
- Hint before the first board write only (my call).
- Move mode merges fetched remote edits first and keeps a backup bundle (my call).
- No tracking boards from old remote refs (my call).
- Every identity imported, not only referenced ones (my call).
- Board version wins for a ticket already imported; move refuses to delete diverged refs
  (my call).
- Copy imports local refs only and reports tracking-only tickets (my call).
- A rerun may bring back a ticket deleted from the board (my call, documented).
- The first write carries the configured git-bug identity onto the board instead of
  replacing it (my call).

## Left to the builder

- Package placement of the import (it may shrink `upgrade.go` in place or replace it with
  `import.go`).
- The prompt mechanics on a terminal and how the CLI tests drive it.
- How the hint's "no board yet" check is made cheaply on every open.
- Exact message wording within the rules above.
