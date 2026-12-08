# Hardening wave: reports and easy fixes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Groups 1 and 3 of the hardening wave: every writing command reports what landed when the board cannot be read back after its write (headlines yes, tree no), and eleven small fixes above the storage layer.

**Architecture:** One post-write reload helper in `internal/app` wraps a read-back failure in `ErrReadBack`; on that error `Move`, `MoveToCategory`, `Create`, `writeOrder` and the pull-back return copies built the way `plannedTasks` builds them. The CLI prints headlines from what it gets back and skips `render.Context` when `errors.Is(err, app.ErrReadBack)`; the TUI puts what landed in its status bar. The Group 3 fixes are local, one task per area.

**Tech Stack:** Go, cobra, bubbletea v2, the existing test fixtures (`testrepo`, `withApp`, `testEnv`, `fakeSource`).

**Spec:** `docs/superpowers/specs/2026-12-08-hardening-wave-design.md` §Group 1, §Group 3.

## Global Constraints

- The rule for every writing command after a failed read-back (decided): **headlines yes, tree no**; what is reported is the task as it stood before the write plus what that write set.
- The read-back error text: `tasker: written, but the board could not be read back: <cause>`; `errors.Is` finds both `app.ErrReadBack` and the cause.
- TUI status bar ranking (Claude's call, in the spec): error > warning > notice; a notice after a warning from the same action is appended after it (`<warning> · <notice>`), never in its place.
- Error and warning texts start with `tasker: ` (the TUI strips it, as today).
- Suite: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`.
- Commit messages name tickets as `alias/id`; no commit step changes a ticket's status.

## Review Focus

1. **A move that pulls a parent back, where the pull-back's read-back fails** — the pulled parent is reported at its new status, the task is not reported as moved, and no tree is drawn. Test in Task 1 (`TestMovePullBackReadBackFailureReportsCopies`) and Task 2 (`TestMoveReadBackFailurePrintsNoTree`).
2. **`add` under a done parent whose final read-back fails** — both the new task and the pulled parent get a headline. Test in Task 2 (`TestAddReadBackFailurePrintsTheCreatedTask`).
3. **A warning from gc followed by a reclaimed-alias notice in one TUI create** — both are visible. Test in Task 3 (`TestNoticeIsAppendedAfterAWarning`).
4. **A heal whose only repair cancels out** (one repair adds a label another removes) — the commit body is just `tasker: heal`. Test in Task 4 (`TestHealBodyListsOnlyWrittenRepairs`).
5. **The TUI exits with an error** (e.g. the editor failed) — the unreadable warnings are still not printed again. Test in Task 5 (`TestNoUnreadableWarningsAfterTheTUI`, with the error case).

---

### Task 1: App returns what landed when the read-back fails (k3/df01c69, d3/d5d0ee5)

**Files:**
- Modify: `internal/app/app.go` (`reloadHook` doc), `internal/app/testhook.go` (`SetReloadForTest` doc), `internal/app/status.go` (`SetStatuses`, `applyChanges`, `pullBackUnder`), `internal/app/move.go` (`Move`, `MoveToCategory`), `internal/app/create.go` (`Create`), `internal/app/order.go` (`writeOrder`), `internal/app/edit.go`, `internal/app/delete.go`, `internal/app/category.go` (post-write reloads)
- Test: `internal/app/partial_test.go`

**Interfaces:**
- Produces:
  - `var ErrReadBack = errors.New("tasker: written, but the board could not be read back")`
  - `func (a *App) reloadAfterWrite() error` — `a.Reload` through `a.reloadHook` when set; a failure is `fmt.Errorf("%w: %w", ErrReadBack, err)`. Every reload that follows a write uses it (not `Open`'s, not `Heal`'s), so `SetReloadForTest` reaches them all.
  - `pullBackUnder(parentID string, under []*task.Task) ([]*task.Task, error)` — the pulled ancestors: read off the reloaded board, or `plannedTasks` copies of the changes that landed when the read-back failed (d3).
  - `Move` → `(true, pulled, err)` when the move's labels were written and only the final read-back failed; `MoveToCategory` → `(true, err)` likewise.
  - `Create` on a failed final read-back → `&Creation{Task: copy, Pulled: pulled}`, where copy is a `*task.Task` with the written `ID`, `Alias`, `Title`, `Description`, `ParentID`, `CatID` and `Status: task.StatusPending`; `ReclaimedFrom` is nil.
  - `writeOrder` on a failed read-back → copies of the placed tasks (`ParentID` set to `newParentID` for the reparented ones) followed by the pulled ones, with `ErrReadBack` (the write error wins when both happened).

- [ ] **Step 1: Write the failing tests** in `partial_test.go`, each with `a.SetReloadForTest(func(func() error) error { return errDiskFull })` set after the setup writes:
  - `TestMoveReadBackFailureReportsTheMove`: two root stories, move the second under the first → `moved == true`, `errors.Is(err, app.ErrReadBack)`, `errors.Is(err, errDiskFull)`.
  - `TestMovePullBackReadBackFailureReportsCopies`: a done parent, move an open story under it → `moved == false`, `pulled` holds the parent with `Status == task.StatusInProgress`, `errors.Is(err, app.ErrReadBack)`.
  - `TestCreateReadBackFailureReturnsACopy`: `Create("New", "", "", "")` → `c.Task.Title == "New"`, `c.Task.ID != ""`, `c.Task.Status == task.StatusPending`, `errors.Is(err, app.ErrReadBack)`.
  - `TestOrderReadBackFailureReturnsCopies`: three siblings, `Order(first, []string{third})` → the returned ids equal `[third]`.
  - `TestSetStatusesReloadFailureReturnsTheWrittenTasks` (exists): add `errors.Is(err, app.ErrReadBack)`.

- [ ] **Step 2: Run** `go test ./internal/app/ -run 'ReadBack|ReloadFailure'` — expected: FAIL (nil returns, no `ErrReadBack`).

- [ ] **Step 3: Implement** `ErrReadBack`, `reloadAfterWrite` and the returns above. `SetStatuses` drops its local hook wiring for `reloadAfterWrite`. Callers of `pullBackUnder` keep its tasks; after a successful final read-back they re-read them by id (`a.tasksByID`) so the statuses are fresh.

- [ ] **Step 4: Run** the Step 2 tests, then the suite — expected: PASS.

- [ ] **Step 5: Commit**
```bash
git add internal/app
git commit -m "app: report what landed when the board cannot be read back (k3/df01c69, d3/d5d0ee5)"
```

### Task 2: CLI headlines without the tree (p0/a59e17e, k3/df01c69, x8/72a5d11)

**Files:**
- Modify: `internal/cli/move.go` (`moveRun`), `internal/cli/new.go` (`createRun`), `internal/cli/order.go` (`orderRun`, `runOrderFront`), `internal/cli/status.go` (`statusRun`)
- Test: `internal/cli/partial_internal_test.go`

**Interfaces:**
- Consumes: Task 1's `app.ErrReadBack` and returns.
- Produces: `func readBackFailed(err error) bool` in `internal/cli` (`errors.Is(err, app.ErrReadBack)`) — the one test for "no tree".

- [ ] **Step 1: Write the failing tests** with `testEnv(dir, func(a *app.App) { a.SetReloadForTest(func(func() error) error { return errDiskFull }) })`:
  - `TestMoveReadBackFailurePrintsNoTree`: move a root story under another → output has `"Task "+render.Ref(story)` and no `"<<<"`; `errors.Is(err, errDiskFull)`.
  - `TestMoveReportsTheMoveWhenTheParentWriteFails` (p0): fail the write after the move's own label write with `SetWriteForTest` (as `doneChain` tests do) → the headline for the moved task is printed.
  - `TestAddReadBackFailurePrintsTheCreatedTask`: `runCreate(e, parent.ID, "Child", "", "", "added", false)` under a done parent → output has a line starting `"Task "` and ending `" added"`, and `"Task "+render.Ref(parent)+" pulled back"`; no `"<<<"`.
  - `TestOrderReadBackFailurePrintsNoTree`: `order` of two siblings → headline for the moved one, no `"<<<"`.
  - `TestStatusReloadFailureStillPrintsHeadlines` (exists): add no `"<<<"` (x8).

- [ ] **Step 2: Run** `go test ./internal/cli/ -run 'ReadBack|ParentWriteFails|ReloadFailure'` — expected: FAIL.

- [ ] **Step 3: Implement.** `moveRun` prints the headline whenever `moved` is true, before it looks at `merr` (p0). `createRun` skips `editCreated` on a read-back failure (the task cannot be found to edit). Each of the four commands prints its headlines as today, then, when `readBackFailed(err)`, prints `render.Headline(p, "pulled back", o)` for each pulled copy and skips `render.Context`.

- [ ] **Step 4: Run** the Step 2 tests, then the suite — expected: PASS.

- [ ] **Step 5: Commit**
```bash
git add internal/cli
git commit -m "cli: headlines without a tree when the board cannot be read back (p0/a59e17e, k3/df01c69, x8/72a5d11)"
```

### Task 3: TUI reports pulled-back tasks and ranks the status bar (j9/3a2d245, b7/931aa89)

**Files:**
- Modify: `internal/tui/create.go` (`finishCreate`), `internal/tui/marks.go` (`setStatus`), `internal/tui/status.go` (`setError`), `internal/tui/model.go` (the `msg` fields)
- Test: `internal/tui/command_test.go`, `internal/tui/fixtures_test.go` (`fakeSource.Create`)

**Interfaces:**
- Produces: `func (m *Model) setNotice(text string)` (dimmed; appended as `<current> · <text>` when the bar already holds a warning from this key press), `setStatus(text, warn)` stays for warnings, `setError(err)` replaces whatever is there. The rank lives in one field (`msgRank`: notice < warning < error); a lower rank never replaces a higher one.

- [ ] **Step 1: Write the failing tests.** `fakeSource.Create` returns `nil, nil, s.pulled, err` on a write error (as `app.Create` now does).
  - `TestFailedCreateReportsPulledBackAncestors` (j9): `src.pulled = []*task.Task{<idAB1>}`, `src.writeErr = errors.New("tasker: boom")`; create under `idAB1`'s child → `m.msg` contains `"boom"` and `"pulled back: "+render.HeaderRef(src.Board().Tasks[idAB1])`.
  - `TestNoticeIsAppendedAfterAWarning` (b7): `src.commandWarning = "w"`, `src.reclaimedFrom` set; create → `m.msg == "w · alias nw1 reclaimed from closed " + render.Ref(src.reclaimedFrom)`.
  - `TestErrorWinsOverWarning` (exists) keeps passing.

- [ ] **Step 2: Run** `go test ./internal/tui/ -run 'FailedCreate|NoticeIsAppended|ErrorWins'` — expected: FAIL.

- [ ] **Step 3: Implement.** `finishCreate` on error: `setError(err)`, then, when `pulled` is not empty, append `" · pulled back: "` and the pulled tasks' `render.HeaderRef`s joined by `", "`. The reclaimed-alias message goes through `setNotice`. The key handler that clears `m.msg` also resets the rank.

- [ ] **Step 4: Run** the Step 2 tests, then `go test ./internal/tui/` — expected: PASS.

- [ ] **Step 5: Commit**
```bash
git add internal/tui
git commit -m "tui: report ancestors a failed create pulled back; a notice never hides a warning (j9/3a2d245, b7/931aa89)"
```

### Task 4: Command and heal fixes (c0/6bdf6f8, n3/f4b9027, q3/fe3cfb7)

**Files:**
- Modify: `internal/app/command.go` (`Command`), `internal/app/heal.go` (`Heal`), `internal/render/summary.go` (`Message`)
- Test: `internal/app/command_test.go`, `internal/app/heal_test.go`, `internal/render/summary_test.go`

**Interfaces:**
- Produces:
  - `func netRepairs(repairs []task.Repair) []task.Repair` in `heal.go` — the per-task combination `Heal` does today (labels a task both adds and removes stay held), dropping a task whose result writes nothing (no Add, no Remove, no Close, no Reopen). `Heal` writes and returns exactly these.
  - `Summary.Message()` returns `""` when `Verb == ""`; `Command` squashes only when `ferr == nil && message != ""` — an empty summary leaves the writes as separate commits.

- [ ] **Step 1: Write the failing tests**
  - `TestPanicInsideCommandClosesTheScope` (c0): `fn` panics; `recover` in the test; a second `a.Command` returns no `ErrCommandOpen` and its write lands.
  - `TestHealBodyListsOnlyWrittenRepairs` (n3): a board whose repairs for one task cancel (one Add `x`, one Remove `x` and nothing else) next to a real repair of another task → the heal commit's body (`git log -1 --format=%b refs/tasker/data` on board, the task's last commit message on the old storage; use the existing heal-commit helper in `heal_test.go` if one exists) names only the second task. If such a board cannot be built through `testrepo`, test `netRepairs` directly with those two repairs and assert one comes back.
  - `TestEmptyVerbHasNoMessage` (q3): `render.Summary{Named: ...}.Message() == ""`.
  - `TestCommandWithAnEmptySummaryDoesNotSquash` (q3): `fn` writes twice and returns `render.Summary{}` → `testrepo.WriteCount` grows by 2 for the task and no commit message starts with `"tasker:  "`.

- [ ] **Step 2: Run** `go test ./internal/app/ ./internal/render/ -run 'Panic|HealBody|NetRepairs|EmptyVerb|EmptySummary'` — expected: FAIL.

- [ ] **Step 3: Implement.** `Command` ends each scope in a `defer` that calls `End("", false)` when the scope is still open (a panic), then re-panics; the normal path is unchanged. `Heal` uses `netRepairs`.

- [ ] **Step 4: Run** the Step 2 tests, then the suite — expected: PASS.

- [ ] **Step 5: Commit**
```bash
git add internal/app internal/render
git commit -m "app: close the scope on panic, heal body lists written repairs, empty summary is no message (c0/6bdf6f8, n3/f4b9027, q3/fe3cfb7)"
```

### Task 5: Unreadable texts and warnings (n1/3f9c712, r1/0d68df5)

**Files:**
- Modify: `internal/task/unreadable.go`, `internal/task/resolve.go` (`Candidates`), `internal/render/unreadable.go`, `internal/cli/root.go` (`env`, `warnUnreadable`), `internal/cli/tui.go` (`runTUI`)
- Test: `internal/task/unreadable_test.go`, `internal/render/unreadable_test.go`, `internal/cli/unreadable_test.go` (internal test file if `env` fields are needed: `internal/cli/partial_internal_test.go` style)

**Interfaces:**
- Produces:
  - `func (u *Unreadable) Text() string` — `"needs a newer tasker"` or `"cannot be read"`; used by `UnreadableError.Error` and `AmbiguousError.Candidates`.
  - `func unreadableCounts(b *task.Board) (newer int, damaged []*task.Task)` and `func newerLine(n int) string` (`"1 task needs a newer tasker"` / `"%d tasks need a newer tasker"`, `""` for 0) in `render/unreadable.go`, used by both `UnreadableWarnings` and `UnreadableStatus`.
  - `env.tuiRan bool`, set by `runTUI` once `openWatching` succeeded; `warnUnreadable` returns early when it is set.

- [ ] **Step 1: Write the failing tests**
  - `TestUnreadableText`: `(&task.Unreadable{Newer: true}).Text() == "needs a newer tasker"`, `(&task.Unreadable{}).Text() == "cannot be read"`.
  - `TestNoUnreadableWarningsAfterTheTUI` (r1, internal): an `env` whose `opened` board has a stub and `tuiRan = true` → `warnUnreadable` prints nothing; the same with `runTUI` having returned an error.
  - Existing `render` and `task` tests of the texts keep passing unchanged (the refactor changes no output).

- [ ] **Step 2: Run** `go test ./internal/task/ ./internal/cli/ -run 'UnreadableText|AfterTheTUI'` — expected: FAIL (no `Text`, no field).

- [ ] **Step 3: Implement** `Text`, the two render helpers and the flag; delete the duplicated wording.

- [ ] **Step 4: Run** the suite — expected: PASS.

- [ ] **Step 5: Commit**
```bash
git add internal/task internal/render internal/cli
git commit -m "unreadable: one stub text, one count; no warnings after the TUI (n1/3f9c712, r1/0d68df5)"
```

### Task 6: gitbug test fixes (o4/de845ed, h3/25ca3ab)

**Files:**
- Modify: `internal/gitbug/repo.go` (`OpenWatching`), `internal/gitbug/process_test.go`
- Test: `internal/gitbug/changes_test.go` (internal, `package gitbug`)

**Interfaces:**
- Produces: `func openWatching(dir string, source func(gitDir string) repository.ChangeSource) (*Repo, error)` — the body of `OpenWatching` today (`open` plus the `changed`/`observer` wiring); `OpenWatching(dir, poll)` calls it with `repository.NewAutoSource(gitDir, poll)`. `open`'s board branch keeps wrapping what `source` returns with `withBackstop`.

- [ ] **Step 1: Write the failing tests**
  - `TestBoardWatcherHasABackstop` (o4, board repo via `newBoardRepo(t)`): `openWatching` with a source whose `Subscribe` returns a channel that never sends, and `backstopPeriod` set to 50ms for the test (restored by `t.Cleanup`) → after a task is created through a second `Open` of the same dir, `<-r.Changed()` arrives within 2s.
  - In `process_test.go` (h3): for each helper's squash commit `f[0]`, `git rev-list --first-parent refs/tasker/data` contains it; when the second helper fails to start, the first is killed before `t.Fatalf`; the poll interval is `const helperPoll = time.Millisecond` used by `waitForGo`.

- [ ] **Step 2: Run** `go test ./internal/gitbug/ -run 'Backstop|Process'` — expected: `TestBoardWatcherHasABackstop` fails to build (no `openWatching`).

- [ ] **Step 3: Implement** the `openWatching` extraction; no behaviour change.

- [ ] **Step 4: Run** `go test ./internal/gitbug/ && TASKER_TEST_STORAGE=board go test ./internal/gitbug/` — expected: PASS. Then break the wiring locally (drop `withBackstop`) and check `TestBoardWatcherHasABackstop` fails; restore.

- [ ] **Step 5: Commit**
```bash
git add internal/gitbug
git commit -m "gitbug: test the backstop wiring; two-process test checks the chain and gives up early (o4/de845ed, h3/25ca3ab)"
```

### Task 7: S3 test gaps (v7/bb27046)

**Files:**
- Test: `internal/task/*_test.go` (FiledUnder), `internal/app/unreadable_test.go`, `internal/cli/unreadable_test.go`, `internal/render/unreadable_test.go`, `internal/render/expand_internal_test.go` (new, `package render`, for expandCount)

Test-only; every item is one test or one assertion:

- [ ] **Step 1: Add the tests**
  - `TestFiledUnderOrdersSeveralStoriesUnderOneStub` and `TestFiledUnderSortsSeveralStubs` (task): the stories in `Ord` order under each stub; the stubs by id.
  - `TestSiblingsOfAStubCanBeReordered` (app, line ~180): the children are already `[k2, k]`, so `OrderFront` a child that is not first and assert the new order read off the board.
  - `TestDamagedTaskWarnsByName` (cli, line ~69): the warning line ends with `": " + <the load error>`, not only the name.
  - `TestEveryCommandWarnsOnce` (cli, line ~56): replace `_ = out` with an assertion on `out` (the command's own output is present once).
  - The S3 e2e heal step (from commit `16d6b06`, `internal/app/unreadable_test.go`): assert the heal wrote a commit (its message starts with `tasker: heal`).
  - `TestContextOfASubtaskOfAFiledStory` (render): `render.Context` for a subtask of a story filed under a stub draws the stub, the story and the subtask.
  - `TestExpandCountUnderAStub` (render, internal): `expandCount` for a stub with two filed stories, one of them hidden by the filter → 1 (a value the filter decides, not the total).
  - `TestStubRowDimmedInColor` (render): with `Options{Color: true}`, the `?? <id7>` row carries the done style's escape sequence.

- [ ] **Step 2: Run** the suite — expected: PASS (these pin existing behaviour; a failure is a bug to report, not to paper over).

- [ ] **Step 3: Commit**
```bash
git add internal
git commit -m "test: close the S3 test gaps (v7/bb27046)"
```

### Task 8: Spec wording (r6/0e598db, t4/dfcac55)

**Files:**
- Modify: `docs/superpowers/specs/2026-12-07-board-storage-s3-design.md` §Showing them, `docs/superpowers/specs/2026-12-04-board-storage-design.md` §S2 gc paragraph

- [ ] **Step 1:** In the S3 spec, drop "delete" from the TUI's refused group actions and say that only CLI `cat rm` deletes, refused through `ResolveCategory`.
- [ ] **Step 2:** Rewrap the two overlong lines of the S2 gc paragraph to the file's line width; no word changes.
- [ ] **Step 3: Commit**
```bash
git add docs/superpowers/specs
git commit -m "docs: S3 spec names only cat rm as refused delete; rewrap the S2 gc paragraph (r6/0e598db, t4/dfcac55)"
```
