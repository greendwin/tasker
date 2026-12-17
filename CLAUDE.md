# tasker

## Task board

The project's own tasks live in this repository's tasker board (`refs/tasker/data`). Run
the Go build from this checkout — `go run ./cmd/tasker <command>` — not the `tasker` on
`PATH`, which may still be the old Python mcp-tasker.

### Naming tasks

Commit messages, task descriptions, specs and plans name a task as `alias/id`, the way
`tasker view` prints it (`y1/527a4fb`), or by id. Aliases are reused, so they are only for
typing and for talking to the user; every command accepts `alias/id` and resolves it by the
id.

### Labels: how far a task has been worked out

Applied once tasker has its own `label` command (see the `polish` story); until then the
convention holds but is not yet on the board.

- `spec` — the design is settled; a story with it is ready to be planned.
- `plan` — the task carries an implementation plan, ready to execute.
- no label — a placeholder or a user-written ticket; brainstorm it first.

### Board layout

- Categories are milestones: `prototype` (what the functional prototype needs) and
  `after prototype`. A story whose work straddles the line is split in two.
- Every open task sits under a story; the root level holds only stories.
- Area stories (`sync: after the prototype`, `TUI`, `code health`, ...) are long-lived
  stories that group follow-ups by feature area. They never go to review as a whole.
  finalize-plan files follow-ups under the matching area story, never under the spec
  story they came from: an open subtask keeps a spec story out of review.

### Tasks created from specs and plans

- A spec is a story; each of its implementation plans is a subtask under it.
- Open stories for unbuilt specs go in the milestone category their work belongs to;
  closed history stories for finished work get no category.
- The description is a short summary of the decisions, ending with the file it came from,
  by name only: `Spec: <file>.md §<section>` or `Plan: <file>.md`. File names are unique,
  and a finished file moves into `done/` without the task changing.
- Do not copy the full spec text in; the file stays the source of truth.
- Plans never change a ticket's status in a commit step. Executed tickets go to review
  through finalize-plan, and the user marks them done after merge (g1/7cdc779).

## Testing

Run the suite: `go test ./...`.
