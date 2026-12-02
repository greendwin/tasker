# Prototype quick wave Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close the small functional-prototype gaps: `# title` editor format, `-e`/short flags, category moves that append, a TUI cursor that follows moves, `reset` (with `--force`), `done --rev`, `list --rev`, `list <ref>…`, and `move --delete`.

**Architecture:** Each item is a vertical slice through the existing layers — `internal/editor` (text format), `internal/app` (writes), `internal/gitbug` (storage, delete only), `internal/render` (trees), `internal/cli` (cobra verbs), `internal/tui`. No new packages. Every CLI task also updates the README command table (`README.md:266-309`).

**Tech Stack:** Go, cobra, git-bug v0.12.0, bubbletea v2. Tests: `go test ./...`; CLI tests drive the real binary entry through `mustRun`/`refOf`/`boardOf` in `internal/cli/*_test.go` on `testrepo.New(t)`; TUI tests use `source(...)`, `sized`, `send`, `cursorTo`, `wantCalls` from `internal/tui/fixtures_test.go`.

**Spec:** `docs/superpowers/specs/2026-12-02-prototype-quick-wave-design.md`

**Board:** story l2; tickets n0 p7 x7 h5 z5 o8 t6 a7 q6. Mark each ticket done (`go run ./cmd/tasker done <alias>`) in the commit step of its task.

## Global Constraints

- Run the board with `go run ./cmd/tasker`, never the `tasker` on PATH.
- Delete is CLI only; no TUI key, no hint.
- `reopen` keeps working as an alias of `reset`.
- Paths must work on Windows (no `/`-joined filesystem paths; use `filepath`).
- Message copy: `No tasks awaiting review.`; delete refusal `tasker: task <alias> is already pushed; cancel it instead`.

## Review Focus

1. `done --rev` with nothing in review and no refs — prints `No tasks awaiting review.`, writes nothing, exits 0 (Task 6).
2. `list <ref>` naming a closed task without `--all` — the named task is still drawn, its closed subtasks hidden (Task 7).
3. Editor text whose first line is `#Title` or `#   Title` — still read as the title; `## Sub` is not a title (Task 1).
4. `move --delete --force a1 a2` where a2 is under a1 — a2 goes with a1, the run does not fail on the already-removed a2 (Task 8).
5. `reset --force` on a task that is already pending but has done subtasks — the subtasks still reset (Task 5).

---

### Task 1: `# title` editor format (t6)

**Files:**
- Modify: `internal/editor/editor.go` (add the two functions below)
- Modify: `internal/cli/editor.go` (delete `editorText`/`parseEditorText`), `internal/cli/edit.go:82-100` (`editInEditor`)
- Modify: `internal/tui/edit.go:69-84` (`editDescription` → `editTask`), `internal/tui/model.go:229` (`E` calls it), `internal/tui/create.go` (ctrl+e create flow uses the same format)
- Test: `internal/editor/editor_test.go`, `internal/cli/edit_test.go`, `internal/tui/edit_test.go`

**Interfaces:**
- Produces: `editor.TaskText(title, desc string) string` → `"# " + title + "\n\n" + desc`.
- Produces: `editor.ParseTaskText(s string) (title string, hasTitle bool, desc string)`. `s` is already `Clean`ed. Skip leading blank lines; if the first non-blank line, trimmed, starts with `#` but not `##`, `title` is the rest after the `#`s and spaces, trimmed, `hasTitle` true, and `desc` is the remainder through `DropBlankLines`. Otherwise `hasTitle` false and `desc` is the whole text through `DropBlankLines`.

- [ ] **Step 1: Write the failing tests**

`TestParseTaskText` (table): `"# T\n\nBody"` → `("T", true, "Body")`; `"#T\nBody"` → `("T", true, "Body")`; `"#   T  "` → `("T", true, "")`; `"\n\n# T\n\n\n  indented"` → `("T", true, "  indented")`; `"Body only"` → `("", false, "Body only")`; `"## Sub\nx"` → `("", false, "## Sub\nx")`; `"# \n\nBody"` → `("", true, "Body")`. `TestTaskTextRoundTrips`: `ParseTaskText(Clean(TaskText("T", "a\nb")))` == `("T", true, "a\nb")`.

