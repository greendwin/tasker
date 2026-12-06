# Status Rule Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Parents never close or advance by themselves. One rule ("a task is never further along than the work beneath it") is enforced by refusing or `--force` on the way up, pulling ancestors back on the way down, and heal on desynced data. Status commands plan their whole set of refs at once.

**Architecture:** `internal/task` gets the status rank and the new heal pass. `internal/app` replaces the per-ref `SetStatus`/`cascade` with a set planner (`SetStatuses`) and one pull-back helper, which `Move`, `Order` and `Create` share. Auto-close goes from status, move, order and delete. The CLI and TUI each make one `SetStatuses` call per command.

**Tech Stack:** Go, git-bug entities via `internal/gitbug`, cobra (CLI), bubbletea v2 (TUI).

**Spec:** `docs/superpowers/specs/2026-12-06-status-rule-design.md`

## Global Constraints

- Ranks: pending, in-progress = 0 (open); in-review = 1; done, cancelled = 2 (closed).
- Rule: a closed task has only closed descendants; a task in review has only descendants in review or closed.
- Pull-back target: an ancestor ahead of a lowered task drops to `in-review` when that task is in review, else to `in-progress`; the walk stops at the first ancestor not ahead.
- Pending and in-progress ancestors are never written by a pull-back or by heal.
- Write order inside one command: moves back (lowered targets and pulled-back ancestors) shallowest first, then every other change deepest first.
- Nothing closes a parent or moves it into review unless it is named (or carried by `--force` under a named task).
- Run the suite under both storages: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`.
- Commit messages name the story as `c7/6c506e4`; lasting text names tasks as `alias/id`.
- Plans never change ticket status in a commit step.

## Review Focus

1. **A parent and its child named in either order** (`done P c`, `done c P`, TUI marks in either order) must behave the same, and must not ask for `--force` when the child is a target. Tests in Task 2 and Task 5.
2. **An ancestor that is both named and pulled back** (`start x P` with P and x done) must be written once, ending in-progress. Test in Task 2.
3. **`--rev` overlapping named refs and spanning a story with its tasks** must close all of them with no refusal. Test in Task 4.
4. **A cancelled ancestor** is pulled back like a done one (`start x` under a cancelled story → story in-progress); heal reopens a cancelled parent over open work. Tests in Task 1 and Task 2.
5. **A write failing part way** through a forced close or a pull-back must leave a board on which the rule holds. Test in Task 2.

---

### Task 1: Status rank and the heal rule (u2/d8f6e10)

**Files:**
- Modify: `internal/task/status.go` (add `Rank`, `StatusLabelsExcept`)
- Modify: `internal/task/board.go:17-25` (Repair gets `Reopen`), `:111` and `:364-417` (replace `healReviewParents`, `closeHealed`, `allClosed`)
- Modify: `internal/app/heal.go` (write `Reopen`)
- Modify: `internal/app/status.go:304-317` (delete `statusLabelsExcept`, use the task one)
- Test: `internal/task/board_test.go:315-417` (replace the four review-heal tests), `internal/app/heal_test.go`

**Interfaces:**
- Produces: `func (s Status) Rank() int` (0, 1, 2 as in Global Constraints); `func StatusLabelsExcept(keep string) []string` (moved verbatim from app's `statusLabelsExcept`); `Repair.Reopen bool` (Heal reopens TaskID after its label writes); unexported `healAheadParents(b *Board, ids []string)`.

- [ ] **Step 1: Write the failing tests** in `internal/task/board_test.go`, replacing `TestAParentInReviewIsRepaired`, `TestAParentInReviewOverClosedChildrenIsRepairedToDone`, `TestReviewHealIsBottomUp`, `TestReviewHealClosesAFinishedAncestor`. Snapshots are built as the existing tests do (`Closed: true` for done, `t:status:cancelled` + `Closed` for cancelled).

```go
func TestHealPullsBackAParentAheadOfItsWork(t *testing.T) {
	cases := []struct {
		name         string
		parent       Snapshot // ID "ppp"
		child        Snapshot // ID "ccc", parent ppp
		want         Status
		reopen       bool
	}{
		{"done over pending", done("ppp"), pending("ccc"), StatusInProgress, true},
		{"cancelled over in-progress", cancelled("ppp"), inProgress("ccc"), StatusInProgress, true},
		{"done over in-review", done("ppp"), inReview("ccc"), StatusInReview, true},
		{"in-review over pending", inReview("ppp"), pending("ccc"), StatusInProgress, false},
	}
	// each: b.Tasks["ppp"].Status == want; exactly one repair, TaskID "ppp",
	// Add == []string{"t:status:" + label(want)}, Remove == StatusLabelsExcept(label(want)),
	// Reopen == reopen, Close == false.
}

