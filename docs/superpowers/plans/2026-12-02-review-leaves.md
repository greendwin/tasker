# Review Is For Leaves — Pre-merge Wave Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Only a task without subtasks goes to review, a parent found in review is healed, and the quick-wave review findings plus h8/d9 are fixed before `prototype-quick-wave` merges.

**Architecture:** The refusal lives in `app.plan()` beside the close refusal, so CLI `review` refuses whole through `CheckStatus`; the TUI checks the board itself before its batch write. The repair is a `NewBoard` pass in `internal/task`, written back by the existing `Heal`. The rest are local fixes in cli, tui, editor.

**Tech Stack:** Go, cobra, bubbletea v2, git-bug v0.12.0.

**Spec:** docs/superpowers/specs/2026-12-02-review-leaves-design.md

**Board:** story t9; tickets p4, i7, u4, l5, p5, d1, d6, h8, d9 are its subtasks. Commit messages name the alias. Leave tickets as they are when a task is finished — no `tasker done` and no `review` from the executor; finalize-plan sets review.

## Global Constraints

- Refusal text: `tasker: <alias> has subtasks; only a task without subtasks goes to review` (TUI: same text without `tasker: `, warn style).
- "Has subtasks" means any child at all, closed ones included (`len(b.Children[id]) > 0`).
- A pending parent stays pending when a child starts (unchanged).
- Run the board with `go run ./cmd/tasker`, never `tasker` from PATH. Must stay Windows-compatible (no shell, no path assumptions).
- Full suite: `go test ./...` green after every task.

## Review Focus

1. A task moved or added under an in-review leaf makes that leaf a parent in review → the next read heals it to in progress (Task 1 test `TestAddingUnderAnInReviewLeafHealsIt`).
2. A parent in review whose children are all closed heals to done, not in progress (Task 1 board test).
3. `review a1 p1` where p1 is a parent writes nothing, a1 included (Task 1 CLI test).
4. A TUI marked batch of a leaf and a parent under `r` writes nothing (Task 2 test).
5. `done --rev` on a board where a raw parent is in review over in-review leaves still finishes everything (existing 3b7b90d test must stay green after the `forced` path is removed).

---

### Task 1: review refuses a parent; heal repairs a parent in review (p4)

**Files:**
- Modify: `internal/app/status.go` (`plan`), `internal/task/board.go` (`NewBoard` pass), `internal/cli/status.go` (remove `forced`/`allIn`)
- Test: `internal/app/status_test.go`, `internal/task/board_test.go`, `internal/cli/status_test.go` (or the file holding the review/done CLI tests)

**Interfaces:**
- Produces: `app.ReviewParentError{Task *task.Task}` with `Error() = "tasker: <alias> has subtasks; only a task without subtasks goes to review"` (alias via existing `refOf`); `task.healReviewParents(b *Board)` (unexported pass).

- [ ] **Step 1: Write failing tests**
  - `TestReviewRefusesATaskWithSubtasks` (app): story S with pending child C; `CheckStatus(S, InReview, false)` and `SetStatus(...)` return `*app.ReviewParentError`; S still pending. Also refused with `force=true`, and with C cancelled (any child counts).
  - `TestReviewAcceptsALeaf` (app): `SetStatus(C, InReview)` succeeds.
  - `TestAParentInReviewIsRepaired` (task): snapshots P `t:status:in-review` with open child C → `P.Status == StatusInProgress`, one repair for P with `Add: [t:status:in-progress]`, `Remove: [t:status:in-review]`.
  - `TestAParentInReviewOverClosedChildrenIsRepairedToDone` (task): P in review, C closed → `P.Status == StatusDone`, repair `Remove: [t:status:in-review]`, `Close: true`.
  - `TestAddingUnderAnInReviewLeafHealsIt` (app): leaf L set to review, `Create("X", L)`, reload → L is in progress.
  - CLI `TestReviewOnAParentRefusesTheWholeRun`: `review <leaf> <parent>` exits 1, stderr has the refusal text, the leaf is not in review.

- [ ] **Step 2: Run** `go test ./internal/app ./internal/task ./internal/cli` — Expected: the new tests FAIL.

