# Sync pre-merge fixes — design

Fix every sync follow-up from the sync-y1 wave before `sync-y1` merges: t6/ab950bd,
t7/960fbd2, c9/2dd161e, p0/3a3772f, x6/58b2410, m6/fc88e9a. g4/18fd69a (premerge test
nits, not sync) stays on the board. Decided in an lplan round on 2026-12-17.

## Approaches

Each section below records the choice made and the main alternative rejected.

## §Scratch (t6/ab950bd)

- Each `Sync` call picks its own scratch namespace,
  `refs/tasker/sync/<16 random hex>/`. The remote name no longer appears in it. The
  fetch refspec and `fastForward`'s scratch board use it.
- `clearScratch` deletes only refs under that namespace, at the start of each round and
  in its defer, as today.
- Two concurrent syncs, or remotes `foo` and `foo/bar`, can no longer delete each other's
  fetched refs.
- A sync that is killed or interrupted (Ctrl+C) leaves its namespace behind, because
  deferred cleanup does not run when the process dies. That is accepted, and there is no
  sweep.
- Rejected: a lock file that serializes syncs. It needs stale-lock recovery.

## §Sent (t7/960fbd2)

- `syncer` remembers the changed ids of a push git accepted.
- A later round in the same `Sync` that finds the boards equal returns `SyncSent` with
  those ids, not `SyncUpToDate`.
- A later round that fast-forwards reports `SyncReceived` as today, without the earlier
  push.
- Rejected: a `SyncResult` that carries both a sent and a received list.

## §Errors (p0/3a3772f)

- A failed git run reads `tasker: git <cmd> [<remote>]: <reason>`, then git's stderr
  when it was captured.
  - Network commands (fetch, push) name the remote.
  - `<reason>` is one of `exited <N>`, `timed out after <netTimeout>` (`10m`, not
    `10m0s`) or `killed by signal`. It is never `exited -1` and never `signal: killed`.
- `gitExit` captures stderr. Exit code -1 (killed by a signal) is an error, not a code.
- Every non-zero exit that callers turn into an error includes the trimmed stderr after
  the reason, separated by `: `. This covers update-ref, for-each-ref and merge-base.
- The fetch and push stderr still streams to the user. A refused push still appends
  its porcelain `!` lines to the error.
  - Checked on git 2.53: `push --quiet` prints the same `remote:` and `error:` lines for
    a refused push.
  - The `!` lines come from the captured stdout, so nothing is printed twice. The
    ticket's "duplicate" item needs no change.

## §Wording (c9/2dd161e)

- When nothing named moved (Changed is empty), sync prints `Sent board changes to
  <remote>.` or `Received board changes from <remote>.`
  - This replaces "identity changes": an empty Changed also comes from a
    create-then-delete or from heal-only commits.
- Counts:
  - Unreadable tasks fold into the task count, as `2 tasks (1 this tasker cannot read)`.
  - When every task is unreadable, it reads `1 task this tasker cannot read`.
  - Tasks and categories are joined with ` and `, as in `Sent 2 tasks (1 this tasker
    cannot read) and 1 category to origin: a1/abc1234.`
- The diverged message uses the same summary.
- README and CHANGELOG follow.

## §Open (x6/58b2410)

- After a sync that moved the board, a failing board open still prints the moved line.
  It names tasks by short id (`nameChanged(nil, …)`), as `divergedError` already does,
  and then returns the open error.
- sync's board opens, in the moved path and in `divergedError`, leave `e.opened` nil once
  closed. So `warnUnreadable` never reads a closed app, and sync prints no unreadable
  warnings after the run.

## §Tests (m6/fc88e9a)

- Env:
  - `gitEnv` drops lowercase `git_dir`.
  - `isAncestor` and `divergedSides` turn exit 128 (unknown commit) into an error that
    includes git's stderr.
- Tracking:
  - setTracking's lost compare-and-swap is covered by §Sent's test.
  - Its "failed but not moved" branch: a held `.lock` file makes update-ref fail, and
    the error names the ref and git's reason.
- Cleanup: nothing remains under `refs/tasker/sync/` after a push refused by a hook or
  after a diverged refusal.
- CheckDelete: a task created after the sync stays deletable while the synced one is
  refused.
- `TestSyncTwoTasksPlural` pins the sorted order.
- Hook test:
  - It fails when Sync returns nil.
  - It skips only on Windows.
- Small cleanups:
  - `relate_test.go`'s `hash` helper becomes `toHash`.
  - The empty `case 1:` arms in `relate.go` get a comment.
- Clock test (ruling while planning):
  - Sync records no clocks; the board open after a sync witnesses them. So "tell Sync's
    witnessing from Open's" has nothing to separate.
  - `TestWriteAfterSyncOrdersAfterReceivedEdits` gets a comment saying it guards the
    open path. No new test.

## Left to the builder

Names of helpers and the exact stderr trimming (keep every line git printed, trim
trailing whitespace).