func TestHealLeavesAParentInReviewOverClosedWork(t *testing.T) {
	// in-review ppp over done ccc: status stays in-review, no repairs.
}

func TestHealNeverTouchesAnOpenParent(t *testing.T) {
	// pending ppp over in-review ccc, and in-progress ppp over done ccc: no repairs.
}

func TestHealSettlesAChainInOnePassWhateverTheIDs(t *testing.T) {
	// for g in {"aaa","zzz"}: g done, "mmm" (parent g) done, "ccc" (parent mmm) pending
	// -> mmm and g both in-progress, two repairs.
	// for g in {"aaa","zzz"}: g done, mmm in-review, ccc pending
	// -> mmm in-progress, g in-progress.
}
```

`done`, `pending`, … are small local helpers returning a `Snapshot` with `t:ord:a` and the status labels; `ccc`'s helper call also adds `t:parent:ppp`.

In `internal/app/heal_test.go` add `TestHealReopensAClosedParentOverOpenWork`: seed a story and a subtask with app, close the story through `gitbug` directly (as `createClosedWithLabel` does, `r.SetClosed(story, true)`), open an App and run `a.Heal()`. Then `statusLabelsOf(story)` returns `closed=false, labels=[t:status:in-progress]`, and `boardOf` reads it in-progress.

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/task/ ./internal/app/ -run 'Heal' -v`
Expected: FAIL (old heal sets review parents to done; no reopen repair).

