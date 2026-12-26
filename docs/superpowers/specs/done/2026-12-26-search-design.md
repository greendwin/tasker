# Search: `tasker search`, list_tasks filters, the TUI's `/` — design

Agreed with the user on 2026-12-26 (two rounds of proposals). Story c2/37c3ec2, with
q5/a722cbc and s3/17a08be. It replaces §Search of `2026-11-27-tasker-go-rework-design.md`
where the two differ: no git-bug index, no `n`/`N` stepping, no new MCP tool.

## Intent

A board of a few hundred tasks needs finding, not only scrolling. One set of matching
rules serves the CLI, the MCP server and the TUI.

## Matching

- One matcher, in memory, over the loaded board. git-bug's query language and indexes are
  not used: parent, category, alias and status are `t:` labels with tasker's own rules on
  top, and every command loads the whole board anyway.
- **Free text** ignores case and is split into words at whitespace. A task matches when
  every word is found, as a substring, in its title, alias or description; different words
  may be found in different fields. Comments are not searched. A word in the form
  `alias/id` finds the task with that id, as everywhere else in tasker.
- **Status**: one of the five names (`pending`, `in-progress`, `in-review`, `done`,
  `cancelled`). Several mean any of them.
- **Label**: exact, case kept. Several mean all of them.
- **Category**: a task whose story is in it, at any depth.
- **Parent**: every task below it, at any depth, not the parent itself.
- Different filters narrow each other.
- **Closed tasks** are left out unless `all` is set or a closed status is asked for.
- A task this tasker cannot read never matches.

## CLI

    tasker search [<text>...] [--status s]... [--label l]... [--cat c] [--parent ref] [--all]

- Several arguments are one text, joined with spaces.
- Prints the tree `list` prints, holding the matches and the tasks above them. `--all`
  also opens the pending markers, as in `list`.
- `--status` also takes a comma-separated list. An unknown status is refused, naming the
  five.
- No text and no filter is an error that points to `tasker list`; `--all` alone is no
  filter.
- Without a match it prints `No tasks match.` and exits with 0.
- `list`, with `--todo` and `--rev`, stays as it is.

## MCP

- `list_tasks` gains `text`, `status` (list), `label` (list), `category`, `parent` and
  `all`. With any of them but `all` alone it returns the matches with their ancestors, as
  the tree `todo` returns, or `No tasks match`.
- They narrow `todo` and `todo_scope`, too.
- `all` alone lists the closed stories as well. With no argument the answer is unchanged.

## TUI

### `/`: the text filter

- `/` or `ctrl+f` opens a prompt in the status row, a `FILTER` badge before the text
  (`ACTIVE`, `TODO` or `REVIEW` with that view on); the tree narrows as the text is typed. `enter`
  closes the prompt, keeps the filter and puts the cursor on the first match. `/` again
  opens it with the current text. An empty text is no text filter.
- `esc` (or `ctrl+c`) in the prompt drops the text at once, without "esc again to
  discard". With no view on it goes back to the place before the filter, else to the row
  the prompt opened on.
- The filter covers what the tree would show without it, so `a` and `A` bring closed tasks
  in.
- Matches are drawn with their ancestors. An ancestor that does not match is dimmed.
  Categories without a match are not drawn, and a folded category with one is open while
  the filter is on. Folds come back when it is cleared, except the one the cursor is in.
- With no match the tree says `No tasks match`.

### `F2`, `F3` and `F4`: active, todo and in review

- `F2` or `ctrl+s` shows only the active tasks, those in progress or in review, `F3` or
  `ctrl+t` only those marked todo in any scope, `F4` or `ctrl+r` only those in review. The
  same key again switches it off, another view's key switches over. A `/` text narrows
  further.

### While a filter is on

- The left of the status bar names it (`FILTER auth`, `REVIEW auth`, `TODO`), with the
  mark count beside it when there are marks.
- A row that matched stays until the filter changes, even if the task stops matching. A
  task created under a filter is shown too. New matches appear as they come.
- A mark on a task that leaves the view is dropped, as today.
- `esc` in normal mode clears the whole filter, the view with the text, and
  goes back to the row and scroll position from before it; the marks stay and a second
  `esc` clears them.
- A view's own key pressed again stays on the row and shows it in the middle of the whole
  tree.
- Each view remembers its row and scroll position until quitting. With none remembered, or
  the row gone, it opens on the current row if that is in the view, else on the first match.
- The tree is never scrolled past its end while more rows fit.
- There are no keys to step between matches: `n` and `N` are taken, and `j`/`k` do in a
  narrowed tree.
- The filter is not remembered after quitting.

## Folded in

- a9/0ea082e: tests for `list --todo` with closed tasks. w2/173b348: `TodoScope` computed
  once per listing. Both only as far as `internal/render/subset.go` goes; the rest of those
  tickets stays open.

## Plans

1. `2026-12-26-search-cli-mcp.md`: matcher, CLI, MCP.
2. `2026-12-26-search-tui.md`: the TUI filter.
