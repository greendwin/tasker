# Changelog

## 0.3.0 — 2026-11-30

- `tasker tui` shows the task tree full-screen, with folding categories and a detail panel beside the tree, and redraws on its own when the tasks change, including from another terminal or worktree.
- In the TUI, mark rows with `space` and act on them together: change status, create tasks and edit titles from a one-line prompt, set a story's category, reparent with `m`, and reorder among visible siblings with `J`/`K`. Closing a task with open subtasks asks first.
- Descriptions, and new tasks with `ctrl+e`, open in git's editor (`GIT_EDITOR`, `core.editor`, `VISUAL`, `EDITOR`), started without a shell.
- README: a section on the TUI and its keys.

## 0.2.1 — 2026-11-30

- `tasker --version` prints the release the binary was built from, taken from its git tag, instead of `dev`; a build off an untagged commit prints a Go pseudo-version.
- `CHANGELOG.md` records what changed in each release, starting from 0.1.0.

## 0.2.0 — 2026-11-29

- `tasker move <ref>... --parent <ref> | --root` reparents one or more tasks, or moves them to the root.
- `tasker order <anchor> <ref>...` groups siblings directly after an anchor, and `tasker order --front <ref>...` leads them to the front of their siblings. Naming tasks that are already in place says so instead of writing anything.
- Siblings keep a stable order that survives merges; tasker spreads the order keys out again when two neighbours leave no room between them.
- Repairs: `view` names the labels that would fix a damaged task, and any command that writes repairs the board first, including filling in a missing order key.
- A reserved label set twice now resolves to whichever operation set it last, the same on every clone.
- README: a guide for moving over from mcp-tasker — uninstalling it, `PATH`, reading old `.tasker/` repositories with `uvx`, and agent setup.
- Bug fixes: an empty `t:` label no longer displaces a task's real parent, category, alias or status.

## 0.1.0 — 2026-11-29

First release of tasker on git-bug: the task list lives in the repository under `refs/bugs`, versioned with the code and carried by every clone.

- Three levels — story, task, subtask — with stories optionally grouped under a category.
- Five statuses with `start`, `review`, `reopen`, `done` and `cancel`; finishing the last open child finishes its parent, and reopening work reopens the chain above it. `done` and `cancel` take `--force`.
- Tasks are addressed by short aliases such as `a1`, by id, or by any unambiguous id prefix.
- `tasker list [--all]` prints the tree grouped by category; `tasker view <ref>` prints one task with its description, labels, subtasks and comments, and reports any repairs the board needed.
- `tasker new` creates a story, `tasker add` a task beneath another; `tasker edit` changes a title or description (`--desc ""` clears it); `tasker cat` sets or clears a story's category.
- `--color=auto|always|never` on every command, and `NO_COLOR` is honoured.
- The git identity is taken from `user.name` and `user.email` the first time tasker writes.
