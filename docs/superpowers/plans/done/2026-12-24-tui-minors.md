# TUI minors Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Two-tone task refs, the version in the key window, a new-task row that looks like a
task, and a status bar that shows the capital keys while Shift is held.

**Architecture:** `internal/task` computes the shortest unique id starts of a whole board from
one sort; `internal/render` colours refs with them, in rows and headlines. In `internal/tui`,
the key table gets a second hint per binding for held Shift; the view asks for the kitty
keyboard reports in normal mode only, and `Update` tracks Shift from bare press and release
messages before any mode sees them.

**Tech Stack:** Go, Bubble Tea v2.2.0 (`charm.land/bubbletea/v2`), `github.com/fatih/color`.

**Spec:** `docs/superpowers/specs/2026-12-24-tui-minors-design.md` (story i6/0598365).

## Global Constraints

- No new dependencies. `internal/render` stays free of storage; hints come from the one key table in `internal/tui/keys.go`.
- With colour off, CLI output is byte for byte what it is today; MCP output does not change.
- Palette: ANSI blue (`\x1b[34m`) and 256-colour 62 (`\x1b[38;5;62m`).
- No key changes what it does; no new keys, no settings, no message on terminals without the protocol.
- Tests call `t.Parallel()` where their neighbours in the file do, never when they swap a package seam.
- `go` may be missing from `PATH`: it is at `/home/greendwin/.local/go/bin/go`.
- CHANGELOG: entries go under a new `## Unreleased` section above `## 0.7.0`, which is already released. The first task to land creates it.
- Never run `tasker done`. End commit messages with `Co-Authored-By: Claude Code <noreply@anthropic.com>`.

## Review Focus

- `E` pressed with Shift held: the editor swallows the release while the mode is still normal; the usual hints must be back when it closes (Task 4).
- Ctrl or Alt pressed alone: the reports deliver these too, and they must not clear the status message (Task 4).
- A bare Shift press that arrives just after a prompt or edit box opened: it must not type anything or cancel a pending `esc again to discard` (Task 4).
- An alias written by another client with no digit in it (`foo`): the alias is all blue, and a view header's `/id` part is still slate (Task 1).
- A long development version (`v0.7.1-0.20261224101010-f6c2c04babcd+dirty`) in a narrow key window: a plain edge, never a wider or broken one (Task 2).

---

### Task 1: Two-tone refs (k9/a337e2d, q9/9fc358b)

**Files:**
- Modify: `internal/task/resolve.go`, `internal/render/color.go`, `internal/render/list.go`, `internal/render/view.go`, `internal/render/notice.go`
- Modify (`Headline` callers): `internal/cli/status.go`, `edit.go`, `move.go`, `new.go`, `label.go`, `comment.go`
- Modify: `README.md`, `CHANGELOG.md`
- Test: `internal/task/resolve_test.go`, `internal/render/list_test.go`, `view_test.go`, `notice_test.go`, `labels_test.go`, `internal/cli/new_test.go`

**Interfaces:**
- Produces:
  - `func (b *Board) UniqueStarts() map[string]int`: task id to the length of its shortest unique start, 1 to 7; no entry when seven characters are not enough.
  - `Styles.RefRest func(string) string` (slate). `Styles.RefDeep` is removed.
  - `func Row(t *task.Task, level int, start int, showPending bool, annots []string, s Styles) string`: `start` replaces `deep`. `row` changes the same way. 0 means no unique start known.
  - `func Headline(b *task.Board, t *task.Task, verb string, o Options) string`

- [ ] **Step 1: Write the failing test for `UniqueStarts`** in `internal/task/resolve_test.go`

