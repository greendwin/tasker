# tasker TUI, Interactive, Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `tasker tui` stops being read-only. From the tree a person marks rows, changes status, creates tasks, edits titles, sets categories, reparents and reorders, all applied to the marked set at once. Descriptions open in `$EDITOR`.

**Architecture:** Every write goes through `*app.App`'s existing methods, so the TUI gets the CLI's validation, cascades and self-healing unchanged. `tui.Source` grows the write methods. A thin adapter in `internal/cli` (`tuiSource`) makes `*app.App` satisfy it, because `app.Create` returns an `app` type that `tui` may not name. A new `internal/editor` package resolves the editor the way git does (`git var GIT_EDITOR`), splits it into argv without a shell, and handles the temporary file. The model gains three modes: normal, a one-line prompt and a y/n confirm. The prompt and the confirm both draw in the status bar row. Writes run synchronously inside `Update`. They are local ref writes, and running them inline keeps the board single-threaded.

**Tech Stack:** Go. git-bug v0.12.0. `charm.land/bubbletea/v2 v2.2.0` (`tea.ExecProcess` for the editor, `tea.PasteMsg` for pasted prompt text). `github.com/charmbracelet/x/ansi v0.12.0`. cobra. Standard `testing`.

**Spec:** `docs/superpowers/specs/2026-11-27-tasker-go-rework-design.md`, section **TUI** (Interaction and Editing), **Data model → Status** (the cascades the status keys trigger), and slice 5 of **Suggested slicing**.

**Preceding plans:** `docs/superpowers/plans/done/2026-11-28-tasker-core.md`, `.../2026-11-29-tasker-hierarchy-and-order.md` and `.../2026-11-30-tasker-tui-read-only.md`. Their Global Constraints still hold, except for the two amendments below.

**Scope:** Slice 5: marking, status keys, creation, title, category, reparent, `J`/`K` reorder and `$EDITOR` for descriptions. Out of scope: comments and labels (slice 10, "labels and comments across all three surfaces"), the unsynced count and `F5` (slice 6), and the `/` filter with `n`/`N` (slice 8). This plan keeps `n` and `N` free for slice 8.

## Global Constraints

- **Go** at `go 1.26.0`. git-bug pinned at `v0.12.0`. **No new module dependencies.**
- **Amended:** `internal/tui` imports `internal/task`, `internal/render` and `internal/editor`. It never imports `internal/app` or `internal/gitbug`. `internal/editor` imports nothing from tasker.
- **Amended:** the TUI writes. Every write goes through a `Source` method that `*app.App` implements (via `tuiSource`). `tui` never computes order keys, labels or cascades itself.
- **Windows, Linux and macOS.** The editor is started without a shell. Its argv comes from `editor.Split`, where a backslash is literal. Text read back from the editor has a UTF-8 BOM dropped and CRLF turned into LF before validation.
- **Rows are the CLI's rows.** The only thing the TUI adds to a tree line is a two-column gutter in front of it: `"* "` on a marked row, `"  "` otherwise.
- **Width means display width.** No line wider than the window, prompts included.
- **No network access on any code path.**

### Decisions this plan makes that the spec leaves open