- [ ] **Step 3: Implement.**
  - `Rank` and `StatusLabelsExcept` go in `internal/task/status.go`. App's `write` calls `task.StatusLabelsExcept`.
  - `Repair.Reopen` has the doc comment "Reopen asks Heal to reopen TaskID: a closed parent found over work that is not closed." `app.Heal` folds it like `Close` and writes `SetClosed(id, false)` in the same last loop as closes, after every label write.
  - `healAheadParents` replaces `healReviewParents` at `board.go:111`. It walks tasks deepest first (the existing sort), and for each task with children it takes the minimum `Rank` of the children's current (already repaired) statuses. If `t.Status.Rank()` is greater, the target is `StatusInReview` when the minimum is 1, else `StatusInProgress`. It records `Repair{TaskID, Add: [t:status:<label>], Remove: StatusLabelsExcept(label), Reopen: t.Status.Closed(), Message: fmt.Sprintf("task %s: is ahead of the work beneath it, set to %s", id, to)}` and sets `t.Status`.
  - Delete `closeHealed` and `allClosed` if nothing else uses them.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/task/ ./internal/app/ && TASKER_TEST_STORAGE=board go test ./internal/app/`
Expected: PASS. App tests that relied on heal closing a review parent (e.g. `review_test.go` `TestAddingUnderAnInReviewLeafHealsIt`) still pass: the new parent is pending, so the parent goes to in-progress.

- [ ] **Step 5: Commit**

```bash
git add internal/task internal/app
git commit -m "feat(task): heal pulls a parent back to its work instead of closing it (c7/6c506e4)"
```

### Task 2: One plan per status command (g6/5cfb6a0)

**Files:**
- Modify: `internal/app/status.go` (replace `CheckStatus`, `SetStatus`, `plan`, `cascade`, `allChildrenClosed`, `ReviewParentError`; keep `write`, `applyChanges`, `statusAfter`, `NeedsForceError`)
- Modify: `internal/app/testhook.go`, `internal/app/app.go` (write seam)
- Test: `internal/app/status_test.go`, `internal/app/review_test.go`, `internal/app/reset_test.go` (rewrite the cascade tests listed below), new `internal/app/statuses_test.go`

**Interfaces:**
- Consumes: `task.Status.Rank()` (Task 1).
- Produces:
  - `func (a *App) CheckStatuses(refs []string, s task.Status, force bool) error`: what `SetStatuses` would refuse, writing nothing.
  - `func (a *App) SetStatuses(refs []string, s task.Status, force bool) ([]*task.Task, error)`: heals, plans, writes. Returns every task written, in write order, read off the reloaded board, even alongside an error. Duplicate refs count once. Nothing to change → `nil, nil`.
  - `func (a *App) pullBacks(ids []string, after map[string]task.Status) []change`: the ancestor changes that bring each id's chain in line with its status, where a task's status is `after[id]` if present, else the board's. It records its own changes into `after`, so later ids and the judge see them. Used by Task 3.
  - `func (a *App) SetWriteForTest(f func(id string, to task.Status, next func() error) error)`: wraps each status write.
  - `CheckStatus`/`SetStatus` remain as one-line wrappers over the set calls until Task 5 removes them.
  - `*NeedsForceError{Task, Open}` is unchanged in shape. For a review target, `Open` holds the descendants still open (rank 0).

- [ ] **Step 1: Write the failing tests** in `internal/app/statuses_test.go`, using `seedTree` (story → parent → first, second) and a new helper `setStatuses(t, dir, refs []string, s, force) []string` modelled on `setStatus`:

```go
func TestFinishingTheLastSubtaskLeavesTheParentsOpen(t *testing.T)
	// done first, done second -> parent and story still pending; changed == [second].

func TestParentAndChildInEitherOrder(t *testing.T)
	// for each order of {parent, first, second} (all 6): fresh repo,
	// SetStatuses(order, done, false) -> no error; first, second, parent done; story pending.

func TestReviewOnAParent(t *testing.T)
	// review parent (subtasks pending) -> *NeedsForceError, Open == [first, second], nothing written.
	// review parent first second -> all three in review, no force needed.
	// review --force parent with first done -> parent and second in review, first stays done.

func TestDoneRevClosesAReviewedStory(t *testing.T)
	// review --force story; then SetStatuses([story, parent, first, second], done, false)
	// -> all four done. (The CLI collects --rev; app sees the ids.)

func TestDoneOverWorkInReviewNeedsForce(t *testing.T)
	// first, second in review: done parent -> *NeedsForceError with Open == [first, second].

func TestLoweringAChildPullsBackOnlyAsFarAsNeeded(t *testing.T)
	// all four done; review first -> parent, story in review; second stays done.
	// all four done; start first -> parent, story in-progress.
	// story in-progress, parent done, first done: start first -> parent in-progress, story untouched.
	// story cancelled, parent cancelled, first cancelled: start first -> both in-progress.

func TestReviewForceUnderAPendingStoryPullsTheDoneTaskToReview(t *testing.T)
	// story pending, parent done, first done, second done:
	// SetStatuses([story, first], in-review, true) -> story, parent, first in review; second done.

func TestANamedAncestorIsWrittenOnce(t *testing.T)
	// all four done: SetStatuses([first, story], in-progress, false) -> story, parent, first
	// in-progress; changed has story exactly once; write order story, parent, first.

func TestForwardWritesGoDeepestFirst(t *testing.T)
	// done --force story with all pending: changed order == [first, second, parent, story]
	// (siblings in tree order, then upward).

