# Subtask count Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `(+N subtask(s))` previews what expanding a row would show, plus four small follow-ups before `prototype-quick-wave` merges.

**Architecture:** The count lives in `internal/render/list.go` and is shared by `list`, `Context`, `Subset` (`list <ref>`, `list --rev`), the TUI (`render.Lines`) and `view`'s subtask rows. Each render entry point already knows its filter; it passes it down as a `Filter` next to the drawn set `vis`, and one function decides the number.

**Tech Stack:** Go, cobra, bubbletea v2, git-bug v0.12.0.

**Spec:** docs/superpowers/specs/2026-12-03-subtask-count-design.md

**Board:** story b6, plan task r4, tickets m7 w3 t3 n4 i4 r2.

## Global Constraints

- Windows compatibility: no new path or shell assumptions.
- Run the board with `go run ./cmd/tasker --color never ...`; never `tasker done`, never `--force` on the board.
- Commit messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>` and name the ticket alias.
- Count wording: `(+1 subtask)`, `(+N subtasks)`.

## Review Focus

- A story whose subtasks are all closed, in default `list` → `(+N subtasks)` with N = all its direct subtasks (the exception), not `(+0 subtasks)` and not nothing. Pinned in Task 1.
- `list <ref>` naming a subtask → its parent shows the open siblings not drawn. Pinned in Task 1.
- `Context` drawing a closed affected child (e.g. after `done`) under a parent whose other children are all closed → no hint (a child is drawn). Pinned in Task 1.
- TUI with `--all` toggled: rows count closed subtasks too, folded categories unaffected. Covered by `render.Lines` through Task 1's all-filter test.
- Delete failing on a subtask's removal half way through a forced delete → every removed task reported. Pinned in Task 3.

---

### Task 1: count the direct subtasks an expand would show (m7, w3)

**Files:**
- Modify: `internal/render/list.go` (entry points, `lines`, `appendTree`, `annotations`, `subtaskCount`; replace `hiddenAwareCount`)
- Modify: `internal/render/subset.go` (`Subset` takes a filter)
- Modify: `internal/render/view.go` (`childAnnotations`)
- Modify: `internal/cli/list.go` (`runList`/`subsetText` pass the filter)
- Modify: `README.md` (the sentence after the o7/p7 example, and the example)
- Test: `internal/render/list_test.go`, `context_test.go`, `view_test.go`, `subset_test.go`; CLI goldens that carry a count

**Interfaces:**
- Produces:
  - `type Filter func(*task.Task) bool` — the tasks a listing lets through.
  - `func Open(t *task.Task) bool` (not closed) and `func Every(t *task.Task) bool` (true).
  - `func Subset(b *task.Board, vis map[string]bool, keep Filter, all bool, o Options) string`
  - `func expandCount(b *task.Board, t *task.Task, vis map[string]bool, keep Filter) int` (unexported):
    `n` = direct children passing `keep`; if `n > 0` return `n` when any of them is not in `vis`, else 0;
    if `n == 0` return `len(children)` when none of the children is in `vis`, else 0.
  - `subtaskCount(n, st)` renders `(+1 subtask)` / `(+N subtasks)`, empty for 0.
- Filters per entry point: `List`, `Context`, `Lines(all=false)` → `Open`; `ListAll`, `Lines(all=true)` → `Every`; `view` subtask rows → `Every` with `vis` nil; `list --rev` → membership in `ReviewSet`; `list <ref>` → `Every` with `--all`, else `Open`.

- [ ] **Step 1: Write the failing tests** in `internal/render/list_test.go` (fixture board: ab1 → ac3 done, ad7 in-progress → ae2 in-review; bh2 pending → cf1, cg8 done):

```go
func TestCountIsDirectSubtasksAnExpandWouldShow(t *testing.T) {
	b := fixtureBoard(t)
	out := render.List(b, render.Options{})
	// ab1's only open subtask, ad7, is drawn; ad7's ae2 is drawn.
	for _, ref := range []string{"ab1:", "ad7:"} {
		if l := lineWith(out, ref); strings.Contains(l, "subtask") {
			t.Errorf("%s carries a count: %q", ref, l)
		}
	}
	// bh2's subtasks are all closed: none passes, none drawn → the total.
	if l := lineWith(out, "bh2:"); !strings.Contains(l, "(+2 subtasks)") {
		t.Errorf("bh2 = %q, want (+2 subtasks)", l)
	}
}

