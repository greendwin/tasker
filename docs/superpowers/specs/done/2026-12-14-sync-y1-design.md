# Sync, first slice (Y1): push, fetch, fast-forward — design

Story: y2/d1552a7 (sync: share the board with a remote). Slice: j2/4d4452e. Prep:
g3/96560ec. Built after `2026-12-15-board-only-design.md` (the board is the only
storage; `tasker upgrade` imports git-bug tickets). Input: `2026-12-04-task-storage-and-sync-design.md` §Sync (steps 1, 2, 6;
input, not a decided design) and `2026-12-04-board-storage-design.md`.

## Intent

A board in `refs/tasker/data` cannot leave the clone it was written in: nothing moves it
to a remote, and `move --delete` cannot tell which tasks a remote holds. Y1 gives the
board a way out and back in for the common case, where only one side changed since the
last sync: `tasker sync` sends local work to the remote, takes the remote's work, and
records what the remote holds. Boards that both changed (diverged) are refused with
nothing lost; merging them is Y2 (c8/c025057).

## Goals

- `tasker sync [--remote <name>]` on a board repository: fetch the remote's board,
  fast-forward the local board when it is behind, push when it is ahead, report what
  moved.
- After a sync the tracking board `refs/tasker/remotes/<remote>/data` is the board the
  remote holds, so `move --delete` refuses tasks that remote has (u1/b215855).
- Remotes reached exactly as `git fetch` / `git push` reach them: SSH config,
  credential helpers, `insteadOf`, Windows.

## Non-goals

- Merging diverged boards (Y2, c8/c025057).
- git-bug refs on the remote (`refs/bugs`): git-bug's data, which sync neither fetches nor
  pushes. A remote with them and no board is just a remote with no board.
- Background sync, never prompting, offline and auth messages (Y4, g9/cfd3ac1); the TUI
  (r8/ec81b62). Y1 runs from a terminal only.
- A sync lock (see Decisions).

## Anti-goals

- A sync that loses an edit on either side. Every refusal leaves both boards as they
  were.
- A sync that leaves this build unable to open its own board.
- A tracking board behind what the remote holds: a pushed task would count as unpushed
  and `move --delete` would remove it here. Only the Ctrl+C window under §Ctrl+C allows
  it, and the next sync closes it.

## Constraints

- Remote placement is decided (z9/c5e15ca): on the remote the board is the hidden ref
  `refs/tasker/data`; tasker tracks it at `refs/tasker/remotes/<remote>/data`, which only
  tasker sync updates.
- Remote choice is decided: `--remote`, else git config `tasker.sync.remote`, else
  `origin` if it exists, else the only remote, else an error naming the remotes.
- The repository's workflow runs from Windows too: no shell, no path assumptions.
- `git` on PATH is already required (`git gc --auto`, `tasker upgrade`).

## Approaches

How the board travels:

1. **Run the real `git` for fetch and push (chosen).** `git fetch` and `git push` with an
   explicit refspec, through the `gitRun` helper `upgrade.go` already has, plus a
   timeout. Every remote that works for the user's `git push` works for sync. Cost: a
   subprocess, and parsing git's outcome.
2. **go-git directly with our own refspec.** In-process, but go-git reads no SSH config
   and runs no credential helper; git-bug's own error text says it fails on some remotes.
   The user's origin is GitHub over SSH.
3. **git-bug's `FetchRefs` / `PushRefs`.** Ruled out: they map `refs/<ns>/*` to
   `refs/remotes/<remote>/<ns>/*`, which would carry the upgrade's staging ref
   `refs/tasker/upgrade` and track the board where z9 says it is not.

Diverged boards before Y2 (the user chose A):

- **A. Refuse with a clear message (chosen).** Nothing pushed, nothing moved. Until Y2 the
  user syncs before switching machines.
- B. Refuse, plus `--take-remote` / `--force-push` escape hatches that drop one side.
- C. Build Y2's merge in this wave.

## Design

### Prep: g3/96560ec, one place for the board's ref names