```go
func TestUniqueStarts(t *testing.T) {
	b := NewBoardWith([]Snapshot{
		{ID: "abc123def", Title: "one"},
		{ID: "abc999fff", Title: "closed", Closed: true},
		{ID: "k1000000a", Title: "k1 is another task's alias"},
		{ID: "k2000000b", Title: "two"},
		{ID: "ccccccccc", Title: "holder", Labels: []string{"t:alias:k1"}},
		{ID: "ddddddd01", Title: "same seven"},
		{ID: "ddddddd02", Title: "same seven"},
		{ID: "e10000000", Title: "shares e with a stub"},
	}, []Unreadable{{ID: "e20000000", Newer: true}})
	got := b.UniqueStarts()
	for id, want := range map[string]int{
		"abc123def": 4, "abc999fff": 4, "k1000000a": 3, "k2000000b": 2,
		"ddddddd01": 0, "ddddddd02": 0, "e10000000": 2, "e20000000": 2,
	} {
		if got[id] != want {
			t.Errorf("start of %s = %d, want %d", id, got[id], want)
		}
		if want > 0 {
			if f, err := b.Lookup(id[:want]); err != nil || f.ID != id {
				t.Errorf("Lookup(%q) = %v, %v", id[:want], f, err)
			}
			if f, err := b.Lookup(id[:want-1]); err == nil && f.ID == id {
				t.Errorf("%q already resolves to %s", id[:want-1], id)
			}
		}
	}
}
```

- [ ] **Step 2: Run it**: `go test ./internal/task -run TestUniqueStarts`. Expected: FAIL, `b.UniqueStarts undefined`.

- [ ] **Step 3: Implement `UniqueStarts`** in `internal/task/resolve.go`

Sort all ids once. An id's start is one longer than its longest common prefix with either
sorted neighbour; lengthen it while that prefix is some task's alias; leave the id out past 7.
Never call `Lookup` here: it sorts every id on each call.

- [ ] **Step 4: Run it**: same command. Expected: PASS.

- [ ] **Step 5: Write the failing render tests**

In `list_test.go`, in `TestListColorsEachElement`, replace the `ref blue` and `deep ref dim` cases:

```go
{"alias letters blue", true, "\x1b[34mab"},
{"alias digit slate", true, "\x1b[38;5;62m1"},
{"subtask ref the same", true, "\x1b[34mae"},
```

New tests, with `st := render.NewStyles(true)`, `orphan = "1f3c9ab0000000000000000000000000000000ff"` (no alias) on a board with `idAB1` (`1a1aaaa…`, alias `ab1`):

```go
// TestRefWithoutAnAliasShowsItsUniqueStart (list_test.go)
render.List(b, colour)                        // contains st.Ref("1f") + st.RefRest("3c9ab") + ": "
render.Row(orphanTask, 0, 0, false, nil, st)  // starts with st.Ref("1f3c9ab") + ": "
// the same task cancelled, from ListAll: contains st.Cancelled("1f3c9ab")

// TestViewHeaderRefIsTwoTone (view_test.go)
render.View(...) of ab1                       // contains st.Ref("ab") + st.RefRest("1/1a1aaaa")

// TestAliasWithoutADigitIsAllBlue (view_test.go), alias "foo" on idAB1
the row                                       // contains st.Ref("foo") + ": "
the view header                               // contains st.Ref("foo") + st.RefRest("/1a1aaaa")

// TestHeadlineColorsTheLineGreenAndTheRefTwoTone (notice_test.go, renamed from ...TheRefBlue)
render.Headline(b, ab1, "created", colour)    // contains st.Ref("ab") + st.RefRest("1")
render.Headline(b, orphanTask, "added", colour)               // contains st.Ref("1f") + st.RefRest("3c9ab")
render.Headline(boardWithoutOrphan, orphanTask, "deleted", colour) // contains st.Ref("1f3c9ab")
```

- [ ] **Step 6: Run them**: `go test ./internal/render`. Expected: FAIL to compile (`RefRest`, `Row` and `Headline` arguments).

- [ ] **Step 7: Implement the colouring**