func TestCountSingularAndUndrawnClosedSiblings(t *testing.T) {
	b := fixtureBoard(t)
	// Context of ab1 alone draws only ab1: its one open subtask, ad7, is
	// not drawn.
	ctx := render.Context(b, []*task.Task{mustResolve(t, b, "ab1")}, render.Options{})
	if l := lineWith(ctx, "ab1:"); !strings.Contains(l, "(+1 subtask)") {
		t.Errorf("ab1 in context = %q, want (+1 subtask)", l)
	}
	// list ad7 --all: ab1's subtasks ac3 (done) and ad7 both pass Every,
	// ac3 is not drawn.
	vis := render.SubtreeSet(b, []*task.Task{mustResolve(t, b, "ad7")}, true)
	out := render.Subset(b, vis, render.Every, true, render.Options{})
	if l := lineWith(out, "ab1:"); !strings.Contains(l, "(+2 subtasks)") {
		t.Errorf("ab1 = %q, want (+2 subtasks)", l)
	}
}

func TestCountUnderListRefShowsUndrawnOpenSiblings(t *testing.T) {
	// Add an open sibling af1 under ab1; list ad7 → ab1 counts ad7 and af1.
	// want ab1 "(+2 subtasks)", ad7 no count.
}

func TestCountIsQuietWhenADrawnClosedChildIsTheOnlyOneShown(t *testing.T) {
	// Context of cf1 (done): bh2 is drawn with cf1 under it; no child of bh2
	// passes Open, but one is drawn → no count on bh2.
}

func TestListAllCountsNothingWhenAllIsDrawn(t *testing.T) {
	// ListAll draws every task: no row carries "subtask".
}
```

`lineWith(out, ref string) string` is a test helper: the first line containing `ref`. Fill the two sketched tests in the same style with the values in their comments. In `view_test.go`, change the `(+2 subtasks)` on ae2 to the count of ae2's **direct** subtasks in that fixture, and add a case where a view row's subtask has one child → `(+1 subtask)`.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/render/ -run 'Count|View' -v`
Expected: FAIL — bh2 passes, ab1 still `(+3 subtasks)`, no `(+1 subtask)`, `Subset` signature mismatch.

- [ ] **Step 3: Implement** the Interfaces block: thread `keep Filter` through `tree` → `lines` → `appendTree` → `annotations`; `Lines` picks the filter from `all`; replace `hiddenAwareCount` with `expandCount`; `childAnnotations` calls `expandCount(b, t, nil, Every)`; `subtaskCount` picks the singular. In `internal/cli/list.go` pass `func(t *task.Task) bool { return set[t.ID] }` for `--rev` and `render.Every`/`render.Open` for `<ref>`.

- [ ] **Step 4: Update the goldens** that carried the old count: `list_test.go` (159-191, 214, 256, 324), `context_test.go` (23, 61-63, 80-85), `view_test.go`, and any CLI/TUI test `go test ./...` reports. For each, derive the new value from the rule; a golden whose row loses its count loses the annotation (re-pad). `TestListCountsOnlyWhenSomethingIsHidden` and `TestListHighlightFollowsASubtaskCount` keep their intent: pick a row that still carries a count (bh2).

- [ ] **Step 5: README** — replace "`(+N subtasks)` counts the work hidden beneath a row." with "`(+N subtasks)` says how many subtasks expanding the row would show." and change the example after `tasker edit p7` to:

```
backend                                                  1 story
  o7: Build authentication
    p7: Implement JWT tokens                             (+1 subtask) <<<
```

- [ ] **Step 6: Run the suite**

Run: `go test ./...`
Expected: PASS

- [ ] **Step 7: Commit**

```bash
git add -A internal/render internal/cli internal/tui README.md
git commit -m "feat: (+N subtasks) counts the subtasks an expand would show (m7, w3)"
```

### Task 2: TUI names a task with render.Ref (t3)

**Files:** Modify `internal/tui/status.go` (line 62 and the `refOf` helper at 110-116); Test `internal/tui/status_test.go`

