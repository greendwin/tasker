# Labels, Comments and Todo Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `tasker label`, `todo`/`untodo`, `list --todo`, `comment`, `#label` tags in list rows, and the TUI keys `t`, `L` and `n`.

**Architecture:** The app layer gains `SetLabels` and `AddComment` (validate → Heal → Resolve → repo write → reload, like `app.Edit`). The gitbug layer gains `AddComment` beside the existing `SetLabels`. The CLI commands are thin cobra wrappers in `e.command`. The TUI reaches both through `Source`. Rows get their tags in `render.row`, so CLI and TUI share them.

**Tech Stack:** Go, cobra, Bubble Tea v2, git-bug v0.12 cache, fatih/color.

**Spec:** docs/superpowers/specs/2026-12-17-labels-comments-todo-design.md

## Global Constraints

- Run tasker as `go run ./cmd/tasker --color never`. Never use the `tasker` on PATH.
- The suite is `go test ./...`. It must pass at every commit.
- Windows-safe: no shell assumptions in code or tests. The editor goes through `runEditor` (CLI) and `editExternally` (TUI). stdin goes through the cobra command's `InOrStdin()`.
- A label is refused when it is empty, contains whitespace, a comma or a control character, or starts with `t:`. Case is kept.
- One board command per CLI run or TUI action (one commit), through `e.command` / `m.command`. Every write is held under interrupt.Hold, as the gitbug writes already are.
- Stored text is passed through `stripControl` wherever it is printed. That includes labels in rows.
- Errors start with `tasker:`.
- Summary verbs: `label`, `todo`, `untodo`, `comment`.
- Name tasks as alias/id in commits. Commits end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. Commit steps never change a ticket's status.
- Each task updates the README command table or TUI key table, and CHANGELOG `## Unreleased`, for what it adds.

## Review Focus

1. A label validation failure in the middle of a multi-ref `label` run → nothing is written for any ref. Test in Task 1: `TestLabelRefusesBadLabelBeforeAnyWrite`.
2. `untodo` on a task with `todo/a` and `todo/b` but no plain `todo` → both are removed. Test in Task 3: `TestUntodoRemovesEveryScope`.
3. A label holding an escape sequence that another git-bug client wrote → the row prints it stripped. Test in Task 2: `TestRowLabelsStripControl`.
4. `comment -m -` with an empty stdin → refused, nothing written. Test in Task 4: `TestCommentFromEmptyStdinWritesNothing`.
5. TUI `L` with marked tasks whose labels differ → labels only some carry are kept. Test in Task 5: `TestLabelPromptKeepsLabelsNotShared`.

---

### Task 1: label core and `tasker label` (u8/6e31546)

**Files:**
- Create: `internal/task/userlabel.go`, `internal/task/userlabel_test.go`
- Create: `internal/app/label.go`, `internal/app/label_test.go`
- Create: `internal/cli/label.go`, `internal/cli/label_test.go`
- Modify: `internal/cli/root.go` (register), `README.md`, `CHANGELOG.md`

**Interfaces:**
- Produces:
  - `task.ValidateLabel(l string) error` returns e.g. `tasker: label "a b" contains whitespace`; one message per rule.
  - `task.ErrBadLabel`: the wrapped sentinel.
  - `func (a *App) SetLabels(ref string, add, remove []string) (changed bool, err error)`. It validates every label and refuses one that is in both lists. It writes nothing when there is no change. It reloads after a write, like `Edit`.
  - `func (a *App) CheckLabels(add, remove []string) error`: the validation alone, so a multi-ref run can refuse before any write.
  - CLI helper `labelFlag(cmd) []string`, which splits repeated `--add a,b` values on commas and drops empties *after* validation sees them. An empty element such as `a,,b` is refused as an empty label.

