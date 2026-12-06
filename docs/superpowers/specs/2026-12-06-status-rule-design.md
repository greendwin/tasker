# Status rule: parents are never closed for you — design

Date: 2026-12-06. Status: draft, builder-checked. Size: project. Story: c7/6c506e4.

## Intent

Today a parent's status is partly managed by tasker: finishing, moving or deleting the last
open subtask closes the parent and the chain above it. That has closed work that was never
built. S3 (k7/0c85d8f), S4 (h9/e1deb09) and polish (a0/b1d5e1c) each closed when their only
subtask (a `decide:` ticket) finished. A story's own work is not always a subtask, so
"all children closed" does not mean "the story is finished".

The user wants parents closed only by someone saying so, while keeping the board
consistent: a closed story must never hide open work. Parents may also go to review, which
means "the whole story is awaiting finishing"; `done --rev` then closes it with its tasks.

The user prefers quality over speed. This wave settles the status model before S2
(one board commit per command), because S2 squashes whatever writes a command makes and
this design changes which writes those are and in what order.

## The rule

Statuses have three ranks: **open** (pending, in-progress) < **in review** < **closed**
(done, cancelled).

> A task is never further along than the work beneath it.

- A closed task has only closed descendants.
- A task in review has only descendants in review or closed.
- Pending and in-progress are the same rank: a pending parent over in-progress children is
  fine, and nothing moves a parent from pending to in-progress.

Two consequences, and only these two, ever move a parent:

1. **Moving a task ahead is checked.** `done`, `cancel` or `review` on a task whose
   descendants would be behind it is refused, naming that work. With `--force`, the work
   is carried along: `done --force` / `cancel --force` close the open descendants (as
   today, including those in review), and `review --force` moves the pending and
   in-progress descendants to review. Descendants already at or past the target are left
   alone.
2. **A task falling behind pulls its ancestors back, only as far as needed.** When a write
   leaves a task behind an ancestor, every ancestor ahead of it drops to that task's rank:
   to **in review** when the task is in review, to **in-progress** when it is open. Nearest
   first; an ancestor not ahead of the task stops the walk, since everything above it
   already satisfies the rule against it. Example: story R and its task A are done, A's
   subtask x is done; `review x` moves A and R to review ("the story awaits finishing
   again"). A pending or in-progress ancestor is never touched (same rank as open work).
   This happens when a status is lowered (`start`, `reset` or `review` under a closed
   ancestor; `start`/`reset` under one in review), when a task is added under a parent in
   review or closed, and when work is moved or `order`ed under one.

Nothing closes a parent or moves it into review by itself. These auto-closes go away:

| Today | After |
|---|---|
| closing the last open subtask closes the parent, and up the chain (`cascade`, `internal/app/status.go`) | parent unchanged |
| moving or `order`ing the last open task out of a parent closes it (`settleAfterMoves`, `internal/app/move.go`) | old parent unchanged |
| `move --delete` of the last open task closes the parent | parent unchanged |
| heal: a parent in review with all subtasks closed is set to done (`healReviewParents`, `internal/task/board.go`) | valid; left alone |
| `review` refuses any task with subtasks (`ReviewParentError`; the TUI checks it separately in `internal/tui/status.go`) | allowed under the rule above |

Kept as they are: `reset --force` resets every descendant; cancelling a parent with
`--force` cancels its open work; a parent left with no subtasks keeps its status.

### Heal

Heal enforces the rule on data that breaks it (older tasker, a merge, a hand edit, git-bug
used directly) with the same "only as far as needed" drop: a task ahead of its least
advanced child drops to that child's rank (closed over in-review work → in review; closed
or in review over open work → in-progress). Parents are judged deepest first, against
their children as already repaired, so one pass settles a chain. Each repair is one line
in the usual repair output (`task <id>: has open work beneath it, set to in-progress` or
similar). This
replaces `healReviewParents` and settles x6/cf986ea: add, move and order no longer need to
judge an already inconsistent parent, because heal runs first.

## One command, one plan

A status command takes several refs (`done a b c`), `--rev` adds every task in review, and
the TUI applies a key to a marked batch. Today the CLI checks and writes **one ref at a
time** (`runStatus`, `internal/cli/status.go`), so `done P c` is refused for P while its
child c is still open, even though c is in the same command. Ref order must not matter.

The app layer gets one call that takes the whole set (shape left to the builder; e.g.
`SetStatuses(refs []string, s task.Status, force bool)`), used by the CLI and the TUI:

1. **Collect** the targets: the named refs, plus every task in review with `--rev`, plus,
   with `--force`, the descendants the force carries.
2. **Add the pull-backs** (consequence 2) for every target that is lowered, computed on the
   board with all targets applied. Example: `review --force R x` with R pending, its task A
   done and A's subtask x done: x is lowered to review, so A is pulled back to review,
   under R's new review status.
3. **Judge against the end state.** Each named task is checked against the board as it will
   be after the whole command, targets and pull-backs applied: a descendant that is also a
   target counts at the target status. A refusal refuses the whole command before anything
   is written, naming every task that is behind (today's `NeedsForceError` rendering,
   extended to review).
4. **Write in a safe order.** First the moves back (lowered targets and pulled-back
   ancestors), shallowest first; then the moves ahead, deepest first. Every state in
   between then satisfies the rule, so a failure part way leaves a valid board with the
   writes so far. S2 later folds the writes into one commit.

`move` and `order` already plan a batch (`settleAfterMoves`). They keep that shape with only
the pull-back half left. `add` pulls back the new task's ancestors.

### Output

