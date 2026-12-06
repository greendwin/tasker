# Status rule follow-ups — design

Date: 2026-12-06. Status: approved. Size: small change. Tickets: n2/b1cf1c0, v6/7331b02,
e1/a838911, u9/c85b279 (filed by finalize-plan for c7/6c506e4).

## Intent

Close the review findings the status-rule wave (c7/6c506e4) left open, on the same branch
before it merges: one wording bug, five cleanups, the reports lost on partial failure, and
the missing tests. The user prefers quality over speed; the status rule itself is not
reopened.

## Decisions

### n2 — singular in the TUI confirmations

`internal/tui/status.go` asks "close %d open subtasks too? y/n" and "move %d open subtasks
to review too? y/n". With one subtask they say "1 open subtask". Plural otherwise.

### e1 — cleanups

- The shallowest-first sort of changes (`planStatuses`, `pullBackUnder` in
  `internal/app/status.go`) becomes one helper both use.
- `tui` `writeStatus` and `writeBatch` share one tail (rebuild, show the error, clear marks
  only on success).
- `runStatus` (`internal/cli/status.go`) uses sets instead of `slices.Contains` in its loops.
- A heal repair that reopens a closed parent says so:
  `task <id>: is ahead of the work beneath it, reopened and set to <status>`. A parent in
  review keeps today's line.
- Close and Reopen never fall on one task today (only duplicate categories close; only
  parents reopen). A `task` test pins that no board's repairs carry both for one task.

### u9 — a command that fails part way reports what it wrote

The status commands already print headlines and a marked tree for what landed, then the
error. The other paths reach the same shape:

- `pullBackUnder` returns only the ancestors it wrote (today it returns every planned one,
  even after a failed write).
- `Move`, `Order` and `Create`/`add` return the pulled-back ancestors alongside an error
  (from the pull-back or from the placement after it), not nil. The CLI `move`, `order` and
  `add` draw them marked (`<<<`) before printing the error; the TUI rebuilds as today.
- `SetStatuses`: when the reload after the writes fails, it still returns the written tasks,
  taken from the board as it stood before the writes with the new status filled in, so the
  CLI prints their headlines. The returned error is the write error if there was one, else
  the reload error.

### v6 — the tests

Each in the package that owns the code; the failure ones use the existing fault-injecting
repo and write seam:

- app heal: closed over in-review → in review; in review over open → in-progress (today only
  closed → in-progress);
- `TestDoneOverWorkInReviewNeedsForce` asserts the subtasks are unchanged;
- `reset --force` on a wide tree writes in a valid order (every prefix of the writes keeps
  the rule);
- CLI `order` marks a pulled-back ancestor;
- a pull-back written, then the placement failing: the board keeps the rule and the
  ancestors are reported (u9);
- a status command erroring part way prints headlines only for what was written;
- the CLI refusal test asserts empty stdout;
- the TUI write-failure test fails through the repo's failure seam, not a plain error.

## Approaches

- **Fix on the branch before merge (chosen):** the findings are about code that has not
  reached main; fixing them now keeps main from ever carrying the gaps.
- **Merge first, fix in a new branch:** smaller first merge, but ships the known-wrong
  `pullBackUnder` return and the lost reports.
- For u9's reload failure, **name the written ids in the error** instead of returning tasks:
  simpler, but the output shape differs from every other partial failure. Rejected.

## Non-goals

- a8/1f922fa and q5/2dc5d51 (refusal reporting and wording): open decisions, not here.
- Making writes atomic: S2.

## Left to the builder

- Helper names and where the shared TUI tail lives.
- How the CLI draws pulled ancestors on error (reuse the success path's render).
