# TUI undo and redo Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `u` in the TUI takes back the last action made there, exactly and whole; `U` brings it back.

**Architecture:** Each command remembers the board commits it made. The journal reader turns
those commits into each task's before and after, and one `App.Revert` writes the before
values back, as a normal command. The TUI keeps two lists of steps; a redo is the revert of
the undo's own commits.

**Tech Stack:** Go, git-bug v0.12.0, bubbletea v2.

**Spec:** `docs/superpowers/specs/2026-12-27-tui-undo-redo-design.md`. Read it whole before any
task: the rules below name its sections and do not repeat them.

## Global Constraints

- Only `internal/gitbug` imports git-bug and go-git. `internal/tui` does not import
  `internal/app` outside tests (`isolation_test.go`), so shared types live in `internal/task`.
- The signatures of `Repo.End` and `App.Command` stay as they are (CLI and MCP use them), and
  so does the output of `tasker journal`.
- No reverse written per kind of action; the board ref never moves back.
- `u` and `U` stay out of the status keys' rows in `keyTable` (branch `shortcuts` edits them).
- New tests call `t.Parallel()`, except those that use a `*ForTest` hook, a seam or env.
- Commit messages end with `Co-Authored-By: Claude Code <noreply@anthropic.com>`.

## Review Focus

- A revert fails midway, `u` again finishes it, then `U`: the whole step is redone, not only
  the second try's part. (Task 4)
- An agent wrote to the board between the writes of one action, so it was not squashed: `u`
  takes back the action's writes only. (Tasks 1, 2)
- Undo of a creation that took a closed task's alias, then redo: each alias is held by one
  task at every end state. (Task 3)
- A batch where one task was removed since: the others are taken back, and the message counts
  the one left. (Task 2)
- A step whose subject is longer than the status bar: the outcome after it is still
  readable. (Task 4)

---

### Task 1: gitbug: a command's commits, read back as a step (u4/da7af52)

**Files:**
- Modify: `internal/gitbug/scope.go`
- Create: `internal/gitbug/step.go`
- Test: `internal/gitbug/step_test.go` (package `gitbug`, with the helpers of `journal_test.go`)

**Interfaces — produces:**

```go
// ScopeCommits is the board commits the scope closed last made, oldest first:
// the squash commit, or the scope's own writes. nil when it wrote nothing.
func (r *Repo) ScopeCommits() []string

type Step struct {
	Changes []task.TaskChange // net over all the commits; none for a task off the board
	Removed []Removal
}
type Removal struct{ ID, Head string }

func (r *Repo) ReadStep(commits []string) (Step, error)
func (r *Repo) Restore(id, head string) error // does nothing when the task is on the board
```

- [ ] **Step 1: failing tests**
  - `TestScopeCommits`, subtests: `squashed` → one hash, the board tip; `failed` (`End("", false)`
    after two writes) → two hashes, oldest first; `interleaved` (a second `Repo` writes between
    two writes of the scope) → two hashes, neither the other writer's; `nothing written` → nil,
    also right after a scope that wrote.
  - `TestReadStepIsNetOverItsCommits`: a failed scope sets the status twice on one task → one
    change, `Before.Status` pending, `After.Status` the last.
  - `TestReadStepLeavesOutOtherWriters`: the interleaved scope → no change for the other
    writer's task.
  - `TestReadStepFindsRemovedTasks`: squashed and unsquashed; `Removed` holds the id and the
    head the task had; `Changes` has nothing for it.
  - `TestRestore`: create with a comment, remove, `Restore` → the snapshot equals the one from
    before; `SetTitle` on it works; a second `Restore` is no error and changes no head. After it,
    `ReadStep` of the restoring commit gives a change with `Created` true.
- [ ] **Step 2:** `go test ./internal/gitbug -run 'ScopeCommits|ReadStep|Restore'` → FAIL, undefined.
- [ ] **Step 3: implement.** `end` records the hashes at each of its returns, also when the
  squash fails. `ReadStep` gives the packs of all commits together to one
  `newJournalReader(...).changes`. A removal is an id in `commitHeads` of a commit's parent
  that the commit lacks; when several commits remove it, the last head counts. `Restore` is
  `UpdateRef` from the empty head.