Headlines stay one per named task. The context tree marks (`<<<`) every task the command
changed, including the descendants a force carried and the ancestors it pulled back.
For `add`, `move` and `order`, which today do not show the parents they change, the pulled-back
ancestors are drawn and marked too (m6/fcc4049, reduced to this case, since nothing closes
any more).

## The plan skills

`~/.claude/skills/finalize-plan/SKILL.md` (outside the repo, not committed):

- **Step 3, set review:** review the tickets with commits and the plan task. **The story goes
  to review only when its whole spec is finished**: the same check step 5 uses to move the
  spec into `done/` (every part of the spec covered by a task in review or done). A story
  whose spec still has unbuilt parts (later slices, plans not yet written) stays in
  progress, even when every subtask it has today is in review. When the story qualifies,
  one call reviews it with the rest (`review <tickets> <plan> <story>`), relying on the set
  semantics above. Still never `--force`, which would pull unrelated open subtasks into
  review. Steps 3 and 5 therefore share the spec check; the builder may reorder them.
- **Step 4:** follow-ups stay new root stories. The reason becomes "an open subtask keeps the
  story out of review".
- **Step 5:** a citing story counts as covered when the story itself is in review or done.
- **Step 7:** the after-merge command lists the tickets, plan tasks and any stories set to
  review, by `alias/id`. Nothing closes by itself any more; a story not reviewed stays open
  after merge, and the report says which stories await later plans.
- **Common mistakes:** drop "running review on the story … tasker refuses it"; add "using
  `--force` on review".

`~/.claude/skills/prepare-plan/SKILL.md`: the model is unchanged. Step 5 already starts
pending ancestors because nothing advances a parent. Only its wording about parents
following children is checked.

Both skills also take e3/88fa4ba's remaining part: write tasks as `alias/id` the way `view`
prints it (plan headings, descriptions, `Found by: … while doing <alias/id>`, report lines).
The CLAUDE.md half of e3 is already done.

## Documentation

- `README.md`: the paragraph "Closing and reopening carry upward …" and "Review is for
  leaves …" are rewritten to describe the rule.
- `internal/cli` help: `root.go`'s "Finishing the last open task under a parent finishes the
  parent too …", and the `done`/`cancel`/`review`/`reset` long help, including a
  `--force` flag and help for `review`.
- `2026-11-27-tasker-go-rework-design.md` §Status: "Parent auto-close" and "The cascades in
  the other directions" marked superseded by this design, as the categories round did for
  §Hierarchy.
- `CHANGELOG.md` under the unreleased section: a behaviour change. Parents no longer
  close by themselves; parents can be reviewed.

## Goals

1. The rule above holds after every command and every heal, under both storages.
2. No command closes or advances a task it was not asked to (except what `--force` carries).
3. Status commands and TUI batches give the same result for any order of their refs.
4. `review` works on parents, with `--force`; `done --rev` closes reviewed stories with their
   tasks.
5. finalize-plan reviews a story only once its whole spec is finished; both skills write
   `alias/id`.
6. README, help, the go-rework spec and the changelog describe the new behaviour.

## Non-goals

- S2 (one commit per command): the next wave, planned once this one's write order is fixed.
- Deriving parent status on read instead of storing it: rejected. The user wants a story's
  own status to carry meaning ("the story itself is finished"), which a derived status
  cannot.
- Nicer multi-task output (n6/8014e66): unchanged here.
- A marker for "all subtasks closed but story open": not wanted now; review covers the
  workflow.

## Anti-goals

- A parent closing or going to review because of something done to its children.
- A refusal depending on the order the refs were typed.
- A crash part way through a command leaving a closed task over open work.

## Approaches considered

- **Derived status** (w0/ff29188): parent status computed from children. Removes all
  parent writes, but cannot express a story that is open over finished subtasks, which is
  exactly what was lost on k7, h9 and a0. Rejected; w0 cancelled as superseded.
- **Manual status with no rule:** no auto-close and no reopen. Simplest, but lets a done
  story hide open work after an `add` or a merge. Rejected.
- **The rule (chosen):** parents close only when asked; the invariant is protected by
  refusing (or `--force`) on the way up and pulling back on the way down; heal repairs
  desync.

## Testing

Under both storages (`go test ./... && TASKER_TEST_STORAGE=board go test ./...`):

- Finishing, cancelling, moving out, `order`ing out and `move --delete`ing the last open
  subtask leaves the parent's status unchanged.
- `review P` with open descendants is refused, naming them; `review --force P` moves them to
  review; already in-review and closed descendants are untouched.
- `done P c` and `done c P` give the same result; likewise with deeper chains, `--rev` mixed
  with named refs, and TUI marked batches in either selection order.
- `done --rev` with a story, a task and a subtask all in review closes all three.
- `start`/`reset` on a child under a closed or in-review chain pulls the ancestors ahead of it
  back to in-progress; `review` on a child under a closed chain pulls them back to review;
  the walk stops at the first ancestor not ahead; pending/in-progress ancestors untouched.
- `review --force R x` (R pending, A and x done) ends with R, A and x in review.
- `add` under a closed or in-review parent, and `move`/`order` of open work under one, pull
  the chain back; the CLI tree marks those ancestors.
- Heal: closed over open → in-progress, closed over in-review → in review, in review over
  open → in-progress, at several depths, in one pass; in-review over all-closed is left
  alone.
- A write failure part way through a forced close or a pull-back leaves a board on which the
  rule holds (fault-injecting repo, as the existing partial-failure tests do).

## Left to the builder

- The shape of the app's set call and how `CheckStatus`/`SetStatus` fold into it.
- Whether `move`'s and `status`'s pull-back share one helper (likely).
- The exact refusal and repair wording; the refusal for review should read like today's
  open-subtasks refusal.
- The TUI's confirmation text for a forced review (today: "close %d open subtasks too?").