- [ ] **Step 3: Implement**
  - In `plan()`, before the `t.Status == s` early return: `if s == task.StatusInReview && len(a.board.Children[t.ID]) > 0 { return nil, &ReviewParentError{Task: t} }`.
  - In `NewBoard`, after `nestAndSort`, call `healReviewParents(b)`: for each id in sorted order with children and `Status == StatusInReview`, set the status (done if `allChildrenClosed`-equivalent over `b.Children`, else in progress) and append the Repair above. Message: `task <id>: a parent cannot be in review, set to in-progress` / `... set to done`.
  - In `runStatus` remove `forced` and `allIn`; `SetStatus(id, v.target, force)`.

- [ ] **Step 4: Run** `go test ./...` — Expected: PASS, including the existing `done --rev` test from 3b7b90d (Review Focus 5). If it fails, the repair is not applied in memory before `inReview` reads the board — fix there, not by restoring `forced`.

- [ ] **Step 5: Commit** `feat: review is for leaves; heal moves a parent out of review (p4)`

### Task 2: TUI review key refuses a parent (p4)

**Files:** Modify `internal/tui/status.go` (`applyStatus`); Test `internal/tui/status_test.go`

- [ ] **Step 1: Failing test** `TestReviewKeyRefusesAParent`: standard board, cursor on ab1 (has subtasks), `send(m, "r")` → `wantCalls(t, src)` (none), `m.msg == "ab1 has subtasks; only a task without subtasks goes to review"`, `m.msgWarn`. Second case: mark ad7 and ab1, `r` → no calls, marks kept.
- [ ] **Step 2: Run** `go test ./internal/tui -run TestReviewKey` — FAIL.
- [ ] **Step 3: Implement** in `applyStatus`: when `s == task.StatusInReview`, the first target with `len(b.Children[t.ID]) > 0` sets that message (warn) and returns before any write.
- [ ] **Step 4: Run** `go test ./...` — PASS.
- [ ] **Step 5: Commit** `feat: TUI review key refuses a task with subtasks (p4)`

### Task 3: TUI cursor keeps its own task after a batch move (i7)

**Files:** Modify `internal/tui/move.go` (`setCategory`, `reparent`, `follow`); Test `internal/tui/move_test.go`

- [ ] **Step 1: Failing test** `TestFollowKeepsTheCursorsOwnTaskInABatch`: board where ab1 and zz1 both end in tooling (copy `movedToTooling`, also set zz1 `cat: "tooling", ord: "e"`); mark ab1, cursor on zz1, mark it, `#`, ctrl+u, `tooling`, enter → `m.cursorLine().TaskID == idZZ1`.
- [ ] **Step 2: Run** — FAIL (cursor on ab1).
- [ ] **Step 3: Implement** `follow(ids []string, cur string)`: callers capture `cur := m.cursorLine().TaskID` at the top of the submit func, before `writeBatch`.
- [ ] **Step 4: Run** `go test ./internal/tui` — PASS (existing follow tests included).
- [ ] **Step 5: Commit** `fix: TUI cursor stays on its own task after a batch move (i7)`

### Task 4: category actions on (uncategorized) explain themselves (h8)

**Files:** Modify `internal/tui/categories.go` (`renameCategory`, `reorderCategory`); Test `internal/tui/categories_test.go`

- [ ] **Step 1: Failing test** `TestCategoryActionsOnUncategorizedSayWhy`: cursor on the `(uncategorized)` header (`cursorTo(t, m, "", "")`); `e` → no prompt (`m.mode == modeNormal`), `m.msg == "(uncategorized) is not a category"`, warn; same for `J` and `K`, with no calls.
- [ ] **Step 2: Run** — FAIL (empty msg).
- [ ] **Step 3: Implement**: in both functions, when the cursor's header has `l.Cat == ""`, `m.setStatus("(uncategorized) is not a category", true)` and return. Keep the silent no-op at an edge for real categories.
- [ ] **Step 4: Run** `go test ./internal/tui` — PASS.
- [ ] **Step 5: Commit** `fix: TUI says why category actions skip (uncategorized) (h8)`

### Task 5: pgup/pgdn step by display rows (d9)

**Files:** Modify `internal/tui/model.go`; Test `internal/tui/tree_test.go`

