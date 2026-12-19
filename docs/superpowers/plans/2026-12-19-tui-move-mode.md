# TUI move mode — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `m` enters a move mode where a placeholder row is walked between drawn rows and across levels, and `enter` moves the marked tasks (or the cursor task) there in one command; `M` keeps the ref prompt.

**Architecture:** A `moveState` on the Model holds the movers, the gap index, and the level. Each gap's levels are derived from the row above it, and the placeholder is drawn as an extra display row. `enter` turns the spot into CLI writes (`Move`/`Order`/`OrderFront`/`MoveToCategory`) inside one `Source.Command`. No new `Source` method is needed.

**Tech Stack:** Go, Bubble Tea v2, `github.com/charmbracelet/x/ansi`.

**Spec:** docs/superpowers/specs/2026-12-19-tui-round-design.md (§Move mode, §Docs, §Settled after the builder check)

## Global Constraints

- Same as plan 1 (`2026-12-19-tui-round-1.md`): no new deps; writes through `Source`, one `Source.Command` per action; tests through `Model.Update`; no line wider than the window; colour only through `render.Styles`; `go test ./...` and `GOOS=windows go vet ./...`; commit trailer `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`; no ticket status change in commits.
- Builds on plan 1: `modeMove` and its `[MOVE]` badge and hints (plan 1 Task 3), `Line.TitleAt` and `render.StoryOf` (plan 1 Task 1).
- Nothing is written before `enter`; a refusal writes nothing (all checks before the first write).

## Review Focus

1. Movers from different parents and depths, with one marked under another marked: only the top-most move, in tree order, all landing at the spot.
2. A spot under a closed parent: the CLI's pull-back happens (summary lists "pulled back"), or the CLI's refusal is shown and the mode stays.
3. A board with no categories (no headers drawn): gap 0, before the first story, is still a target (first story, no category).
4. Rows of the needs-a-newer-tasker group: never offered as spots, and stubs are refused as movers.
5. The placeholder at the very bottom of a long tree: the pane scrolls so it stays visible, and no line exceeds the width.

Each line has its test in the owning task (Tasks 2, 2, 1, 1, 1).

---

### Task 1: move mode, gaps and levels, the placeholder, `M` (n5/66dd6a3)

**Files:**
- Create: `internal/tui/movemode.go`
- Modify: `internal/tui/model.go` (`m` → `startMove`, `M` → `reparent`, routing for `modeMove`), `internal/tui/tree.go` (`displayRows` and `treeLines` draw the placeholder row), `internal/tui/move.go` (doc comment of `reparent`: now `M`)
- Test: `internal/tui/movemode_test.go`; update existing tests that press `m` for the prompt (`git grep -n '"m"' internal/tui/*_test.go`: command_test.go, move_test.go) to press `M`.

