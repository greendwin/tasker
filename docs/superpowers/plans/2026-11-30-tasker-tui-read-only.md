# tasker TUI, Read-Only, Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `tasker tui` opens a full-screen, read-only view of the task tree. It has foldable category headers, a detail panel that `tab` toggles, and live refresh when another process changes the tasks.

**Architecture:** Three layers below the screen change, and one new layer is added. `internal/render` exposes the tree as structured lines (`render.Lines`) and a task's detail without the board-wide repair aside (`render.Detail`), so the CLI and the TUI draw rows with the same code. `internal/gitbug` gains a watching open that passes git-bug's own change source to its cache and turns the cache's entity events into a coalescing `<-chan struct{}`. `internal/app` passes that channel through. The new `internal/tui` package is a Bubble Tea model over a small `Source` interface (`*app.App` satisfies it), so every behaviour is tested against hand-built boards with no repository and no terminal. `internal/cli` adds `tasker tui`.

**Tech Stack:** Go. [git-bug](https://github.com/git-bug/git-bug) v0.12.0, pinned as before. [Bubble Tea v2](https://github.com/charmbracelet/bubbletea) `charm.land/bubbletea/v2 v2.2.0`. `github.com/charmbracelet/x/ansi v0.12.0` for display-width truncation and wrapping. cobra. Standard `testing`.

**Spec:** `docs/superpowers/specs/2026-11-27-tasker-go-rework-design.md`, sections **TUI** and **Sync** (the paragraph on live local refresh), and slice 4 of **Suggested slicing**.

**Preceding plans:** `docs/superpowers/plans/done/2026-11-28-tasker-core.md` and `docs/superpowers/plans/done/2026-11-29-tasker-hierarchy-and-order.md`. Their Global Constraints still hold in full.

**Scope:** Slice 4: the tree, categories, the detail panel toggle, and live local refresh. Out of scope: marking, status keys, creation, reordering and `$EDITOR` (slice 5); the unsynced count, `F5` and the sync timer (slice 6); the `/` filter (slice 8). The TUI writes nothing, and that includes repairs.

**Brainstorm mockup:** `.superpowers/brainstorm/1433-1795818764/content/tui-layout.html`. The spec settled on a hybrid of its layouts A and B: a full-width tree, with the detail panel shown on the right only when toggled.

## Global Constraints

- **Go** at `go.mod`'s existing `go 1.26.0`. git-bug stays pinned at `v0.12.0`.
- **New direct dependencies, pinned exactly:** `charm.land/bubbletea/v2 v2.2.0` and `github.com/charmbracelet/x/ansi v0.12.0`. No lipgloss and no bubbles: the layout is two padded columns and a status line.
- **`internal/gitbug` is the only package that may import `github.com/git-bug/...`.** `TestOnlyGitbugPackageImportsGitBug` enforces this, and `internal/tui` counts like any other package.
- **`internal/tui` imports `internal/task` and `internal/render`, never `internal/app` or `internal/gitbug`.** It sees storage only through its `Source` interface.
- **Windows, Linux and macOS.** No path handling in `internal/tui`. Ref watching is git-bug's `repository.NewAutoSource`, which covers loose refs, `packed-refs` rewrites, Windows, and network or 9p filesystems (it falls back to polling on those).
- **Rows are the CLI's rows.** Every tree line comes from `render.Lines`. The TUI never formats a task row itself.
- **Stored text never emits an escape sequence.** `render` already strips control characters. The TUI adds escapes only for the cursor's reverse video and the status bar's styles.
- **Width means display width** (`ansi.StringWidth`), never bytes or runes. No line the TUI emits may be wider than the window.
- **No network access on any code path.**

### Decisions this plan makes that the spec leaves open

- **Live refresh uses git-bug's change sources, not a watcher of our own.** v0.12.0's cache accepts a `repository.ChangeSource` and reports changed entities to registered `cache.Observer`s. `repository.NewAutoSource(gitDir, 2*time.Second)` uses fsnotify on `refs/bugs`, `refs/identities` and `packed-refs`, and polls every 2s wherever watching cannot work. `repository.FindGitDir` already returns the common git directory for a linked worktree. This settles the spec's "builder picks the watch mechanism".
- **The TUI keeps the cache open for its lifetime.** git-bug v0.12.0 takes no process-wide lock, so an agent's `tasker done` in another terminal writes while the TUI is open. Task 2 tests this.
- **Only category headers fold**, which is all the spec asks for. Stories and tasks always show their open children.
- **The cursor is the row's uncoloured text in reverse video**, padded to the pane width. Repainting a coloured row inside a background would have its inner resets cut the highlight short. Reverse video is not a colour, so the cursor shows under `--color=never` and `NO_COLOR` too.
- **Headers show `▾` or `▸`** in the TUI only, through `render.Lines`'s `folded` argument. The CLI passes `nil` and stays byte-for-byte unchanged.
- **The detail panel takes two-fifths of the width** (`width*2/5`), after a ` │ ` separator. Below 60 columns an open panel replaces the tree instead. The panel shows `render.Detail`: `render.View` without the board-wide repairs aside. The repairs show as a count in the status bar instead.
- **The status bar is one line.** On the left are the key hints. On the right is a reload error in warn style, or, when there is none and the board has repairs, `N repaired for display` dimmed.
- **Key map** (Bubble Tea `KeyPressMsg.String()` values):

| Keys | Action |
|---|---|
| `up` `k` / `down` `j` | cursor up / down a line (headers included) |
| `home` `g` / `end` `G` | first / last line |
| `pgup` / `pgdown` | a tree-pane height up / down |
| `enter` | on a header: fold or unfold it. On a task: open the detail panel |
| `left` `h` / `right` `l` | on a header: fold / unfold. On a task: nothing |
| `tab` | toggle the detail panel |
| `ctrl+u` / `ctrl+d` | scroll the detail panel half its height, when it is open |
| `a` | toggle closed tasks, which is `--all` (also shows pending markers) |
| `q` `ctrl+c` | quit |

## Review Focus

These five things follow from the spec, a person will hit them, and no happy path exercises them. Each one has its test in the task that owns the code.

1. **Another process writes while the TUI is open.** An agent in another worktree runs `tasker done c4`. The write must succeed despite the TUI's open cache, and the TUI must show it without a keypress. Tasks 2 and 5.
2. **The task under the cursor leaves the view.** It can be closed elsewhere while closed tasks are hidden, or hidden by toggling `a`. The cursor must land on a neighbouring line. It must not go out of range, and it must not jump to the top. Tasks 3 and 5.
3. **A narrow window with long or wide-character titles.** No emitted line is wider than the window and no row wraps. The fixtures include CJK text, which is two columns per rune. Tasks 3 and 4.
4. **Degenerate sizes and boards:** an empty repository, a board of only closed tasks, a window of 0×0 (before the first `WindowSizeMsg`), 1×1, or 10×2. None of these may panic. An empty tree says `No tasks to show.`, the same text as `tasker list`. Task 3.
5. **A reload that fails mid-session.** The board stays as it was, the error shows in the status bar rather than ending the program, and the next change tries again. Task 5.

---

### Task 1: Structured tree lines and task detail in `render`

**Files:**
- Modify: `internal/render/list.go`, `internal/render/view.go`
- Test: `internal/render/list_test.go`, `internal/render/view_test.go`

**Interfaces:**
- Consumes: the existing unexported `visible`, `groupRoots`, `header`, `writeTree`/`Row`, `annotate`, `writeRepairs`.
- Produces:
  ```go
  // Line is one line of the tree: a category header or a task row.
  type Line struct {
      TaskID string // "" for a header
      Cat    string // the group's category; "" for the uncategorised group
      Text   string // styled per Options.Color, no newline
  }
  func Lines(b *task.Board, all bool, folded map[string]bool, o Options) []Line
  func Detail(b *task.Board, t *task.Task, o Options) string
  ```

- [ ] **Step 1: Write the failing tests**

Use the existing `board(t, specs...)` fixtures in `list_test.go`.

```go
func TestListIsALeadingBlankLineAndTheLines(t *testing.T) {
	// For a board with two categories and an uncategorised story, and for all in {false,true}:
	// render.List / render.ListAll == "\n" + join(Text of render.Lines(b, all, nil, o), "\n") + "\n".
	// Checked with Color both off and on.
}

func TestLinesCarryTaskIDAndCategory(t *testing.T) {
	// The header line has TaskID == "" and Cat == "backend". Each row beneath it has its
	// task's ID and Cat == "backend", including subtasks, whose own t:cat: is empty.
}

func TestLinesWithoutFoldingHaveNoDisclosureGlyph(t *testing.T) {
	// folded == nil: no Text contains "▾" or "▸".
}

func TestLinesFoldACategory(t *testing.T) {
	// folded = {"backend": true}: the backend header reads "▸ backend", none of backend's
	// task rows is present, and tooling's header reads "▾ tooling" with its rows present.
	// folded = {"": true} folds the "(uncategorized)" group the same way.
}

func TestLinesKeepTheStoryCountInTheAnnotationColumn(t *testing.T) {
	// With a glyph, the plain header's story count still starts at rune 57,
	// counted from 0, the same column as a row's "(+N subtasks)".
}

func TestDetailIsViewWithoutTheRepairs(t *testing.T) {
	// A board with one repair (a dangling t:parent:):
	// render.View(b, x, o) == render.Detail(b, x, o) + <the repairs aside>, and
	// render.Detail contains no "repaired" text. On a board with no repairs, View == Detail.
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/render/ -run 'TestLines|TestListIsALeading|TestDetail' -v`
Expected: FAIL, `undefined: render.Lines`, `undefined: render.Detail`.

- [ ] **Step 3: Implement**

Refactor `tree` so that it builds `[]Line` through an unexported `lines(b, vis, showPending, folded, o)` and joins them. `List`, `ListAll` and `Context` keep their output byte-for-byte, and `Lines(b, all, folded, o)` is `lines(b, visible(b, all), all, folded, o)`. `header` takes the glyph: it is `""` when `folded == nil`, and otherwise `"▾ "` or `"▸ "`. The glyph goes into the plain text that `annotate` pads from, so the count's column does not move. Headers still appear only when some visible group has a category, as now. Split `View` into `Detail` (everything but `writeRepairs`) and `View` (which is `Detail` followed by `writeRepairs`).

- [ ] **Step 4: Run the whole package**

Run: `go test ./internal/render/ ./internal/cli/`
Expected: PASS, with the existing golden tests unchanged.

- [ ] **Step 5: Commit**

```bash
git add internal/render
git commit -m "feat: render the tree as structured lines and a task's detail without repairs"
```

---

### Task 2: A watching repository handle

**Files:**
- Modify: `internal/gitbug/repo.go`, `internal/app/app.go`
- Test: `internal/gitbug/watch_test.go`, `internal/app/app_test.go`

**Interfaces:**
- Consumes: `repository.FindGitDir`, `repository.OpenDefault`, `repository.NewAutoSource(gitDir string, poll time.Duration)`, `cache.NewRepoCacheNoEvents(repo, source)`, `(*cache.RepoCache).Bugs().RegisterObserver(repoName string, o cache.Observer)` and `UnregisterObserver(o)`. `cache.Observer` is `EntityEvent(event cache.EntityEventType, repoName, typename string, id entity.Id)`. It is called synchronously on the writer's or the sync worker's goroutine and must not block.
- Produces:
  ```go
  // gitbug
  func OpenWatching(dir string, poll time.Duration) (*Repo, error)
  func (r *Repo) Changed() <-chan struct{} // nil for a Repo from Open
  // app
  func OpenWatching(dir string) (*App, error) // poll period const watchPoll = 2 * time.Second
  func (a *App) Changed() <-chan struct{}
  ```

- [ ] **Step 1: Write the failing tests**

```go
// internal/gitbug/watch_test.go
func TestOpenHasNoChangeSignal(t *testing.T) {
	// gitbug.Open(testrepo.New(t)).Changed() == nil
}

func TestOpenWatchingSignalsAWriteFromAnotherHandle(t *testing.T) {
	// dir := testrepo.New(t); w := OpenWatching(dir, 100*time.Millisecond)
	// other := Open(dir); other.Create("written elsewhere", "", nil) succeeds — the
	// watcher's open cache does not lock it out; other.Close().
	// Receive from w.Changed() within 10s, else t.Fatal("no change signalled").
	// w.Snapshots() then contains a snapshot titled "written elsewhere".
}

func TestChangedCoalescesABurst(t *testing.T) {
	// Five Creates through another handle with nothing reading w.Changed(): all five
	// return within 10s in total (the observer never blocks a writer). Then one receive
	// succeeds within 10s, and once it has, w.Snapshots() holds all five.
}

// internal/app/app_test.go
func TestOpenWatchingSeesAnotherProcessesCreate(t *testing.T) {
	// a := app.OpenWatching(dir); b := app.Open(dir); b.Create("elsewhere", "", "", "")
	// b.Close(); <-a.Changed() within 10s; a.Reload(); a.Board() has a task titled "elsewhere".
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/gitbug/ ./internal/app/ -run 'Watching|ChangeSignal|Coalesces' -v`
Expected: FAIL, `undefined: gitbug.OpenWatching`.

- [ ] **Step 3: Implement**

`Repo` gains `changed chan struct{}` (buffer 1) and an `observer` field. `OpenWatching` follows `Open` but passes `repository.NewAutoSource(gitDir, poll)` as the change source. After the load it registers an observer whose `EntityEvent` does a `select { case ch <- struct{}{}: default: }`. `Close` unregisters the observer before it closes the cache. The channel is never closed, because the observer may still be called while the cache shuts down. `Open` is unchanged apart from leaving `changed` nil. `app.OpenWatching` mirrors `OpenWithRand` with `gitbug.OpenWatching(dir, watchPoll)`.

- [ ] **Step 4: Run the packages**

Run: `go test ./internal/gitbug/ ./internal/app/`
Expected: PASS, with `TestOnlyGitbugPackageImportsGitBug` still passing.

- [ ] **Step 5: Commit**

```bash
git add internal/gitbug internal/app
git commit -m "feat: open a repository that signals changes made by other processes"
```

---

### Task 3: The tree pane

**Files:**
- Modify: `go.mod`, `go.sum` (`go get charm.land/bubbletea/v2@v2.2.0 github.com/charmbracelet/x/ansi@v0.12.0`)
- Create: `internal/tui/model.go`, `internal/tui/tree.go`
- Test: `internal/tui/fixtures_test.go`, `internal/tui/tree_test.go`

**Interfaces:**
- Consumes: `render.Lines`, `render.Line`, `render.NewStyles`, `task.Board`.
- Produces:
  ```go
  type Source interface {
      Board() *task.Board
      Reload() error
      Changed() <-chan struct{}
  }
  type Options struct{ Color bool }
  func New(src Source, o Options) *Model
  func (m *Model) Init() tea.Cmd                         // nil until Task 5
  func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd)
  func (m *Model) View() tea.View                        // AltScreen: true, content m.screen()
  // unexported, used by later tasks and in-package tests:
  func (m *Model) screen() string                        // height lines joined by "\n"
  func (m *Model) rebuild()                              // recompute lines from board/all/folded, keep cursor (see Step 3)
  func (m *Model) cursorLine() render.Line
  ```
  Model state: `src`, `opts`, `width`, `height`, `all bool`, `folded map[string]bool` (non-nil from `New`), `lines` and `plain []render.Line` (the same call with `Color: false`), `cursor`, `top int`, `status string`.

- [ ] **Step 1: Write the fixtures and the failing tests**

`fixtures_test.go` holds a `fakeSource` (fields `boards []*task.Board` returned in turn by `Reload`, `err error`, `ch chan struct{}`). It also holds a `taskSpec`/`board` helper with the same shape as `internal/render/list_test.go`'s, plus these helpers:

```go
func press(k string) tea.KeyPressMsg // "down"→{Code: tea.KeyDown}, "up", "home", "end", "pgup",
                                     // "pgdown", "left", "right", "enter", "tab", "ctrl+c",
                                     // "ctrl+d", "ctrl+u"; one rune → {Code: r, Text: k}
func sized(m *Model, w, h int) *Model // m.Update(tea.WindowSizeMsg{Width: w, Height: h})
func plainScreen(m *Model) []string   // strings.Split(ansi.Strip(m.screen()), "\n")
```

The standard fixture is category `backend` with story `ab1` holding tasks `ac3` (done), `ad7` (in-review) and `ae2` (pending), with `ae2` holding subtask `af9`. It also has category `tooling` with story `cj5` (open), and an uncategorised story `zz1`.

```go
func TestTreeShowsTheListRowsAndAStatusBar(t *testing.T) {
	// sized(New(src, Options{}), 80, 12): plainScreen's first lines are exactly the
	// strings.Split of render.Lines(b, false, folded{}, plain) Text, except that headers carry "▾ ".
	// The screen has 12 lines; the last is the status bar "↑↓ move  ←→ fold  a all  q quit".
}

func TestCursorStartsOnTheFirstTaskRow(t *testing.T)      // cursorLine().TaskID == ab1's ID
func TestCursorMovesAndStopsAtTheEnds(t *testing.T)       // up at line 0 stays; end then down stays; g/G/home/end
func TestCursorRowIsReverseVideo(t *testing.T) {
	// Raw screen(): the cursor's line starts with "\x1b[7m" and ends with "\x1b[27m",
	// and has width == pane width. No other line contains "\x1b[7m". Holds with Color false.
}
func TestEnterOnAHeaderFoldsAndUnfolds(t *testing.T) {
	// Cursor to the backend header, enter: "▸ backend", none of ab1/ac3/ad7/ae2/af9 shown,
	// cursor still on the header. enter again: restored. left/h fold and right/l unfold the same.
}
func TestATogglesClosedTasksAndKeepsTheCursorTask(t *testing.T) {
	// a: ac3 "[x]" row appears, and pending rows show "[ ]". The cursor's TaskID is unchanged.
	// Put the cursor on ac3, press a: ac3 is hidden and the cursor is on the line that took
	// its index (clamped to the last line), not line 0.
}
func TestTreeScrollsToKeepTheCursorVisible(t *testing.T) {
	// 30 uncategorised stories, window 80×6 (5 tree lines): pressing down 12 times shows the
	// cursor's row on screen, and pgup/pgdown move by 5 lines.
}
func TestNoLineIsWiderThanTheWindow(t *testing.T) {
	// A title of 100 "x", a title "漢字のタイトル" repeated 10 times, and width 30:
	// every line of screen() has ansi.StringWidth <= 30, and truncated rows end in "…".
}
func TestEmptyBoardSaysNoTasks(t *testing.T) // empty board, and an only-closed board: line 0 is "No tasks to show."
func TestDegenerateSizesDoNotPanic(t *testing.T) {
	// No WindowSizeMsg: screen() == "". Then sizes 1×1, 10×2, 5×1 each render
	// without panicking, with at most height lines.
}
func TestQQuits(t *testing.T) // q and ctrl+c return a Cmd whose message is tea.QuitMsg
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/tui/ -v`
Expected: FAIL, `undefined: New`.

- [ ] **Step 3: Implement**

`rebuild` records the current line's `(TaskID, Cat)` and index. It recomputes `lines` and `plain`, puts the cursor back on the line with the same key, and if that line is gone, on the same index clamped to the last line. It then adjusts `top` so that `top <= cursor < top+treeHeight`. Tree height is `height-1`, with the status bar last. A tree line is `ansi.Truncate(text, paneW, "…")`. The cursor line is `"\x1b[7m" + pad(ansi.Truncate(plainText, paneW, "…"), paneW) + "\x1b[27m"`. Pad the screen with empty lines to `height`. The empty-tree text is the CLI's `emptyBoard` wording, kept as a constant in `tui`.

- [ ] **Step 4: Run the package and the import guard**

Run: `go test ./internal/tui/ ./internal/gitbug/ -run 'Test' && go vet ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add go.mod go.sum internal/tui
git commit -m "feat: tui tree pane with folding categories and a cursor"
```

---

### Task 4: The detail panel

**Files:**
- Create: `internal/tui/detail.go`
- Modify: `internal/tui/model.go` (keys, layout, status hints)
- Test: `internal/tui/detail_test.go`

**Interfaces:**
- Consumes: `render.Detail`, Task 3's model, `cursorLine`, and `screen`.
- Produces: model fields `detail bool` and `detailTop int`. Status hints become `"↑↓ move  ←→ fold  tab detail  a all  q quit"`, and Task 3's `TestTreeShowsTheListRowsAndAStatusBar` is updated to expect them.

- [ ] **Step 1: Write the failing tests**

```go
func TestTabTogglesThePanelBesideTheTree(t *testing.T) {
	// 100×20, tab: every tree line contains " │ " at the same display column
	// (tree pane width 100 - 40 - 3 = 57), and the panel shows ad7's description text
	// when the cursor is on ad7. tab again: no " │ ".
}
func TestEnterOnATaskOpensThePanel(t *testing.T)
func TestPanelFollowsTheCursor(t *testing.T)        // down: panel now shows the next task's Detail
func TestPanelOnAHeaderShowsTheHeaderLine(t *testing.T)
func TestNarrowWindowPanelReplacesTheTree(t *testing.T) {
	// 50×20, tab: no " │ ", line 0 is ad7's row as render.Detail prints it, no tree rows.
}
func TestPanelWrapsToItsWidth(t *testing.T) {
	// A 300-char description without newlines; 100×20: no line wider than 100, and
	// every word of the description appears on some line.
}
func TestPanelScrollsAndClamps(t *testing.T) {
	// A 60-line description in an 80×10 window: ctrl+d moves detailTop by 4 (half of 9 tree
	// lines rounded down), never past the last full page; ctrl+u back to 0 and no further.
	// Moving the cursor to another task resets detailTop to 0. With the panel closed,
	// ctrl+d changes nothing.
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/tui/ -run 'Panel|Tab|Enter' -v`
Expected: FAIL.

- [ ] **Step 3: Implement**

`panelW = width*2/5` and `paneW = width - panelW - 3` when `width >= 60`. Otherwise the panel uses the full width and the tree is not drawn. Panel lines are `strings.Split(ansi.Wrap(render.Detail(b, t, o), panelW, ""), "\n")`, or the header's own `Text` when the cursor is on a header. They are offset by `detailTop` and padded to `panelW`. `rebuild` resets `detailTop` only when the cursor's line key changed.

- [ ] **Step 4: Run the package**

Run: `go test ./internal/tui/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/tui
git commit -m "feat: tui detail panel toggled beside the tree"
```

---

### Task 5: Live refresh and the status line

**Files:**
- Create: `internal/tui/refresh.go`
- Modify: `internal/tui/model.go`
- Test: `internal/tui/refresh_test.go`

**Interfaces:**
- Consumes: `Source.Changed`, `Source.Reload`, `rebuild`.
- Produces: `type changedMsg struct{}`. `func waitForChange(ch <-chan struct{}) tea.Cmd` returns nil for a nil channel and otherwise blocks on the channel and returns `changedMsg{}`. `Init` returns `waitForChange(src.Changed())`.

- [ ] **Step 1: Write the failing tests**

```go
func TestInitWaitsOnTheChangeSignal(t *testing.T) {
	// ch := make(chan struct{}, 1); cmd := New(src{ch}).Init(); ch <- struct{}{};
	// cmd() == changedMsg{}. A source with a nil channel: Init() == nil.
}
func TestAChangeReloadsAndRearms(t *testing.T) {
	// Update(changedMsg{}) calls Reload once; the screen shows the second board's new
	// story; the returned Cmd is non-nil (waiting again).
}
func TestCursorFollowsItsTaskAcrossAReload(t *testing.T) {
	// Cursor on ae2; the reloaded board orders ae2 before ad7: cursor still on ae2.
}
func TestCursorStaysNearWhenItsTaskDisappears(t *testing.T) {
	// Cursor on ad7 (index i); reloaded board has ad7 done (hidden): cursor on index i,
	// clamped, never 0 unless the tree is one line.
}
func TestFoldsAndPanelSurviveAReload(t *testing.T)   // folded "tooling" and an open panel stay
func TestReloadErrorShowsAndKeepsTheBoard(t *testing.T) {
	// fakeSource.err = errors.New("tasker: disk on fire"): the screen still shows the old rows,
	// the status bar's right side reads "reload failed: disk on fire", and the Cmd re-arms.
	// The next successful reload clears the message.
}
func TestRepairsCountShowsInTheStatusBar(t *testing.T) {
	// A board with two repairs: the status bar ends with "2 repaired for display".
}
func TestStatusBarNeverExceedsTheWidth(t *testing.T) // at width 20 with an error message
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/tui/ -run 'Init|Reload|Change|Repairs|StatusBar|Survive|Follows|Disappears' -v`
Expected: FAIL, `undefined: changedMsg`.

- [ ] **Step 3: Implement**

On `changedMsg`, call `src.Reload()`. On failure, set `status` to `"reload failed: " + strings.TrimPrefix(err.Error(), "tasker: ")` and leave the lines alone. On success, clear `status` and call `rebuild()`. Either way, return `waitForChange(src.Changed())`. The status bar puts the hints on the left and the right-hand text right-aligned. If both do not fit, the hints are truncated first, then the right-hand text, so the line never exceeds `width`.

- [ ] **Step 4: Run the package**

Run: `go test ./internal/tui/ -race`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/tui
git commit -m "feat: tui refreshes live when the tasks change"
```

---

### Task 6: `tasker tui`

**Files:**
- Create: `internal/cli/tui.go`, `internal/tui/run.go`
- Modify: `internal/cli/root.go` (register the command), `README.md` (Commands table row and a short "The TUI" section with the key map above)
- Test: `internal/cli/tui_test.go`, `internal/tui/run_test.go`

**Interfaces:**
- Consumes: `app.OpenWatching`, `tui.New`, `env.colorFor`, `isTerminal`.
- Produces: `func Run(src Source, o Options, in io.Reader, out io.Writer) error` in `tui`, a thin wrapper over the unexported `program(src, o, in, out, opts ...tea.ProgramOption) *tea.Program`. In `cli`, a package variable `var stdin io.Reader = os.Stdin`.

- [ ] **Step 1: Write the failing tests**

```go
// internal/cli/tui_test.go
func TestTUIRefusesWithoutATerminal(t *testing.T) {
	// Run([]string{"tui"}, &out, &errb, testrepo.New(t)) == 1,
	// errb == "tasker: tui needs a terminal\n", out empty. The repository is not opened.
}
func TestTUIRejectsArguments(t *testing.T) // "tui x" exits 1 with cobra's arg error

// internal/tui/run_test.go
func TestProgramDrawsTheTreeAndQuitsOnQ(t *testing.T) {
	// program(src, Options{}, strings.NewReader("q"), &buf, tea.WithWindowSize(80, 10)).Run()
	// returns nil within 5s, and ansi.Strip(buf) contains ab1's title.
}
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/cli/ ./internal/tui/ -run 'TUI|Program' -v`
Expected: FAIL.

- [ ] **Step 3: Implement**

`newTUICmd(e)` has `Use: "tui"`, `cobra.NoArgs`, and a `Short` and `Long` describing the read-only view and its refresh. `runTUI` refuses first if `!isTerminal(e.stdout)`, then follows `runList`'s open/defer-Close pattern with `app.OpenWatching`, and calls `tui.Run(a, tui.Options{Color: e.color()}, stdin, e.stdout)`.

- [ ] **Step 4: Run everything and try it**

Run: `go vet ./... && go test ./...`
Expected: PASS.

Then, in a scratch repository with a few tasks, run `go run ./cmd/tasker tui`. In a second terminal, run `go run ./cmd/tasker done <ref>`. The row turns green, or vanishes, within about 2s, with no keypress.

- [ ] **Step 5: Commit**

```bash
git add internal/cli internal/tui README.md
git commit -m "feat: tasker tui opens a read-only live view of the task tree"
```

`CHANGELOG.md` is not edited here. The `prepare-release` skill writes it at release time.
