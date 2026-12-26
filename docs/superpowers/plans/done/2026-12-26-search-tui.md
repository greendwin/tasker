# The TUI filter — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `/` narrows the TUI's tree as text is typed; `F2` and `F3` narrow it to todo and in review.

**Architecture:** `render.Visibility` gains a `Match` predicate, which `render.Lines` applies
over what the tree would show anyway. The model holds a `filter` (text, F-key view, sticky
ids), hands its predicate to `Lines` in `rebuild`, and records the ids that matched. The
line prompt gains optional `change` and `cancel` callbacks.

**Tech Stack:** Go, Bubble Tea v2.

**Spec:** `docs/superpowers/specs/2026-12-26-search-design.md`

## Global Constraints

- Behaviour and wording as the spec's §TUI gives them; matching is `task.Query` with `All`.
- With no filter every existing frame stays as it is.
- `esc` is one binding: the filter first, then the marks.
- New tests call `t.Parallel()`.

## Review Focus

- `/`, a text with no match, `esc`: cursor, folds and marks are as before `/` (Task 2).
- A pasted text filters too (Task 2).
- A reload while the prompt is open keeps the prompt and the narrowed tree (Task 2).
- `d` on a row under `F3` keeps the row until the filter changes (Task 3).
- `h` on a header under a filter must not store a fold nobody sees (Task 2).

---

### Task 1: a filtered tree in render (s3/17a08be)

**Files:** Modify `internal/render/list.go`. Test: `internal/render/filter_test.go` (new).

**Interfaces — produces:** `Visibility.Match func(*task.Task) bool` (nil: no filter);
`Line.Dim bool`: a row drawn only for a match beneath it.

- [ ] **Step 1: failing tests.** Over a board with categories `backend` (story > subtask >
  grandchild, one done subtask) and `tooling` (one story):
  - `TestLinesMatchDrawsAncestorsDimmed`: matching the grandchild draws the backend header,
    story, subtask, grandchild; the first two rows are `Dim` and, with colour, equal
    `Styles.Count` of their plain text; no `tooling` header.
  - `TestLinesMatchOpensFolds`: with backend folded, the match is drawn under `▾ backend`.
  - `TestLinesMatchStaysWithinTheView`: a matching done subtask is absent; with `Shown` of
    its story, with `Kept` of it, or with `All`, it is drawn.
  - `TestLinesMatchNothing`: no lines at all.
- [ ] **Step 2:** `go test ./internal/render -run LinesMatch` fails to compile: no field `Match`.
- [ ] **Step 3:** implement: the set is `MatchSet` of the tasks `visible` lets through and
  `Match` accepts; no empty categories and no folds under `Match`.
- [ ] **Step 4:** `go test ./internal/render` passes.
- [ ] **Step 5:** commit `render: a tree narrowed to matches (s3/17a08be)`.

### Task 2: `/`, the badge and `esc` (s3/17a08be)

**Files:** Create `internal/tui/filter.go`, `internal/tui/filter_test.go`. Modify
`model.go`, `prompt.go`, `tree.go`, `keys.go`, `create.go`, `categories.go`.

**Interfaces — produces:**

```go
type filterView int // viewAll, viewTodo, viewReview

type filter struct {
	text string
	view filterView
	// kept holds the tasks that matched, or were created, since the filter last changed.
	kept map[string]bool
	// home is the line the cursor was on when the filter went on.
	home lineKey
}
func (f filter) on() bool
func (f filter) name() string                       // "TODO /auth", "REVIEW", "/auth"
func (m *Model) filterMatch() func(*task.Task) bool // nil when off
func (m *Model) setFilter(text string, view filterView) // clears kept, rebuilds, keeps the cursor's row
func (m *Model) clearFilter()
func (m *Model) firstMatch() int // -1 for none
```

`prompt` gains `change func(string)`, run after a key or a paste changed the text, and
`cancel func()`, run by `esc`/`ctrl+c` in place of the discard guard.

- [ ] **Step 1: failing tests** in `filter_test.go`:
  - `TestSlashNarrowsAsTyped`: `/`, `r`, `e`, `v`, `o`: rows are the backend header, ab1, ae2,
    af9; the status row reads `/revo`; `enter` leaves the cursor on af9 and the badge `[/revo]`.
  - `TestSlashPasteNarrows`.
  - `TestSlashEscRestores`: with ae2 marked, the tooling category folded and the cursor on
    af9, `/`, `zzzz` shows `No tasks match`, one `esc` restores the exact lines, marks, cursor
    and fold, and says nothing about discarding.
  - `TestSlashReopensWithTheText`, then `ctrl+u`, `enter` ends the filter.
  - `TestReloadUnderThePrompt`: a new matching task appears, the prompt stays.
  - `TestFilterKeepsRows`: a match renamed away stays; it is gone after the text changes.
  - `TestCreateUnderAFilterIsShown`: the new task does not match, has a row and the cursor.
  - `TestClosedTasksUnderAFilter`: `design` matches nothing until `A`.
  - `TestEscClearsTheFilterThenTheMarks`: badge `[/revo · 1 MARKED]`, then `[1 MARKED]`, then none.
  - `TestClearedFilterUnfoldsTheCursorsCategory`: both categories folded, filter to af9,
    `enter`, `esc`: backend is open with the cursor on af9, tooling is folded.
  - `TestFoldKeysUnderAFilter`: `h` on a header stores no fold and says why.
  - `TestNewCategoryUnderAFilter`: the status bar says the filter hides it.
- [ ] **Step 2:** `go test ./internal/tui -run 'Slash|Filter|Reload'` fails.
- [ ] **Step 3:** implement. A text typed in the prompt starts from the marks and `kept`
  saved when it opened, so narrowing and widening again loses nothing; while it is not empty
  the cursor is on the first match, when it is empty again, on the row it came from.
- [ ] **Step 4:** `go vet ./... && go test ./...` passes.
- [ ] **Step 5:** commit `tui: / narrows the tree to a text (s3/17a08be)`.

### Task 3: `F2` and `F3`, docs (q5/a722cbc)

**Files:** Modify `keys.go`, `filter.go`, `filter_test.go`, `fixtures_test.go` (`press` learns
f2, f3), `README.md`, `CHANGELOG.md`,
`docs/superpowers/specs/2026-11-27-tasker-go-rework-design.md`.

- [ ] **Step 1: failing tests:** `TestF2ShowsTodo` (labels `todo` and `todo/ui`; `F2` again
  ends it; badge `[TODO]`), `TestF3ShowsReview` (`F2` then `F3` switches; `[REVIEW]`),
  `TestTextNarrowsAView` (`[TODO /revo]`; `esc` clears both),
  `TestReviewedRowStaysUnderF3` (`F3`, `d` on ad7: the row stays as done; `F3` twice: gone),
  `TestLeavingAnEmptyViewReturnsHome` (`F2` with no todo task: `No tasks match`; `F2`: the
  cursor is where it was).
- [ ] **Step 2:** `go test ./internal/tui -run 'F2|F3|View'` fails.
- [ ] **Step 3:** bindings `f2`, `f3` in the view group, `onStub`, shown on one key window
  line `F2 F3`, "only todo / in review".
- [ ] **Step 4:** README: the key tables (`/`, `F2` `F3`, `esc`) and a paragraph on the
  filter; CHANGELOG bullet under Unreleased; the rework spec's §Search gets an `Outdated:`
  line pointing to the new spec.
- [ ] **Step 5:** `go vet ./... && go test ./...` passes; try it in a real terminal (tmux) on
  this board.
- [ ] **Step 6:** commit `tui: F2 and F3 show todo and in review (q5/a722cbc)`.
