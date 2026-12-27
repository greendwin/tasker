# TUI status keys Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A TUI status key's result depends only on the key and the status on screen, and review is set with `S`.

**Architecture:** `Model.toggled` in `internal/tui/status.go` decides what a status key sets; it stops reading `Task.PrevStatus` and answers pending for a task already in the key's status. `statusHint` in `internal/tui/keys.go` follows it. The review binding in `keyTable` moves from `r` to `S`, hinted the way `R` is.

**Tech Stack:** Go, Bubble Tea v2.

**Spec:** `docs/superpowers/specs/2026-12-27-status-keys-design.md`

## Global Constraints

- `Task.PrevStatus` and `internal/task/prevstatus.go` stay: `internal/app/status.go` uses them. Only the TUI stops reading them.
- With marked rows a status key only sets its status.
- The CLI, the MCP server and the views (`F2`-`F4`, `ctrl+s`, `ctrl+t`, `ctrl+r`) do not change.
- The key window fits uncut at 80x24 (`TestKeyWindowShowsEveryKeyAt80x24`).
- New tests call `t.Parallel()`.
- Commit messages end with `Co-Authored-By: Claude Code <noreply@anthropic.com>`.

## Review Focus

- A task whose stored history says otherwise (in progress, was in review): `s` still gives pending. Task 1, `TestStatusKeyTable`.
- A second press on a story with open work beneath it, whose history says done: resets without asking to close subtasks. Task 1, `TestResettingAParentDoesNotAsk`.
- `r` from habit, with or without marks: writes nothing, opens no question and keeps the marks. Task 2, `TestRIsUnbound`.
- `S` typed with Shift reported as a modifier (kitty protocol): sets review as a plain `S` does. Task 2, `TestShiftedSReviews`.
- `S` on a task a newer tasker wrote: refused like the other writing keys. Task 2, `TestStubRowRefusesActions`.

---

### Task 1: A second press resets to pending (c2/0e28553)

**Files:**
- Modify: `internal/tui/status.go` (`toggled`), `internal/tui/keys.go` (`groupNote`, `setStatus` comment, `statusHint`, `hintStatusNames`)
- Modify: `README.md` ("Status." paragraph and table, about line 604), `CHANGELOG.md`
- Test: `internal/tui/status_test.go`, `hints_test.go`, `shift_test.go`, `tree_test.go`, `keywindow_test.go`

**Interfaces:**
- Produces: `func (m *Model) toggled(s task.Status) task.Status`, signature unchanged: with marks `s`; `task.StatusPending` when the cursor task is in `s`; else `s`. `statusHint(s, verb)`, signature unchanged.
- Produces: `TestStatusKeyTable`, whose review rows Task 2 changes from `"r"` to `"S"`.

- [ ] **Step 1: Write the failing tests**

In `status_test.go`, replace `TestStatusKeyTogglesBack` and `TestToggleBackIntoDoneAsksAboutSubtasks` with:

```go
// A status key's result depends on the key and the status on screen alone:
// every cell, under every previous status the history can hold.
func TestStatusKeyTable(t *testing.T) {
	t.Parallel()
	const p, s, r, d, x = task.StatusPending, task.StatusInProgress, task.StatusInReview, task.StatusDone, task.StatusCancelled
	names := map[task.Status]string{p: "pending", s: "in-progress", r: "in-review", d: "done", x: "cancelled"}
	for key, sets := range map[string]task.Status{"s": s, "r": r, "d": d, "x": x, "R": p} {
		for cur := range names {
			for prev := range names {
				want := sets
				if cur == sets {
					want = p
				}
				src := source(board(t, taskSpec{id: idAB1, alias: "ab1", title: "T", ord: "a", status: cur, prev: prev}))
				m := sized(New(src, Options{}), 80, 12)
				send(m, "A")
				cursorTo(t, m, idAB1, "")
				send(m, key)
				if key == "R" && cur == p {
					wantCalls(t, src)
					continue
				}
				wantCalls(t, src, "SetStatuses ["+idAB1+"] "+names[want]+" force=false")
			}
		}
	}
}

// The parent is in review: board repairs a done one over open work.
func TestResettingAParentDoesNotAsk(t *testing.T) {
	t.Parallel()
	src := source(board(t,
		taskSpec{id: idAB1, alias: "ab1", title: "T", ord: "a", status: task.StatusInReview, prev: task.StatusDone},
		taskSpec{id: idAC3, alias: "ac3", title: "S", parent: idAB1, ord: "a", status: task.StatusInReview},
	))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAB1, "")
	send(m, "r")
	if m.mode != modeNormal {
		t.Fatalf("asked: %q", statusRow(m))
	}
	wantCalls(t, src, "SetStatuses ["+idAB1+"] pending force=false")
}
```

Keep `TestMarkedStatusKeysNeverGoBack`, renamed
`TestMarkedStatusKeysOnlySet`.

In `hints_test.go`, replace `TestHintsSayBack` and `TestHintsSkipANoOpToggle` with
`TestHintsSayReset`: a lone task `ab1` with `prev: task.StatusInReview`, bar at width 200:

| status | the bar |
|---|---|
| in progress | has prefix `s reset  ` |
| done (after `send(m, "A")`) | contains `d reset`, not `d done` |

and neither contains `back to`.

Change the other expectations:

