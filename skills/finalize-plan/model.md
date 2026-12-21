# The board model

How superpowers specs and plans map onto tasker tasks. prepare-plan and finalize-plan
share this file; keep both copies identical.

| File | Task | Linked by |
|---|---|---|
| spec `docs/superpowers/specs/[done/]<name>.md` | story (a spec may have several) | description ends `Spec: <name>.md [§sections]` |
| plan `docs/superpowers/plans/[done/]<name>.md` | the plan task | description ends `Plan: <name>.md` |
| plan heading `### Task N: … (k2/1a2b3c4, i9/5d6e7f8)` | the tickets that task implements | `alias/id` in the heading; each ticket's description ends `Plan: <name>.md §Task N` |

**Which task is the plan task.** A plan that implements exactly one leaf subtask (one
slice, one ticket): that subtask is the plan task, its description ends
`Plan: <name>.md`, and the plan's headings carry no `alias/id`. A plan that implements
several subtasks: a subtask `plan: <slug>` under the story is the plan task, with the
description `Plan: <name>.md`, and each covered ticket is linked from the plan heading
(`### Task N`) of the task that implements it, its description ending
`Plan: <name>.md §Task 1, 3` (every number, no ranges). Only the plan task carries the
bare `Plan:` line.

**Naming.** Write every task as `alias/id`, the way `tasker view` prints it
(`y1/527a4fb`). Aliases are reused, so a bare alias can name another task later; every
command accepts `alias/id` and resolves it by the id.

**Citations.** Tasks cite files by name only, so moving a file into `done/` changes no
task; match a citation by its file name. `Spec:` and `Plan:` lines are always a
description's last lines, `Spec:` first: when you add to a description, keep them last.
Write descriptions with real newlines, not `\n`.

**Labels.** The story gets `spec`; the plan task and every linked ticket get `plan`.
