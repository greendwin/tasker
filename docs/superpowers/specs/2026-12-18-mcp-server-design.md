# MCP server — design

Story h7/4052f8a. Base: `2026-11-27-tasker-go-rework-design.md` §MCP; this file records
what changed since that spec was written (categories, nesting of any depth, alias/id) and
the decisions taken in the planning round of 2026-12-18.

## Intent

Agents keep using the Python mcp-tasker server because tasker has none; the README tells
them to. `tasker mcp` replaces it, with the same tool names and parameters, so existing
project instructions keep working, and agents work on the Go board directly.

## Goals

### Server

- `tasker mcp` serves MCP over stdio. No `--port`; no HTTP.
- Built on the official Go SDK, `github.com/modelcontextprotocol/go-sdk` v1.9.1: typed tool
  handlers whose input schemas come from the argument structs.
- One board stays open for the server's lifetime, opened the way the TUI opens it
  (`app.OpenWatching`). Tool calls run one at a time under a mutex. Before a call, a pending
  `Changed()` signal triggers a `Reload`, so another process's writes are seen.
- Every write goes through `a.Command`: healed first, one commit per tool call.
- MCP calls never sync.
- Opening the board retries on SQLITE_BUSY (c3/87fe23f): two processes opening a fresh
  cache at once race in git-bug's index build. The retry is bounded and applies to every
  open (CLI, TUI, MCP), not only the server's.
- The server ends when the client closes stdin. SIGINT/SIGTERM end it too, after a held
  write finishes, as for any other command.

### Tools

Names and parameters are mcp-tasker's; every ref accepts what the CLI accepts, alias/id
included.

| Tool | Parameters | Result |
|---|---|---|
| `create_task` | `title`, `parent?`, `description?`, `category?` | mutation |
| `list_tasks` | `todo?` (bool), `todo_scope?` | text |
| `view_tasks` | `task_refs[]` | text |
| `edit_task` | `task_ref`, `title?`, `description?` | mutation |
| `start_task` | `task_ref` | mutation |
| `review_task`, `reset_task`, `cancel_task`, `finish_task` | `task_ref`, `force?` | mutation |
| `order_tasks` | `task_refs[]` (anchor first) | text: one compact line per task, in order |
| `move_task` | `task_ref`, `parent?`, `category?` | mutation |
| `comment_task` | `task_ref`, `body` | mutation |
| `label_task` | `task_ref`, `add?[]`, `remove?[]` | mutation |

- **Mutation result:** JSON `{id, alias, status, affected?}`, both as structured content and
  as the text content. `id` is the permanent id, `alias` the alias, `status` one of
  `pending`, `in-progress`, `in-review`, `done`, `cancelled`. `affected` lists, as alias/id,
  every other task whose status the call changed (forced subtasks, pulled-back ancestors);
  omitted when empty.
- **Refusals** are tool errors (`isError`) whose text is tasker's own message, so an agent
  can read and correct it. A bad ref in `view_tasks` is an error stub in the batch instead.
- **move_task:** with `parent` the task moves beneath it; with only `category` it becomes a
  root story in that category; with neither it moves to the root keeping its story's
  category (CLI `move --root`). Both given is refused.
- **create_task:** `category` files a new root story; with `parent` it is refused, as in the
  CLI.
- **finish_task** sets done; the CLI command is `done`.

### Rendering

- **Compact line:** `<sign> <alias>/<id>  <title>[ (...)]`. Signs: `.` pending, `~`
  in-progress, `?` in-review, `x` done, `-` cancelled. Titles over 60 characters are cut on a
  word boundary with `...`. ` (...)` marks a task with a description. Stored text is
  stripped of control characters.
- **list_tasks:** open root stories, grouped under `## <category>` headings in category
  order, uncategorised stories last under `## (no category)`. Nothing open: `No tasks`.
  With `todo: true`: the open todo-labelled tasks (the `list --todo` rule; `todo_scope`
  narrows to one scope) with their ancestors, as an indented tree (two spaces per level)
  under the same headings. Nothing matches: `No todo tasks`.
- **view_tasks:** one block per ref, joined by `\n\n---\n\n`. A block is
  `# <alias>/<id>: <title>`, then lines `status: <status>`, `parent: <alias>/<id>` (only
  when it has one), `category: <name>` (only on a categorised root story), `labels: a, b`
  (only when labelled); then the description verbatim; then `## Subtasks` with compact
  lines; then `## Comments`, each as `<author>, <date>:` followed by the body. Empty
  sections are omitted. A bad ref: `# <ref>: <error message on one line>`.

### Docs

- README: an MCP section (registering `tasker mcp` with Claude Code and in `.mcp.json`;
  the tool list), and the "Coming from mcp-tasker" guide no longer sends agents to
  mcp-tasker's server.
- CHANGELOG: one bullet.

## Non-goals

- `--port` / HTTP transport (a follow-up if wanted).
- MCP tools for categories, delete, sync.
- d9/ccad55d (two identities on concurrent first writes) and w9/9ec15fa (batch move
  settling) — moved to their area stories.

## Constraints

- Windows-safe: no shell, `filepath` for paths, stdio only.
- Tests run a real client against the server in-process (the SDK's in-memory transport),
  on a temporary repository, never on the developer's board.
- No status change happens as a side effect the CLI would not make for the same command.

## Approaches

- **Board lifetime.** Open per call (simplest, ~1.3 s per call on a 352-task board) vs one
  long-lived board with Reload on change (chosen: the TUI already proves it beside CLI
  writes) vs long-lived with a Reload before every call.
- **Library.** Official go-sdk (chosen) vs mark3labs/mcp-go vs hand-rolled JSON-RPC.
- **todo parameter.** Keep the boolean and add `todo_scope` (chosen; old callers pass
  `true`) vs one string parameter.

## Left to the builder

- Package layout (an `internal/mcp` package with the tools, registered by a `cli/mcp.go`
  command, is the expected shape).
- Tool descriptions' wording, as long as they state the signs and the result shape.
- The retry's bound and backoff for SQLITE_BUSY.
- How the comment author and date are formatted, matching `tasker view` where it can.