- [ ] **Step 1: Write failing tests.**
  - `TestValidateLabel` (table): `""`, `"a b"`, `"a\tb"`, `"a,b"`, `"a\x1b"`, `"t:status:done"` are refused; `"Spec"`, `"todo/ui"`, `"a:b"` are accepted.
  - App `TestSetLabelsAddsAndRemoves`: add `spec`, then add `plan` and remove `spec`; the task's `Labels` is `[plan]`; the reserved `t:` labels are untouched (status, parent unchanged).
  - App `TestSetLabelsNoChangeWritesNothing`: re-adding an existing label returns `changed=false`, and the board ref has not moved.
  - App `TestSetLabelsRefusesSameLabelBothWays`.
  - CLI `TestLabelAddRemove`: `label <a> <b> --add spec,plan --remove x`. The first output lines are `Task <a> labelled` and `Task <b> labelled`. Both tasks carry `[plan spec]`. One new commit on `refs/tasker/data`, whose subject starts `tasker: label`.
  - CLI `TestLabelWithoutFlagsRefused`: exit 1; stderr names `--add` and `--remove`.
  - CLI `TestLabelAlreadyUpToDate`: the headline is `Task <a> labels already up to date`; no `<<<` highlight on that row.
  - CLI `TestLabelRefusesBadLabelBeforeAnyWrite` (Review Focus 1): `label <a> <b> --add ok,"bad label"` → exit 1; neither task carries `ok`.
- [ ] **Step 2: Run** `go test ./internal/task/ ./internal/app/ ./internal/cli/ -run 'Label'`. Expect FAIL (undefined).
- [ ] **Step 3: Implement.**
  - `ValidateLabel` in task. `SetLabels` / `CheckLabels` in app; model them on `app.Edit` (Heal → Resolve → `a.repo.SetLabels` → `reloadAfterWrite`). `gitbug.Repo.SetLabels` already skips no-op changes; `changed` compares the task's labels before and after.
  - `newLabelCmd(e)` in cli/label.go: `Use: "label <ref>... [--add a,b] [--remove c]"`, `cobra.MinimumNArgs(1)`.
  - `runLabel` follows `runEdit`'s shape: `CheckLabels` first, then one `e.command` with `render.Summary{Verb: "label", Named: …}`. Inside, loop the refs, then print per task with `printUpdated`, using headline verb `labelled` / `labels already up to date`. If `printUpdated` hardcodes "updated", give it a verb parameter rather than duplicating it.
- [ ] **Step 4: Run** `go test ./...`. Expect PASS.
- [ ] **Step 5: Docs.** Add a README command table row after `edit`: `` `tasker label <ref>... [--add <l,...>] [--remove <l,...>]` `` | add or remove labels; a label has no spaces or commas and does not start with `t:`. Add a CHANGELOG Unreleased bullet.
- [ ] **Step 6: Commit.** `git commit -m "label: tasker label --add/--remove (u8/6e31546)"`, with every file above.

### Task 2: labels in list rows (m1/2bb0f11)

**Files:**
- Create: `internal/render/labels.go`, `internal/render/labels_test.go`
- Modify: `internal/render/list.go` (`row`), `internal/render/color.go` (Styles gains `Label func(label string) func(string) string`, or an equivalent palette accessor), the README legend section near the status-marker table (`README.md:214`), `CHANGELOG.md`

**Interfaces:**
- Produces: `render.labelTags(labels []string) []string` returns the visible tags, e.g. `["#todo", "#spec", "#ui", "+2"]` (at most 3, then `+N`), plain text.
- The style for each tag: `todo` and `todo/*` use `color.FgYellow`. Every other label gets `palette[fnv32a(label) % len(palette)]`, with `palette = {FgMagenta, FgCyan, FgHiMagenta, FgHiCyan, FgRed, FgHiRed}`: no green, no blue. A cancelled row styles every tag `s.Cancelled`. With colour off, the text is the same.
- Placement: after the title, one space between items: `title #a #b`. The tags count toward `plainText`, so annotation padding stays right.