- [ ] **Step 1: Failing test** `TestReviewRefusalStripsControlCharacters`: a fake-source board (same helpers as `TestReviewKeyRefusesAParent`) whose parent carries a raw alias label `a\x1b[31mb` and one subtask. Press `r` on the parent. Want `m.msg == "a[31mb has subtasks; only a task without subtasks goes to review"` (`render.Ref` drops the ESC byte; the local `refOf` keeps it).
- [ ] **Step 2:** `go test ./internal/tui/ -run ReviewRefusalStrips -v` → FAIL: the message holds `\x1b`. If the board builder rejects or repairs such an alias so the case cannot arise, drop the test, ledger a ruling, and treat the change as a refactor covered by `TestReviewKeyRefusesAParent`.
- [ ] **Step 3:** Delete `refOf` from `internal/tui/status.go`; call `render.Ref(t)`.
- [ ] **Step 4:** `go test ./internal/tui/` → PASS.
- [ ] **Step 5:** Commit `fix: TUI review refusal names the task with render.Ref (t3)`.

### Task 3: move --delete reports every removed task after a part-way failure (n4)

**Files:** Modify `internal/cli/move.go` (`runDelete`, ~190-246); Test `internal/cli/delete_test.go`

**Interfaces:** consumes `app.Delete(ref, force) ([]*task.Task, error)`, which returns the tasks it removed before an error.

- [ ] **Step 1: Test seam.** In `internal/app/delete.go`, `Delete` removes through an unexported field `remove func(id string) error` on `App`, set to `a.repo.Remove` in `Open`. Add `internal/app/testhook.go` with `func (a *App) SetRemoveForTest(f func(id string) error)` (doc comment: tests only). No behaviour change.
- [ ] **Step 2: Failing test** `TestDeleteReportsSubtasksRemovedBeforeAFailure` in `internal/cli/delete_test.go`: in a `testrepo.New` repo create story S with subtask C (via `mustRun`). Open `app.Open(dir)`, call `SetRemoveForTest` with a function that returns `errors.New("tasker: disk full")` for S's id and calls through for every other id. Call `runDelete(&env{dir: dir, stdout: &out, stderr: &errOut, colorMode: "never"}, a, []string{"S's alias"}, true)` directly. Assert: the error is returned, and `out` contains `C's alias` with `deleted`.
- [ ] **Step 3:** `go test ./internal/cli/ -run DeleteReportsSubtasks -v` → FAIL: no line for C.
- [ ] **Step 4:** In `runDelete`, `report()` also prints a "deleted" headline, after the named ones, for every task in `gone` that is not named (in removal order — keep a slice next to the map). Use the snapshot `Delete` returned for it.
- [ ] **Step 5:** `go test ./internal/cli/ ./internal/app/` → PASS.
- [ ] **Step 6:** Commit `fix: move --delete reports tasks removed before a failure (n4)`.

### Task 4: pgup onto a blank row lands above it (i4)

**Files:** Test `internal/tui/tree_test.go`

- [ ] **Step 1: Test** `TestPageUpOntoABlankRowLandsOnTheLineAboveIt`: with `standardBoard` and height chosen so `displayRow(start) - treeHeight` is a blank row (search the start line in the test, `t.Fatal` if none exists); `pgup`; want `rows[r-1]`, the last row of the group above, per `lineAtRow`'s doc.
- [ ] **Step 2:** `go test ./internal/tui/ -run PageUpOntoABlank -v` → PASS (behaviour exists; this pins it). If it fails, debug `lineAtRow` with the test as the spec.
- [ ] **Step 3:** Commit `test: pin pgup landing on a blank row (i4)`.

### Task 5: README repairs paragraph (r2) and tracker

**Files:** Modify `README.md:340-347`

- [ ] **Step 1:** Rewrap the repairs paragraph to the file's width (≤ 88 columns) and replace "Nothing in the repository is changed by any of it." with "`tasker view` changes nothing; the next command that writes writes the repairs back."
- [ ] **Step 2:** `go test ./...` → PASS (README is not tested; this guards nothing else broke).
- [ ] **Step 3:** Commit `docs: README repairs paragraph (r2)`.
- [ ] **Step 4:** Tracker: `go run ./cmd/tasker --color never cancel u6` (the user approved keeping the order).
