# MCP server Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `tasker mcp`, a stdio MCP server with mcp-tasker's tools over the Go board.

**Architecture:** A new package `internal/mcpserver` owns the server: one `*app.App` opened
with `app.OpenWatching`, a mutex serialising tool calls, a reload when `Changed()` fired,
typed tool handlers on the official go-sdk, and its own compact renderer. Writes call the
same `app` methods the CLI commands call, inside `a.Command`, with the same
`render.Summary` the CLI command builds. `internal/cli/mcp.go` adds the cobra command.

**Tech Stack:** Go 1.26, `github.com/modelcontextprotocol/go-sdk` v1.9.1 (already in
go.mod on this branch), git-bug v0.12, cobra.

**Spec:** `docs/superpowers/specs/2026-12-18-mcp-server-design.md` (story h7/4052f8a, plan task m1/e81fdba)

## Global Constraints

- Tool names, parameter names and JSON keys exactly as the spec's §Tools table: `title`,
  `parent`, `description`, `category`, `todo`, `todo_scope`, `task_refs`, `task_ref`,
  `force`, `body`, `add`, `remove`.
- Mutation result JSON keys `id`, `alias`, `status`, `affected` (omitted when empty);
  status words `pending`, `in-progress`, `in-review`, `done`, `cancelled`
  (`task.Status.String()`).
- Compact line `<sign> <alias>/<id>  <title>[ (...)]` (two spaces before the title), signs
  `.` `~` `?` `x` `-`, titles cut at 60 characters on a word boundary with `...`.
- view block separator `\n\n---\n\n`; error stub `# <ref>: <message on one line>`.
- Refusals are tool errors (return a Go error from the handler; the SDK sets `isError`)
  carrying tasker's own message text.
- Stored text (titles, descriptions, labels, comments, category names) goes through the
  same control-character stripping the CLI renderer uses (`render` package helpers).
- MCP calls never sync. One commit per write call (`a.Command`).
- Windows-safe: no shell, `filepath` for paths. Tests use temporary repositories
  (`internal/testrepo` / `gitbugtest`) and the SDK's `mcp.NewInMemoryTransports()`, never
  a subprocess and never the developer's board.
