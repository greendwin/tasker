# Parent back to review Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A parent that rework pulled back out of review returns to review once its last open subtask is finished, instead of staying in progress for good.

**Architecture:** `planStatuses` in `internal/app/status.go` gets one more kind of planned change beside pull-backs and raises: returns. They are planned from the task's recorded previous status (`Task.PrevStatus`), so nothing new is stored. The CLI, MCP and TUI commit summaries share one helper that names a returned parent apart from what the verb did.

**Tech Stack:** Go.

**Spec:** none; agreed with the user on 2026-12-25 for story k0/c08b675. It amends `2026-12-06-status-rule-design.md`, which stays as the record of the earlier decision.

## The rule

When `review`, `done` or `cancel` moves a task ahead, each ancestor, nearest first, returns to in-review when all of these hold:

- it is in progress;
- its previous status was in-review, done or cancelled;
- nothing beneath it is open once the command is written.

An ancestor already in review or closed is passed over; the walk stops at the first open one that does not return.

## Global Constraints

- A parent never closes by itself, whatever its previous status: it returns to in-review only.
- A parent that was never in review or closed is never moved ahead.
- Only `review`, `done` and `cancel` return a parent; moving or deleting the last open subtask does not.
- Every state in between keeps the status rule: returns are written after the work beneath them.

## Review Focus

- A sibling that is still open keeps the parent in progress.
- The walk ends at an unreadable parent. An unreadable subtask cannot be counted: its parent is unreadable too, so the board shows it as a root.
- A command that lowers a task (`review` on a done one) returns nothing through that task.
- `done` that returns a parent must not report that parent as finished.

---

### Task 1: Return a pulled-back parent to review

**Files:**
- Modify: `internal/app/status.go` (`planStatuses`, new `returns`, the `SetStatuses` comment)
- Modify: `internal/render/summary.go`, `internal/cli/status.go`, `internal/mcpserver/write.go`, `internal/tui/status.go`
- Modify: `README.md`, `CHANGELOG.md`, `internal/cli/root.go`, `internal/cli/status.go` (help), `skills/finalize-plan/SKILL.md`
- Test: `internal/app/returns_test.go`, `internal/render/summary_test.go`, `internal/cli/status_test.go`

**Interfaces:**
- Produces: `func (a *App) returns(moved []change, after map[string]task.Status, status func(*task.Task) task.Status) []change`
- Produces: `func render.AlsoGroups(target task.Status, changed string, also []*task.Task) []render.SummaryGroup`: tasks at in-review under a closing `target` go in the group `back in review`, the rest in `also <changed>`; empty groups are left out.

- [x] **Step 1: Write the failing tests** in `internal/app/returns_test.go`, over `seedTree` (story > parent > first, second):
  - review all, `start first`, `review first`: `SetStatuses` returns first, parent, story in that order, all in review.
  - the same with `done first`: parent and story in review, not done.
  - done all, `start first`, `done first`: parent and story in review.
  - review all, start both, `review first`: only first changes.
  - review only the subtasks and the parent, with the story in progress and never reviewed: rework returns the parent and leaves the story.
  - an unreadable parent stops the walk: the story above it stays in progress.
- [x] **Step 2: Run** `go test ./internal/app -run Return`. Expected: FAIL, the parents stay in progress.
- [x] **Step 3: Implement `returns`** and call it in `planStatuses` when `s.Rank() > 0`, with the targets that were not lowered, appending to `ahead`.
- [x] **Step 4: Run** `go test ./internal/app`. Expected: PASS, `TestFinishingTheLastSubtaskLeavesTheParentsOpen` included.
- [x] **Step 5: Test and implement `render.AlsoGroups`**, use it in the three summaries, and give the CLI's read-back headline `back in review` for a returned ancestor.
- [x] **Step 6: Update the docs**: README's status rule, help texts, CHANGELOG, and one line in finalize-plan.
- [x] **Step 7: Run** `go vet ./... && go test ./...`. Expected: PASS.
- [x] **Step 8: Commit** `status: a parent pulled back by rework returns to review (k0/c08b675)`.