- [ ] **Step 1: Write failing tests** in render/labels_test.go:
  - `TestRowShowsLabels`: a task with Labels `[spec, todo]` renders a row containing `Title #spec #todo`. Labels are sorted, as ParseLabels leaves them.
  - `TestRowCapsLabels`: five labels → `#a #b #c +2`.
  - `TestRowLabelsStripControl` (Review Focus 3): label `"x\x1b[31m"` renders as `#x[31m`, with no ESC byte in the output.
  - `TestRowLabelColorsStable`: with colour on, `#todo` is wrapped in the yellow SGR `\x1b[33m`. The same label renders with the same escape on two calls. No label's escape is `32` or `34`.
  - `TestRowNoLabelsUnchanged`: a task without labels renders byte-for-byte as before (guards the existing golden tests).
- [ ] **Step 2: Run** `go test ./internal/render/ -run 'Row'`. Expect FAIL.
- [ ] **Step 3: Implement** `labelTags` and the styling. Call them from `row` after the title, through `add(...)`.
- [ ] **Step 4: Run** `go test ./...`. Expect PASS. Fix any CLI/TUI golden test that a labelled fixture changes, only by updating the expected text.
- [ ] **Step 5: Docs.** In the README rows section, one line: labels show after the title as `#label`, at most three, then `+N`. Add a CHANGELOG bullet.
- [ ] **Step 6: Commit.** `git commit -m "render: labels in list rows (m1/2bb0f11)"`.

### Task 3: todo, untodo, list --todo (o1/ff27558)

**Files:**
- Create: `internal/task/todo.go`, `internal/task/todo_test.go`
- Create: `internal/cli/todo.go`, `internal/cli/todo_test.go`
- Modify: `internal/cli/list.go`, `internal/render/subset.go`, `internal/cli/root.go`, `README.md`, `CHANGELOG.md`

**Interfaces:**
- Consumes: `app.SetLabels`, `app.CheckLabels` (Task 1).
- Produces:
  - `task.TodoLabel = "todo"`.
  - `task.TodoScope(scope string) string` returns `"todo"` for `""` and `"todo/"+scope` otherwise.
  - `task.IsTodo(label string) bool` is true for `todo` and `todo/*`.
  - `task.TodoLabels(t *Task) []string`: the task's todo labels.
  - `render.TodoSet(b *task.Board, scope string, all bool) map[string]bool`: the matching tasks (open ones only, unless `all`) plus their ancestors, like `ReviewSet`. Scope `""` → `IsTodo`; otherwise an exact match on `TodoScope(scope)`.
  - The TUI (Task 5) uses `task.IsTodo` and `task.TodoLabels`.

- [ ] **Step 1: Write failing tests.**
  - `TestTodoScope`, `TestIsTodo` (`"todo"`, `"todo/ui"` are true; `"todos"`, `"x/todo"` are false).
  - CLI `TestTodoAddsLabel`: `todo <a>` → `[todo]`. `todo <a> --scope ui` → also has `todo/ui`. The subject starts `tasker: todo`.
  - CLI `TestUntodoRemovesEveryScope` (Review Focus 2): a task with `todo/a` and `todo/b` → `untodo <ref>` leaves neither. `untodo <ref> --scope a` removes only `todo/a`.
  - CLI `TestListTodo`: three stories, two subtasks. `todo` on one subtask and on one story. `list --todo` shows exactly those plus the subtask's parent story, and not the third story.
  - CLI `TestListTodoScope`: `list --todo=ui` shows only tasks carrying `todo/ui`. A task with plain `todo` is not shown.
  - CLI `TestListTodoWithRefsOrRevRefused`: exit 1 for both combinations.
  - CLI `TestListTodoEmpty`: no todo tasks → output `No tasks to show.`
- [ ] **Step 2: Run** `go test ./internal/task/ ./internal/cli/ -run 'Todo'`. Expect FAIL.
- [ ] **Step 3: Implement.**
  - `todo` / `untodo` commands take refs and `--scope`, and validate the scope through `ValidateLabel(TodoScope(s))`. `untodo` without scope removes `TodoLabels(t)` for each task. Output as `label` prints, with headline verbs `marked todo` / `no longer todo` / `already todo` / `not todo`.
  - `list --todo` is a string flag with `NoOptDefVal = "\x00all"` (a sentinel for "given without a value"). Its value names the scope; empty means all. It reuses `subsetText` with `TodoSet` and the `emptyBoard` text. Replace `errRefsAndRev` with one refusal covering the three-way exclusivity: `tasker: give only one of <ref>..., --rev and --todo`.