- **Targets.** A batch key (status, `#`, `m`, `J`/`K`) acts on the marked set when it is non-empty, and otherwise on the task under the cursor. `e` and `E` always act on the cursor's task alone. A batch key on a header with nothing marked does nothing.
- **You only act on what you see.** Marks are task ids. Every `rebuild` drops the marks whose task has no line in the tree, whether it was folded away, hidden by `a`, or closed elsewhere. Folding a category therefore unmarks its rows.
- **Marks clear after a batch that fully succeeds**, except after `J`/`K`, so that `J` can be pressed repeatedly. A batch that fails part way keeps the marks, so the person can see what was meant and retry. `esc` clears marks.
- **Status keys:** `s` start, `r` review, `d` done, `x` cancel, `o` reopen (pending). These are the CLI verbs' targets. When `d` or `x` would close open subtasks that are not themselves targets, the TUI asks once for the whole batch, with `close N open subtasks too? y/n`. On `y` it calls `SetStatus(..., force=true)` for each target. Any other key writes nothing. The open-subtask count comes from `Board.Descendants`, so `tui` never needs `app.NeedsForceError`.
- **Creation:** `c` creates a sibling of the cursor's task. On a root story this is a new story in the same category. On a header it is a story in that header's category. On an empty tree it is an uncategorised story. `C` creates a child of the cursor's task. The new task goes last among its siblings, as `tasker new`/`add` place it, and the cursor moves to it. If its category is folded, the category unfolds. In the title prompt, `ctrl+e` switches to `$EDITOR` with the typed title as the first line. The saved file reads like a commit message: the first line is the title and the rest, after leading blank lines are dropped, is the description. An empty title creates nothing.
- **Short values use a prompt in the status row:** `e` title (prefilled), `#` category (prefilled with the cursor story's category; empty ungroups), `m` reparent (`move under (empty for root): ` takes a ref). The prompt editor is minimal: typed and pasted text is appended, `backspace` deletes a rune, `ctrl+u` clears, `enter` submits, and `esc` or `ctrl+c` cancels. Newlines in pasted text become spaces. While a prompt or confirm is open, no other key has its normal meaning, and `q` is a letter.
- **Batches are validated before the first write**, as the CLI's multi-ref verbs are. `#` refuses the whole batch when any target is not a root story (`only root stories have a category`). `m` runs `CheckMove` on every target before any `Move`.
- **`J`/`K` reorder among visible siblings.** Visible siblings are the tasks with the same parent that have a line in the tree. For root stories they must also have the same `Cat`, so a story never moves into another category's group, because a category is a grouping over the one root sequence. Targets must all be visible siblings of one another, or the TUI shows `marked tasks are not siblings`. `J` takes as anchor the first non-target visible sibling after the last target and calls `Order(anchor, targets)`. `K` finds the first non-target visible sibling `p` before the first target. If there is none, nothing is written. If `p` has a non-target visible sibling `pp` before it, the call is `Order(pp, targets)`, and otherwise `OrderFront(targets)`. Targets go in tree order, so a non-contiguous marked set gathers into a block. Hidden siblings keep their keys, because `PlaceAfter` touches only the tasks being moved.
- **The editor** is `git var GIT_EDITOR`, run in the repository. That covers `GIT_EDITOR`, `core.editor`, `VISUAL`, `EDITOR` and git's default, in git's order. `editor.Split` turns it into argv, with the temp file path appended. Shell syntax in the setting (`$VAR`, pipes) is not interpreted. If the editor exits non-zero, nothing is written. If the text is unchanged after `editor.Clean`, nothing is written either, which covers an editor that returns at once, such as `code` without `--wait`. The editor command is resolved once, when `tasker tui` starts. If that fails, `E` and `ctrl+e` show the failure in the status bar.
- **Messages.** Every write error is shown as `oneLine(strings.TrimPrefix(err.Error(), "tasker: "))` in warn style. A notice such as a reclaimed alias is shown dimmed. Either one is cleared by the next key press. A reload error is still cleared only by a successful reload.
- **Key map.** The keys are added to the read-only plan's map. Strings are `KeyPressMsg.String()`, so space is `"space"`.

| Keys | Action |
|---|---|
| `space` | mark or unmark the cursor's task, then move the cursor down a line |
| `esc` | clear the marks |
| `s` `r` `d` `x` `o` | start / review / done / cancel / reopen the targets |
| `c` / `C` | new sibling / new child, title prompt (`ctrl+e` in it: `$EDITOR`) |
| `e` / `E` | edit the cursor task's title (prompt) / description (`$EDITOR`) |
| `#` | set the targets' category (prompt) |
| `m` | move the targets under a parent (prompt) |
| `J` / `K` | move the targets down / up among their visible siblings |

- **Status bar hints** become `space mark  s r d x o status  c C new  e E edit  # cat  m move  J K order  tab detail  q quit`. While marks exist they are prefixed with `N marked  esc clear  `.

## Review Focus

1. **A marked task leaves the view.** This happens when its category is folded, when `a` hides it, or when another process closes it. The next action must not touch it. Task 2.
2. **Closing a parent from the TUI.** `d` on a story with open subtasks asks once for the whole batch. `n`, `esc` or any other key writes nothing, and `y` cascades exactly as `tasker done --force` does. Task 3.
3. **A batch that fails part way.** A write error after the first target leaves the tree showing what landed. The error appears in the status bar and the marks stay. Tasks 3 and 5.
4. **Windows editors.** A `core.editor` of `"C:\Program Files\Notepad++\notepad++.exe" -multiInst -nosession` must split into three words with its backslashes intact. Text saved with CRLF and a BOM must be accepted as the description rather than refused as unsafe. An editor that exits non-zero, or returns without changing anything, must write nothing. Tasks 1 and 7.
5. **`J`/`K` at the edges and across hidden rows.** `K` on the first visible sibling writes nothing. `J` past a hidden closed sibling must visibly move by one row. A root story at the edge of its category must not jump into the neighbouring category. Task 6.

---

### Task 1: `internal/editor`

**Files:**
- Create: `internal/editor/editor.go`
- Test: `internal/editor/editor_test.go`

**Interfaces:**
- Produces:
  ```go
  func Split(s string) ([]string, error)   // whitespace separates; '…' and "…" group; backslash literal
  func Command(dir string) ([]string, error) // Split(`git var GIT_EDITOR` run with cmd.Dir = dir)
  func Clean(s string) string              // drop a leading BOM, CRLF and lone CR → LF, TrimRight " \t\n"
  type File struct{ /* path */ }
  func NewFile(text string) (*File, error) // os.CreateTemp("", "tasker-*.md") holding text
  func (f *File) Path() string
  func (f *File) Cmd(argv []string) *exec.Cmd // argv[0], argv[1:]..., f.Path()
  func (f *File) Read() (string, error)       // Clean of the file's contents
  func (f *File) Remove() error
  ```
  `ErrEmptyCommand = errors.New("tasker: the editor command is empty")` and `ErrUnterminatedQuote = errors.New("tasker: the editor command has an unterminated quote")`.

- [ ] **Step 1: Write the failing tests**

```go
func TestSplit(t *testing.T) {
	// table:
	// "vim"                                   → ["vim"]
	// "  code   --wait "                      → ["code", "--wait"]
	// `"C:\Program Files\Notepad++\notepad++.exe" -multiInst -nosession`
	//                                         → [`C:\Program Files\Notepad++\notepad++.exe`, "-multiInst", "-nosession"]
	// `emacs -nw '+set ft=md'`                → ["emacs", "-nw", "+set ft=md"]
	// `a"b c"d`                               → ["ab cd"]
	// "" and "   "                           → ErrEmptyCommand
	// `vim "x`                                → ErrUnterminatedQuote
}
func TestClean(t *testing.T) {
	// "\uFEFFtitle\r\n\r\nbody\r\n\r\n" → "title\n\nbody"; "a\rb" → "a\nb";
	// "  keep leading\n\tand tabs \t\n" → "  keep leading\n\tand tabs".
}
func TestCommandFollowsGitsOrder(t *testing.T) {
	// dir := testrepo.New(t); t.Setenv("GIT_EDITOR", ""), ("VISUAL", ""), ("EDITOR", "ed-from-env").
	// Command(dir) == ["ed-from-env"]. Then git config core.editor `my-ed --flag`:
	// Command(dir) == ["my-ed", "--flag"].
}
func TestFileRoundTrip(t *testing.T) {
	// NewFile("hello\n"): os.ReadFile(f.Path()) == "hello\n"; overwrite it with "bye\r\n";
	// f.Read() == "bye"; f.Cmd([]string{"ed", "-x"}).Args == ["ed", "-x", f.Path()];
	// f.Remove(): the file no longer exists.
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/editor/ -v`
Expected: FAIL, `undefined: Split`.

- [ ] **Step 3: Implement** the signatures above in `internal/editor/editor.go`. `Command` runs `exec.Command("git", "var", "GIT_EDITOR")` with `Dir = dir`, trims the output and wraps a failure as `tasker: cannot find an editor: <git's stderr, one line>`.

- [ ] **Step 4: Run the package**

Run: `go test ./internal/editor/ && go vet ./internal/editor/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/editor
git commit -m "feat: editor package resolves git's editor and runs it without a shell"
```

---

### Task 2: A writable Source, and marks

**Files:**
- Modify: `internal/tui/model.go`, `internal/tui/tree.go`, `internal/tui/fixtures_test.go`, `internal/tui/tree_test.go` (the gutter shifts every row by two columns), `internal/cli/tui.go`
- Create: `internal/tui/marks.go`, `internal/cli/tuisource.go`
- Test: `internal/tui/marks_test.go`, `internal/cli/tuisource_test.go`

**Interfaces:**
- Consumes: `app.(*App).Create/SetStatus/Edit/SetCategory/CheckMove/Move/Order/OrderFront` as they are today.
- Produces:
  ```go
  // tui.Source gains (every write reloads the board before returning, as *app.App does):
  Create(title, parentRef, description, cat string) (created, reclaimedFrom *task.Task, err error)
  SetStatus(ref string, s task.Status, force bool) ([]*task.Task, error)
  Edit(ref string, title, description *string) (bool, error)
  SetCategory(ref, cat string) (bool, error)
  CheckMove(ref, parentRef string) error
  Move(ref, parentRef string) (bool, error)
  Order(anchorRef string, movedRefs []string) ([]*task.Task, error)
  OrderFront(refs []string) ([]*task.Task, error)

  // cli
  type tuiSource struct{ *app.App } // its Create wraps app.Create; the rest are promoted

  // tui, unexported
  marked map[string]bool                 // model field, non-nil from New
  func (m *Model) targets() []*task.Task // marked tasks in tree order, else the cursor's task, else nil
  func (m *Model) setStatus(text string, warn bool) // the message cleared by the next key press
  ```
  `fakeSource` gains `calls []string`, one `%q`-quoted line per write with refs as passed, in these exact formats: `SetStatus <ref> <status> force=<bool>`, `Create "<title>" parent="<ref>" cat="<cat>" desc="<desc>"`, `Edit <ref> title="<t>"` or `Edit <ref> desc="<d>"`, `SetCategory <ref> "<cat>"`, `CheckMove <ref> <parent>`, `Move <ref> "<parent>"`, `Order <anchor> [<ref> ...]`, `OrderFront [<ref> ...]`. It also gains `writeErr error` and `failAfter int`. With `failAfter` > 0, the write numbered `failAfter`+1 fails with `writeErr`. Each successful write advances `boards` exactly as `Reload` does.

- [ ] **Step 1: Write the failing tests**

```go
func TestSpaceMarksAndMovesDown(t *testing.T) {
	// cursor on ab1, space: line for ab1 starts "* ", cursor now on ad7's line. space on a
	// header marks nothing but still moves down. space on a marked row unmarks it.
}
func TestRowsHaveATwoColumnGutter(t *testing.T) // every non-cursor tree line starts with "  " or "* "
func TestEscClearsMarks(t *testing.T)
func TestTargetsAreMarksInTreeOrderElseTheCursor(t *testing.T) {
	// mark zz1 then ad7: targets() ids == [ad7, zz1]. no marks, cursor on cj5: [cj5].
	// no marks, cursor on a header: nil.
}
func TestMarksOutsideTheTreeAreDropped(t *testing.T) {
	// mark ad7 and cj5; fold backend → targets() == [cj5], and unfolding does not bring ad7 back.
	// mark ac3 with `a` on, press `a` → ac3 unmarked. A reload whose board closes cj5 → cj5 unmarked.
}
func TestHintsShowTheMarkCount(t *testing.T) // 2 marked: status bar starts "2 marked  esc clear  "
func TestMessageClearsOnTheNextKey(t *testing.T) // setStatus("x", true); press down: status bar has no "x"

// internal/cli/tuisource_test.go
func TestTUISourceWritesThroughApp(t *testing.T) {
	// dir := testrepo.New(t); a := app.Open(dir); s := tuiSource{a}; var _ tui.Source = s.
	// created, _, err := s.Create("story", "", "", "backend"): err nil, created.Cat == "backend",
	// s.Board().Tasks[created.ID] != nil. s.SetStatus(created.ID, task.StatusDone, false):
	// Board shows it done.
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/tui/ ./internal/cli/ -run 'Mark|Gutter|Esc|Targets|Hints|Message|TUISource' -v`
Expected: FAIL.

- [ ] **Step 3: Implement**

`treeLines` puts the gutter before the truncated row, and truncates to `w-2`. The cursor's reverse video covers the gutter too. `rebuild` prunes `marked` to the ids present in `m.lines`. `key` clears the transient message first. `runTUI` passes `tuiSource{a}`.

- [ ] **Step 4: Run everything**

Run: `go test ./internal/... && go vet ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/tui internal/cli
git commit -m "feat: tui marks rows, and its source can write through app"
```

---

### Task 3: Status keys and the confirm

**Files:**
- Create: `internal/tui/status.go`
- Modify: `internal/tui/model.go` (mode dispatch), `internal/tui/tree.go` (the status row draws the confirm)
- Test: `internal/tui/status_test.go`

**Interfaces:**
- Consumes: `targets`, `setStatus`, `Source.SetStatus`, `Board.Descendants`.
- Produces: `type mode int` with `modeNormal`, `modeConfirm` and `modePrompt` (`modePrompt` is used from Task 4). Model fields `mode` and `pending func() tea.Cmd`, the action a `y` runs. `func (m *Model) confirm(question string, yes func() tea.Cmd)`. `func (m *Model) applyStatus(s task.Status)`.

- [ ] **Step 1: Write the failing tests**

```go
func TestStatusKeysCallSetStatus(t *testing.T) {
	// cursor on ae2, each of s r o: calls == ["SetStatus <ae2 id> in-progress force=false"], etc.
	// d on zz1 (no children): "SetStatus <zz1> done force=false".
}
func TestStatusAppliesToTheMarkedSetInTreeOrder(t *testing.T) {
	// mark zz1 and cj5, press s: two calls, cj5 first; marks cleared afterwards.
}
func TestDoneWithOpenSubtasksAsksOnce(t *testing.T) {
	// mark ab1 and zz1, press d: no calls; status row reads "close 3 open subtasks too? y/n"
	// (ad7, ae2, af9). press n: no calls, mode normal, marks kept. Again d, then y:
	// calls == [ab1 force=true, zz1 force=true].
}
func TestOpenSubtasksThatAreTargetsDoNotCount(t *testing.T) {
	// mark ae2 and af9, press x: no confirm, two calls with force=false.
}
func TestConfirmSwallowsOtherKeys(t *testing.T) // in confirm, q neither quits nor writes; it cancels
func TestStatusOnAHeaderWithNoMarksDoesNothing(t *testing.T)
func TestBatchFailureStopsShowsTheErrorAndKeepsMarks(t *testing.T) {
	// mark cj5 and zz1; failAfter=1, writeErr "tasker: disk full"; press s:
	// calls has both SetStatus entries (the second is the one that failed); the status bar
	// shows "disk full" in warn; both marks are still present; the tree shows the first write.
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/tui/ -run 'Status|Done|Open|Confirm|Batch' -v`
Expected: FAIL.

- [ ] **Step 3: Implement**

`applyStatus` counts open descendants of every target, excluding targets, when the status is done or cancelled. With any, it calls `confirm`. Otherwise it writes each target in turn with `force` false, stopping at the first error. After the writes, call `rebuild()` whether they succeeded or not. In `modeConfirm`, `y` runs `pending`, and every other key cancels.

- [ ] **Step 4: Run the package**

Run: `go test ./internal/tui/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/tui
git commit -m "feat: tui status keys apply to the marked set, asking before closing open subtasks"
```

---

### Task 4: The prompt, creation and title edit

**Files:**
- Create: `internal/tui/prompt.go`, `internal/tui/create.go`
- Modify: `internal/tui/model.go`, `internal/tui/tree.go`
- Test: `internal/tui/prompt_test.go`, `internal/tui/create_test.go`

**Interfaces:**
- Consumes: `mode`, `setStatus`, `Source.Create`, `Source.Edit`, `render.Ref`.
- Produces:
  ```go
  type prompt struct {
      label  string                // e.g. "title: "
      input  []rune
      submit func(string) tea.Cmd
      editor func(string) tea.Cmd  // ctrl+e; nil when the prompt has none
  }
  func (m *Model) ask(p prompt)
  func (m *Model) create(child bool) // c / C
  func (m *Model) finishCreate(parentRef, cat, title, description string) // write, move cursor, unfold
  ```
  Prompt labels: `new story: `, `new task under <ref>: `, `title: `.

- [ ] **Step 1: Write the failing tests**

```go
func TestPromptEditing(t *testing.T) {
	// ask a prompt; type "ab", backspace, "漢", paste "x\ny": submit receives "a漢x y".
	// ctrl+u clears. esc and ctrl+c each cancel with no submit and mode normal. q types "q".
}
func TestPromptNeverExceedsTheWidth(t *testing.T) {
	// 20 columns, 50 runes typed: the status row's width <= 20 and it ends with the
	// last typed rune (the input scrolls, the label stays when it fits).
}
func TestCreateSiblingStoryKeepsTheCategory(t *testing.T) {
	// cursor on ab1, c, type "New story", enter:
	// calls == [`Create "New story" parent="" cat="backend" desc=""`]; cursor on the created task.
}
func TestCreateOnAHeaderUsesItsCategory(t *testing.T) // tooling header, c → cat="tooling"
func TestCreateSiblingTask(t *testing.T)              // cursor on ad7, c → parent=<ab1 id>, cat=""
func TestCreateChild(t *testing.T)                    // cursor on ae2, C → label "new task under ae2: ", parent=<ae2 id>
func TestCreateOnEmptyTree(t *testing.T)              // empty board, c → parent="" cat=""
func TestCreateUnfoldsAFoldedCategory(t *testing.T)   // fake returns a task in folded "backend": header unfolds, cursor on it
func TestCreateErrorShows(t *testing.T)               // writeErr "tasker: tasks nest three levels deep at most…" on C at af9: message shown
func TestReclaimedAliasIsANotice(t *testing.T)        // fake returns reclaimedFrom: dimmed "alias <x> reclaimed from closed <ref>"
func TestEditTitlePrefills(t *testing.T) {
	// cursor on ad7, e: prompt "title: Implement JWT tokens"; ctrl+u, "JWT", enter:
	// calls == [`Edit <ad7 id> title="JWT"`]. e on a header does nothing.
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/tui/ -run 'Prompt|Create|Reclaimed|EditTitle' -v`
Expected: FAIL.

- [ ] **Step 3: Implement**

The status row in `modePrompt` is `label + visible tail of input`. It is truncated so that the end of the input is always shown. `create` works out the parent and category from the cursor line under the rules in Decisions. It leaves the `editor` hook nil until Task 7. `finishCreate` deletes the category from `folded` before `rebuild`, then puts the cursor on the created task's line.

- [ ] **Step 4: Run the package**

Run: `go test ./internal/tui/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/tui
git commit -m "feat: tui creates tasks and edits titles from a one-line prompt"
```

---

### Task 5: Category and reparent

**Files:**
- Create: `internal/tui/move.go`
- Modify: `internal/tui/model.go`
- Test: `internal/tui/move_test.go`

**Interfaces:**
- Consumes: `ask`, `targets`, `Source.SetCategory`, `Source.CheckMove`, `Source.Move`.
- Produces: `func (m *Model) setCategory()` (`#`) and `func (m *Model) reparent()` (`m`). Labels: `category: ` and `move under (empty for root): `.

- [ ] **Step 1: Write the failing tests**

```go
func TestCategoryPrefillsAndApplies(t *testing.T) {
	// cursor on ab1, #: prompt "category: backend"; ctrl+u, "api", enter:
	// calls == [`SetCategory <ab1> "api"`]. Empty input → SetCategory <ab1> "".
}
func TestCategoryRefusesABatchWithANonRoot(t *testing.T) {
	// mark cj5 and ad7, #, "x", enter: calls empty, message "only root stories have a category".
}
func TestCategoryOnMarkedStories(t *testing.T) // mark cj5 and zz1: two SetCategory calls, marks cleared
func TestReparentChecksAllBeforeMoving(t *testing.T) {
	// mark zz1 and ad7, m, "cj5", enter: calls == [CheckMove zz1 cj5, CheckMove ad7 cj5,
	// Move zz1 cj5, Move ad7 cj5]. With the fake's CheckMove failing on ad7: no Move calls, message shown.
}
func TestReparentToRoot(t *testing.T)    // cursor on af9, m, enter on empty → `Move <af9 id> ""`
func TestReparentFailureMidBatch(t *testing.T) // failAfter on the second Move: first landed, message, marks kept
```

The fake needs `checkMoveErr map[string]error`, keyed by ref.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/tui/ -run 'Category|Reparent' -v`
Expected: FAIL.

- [ ] **Step 3: Implement** the two prompts. Each validates every target before writing, writes in tree order, stops at the first error, rebuilds, and clears the marks only on full success.

- [ ] **Step 4: Run the package**

Run: `go test ./internal/tui/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/tui
git commit -m "feat: tui sets categories and reparents the marked set"
```

---

### Task 6: `J`/`K` reorder

**Files:**
- Create: `internal/tui/order.go`
- Modify: `internal/tui/model.go`
- Test: `internal/tui/order_test.go`

**Interfaces:**
- Consumes: `targets`, `Source.Order`, `Source.OrderFront`.
- Produces: `func (m *Model) visibleSiblings(t *task.Task) []*task.Task` (tree order, same parent, has a line, same `Cat` for roots). `func (m *Model) reorder(down bool)`.

- [ ] **Step 1: Write the failing tests**

Fixture: backend story `ab1` children `ac3` (done, hidden unless `a`), `ad7`, `ae2`. Add a pending `ag4` (ord "d") under `ab1` for these tests.

```go
func TestJMovesAfterTheNextVisibleSibling(t *testing.T) {
	// cursor on ad7, J: calls == [`Order <ae2> [<ad7>]`]; cursor still on ad7 after rebuild.
}
func TestJAtTheBottomWritesNothing(t *testing.T)        // cursor on ag4, J: no calls
func TestKAfterTheSiblingTwoUp(t *testing.T)            // cursor on ag4, K: Order <ad7> [<ag4>]
func TestKToTheFrontUsesOrderFront(t *testing.T)        // cursor on ae2, K: OrderFront [<ae2>]
func TestKOnTheFirstVisibleWritesNothing(t *testing.T)  // cursor on ad7 (ac3 hidden), K: no calls
func TestKSkipsOnlyVisibleRows(t *testing.T) {
	// with `a` on, cursor on ad7, K: OrderFront [<ad7>] (ac3 is now visible and is passed).
}
func TestRootsStayInTheirCategory(t *testing.T) {
	// cursor on ab1 (only backend story), J and K: no calls. cj5 in tooling, K: no calls.
	// Two uncategorised stories zz1, zz2: cursor on zz2, K → OrderFront [<zz2>].
}
func TestMarkedBlockMovesTogether(t *testing.T) {
	// mark ad7 and ae2, J: Order <ag4> [<ad7>, <ae2>]; marks kept.
}
func TestMarkedNonSiblingsRefuse(t *testing.T) // mark ad7 and af9, J: no calls, "marked tasks are not siblings"
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/tui/ -run 'TestJ|TestK|Roots|MarkedBlock|NonSiblings' -v`
Expected: FAIL.

- [ ] **Step 3: Implement** `reorder` using the anchor rules in Decisions. Pass refs as task ids.

- [ ] **Step 4: Run the package**

Run: `go test ./internal/tui/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/tui
git commit -m "feat: tui J and K reorder the marked set among visible siblings"
```

---

### Task 7: `$EDITOR`, wiring and docs

**Files:**
- Create: `internal/tui/edit.go`
- Modify: `internal/tui/model.go` (`Options.Editor`, the `exec` field), `internal/tui/create.go` (the `ctrl+e` hook), `internal/cli/tui.go` (resolve the editor, `Long` text), `README.md` (The TUI section: drop "read-only", add the keys from Decisions and a line on the editor)
- Test: `internal/tui/edit_test.go`, `internal/cli/tui_test.go`

**Interfaces:**
- Consumes: `editor.NewFile`, `(*editor.File).Cmd/Read/Remove`, `Source.Edit`, `finishCreate`.
- Produces:
  ```go
  type Options struct {
      Color     bool
      Editor    []string // argv from editor.Command; nil when it could not be resolved
      EditorErr error    // why Editor is nil
  }
  // Model field, tea.ExecProcess unless a test replaces it:
  exec func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd
  type editedMsg struct{ file *editor.File; err error; done func(text string) }
  ```
  `E` writes the description to a file and execs. Then, on `editedMsg`: on an exec error the message is `editor failed: <err>`. Otherwise it reads, removes the file, and calls `done`. `done` for `E` calls `Edit(id, nil, &text)` only when the text differs from `editor.Clean(t.Description)`. `done` for `ctrl+e` splits title from description and calls `finishCreate`. An empty title gives the notice `nothing created: the title was empty`.

- [ ] **Step 1: Write the failing tests**

```go
// fakeExec writes content to the last arg of c.Args and returns a Cmd yielding fn(err).
func TestEditDescriptionWritesWhatWasSaved(t *testing.T) {
	// Options.Editor ["ed"]; cursor on ad7; E: the exec saw Args ["ed", <path>] and the file
	// held "Sign with RS256 and rotate keys."; the fake saves "\uFEFFNew text\r\nline 2\r\n":
	// calls == [`Edit <ad7> desc="New text\nline 2"`]; the temp file is gone.
}
func TestEditorUnchangedWritesNothing(t *testing.T)  // saves the same text + "\n": no calls
func TestEditorFailureWritesNothing(t *testing.T)    // fn(errors.New("exit status 1")): no calls, "editor failed: exit status 1"
func TestNoEditorSaysWhy(t *testing.T)               // Editor nil, EditorErr "tasker: cannot find an editor: x": E shows "cannot find an editor: x"
func TestCreateInEditor(t *testing.T) {
	// cursor on ad7, c, type "Draft", ctrl+e: file holds "Draft\n\n"; fake saves
	// "Real title\n\n\nBody line\n": calls == [`Create "Real title" parent="<ab1 id>" cat="" desc="Body line"`].
	// A save of "\n\n" creates nothing and shows the notice.
}

// internal/cli/tui_test.go
func TestTUIHelpIsNoLongerReadOnly(t *testing.T) // `tasker tui --help` output does not contain "read-only"
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/tui/ ./internal/cli/ -run 'Editor|EditDescription|NoEditor|CreateInEditor|TUIHelp' -v`
Expected: FAIL.

- [ ] **Step 3: Implement**

`runTUI` calls `editor.Command(e.dir)` after the terminal check and passes the argv or the error in `Options`. `Long` becomes: "Show the task tree full-screen and work on it: mark rows with space, change status, create, edit, move and reorder tasks. Descriptions open in the editor git uses. The view refreshes on its own when the tasks change, including changes another tasker makes in another terminal or worktree."

- [ ] **Step 4: Run everything and try it**

Run: `go vet ./... && go test ./... -race`
Expected: PASS.

Then, in a scratch repository, run `go run ./cmd/tasker tui` and check these by hand:
- Mark two tasks and press `d`.
- Press `c`, type a title and press `enter`.
- Press `E` on a task, then save and quit the editor. The TUI resumes and the detail panel shows the new description.
- Press `J` and `K`.
- In another terminal, run `tasker list`. It agrees with the TUI.

- [ ] **Step 5: Commit**

```bash
git add internal/tui internal/cli README.md
git commit -m "feat: tui opens descriptions in the editor and documents its keys"
```

`CHANGELOG.md` is not edited here. `prepare-release` writes it.