Before sync adds to it, `internal/gitbug` builds each board ref name in one place:
`trackingTree` (storage.go) uses `trackingRefName` (upgrade.go) instead of rebuilding
it; `boardAndStaging` reuses `upgradeRefs` and `firstParent`; the open preamble (find
git dir, load config, check format, open, type-assert) shared by `open`, `openBoard` and
`Upgrade` becomes one function. `oldstorage_testhook.go` moves out of the binary if the
isolation test allows it (g3's last item), else stays with the reason recorded on g3.
No behaviour change; the suite stays green. The board-only work removes part of what g3
names (the old-storage open path, much of `upgrade.go`); the plan re-checks each item
against the code as it is then and does only what is left.

### The command

`tasker sync [--remote <name>]`, no arguments. Lives beside the other verbs in
`internal/cli`; the run in `internal/app`; git work in `internal/gitbug`.

Refused before any network access:
- no remote / no resolvable remote: the decided remote-choice error;
- a named remote that does not exist.

### One round

1. **Fetch.** `git fetch --no-write-fetch-head <remote>
   +refs/tasker/data:refs/tasker/remotes/<remote>/data`. git writes the tracking ref
   atomically. A remote with no board is not an error: the remote tip is absent, and the
   tracking ref is left as it is until a push replaces it (my call). It may be a
   tracking board a 0.5 `tasker upgrade` built from the old `refs/remotes/<remote>/bugs`,
   and deleting it before the push lands would let `move --delete` remove tasks the
   remote still holds in its old storage.
2. **Relate the tips** (local `L` = `refs/tasker/data`, remote `R` = the tip this fetch
   received, absent when the remote has no board; never a leftover tracking ref, which
   would make a remote with no board look diverged):
   - `R == L` (both absent included): print `Up to date with <remote>.`, done.
   - `R` absent, or `R` an ancestor of `L`: push.
   - `L` absent, or `L` an ancestor of `R`: fast-forward.
   - otherwise: diverged, refuse (below).
3. **Fast-forward.** Before moving, check the received board opens in this build: if it
   holds an identity in a newer format (the condition `openBoardOn` refuses with
   `ErrNeedsNewer`), refuse: "<remote>'s board needs a newer tasker; upgrade tasker and
   sync again", local board untouched. Tasks in a newer format are fine: S3 shows them as
   stubs. Then move `refs/tasker/data` from `L` to `R` with the board ref's existing
   compare-and-swap move (held against Ctrl+C). It writes no board commit and needs no
   heal: `R` is a board other tasker commands wrote and healed. If the move loses the
   race (a local write landed since step 1), start the next round.
4. **Push.** `git push --porcelain <remote> refs/tasker/data:refs/tasker/data`, without
   force, so the remote refuses anything but a fast-forward. Accepted: set the tracking
   ref to the pushed commit with `git update-ref <tracking> <L> <old>`, where `<old>` is
   the tracking ref's value as step 1 left it, or zero (compare and swap, under an
   interrupt hold). Rejected as non-fast-forward (someone pushed since step
   1): start the next round. Any other failure: git's message, exit 1.

At most 3 rounds; then "the board kept changing on <remote> or here during sync; run
tasker sync again", exit 1.

### Diverged

Exit 1, nothing pushed, nothing moved; the tracking ref keeps what was fetched (it is the
remote's board, and correct). The message names both sides and what each has that the
other lacks:

```
tasker: this board and origin's have both changed since they last matched.
  here only:   3 tasks (k4/1a2b3c4, m0/5d6e7f8, q2/9a0b1c2)
  origin only: 1 task (r5/3c4d5e6)
Merging diverged boards is not built yet. Bring the changes on one side over to the
other by hand, or keep working on one side until sync can merge.
```

A task is "only" on a side when its head there differs from the merge base's (or the
base lacks it). Two unrelated chains (no merge base, e.g. two clones that each ran
`tasker upgrade` or each imported the same git-bug tickets) are compared head by head instead, as if the base were empty of
differences: a task with the same head on both sides is in neither list (my call; the
conversion is deterministic, so shared history has identical heads).
Exact wording is the builder's; the counts and the "nothing was changed" promise are not.

### Output

Successful runs print what moved, by `alias/id` where the task is readable, with the
same task-count wording rules as elsewhere (`1 task`, `2 tasks`):

```
Received 2 tasks from origin: c4/0f1e2d3, w2/efcf9f6.
```
```
Sent 3 tasks to origin: k4/1a2b3c4, m0/5d6e7f8, q2/9a0b1c2.
```
```
Up to date with origin.
```

"Received" / "sent" are the tasks whose head differs between the two tips (appeared or
changed); identities are not listed. A task this build cannot read is counted, not
named ("and 1 task this tasker cannot read"). A deleted task cannot appear: a pushed
task cannot be deleted, and an unpushed one is not on the remote.

