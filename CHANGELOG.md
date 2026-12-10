# Changelog

## Unreleased

- `tasker upgrade` moves a repository's tasks from the old `refs/bugs` storage onto the board, keeping every task, comment, author and timestamp, and the remotes' "already pushed" state. It keeps a bundle of the old refs in `<gitdir>/tasker/` first, resumes when rerun after an interrupt, and refuses any signed history. Old refs beside a board are now refused with the way out (`tasker upgrade`, or deleting leftovers) instead of "until migration is available".
- **Behaviour change:** a parent no longer finishes when its last subtask does, or when the last open task is moved, ordered or deleted out of it; close it yourself. Work picked back up beneath a closed or reviewed parent still pulls it back. A parent can go to review (`review --force` takes its open subtasks along), and `done --rev` closes a reviewed story with its tasks. Status commands accept parents and their subtasks in any order.
- Experimental: with `git config tasker.storage board`, a repository with no tasks yet keeps its whole board in one ref, `refs/tasker/data`, instead of one ref per task. Such a board cannot be shared yet (no sync), and repositories with existing tasks refuse the setting until `tasker upgrade` moves them onto the board. Any other `tasker.storage` value, a typo or `Board` included, is refused. tasker now refuses partial clones, reftable and SHA-256 repositories with a clear message.

## 0.4.0 — 2026-12-02

- Categories are their own entities, with a name, a place in the order and a stable id: `tasker cat new`, `cat rename`, `cat rm` (refused while any story uses one) and `cat list`. A category is addressed by its exact name or a unique prefix of at least three characters, and `tasker order` reorders categories when given only categories.
- **Breaking:** `tasker cat <ref> [<slug>]` is removed. File stories with `tasker move <ref>... --cat <cat>` and ungroup them with `--no-cat`; `new --cat` takes only an existing category.
- `tasker add <category> <title>` creates a story in that category; where a ref could be a task or a category, the task wins.
- In the TUI, `N` creates a category, `e` on a category header renames it and `J`/`K` there reorder categories; every category is shown, an empty one marked `empty`.
- `add`, `move` and `order` keep parents in step with their children: open work added or moved under a closed task reopens the chain above it, and moving the last open task out of a parent finishes it.
- Old `t:cat:<slug>` labels convert to categories on the first command that writes; slugs that differ only in case become one category, named as the earliest story spelled it. tasker 0.3 and older show a converted board's categories as stray root tasks, so upgrade every clone that shares the board.
- Tasks nest without a depth limit: a subtask can have subtasks of its own, as deep as you need.
- `tasker edit <ref>` with no flags opens the task in git's editor.
- `tasker -V` prints the version, like `--version`.
- A task moved out to the root keeps the category of the story it came from; one ordered to the root beside a story joins that story's category.
- `tasker list` drops its leading blank line and puts a blank line between category groups; pending rows no longer carry a blank marker column.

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
