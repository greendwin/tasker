# Storage tidy wave Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close the small settled follow-ups left by S2, S3 and the hardening wave.

**Architecture:** Independent small changes, grouped by area into five tasks; no behaviour change on success paths.

**Tech Stack:** Go, cobra, bubbletea TUI, git-bug v0.12.0.

**Spec:** `docs/superpowers/specs/2026-12-09-storage-tidy-wave-design.md`

## Global Constraints

- Suite: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`.
- Error values start with `tasker: `; `Run` output stays byte-identical.
- Name tasks as `alias/id` in commit messages; commit steps never change a ticket's status.
- Doc lines wrap at the file's own width (board storage spec: 93 columns).

## Review Focus

1. A TUI start that fails after opening the board (no terminal mid-run, init error): the unreadable warnings still print once — Task 1 test `TestTUIStartFailureStillWarns`.
2. A command whose heal reports a repair that nets to nothing: still one board commit — Task 2 test `TestHealNoopRepairKeepsSquash`.
3. `move --delete` of two stories where the second fails part-way: the second story is drawn with what is left — Task 2 test `TestMoveDeleteFailedStoryIsDrawn`.
4. `ReadCommit` on a blob or tag hash after the probe reorder: still `ErrNotFound`, no extra reads — Task 3 (existing g5 tests stay green).
5. None further: the rest are tests and comments.

---

### Task 1: Error prefixes and TUI start (f9/600f0e6, v8/08954a2)

**Files:** Modify `internal/cli/tui.go`, `internal/task/unreadable.go`, `internal/tui` (Run's start signal); Test `internal/cli/tui_test.go`, `internal/task/unreadable_test.go`.

**Interfaces:** Produces `tui.Options.Started func()` — called once after the first frame is drawn; `runTUI` sets `e.tuiRan = true` inside it.

- [ ] **Step 1: Write the failing tests**: `TestUnreadableErrorText` expects `tasker: 1a2b3c4 needs a newer tasker`; `TestTUINeedsATerminalError` expects `runTUI`'s error `Error()` == `tasker: tui needs a terminal`; `TestTUIStartFailureStillWarns` (a board with a newer entity; `tui.Run` replaced through a test variable `runTUIProgram` returning an error before `Started`) — stderr holds the unreadable warning once.
- [ ] **Step 2: Run** `go test ./internal/cli ./internal/task -run 'Unreadable|TUI'` — Expected: FAIL.
- [ ] **Step 3: Implement** the prefixes (and fix `Error()`-comparing tests that now see the prefix; strip with `strings.TrimPrefix` where the TUI shows them inline), `Options.Started`, and the `runTUIProgram` variable.
- [ ] **Step 4: Run** the suite under both storages — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "cli, task: tasker: prefix on every error; warnings survive a failed TUI start (f9/600f0e6, v8/08954a2)"`

### Task 2: Heal squash and move --delete context (w6/bab6ab7, d8/3628b83)

**Files:** Modify `internal/app/heal.go:43-60`, `internal/cli/delete.go` (or wherever `runDelete` builds the context set); Test `internal/app/heal_test.go`, `internal/cli/delete_test.go`.