- `tree_test.go:40`: `s back to pending` becomes `s reset`.
- `shift_test.go`: drop the `"pending, toggles"` case's `R back to review  ` from its want (a pending task never hints `R`), and rename the case `"pending, was in review"`.
- `keywindow_test.go:253`: `status  (press again to go back)` becomes `status  (press again to reset)`.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/tui/`
Expected: FAIL in `TestStatusKeyTable`, `TestResettingAParentDoesNotAsk`, `TestHintsSayReset`, `TestShiftHints`, `TestKeyWindowShape` and the `tree_test.go` status bar test.

- [ ] **Step 3: Implement**

- `toggled`: return `task.StatusPending` where it returned `t.PrevStatus`; reword its comment and `setStatus`'s.
- `statusHint`: the word is `reset` when the task is already in `s`; still `""` when the key would change nothing (`R` on pending). Delete `hintStatusNames`, now unused.
- `groupNote[groupStatus]`: `"(press again to reset)"`.

- [ ] **Step 4: Run the tests**

Run: `go vet ./... && go test ./internal/tui/ && ! grep -rn "PrevStatus" internal/tui --include=*.go`
Expected: PASS, and no `PrevStatus` in the TUI.

- [ ] **Step 5: Document**

README, the "Status." paragraph:

```markdown
Status. Each key sets its status; pressed on a task already in that status, it
resets the task to pending. With marked rows the keys only set.
```

In its table, `or back` becomes `or reset to pending` on the `s r d x` row, and the `R` row reads `reset to pending`.

CHANGELOG, in a new `## Unreleased` section above `## 0.9.0`:

```markdown
- **Changed:** TUI: a status key pressed on a task already in its status resets the task to pending. It used to go back to the previous status from the task's history, which could be any status. `R` on a pending task does nothing.
```

- [ ] **Step 6: Commit**

```bash
git add internal/tui README.md CHANGELOG.md
git commit -m "tui: a status key pressed again resets to pending (c2/0e28553)"
```

### Task 2: Review on Shift+S (c2/0e28553)

**Files:**
- Modify: `internal/tui/keys.go` (`keyTable`)
- Modify: `README.md` (status table), `CHANGELOG.md` (`## Unreleased`)
- Test: `internal/tui/status_test.go`, `hints_test.go`, `shift_test.go`, `marks_test.go`, `command_test.go`, `unreadable_test.go`, `tree_test.go`

**Interfaces:**
- Consumes: `statusHint`, `markedOnly`, `setStatus` from `keys.go`; `TestStatusKeyTable` from Task 1.

- [ ] **Step 1: Write the failing tests**

In `status_test.go`:

```go
func TestRIsUnbound(t *testing.T) {
	t.Parallel()
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idAE2, "") // has an open subtask: a review would ask
	send(m, "r")
	send(m, "space", "r")
	wantCalls(t, src)
	if m.mode != modeNormal || !m.marked[idAE2] {
		t.Errorf("mode %v, marks %v", m.mode, m.marked)
	}
}

func TestShiftedSReviews(t *testing.T) {
	t.Parallel()
	src := source(standardBoard(t))
	m := sized(New(src, Options{}), 80, 12)
	cursorTo(t, m, idZZ1, "")
	shiftDown(m)
	sendShifted(m, "S")
	wantCalls(t, src, "SetStatuses ["+idZZ1+"] in-review force=false")
}
```

Every other test that presses `r` for review presses `S`: `status_test.go` (including
`TestStatusKeyTable` and the key `r` in `TestStatusKeysCallSetStatuses`), `command_test.go:33`.
In `unreadable_test.go:90` the list gets `"S"` in place of `"r"`. Leave the `r` typed as text
in `create_test.go`.

Hints, as the bars must now read:

- Usual bar without marks (`hints_test.go:17`, `tree_test.go:40`): no `r review` entry, e.g. `s start  d done  enter edit  c new  space mark  m move  ? keys`.
- Usual bar with marks (`hints_test.go:77`, `marks_test.go:128`): `S review` in place of `r review`, at the same place: `esc clear  s start  S review  d done  x cancel  R reset  …`.
- `TestShiftHints`: `S review  ` goes right after `J K order  `, or after `M move under  ` where there is no order entry, on every task row and with marks; not on headers, the empty tree or the stub. Add a case `"in review"`, a lone task in review: `C new subtask  E editor  L labels  M move under  J K order  S reset  R reset  A show closed  ? keys`.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/tui/`
Expected: FAIL in the tests above.

- [ ] **Step 3: Implement**

In `keyTable`, the review binding: `keys: []string{"S"}`, `show: "S"`, `help: "review"`, `rank: 3`, `hint: markedOnly("review")`, `shiftRank: 7`, `shiftHint: statusHint(task.StatusInReview, "review")`, the same `run`. `R`'s `shiftRank` becomes 8 and `A`'s 9. It keeps its place in the table, after `s`.

- [ ] **Step 4: Run the whole suite**

Run: `go vet ./... && go test ./...`
Expected: PASS, `TestKeyWindowShowsEveryKeyAt80x24` and `TestShiftHintsNeverRefuse` included.

- [ ] **Step 5: Document**

README status table: the first row's keys become `` `s` `S` `d` `x` ``. CHANGELOG, under `## Unreleased`:

```markdown
- **Changed:** TUI: `S` (`Shift+S`) sets a task to review; `r` does nothing now. It was easy to mix up with `ctrl+r`, which shows the tasks in review.
```

- [ ] **Step 6: Commit**

```bash
git add internal/tui README.md CHANGELOG.md
git commit -m "tui: review is Shift+S, r is unbound (c2/0e28553)"
```