- [ ] **Step 4: Run** `go test ./...`. Expect PASS.
- [ ] **Step 5: Docs.** README rows for `tasker todo | untodo <ref>... [--scope <s>]`, and extend the `list` row with `--todo[=<scope>]`. Add a CHANGELOG bullet.
- [ ] **Step 6: Commit.** `git commit -m "todo: todo/untodo and list --todo (o1/ff27558)"`.

### Task 4: tasker comment (t0/561843c)

**Files:**
- Modify: `internal/gitbug/write.go` (`AddComment`), with its test in `internal/gitbug/write_test.go` (or the existing write test file)
- Create: `internal/app/comment.go`, `internal/app/comment_test.go`, `internal/cli/comment.go`, `internal/cli/comment_test.go`
- Modify: `internal/cli/root.go`, `README.md`, `CHANGELOG.md`

**Interfaces:**
- Produces:
  - `func (r *Repo) AddComment(id, body string) error`. It goes through `r.change(id, "comment", …)` calling `cached.AddCommentRaw(author, now, body, nil, nil)`, and always reports changed.
  - `func (a *App) AddComment(ref, body string) error`. The body is cleaned with `editor.Clean`; an empty body returns `app.ErrEmptyComment` (`tasker: empty comment, nothing written`) before any write. It heals, resolves and reloads like `Edit`.
  - The TUI (Task 5) uses `AddComment` through `Source`.

- [ ] **Step 1: Write failing tests.**
  - App `TestAddCommentAppends`: two comments → `Task.Comments` has 2 in order, with the bodies as given. `Description` is unchanged.
  - App `TestAddCommentEmptyRefused`: `"  \n"` → `ErrEmptyComment`; no write.
  - CLI `TestCommentWithMessage`: `comment <a> -m "first"` → the headline is `Task <a> commented`; the subject starts `tasker: comment`; `view <a>` shows `first` under "Comments:".
  - CLI `TestCommentFromStdin`: `-m -` with stdin `"from stdin\n"`, run through an internal test using `runWith(args, strings.NewReader(...), …)`, as upgrade_internal_test.go does.
  - CLI `TestCommentFromEmptyStdinWritesNothing` (Review Focus 4): exit 1; stderr has `empty comment`.
  - CLI `TestCommentOpensEditor`: `StubEditor(t, true, …)` returns `"from editor"` → comment written. A second run whose editor returns `""` → exit 1, nothing written.
  - CLI `TestCommentWithoutMessageNotInteractive`: `StubEditor(t, false, …)` → refused; stderr names `-m`.
- [ ] **Step 2: Run** `go test ./internal/app/ ./internal/cli/ -run 'Comment'`. Expect FAIL.
- [ ] **Step 3: Implement.** The CLI reads `-m` through `given(cmd, "message", …)`. `-` → `io.ReadAll(cmd.InOrStdin())`. Absent → if `interactive()`, call `runEditor(e.dir, "")`; otherwise refuse. One `e.command` with `Summary{Verb: "comment"}`; output via `printUpdated` with verb `commented`.
- [ ] **Step 4: Run** `go test ./...`. Expect PASS.
- [ ] **Step 5: Docs.** README row `` `tasker comment <ref> [-m <text> | -m -]` `` | add a comment; without `-m` git's editor opens, `-m -` reads stdin. Add a CHANGELOG bullet.
- [ ] **Step 6: Commit.** `git commit -m "comment: tasker comment (t0/561843c)"`.

### Task 5: TUI keys t, L, n (o1/ff27558, u8/6e31546, t0/561843c)

