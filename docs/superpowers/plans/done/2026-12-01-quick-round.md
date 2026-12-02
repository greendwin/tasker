# Quick Round Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Ship six small list/command fixes (k2+i9, x5, e8, j6, i5, e9) as one release.

**Architecture:** Each fix is local to one layer: list spacing and markers in `internal/render`, the version flag and `edit` in `internal/cli`, category-on-move and the depth limit in `internal/app`. No new packages; e9 reuses `internal/editor` the way the TUI already does.

**Tech Stack:** Go, cobra, git-bug. Tests: `go test ./...`; CLI tests drive `cli.Run` against `testrepo.New(t)`.

**Spec:** `docs/superpowers/specs/2026-12-01-quick-round-design.md`

## Global Constraints

- Windows must keep working: no shell in product code, no `sh` in tests (path and process handling as `internal/editor` does it).
- The annotation column stays at rune offset 57 (`annotationColumn`).
- `--all` output keeps its `[ ]` markers exactly as today.
- Error messages keep the `tasker: ` prefix.
- Ticket aliases are recorded in each commit message (e.g. `fix: list drops the leading blank line (k2, i9)`).
- Each commit ends with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus

1. Verbs that print a headline then a context tree (`done`, `edit`, `move`, `cat`, …) must still have one blank line between the headline and the tree — only `list` loses its leading blank line. (Task 1 pins it.)
2. An empty board under `list` still prints the "no tasks" notice and no stray blank lines. (Task 1.)
3. `tasker edit <ref>` with no flags run by an agent (stdin not a terminal) must not start an editor and hang; it keeps today's error. (Task 6.)
4. Moving a *subtask* (depth 3+) to the root takes its root story's category, not an empty one. (Task 4.)
5. The TUI shares `render.Row`; its pending rows lose the blank marker column too, and its `Lines` must not gain blank lines between groups (the cursor walks `Lines`). (Tasks 1 and 2.)

---

### Task 1: list spacing (k2, i9)

**Files:**
- Modify: `internal/render/list.go` (`tree`, `List`, `ListAll`, `Context`)
- Modify: `internal/cli/list.go` (comment on `listText` that cites the leading blank line)
- Modify: `README.md` (example `list` outputs)
- Test: `internal/render/list_test.go`, `internal/cli/listtext_test.go`, existing golden strings in `internal/cli/*_test.go` and `internal/render/*_test.go`

**Interfaces:**
- Produces: `tree(b, vis, showPending bool, lead bool, o Options) string` — `lead` true emits the leading `"\n"`. `List`/`ListAll` pass `false`; `Context` passes `true`. `Lines` is unchanged.

- [ ] **Step 1: Write the failing tests** in `internal/render/list_test.go`:
  - `TestListHasNoLeadingBlankLine`: a board with one category → `!strings.HasPrefix(List(b, o), "\n")`.
  - `TestListSeparatesCategoryGroupsWithOneBlankLine`: categories `a` and `b`, one story each → output equals `"a   …1 story\n  x1:  …\n\nb   …\n  y1: …\n"` (build the expected with the same padding helpers the existing golden tests use); no blank line before the first header, none after the last row.
  - `TestContextKeepsItsLeadingBlankLine`: `strings.HasPrefix(Context(b, affected, o), "\n")`.
  - `TestLinesHasNoBlankLines`: every `Line` returned by `Lines(b, false, nil, o)` has non-empty `Text`.
- [ ] **Step 2: Run** `go test ./internal/render/ -run 'LeadingBlank|SeparatesCategory|ContextKeeps|LinesHasNo'` — expect the first two to FAIL.
- [ ] **Step 3: Implement.** `tree` takes `lead`; between groups it writes `"\n"` before every header line (`Line.TaskID == ""`) except the first. Groups without headers (no categorised story on the board) get no separators.
- [ ] **Step 4: Run** `go test ./...` and update every golden string that expected the leading `"\n"` from `list` (about 12 sites start with `want := "\n`); context-tree goldens stay as they are. Update the `listText` comment: an all-closed board now renders to `""`.
- [ ] **Step 5: Update README** `list` examples (no leading blank line, blank line between categories).
- [ ] **Step 6: Commit** `fix: list drops the leading blank line and spaces category groups (k2, i9)`.

### Task 2: pending rows drop the blank marker (x5)

**Files:**
- Modify: `internal/render/list.go` (`Row`, `marker`)
- Modify: `README.md` (examples showing `o7:     Build…`)
- Test: `internal/render/list_test.go`, goldens across `internal/cli`, `internal/render`, `internal/tui`

**Interfaces:**
- Consumes: Task 1's `tree`.
- Produces: `marker(s, showPending)` returns `""` for a hidden pending marker; `Row` writes the marker and its trailing space only when the marker is non-empty.

