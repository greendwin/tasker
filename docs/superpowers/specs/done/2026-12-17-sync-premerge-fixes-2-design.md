# Sync pre-merge fixes, round 2

The second set of fixes to `tasker sync` before `sync-y1` merges. These are the follow-ups from
the final review of round 1 (2026-12-17-sync-premerge-fixes-design.md) that change what a user
sees after a real failure, or that close a gap between the spec and the code. Agreed in an lplan
on 2026-12-17. m7/82cb939, i7/aff7505 and l5/e43cca9 wait until after the merge.

## Approaches

- Chosen: one small wave on `sync-y1`. Each ticket gets its own commit, I implement the wave
  myself, and one final whole-branch review follows.
- Rejected: merging now and doing every follow-up after the merge. That would leave Ctrl+C
  leaks and unreported pushes on main.
- Rejected: all nine follow-ups at once. The three left out change no behaviour.

## Interrupt (l2/c98f837)

- `tasker sync` takes SIGINT and SIGTERM itself. It calls `interrupt.CallerExits` and listens for
  the signals for the whole sync. The first signal cancels the sync's context and stops
  listening, so a second signal has its default effect, or during a hold ends the process at
  once.
- `gitbug.SyncOptions` gains `Context`; nil means `context.Background()`. A network git command
  under a cancelled context is killed. The round's deferred cleanup still removes this sync's
  scratch refs, because the local git commands do not take the context.
- A sync whose context was cancelled returns an error that `errors.Is` matches against
  `gitbug.ErrSyncInterrupted`. Its text is `tasker: interrupted`. The CLI prints that line and
  exits 130 for SIGINT and 143 for SIGTERM, the statuses a held write uses.
- A signal that arrives while the tracking update holds the interrupt waits for that update to
  finish. A sync that finished in spite of the signal reports what it did, then prints
  `tasker: interrupted after the sync finished` and exits 130 or 143.
- A hard kill (SIGKILL, a closed terminal on some systems) still leaks the scratch refs. That is
  accepted.

## Landed but unrecorded (h5/83fa98e)

- A sync that fails after git accepted its push returns `*gitbug.PartialSyncError{Sent
  SyncResult, Err error}`. Its text is Err's, it unwraps to Err, and Sent says what went out.
- If the tracking update fails outright after the push, Err reads `tasker: could not record what
  was sent to <remote>: <reason>; run tasker sync again`, where the reason is the update's error
  without its `tasker: ` prefix. A sync interrupted after an earlier round's push landed has
  Err = `ErrSyncInterrupted`.
- The CLI prints the moved line for Sent first, the same line a sync that worked prints. Then it
  reports the error and exits non-zero. The next sync repairs the record by itself.

## Cleanup after a landed sync (l8/e626838)

- `SyncResult` gains `Warnings []string`. If removing the scratch refs fails after a round that
  finished, the sync still succeeds and gains the warning `could not remove scratch refs: <reason>`.
  The CLI prints it after the result line, behind `tasker: warning: `.
- A cleanup failure in a round that did not finish is still an error.

## Two pushes in one sync (x7/6e3d265)

- When one sync pushes in two rounds, the Sent result covers every entity either push moved,
  sorted and without duplicates.

## Error text (d1/b53029f)

- Local git failures follow §Errors of round 1: `tasker: git <cmd>: exited <N>[: <git's
  message>]`, with a colon after the command, as network errors already have.

## Tests for x6 (u4/069a703)

- The real `sync` command, run with a board open that fails, prints the moved line and returns
  the open error. A test-only env seam replaces `app.Open`.
- `divergedError` leaves `e.opened` nil.
- `TestSyncLeavesNoOpenedApp` asserts that the app was opened (via `onOpen`) before it checks
  that it was cleared.