**Files:**
- Create: `internal/tui/labels.go`, `internal/tui/labels_test.go`
- Modify: `internal/tui/model.go` (Source interface, key switch, help line if any), `internal/tui/fixtures_test.go` (fakeSource), `internal/cli/tuisource.go` (only if an adapter is needed), `README.md` (TUI key table), `CHANGELOG.md`

**Interfaces:**
- Consumes: `app.SetLabels`, `app.CheckLabels`, `app.AddComment`, `task.IsTodo`, `task.TodoLabels`, `task.ValidateLabel`.
- Produces: `Source` gains
  - `SetLabels(ref string, add, remove []string) (bool, error)`
  - `AddComment(ref, body string) error`

  `*app.App` satisfies both directly.

- [ ] **Step 1: Write failing tests** with fakeSource, which records SetLabels and AddComment calls as lines in the existing `write` style:
  - `TestTodoKeyTogglesCursorTask`: `t` on an unlabelled task → SetLabels(add `todo`). `t` again (the fake now reports `todo`) → SetLabels removing `todo`.
  - `TestTodoKeyOnMarkedMixed`: two marked tasks, one with `todo/ui`, one with none → `t` adds `todo` to the second only. Both carrying todo labels → `t` removes each one's `TodoLabels`. One `Command` call in both cases.
  - `TestLabelPromptPrefilledWithCursorLabels`: the cursor task has `[plan spec]` → `L` opens the prompt with input `plan spec`. Editing it to `spec ui` and pressing enter → add `[ui]`, remove `[plan]`.
  - `TestLabelPromptKeepsLabelsNotShared` (Review Focus 5): marked A `[x y]` and B `[y]` → prefill `y`. Submitting `y z` adds `z` to both and removes nothing; A keeps `x`.
  - `TestLabelPromptBadLabelShowsError`: submit `t:bad` → status bar error; no SetLabels call.
  - `TestCommentKeyAddsComment`: `n` with a stub editor returning `"note"` → AddComment(cursor id, `note`). An editor returning only whitespace → no call.
  - All three keys on an unreadable stub → the same refusal the `e` key gives (`refuseStubs`).
- [ ] **Step 2: Run** `go test ./internal/tui/ -run 'TodoKey|LabelPrompt|CommentKey'`. Expect FAIL.
- [ ] **Step 3: Implement** in tui/labels.go:
  - `toggleTodo()`, `editLabels()` and `addComment()`, wired in `key()` as `"t"`, `"L"`, `"n"`.
  - Targets are the marked set if any, else the cursor task, as `applyStatus` chooses them.
  - The prompt splits on whitespace. It reuses `ask(prompt{label: "labels: ", …})`.
  - `addComment` reuses `editExternally("", …)`.
  - Each write goes through `m.command` with summary verbs `todo`/`untodo`, `label`, `comment`, then `rebuild()`.
- [ ] **Step 4: Run** `go test ./...`. Expect PASS.
- [ ] **Step 5: Docs.** Add three TUI key table rows:
  - `t`: toggle todo on the task or the marked tasks.
  - `L`: edit labels (a prompt; with marks, the labels they all share).
  - `n`: add a comment (the editor).

  Add a CHANGELOG bullet.
- [ ] **Step 6: Commit.** `git commit -m "tui: t toggles todo, L edits labels, n comments (o1/ff27558, u8/6e31546, t0/561843c)"`.

### Task 6: label the board (j7/bd4f4a6)

Board step; no commit. Run it with the branch build after Task 5's review is clean.

- [ ] **Step 1:** `go build -o /tmp/claude-1000/s/690623800588/scratchpad/tk ./cmd/tasker`, then `tk --color never list --all`. For each story, `view` it and collect every story whose description has a `Spec:` line, open or closed, plus every subtask whose description ends in a bare `Plan: <file>.md`.
- [ ] **Step 2:** `tk --color never label <spec stories...> --add spec` and `tk --color never label <plan tasks...> --add plan`. Two commands, two board commits.
- [ ] **Step 3:** `tk --color never list --all`. Spot-check the `#spec` / `#plan` tags on the rows.
