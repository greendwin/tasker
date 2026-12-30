---
name: prepare-plan
description: Use when a superpowers spec and its implementation plan are written and approved but not yet executed, and the tasker board should match them - every spec bullet needs a subtask under its story, and every subtask the plan implements needs a link to the plan and to be marked in progress. The counterpart of finalize-plan, which runs after execution.
---

# Prepare Plan

Make the board match a spec and a plan before the plan runs, so that `finalize-plan` can
later find every task the plan touched, and mark the planned work in progress. No product
code; the only status change is `start` (`review` and `done` belong to execution and after).

Run `tasker`, or the command the repository's CLAUDE.md names for it. Pass
`--color never` on every call. The repo's CLAUDE.md conventions for stories, categories
and descriptions apply and override anything here.

## The model

Read [model.md](model.md) before step 1: how specs, plans and plan headings map onto
stories, plan tasks and tickets, and how tasks are named and cite files.

## Steps

**1. Read.** The plan (argument, or the one this session wrote), its `**Spec:**` line, the
spec, the repo's CLAUDE.md (or AGENTS.md, wherever its tasker block is). Find the story: `list --all`, then `view` the story whose
description cites the spec, and `view` each of its subtasks. No story → create one per
CLAUDE.md, citing the spec, and say so.

**2. Cover the spec.** Coverage is **by section, by citation**: a task covers the spec
sections its `Spec:` line cites, and the description stays a short summary (never copy
spec text in to "cover" it). Walk the spec's sections top to bottom. Every section that
describes *work* - goals, design decisions, slices, testing, open questions, "left to the
builder" - is either cited by some subtask's `Spec:` line (the story's own `Spec:` line
doesn't count), or named by the spec as belonging
to another story (non-goals, later stories) - name that story. Otherwise it is a **gap**.
Facts, rejected approaches, anti-goals and wording are not work.

Constraints are placed on the task(s) whose plan must honour them - check the plan's
Global Constraints carry them; a missing one is a suggestion (step 6), not a board change.

Fix a gap the smallest way:
- the section belongs with an existing subtask → add it to its `Spec:` line
  (`§S3, §Testing`);
- a cited section is broader than the subtask (it also holds other subtasks' work) →
  narrow the citation to the subsections it really covers;
- no subtask fits → `add <story> "<title>" --desc "<one-line summary>` + blank line +
  `Spec: <name>.md §<section>"`. Cut new subtasks along the plan's tasks, so that step 3
  links each to the plan task that builds it.

**3. Link the plan.** Decide the plan task (see the model). Then, for each `### Task N`:
which subtask does it implement? Several subtasks → put their `alias/id` in the heading
`### Task N: <title> (k2/1a2b3c4, i9/5d6e7f8)` and end each one's description with
`Plan: <name>.md §Task N` - every number listed, no ranges (`§Task 1, 2, 5`). A plan task
that implements no subtask (docs, final checks) stays without `alias/id`s. A subtask the
plan implements but the board lacks → create it, then link it; a new task can carry its
`Plan:` line in `add --desc` already. A missing plan task →
`add <story> "plan: <slug>" --desc "Plan: <name>.md"`.

**4. Labels.** The story gets `spec`; each linked subtask and the plan task get `plan`
(`label <alias/id>... --add plan`).

**5. Start.** `start` every **pending** task the plan will implement, in one call
(`start <alias/id list>`): the plan task, and each subtask linked to it in step 3 -
including any created in steps 2-3. Leave the story as it is: a pending story over work in
progress is fine.

Leave every other task as it is. In review or done → finished by earlier work, and
`start` would reopen it. Already in progress → nothing to do. Subtasks only covered by the
spec (no `§Task N` link) and tasks of other stories → stay pending.

**6. Ask, don't change,** for anything outside this spec/plan pair: a story in a
category CLAUDE.md would not choose, tasks of other stories, renames. Report them as
suggestions with the exact command.

Look for related tasks outside the story too: in `list`, the open root stories, and the open
tasks under other stories, whose title or description names a problem, command, function
or file that this spec or plan changes (an old bug the plan fixes, say). `view` the ones
whose title comes close. Report each with what relates it and the command that would link
it (`tasker move <alias/id> --parent <story>`), or say there are none. Never move, edit or
start one.

**7. Commit** plan heading edits only (board changes are not files):
`git add <plan file>` then `docs: link <plan name> tasks to the board`. No heading
edits → no commit.

**8. Report**, in this order:
1. **Changes made** - each tasker command run, each file edit, the commit sha.
2. **Coverage** - one line per spec section: `§Section → alias/id(s)` (or `→ other story y2/527a4fb`,
   or `→ not work`). Gaps that were filled are marked `(new)` or `(desc extended)`.
3. **Plan links** - plan task `alias/id`; `Task N → alias/id list` for each plan task.
4. **Suggestions** - things step 6 left for the user, with commands; related tasks outside
   the story, or `none`.

## Common mistakes

- Extending descriptions with spec rules until they restate the spec - cite the section
  instead; the spec file stays the source of truth.
- Marking a section covered because a subtask's *title* is near it, while its `Spec:` line
  cites a different section.
- Putting `Plan: <name>.md` (no `§Task N`) on several subtasks - finalize-plan then finds
  several plan tasks. Only the plan task carries the bare line.
- Adding a new line after `Spec:`/`Plan:` instead of above them.
- Creating subtasks for non-goals or later stories instead of naming the story they belong to.
- Moving categories or editing other stories without asking.
- Starting a task in review or done, or a subtask the plan does not implement.
- Any status change other than `start` - `review` and `done` are finalize-plan's and the user's.
