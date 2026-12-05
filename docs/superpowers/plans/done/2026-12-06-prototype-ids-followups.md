# Prototype ids follow-ups Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close the four review follow-ups: a sync spec pointer, two pinning tests, and a note on n6/8014e66.

**Architecture:** Two regression tests over behaviour that already works (TUI header wrap, CLI `alias/id` refs), a docs edit, and a board edit. No production code changes.

**Tech Stack:** Go, bubbletea TUI tests (`internal/tui`), CLI tests (`internal/cli`).

**Spec:** `docs/superpowers/specs/2026-12-06-prototype-ids-followups-design.md`

## Global Constraints

- Lasting text names tasks as `alias/id` (CLAUDE.md §Naming tasks).
- Plans never change a ticket's status in a commit step (g1/7cdc779); m2/851e711 and the tickets go to review through finalize-plan.
- Tests: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`.

## Review Focus

- Both tests pin behaviour that already passes, so they cannot fail first. Each task proves its test can fail by temporarily breaking the code it guards, watching it fail, then reverting.
- None of the remaining input classes are new: `Resolve` on `alias/id` is unit-tested (s6/9bb0c85).

---

### Task 1: Sync spec points at the hidden-ref decision (s2/d5a7cae)

**Files:**
- Modify: `docs/superpowers/specs/2026-12-04-task-storage-and-sync-design.md` (§Intent around lines 25-28, §Goals lines 51-52)

- [ ] **Step 1:** Directly after the §Intent paragraph ending "labelled `origin/tasker/board`, and nothing else.", add a blockquote: superseded by z9/c5e15ca; on a remote the board is the hidden ref `refs/tasker/data`, tracked at `refs/tasker/remotes/<remote>/data` and updated only by `tasker sync` (`2026-12-04-board-storage-design.md` §S4). Use the same `> **Superseded …**` style as the note at §The board branch.
- [ ] **Step 2:** Append to the §Goals "One ref per place" bullet: "(superseded: see the note in §Intent)".
- [ ] **Step 3:** `grep -n "tasker/board" docs/superpowers/specs/2026-12-04-task-storage-and-sync-design.md`. Expected: every hit is in the old text, and the §Intent and §Goals hits each have a superseded note.
- [ ] **Step 4: Commit:** `docs: sync spec intro points at the hidden remote board ref (s2/d5a7cae)`

### Task 2: TUI header token survives a narrow panel (p9/f8a1f25)

**Files:**
- Test: `internal/tui/detail_test.go`

- [ ] **Step 1: Write the test** `TestPanelHeaderTokenIsNotSplitInANarrowWindow`, table over window widths `{14, 20, 59, 60}`. Widths below `minSplitWidth` (60) give a full-width panel; 60 gives a split with a 24-column panel. For each width: `sized(New(source(board(t, standardSpecs()...)), Options{}), w, 20)`, `cursorTo(t, m, idAD7, "")`, `send(m, "tab")`, then check that the first line of `panelText(m)` starts with `"ad7/" + idAD7[:7] + ":"`. 14 is the narrowest width that fits the 12-column token `ad7/xxxxxxx:` plus a space.
- [ ] **Step 2:** Run `go test ./internal/tui -run TestPanelHeaderTokenIsNotSplitInANarrowWindow`. Expected: PASS.
- [ ] **Step 3: Prove it can fail.** In `internal/tui/detail.go:49`, temporarily replace `ansi.Wrap(text, width, "")` with `ansi.Hardwrap(text, width, false)`. Run the test again. Expected: FAIL at width 14 at least. Revert, and check that `git diff internal/tui/detail.go` is empty.
- [ ] **Step 4:** `go test ./... && TASKER_TEST_STORAGE=board go test ./...`. Expected: all ok.
- [ ] **Step 5: Commit:** `test(tui): pin that a narrow panel keeps the alias/shortid header whole (p9/f8a1f25)`

### Task 3: CLI end to end with `alias/id` (p2/52e6688)

**Files:**
- Test: `internal/cli/view_test.go`

- [ ] **Step 1: Write the test** `TestCommandsResolveAliasSlashIDByTheID`:
  - `dir := testrepo.New(t)`
  - `a := refOf(t, mustRun(t, dir, "new", "Alpha"), "created")`
  - `b := refOf(t, mustRun(t, dir, "new", "Beta"), "created")`
  - `idB` = Beta's id: the id whose `viewOf(t, dir, id)` contains "Beta", taken from `taskIDs(t, dir)`.
  - `ref := a + "/" + idB[:7]`, i.e. A's alias with B's id.
  - Assert `viewOf(t, dir, ref) == viewOf(t, dir, idB)`.
  - `mustRun(t, dir, "done", ref)`.
  - With `bd := boardOf(t, dir)`: assert `resolveTask(t, bd, idB).Status == task.StatusDone` and `resolveTask(t, bd, a).Status == task.StatusPending`.
- [ ] **Step 2:** Run `go test ./internal/cli -run TestCommandsResolveAliasSlashIDByTheID`, then the same with `TASKER_TEST_STORAGE=board`. Expected: PASS.
- [ ] **Step 3: Prove it can fail.** In `internal/task/resolve.go`, temporarily change line 58 to `return b.Resolve(alias)` (resolve by the alias part). Rerun. Expected: FAIL. Revert, and check that `git diff internal/task` is empty.
- [ ] **Step 4:** `go test ./... && TASKER_TEST_STORAGE=board go test ./...`. Expected: all ok.
- [ ] **Step 5: Commit:** `test(cli): view and done resolve alias/id by the id (p2/52e6688)`

### Task 4: Note on n6/8014e66 (m2/851e711)

Board-only; no commit.

- [ ] **Step 1:** With the scratchpad `desc.py` helper, or `go run ./cmd/tasker edit`, insert one line into n6/8014e66's description after the user's two-line intro and before `$ donerev`: `(The aliases below are quoted command output from 2026-12, not task refs; they may since have been reused.)`. Leave everything else untouched.
- [ ] **Step 2:** `go run ./cmd/tasker view n6/8014e66 --color never`. Expected: the note sits above the paste, and the paste is byte-for-byte unchanged.
- [ ] **Step 3:** Add `Decided: (a) keep the paste, with a note that its aliases are quoted output.` to m2/851e711's description, above any `Spec:`/`Plan:` lines.