- [ ] **Step 1: Write the failing tests:**
  - `TestPendingRowHasNoMarkerGap`: pending task `x5` "title" at level 0, `showPending=false` → plain row text `"x5: title"`.
  - `TestPendingRowWithAllKeepsMarker`: same with `showPending=true` → `"x5: [ ] title"`.
  - `TestInProgressRowUnchanged`: → `"x5: [~] title"`; in review → `"x5: [~] **review** title"`.
  - `TestPendingRowAnnotationStillAtColumn58`: a pending row with `(+2 subtasks)` → the annotation starts at rune offset 57.
- [ ] **Step 2: Run** `go test ./internal/render/ -run 'MarkerGap|KeepsMarker|RowUnchanged|Column58'` — first one FAILS.
- [ ] **Step 3: Implement** in `Row`/`marker`.
- [ ] **Step 4: Run** `go test ./...`; update goldens where a pending row read `xN:     title` to `xN: title` (CLI, render and TUI tests).
- [ ] **Step 5: Update README** examples.
- [ ] **Step 6: Commit** `fix: pending rows drop the blank marker column (x5)`.

### Task 3: `-V` for `--version` (e8)

**Files:**
- Modify: `internal/cli/root.go:137`
- Test: `internal/cli/root_test.go`

- [ ] **Step 1: Write the failing test** `TestVersionShortFlag`: `cli.Run([]string{"-V"}, …)` exits 0 and prints `"tasker dev\n"` (mirror `TestVersionFlag`).
- [ ] **Step 2: Run** `go test ./internal/cli/ -run VersionShortFlag` — FAIL (unknown shorthand).
- [ ] **Step 3: Implement:** `BoolVarP(&showVersion, "version", "V", false, …)`.
- [ ] **Step 4: Run** `go test ./internal/cli/` — PASS.
- [ ] **Step 5: Commit** `feat: -V prints the version (e8)`.

### Task 4: a task moved to the root keeps its story's category (j6)

**Files:**
- Modify: `internal/app/move.go` (`Move`; doc comment)
- Modify: `internal/cli/move.go:23` help text; `README.md` paragraph on categories
- Test: `internal/app/move_test.go`, `internal/cli/move_test.go`

**Interfaces:**
- Produces: on a move to the root (`parentRef == ""`) of a task that is not already a root, `Move` adds `task.CatPrefix + root.Cat` in the same `SetLabels` call, where `root` is the last element of `a.board.Ancestors(t.ID)`; nothing is added when `root.Cat == ""`.

- [ ] **Step 1: Write the failing tests** in `internal/app/move_test.go`:
  - `TestMoveToRootTakesTheStorysCategory`: story `S` in category `features`, task `T` under it → `Move(T, "")` → `T` is a root with `Cat == "features"`.
  - `TestMoveSubtaskToRootTakesTheRootStorysCategory`: `S`(features) → `T` → `U` → `Move(U, "")` → `U.Cat == "features"`.
  - `TestMoveToRootFromUncategorisedStoryHasNoCategory`: story without category → moved task has `Cat == ""`.
  - `TestMoveUnderATaskStillDropsTheCategory`: existing behavior — a categorised story moved under another task loses its `t:cat:`.
- [ ] **Step 2: Run** `go test ./internal/app/ -run MoveToRoot\|MoveSubtaskToRoot\|MoveUnderATask` — first two FAIL.
- [ ] **Step 3: Implement** in `Move`; update the doc comment.
- [ ] **Step 4: CLI test** in `internal/cli/move_test.go`: `TestMoveToRootKeepsCategory` — after `move <task> --root`, the context tree shows the task under the old story's category header.
- [ ] **Step 5: Update help text** (`internal/cli/move.go:23`): replace "A task moved out from under a story loses the category only a root story may carry." with "A task moved out to the root takes the category of the story it came from." Update README to match.
- [ ] **Step 6: Run** `go test ./...` — PASS.
- [ ] **Step 7: Commit** `fix: a task moved to the root keeps its story's category (j6)`.

### Task 5: remove the depth limit (i5)

**Files:**
- Modify: `internal/app/create.go` (drop `maxDepth`, `ErrTooDeep`, the check at :92)
- Modify: `internal/app/move.go` (drop `ErrSubtreeTooDeep`, the depth block in `checkMove`, `subtreeHeight`)
- Modify: `internal/cli/root.go:107`, `internal/cli/new.go:40`, `internal/cli/move.go:23` help texts; `README.md` "Three levels" section (rename to "Nesting": tasks nest without limit; only a story carries a category)
- Modify: `internal/render/list.go:261` comment only — `isSubtask` stays `Depth >= 3`
- Test: `internal/app/move_test.go:151,173,266`, `internal/app/order_test.go:206`, `internal/cli/new_test.go:100`, `internal/cli/root_test.go:28`; `internal/tui/create_test.go:119` uses the old message only as a fake error string — change it to a neutral message

- [ ] **Step 1: Write the failing tests:**
  - `internal/app`: `TestCreateFourthLevel` — story → task → subtask → `Create` under the subtask succeeds; `Depth == 4`.
  - `TestMoveSubtreeBelowSubtask` — a task with a child moved under a depth-3 subtask succeeds.
  - `internal/cli`: `TestAddNestsAFourthLevel` — `add <subtask> "deep"` exits 0 and the tree shows the row indented one more level with its ref styled as a subtask.
