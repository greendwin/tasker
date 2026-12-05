# tasker

tasker keeps a project's task list inside the project's own git repository.
A task is a [git-bug](https://github.com/git-bug/git-bug) entity, so the list
is versioned with the code, travels with a clone, and needs no server and no
account.

## Installing

```
go install github.com/greendwin/tasker/cmd/tasker@latest
```

tasker is a single binary and takes no configuration. It reads `user.name` and
`user.email` out of git config the first time it writes, and remembers the
identity it made from them.

What changed in each release is in [CHANGELOG.md](CHANGELOG.md).

## Coming from mcp-tasker

This tool replaces [mcp-tasker](https://github.com/greendwin/mcp-tasker), and both
install a command named `tasker`. Whichever comes first on your `PATH` hides the
other, so keep only this one. Uninstall mcp-tasker with the one of these that
matches how you installed it:

```
uv tool uninstall mcp-tasker
pipx uninstall mcp-tasker
pip uninstall mcp-tasker
```

Then put Go's bin directory on `PATH`: `$(go env GOPATH)/bin`, which is
`%USERPROFILE%\go\bin` on Windows, or `GOBIN` if you have set it. `command -v tasker`
(`where.exe tasker` on Windows) tells you which `tasker` runs; a shell that was already
open may remember the old one until you run `hash -r` or open a new one.

### Repositories that still have `.tasker/`

tasker does not read mcp-tasker's `.tasker/` files. Run mcp-tasker on demand instead,
with `uvx`, which comes with [uv](https://docs.astral.sh/uv/) and installs nothing
globally:

```
uvx --from mcp-tasker==1.8.1 tasker list
```

If you use it often, save a wrapper as `~/.local/bin/tasker-legacy`, or anywhere else
on your `PATH`, and make it executable with `chmod +x`:

```
#!/bin/sh
exec uvx --from mcp-tasker==1.8.1 tasker "$@"
```

or, on Windows, `tasker-legacy.cmd`:

```
@uvx --from mcp-tasker==1.8.1 tasker %*
```

### Agents

tasker has no MCP server yet, so an agent configured to run `tasker mcp` has to call
mcp-tasker instead. If you registered it with mcp-tasker's own instructions, remove
that entry first, since the name is already taken:

```
claude mcp remove tasker
claude mcp add tasker -- uvx --from mcp-tasker==1.8.1 tasker mcp
```

or, in `.mcp.json`:

```json
{
  "mcpServers": {
    "tasker": {
      "command": "uvx",
      "args": ["--from", "mcp-tasker==1.8.1", "tasker", "mcp"]
    }
  }
}
```

### Importing

`tasker upgrade` will import a `.tasker/` tree into git-bug and print a table from the
old ids to the new aliases. It is not built yet. Until it is, nothing is converted, and
`.tasker/` stays exactly as it is.

## Where the tasks live

In the repository you run it from. Each task is one git-bug entity under
`refs/bugs/`, which is ordinary git data: it is committed, it is pushed and
fetched like any other ref, and `git bug` or any other git-bug client can read
it. tasker finds the repository the way git does, so it works from a
subdirectory and from a linked worktree.

Everything tasker needs beyond a title and a description it stores in labels
under the prefix `t:`:

| label | what it holds |
| --- | --- |
| `t:alias:` | the short ref a task is addressed by |
| `t:ord:` | where it sits among its siblings |
| `t:parent:` | the task it belongs to |
| `t:status:` | pending, in progress, in review, done or cancelled |
| `t:kind:` | what a bug is: `t:kind:category` marks a category, which is a bug of its own |
| `t:cat:<category id>` | the category a story is grouped under, by the id of the category's bug |

The whole `t:` prefix is reserved. Those labels are never shown to you, and
category names are plain display text, so a name never becomes a label.

## Nesting

A story, a task beneath it, a subtask beneath that, and as many levels below
as the work needs. Only a story carries a category; everything below one is grouped by
the story it belongs to, and a task moved out to the root takes that story's
category with it.

## Categories

A category is a stored entity with a name, a place in the order and a stable id,
not just a tag on a story. It is made explicitly with `tasker cat new`; a
mistyped name on `new --cat` is refused rather than creating one. A category
keeps its place when it is reordered and survives being empty, and it goes away
only through `tasker cat rm`, which refuses while any story, open or closed,
still uses it.

Wherever a command takes a category, it resolves by exact name or by a unique
prefix of at least three characters. Where a ref could be either a task or a
category (`add`, `move --parent`, `order`), the task wins. `tasker list` hides a
category with no visible stories unless `--all` is given; the TUI always shows
every category, an empty one marked `empty`.

### Upgrading to first-class categories

Older boards kept the category as a slug label, `t:cat:<slug>`. Those convert on
the first command that writes: each slug becomes a category (an existing
category with the same name is reused, and slugs that differ only in case
become one) and its stories are repointed. No action
is needed, but upgrade every clone: tasker 0.3 and earlier shows the category
bugs as stray root tasks, and `tasker cat <ref> [<slug>]` is gone, replaced by
the commands below.

## Five statuses

| marker | status |
| --- | --- |
| `[ ]` | pending |
| `[~]` | in progress |
| `[~] **review**` | in review |
| `[x]` | done |
| `[x]` | cancelled, which also dims the whole row |

`tasker list` hides closed tasks and prints pending ones with no marker;
`tasker list --all` shows both.

Closing and reopening carry upward. Finishing the last open task under a parent
finishes the parent, and the story above it; picking a finished task back up
puts the chain above it back to in progress, as far as the first ancestor that
was already open. Adding a task under a finished one, or moving open work under
it, picks the chain back up the same way; moving the last open task out of a
parent finishes it, and `order` pulling a task across parents does the same. A
parent left with no subtasks keeps its status. Closing a task that still has
open work beneath it is refused unless `--force` is given, which carries that
work with it.

Review is for leaves: only a task without subtasks goes to review, and
`review` refuses a parent. A parent's status follows its subtasks — in
progress while work is open beneath it, done once all of it is done or
cancelled — so `done --rev` finishes the leaves and their parents close with
them.

## Refs

A task is addressed by its alias: a letter and a digit, like `j4`. There are
260 of those, and when they are all in use a new task takes the alias of the
oldest closed task that holds one — closed work is work you no longer address.
A task that has lost its alias is addressed by the first seven characters of
its id, which is also what every command accepts, along with any unambiguous
prefix of one. Only when no closed task holds a short alias does tasker move
into the three-character space, `aa1` to `zz0`, for 7020 in all.

Because aliases are reused, they are for typing and for talking about a task
now. `view` shows a task as `alias/id`, like `j4/3f9a2c1`, and that is the
form to write anywhere meant to last: a commit message, a task description, a
spec. Every command accepts it and resolves it by the id alone, so it still
finds the right task after the alias has moved on to another one.

## A session

```
$ tasker cat new backend
Category backend created

$ tasker new "Build authentication" --cat backend
Task o7 created

backend                                                  1 story
  o7: Build authentication                               <<<

$ tasker add o7 "Implement JWT tokens"
Task p7 added

backend                                                  1 story
  o7: Build authentication
    p7: Implement JWT tokens                             <<<

$ tasker add p7 "RS256 signing"
Task o2 added

backend                                                  1 story
  o7: Build authentication
    p7: Implement JWT tokens
      o2: RS256 signing                                  <<<

$ tasker add p7 "Key rotation"
Task k5 added

backend                                                  1 story
  o7: Build authentication
    p7: Implement JWT tokens
      o2: RS256 signing
      k5: Key rotation                                   <<<

$ tasker start o2
Task o2 started

backend                                                  1 story
  o7: Build authentication
    p7: Implement JWT tokens
      o2: [~] RS256 signing                              <<<
      k5: Key rotation

$ tasker done o2
Task o2 finished

backend                                                  1 story
  o7: Build authentication
    p7: Implement JWT tokens
      o2: [x] RS256 signing                              <<<
      k5: Key rotation

$ tasker done p7
Task p7 has open subtasks
Finish its open subtasks first, or use --force

Open subtasks:
  k5: [ ] Key rotation

$ tasker edit p7 --desc "Tokens expire after an hour."
Task p7 updated

backend                                                  1 story
  o7: Build authentication
    p7: Implement JWT tokens                             (+1 subtask) <<<

$ tasker view p7
p7: [ ] Implement JWT tokens

Tokens expire after an hour.

Subtasks:
  o2: [x] RS256 signing
  k5: Key rotation
```

Every command that writes says what it did in one headline, and then prints the
part of the tree it touched, with `<<<` against the rows it changed. `(+N
subtasks)` says how many subtasks expanding the row would show.

## Commands

| command | what it does |
| --- | --- |
| `tasker list [<ref>...] [--all] [--rev]` | print the tree, grouped by category; `--all` also shows closed tasks and empty categories; `<ref>...` shows only those tasks' subtrees; `--rev` only the tasks awaiting review, with the tasks above them |
| `tasker view <ref>` | print one task with its description, labels, subtasks and comments |
| `tasker new <title> [--cat <cat>] [-d/--desc <text>] [-e]` | create a story, in an existing category; `-e` then opens it in git's editor |
| `tasker add <parent> <title> [-d/--desc <text>] [-e]` | create a task beneath another; if `<parent>` is a category (and no task), a story in it; `-e` then opens it in git's editor |
| `tasker edit <ref> [-t/--title <text>] [-d/--desc <text>]` | change a title or a description; `--desc ""` clears it, and with neither flag the task opens in git's editor as `# title`, a blank line, then the description (deleting the `# ` line keeps the title) |
| `tasker cat new <name>` | create a category, ordered last |
| `tasker cat rename <cat> <name>` | rename a category |
| `tasker cat rm <cat>` | delete a category; refused while any story uses it |
| `tasker cat list` | print the categories in order with their story counts |
| `tasker move <ref>... --parent <ref> \| --root \| --cat <cat> \| --no-cat \| --delete [--force]` | reparent one or more tasks, or make them root stories in a category or in none; `--parent` also takes a category. `--delete` removes a task created by accident from this clone (`--force` takes its subtasks too); it is refused once a remote holds the task — cancel it instead — and is CLI only |
| `tasker order <anchor> <ref>... \| --front <ref>...` | group siblings directly after an anchor, or lead them to the front; given only categories, it orders the categories |
| `tasker start \| review \| reset \| done \| cancel <ref>...` | move tasks between statuses; `reopen` is an alias of `reset`, `reset --force` resets the subtasks too, and `done --rev` finishes every task awaiting review (refs then optional); `review` refuses a task with subtasks |
| `tasker tui` | work on the tree full-screen, refreshing as the tasks change |

`done` and `cancel` take `--force`. Every command takes `--color=auto|always|never`,
and `NO_COLOR` in the environment turns colour off whatever the terminal is.
`tasker --version` (or `-V`) prints the release the binary was built from.

## The TUI

`tasker tui` shows the same tree full-screen and lets you work on it: mark
rows, change status, create, edit, move and reorder tasks, with the same
rules as the commands. It redraws on its own within a couple of seconds when
the tasks change, including when an agent runs `tasker done` in another
terminal or worktree.

A key that changes tasks acts on the marked rows, or on the task under the
cursor when nothing is marked. Marks are dropped for rows that leave the view,
and `esc` clears them. Closing a task that has open subtasks asks first,
unless those subtasks are marked too.

| keys | what they do |
| --- | --- |
| `↑` `k` / `↓` `j` | move the cursor a line |
| `home` `g` / `end` `G` | jump to the first or last line |
| `pgup` / `pgdown` | move a screenful |
| `enter` | fold or unfold a category; on a task, open the detail panel |
| `←` `h` / `→` `l` | fold or unfold the category under the cursor |
| `tab` | show or hide the detail panel |
| `ctrl+u` / `ctrl+d` | scroll the detail panel |
| `a` | show closed tasks too, like `list --all` |
| `space` | mark or unmark the task, then move down a line |
| `esc` | clear the marks |
| `s` `r` `d` `x` `o` | start / review / done / cancel / reset |
| `c` / `C` | new sibling / new child, asking for a title (`ctrl+e` there: the editor) |
| `e` / `E` | edit the title (a prompt; on a category header, rename the category) / the title and description (the editor) |
| `N` | new category |
| `#` | set the category of the story (empty ungroups it) |
| `m` | move under a parent (empty makes it a story) |
| `J` / `K` | move down / up among the siblings you can see; on a category header, swap the category with the next / previous one |
| `q` `ctrl+c` | quit |

In a prompt, `enter` accepts, `esc` cancels and `ctrl+u` clears the line.

The detail panel is what `tasker view` prints for the task under the cursor.
It sits beside the tree, or replaces it in a window narrower than 60 columns.
When the board needed repairs to be drawn, the status bar says how many.

Tasks open in git's editor (`GIT_EDITOR`, `core.editor`, `VISUAL`,
`EDITOR`, in git's order), started without a shell. The file reads `# title`,
a blank line, then the description; deleting the `# ` line keeps the title,
and `## ` is description, not a title. With `E`, an editor that fails, or leaves the text as it was,
changes nothing. With `ctrl+e` on a new task, the task is made from what the
editor leaves, so a title left as typed is still created; an editor that fails
creates nothing, and with no editor at all the prompt stays open.

## Tasks tasker did not write

A git-bug repository is shared with whatever else writes to it, so a board can
hold a task with no order key, a `t:parent:` pointing at nothing, two tasks
claiming one alias, a parent cycle, or a parent in review (from older data, or a
subtask added under a task in review). tasker renders such a board rather than
refusing it: it resolves the conflicts for display — the lowest id keeps a
disputed alias, a task whose parent does not exist is shown as a story, a cycle
is broken, a parent in review is shown in progress (done when all its subtasks
are) — and `tasker view` reports what it had to do. `tasker view` changes
nothing; the next command that writes writes the repairs back.
