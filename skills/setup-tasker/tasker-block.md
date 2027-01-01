<!-- tasker:begin -->
## Tasks (tasker)

This repository's tasks are on its board, `refs/tasker/data`: use the `tasker` CLI or MCP tools.

- Name a task as `alias/id`, the way `tasker view` prints it (`y1/527a4fb`). Aliases are
  reused; every command resolves `alias/id` by the id.
- A spec is a story; each of its plans is a subtask `plan: <slug>` under it, except that a
  plan implementing exactly one leaf subtask uses that subtask. They are written in
  `docs/superpowers/{specs,plans}/`, unless this file names other folders. Descriptions end
  with `Spec: <file>.md §<section>` or `Plan: <file>.md`, by file name only.
- The spec or plan is a file on that task; `docs/superpowers` is git-ignored and holds working
  copies: never commit them. Once the user approves one, and after every change, run
  `tasker attach <alias/id> <path> --update`. Before using one, take the task's copy:
  `tasker files <alias/id> <number> --save <folder>/`.
- Labels: `spec`, the design is settled and the story is ready to plan; `plan`, the task
  carries an implementation plan and is ready to execute; none, brainstorm it first.
- Follow-ups found while working go under the story they came from, unless this file's
  own rules say otherwise. Label each: `tasker label <alias/id> --add followup`.
- Never run `tasker done`: the user marks tasks done after the merge.

When to update the board:

- After a plan is saved (by superpowers:writing-plans or otherwise), run `/prepare-plan` on it.
- End a commit's subject with its ticket, `(y1/527a4fb)`. When a plan task's commit lands,
  `tasker review` the tickets named in its heading.
- When a story's last open subtask goes to review, `tasker review` the story too, but only
  if all of its work is finished; tasker never does it for you. Otherwise leave it in progress.
- Before finishing a branch (superpowers:finishing-a-development-branch), run `/finalize-plan`.
<!-- tasker:end -->