CLI: update `TestEditWithNoFlagsOpensTheEditor` so the stub editor asserts it received `"# <title>\n\n<desc>"` and returns `"# New\n\nNew body"`; add `TestEditInEditorWithoutTitleLineKeepsTitle`: stub returns `"Only body"` → title unchanged, description `"Only body"`. `TestEditWithNoFlagsEmptyTitleIsRefused` now returns `"# \n\nx"`.

TUI: rename `TestEditDescriptionWritesWhatWasSaved` → `TestEditTaskWritesWhatWasSaved`: `f.before` is `"# <idAD7 title>\n\nSign with RS256 and rotate keys."`, saved `"# New title\r\n\r\nNew text\r\nline 2\r\n"` → `wantCalls` one `Edit` with title `"New title"` and desc `"New text\nline 2"` (match the fake's `Edit` line format in `fixtures_test.go:80`). `TestEditTaskWithoutTitleLineEditsOnlyDescription`: saved `"Just body"` → `Edit` with title nil. `TestCreateInEditor`: `f.before == "# Draft\n\n"`, saved `"# Real title\n\n\nBody line\n"` → same `Create` call as today.

- [ ] **Step 2: Run** `go test ./internal/editor ./internal/cli ./internal/tui` — expected FAIL (undefined `ParseTaskText`, old format).

- [ ] **Step 3: Implement** the two editor functions; switch `editInEditor` to them (a title that is not given, or equal to the current one, stays nil); replace `editDescription` with `editTask` writing whichever of title/description changed (nothing when neither did); move create's ctrl+e to `TaskText`/`ParseTaskText` (no title line → empty title → creates nothing, as today). Update the `edit` Long text and the README `edit` row and `E` row: "the task opens in git's editor as `# title`, a blank line, then the description; deleting the `# ` line keeps the title".

- [ ] **Step 4: Run** `go test ./...` — PASS.

- [ ] **Step 5: Commit** `feat: edit title and description in the editor as '# title'` and `go run ./cmd/tasker done t6`.

### Task 2: short flags and `-e` on new/add (h5)

**Files:**
- Modify: `internal/cli/new.go`, `internal/cli/edit.go:33-35`
- Test: `internal/cli/new_test.go`, `internal/cli/edit_test.go`

**Interfaces:**
- Consumes: `editor.TaskText`, `editor.ParseTaskText` (Task 1); `interactive`, `runEditor` (`internal/cli/editor.go`).
- Produces: `runCreate(e *env, parentRef, title, desc, cat, verb string, edit bool) error`.

- [ ] **Step 1: Write the failing tests**

`TestShortDescFlag`: `new "S" -d "x"` and `add <s> "T" -d "y"` → descriptions `x`, `y`; `edit <ref> -t "New" -d "z"` → both set. `TestDetailsIsAnAliasOfDesc`: `new "S" --details "x"` → description `x`; `new --help` output does not contain `details`. `TestNewWithEditorOpensTheTask`: `StubEditor(t, true, …)` sees `"# S\n\n"` and returns `"# S2\n\nBody"` → the created task has title `S2`, description `Body`; output headline is `Task <ref> created`. `TestAddWithEditorNotInteractiveCreatesNothing`: `StubEditor(t, false, …)`, `add <s> "T" -e` fails with the same error text `edit` gives non-interactively, and the board has no task titled `T`.

- [ ] **Step 2: Run** `go test ./internal/cli -run 'Short|Details|WithEditor'` — FAIL.

- [ ] **Step 3: Implement.** `StringVarP(&desc, "desc", "d", …)` on new/add/edit; `--details` via `cmd.Flags().SetNormalizeFunc` mapping `details`→`desc` (normalization keeps it out of help); `StringVarP(&title, "title", "t", …)` on edit; `BoolVarP(&edit, "editor", "e", false, "open the new task in git's editor")` on new/add. In `runCreate`, refuse before `Create` when `edit && !interactive()`; after a successful create, open `TaskText(title, desc)` and apply changed fields with `a.Edit` before printing. README rows for new/add/edit list `-d`, `-t`, `-e`.

- [ ] **Step 4: Run** `go test ./...` — PASS.

- [ ] **Step 5: Commit** `feat: -d/-t short flags, --details alias, -e on new and add` and `done h5`.

### Task 3: a story moved into a category goes last (a7)

**Files:**
- Modify: `internal/app/move.go:89-118` (`moveToCategory`)
- Test: `internal/app/move_category_test.go`

- [ ] **Step 1: Write the failing test** `TestMoveRootToCategoryAppendsAtTheEnd`: category `c` holds roots A, B; root X in no category (created before A and B are moved in, so its key sorts first); `MoveToCategory(X, "c")` → the roots of category `c` in board order are A, B, X. Also `TestMoveRootToItsOwnCategoryKeepsItsPlace`: A already in `c` → returns false, `Ord` unchanged.

- [ ] **Step 2: Run** `go test ./internal/app -run MoveRootTo` — FAIL (X first).

- [ ] **Step 3: Implement.** When the category changes, always swap the `t:ord:` key for `ordAfter(a.board, nil)`, root or not (remove the old key only when `t.Ord != ""`).

- [ ] **Step 4: Run** `go test ./...` — PASS.

- [ ] **Step 5: Commit** `fix: a story moved into a category goes to its end` and `done a7`.

### Task 4: the TUI cursor follows a move (q6)

**Files:**
- Modify: `internal/tui/move.go` (`setCategory`, `reparent`)
- Test: `internal/tui/move_test.go`

**Interfaces:**
- Produces: `func (m *Model) follow(ids []string)` — puts the cursor on the task row of the cursor's own task when it is in `ids`, else of `ids[0]`; unfolds that task's root category first if folded; leaves the cursor alone if no row has the id (e.g. hidden closed task).

- [ ] **Step 1: Write the failing tests** `TestCursorFollowsACategoryMove`: `source(before, after)` where `after` has `idAB1` in another category further down; cursor on `idAB1`, `#`, type the name, enter → `m.cursorLine().TaskID == idAB1`. `TestCursorFollowsAReparent`: same with `m`, target under a task in another category. `TestFollowUnfoldsTheDestination`: destination category folded before the move → it is unfolded and the cursor is on the task.

- [ ] **Step 2: Run** `go test ./internal/tui -run 'Follow'` — FAIL.

- [ ] **Step 3: Implement** `follow` and call it after `writeBatch` in both prompts with the ids of `live`, only when the batch wrote without error.

- [ ] **Step 4: Run** `go test ./...` — PASS.

- [ ] **Step 5: Commit** `fix(tui): the cursor follows a moved task` and `done q6`.

### Task 5: `reset` replaces `reopen`; `reset --force` (p7)

**Files:**
- Modify: `internal/cli/status.go` (verb table, flag help), `internal/app/status.go:48-130` (`CheckStatus`, `plan`)
- Test: `internal/cli/status_test.go`, `internal/app/status_test.go`

**Interfaces:**
- Produces: `verb` gains `aliases []string` and `forceHelp string`; the `reset` row: `name: "reset", aliases: {"reopen"}, forcible: true, forceHelp: "reset the subtasks to pending too"`. `done`/`cancel` keep `"carry the open subtasks with it"`.
- Produces: `SetStatus(ref, task.StatusPending, true)` also resets every descendant whose status is not pending, written after the named task; the ancestor cascade is unchanged. `CheckStatus(..., StatusPending, false)` never refuses.

- [ ] **Step 1: Write the failing tests** app: `TestResetForceResetsTheSubtree` — done story with done child and cancelled grandchild → `SetStatus(story, Pending, true)` leaves all three pending; `TestResetForceOnAPendingTaskStillResetsItsSubtasks` (Review Focus 5); `TestResetWithoutForceLeavesSubtasks`. CLI: `TestResetIsTheVerbAndReopenStillWorks` — `reset <ref>` and `reopen <ref>` both print `Task <ref> reset to pending`; root `--help` lists `reset` and not `reopen`. Update `TestActionWordsForEveryVerb` to `reset`.

- [ ] **Step 2: Run** `go test ./internal/app ./internal/cli -run 'Reset|ActionWords'` — FAIL.

- [ ] **Step 3: Implement.** In `plan`, the early `t.Status == s` return applies only when there is no forced reset to do. Long text for reset: "With --force the subtasks are reset to pending too." README: the status row reads `start | review | reset | done | cancel`, notes `reopen` as an alias and `reset --force`; the TUI `o` row says "reset".

- [ ] **Step 4: Run** `go test ./...` — PASS.

- [ ] **Step 5: Commit** `feat!: reset replaces reopen; reset --force resets the subtree` and `done p7`.

### Task 6: `done --rev` (o8)

**Files:**
- Modify: `internal/cli/status.go` (`done` only)
- Test: `internal/cli/status_test.go`

**Interfaces:**
- Consumes: `runStatus(e, v, refs, force)`.
- Produces: `inReview(b *task.Board) []*task.Task` — every in-review task in tree order (pre-order over `b.Roots` and `b.Descendants`), in `internal/cli/status.go`; Task 7 reuses the rule through render (it does not call this).

- [ ] **Step 1: Write the failing tests** `TestDoneRevFinishesEveryTaskInReview`: two tasks in review, one in progress → `done --rev` finishes the two, prints two `finished` headlines, the in-progress one untouched. `TestDoneRevWithRefsFinishesBoth`: `done --rev <pending ref>` finishes it and the in-review one, each once even if the ref is itself in review. `TestDoneRevWithNothingInReview` (Review Focus 1): output `No tasks awaiting review.\n`, exit 0, no write. `TestDoneWithoutRefsOrRevFails`: `done` alone is still an argument error.

- [ ] **Step 2: Run** `go test ./internal/cli -run DoneRev` — FAIL.

- [ ] **Step 3: Implement.** `BoolVar(&rev, "rev", false, "also finish every task awaiting review")` on `done` only; `Args` becomes "at least one ref unless --rev". The review ids are appended after the given refs, de-duplicated, before the existing check-then-write loop; with no refs and none in review print the notice (dimmed, as `emptyBoard` is) and return nil. README `done` row mentions `--rev`.

- [ ] **Step 4: Run** `go test ./...` — PASS.

- [ ] **Step 5: Commit** `feat: done --rev finishes every task awaiting review` and `done o8`.

### Task 7: `list --rev` and `list <ref>…` (z5, x7)

**Files:**
- Modify: `internal/render/list.go` (add below), `internal/cli/list.go`
- Test: `internal/render/list_test.go`, `internal/cli/list_test.go`

**Interfaces:**
- Produces: `render.Subset(b *task.Board, vis map[string]bool, all bool, o Options) string` — the `tree` of `vis` (no empty categories, pending markers when `all`).
- Produces: `render.ReviewSet(b *task.Board) map[string]bool` — in-review tasks plus their ancestors.
- Produces: `render.SubtreeSet(b *task.Board, roots []*task.Task, all bool) map[string]bool` — each root, its ancestors, and its descendants (open ones only unless `all`; an open descendant under a closed one still pulls its ancestors in, as `visible` does).

- [ ] **Step 1: Write the failing tests** render: `TestReviewSetHoldsReviewTasksAndAncestors`; `TestSubtreeSetHidesClosedDescendantsUnlessAll`; `TestSubtreeSetKeepsANamedClosedTask` (Review Focus 2). CLI: `TestListRevShowsOnlyTasksInReview` — a story with one in-review and one pending child → output has the story and the in-review row, not the pending one; `TestListRevWithNothingInReview` → `No tasks awaiting review.\n`; `TestListRefsShowsOnlyThoseSubtrees` — two stories, `list <story1>` shows story1 and its children, not story2; `TestListRefsAndRevTogetherFail` — error `tasker: give either <ref>... or --rev, not both`; `TestListUnknownRefFails` — the usual unknown-task message.

- [ ] **Step 2: Run** `go test ./internal/render ./internal/cli -run 'ReviewSet|SubtreeSet|ListRev|ListRefs|ListUnknown'` — FAIL.

- [ ] **Step 3: Implement.** `list` takes `cobra.ArbitraryArgs`; refs resolve with `resolve(a.Board(), ref)`; `--rev` uses `ReviewSet`; `--all` is honoured by refs and ignored by `--rev` (review tasks are open). Empty `--rev` result prints the notice instead of `No tasks to show.` README `list` row: `tasker list [<ref>...] [--all] [--rev]`.

- [ ] **Step 4: Run** `go test ./...` — PASS.

- [ ] **Step 5: Commit** `feat: list --rev and list <ref>...` and `done z5 x7`.

### Task 8: `move --delete` (n0)

**Files:**
- Modify: `internal/gitbug/repo.go` (keep the `repository.ClockedRepo` that `open` makes, as field `git`), `internal/gitbug/write.go` (add below)
- Create: `internal/app/delete.go`
- Modify: `internal/app/move.go` (`settleAfterMoves` skips the cascade for an id no longer on the board), `internal/cli/move.go`
- Test: `internal/gitbug/write_test.go`, `internal/app/delete_test.go`, `internal/cli/move_test.go`

**Interfaces:**
- Produces: `(*gitbug.Repo).Pushed(id string) (bool, error)` — true when any remote from `GetRemotes()` has a tracking ref for the bug (`ResolveTrackingRef(ctx, remote, "bugs", id)` succeeds).
- Produces: `(*gitbug.Repo).Remove(id string) error` — `cache.Bugs().Remove(ctx, id)`.
- Produces: `app.ErrPushed` and `(*App).CheckDelete(ref string, force bool) error` — `*NeedsForceError` (reuse, with the task's descendants as `Open`) when it has subtasks and not force; a wrapped `ErrPushed` (message per Global Constraints) when the task or any descendant is pushed.
- Produces: `(*App).Delete(ref string, force bool) ([]*task.Task, error)` — removes descendants deepest-first, then the task, reloads, then `settleAfterMove(id, oldParentID, wasOpen)`; returns the removed tasks as they were. Heals first, like `Move`.

- [ ] **Step 1: Write the failing tests** gitbug: `TestPushedSeesATrackingRef` — `git remote add origin <other temp dir>`, `git update-ref refs/remotes/origin/bugs/<id> refs/bugs/<id>` → `Pushed` true; without the ref → false; `TestRemoveDropsTheTask`. app: `TestDeleteLeafSettlesTheParent` — story with done child and open child; deleting the open child finishes the story; `TestDeleteWithSubtasksNeedsForce`; `TestDeleteForceRemovesTheSubtree`; `TestDeletePushedIsRefused` (`errors.Is(err, app.ErrPushed)`, nothing removed). CLI: `TestMoveDeleteReportsAndRemoves` — headline `Task <ref> deleted`, task gone from `list --all`; `TestMoveDeleteWithADestinationFails` — `--delete` counts as the one destination, so `--delete --root` gives the existing "give exactly one of" error with `--delete` added to it; `TestMoveDeleteParentAndChildTogether` (Review Focus 4).

- [ ] **Step 2: Run** `go test ./internal/gitbug ./internal/app ./internal/cli -run 'Pushed|Remove|Delete'` — FAIL.

- [ ] **Step 3: Implement.** `--delete` and `--force` flags on `move`; `moveDest` gains `delete`; all refs are checked (`CheckDelete`) before the first removal; a ref already removed earlier in the same run (under a forced parent) is skipped, not an error. Output: one `deleted` headline per named task and, when a parent remains, the context tree of the surviving parents (`render.Context`). Note in the move Long text and README: delete is for accidental creation, works only before the task is pushed, and is not in the TUI. "Pushed" is detected by remote-tracking refs, which `tasker init` (f3) will keep current; until then a task pushed with plain `git push` and never fetched back can still be deleted locally — record this in the `Long` text's last line, not as an error.

- [ ] **Step 4: Run** `go test ./...` and `go vet ./...` — PASS.

- [ ] **Step 5: Commit** `feat: move --delete removes an accidentally created task` and `done n0`.
