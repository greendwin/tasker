# tasker

## Task board

The project's own tasks live in this repository's tasker board (`refs/bugs/`). Run the
Go build from this checkout — `go run ./cmd/tasker <command>` — not the `tasker` on
`PATH`, which may still be the old Python mcp-tasker.

### Labels: how far a task has been worked out

Applied once tasker has its own `label` command (see the `polish` story); until then the
convention holds but is not yet on the board.

- `spec` — the design is settled; a story with it is ready to be planned.
- `plan` — the task carries an implementation plan, ready to execute.
- no label — a placeholder or a user-written ticket; brainstorm it first.

### Tasks created from specs and plans

- A spec is a story; each of its implementation plans is a subtask under it.
- Open stories for unbuilt specs go in category `features`; closed history stories for
  finished work get no category.
- The description is a short summary of the decisions, ending with the file it came from,
  by name only: `Spec: <file>.md §<section>` or `Plan: <file>.md`. File names are unique,
  and a finished file moves into `done/` without the task changing.
- Do not copy the full spec text in; the file stays the source of truth.

## Testing

Run the suite under both storages: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`.