- [ ] **Step 1: Write the failing tests**: `TestHealNoopRepairKeepsSquash` (board only; a board whose `Repairs` holds a repair `netRepairs` drops — build it as the existing netRepairs tests do — run a command → exactly one new board commit); `TestMoveDeleteFailedStoryIsDrawn` (two stories, the second's removal fails through the existing failure seam after its subtasks went → output draws the second story with its remaining subtasks).
- [ ] **Step 2: Run** `go test ./internal/app ./internal/cli -run 'NoopRepair|FailedStoryIsDrawn'` and with `TASKER_TEST_STORAGE=board` — Expected: FAIL.
- [ ] **Step 3: Implement**: `Heal` calls `a.repo.Unsquashable()` only after `netRepairs`, and only when a repair or conversion is written; the failed named task joins the context set in `runDelete`.
- [ ] **Step 4: Run** the suite under both storages — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "app, cli: heal stays squashable when nothing is written; a failed delete draws its story (w6/bab6ab7, d8/3628b83)"`

### Task 3: gitbug tidy-ups and test gaps (z7/b39fd47, k1/dd35d2f)

**Files:** Modify `internal/gitbug/{open,config,gc,clocks,storage,boardtree}.go` and their tests, as the two tickets list.

- [ ] **Step 1: Write the new tests from k1**: safe.directory read from a worktree; gc.auto from worktree config; `refs/tasker/data` pointing at a missing object fails Open with the ref named; `TestBoardWatcherHasABackstop` asserts the wrapped source. Fix the listed helpers (`newWorktree` arg order, one config-append helper, `clocksDir` via `--git-common-dir`, comment in `TestBareRepoReadsItsConfig`, firstParent empty key).
- [ ] **Step 2: Run** `go test ./internal/gitbug` — Expected: new tests PASS or FAIL only where a gap is a real bug (fix it in Step 3).
- [ ] **Step 3: Apply z7**: configDir made absolute once in `open`; `gitOut` calls `gitRaw`; gc.auto clamped to `math.MaxInt32` before `int`; drop the redundant `len(commit.Parents) > 0`; fold a skipped entity's readable head edit time into bugs-edit (or a comment saying why not — builder's call); `ReadCommit` checks the object type before `ReadData`; `validHash` comment "SHA-1 only; SHA-256 repositories are refused at open"; `configRoot` comment on the `.git` file's `gitdir:` line.
- [ ] **Step 4: Run** `go test ./internal/gitbug && TASKER_TEST_STORAGE=board go test ./internal/gitbug` — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "gitbug: tidy-ups and test gaps from the storage hardening plan (z7/b39fd47, k1/dd35d2f)"`

### Task 4: CLI and TUI command test nits (b9/a577e4f, d4/cfa751b)

**Files:** Modify `internal/cli/*_test.go`, `internal/tui/command_test.go` and the touched TUI action files.

- [ ] **Step 1: Add** a board-commit subject test for each writing command lacking one (`new`, `add`, `edit`, `move`, `order`, `cat new|rename|rm|order`, each status verb), table-driven, board only, asserting the exact subject `render.Summary` produces.
- [ ] **Step 2: Rename** the misnamed NoCommand test to what it checks; reword the warning test's failure message; move the named-task dedupe into `render.Summary` if it reads simpler there, else comment it where it is.
- [ ] **Step 3: Sweep** `internal/tui/command_test.go` and the action files: comments match the code; each test name says what it asserts.
- [ ] **Step 4: Run** the suite under both storages — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "test: board commit subjects per command; TUI command test sweep (b9/a577e4f, d4/cfa751b)"`

### Task 5: Spec wording and the S3 spec move (v5/99a812d)

**Files:** Modify `docs/superpowers/specs/2026-12-07-board-storage-s3-design.md` (Delete bullet), `docs/superpowers/specs/2026-12-04-board-storage-design.md` (overlong lines); move the S3 spec to `docs/superpowers/specs/done/`.

- [ ] **Step 1: Edit** the Delete bullet: the refusal text comes from `UnreadableError`; rewrap board spec lines over 93 columns (Board commit metadata paragraph, change-watching backstop line).
- [ ] **Step 2: Move** `git mv docs/superpowers/specs/2026-12-07-board-storage-s3-design.md docs/superpowers/specs/done/`.
- [ ] **Step 3: Check** `git grep -n "specs/2026-12-07-board-storage-s3"` — Expected: no path that the move broke (references by file name stay valid).
- [ ] **Step 4: Commit** `git commit -m "docs: S3 spec wording; board spec rewrap; S3 spec to done/ (v5/99a812d)"`