func TestAFailedWriteLeavesTheRuleIntact(t *testing.T)
	// SetWriteForTest fails the 3rd write. Case A: done --force story (all pending).
	// Case B: all done, start first.
	// In both, after the error, boardOf has no task further along than any descendant
	// (walk every task: Rank(t) <= min Rank(children)), and the returned tasks are those written.
```

Rewrite or delete the existing tests that pinned auto-close: `TestLastChildDoneClosesParentAndGrandparent`, `TestParentWithACancelledChildStillAutoCloses` (delete; covered by the first test above), `TestReopeningAChildReopensAncestorsAsInProgress` and `TestReopeningStopsAtTheFirstAncestorThatIsAlreadyOpen` (keep, adjusting the seed to close the parents by name), and `review_test.go`'s `TestReviewRefusesATaskWithSubtasks` (replace with `TestReviewOnAParent`).

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/app/ -run 'Statuses|Parent|Review|Lowering|Named|Forward|Failed|Finishing' -v`
Expected: FAIL (`SetStatuses` undefined).

- [ ] **Step 3: Implement the planner** in `internal/app/status.go`. Heal first, as today. Then resolve the refs (deduplicated, keeping first-seen order). The order of the steps below is the decision; the code inside each is the implementer's:

```text
targets: id -> s for each named task whose status != s
         (reset --force keeps today's rule: every non-pending descendant -> pending,
          also when the named task is already pending)
force carry, s closed:    every descendant of a named task with Rank < 2 -> s
force carry, s in-review: every descendant of a named task with Rank 0   -> in-review
after, status := statusAfter(targets)
lowered := targets whose new Rank < current Rank, in tree order
pulled  := a.pullBacks(lowered, after)         // extends after, so status sees it
judge:  for each named task in ref order, if s.Rank() > 0:
          behind := descendants d with status(d).Rank() < s.Rank()
          if len(behind) > 0 -> &NeedsForceError{Task, Open: behind}
writes: back := lowered targets + pulled, sorted by board depth ascending (stable)
        rest := all other target changes, sorted by depth descending (stable, tree order within a depth)
        write back then rest through a.write; stop at the first error; Reload either way
```

`pullBacks` walks each id's ancestors nearest first. For each ancestor whose status rank exceeds the id's, it sets the ancestor to `in-review` when the id is rank 1, else `in-progress`. It stops at the first ancestor that is not ahead. `CheckStatuses` runs the same plan without writing. The seam is `a.write` calling `a.writeHook(c.task.ID, c.to, func() error { … })` when set (field doc: "SetWriteForTest's seam for a status write that fails part-way").

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/app/ && TASKER_TEST_STORAGE=board go test ./internal/app/`
Expected: PASS. (`internal/cli` and `internal/tui` still compile through the wrappers. Some of their tests that pin auto-close fail now, and Tasks 4–5 fix them.)

- [ ] **Step 5: Commit**

```bash
git add internal/app
git commit -m "feat(app): status commands plan their whole set; parents never close by themselves (c7/6c506e4)"
```

### Task 3: Move, order, add and delete only pull back (t1/3f02ecb)

**Files:**
- Modify: `internal/app/move.go:113-261` (drop the settle from `moveToCategory`; `Move` returns pulled ancestors; replace `settleAfterMove(s)` with a pull-back), `internal/app/order.go:308-341`, `internal/app/create.go:137-152`, `internal/app/delete.go:89-119`
- Modify: `internal/cli/move.go:136-182`, `internal/cli/new.go:114-132`, `internal/cli/order.go` (highlight pulled ancestors), `internal/cli/tuisource.go` (Move adapter)
- Test: `internal/app/move_status_test.go`, `internal/app/create_test.go:188-248`, `internal/app/delete_test.go:23-48`, `internal/cli/move_test.go`, `internal/cli/new_test.go`

**Interfaces:**
- Consumes: `a.pullBacks` (Task 2).
- Produces:
  - `func (a *App) Move(ref, parentRef string) (moved bool, pulled []*task.Task, err error)`: `pulled` holds the ancestors it pulled back, nearest first, off the reloaded board.
  - `Creation.Pulled []*task.Task`: the same for `Create`.
  - `Order`/`OrderFront` return the tasks they wrote, then the ancestors they pulled back.
  - `MoveToCategory` and `Delete` write no status at all (a root has no ancestors; leaving a parent changes nothing).
  - `tuiSource.Move(ref, parentRef string) (bool, error)` adapts `app.Move` for `tui.Source`, which keeps its signature.

- [ ] **Step 1: Write the failing tests.** In `move_status_test.go`, flip `TestMoveLastOpenChildOutClosesOldParent`, `TestMoveToCategoryClosesTheOldParent` and `TestOrderPullingLastOpenWorkOutClosesOldParent` to assert that the old parent's status is unchanged, and rename them (`…LeavesOldParent…`). In `delete_test.go`, `TestDeleteLeafSettlesTheParent` becomes `TestDeleteLeafLeavesTheParent`. Add:

```go
func TestMoveWorkInReviewUnderADoneChainPullsItToReview(t *testing.T)
	// story done > parent done; a separate in-review task moved under parent
	// -> parent and story in review; pulled == [parent, story].