### Ctrl+C

The git subprocesses get the signal with tasker and stop; git's own ref updates are
atomic, so a cut-off fetch or push leaves each ref either old or new. The two tasker ref
moves (fast-forward, tracking ref after push) are each one held write, so m3/862718f's
multi-write gap does not arise in Y1. Known limit: Ctrl+C after the remote accepted a push
but before the tracking ref is set leaves the tracking board one sync behind; tasks just
pushed count as unpushed until the next sync, which fixes it. `move --delete` of such a
task removes it here only; it stays on the remote, and the next sync brings it back.

### The git subprocess

`gitRun` grows a variant for network commands: a context with a generous timeout (no
progress for a long time on a hung connection; exact bound left to the builder),
`cmd.WaitDelay` so a child holding the pipes cannot hang tasker, stdin/stderr of the
terminal passed through so SSH and credential prompts work (Y1 is terminal-only; Y4
changes that for background runs). Outcome detection (ref absent on the remote,
non-fast-forward rejection) uses machine-readable output (`--porcelain`) or exit
statuses where git offers them; where only a message tells, run git with `LC_ALL=C`.

Hardening (my calls): the remote is passed only after resolving it to a configured remote
name, followed by `--end-of-options` before refspecs; `git push --no-verify`, so the
project's `pre-push` hook (tests, linters) does not run on a board push; the `GIT_DIR`,
`GIT_WORK_TREE`, `GIT_INDEX_FILE` and similar `GIT_*` location variables are cleared and
`--git-dir` set to the common git directory, so a worktree or a hook's environment cannot
point git elsewhere.

### What else follows from the tracking board

- `Repo.Pushed` already reads the tracking board (`ResolveTrackingRef` over
  `trackingTree`), so `move --delete` refuses synced tasks with no change; Y1 adds a test
  that it does after a sync and not before.
- A watching TUI sees a fast-forward through the board watcher like any other process's
  write.
- Lamport clocks: git-bug witnesses an entity's clocks when it reads it, so tasks
  received by a fast-forward raise the local clocks when the cache next reads them; the
  builder confirms with a test that a write after a sync orders after the received edits.

### Docs

README: a section on `tasker sync` (what it does, the remote choice, the diverged refusal
and its way out, that the board stays out of `git push` / `git fetch` defaults). The
"Where the tasks live" paragraph mentions it. CHANGELOG Unreleased: one entry. `tasker
sync --help` states the same in short.

## Testing

Real git against a bare repository in a temp directory as the remote, two clones as two
machines.

- first push to a remote with no board; first sync of a fresh clone (no local board) is a
  fast-forward;
- ahead → push, tracking ref set; behind → fast-forward, tracking ref set; equal → up to
  date;
- diverged (shared base and unrelated chains): exit 1, both boards and the remote
  unchanged, message counts;
- a remote push between fetch and push → second round succeeds; three losses → the
  "kept changing" error;
- a local write between fetch and fast-forward → next round;
- remote board deleted, tracking ref left over → pushed again, tracking ref replaced (a
  leftover tracking ref that is not an ancestor of the local board is not diverged);
- newer identity on the remote → refused, local board unchanged; newer task → received,
  shown as a stub;
- `move --delete` refused after sync, allowed before;
- no remote, unknown `--remote`, remote choice order;
- clocks: a write after receiving orders after the received edit.

## Decisions (calls made in the conversation)

- Divergence refused (A), chosen by the user.
- Real git for transport (approach 1), chosen by the user.
- No sync lock in Y1 (my call): every ref move is a compare-and-swap, so two syncs at once
  either both succeed or one takes another round. A timer in the TUI (r8) is where
  overlapping syncs become routine; the lock goes there.
- No heal after a fast-forward (my call): nothing local was written.
- Refuse a fast-forward onto a board with a newer identity (my call): otherwise this build
  could no longer open its own board.
- Git prompts allowed (my call): Y1 is terminal-only.

## Left to the builder

- How tips are related (`git merge-base --is-ancestor` or a go-git walk) and how the
  merge base is found for the diverged message.
- The network timeout and how progress is judged.
- How "no board on the remote" is recognised in one connection.
- Exact message wording, within the rules above.
- Package placement of the round loop between `internal/app` and `internal/gitbug`.