- [ ] **Step 4:** `go test ./internal/gitbug` → PASS.
- [ ] **Step 5:** commit `feat(gitbug): a command's commits, read back as a step`.

### Task 2: app: revert fields, places and statuses (d1/8442d93)

**Files:**
- Create: `internal/task/step.go`, `internal/app/revert.go`
- Modify: `internal/app/command.go` (`runScoped`)
- Test: `internal/app/revert_test.go`

**Interfaces:**
- Consumes: Task 1.
- Produces, in `internal/task`:

```go
// Step is one command, to be reverted later.
type Step struct {
	Commits []string
	Subject string // first line of its commit message without "tasker: "
}

type Left struct{ ID, Reason string }

type Reverted struct {
	Written []string // tasks and categories changed, removed ones included, in step order
	Left    []Left   // at most one per task, its first reason
	Pulled  []*Task  // parents pulled back, as they read now
	Instead string   // Task 3: "cancelled, it is already pushed", ... or ""
}

const (
	LeftChanged   = "changed since"
	LeftNoParent  = "the parent is gone"
	LeftStories   = "it has stories"
	LeftOpen      = "it has open subtasks"
	LeftNameTaken = "the name is taken"
)
```

- Produces, in `internal/app`:

```go
// LastStep is the step the last Command made; no Commits when fn wrote nothing.
// The heal before fn is not in it. Set also when fn failed.
func (a *App) LastStep() task.Step

// Revert puts back what step changed. It is called inside Command.
func (a *App) Revert(step task.Step, force bool) (*task.Reverted, error)
```

`Revert` returns what landed next to an error. After an `ErrReadBack` the result is complete.

- [ ] **Step 1: failing tests.** A helper `revert(t, a, step) (*task.Reverted, task.Step)` runs
  `Revert` in a `Command` with the subject `undo x`. Each row acts through `Command`, reverts,
  compares the board, then reverts the resulting step and compares with the board after the
  action.
  - `TestLastStep`: subject `done a1/…`; without the heal's commit; a failing `fn` that wrote
    gives its commits and subject; a `fn` that wrote nothing gives none.
  - `TestRevertFields`: title, description, status, labels added and removed, todo, order,
    parent, category, category name, category order, and a parent's `done` with its subtasks.
  - `TestRevertLeavesWhatChangedSince`: for title, description, status and place, another write
    between → value kept, `Left` has `LeftChanged`, the step's other fields are reverted. A
    label changed since never gives a `Left`.
  - `TestRevertPlace`: a reorder since does not stop a parent change from being reverted, and
    the old order key comes back; an order-only step does count it as changed; the old parent
    removed → `LeftNoParent`; the old parent now below the task → `LeftChanged`.
  - `TestRevertAlreadyBack`: nothing written, no `Left`. The same for a step of comments only.
  - `TestRevertStatusOverOpenSubtask`: redo of a `done` after someone opened a new subtask →
    `LeftOpen`, the parent is not done; the step's own subtasks are.
  - `TestRevertPullsBackClosedParent`: undo a subtask's `done` after the parent was closed →
    parent pulled back, in `Pulled`, one commit in all, and the next `Command` heals nothing.
    The same for undoing a move that puts open work under a parent closed since.
  - `TestRevertCategoryNameTaken` → `LeftNameTaken`.
  - `TestRevertInterleaved` (review focus): the action's scope is interleaved by a second app →
    its writes are taken back, the other's stay.
  - `TestRevertGoneTask` (review focus): a batch of three, one removed since → two written, one
    `Left` with `LeftChanged`. The same with an unreadable task (as the existing stub tests
    make one).
  - `TestRevertFailsMidway` (`SetWriteForTest`): the error comes back with what landed;
    `LastStep` has its commits; a second `Revert` of the same step finishes it.
