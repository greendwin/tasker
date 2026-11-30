# Changelog

## 0.2.0 — 2026-11-29

- `tasker move <ref>... --parent <ref> | --root` reparents one or more tasks, or moves them to the root.
- `tasker order <anchor> <ref>...` groups siblings directly after an anchor; `--front` leads them to the front. Naming tasks that are already in place says so instead of writing anything.
- Siblings keep a stable order that survives merges; tasker spreads the order keys out again when two neighbours leave no room between them.
- Repairs: `view` names the labels that would fix a damaged task, and any command that writes repairs the board first, including filling in a missing order key.
- A reserved label set twice now resolves to whichever operation set it last, the same on every clone.
- README: a guide for moving over from mcp-tasker — uninstalling it, `PATH`, reading old `.tasker/` repositories with `uvx`, and agent setup.
- Bug fixes: naming the same task twice in one `order` costs one write, an anchor that is also one of the moved tasks is refused by name, empty `t:` labels no longer displace real values, aliases printed by `move` and `order` are stripped of control characters.

## 0.1.0 — 2026-11-29

First release of tasker on git-bug: the task list lives in the repository under `refs/bugs`, versioned with the code and carried by every clone.

- Three levels — story, task, subtask — with stories optionally grouped under a category.
- Five statuses with `start`, `review`, `reopen`, `done` and `cancel`; finishing the last open child finishes its parent, and reopening work reopens the chain above it. `done` and `cancel` take `--force`.
- Tasks are addressed by short aliases such as `a1`, by id, or by any unambiguous id prefix.
- `tasker list [--all]` prints the tree grouped by category; `tasker view <ref>` prints one task with its description, labels, subtasks and comments, and reports any repairs the board needed.
- `tasker new` creates a story, `tasker add` a task beneath another; `tasker edit` changes a title or description (`--desc ""` clears it); `tasker cat` sets or clears a story's category.
- `--color=auto|always|never` on every command, and `NO_COLOR` is honoured.
- The git identity is taken from `user.name` and `user.email` the first time tasker writes.