- [ ] **Step 1: Failing test** `TestPageKeysStepByScreenRows`: standard board, `sized(..., 80, 5)` (tree height 4), cursor at line 0; `pgdown` → `m.displayRow(m.cursor) == 4` or the next line row after it when row 4 is blank; then `pgup` → cursor back on line 0. Build the expectation from `m.displayRows()` in the test, not from hard-coded line indices.
- [ ] **Step 2: Run** — FAIL.
- [ ] **Step 3: Implement** `lineAtRow(r int, down bool) int` in `model.go`: clamp r to the display rows; a blank row (-1) resolves to the next line when `down`, the previous one otherwise. pgup/pgdown call `m.moveTo(m.lineAtRow(m.displayRow(m.cursor) ∓ max(th,1), down))`.
- [ ] **Step 4: Run** `go test ./internal/tui` — PASS.
- [ ] **Step 5: Commit** `fix: TUI pgup/pgdn step by screen rows (d9)`

### Task 6: move --delete headlines and grammar (u4, l5)

**Files:** Modify `internal/cli/move.go` (`runDelete`), `internal/app/delete.go` (`deleteNeedsForce.Error`); Test `internal/cli/move_delete_test.go` (or where delete CLI tests live), `internal/app/delete_test.go`

- [ ] **Step 1: Failing tests**
  - `TestDeleteNamesAChildRemovedWithItsParent`: story S with child C; `move --delete --force S C` → stdout has a `deleted` headline for S and one for C, S's first.
  - `TestDeleteRefusalCountsOneSubtask` (app): story with one child, `CheckDelete(story, false)` error text contains `has 1 subtask;`; with two children `has 2 subtasks;`.
- [ ] **Step 2: Run** — FAIL.
- [ ] **Step 3: Implement**: `runDelete` keeps the named tasks' snapshots taken before the first write; after each `a.Delete` (also when it errors) it adds the returned ids to a `gone` set and prints, in named order, a headline for every named task now gone and not yet printed. Pluralise with `n == 1`.
- [ ] **Step 4: Run** `go test ./...` — PASS.
- [ ] **Step 5: Commit** `fix: move --delete reports every removed named task; subtask grammar (u4, l5)`

### Task 7: reset --force headline on a pending task (p5)

**Files:** Modify `internal/cli/status.go` (`runStatus`); Test the CLI status/reset test file

- [ ] **Step 1: Failing test** `TestResetForceOnAPendingTaskSaysTheSubtasksWereReset`: pending story S with done child C; `reset --force S` → stdout headline reads `subtasks reset to pending`, not `was already pending`.
- [ ] **Step 2: Run** — FAIL.
- [ ] **Step 3: Implement**: after `SetStatus`, `if before.Status == v.target && len(touched) > 0 { action = "subtasks " + v.changed }`.
- [ ] **Step 4: Run** `go test ./...` — PASS.
- [ ] **Step 5: Commit** `fix: reset --force on a pending task says its subtasks were reset (p5)`

### Task 8: done usage line (d6)

**Files:** Modify `internal/cli/status.go` (`newStatusCmds`); Test `internal/cli/status_test.go`

- [ ] **Step 1: Failing test** `TestDoneUsageShowsRefsOptional`: `done --help` stdout contains `done [<ref>...] [--rev]`; `review --help` still contains `review <ref>...`.
- [ ] **Step 2–4:** run (FAIL), set `Use` to `v.name + " [<ref>...] [--rev]"` when `v.rev`, run `go test ./...` (PASS).
- [ ] **Step 5: Commit** `fix: done --help shows <ref> as optional with --rev (d6)`

### Task 9: indented '#' line is not a title (d1)

**Files:** Modify `internal/editor/editor.go` (`ParseTaskText`); Test `internal/editor/editor_test.go`

- [ ] **Step 1: Failing test** `TestAnIndentedHashLineIsNotATitle`: `ParseTaskText("    #include <x>\nbody")` → `hasTitle == false`, desc unchanged; `ParseTaskText("# T\n\nbody")` still `("T", true, "body")`; `"#T"` still a title.
- [ ] **Step 2–4:** run (FAIL); check `#`/`##` on the untrimmed line (trim only trailing whitespace, e.g. `\r`, for Windows editors); run `go test ./...` (PASS).
- [ ] **Step 5: Commit** `fix: an indented '#' first line is not a title (d1)`

### Task 10: README

- [ ] Update README rows for `review` (leaf-only) and `done` usage; commit with Task 1's alias: `docs: review is for leaves (p4)`.