- `color.go`: `RefRest: styleFunc(color.Attribute(38), color.Attribute(5), color.Attribute(62))`, `plain` when colour is off; remove `RefDeep`.
- `list.go`: `func styleRef(t *task.Task, r string, start int, s Styles) string` styles `r` (`Ref(t)` or `HeaderRef(t)`). With an alias, blue runs to the alias's first digit, or to the alias's end when it has none; without one, blue is the first `start` characters, or all of `r` when `start` is 0. Everything after is `RefRest`. `row` uses it except for a cancelled task, which keeps `s.Cancelled(r)`.
- `lines`, `Detail` and `OpenSubtasks` call `UniqueStarts` once per call and pass `starts[t.ID]` down. `Headline` calls it only when `t.Alias == ""`. Remove `isSubtask` if nothing uses it.
- CLI callers pass `a.Board()` to `Headline` (`printAlsoWritten` its `b`; `printPulledBack` gains a `b *task.Board` parameter).
- Update the other `Row`, `Headline` and `RefDeep` uses in tests; plain-text expectations must not change.

- [ ] **Step 8: Run the suite**: `go vet ./... && go test ./...`. Expected: PASS.

- [ ] **Step 9: Document it.** README, beside the marker table near line 348: refs are blue with a slate digit, and a ref without an alias shows in blue how much of the id has to be typed. CHANGELOG: a `**Changed:**` entry saying the same, and that subtask refs are no longer dim.

- [ ] **Step 10: Commit**: `render: two-tone refs, blue up to what has to be typed (k9/a337e2d, q9/9fc358b)`

---

### Task 2: Version in the key window (p8/8c93805)

**Files:**
- Modify: `internal/tui/model.go` (`Options`), `internal/tui/keywindow.go` (`keyWindowLines`), `internal/cli/tui.go`, `README.md`, `CHANGELOG.md`
- Test: `internal/tui/keywindow_test.go`, `internal/cli/tui_internal_test.go` (swaps `runTUIProgram`)

**Interfaces:**
- Produces: `tui.Options.Version string`, set to `buildVersion()` in `runTUI`; `""` draws a plain edge.

- [ ] **Step 1: Write the failing tests**

```go
// TestKeyWindowCarriesTheVersion: Options{Version: "0.7.0"} at 80x30, after "?"
//   exactly one line of plainScreen(m) contains " 0.7.0 ─┘", and that line contains "└─"
//   with Version "" the same screen has as many lines containing "│", and its bottom edge is as wide
//   with Options{Color: true} m.screen() contains m.styles().Count(" 0.7.0 ")
// TestKeyWindowVersionThatDoesNotFit: Version "v0.7.1-0.20261224101010-f6c2c04babcd+dirty"
//   at widths 10 to 60, height 30: plainScreen(m) equals that of the model with Version ""
//   wherever the version does not appear whole, and no line is wider than the window
// internal/cli: the Options handed to runTUIProgram have Version == buildVersion()
```

- [ ] **Step 2: Run them**: `go test ./internal/tui ./internal/cli -run 'KeyWindow|TUI'`. Expected: FAIL to compile (`Version`).

- [ ] **Step 3: Implement it.** In `keyWindowLines` the bottom edge becomes `└`, dashes, `" "+Version+" "` in the `Count` style, `─┘`, as wide as before. It needs at least one `─` on the version's left; otherwise the edge is plain.

- [ ] **Step 4: Run them**: same command. Expected: PASS.

- [ ] **Step 5: Document it**: README's `?` paragraph and a CHANGELOG entry.

- [ ] **Step 6: Commit**: `tui: the key window's bottom edge carries the version (p8/8c93805)`

---

### Task 3: New-task row (n8/42ac012)

**Files:**
- Modify: `internal/tui/create.go` (`createLine`), `README.md`, `CHANGELOG.md`
- Test: `internal/tui/create_test.go`

- [ ] **Step 1: Write the failing tests.** `createRowAt` is what the existing create tests check, so change it to the new shape:

```go
func createRowAt(row string, indent int) bool {
	return strings.HasPrefix(row, reverseOn+gutterPlain+strings.Repeat(" ", indent)+"**: "+reverseOff+" "+reverseOn)
}
```