func TestAddUnderAParentInReviewPullsItToInProgress(t *testing.T)
	// story in review (a leaf, so plain review); add a subtask
	// -> story in-progress; Creation.Pulled == [story].
func TestOrderReturnsThePulledAncestorsAfterTheWrittenTasks(t *testing.T)
```

In `internal/cli/move_test.go`, add a golden test: moving an open task under a done story prints the story's row marked `<<<`. Do the same in `new_test.go` for `add` under a done story.

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/app/ ./internal/cli/ -run 'Move|Order|Add|Delete' -v`
Expected: FAIL.

- [ ] **Step 3: Implement.** `settleAfterMoves(moves)` becomes a pull-back over the reparented tasks that are not closed:

```go
planned := a.pullBacks(ids, map[string]task.Status{})
a.applyChanges(planned)
```
 The old-parent half and `moveFrom.oldParentID` go. `Delete` drops its settle call and the sentence in its doc comment. `Create` replaces `cascade(created, …)` with `pullBacks([]string{id}, …)`. The CLI's `move`, `add` and `order` add the pulled ids to `changed`/`Highlight` and to the tasks drawn in context.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/app/ ./internal/cli/ && TASKER_TEST_STORAGE=board go test ./internal/app/ ./internal/cli/`
Expected: PASS, except CLI status tests still pinned to auto-close (Task 4).

- [ ] **Step 5: Commit**

```bash
git add internal/app internal/cli
git commit -m "feat(app): move, order and add only pull parents back; delete leaves them (c7/6c506e4, m6/fcc4049)"
```

### Task 4: CLI status commands make one call (k4/9b993e5)

**Files:**
- Modify: `internal/cli/status.go:63-286`, `internal/cli/root.go:116-117`
- Test: `internal/cli/status_test.go`, `internal/cli/root_test.go` (help goldens, if any)

**Interfaces:**
- Consumes: `CheckStatuses`, `SetStatuses` (Task 2).

- [ ] **Step 1: Write the failing tests** in `internal/cli/status_test.go`:

```go
func TestDoneParentAndChildInAnyOrder(t *testing.T)       // `done P c` and `done c P`: exit 0, both done.
func TestReviewForceOnAParent(t *testing.T)               // `review P` refused with "Review its open subtasks first, or use --force"; `review --force P` reviews P and its open subtasks.
func TestDoneRevClosesAStoryInReviewWithItsTasks(t *testing.T) // story, task, subtask in review; `done --rev story` (overlapping) -> all done, one headline per named/--rev task, each once.
func TestDoneLastSubtaskPrintsNoParentChange(t *testing.T) // parent stays pending; tree shows parent unmarked.
func TestResetForceOnAPendingTaskStillSaysSubtasksReset(t *testing.T) // existing behaviour kept via the changed set.
```