- [ ] **Step 2: Run** `go test ./internal/app/ ./internal/cli/ -run Fourth\|BelowSubtask` — FAIL.
- [ ] **Step 3: Implement:** delete the constant, both errors, their checks and `subtreeHeight`; keep the cycle check (`ErrMoveUnderSelf`).
- [ ] **Step 4:** Delete or convert the tests that pinned the limit (listed above); `root_test.go:28` no longer expects "three levels" in help.
- [ ] **Step 5: Update help texts and README.**
- [ ] **Step 6: Run** `go vet ./... && go test ./...` — PASS; `grep -rn "three levels\|TooDeep\|maxDepth" internal README.md` returns nothing.
- [ ] **Step 7: Commit** `feat: tasks nest without a depth limit (i5)`.

### Task 6: `tasker edit` with no flags opens the editor (e9)

**Files:**
- Modify: `internal/cli/edit.go` (`newEditCmd`, `runEdit`, help text)
- Create: `internal/cli/editor.go` — the CLI's editor hook
- Move: `dropBlankLines` from `internal/tui/create.go` to `internal/editor` as `editor.DropBlankLines(s string) string`, used by both
- Modify: `README.md` commands table / `edit` description
- Test: `internal/cli/edit_test.go`, `internal/editor/editor_test.go`

**Interfaces:**
- Produces, in `internal/cli/editor.go`:
  - `var interactive = func() bool` — true when stdin and stdout are terminals (`isatty` on `os.Stdin`, `os.Stdout`); a variable so tests can flip it.
  - `var runEditor = func(dir, text string) (string, error)` — resolves `editor.Command(dir)`, writes `text` to `editor.NewFile`, runs `File.Cmd(argv)` with `os.Stdin/Stdout/Stderr`, returns `File.Read()`, removes the file. A variable so tests can replace it (no shell in tests).
  - `editorText(title, desc string) string` = `title + "\n\n" + desc`; `parseEditorText(s string) (title, desc string)` = split at the first `"\n"`, `TrimSpace` the title, `editor.DropBlankLines` the rest.
- Consumes: `app.Edit(id, title, desc *string) (bool, error)`.

- [ ] **Step 1: Write the failing tests** in `internal/cli/edit_test.go` (each replaces `runEditor`/`interactive` with `t.Cleanup` restore):
  - `TestEditWithNoFlagsOpensTheEditor`: fake returns `"New title\n\nNew body"` → exit 0, title `New title`, description `New body`, headline `updated`; the fake received `"Build authentication\n\n"` for a story with no description.
  - `TestEditWithNoFlagsUnchangedTextChangesNothing`: fake returns its input → exit 0, headline `was already up to date`, no new git-bug operation (compare with `assertUnchanged`).
  - `TestEditWithNoFlagsEditorFailureChangesNothing`: fake returns `errors.New("boom")` → exit 1, stderr `"tasker: boom\n"` (or the wrapped form the implementation chooses, prefixed `tasker: `), task untouched.
  - `TestEditWithNoFlagsEmptyTitleIsRefused`: fake returns `"\n\nbody"` → exit 1 with the same message `new` uses for an unusable title; task untouched.
  - `TestEditWithNoFlagsNotInteractiveFails`: `interactive` returns false → today's error `"tasker: nothing to edit: pass --title or --desc\n"`, `runEditor` never called. (Replaces `TestEditWithNoFlagsFails`.)
  - In `internal/editor/editor_test.go`: move the existing `dropBlankLines` cases (from TUI tests, if any) to `TestDropBlankLines`.
- [ ] **Step 2: Run** `go test ./internal/cli/ -run EditWithNoFlags` — FAIL.
- [ ] **Step 3: Implement** `internal/cli/editor.go` and the no-flags branch of `runEdit`: when both flags are nil and `interactive()`, read the task, call `runEditor(e.dir, editorText(t.Title, t.Description))`, parse, and call `a.Edit` with both pointers set; `app.Edit` already reports "no change" for identical values. Move `dropBlankLines` to `editor.DropBlankLines` and update `internal/tui/create.go`.
- [ ] **Step 4: Update the help text:** "…A flag that is not given leaves its field as it was. With neither flag, the task opens in git's editor: the first line is the title, the rest the description. An empty --desc \"\" clears the description." and the README.
- [ ] **Step 5: Run** `go vet ./... && go test ./...` — PASS.
- [ ] **Step 6: Manual check:** `GIT_EDITOR=true go run ./cmd/tasker edit <ref>` in a scratch repo prints `was already up to date`.
- [ ] **Step 7: Commit** `feat: tasker edit with no flags opens the editor (e9)`.

### Task 7: close the tickets

- [ ] **Step 1:** `tasker done k2 i9 x5 e8 j6 i5 e9` (run from the repo with the freshly built binary) and check `tasker list` shows none of them.