- Commit messages name the ticket as alias/id and end with
  `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. No commit changes a ticket's
  status.
- Run `gofmt -l .`, `go vet ./...` and `go test ./...` before each commit.

## Review Focus

1. **Another process writes while the server is open** — the next tool call must see it
   (CLI `tasker start x` then `view_tasks [x]` shows in-progress). Test in Task 2.
2. **A refused write** (finish a task with open subtasks, no force) — tool error with
   tasker's message, nothing written (board tip unchanged). Test in Task 3.
3. **Concurrent tool calls** — two calls issued at once both succeed and leave a valid
   board (no data race under `go test -race` for the package). Test in Task 2.
4. **Hostile stored text** — a title with `\x1b[31m` renders without the ESC byte in
   list_tasks and view_tasks. Test in Task 2.
5. **move_task with both parent and category** — refused, nothing written. Test in Task 4.

---

### Task 1: retry opening on SQLITE_BUSY (c3/87fe23f)

**Files:**
- Modify: `internal/gitbug/repo.go` (the `open` path that opens git-bug's cache)
- Test: `internal/gitbug/repo_test.go` or a new `internal/gitbug/busy_internal_test.go`

**Interfaces:**
- Produces: no new exported API. `gitbug.Open` / `gitbug.OpenWatching` retry the cache open
  when it fails with SQLITE_BUSY.

- [ ] **Step 1:** Find how the failure surfaces: `internal/gitbug/clocks_test.go:132`
  describes it; c3's description says two fresh opens race in git-bug v0.12's cache index
  build. Identify the error (its type via `errors.As`, or its message containing
  `SQLITE_BUSY` / `database is locked`) and the call that returns it. Put the cache-open
  call behind a package variable seam so a test can make it fail.
- [ ] **Step 2: Write the failing tests:**
  - `TestOpenRetriesOnBusy`: the seam fails twice with a BUSY error, then succeeds →
    `Open` succeeds, the seam was called 3 times.
  - `TestOpenGivesUpOnPersistentBusy`: the seam always fails BUSY → `Open` returns that
    error after the bound, without hanging (test finishes well under a second with the
    backoff shortened through a seam).
  - `TestOpenDoesNotRetryOtherErrors`: a non-BUSY error → returned after 1 call.
- [ ] **Step 3:** Run `go test ./internal/gitbug -run 'Busy|OtherErrors'`. Expected: FAIL.
- [ ] **Step 4:** Implement a bounded retry with backoff around the cache open (bound and
  backoff are the builder's call; total wait about a few seconds at most). Close whatever a
  failed attempt opened before retrying.
- [ ] **Step 5:** Run `go test ./internal/gitbug`. Expected: PASS. Then `go test ./...`.
- [ ] **Step 6:** CHANGELOG bullet under Unreleased (two tasker processes opening a fresh
  clone at once no longer fail). Commit:
  `gitbug: retry opening the cache on SQLITE_BUSY (c3/87fe23f)`.

### Task 2: server, tasker mcp, list_tasks and view_tasks (o1/f7ad55f)

**Files:**
- Create: `internal/mcpserver/server.go` (Server, lifecycle, locking, reload, registration)
- Create: `internal/mcpserver/render.go` (compact line, list, view)
- Create: `internal/mcpserver/read.go` (list_tasks, view_tasks handlers)
- Create: `internal/cli/mcp.go` (cobra command `mcp`), register it in `internal/cli/root.go`
- Test: `internal/mcpserver/server_test.go`, `internal/mcpserver/render_test.go`,
  `internal/cli/mcp_test.go`

**Interfaces:**
- Produces:
  - `func New(a *app.App, version string) *Server` — builds the go-sdk server
    (`mcp.NewServer(&mcp.Implementation{Name: "tasker", Version: version}, nil)`) and
    registers every tool built so far.
  - `func (s *Server) Run(ctx context.Context, t mcp.Transport) error` — serves until the
    transport closes or ctx ends.
  - `func (s *Server) do(fn func(a *app.App) error) error` — takes the mutex; if
    `a.Changed()` has a pending value, drains it and calls `a.Reload()`; then runs fn.
    Every handler goes through it. Later tasks add handlers with it.
  - `func Line(t *task.Task) string` — the compact line.
  - `type Mutation struct { ID string \`json:"id"\`; Alias string \`json:"alias"\`; Status
    string \`json:"status"\`; Affected []string \`json:"affected,omitempty"\` }` and
    `func mutation(t *task.Task, affected []*task.Task) Mutation` (affected as alias/id).
    Defined here so Tasks 3 and 4 share it.
  - Test helper in `server_test.go`: `func connect(t *testing.T, dir string) *mcp.ClientSession`
    — opens `app.OpenWatching(dir)`, runs `New(a, "test").Run` on one end of
    `mcp.NewInMemoryTransports()`, connects an `mcp.NewClient` on the other, and registers
    cleanup. Plus `func callText(t, cs, tool string, args any) (text string, isError bool)`.
    Tasks 3 and 4 use both.
- Consumes: `app.OpenWatching`, `a.Changed()`, `a.Reload()`, `a.Board()`,
  `board.Resolve(ref)`, `board.Roots`, `board.Children`, `board.Categories`,
  `board.Ancestors`, `render.TodoSet(b, scope, all)`, `task.IsTodo`, the render package's
  control-stripping helpers.

- [ ] **Step 1: Write the failing render tests** (`render_test.go`, on hand-built boards or
  a temp repo):
  - `TestLineSignsAndAlias`: one task per status → lines start `. `, `~ `, `? `, `x `, `- `,
    then `<alias>/<id>  <title>`.
  - `TestLineTruncatesOnWordBoundary`: a 70-character title → cut at the last space at or
    before position 57, plus `...`; a 60-character title is not cut.
  - `TestLineMarksDescription`: a task with a description ends ` (...)`.
  - `TestListGroupsByCategory`: stories in `prototype` and `after prototype` and one
    uncategorised → `## prototype` lines, then `## after prototype`, then
    `## (no category)`; closed stories absent; empty board → `No tasks`.
  - `TestListTodoShowsMatchesWithAncestors`: `todo` on a grandchild → story, child (two
    spaces), grandchild (four spaces); `todo_scope: "ui"` matches only `todo/ui`; nothing
    matches → `No todo tasks`.
  - `TestViewBlock`: header `# <alias>/<id>: <title>`, `status: in-progress`,
    `parent: <alias>/<id>`, `labels: a, b`, description, `## Subtasks` lines,
    `## Comments` with author and body; root categorised story shows `category: prototype`.
  - `TestViewBadRefIsStub`: `["zz", "<good>"]` → first block `# zz: <message>` on one line,
    second block the task, joined by `\n\n---\n\n`.
  - `TestRenderStripsControl` (Review Focus 4): title `bad\x1b[31m` → no `\x1b` in list or
    view output.
- [ ] **Step 2: Write the failing server tests** (`server_test.go`):
  - `TestListToolsNamesReadTools`: `cs.ListTools` includes `list_tasks` and `view_tasks`
    with their parameters.
  - `TestServerSeesOtherProcessWrites` (Review Focus 1): connect; open a second
    `app.Open(dir)` and set a task in-progress through it; `view_tasks` shows
    `status: in-progress` (poll up to ~5 s for the change signal).
  - `TestConcurrentCallsSerialised` (Review Focus 3): 10 goroutines call `list_tasks` and
    `view_tasks` at once → all succeed; package passes `go test -race`.
- [ ] **Step 3: Write the failing CLI test** (`internal/cli/mcp_test.go`): `tasker mcp --help`
  lists the command; `tasker mcp` with an unexpected argument is refused.
- [ ] **Step 4:** Run `go test ./internal/mcpserver ./internal/cli -run 'Line|List|View|Render|Server|Concurrent|Mcp'`.
  Expected: FAIL (package does not exist).
- [ ] **Step 5: Implement** the package and the command. The command opens with
  `e.openWatching()`, closes on return, and runs `New(a, version).Run(ctx, &mcp.StdioTransport{})`
  with a ctx cancelled on SIGINT/SIGTERM; writes are held by `interrupt` as in every
  command (read `internal/cli/tui.go` and `internal/interrupt` for how a long-lived command
  treats signals). Tool descriptions state the signs, the line format and the result
  shape. Short help: `Serve tasker's tools to an agent over MCP (stdio)`.
- [ ] **Step 6:** Run `go test -race ./internal/mcpserver` and `go test ./...`. Expected: PASS.
- [ ] **Step 7:** Commit: `mcp: tasker mcp with list_tasks and view_tasks (o1/f7ad55f)`.

### Task 3: create, edit and status tools (t0/3803f23)

**Files:**
- Create: `internal/mcpserver/write.go`
- Modify: `internal/mcpserver/server.go` (register)
- Test: `internal/mcpserver/write_test.go`

**Interfaces:**
- Consumes: `do`, `Mutation`, `mutation`, `connect`, `callText` from Task 2;
  `a.Command(func() (render.Summary, error)) (warning string, err error)`;
  `a.Create(title, parentRef, description, cat string) (*app.Creation, error)`;
  `a.Edit(ref string, title, description *string) (bool, error)`;
  `a.SetStatuses(refs []string, s task.Status, force bool) ([]*task.Task, error)`.
- Produces: tools `create_task`, `edit_task`, `start_task`, `review_task`, `reset_task`,
  `cancel_task`, `finish_task`. Each builds the same `render.Summary` as its CLI command
  (`internal/cli/new.go`, `edit.go`, `status.go`; finish_task = verb `done`).

- [ ] **Step 1: Write the failing tests:**
  - `TestCreateRootInCategory`: `create_task{title:"x", category:"prototype"}` → result JSON
    has `id`, `alias`, `status:"pending"`, no `affected`; the board shows the story in
    `prototype`; exactly one new commit on `refs/tasker/data`.
  - `TestCreateUnderParentPullsBack`: parent in review → result `affected` holds the
    parent's alias/id.
  - `TestCreateParentAndCategoryRefused`: tool error, board tip unchanged.
  - `TestEditTitle`: `edit_task{task_ref, title}` → title changed, status unchanged.
  - `TestStatusTools`: start → `in-progress`; review → `in-review`; reset → `pending`;
    finish → `done`; cancel → `cancelled`.
  - `TestFinishWithOpenSubtasksRefused` (Review Focus 2): tool error whose text is the
    CLI's refusal for `tasker done`; board tip unchanged.
  - `TestFinishForceReportsAffected`: `force:true` → `affected` lists the open subtasks.
  - `TestUnknownRefIsToolError`: `start_task{task_ref:"zz"}` → tool error.
- [ ] **Step 2:** Run `go test ./internal/mcpserver -run 'Create|Edit|Status|Finish|Unknown'`.
  Expected: FAIL.
- [ ] **Step 3: Implement.** The result goes out as both structured content and text JSON.
  `affected` for status tools: the tasks `SetStatuses` changed other than the named one; for
  create: `Creation.Pulled`.
- [ ] **Step 4:** Run `go test ./...`. Expected: PASS.
- [ ] **Step 5:** Commit: `mcp: create, edit and status tools (t0/3803f23)`.

### Task 4: move, order, comment and label tools; docs (u8/6eeb50b)

**Files:**
- Modify: `internal/mcpserver/write.go`, `internal/mcpserver/server.go`
- Modify: `README.md`, `CHANGELOG.md`
- Test: `internal/mcpserver/organize_test.go`

**Interfaces:**
- Consumes: Task 2/3 helpers; `a.Move(ref, parentRef string) (bool, []*task.Task, error)`,
  `a.MoveToCategory(ref, catRef string) (bool, error)`, `a.Order(anchorRef string,
  movedRefs []string) ([]*task.Task, error)`, `a.AddComment(ref, body string) error`,
  `a.SetLabels(ref string, add, remove []string) (bool, error)`, `a.CheckLabels`. Mirror
  `internal/cli/move.go` (`--parent`, `--root`, `--cat`), `order.go`, `comment.go`,
  `label.go` for Summary and validation order.
- Produces: tools `move_task`, `order_tasks`, `comment_task`, `label_task`.

- [ ] **Step 1: Write the failing tests:**
  - `TestMoveUnderParent`, `TestMoveToCategory` (root story in that category),
    `TestMoveToRootKeepsCategory` (neither given: like `move --root`).
  - `TestMoveParentAndCategoryRefused` (Review Focus 5): tool error, board tip unchanged.
  - `TestOrderTasks`: anchor-first refs → text lists the compact lines in the new order;
    one commit.
  - `TestCommentTask`: comment appears in `view_tasks` under `## Comments`; empty body →
    tool error naming the empty comment, nothing written.
  - `TestLabelTask`: add `todo` → `list_tasks{todo:true}` shows it; remove works; bad label
    (`t:x`) → tool error, nothing written.
- [ ] **Step 2:** Run `go test ./internal/mcpserver -run 'Move|Order|Comment|Label'`.
  Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Docs.** README: an "MCP server" section — `claude mcp add tasker -- tasker mcp`,
  the `.mcp.json` form, the tool table from the spec, the signs; the "Coming from
  mcp-tasker" section no longer says tasker has no MCP server and no longer sends agents to
  `uvx --from mcp-tasker==1.8.1 tasker mcp`. CHANGELOG: a bullet for `tasker mcp`.
- [ ] **Step 5:** Run `gofmt -l .`, `go vet ./...`, `go test ./...`. Expected: clean, PASS.
- [ ] **Step 6:** Commit: `mcp: move, order, comment and label tools; docs (u8/6eeb50b)`.