- [ ] **Step 2:** `go test ./internal/app -run 'LastStep|Revert'` → FAIL, undefined.
- [ ] **Step 3: implement.** Plan every write against the healed board first, then write in the
  order of the spec's "How it is built". Decide statuses deepest first on the planned tree, so
  that a status left alone is seen by its ancestors. Write them with `writeAll`'s order
  (reopens shallowest first, closes deepest first), pull-backs with `pullBacks`; then
  `healFolded`, then `reloadAfterWrite`. A step with a removed or created task is Task 3: until
  then such a task gives nothing.
- [ ] **Step 4:** `go test ./internal/app` → PASS.
- [ ] **Step 5:** commit `feat(app): put back what a command changed`.

### Task 3: app: revert new tasks and categories (l5/dc04134)

**Files:**
- Modify: `internal/app/revert.go`, `internal/task/step.go`
- Test: `internal/app/revert_new_test.go`

**Interfaces — produces:**

```go
// OpenSubtasksError, in internal/task: reverting would cancel a task over
// this many open subtasks. App.Revert returns it wrapped together with
// ErrNeedsForce, before any write; force cancels them too.
type OpenSubtasksError struct{ Open int }
```

`Reverted.Instead` is one of `cancelled, it has subtasks`, `cancelled, it is already pushed`,
`cancelled, it has changed since`; for a category `closed, it is already pushed`,
`closed, it has changed since`. `it has subtasks` and the two `closed` texts are the plan's
**(call)**: the spec gives none.

- [ ] **Step 1: failing tests**, each row also redone:
  - `TestRevertNewTask`, a row per line of the spec's table, in its order: started since →
    `LeftChanged`, and the parent it pulled back stays pulled back; started and then a subtask →
    the same; closed subtasks only → cancelled without a question; open subtasks → error
    matching `ErrNeedsForce` and `OpenSubtasksError{2}`, board tip unchanged; forced → all three
    cancelled; pushed (`git push` of the board to a bare remote, as the `Pushed` tests do), and
    title, description, label, parent, category and comment changed → cancelled with its
    `Instead`; alias or order changed → removed; untouched → removed and its pulled-back parent
    is back in review.
  - `TestRedoNewTask`: same id, title, comments and alias as before; undo → redo → undo → redo
    works; with its alias given to another task → a new alias, the other keeps its own; already
    on the board → nothing written; after a cancel → reopened.
  - `TestRevertNewTaskAlias` (review focus): a creation that reclaimed a closed task's alias:
    undo → the closed task holds it; redo → the new task holds it and the closed one has none.
    After an undo that cancels, the new task keeps it and nothing is in `Left`.
  - `TestRevertNewCategory`: untouched → gone; pushed → closed; renamed → closed; with a story →
    `LeftStories`; redo brings it back or reopens it; redo while another has the name →
    `LeftNameTaken`, nothing written.
- [ ] **Step 2:** `go test ./internal/app -run 'RevertNew|RedoNew'` → FAIL.
- [ ] **Step 3: implement.** The creation rows are judged before anything is planned: a creation
  left alone returns with nothing written. Aliases are judged on the planned board: a task to be
  removed holds none, and an alias a task loses in this step is free. "Commented" compares the
  comment count with the step's `Comments`.
- [ ] **Step 4:** `go test ./internal/app` → PASS.
- [ ] **Step 5:** commit `feat(app): take back new tasks and categories`.

### Task 4: tui: `u` and `U` (i7/95eceea)

**Files:**
- Create: `internal/tui/undo.go`
- Modify: `internal/tui/command.go`, `model.go` (`Source`, `Model`), `keys.go`,
  `categories.go`, `create.go`; the `Source` adapter `internal/cli/tuisource.go` (`tuisource_test.go`
  tests it); `fixtures_test.go`
- Test: `internal/tui/undo_test.go` (fake source), `internal/cli/undo_test.go` (real app, keys
  sent to `tui.New` as in `tuisource_test.go`)

**Interfaces:**
- Consumes: `task.Step`, `task.Reverted`, `task.OpenSubtasksError`.
- Produces: `Source` gains `LastStep() task.Step` and
  `Revert(step task.Step, force bool) (*task.Reverted, error)`.