Add `TestCreateRowOnANarrowWindow`: `C` on `ab1` (indent 4), text `abc` typed; `row` is the stripped create row without its gutter, `rw` its width:

```go
// rw 20: starts with "    **: abc"
// rw 12: starts with "  **: abc"   the indent is cut first
// rw 8:  starts with "**: abc"     the indent is gone
// rw 4:  starts with "**"          then the mark is cut; the box has the other 2 cells
// every width 1 to 40: the drawn line is exactly as wide as the window
```

- [ ] **Step 2: Run them**: `go test ./internal/tui -run Create`. Expected: FAIL.

- [ ] **Step 3: Implement it.** The head's budget stays `rw-(rw+1)/2`: `**: ` is cut to the budget, and the indent takes what is left of it.

- [ ] **Step 4: Run them**: `go test ./internal/tui`. Expected: PASS.

- [ ] **Step 5: Document it**: the `c` / `C` row of the README's Editing table and a CHANGELOG entry.

- [ ] **Step 6: Commit**: `tui: the new-task row reads as a task, **: and the edit box (n8/42ac012)`

---

### Task 4: Shift swaps the hints (g2/56d5071)

**Files:**
- Modify: `internal/tui/keys.go`, `tree.go` (`hintEntries`), `model.go` (`Model`, `Update`, `View`), `edit.go` (`editExternally`), `README.md`, `CHANGELOG.md`
- Test: `internal/tui/fixtures_test.go`; create `internal/tui/shift_test.go`

**Interfaces:**
- Produces: `binding.shiftHint func(m *Model) string`, `binding.shiftRank int`, `shiftHintTable` (as `hintTable`, over `shiftHint`), `Model.shift bool`, `func bareModifier(code rune) bool`

- [ ] **Step 1: Write the failing tests for the hints**

Helpers in `fixtures_test.go`: `shiftDown(m)` sends `tea.KeyPressMsg{Code: tea.KeyLeftShift, Mod: tea.ModShift}`, `shiftUp(m)` sends `tea.KeyReleaseMsg{Code: tea.KeyLeftShift}`, and `sendShifted(m, k) tea.Cmd` sends `press(k)` with `Mod: tea.ModShift`.

`TestShiftHints`, a table over `statusLine(m)` at 200 wide after `shiftDown` (up to the right-hand text):

```go
// task in progress:            "C new subtask  E editor  L labels  M move under  J K order  R reset  A show closed  ? keys"
// pending, no previous status: the same without "R reset"
// pending, previous in review: "R back to review" in place of "R reset"
// category header:             "N new category  J K order  A show closed  ? keys"
// (uncategorized) header:      "N new category  A show closed  ? keys"
// empty tree:                  "N new category  A show closed  ? keys"
// two marked siblings:         "[2 MARKED]  L labels  M move under  J K order  R reset  ? keys"
// marks that are not siblings: the same without "J K order"
// a stub under the cursor:     "A show closed  ? keys"
// after A was pressed:         "A hide closed" in place of "A show closed"
```

Also:

```go
// TestShiftHintsDropWholeEntriesWhenNarrow: task in progress, 40 wide: "C new subtask  E editor  ? keys"
// TestShiftHintsNeverRefuse: as TestHintedKeysNeverRefuse, over the shift hints
// TestShiftLeavesTheUsualBar: after shiftUp the bar equals the one before shiftDown
```

- [ ] **Step 2: Write the failing tests for the keyboard**

