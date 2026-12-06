# Status rule follow-ups Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close the status-rule review findings: TUI singular wording, five cleanups, partial-failure reporting for move/order/add/status, and the missing tests.

**Architecture:** All changes are in place on the `status-rule` branch. The app layer (`internal/app`) gains two test seams (placement writes, board reload) and returns what it wrote alongside errors; the CLI draws that; the TUI only gets wording and a shared write tail.

**Tech Stack:** Go; tests with the standard `testing` package, `internal/testrepo`, the TUI's fake source (`internal/tui/fixtures_test.go`).

**Spec:** `docs/superpowers/specs/2026-12-06-status-rule-followups-design.md`

## Global Constraints

- Tests pass under both storages: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`.
- The status rule holds after every write, including part-way failures: a task is never further along than the work beneath it (ranks: pending, in-progress = 0 < in-review = 1 < done, cancelled = 2).
- Confirmation copy, verbatim: `close %d open subtask too? y/n` / `close %d open subtasks too? y/n`; `move %d open subtask to review too? y/n` / `move %d open subtasks to review too? y/n` (singular exactly when the count is 1).
- Heal reopen line, verbatim: `task <id>: is ahead of the work beneath it, reopened and set to <status>`; a non-closed task keeps `task <id>: is ahead of the work beneath it, set to <status>`.
- Commit messages name tickets as `alias/id`; no commit changes a ticket's status.
- a8/1f922fa and q5/2dc5d51 (refusal reporting and wording) are out of scope: do not change `NeedsForceError` or the "open subtasks" refusal text.

## Review Focus

1. A pull-back of a two-ancestor chain failing on its second write: only the written ancestor is reported, and the board still keeps the rule. — Task 3 test `TestPullBackFailingPartWayReportsOnlyWhatLanded`.
2. `add` under a closed parent where the pull-back lands but the creation fails: the CLI still marks the pulled parent and prints the error. — Task 4 test `TestAddFailingAfterThePullBackMarksThePulledParent`.
3. `order` whose second placement fails: the written task and pulled ancestors are marked. — Task 4 test `TestOrderFailingPartWayMarksWhatLanded`.
4. A status command whose reload fails after every write landed: headlines still print for every written task. — Task 4 test `TestStatusReloadFailureStillPrintsHeadlines`.
5. A TUI batch whose second write fails: the tree shows the first write, the marks stay. — Task 1 test `TestBatchFailingPartWayShowsWhatLandedAndKeepsMarks`.

---

### Task 1: TUI singular wording and one write tail (n2/b1cf1c0, e1/a838911)

**Files:**
- Modify: `internal/tui/status.go` (`applyStatus`, `writeStatus`), `internal/tui/move.go` (`writeBatch`)
- Test: `internal/tui/status_test.go`

**Interfaces:**
- Produces: `func (m *Model) finishWrite(err error) bool` in `internal/tui/move.go` — rebuilds, on error shows it and returns false, else clears marks and returns true. `writeStatus` and `writeBatch` both end with it.

- [ ] **Step 1: Write the failing tests** in `internal/tui/status_test.go`:
  - `TestCloseConfirmSaysSubtaskForOne`: a parent with exactly one open child, cursor on the parent, press `d`; the status row reads `close 1 open subtask too? y/n`. Same test, second case: press `r` on a parent with one open child; row reads `move 1 open subtask to review too? y/n`.
  - Existing tests asserting the plural with counts ≥ 2 stay as they are.
  - `TestBatchFailingPartWayShowsWhatLandedAndKeepsMarks`: fake source with `writeErr` set and `failAfter = 1`, mark two tasks, press `s`; assert one `SetStatuses` call, the error in the status row, both marks kept, and the screen shows the first task's new status (the fake advances `boards` on its successful write).
  Build the boards from existing fixtures in `fixtures_test.go`; if the fake's `SetStatuses` writes the whole batch as one write, make `failAfter` count per target inside that call so a partial batch is possible, and say so in the report.
- [ ] **Step 2: Run** `go test ./internal/tui/ -run 'TestCloseConfirmSaysSubtaskForOne|TestBatchFailingPartWay'` — Expected: FAIL (plural text; partial batch not modelled).
- [ ] **Step 3: Implement** the singular choice in `applyStatus` and `finishWrite`; replace the tails of `writeStatus` and `writeBatch` with it (`writeBatch` keeps its `bool` result).
- [ ] **Step 4: Run** `go test ./internal/tui/` — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "fix(tui): singular confirm for one subtask; status and batch writes share one tail (n2/b1cf1c0, e1/a838911)"`