**Interfaces:**
- Consumes: `modeMove`, `badge`/hints (plan 1 Task 3), `Line.TitleAt`.
- Produces:
  - `type spotKind int` with `spotAttach` (first child of anchor), `spotAfter` (sibling directly after anchor), `spotFirstStory` (first story in category `cat`).
  - `type spot struct { kind spotKind; anchor string /* task id */; cat string /* group key, spotFirstStory only */ }`
  - `type moveState struct { movers []string /* top-most only, tree order */; gap int /* 0..len(lines): before line gap */; level int /* index into spots(gap) */ }`; Model field `move *moveState`.
  - `func (m *Model) spots(gap int) []spot` — deepest first. Row above `a = lines[gap-1]`:
    - a header → `[spotFirstStory{cat: a.Cat}]`;
    - gap 0 with no header first → `[spotFirstStory{cat: ""}]`;
    - a task row → `attach(a)`, then `after(a)`, `after(parent(a))`, … up to `after(story)`.
    - A spot is dropped if its would-be parent (attach: the anchor; after: the anchor's parent) is a mover or inside a mover's subtree, and so is `after(X)` when X is a mover or inside one.
    - Rows and headers of `task.UnreadableGroup` give no spots.
    - A gap with no spots is skipped by navigation.
  - `func (m *Model) spotLabel(s spot) string` — `── here: first subtask of <ref> "<title>"`, `── here: after <ref> "<title>"`, `── here: first story in <cat name>`, or `── here: first story, no category`. `<ref>` is `render.Ref(t)`. The label is indented to the level the moved task would have: attach is the anchor's level + 1, after is the anchor's level.
- Keys in move mode: `j`/`down` and `k`/`up` move to the next/previous gap with spots, and the level resets to 0. `g`/`home` and `G`/`end` go to the first/last such gap. `pgup`/`pgdown` jump by a tree height. `h`/`left` take level+1 (clamped), `l`/`right` take level−1 (clamped). `esc` leaves the mode and keeps the marks. `q`/`ctrl+c` quit. Every other key does nothing, `space` included.
- Entering: movers = marked visible tasks, else the cursor task. Stubs are refused through `refuseStubs`. A header with no marks does nothing. Drop each mover with a mover ancestor. The start gap is the one directly below the cursor row (`cursor+1`), or the nearest gap below it with spots, else the nearest above. The cursor does not move while in the mode.

- [ ] **Step 1: Write the failing tests**

```go
func TestMoveModeEnterAndEsc(t *testing.T)
    // cursor af9, "m": modeMove, statusLine starts "[MOVE]"; af9's row plain text contains "moving"; "esc": modeNormal, no calls.
func TestMoveModeKeepsMarksOnEsc(t *testing.T)     // mark ad7, zz1; "m", "esc": both still marked
func TestMoveModeIgnoresOtherKeys(t *testing.T)    // "m", "d", "space", "c", "e": no calls, no prompt, still modeMove; "q" returns tea.Quit
func TestMoveModeOnHeaderWithoutMarks(t *testing.T) // cursor on backend header, "m": modeNormal
func TestMoveModeRefusesStub(t *testing.T)         // Review Focus 4: stubBoard, cursor on a stub, "m": modeNormal and the stub refusal message
func TestSpotsForATaskRow(t *testing.T)
    // mover zz1, gap below af9 (the row above is af9 in ab1 > ae2 > af9): spots == attach(af9), after(af9), after(ae2), after(ab1)
func TestSpotsSkipMoverSubtree(t *testing.T)
    // mover ae2: the gap below af9 (inside ae2's subtree) offers only [after(ab1)]: attach(af9), after(af9) and after(ae2) are all dropped
func TestSpotAfterHeader(t *testing.T)             // gap right below the tooling header: [firstStory "tooling"]; label "── here: first story in tooling"
func TestSpotWithoutHeaders(t *testing.T)          // Review Focus 3: board of two uncategorized stories, no categories: gap 0 has [firstStory ""] with label "── here: first story, no category"
func TestUnreadableGroupGivesNoSpots(t *testing.T) // Review Focus 4: stubBoard + a readable mover: every gap whose row above is in task.UnreadableGroup has no spots
func TestPlaceholderNavigation(t *testing.T)
    // mover zz1: "j" moves gap by one valid gap; "h" twice moves the label from "first subtask of" to "after <ab1-chain>" levels; "l" goes back; the label row is drawn in plainScreen with indent matching its level
func TestPlaceholderScrollsIntoView(t *testing.T)  // Review Focus 5: board of 40 stories, height 10, "m" on the first, "G": the "── here:" row is on screen; every line ≤ width
func TestCapitalMIsTheRefPrompt(t *testing.T)      // cursor af9, "M": prompt label "move under (empty for root): "
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/tui/ -run 'Test(MoveMode|Spots|SpotAfter|SpotWithout|UnreadableGroup|Placeholder|CapitalM)'`
Expected: FAIL.

- [ ] **Step 3: Implement** `startMove`, `spots`, `spotLabel`, navigation, the drawing, and the `m`/`M` rebinding. In `displayRows`, a placeholder row is `-2`, inserted before the line at `gap` (or at the end). `scroll` keeps that row visible in move mode, and keeps the cursor visible otherwise. Movers' rows are drawn with `st.Count` (dim) over their plain text, plus a ` moving` tag that is cut first when the row is too narrow.

- [ ] **Step 4: Run the package**

Run: `go test ./internal/tui/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/tui
git commit -m "tui: m enters move mode with a placeholder; M keeps the ref prompt (n5/66dd6a3)"
```

### Task 2: `enter` makes the move (n5/66dd6a3)

**Files:**
- Modify: `internal/tui/movemode.go` (`applyMove`)
- Test: `internal/tui/movemode_test.go`

**Interfaces:**
- Consumes: `spot`, `moveState` (Task 1); `m.command`, `m.writeEach`, `m.finishWrite`, `m.follow`, `m.reportLanded`, `m.moveTarget`, `m.categoryName`, `dedupe` (existing, internal/tui/move.go and command.go).
- Writes per spot kind, ids = movers in tree order. Checks first: every `CheckMove(id, parent)` runs before any write.

  | spot | checks (`parent`) | writes, in order |
  |---|---|---|
  | attach X | `X.ID` | `Move(id, X.ID)` each, then `OrderFront(ids)` |
  | after X, X not a root | `X.ParentID` | `Move(id, X.ParentID)` each, then `Order(X.ID, ids)` |
  | after X, X a root | `""` | `MoveToCategory(id, X.CatToWrite())` each, then `Order(X.ID, ids)` |
  | first story in cat | `""` | `MoveToCategory(id, cat)` each, then `OrderFront(ids)` |

- Summary: `render.Summary{Verb: "move", Named: movers, Target: …}`, with Target from `m.moveTarget(parentID)` for attach and non-root after, and `"to " + categoryName(cat)` or `"to no category"` for root spots. The pulled-back tasks from `Move` go in `Also` as `reparent` puts them.
- Nothing moved: no write reported a change (every `Move`/`MoveToCategory` returned false, and `Order`/`OrderFront` returned no tasks). Then the mode ends, the notice `nothing moved` shows, and the marks are kept.
- Success: the mode ends, `finishWrite` clears the marks, and `follow(ids, "")` puts the cursor on the first moved task. Failure: the error shows, the mode stays, and the placeholder stays.

- [ ] **Step 1: Write the failing tests**

```go
func TestMoveAttach(t *testing.T)
    // mover zz1, spot attach(ad7): calls ["Move <zz1> \"<ad7>\"", "OrderFront [<zz1>]"], src.commands == 1, mode normal, cursor on zz1
func TestMoveAfterSubtask(t *testing.T)           // mover zz1, spot after(ac3): ["Move <zz1> \"<ab1>\"", "Order <ac3> [<zz1>]"]
func TestMoveAfterStoryChangesCategory(t *testing.T) // mover af9, spot after(cj5): ["MoveToCategory <af9> \"<tooling id>\"", "Order <cj5> [<af9>]"]
func TestMoveFirstStoryUngroups(t *testing.T)     // mover cj5, spot after the (uncategorized) header: ["MoveToCategory <cj5> \"\"", "OrderFront [<cj5>]"]
func TestMoveSeveralTopMostInTreeOrder(t *testing.T) // Review Focus 1: mark zz1, ae2, af9 (af9 under ae2); spot attach(cj5): Move ae2, Move zz1 (tree order), OrderFront [ae2 zz1]; af9 not named; summary Named == [ae2 zz1]; marks cleared
func TestMoveRefusalWritesNothingAndStays(t *testing.T) // src.checkMoveErr[zz1's id] = errors.New("tasker: nope"); enter: no write calls, modeMove, msg contains "nope"
func TestMovePullBackIsReported(t *testing.T)     // Review Focus 2: src.pulled = [ab1 task]; attach spot: summary.Also has "pulled back" with ab1
func TestMoveNothingMoved(t *testing.T)           // src.unchanged = true; mark zz1, "m", spot after(cj5), "enter": calls logged, msg "nothing moved", zz1 still marked, mode normal
```

  The fake must say "no change" for the last test. Add `fakeSource.unchanged bool`, which makes `Move` and `MoveToCategory` return false and `Order`/`OrderFront` return nil, still logging the calls.

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/tui/ -run 'TestMove(Attach|After|FirstStory|Several|Refusal|PullBack|Nothing)'`
Expected: FAIL.

- [ ] **Step 3: Implement** `applyMove` per the table and the rules above.

- [ ] **Step 4: Run the package**

Run: `go test ./internal/tui/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/tui
git commit -m "tui: enter in move mode moves the tasks in one command (n5/66dd6a3)"
```

### Task 3: reloads in move mode; docs (n5/66dd6a3)

**Files:**
- Modify: `internal/tui/movemode.go` (`replaceAfterRebuild`), `internal/tui/model.go` (`rebuild` calls it in move mode)
- Modify: `README.md` (TUI key table: `m` move mode, `M` ref prompt; a short paragraph on move mode and the badge), `CHANGELOG.md` Unreleased (one bullet: move mode)
- Test: `internal/tui/movemode_test.go`

**Interfaces:**
- Rule: before a rebuild, remember the key of the row above the gap and the chosen spot. After it, drop movers with no line. With none left, the mode ends. Otherwise, if that row is still drawn, take the gap below it and the same spot when it is still offered (else level 0). If not, take the same gap index, clamped, then the nearest gap with spots.

- [ ] **Step 1: Write the failing tests**

```go
func TestMoveModeReloadKeepsSpot(t *testing.T)     // source(standard, standard + a new story above): mover zz1 at after(ab1), reload: spot still after(ab1)
func TestMoveModeReloadDropsVanishedMover(t *testing.T) // marks zz1, cj5; board 2 lacks cj5; reload: movers == [zz1]
func TestMoveModeReloadEndsWhenNoMovers(t *testing.T)  // board 2 lacks zz1: modeNormal after reload
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/tui/ -run 'TestMoveModeReload'`
Expected: FAIL.

- [ ] **Step 3: Implement** the re-placement, then the README and CHANGELOG text.

- [ ] **Step 4: Run the suite, vet and gofmt**

Run: `go test ./... && GOOS=windows go vet ./... && gofmt -l internal`
Expected: PASS; no vet output; gofmt prints nothing.

- [ ] **Step 5: Commit**

```bash
git add internal/tui README.md CHANGELOG.md
git commit -m "tui: move mode survives reloads; document move mode (n5/66dd6a3)"
```
