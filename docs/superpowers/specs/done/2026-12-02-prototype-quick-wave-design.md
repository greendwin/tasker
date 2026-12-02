# Prototype quick wave — design

Date: 2026-12-02. Status: approved. Size: small changes.

## Intent

The functional prototype is the version a person can use from the CLI and an agent can
use in real projects: a complete replacement for the old Python tasker (mcp-tasker).
This wave fixes the small open prototype tickets and restores the old CLI habits the
user relies on. Large slices (MCP h7, sync f3, migration r7) and polish (a0: label,
comment, alias compact, completion, TODO) come after, each on its own.

## Goals

- **`move --delete <ref>…`** (old tasker had it; it exists for tasks created by
  accident). Removes the task's refs from this clone for real (git-bug `Remove`).
  Refused when the task already exists on a remote (any remote-tracking ref for it):
  "already pushed — cancel it instead". A task with subtasks is refused unless
  `--force`, which removes the whole subtree. The old parent settles afterwards as after
  a move. CLI only — no TUI key.
- **`reset` replaces `reopen`** (better name; old tasker's). CLI verb, help text, TUI
  hint bar. `reopen` stays as a hidden alias. `reset --force` also resets the task's
  subtasks to pending; without it only the named tasks change, as `reopen` does today.
- **`list --rev`** (z5): tasks awaiting review, with their ancestors for context. None:
  "No tasks awaiting review." No fallback to the full board.
- **`done --rev`** (o8): finishes every in-review task, plus any refs given.
- **`list <ref>…`**: only those tasks' subtrees; honours `--all`; not combinable with
  `--rev`.
- **Short flags**: `-d` for `--desc` on new/add/edit, `--details` as a hidden alias;
  `-t` for `--title` on edit.
- **`-e/--editor` on new/add**: create, then open the task in `$EDITOR`.
- **Editor format** (t6): `# title`, blank line, description — in `tasker edit`, `-e`, and
  the TUI's `E` (which today opens the description only). A deleted `# ` line leaves the
  title unchanged.
- **a7**: moving a story into a category always appends it at the category's end, also
  when it was already a root.
- **q6**: after a TUI move (reparent or category) the cursor follows the moved task.

## Non-goals

- `--json-output`, multi-word unquoted titles, `list --closed`, `add-many` (old features
  the user does not use).
- Delete in the TUI; propagating deletes to remotes.
- Labels (u8), and with it m1 and j7; TODO (o1); y4 (covered by j3).

## Approaches

Each item had one sensible way. For delete two were weighed: real removal of the local
refs (chosen — delete is for accidental creation, and a pushed task may simply stay) and
a synced `t:deleted` tombstone (survives sync, but heavier than the need).

## Left to the builder

- How "exists on a remote" is detected (remote-tracking refs for the entity).
- Exact message wording; how `list --rev` marks the ancestors it shows for context.