```go
// TestViewAsksForShiftInNormalModeOnly
//   normal: View().KeyboardEnhancements == tea.KeyboardEnhancements{
//     ReportEventTypes: true, ReportAllKeysAsEscapeCodes: true, ReportAssociatedText: true}
//   zero value in: the key window (?), confirm, move (m), prompt (L), title edit (e), create row (c)
// TestShiftHintsNeverStick: after shiftDown, the usual bar is back once
//   - right Shift is released
//   - "j" arrives without ModShift
//   - "M" with Shift opened the prompt and esc closed it, with no release seen
//   - "E" with Shift ran the editor and it returned (editorModel, edited), with no release seen
//   and the Shift hints stay after sendShifted(m, "J")
// TestBareModifiersAreNotKeys
//   m.setStatus("kept", true); Shift, Ctrl, Alt and Caps Lock each pressed alone: m.msg is still "kept"
//   in a prompt with text typed and one esc pressed: a bare Shift press leaves the text and p.armed alone
// TestShiftSpaceMarks: tea.KeyPressMsg{Code: tea.KeySpace, Text: " ", Mod: tea.ModShift} marks
//   the task and moves down, as space does
// TestReleaseIsNotAPress: tea.KeyReleaseMsg{Code: 'd', Text: "d"} makes no source call and
//   leaves the message; tea.KeyPressMsg{Code: 'j', Text: "j", IsRepeat: true} moves the cursor
```

- [ ] **Step 3: Run them**: `go test ./internal/tui -run 'Shift|BareModifiers|Release'`. Expected: FAIL.

- [ ] **Step 4: Implement the hints.** Existing `hint` and `rank` values do not change.

| key | `shiftHint` | `shiftRank` |
|---|---|---|
| `C` | `new subtask`, on a task, unmarked, when `createSpot(true)` does not refuse | 1 |
| `E` | `onTask("editor")` | 2 |
| `N` | the same function as its `hint` | 3 |
| `L` | `labels`, on a task or with marks | 4 |
| `M` | `move under`, on a task or with marks | 5 |
| `J K` | its `hint`'s rule, plus `order` on an unmarked task row | 6 |
| `R` | `statusHint(task.StatusPending, "reset")` | 7 |
| `A` | unmarked: `show closed`, or `hide closed` when `m.all` | 8 |

`hintEntries` reads `shiftHintTable` when `m.shift` is set. With a stub among the targets only `A` stays there (`space` and `esc` in the usual table, as now).

- [ ] **Step 5: Implement the keyboard**

- `View` sets the three flags when `m.mode == modeNormal`. Not `ReportAlternateKeys`: it makes `Keystroke()` use the US layout's key, which would change `ctrl+` keys.
- In `Update`, a press for which `bareModifier(msg.Code)` holds (left and right Shift, Alt, Ctrl, Super, Hyper, Meta, the ISO level shifts, Caps, Num and Scroll Lock) goes no further in any mode: no `clearMsg`, no handler. Either Shift sets `m.shift` in normal mode.
- Any other press without `tea.ModShift` clears `m.shift`; a press never sets it, because terminals without the protocol also send `ModShift` with capitals.
- `tea.KeyReleaseMsg` does nothing but clear `m.shift` when either Shift is released.
- `Update` clears `m.shift` whenever it ends outside normal mode; `editExternally` clears it when it starts the editor.
- In normal mode `shift+space` is dispatched as `space`: with the reports on, `Key.String()` spells it that way.

- [ ] **Step 6: Run the suite**: `go vet ./... && go test ./...`. Expected: PASS.

- [ ] **Step 7: Document it.** README, where the status bar's hints are described: while Shift is held the bar shows the capital keys, in terminals with the kitty keyboard protocol (Ghostty, kitty); elsewhere nothing changes. Plus a CHANGELOG entry.

- [ ] **Step 8: Commit**: `tui: holding Shift shows the capital keys in the status bar (g2/56d5071)`

- [ ] **Step 9: Hand the terminal check to the user.** Tests feed messages, not a real terminal, so list this for them to try with `go run ./cmd/tasker tui` in Ghostty before the merge: hold and release Shift; `C`, `#`, `?`, `ctrl+d` and `space` with and without Shift; hold `j`; a non-Latin layout; typing capitals in the create row; `E`, then quit the editor; the shell's keyboard after `q`.
