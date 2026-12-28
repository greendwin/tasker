<!-- tasker:begin -->
## Tasks (tasker)

This repository's tasks are on its tasker board (`refs/tasker/data`); use the `tasker` CLI
or its MCP tools.

- Name a task as `alias/id`, the way `tasker view` prints it (`y1/527a4fb`). Aliases are
  reused; every command resolves `alias/id` by the id.
- A spec (`docs/superpowers/specs/<file>.md`) is a story; each of its plans
  (`docs/superpowers/plans/<file>.md`) is a subtask `plan: <slug>` under it, except that a
  plan implementing exactly one leaf subtask uses that subtask. Descriptions end with
  `Spec: <file>.md §<section>` or `Plan: <file>.md`, by file name only.
- Labels: `spec`, the design is settled and the story is ready to plan; `plan`, the task
  carries an implementation plan and is ready to execute; none, brainstorm it first.
- Follow-ups found while working go under the story they came from, unless this file's
  own rules say otherwise.
- Never run `tasker done`: the user marks tasks done after the merge.

When to update the board:

- After superpowers:writing-plans saves a plan, run `/prepare-plan` on it.
- When a plan task's commit lands, `tasker review` the tickets named in its heading.
- When a story's last open subtask goes to review, `tasker review` the story too, but only
  if all of its work is finished; tasker never does it for you. Otherwise leave it in progress.
- Before superpowers:finishing-a-development-branch, run `/finalize-plan`.
<!-- tasker:end -->
