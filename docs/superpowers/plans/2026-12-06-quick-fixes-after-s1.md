# Quick fixes after S1 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close nine small tickets in one batch: one wording fix, one duplicated rule, two comment fixes, one refactor, four test gaps.

**Architecture:** Each fix stays in its own file; no behaviour changes except the `tasker.storage` refusal wording (m0/b9e4548).

**Tech Stack:** Go, cobra, bubbletea.

**Spec:** `docs/superpowers/specs/2026-12-06-board-storage-s2-design.md` §Part 2.

## Global Constraints

- Suite: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`.
- Commit messages name tasks as `alias/id`; no commit step changes a ticket's status.

## Review Focus

None beyond the tasks: the only user-visible change is one refusal string, pinned in Task 1.

---

### Task 1: Refusal wording and the filter helper (m0/b9e4548, b8/32b6265)

**Files:**
- Modify: `internal/gitbug/open.go:154-163` (`usesBoard`), `internal/render/list.go` (near `Every`, :77-90), `internal/cli/list.go:83`
- Test: `internal/gitbug/open_test.go`, `internal/render/list_test.go`

**Interfaces:**
- Produces: `func FilterFor(all bool) func(*task.Task) bool` in `render` — `Every` when all, else the open filter `render.Lines` uses today.

- [ ] **Step 1: Write the failing tests**

```go
// open_test.go
func TestUnknownStorageFromEnvironmentNamesGitCOrEnv(t *testing.T)
// t.Setenv GIT_CONFIG_COUNT=1, GIT_CONFIG_KEY_0=tasker.storage, GIT_CONFIG_VALUE_0=Board;
// Open fails with ErrUnknownStorage; message contains "git -c or GIT_CONFIG_* environment variables", not "the command line"
// render/list_test.go
func TestFilterForPicksEveryOrOpen(t *testing.T) // FilterFor(true) keeps a done task; FilterFor(false) drops it, keeps a pending one
```

- [ ] **Step 2: Run** — `go test ./internal/gitbug ./internal/render -run 'GitCOrEnv|FilterFor'` — FAIL.
- [ ] **Step 3: Implement**: the empty-file origin reads `git -c or GIT_CONFIG_* environment variables` (and the doc comment on `usesBoard` says so); `FilterFor` used by `render.Lines` and `runList`, so neither spells `all ? … : …` itself.
- [ ] **Step 4: Run** both storages — PASS.
- [ ] **Step 5: Commit**

```bash
git add internal/gitbug internal/render internal/cli
git commit -m "fix: storage refusal names git -c or GIT_CONFIG_*; one FilterFor for --all (m0/b9e4548, b8/32b6265)"
```

### Task 2: Comments and one refactor (a9/3bfd014, g4/c5f5951, l6/6189139)

**Files:**
- Modify: `internal/render/view_test.go:69`, `internal/task/category.go:204-209`, `internal/cli/order.go:197-216` (`checkCategoryRefs`)

- [ ] **Step 1: a9** — move `/* ae2 has one direct subtask, ag4 */` to a `//` line above the expression.
- [ ] **Step 2: g4** — the `addLegacyCategories` comment says the spelling on the earliest-created story wins (ties to the lower id), without "first written".
- [ ] **Step 3: l6** — in the `!errors.Is(err, task.ErrNotFound)` branch return the error built from `err` the way `resolve` words an ambiguous ref, without calling `b.Resolve` again (factor the wording out of `resolve` in `internal/cli/refs.go` if needed: `func refError(ref string, err error) error`).
- [ ] **Step 4: Run** both storages — PASS (the existing ambiguous-prefix order test still passes unchanged).
- [ ] **Step 5: Commit**

```bash
git add internal/render/view_test.go internal/task/category.go internal/cli
git commit -m "refactor: checkCategoryRefs wraps the error it has; comment fixes (l6/6189139, g4/c5f5951, a9/3bfd014)"
```

### Task 3: Test gaps (w2/efcf9f6, f5/f155a14, l0/f67a45e, x9/ffab5bd)

**Files:**
- Modify: `internal/render/list_test.go:337` (`TestListCountsOnlyWhenSomethingIsHidden`), `internal/tui/tree_test.go:287` (`TestPageUpOntoABlankRowLandsOnTheLineAboveIt`), `internal/cli/delete_internal_test.go`, `internal/tui/detail_test.go:179`

- [ ] **Step 1: w2** — make the test look for the singular `subtask` (so a wrong `(+1 subtask)` fails it); if `TestListAllCountsNothingWhenAllIsDrawn` and `TestCountIsDirectSubtasksAnExpandWouldShow` already pin every case it checks, delete it instead and say so in the commit.
- [ ] **Step 2: f5** — replace the literal `4` with `m.treeHeight()`.
- [ ] **Step 3: l0** — add `TestDeleteReportsTheSubtaskRemovedBeforeAMidwayFailure`: a story with two subtasks, `move --delete --force <story>`, `SetRemoveForTest` failing the second subtask's removal; the output reports the first subtask as removed, neither the second nor the story; the story and the second subtask are still stored (`testrepo.TaskStored`).
- [ ] **Step 4: x9** — add a case to `TestPanelHeaderTokenIsNotSplitInANarrowWindow` at a panel width where the `alias/shortid` token is wider than the wrap width, so a wrap that broke at `/` would split it; assert the token's two halves never sit on separate lines (the header line holds the alias and the short id together, or the token is hard-broken without breaking at `/`, whichever `detail.go:49`'s current wrap does — pin the current behaviour).
- [ ] **Step 5: Run** both storages — PASS. Then check each new test fails when the fix it guards is reverted by hand (w2: write `(+1 subtasks)`; x9: add `/` as a breakpoint), and restore.
- [ ] **Step 6: Commit**

```bash
git add internal/render/list_test.go internal/tui internal/cli/delete_internal_test.go
git commit -m "test: pin singular count, tree height, midway delete failure and / wrap (w2/efcf9f6, f5/f155a14, l0/f67a45e, x9/ffab5bd)"
```
