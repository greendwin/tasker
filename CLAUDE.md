# tasker

## Task board

Run the Go build from this checkout — `go run ./cmd/tasker <command>` — not the `tasker` on
`PATH`, which may still be the old Python mcp-tasker.

### Board layout

- Categories are milestones: `prototype` (what the functional prototype needs) and
  `after prototype`. A story whose work straddles the line is split in two.
- Every open task sits under a story; the root level holds only stories.
- Area stories (`sync: after the prototype`, `TUI`, `code health`, ...) are long-lived
  stories that group follow-ups by feature area. They never go to review as a whole.
  Follow-ups go under the matching area story, whoever files them (finalize-plan or an
  agent mid-work), never under the spec story they came from: an open subtask keeps a
  spec story out of review.

### Tasks created from specs and plans

- Open stories for unbuilt specs go in the milestone category their work belongs to;
  closed history stories for finished work get no category.
- Do not copy the full spec text in; the file stays the source of truth.

## Testing

Run the suite: `go test ./...`.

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
- Before superpowers:finishing-a-development-branch, run `/finalize-plan`.
<!-- tasker:end -->