Remove or adjust the tests that expect a parent to close with its last child.

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/cli/ -run 'Status|Done|Review|Reset' -v`
Expected: FAIL.

- [ ] **Step 3: Implement.**
  - `runStatus` resolves refs (plus `--rev`, as today) into `ids` and calls `a.CheckStatuses(ids, v.target, force)` once, rendering a `*NeedsForceError` exactly as today. It then calls `a.SetStatuses(ids, v.target, force)` once.
  - Headlines: one per named id that is now at the target or was already there. `v.action(before)` applies, and "subtasks " + `v.changed` when the task was already at the target and a written task is its descendant. After an error, only the named ids that were written get a headline.
  - The tree marks every written task.
  - The `review` verb gains `forcible: true`, `hint: "Review"`, `forceHelp: "move the open subtasks to review too"`, `forceLong: "A task with open subtasks is refused unless --force is given, which\nmoves those subtasks to review too."`.
  - The shared long help sentence becomes: `"as view prints it. A parent closes only when you close it; work picked\nback up beneath a closed or reviewed parent pulls it back to match."`
  - `root.go`'s last paragraph becomes: `"A parent is never closed for you: close it yourself once its work is done.\nWork picked back up beneath a closed parent pulls it back to in progress."`

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/cli/ && TASKER_TEST_STORAGE=board go test ./internal/cli/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/cli
git commit -m "feat(cli): status commands make one call; review takes --force (c7/6c506e4)"
```

### Task 5: TUI batches make one call (z8/a1eccde)

**Files:**
- Modify: `internal/tui/status.go:47-109`, `internal/tui/model.go:31-32`
- Modify: `internal/app/status.go` (delete the `CheckStatus`/`SetStatus` wrappers), `internal/cli/tuisource_test.go:38`, `internal/cli/status_test.go:293` (switch to `SetStatuses`)
- Test: `internal/tui/status_test.go`, `internal/tui/fixtures_test.go:65-78`, `internal/tui/stale_test.go:79`

**Interfaces:**
- Consumes: `SetStatuses` (Task 2).
- Produces: `tui.Source` replaces `SetStatus` with `SetStatuses(refs []string, s task.Status, force bool) ([]*task.Task, error)`; the fake logs `SetStatuses [id id] <status> force=<bool>` and refuses with no force when a target has a descendant behind the target rank that is not itself a target.

- [ ] **Step 1: Write the failing tests** in `internal/tui/status_test.go`. Update every `wantCalls` to the single-call form. Then add:

```go
func TestReviewOnAParentAsksForItsOpenSubtasks(t *testing.T)
	// cursor on ae2 (parent with an open subtask), "r" -> status row "move 1 open subtasks to review too? y/n";
	// "y" -> "SetStatuses [ae2] in-review force=true".
func TestMarkedParentAndChildCloseWithoutAsking(t *testing.T)
	// mark the child then the parent (and the reverse), "d" -> one call, force=false, no question.
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/tui/ -v -run Status`
Expected: FAIL.

- [ ] **Step 3: Implement.**
  - `applyStatus` drops the parent-review refusal.
  - For a close or a review, it counts the targets' descendants that are behind the target rank and are not targets (generalise `openSubtasks` with the rank).
  - With a count above zero, it asks `close %d open subtasks too? y/n` for a close, or `move %d open subtasks to review too? y/n` for a review. On y, it calls `SetStatuses(live ids, s, true)`.
  - Otherwise it calls `SetStatuses(ids, s, false)`.
  - The after-write behaviour stays `writeBatch`'s: rebuild, show the error, and clear marks only on success.
  - Delete app's `CheckStatus`/`SetStatus` wrappers and move their remaining callers to the set calls.

- [ ] **Step 4: Run the whole suite**