- [ ] **Step 1: failing tests**, `internal/tui`:
  - `TestFailedActionsNameTheirStep`: `newCategory`, `writeRename` and `writeCreate` with a
    failing source give the same summary subject as on success (a creation that made no task:
    `new "<title>"`).
  - `TestUndoLists`: three actions, `u u U u` revert the right steps; a new action empties redo;
    an action without commits changes neither list; a failed action with commits is a step.
  - `TestUndoSubject`: undo → `undo done a1/…`, redo → `redo done a1/…`, undo of that →
    `undo done a1/…`.
  - `TestUndoPassesOver`: an empty `Reverted` → the next step is reverted by the same press and
    the empty one is dropped; one with only `Left` → the warning, dropped, one step per press.
  - `TestUndoFailsThenFinishes` (review focus): an error keeps the step; the next `u` succeeds,
    and `U` then reverts a step with the commits of both tries. `ErrReadBack` moves the step to
    redo at once.
  - `TestUndoMessages`: every text of the spec's message table, with `; pulled back a1/…` and
    the `Instead` texts; both `nothing to …`.
  - `TestUndoLongSubject` (review focus): at width 60, the subject is cut with `…` and the part
    after `; ` or the reason shows whole.
  - `TestUndoAsksAboutSubtasks`: `close 2 unfinished subtasks too? y/n`; `y` reverts with force;
    `n` writes nothing and `u` asks again.
  - `TestUndoCursor`: on the first of `Written` that has a row; none → stays; marks, folds and
    filter as before.
  - `TestUndoKeys`: works on a header, an empty board and an unreadable row; bar hints `u undo`
    and, with Shift held, `U redo`, last and only with something in the list.
- [ ] **Step 2: failing tests**, `internal/cli`: `TestUndoEveryAction`, a row per writing
  action of `TestEachWritingActionIsOneCommandWithItsSubject`: keys, `u` → the board equals the
  one before, `U` → the one after (tasks and categories compared by every field but
  `PrevStatus`; a row of a comment expects `nothing to undo`). `TestUndoSeveralSteps`: four
  actions, `u`×4, `U`×4, comparing at each press.
- [ ] **Step 3:** `go test ./internal/tui ./internal/cli -run 'Undo|FailedActions'` → FAIL.
- [ ] **Step 4: implement.** `(*Model).command` pushes `LastStep()` on the undo list when it has
  commits, on failure too, and clears redo; undo and redo go through the same source call
  without that. Their summary is `render.Summary{Verb: "undo " + step.Subject}`, empty when
  nothing was written. The step made keeps the reverted step's `Subject`, and its `Commits` are
  those of the failed tries before it plus its own. In `keyTable`, group `groupEdit`: `u` with
  `win: "u U"`, help `undo / redo`, rank 16, `when: ctxAny`, `onStub: true`; `U` right below it,
  `joined: true`, shift rank 9.
- [ ] **Step 5:** `go test ./internal/tui ./internal/cli` → PASS, the key window tests at 80x24
  among them.
- [ ] **Step 6:** commit `feat(tui): u and U undo and redo`.

### Task 5: documentation (i7/95eceea)

**Files:** Modify `README.md` (the Editing key table and a paragraph below it), `CHANGELOG.md`
(`## Unreleased`), `docs/superpowers/specs/2026-11-27-tasker-go-rework-design.md`.

- [ ] README: the row `` `u` / `U` `` "undo / redo the last action made in this TUI"; the
  paragraph says: this session's own actions only, one press each, what others changed since is
  left alone, a new task disappears unless pushed or changed (then it is cancelled), comments
  stay.
- [ ] CHANGELOG: one `TUI:` entry saying the same in a sentence or two.
- [ ] Rework design, at "there is no undo command" and "There is no undo.": a note that the TUI
  has one since `2026-12-27-tui-undo-redo-design.md`.
- [ ] `go vet ./... && go test ./...` → PASS; then the Windows run of CLAUDE.md, in the
  background.
- [ ] Commit `docs: undo and redo in the TUI`.