### Task 2: App cleanups and status tests (e1/a838911, v6/7331b02)

**Files:**
- Modify: `internal/app/status.go` (`planStatuses`, `pullBackUnder`), `internal/task/board.go` (`healAheadParents` message)
- Test: `internal/app/heal_test.go`, `internal/app/statuses_test.go`, `internal/task/board_test.go`

**Interfaces:**
- Produces: `func (a *App) shallowFirst(cs []change)` in `internal/app/status.go` — stable sort by `a.board.Depth`, ascending, in place. `planStatuses` uses it for `back` (and its reverse for `ahead` stays inline or as `deepestFirst`, builder's call); `pullBackUnder` uses it.

- [ ] **Step 1: Write the failing tests:**
  - `internal/task/board_test.go` `TestHealReopenMessageSaysReopened`: a done parent over an open child; the repair's `Message` is `task <id>: is ahead of the work beneath it, reopened and set to in-progress`. A parent in review over an open child keeps `..., set to in-progress` (no "reopened").
  - `internal/task/board_test.go` `TestNoRepairBothClosesAndReopensATask`: a board that has a duplicate category (closed by repair) and a closed parent over open work; for every task id, no repair with `Close` and another (or the same) with `Reopen`.
  - `internal/app/heal_test.go` `TestHealPullsBackToTheLeastAdvancedChild` (table): done over in-review child → in-review; in-review over open child → in-progress; written through `Heal`, then the task's status read after `Reload` matches. (Closed → in-progress exists already.)
  - `internal/app/statuses_test.go`: extend `TestDoneOverWorkInReviewNeedsForce` to assert every subtask's status is unchanged after the refusal.
  - `internal/app/statuses_test.go` `TestForcedResetOfAWideTreeWritesParentsFirst`: a done story with three done children each with two done grandchildren; record writes with `SetWriteForTest`; `SetStatuses([story], pending, true)`; assert the recorded depths never decrease, and after each recorded prefix the rule holds (no task with rank above a child's — compute from the recorded statuses over the initial board).
- [ ] **Step 2: Run** `go test ./internal/task/ ./internal/app/` — Expected: FAIL on the message test only (the others pin current behaviour and may pass; that is fine).
- [ ] **Step 3: Implement** the message (`reopened and set to %s` when `t.Status.Closed()`) and `shallowFirst`, replacing both inline sorts.
- [ ] **Step 4: Run** `go test ./... && TASKER_TEST_STORAGE=board go test ./...` — Expected: PASS. Fix any CLI test that pins the old heal line for a closed parent.
- [ ] **Step 5: Commit** `git commit -m "refactor(app): one shallow-first sort; heal says when it reopens; status tests (e1/a838911, v6/7331b02)"`

### Task 3: App returns what it wrote when a write fails (u9/c85b279, v6/7331b02)

**Files:**
- Modify: `internal/app/app.go` (fields), `internal/app/testhook.go`, `internal/app/status.go` (`pullBackUnder`, `applyChanges`, `SetStatuses`), `internal/app/move.go` (`Move`), `internal/app/order.go` (`writeOrder`), `internal/app/create.go` (`Create`)
- Test: `internal/app/move_test.go`, `internal/app/order_test.go` (or existing order test file), `internal/app/create_test.go`, `internal/app/statuses_test.go`

**Interfaces:**
- Produces (test seams, tests only, nil restores):
  - `func (a *App) SetPlaceForTest(f func(id string, next func() error) error)` — wraps the placement write of `Move` (its `SetLabels`), each `SetLabels` in `writeOrder`'s loop, and `Create`'s `repo.Create` (called with id `""`).
  - `func (a *App) SetReloadForTest(f func(next func() error) error)` — wraps `Reload` as called by `SetStatuses` after its writes.
- Produces (behaviour later tasks rely on):
  - `pullBackUnder(parentID, under) ([]string, error)` returns only ancestors actually written, nearest first.
  - `Move` on an error after a pull-back landed returns `(false, pulled, err)` with `pulled` read off the reloaded board.
  - `Order`/`OrderFront` on a write error return the written tasks then the pulled ones (as on success) together with the error.
  - `Create` on a failure after the pull-back landed returns `&Creation{Pulled: pulled}` (Task nil) with the error.
  - `SetStatuses` on a reload failure returns the written tasks as copies of the pre-write board's tasks with `Status` set to their change's `to`; the error is the write error if any, else the reload error.

- [ ] **Step 1: Write the failing tests:**
  - `TestPullBackFailingPartWayReportsOnlyWhatLanded`: story S done, task A done under S; `Create("x", A, …)` with `SetWriteForTest` failing the second status write (S is written first, shallowest first, then A). Assert the error, `Creation.Pulled` holds exactly S (in-progress), A still done, and the rule holds on the reloaded board (S in-progress over done A is valid).
  - `TestMoveFailingAfterThePullBackReportsThePulledParent`: done parent P, open root task t; `SetPlaceForTest` fails t's placement; `Move(t, P)` returns the error, `moved == false`, `pulled` = [P] in-progress.
  - `TestCreateFailingAfterThePullBackReportsThePulledParent`: done parent P; `SetPlaceForTest` fails id `""`; `Create` returns error and a `Creation` with `Task == nil`, `Pulled` = [P].
  - `TestOrderFailingPartWayReportsWhatLanded`: done parent P with one done child anchor; two open roots ordered after the anchor; `SetPlaceForTest` fails the second placement; result holds the first moved task and P, with the error.
  - `TestSetStatusesReloadFailureReturnsTheWrittenTasks`: two open leaves; `SetReloadForTest` returns an error; `SetStatuses([a b], done, false)` returns both tasks with `Status == done` and the reload error.
- [ ] **Step 2: Run** `go test ./internal/app/ -run 'PartWay|AfterThePullBack|ReloadFailure'` — Expected: FAIL (seams undefined).
- [ ] **Step 3: Implement** the seams as fields on `App` beside `writeHook`; `applyChanges` returns the written ids with its error so `pullBackUnder` reports only those; thread the pulled ids into each error return listed above.
- [ ] **Step 4: Run** `go test ./... && TASKER_TEST_STORAGE=board go test ./...` — Expected: PASS (the CLI still ignores the new returns on error).
- [ ] **Step 5: Commit** `git commit -m "fix(app): a failed write still returns what landed: pull-backs, placements, status reload (u9/c85b279, v6/7331b02)"`

### Task 4: CLI draws what landed on failure; runStatus tidy and tests (u9/c85b279, e1/a838911, v6/7331b02)

**Files:**
- Modify: `internal/cli/move.go` (`runMove`), `internal/cli/order.go` (`runOrder` and the front variant), `internal/cli/new.go`, `internal/cli/status.go` (`runStatus`)
- Test: `internal/cli/move_test.go`, `internal/cli/order_test.go` or `order_internal_test.go`, `internal/cli/new_test.go`, `internal/cli/status_test.go` (internal tests where a seam is needed, as `delete_internal_test.go` does)

**Interfaces:**
- Consumes: Task 3's returns and seams.

- [ ] **Step 1: Write the failing tests:**
  - `TestMoveFailingAfterThePullBackMarksThePulledParent` (internal): `runMove` with `SetPlaceForTest` failing; stdout's tree holds the pulled parent's row ending `<<<`; the moved task gets no headline; the error is returned.
  - `TestAddFailingAfterThePullBackMarksThePulledParent` (internal): `new` under a done parent with the create failing; stdout draws the parent marked; error returned.
  - `TestOrderFailingPartWayMarksWhatLanded` (internal): the written task and the pulled ancestor rows end `<<<`; error returned.
  - `TestOrderUnderADoneParentMarksThePulledAncestor`: success path, `order` an open root after a done child of a done parent; the parent's row ends `<<<` and reads in progress.
  - `TestStatusFailingPartWayPrintsHeadlinesOnlyForWhatLanded` (internal): `done a b` with `SetWriteForTest` failing b; stdout holds a's headline, not b's.
  - `TestStatusReloadFailureStillPrintsHeadlines` (internal): `done a b` with `SetReloadForTest` failing; both headlines print; the error is returned.
  - Extend the existing refusal test (`TestDoneWithOpenDescendantsNeedsForce`) to assert stdout is empty.
- [ ] **Step 2: Run** `go test ./internal/cli/` — Expected: FAIL on the failure-path tests.
- [ ] **Step 3: Implement:** on error, `runMove`, `runOrder` and `new` add the returned pulled/written ids to the highlight and draw the context tree before returning the error (reuse each command's success-path render; `new` with `created.Task == nil` draws only `created.Pulled`, no headline). `tuiSource.Create` keeps returning `c.Task` (nil here). In `runStatus`, replace the `slices.Contains` loops with sets.
- [ ] **Step 4: Run** `go test ./... && TASKER_TEST_STORAGE=board go test ./...` — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "fix(cli): move, order and add show the parents they pulled back when they fail; runStatus uses sets (u9/c85b279, e1/a838911, v6/7331b02)"`