Run: `go vet ./... && go test ./... && TASKER_TEST_STORAGE=board go test ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/tui internal/app internal/cli
git commit -m "feat(tui): status keys on a marked batch make one call; parents can be reviewed (c7/6c506e4)"
```

### Task 6: README, spec and changelog (d0/c271172)

**Files:**
- Modify: `README.md:160-174`, `docs/superpowers/specs/2026-11-27-tasker-go-rework-design.md:156-170`, `CHANGELOG.md` (Unreleased)

- [ ] **Step 1: Rewrite README's two paragraphs** ("Closing and reopening carry upward …" and "Review is for leaves …") into one that states:
  - tasker never closes a parent or moves it into review for you;
  - a task is never further along than its work, so closing or reviewing a task with open work beneath it is refused unless `--force` carries that work along;
  - work picked back up beneath a closed or reviewed parent pulls it back (to review when the work went to review, otherwise to in progress), as do `add` and moving open work under it;
  - a whole story can be reviewed, and `done --rev` then closes it with its tasks;
  - refs can be given in any order.

- [ ] **Step 2: In the go-rework spec**, put the line `Superseded by 2026-12-06-status-rule-design.md: parents never close by themselves.` right under "**Parent auto-close**, as today:", the same way §Hierarchy notes the categories round.

- [ ] **Step 3: Add to CHANGELOG under Unreleased:**

```markdown
- **Behaviour change:** a parent no longer finishes when its last subtask does, or when the last open task is moved, ordered or deleted out of it; close it yourself. Work picked back up beneath a closed or reviewed parent still pulls it back. A parent can go to review (`review --force` takes its open subtasks along), and `done --rev` closes a reviewed story with its tasks. Status commands accept parents and their subtasks in any order.
```

- [ ] **Step 4: Verify**

Run: `grep -n "finishes the parent\|Review is for leaves\|only a task without subtasks" README.md internal/ -r`
Expected: no matches.

- [ ] **Step 5: Commit**

```bash
git add README.md CHANGELOG.md docs/superpowers/specs/2026-11-27-tasker-go-rework-design.md
git commit -m "docs: parents never close by themselves; review takes stories (c7/6c506e4)"
```

### Task 7: The plan skills (q1/b5effb3)

**Files (outside the repository, not committed):**
- Modify: `~/.claude/skills/finalize-plan/SKILL.md`
- Modify: `~/.claude/skills/prepare-plan/SKILL.md`

- [ ] **Step 1: finalize-plan.**
  - **Step 3:** reviews the tickets with commits and the plan task. The story is reviewed only when its whole spec is finished: the same check as step 5, which every part of the spec covered by a task in review or done. That happens in one `review <tickets> <plan> <story>` call. Never `--force`. Drop the text "a parent is never in review - it stays in progress and closes itself".
  - **Step 4:** the reason becomes "an open subtask keeps the story out of review".
  - **Step 5:** "A citing story counts as covered when the story itself is in review or done."
  - **Step 7:** the after-merge command lists the tickets, plan tasks and stories set to review, and says which stories await later plans. Drop "Stories are left out: each closes itself".
  - **Common mistakes:** replace the review-on-parent bullet with "Reviewing a story whose spec still has unbuilt parts, or using `--force` on review."
  - **Everywhere a task is written** (the model table, `Found by: … while doing <alias>`, report lines, commands): write it as `alias/id` the way `view` prints it.

- [ ] **Step 2: prepare-plan.**
  - Plan headings carry `(k2/1a2b3c4, i9/5d6e7f8)`.
  - Descriptions and report lines name tasks as `alias/id`.
  - Step 5's reason stays as "tasker does not move a pending parent when a child starts". It is still true.

- [ ] **Step 3: Verify**

Run: `grep -n "closes itself\|never in review\|refuses review" ~/.claude/skills/finalize-plan/SKILL.md ~/.claude/skills/prepare-plan/SKILL.md`
Expected: no matches.

(No commit: the files are outside the repository.)
