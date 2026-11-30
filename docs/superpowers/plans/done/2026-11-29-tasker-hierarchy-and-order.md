# tasker Hierarchy and Order Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `tasker move` and `tasker order` reposition tasks in the hierarchy and among their siblings at one label operation per moved task, and the board's self-healing stops being a display-only aside and starts writing its corrections back.

**Architecture:** The same four layers slices 1 and 2 built, with the new logic pushed as far down as it will go. All key arithmetic and all placement decisions are pure functions in `internal/task`, testable with hand-built `*Task` values and no repository. `internal/app` turns a placement into writes through the `gitbug.Repo.SetLabels` that already exists — no new storage API except one addition to the snapshot. `internal/cli` adds two commands shaped exactly like `tasker start`: resolve and check every reference, then write, then one headline per task and one context tree.

**Tech Stack:** Go, [git-bug](https://github.com/git-bug/git-bug) v0.12.0 as a pinned library dependency, [cobra](https://github.com/spf13/cobra), standard `testing` with table tests and golden strings.

**Spec:** `docs/superpowers/specs/2026-11-27-tasker-go-rework-design.md`

**Preceding plan:** `docs/superpowers/plans/done/2026-11-28-tasker-core.md` (slices 1 and 2, complete and committed through `6f7a213`). Its Global Constraints and its "Deliberate differences" section still hold in full; this plan does not repeat them, and an implementer should read its header before starting.

**Scope:** Slice 3 of the spec's suggested slicing — fractional keys, `move`, reorder, renormalisation, and the self-healing validator as a *writer*. Out of scope, each getting its own plan: the TUI (4–5), sync and journal (6), MCP (7), search (8), migration (9), polish (10). `order_tasks` and `move_task` over MCP are slice 7 and will call the `App` methods this plan adds.

**Reference implementation:** `references/mcp-tasker/` in the main checkout (git-ignored, not present in a worktree — read it at `/work/references/mcp-tasker/`). The anchor rule this plan ports lives in `src/tasker/repo/_order.py` (`group_at_anchor`, `group_at_front`) and `src/tasker/cli/_organize_commands.py` (`cmd_order_tasks`, `cmd_move_task`).

## Global Constraints

Every constraint in the preceding plan's Global Constraints section applies unchanged. Repeated here are the ones this plan's tasks actually touch, plus the ones it adds:

- **Go**, with `go.mod`'s existing `go 1.26.0` and its existing pin of `github.com/git-bug/git-bug v0.12.0`. No task here changes either, and no task adds a dependency.
- **`internal/gitbug` is the only package permitted to import `github.com/git-bug/...`.** `internal/task` imports nothing beyond the standard library. Task 1 of the preceding plan added a test that enforces this; it must keep passing.
- **Fractional index alphabet:** `0123456789abcdefghijklmnopqrstuvwxyz`, in ASCII order, so keys compare with plain `<`. It is already `orderAlphabet` in `internal/task/order.go`.
- **Siblings sort by `(t:ord: key, entity id)` ascending**, and a task with no key sorts after every task that has one. `sortSiblings` in `internal/task/board.go` already does this and does not change.
- **One operation per moved task.** A reparent or a reorder writes a single `LabelChangeOperation` carrying every label it changes — `gitbug.Repo.SetLabels(id, add, remove)` is that operation. A move that changes both `t:parent:` and `t:ord:` is still one call.
- **Hierarchy is capped at three levels** — story → task → subtask. `app.maxDepth` is 3. A move validates the whole moved *subtree* against the cap, not just the moved task.
- **Reserved label prefixes, verbatim:** `t:parent:`, `t:ord:`, `t:status:`, `t:cat:`, `t:alias:`.
- **No network access on any code path in this plan.**

### Decisions this plan makes that the spec leaves open

- **`MaxKeyLen` is 12.** The spec leaves the renormalisation threshold to the builder. A key is allowed to grow to twelve characters; a placement that would need a thirteenth renormalises the sibling set instead. Twelve characters is roughly thirty repeated insertions at the same point before a single renormalising write.
- **"Higher Lamport clock wins" is read as "later in the entity's operation log".** A `dag.Operation` in git-bug v0.12.0 exposes `Id()`, `Author()` and a wall-clock `Time()` — no Lamport accessor. What it does expose is `bug.Snapshot.Operations`, the entity's operation DAG already linearised; git-bug derives that order from the Lamport clocks with the operation id as tiebreak, so it is identical on every machine that reads the same refs. Task 4 carries that order out to the model and resolves duplicate reserved labels by it.
- **Repairs are written by mutating commands, not by reads.** `tasker list` and `tasker view` stay read-only: they report what the board corrected in memory, in the existing "repaired for display" wording. Every command that writes anything heals first, so a correction lands the first time anybody edits anything. This keeps a read out of the write lock and off the slow path, and keeps a read-only command from surprising a reader with a commit.
- **`tasker order` drops `--clear` and `--rest`.** `--clear` removed a task's order value so it fell to the end; in this model a missing `t:ord:` is an inconsistency the healer fills in, so a clear would be undone by the next command. `--rest` materialised a total order from the anchor onward, which fractional keys give for free — every task already has a key.
- **`tasker move` drops `--delete`, `--id` and `--editor`.** Nothing is deleted in an append-only log (cancel is the verb), ids are not positional any more, and `$EDITOR` integration is slice 5.
- **A parent cycle is still broken at its greatest entity id**, not at the edge with the higher Lamport clock as the spec's self-healing list says. `breakParentCycles` was written that way in slice 3's predecessor and is deterministic across machines, which is the property the rule exists for; Task 5 now makes its choice permanent rather than per-read. Changing the tiebreak would need the per-label operation order of Task 4 extended to the whole cycle, for no behavioural gain. Recorded here as a knowing deviation.
- **`tasker order` with one reference and no `--front` is refused**, where the Python tool printed a warning and returned 0. A command that was given nothing to do and exits 0 reads as a command that did something.

## Review Focus

Five things the spec implies, that a person will hit, and that no happy path exercises. Each has its test in the task that owns the code.

1. **Moving a task under its own descendant.** The reference is valid, the depth arithmetic can even pass, and the result is a cycle that only the board's cycle-breaker saves the reader from. It must be refused before the write. — Task 6.
2. **A sibling set with no room left**, reached by repeated insertion at the same point, or by two worktrees inserting concurrently and producing two siblings with the identical key. The placement must renormalise rather than write a key that sorts in the wrong place or not at all. — Tasks 2 and 7.
3. **A bug created by plain `git bug`** — open, no alias, no `t:ord:`, no `t:parent:` — named as an anchor, as a moved task, or merely sharing a sibling set with one. It has no key to place anything relative to. — Tasks 3 and 7.
4. **A move that is already what was asked for.** Like `tasker edit` on an unchanged field, it must write no operation at all and say it was already there, rather than appending a label operation that records nothing and lives in the entity's timeline for good. — Task 6.
5. **A repository whose `user.email` is unset, reached through a healing write.** A read-only command must still work on a board that needs repairs; a mutating one must fail with git's own advice, before it has half-healed the board. — Task 5.

---

### Task 1: Key arithmetic

**Files:**
- Modify: `internal/task/order.go`
- Test: `internal/task/order_test.go`

**Interfaces:**
- Consumes: `orderAlphabet`, `orderMid`, `KeyAfter(prev string) string`, `afterChar(c byte) (byte, bool)` — all already in `internal/task/order.go`.
- Produces: `const MaxKeyLen = 12`; `KeyBefore(next string) (string, bool)`; `KeyBetween(prev, next string) (string, bool)`; `SpreadKeys(n int) []string`.

- [ ] **Step 1: Write the failing tests**

In `internal/task/order_test.go`, alongside the existing `KeyAfter` tests:

```go
func TestKeyBetweenSortsStrictlyBetweenItsNeighbours(t *testing.T) {
	cases := []struct{ prev, next string }{
		{"a", "b"},     // adjacent characters, no room at this position
		{"a", "c"},     // room at this position
		{"a", "a0"},    // next extends prev
		{"", "m"},      // no lower bound
		{"m", ""},      // no upper bound
		{"", ""},       // neither
		{"azz", "b"},   // carry
		{"0", "1"},     // at the bottom of the alphabet
		{"zy", "zz"},   // at the top
	}
	// for each: got, ok := KeyBetween(c.prev, c.next); require ok,
	// require c.prev == "" || got > c.prev, require c.next == "" || got < c.next.
}

func TestKeyBetweenIsTheFirstKeyWhenThereAreNoNeighbours(t *testing.T) {
	got, ok := KeyBetween("", "")
	// want "m", true — the same first key KeyAfter("") gives.
}

func TestKeyBetweenRefusesWhenNoKeyFits(t *testing.T) {
	// KeyBefore("0") and KeyBetween("", "0"): nothing sorts before "0", so ok is false.
	// KeyBetween(strings.Repeat("0", MaxKeyLen), strings.Repeat("0", MaxKeyLen)+"m"):
	// every key between them is longer than MaxKeyLen, so ok is false.
}

func TestKeyBetweenRefusesANonAscendingPair(t *testing.T) {
	// KeyBetween("b", "a") and KeyBetween("a", "a"): ok is false. Equal keys are
	// what two worktrees inserting concurrently produce; the caller renormalises.
}

func TestKeyBetweenSurvivesRepeatedInsertionAtTheSamePoint(t *testing.T) {
	// Insert 30 times between "a" and the key returned last time; every key is
	// strictly ordered, and the first refusal (if any) comes with ok == false
	// rather than a key longer than MaxKeyLen.
}

func TestSpreadKeysAreAscendingAndLeaveRoomAtBothEnds(t *testing.T) {
	// for n in 1, 2, 5, 36, 40, 1000: keys := SpreadKeys(n)
	// len(keys) == n; strictly ascending; every key is non-empty and at most
	// MaxKeyLen; KeyBefore(keys[0]) and KeyAfter(keys[n-1]) both still work,
	// and KeyBetween succeeds between every adjacent pair.
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/task/ -run 'TestKey|TestSpread' -v`
Expected: FAIL — `undefined: KeyBetween`, `undefined: KeyBefore`, `undefined: SpreadKeys`.

- [ ] **Step 3: Implement the three functions in `internal/task/order.go`**

`KeyBetween(prev, next string) (string, bool)` dispatches: both empty → `orderMid`; `next` empty → `KeyAfter(prev)`; `prev` empty → `KeyBefore(next)`; `prev >= next` → refusal. Otherwise take the longest common prefix `p` and work on the tails `ta` and `tb`:

- `ta` empty (`prev` is a prefix of `next`): the answer is `p + KeyBefore(tb)`, refused when that is.
- otherwise the tails differ at their first character, `ca < cb`. If some alphabet character lies strictly between them, that character appended to `p` is the answer. If they are adjacent, the answer is `p + ca + KeyAfter(ta[1:])` — greater than `prev` because of the suffix, and less than `next` because it starts below `cb`.

`KeyBefore(next string) (string, bool)` is the mirror: with `next[0]` above the alphabet's first character, return the character halfway between the first character and `next[0]`; with `next[0]` *at* the first character, recurse into `next[1:]` behind that character, which is how `"00m"` is found below `"01"`. `KeyBefore("0")` and `KeyBefore("")` have no answer.

Both refuse — `ok` false — rather than return a key longer than `MaxKeyLen`.

`SpreadKeys(n int) []string` returns `n` ascending keys of the shortest fixed length whose alphabet space holds `n+2` points, picking evenly spaced points and never the first or last point of the space, so a key still fits before and after the whole set. `n <= 0` returns nil.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./internal/task/ -run 'TestKey|TestSpread' -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/task/order.go internal/task/order_test.go
git commit -m "feat: order keys between two neighbours, and a spread for renormalisation"
```

---

### Task 2: Placement among siblings

**Files:**
- Create: `internal/task/place.go`
- Test: `internal/task/place_test.go`

**Interfaces:**
- Consumes: Task 1's `KeyBetween`, `SpreadKeys`; `*Task` with its `ID` and `Ord` fields; `sortSiblings` ordering semantics (`(Ord, ID)` ascending, empty `Ord` last).
- Produces:
  - `type Placement struct { Task *Task; Ord string }`
  - `var ErrNotSibling = errors.New("task: not a member of the sibling set")`
  - `func PlaceAfter(siblings []*Task, anchor *Task, moving []*Task) ([]Placement, error)`
  - `func PlaceFront(siblings []*Task, moving []*Task) ([]Placement, error)`

Both take the full sibling set in board order (what `Board.Children[parentID]` or `Board.Roots` holds), and return one `Placement` per task whose key must change — the caller writes exactly those. A task whose key is already right is not returned.

- [ ] **Step 1: Write the failing tests**

```go
func TestPlaceAfterPutsTheMovedTasksDirectlyAfterTheAnchor(t *testing.T) {
	// siblings a:"a" b:"b" c:"c" d:"d"; PlaceAfter(siblings, c, [a])
	// want one placement, for a, with "c" < a.Ord < "d".
}

func TestPlaceAfterKeepsTheGivenOrderOfSeveralMovedTasks(t *testing.T) {
	// siblings a:"a" b:"b" c:"c" d:"d"; PlaceAfter(siblings, d, [c, a])
	// want two placements whose keys are ascending in that order and both > "d".
}

func TestPlaceAfterTouchesNothingButTheMovedTasks(t *testing.T) {
	// siblings a:"a" b:"b" c:"c"; PlaceAfter(siblings, a, [c])
	// want exactly one placement, for c. b keeps its key.
}

func TestPlaceAfterSkipsTheMovedTasksWhenItLooksForTheNextNeighbour(t *testing.T) {
	// siblings a:"a" b:"b" c:"c"; PlaceAfter(siblings, a, [b, c]) must place b
	// and c between "a" and nothing — not between "a" and "b", which is b itself.
}

func TestPlaceAfterIsEmptyWhenTheTasksAreAlreadyThere(t *testing.T) {
	// siblings a:"a" b:"b"; PlaceAfter(siblings, a, [b]) returns no placements:
	// b already sorts directly after a, and a no-op must write nothing.
}

func TestPlaceAfterRenormalisesWhenNoKeyFits(t *testing.T) {
	// siblings a:"a" b:"b" c:"c" with d:"a" — d shares a's key, as two worktrees
	// inserting concurrently produce. PlaceAfter(siblings, a, [c]) cannot find a
	// key between "a" and "a", so every sibling is returned, with ascending keys
	// in the target order a, c, d, b (ties still broken by id).
}

func TestPlaceAfterRenormalisesAroundAnUnkeyedSibling(t *testing.T) {
	// siblings a:"a" b:"" (a plain `git bug` bug) ; PlaceAfter(siblings, b, [a])
	// must return placements for both: b has no key to place a after.
}

func TestPlaceFrontLeadsTheSiblingBlock(t *testing.T) {
	// siblings a:"a" b:"b" c:"c"; PlaceFront(siblings, [c]) returns one placement
	// for c with c.Ord < "a". With moving [c, b] the two keys ascend and both
	// sort before "a".
}

func TestPlaceFrontRenormalisesWhenThereIsNoRoomBelow(t *testing.T) {
	// siblings a:"0" b:"b"; nothing sorts before "0", so PlaceFront(siblings, [b])
	// returns a placement for every sibling.
}

func TestPlaceRefusesATaskOutsideTheSiblingSet(t *testing.T) {
	// anchor not in siblings, a moved task not in siblings, and anchor also in
	// moving: each is ErrNotSibling.
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/task/ -run TestPlace -v`
Expected: FAIL — `undefined: PlaceAfter`

- [ ] **Step 3: Implement `PlaceAfter` and `PlaceFront` in `internal/task/place.go`**

Both build the target order — the non-moving siblings in board order, with the moving ones spliced in after the anchor (or at the front) in the order given — and then assign keys to the moving tasks only, each one `KeyBetween` its two neighbours in that target order, where a neighbour is `""` when there is none. The moment any `KeyBetween` refuses, discard the partial result and renormalise: `SpreadKeys(len(siblings))` over the whole target order, returning a placement for every sibling whose key changes.

A task whose existing key already satisfies its neighbours is left alone, which is what makes a no-op write nothing.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./internal/task/ -run TestPlace -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/task/place.go internal/task/place_test.go
git commit -m "feat: place siblings after an anchor or at the front, renormalising when needed"
```

---

### Task 3: Repairs that carry their correction

**Files:**
- Modify: `internal/task/board.go`, `internal/render/view.go:69-102`
- Test: `internal/task/board_test.go`, `internal/task/alias_test.go`, `internal/render/view_test.go`

**Interfaces:**
- Consumes: Task 1's `KeyAfter`; the existing `resolveAliasDuplicates`, `dropUnknownParents`, `breakParentCycles`, `nestAndSort`.
- Produces: `type Repair struct { TaskID string; Add, Remove []string; Message string }`; `Board.Repairs` becomes `[]Repair`.

`Board.Repairs` changing type is a breaking change to `render.writeRepairs` and to four existing test files. Its rendered output does not change: `writeRepairs` prints `r.Message` where it printed the string.

- [ ] **Step 1: Write the failing tests**

In `internal/task/board_test.go`:

```go
func TestRepairsCarryTheLabelsThatWouldFixThem(t *testing.T) {
	// A board with a parent link to a missing id, a two-task cycle, and two
	// tasks claiming one alias. Each repair's Remove names the exact label
	// string that caused it — "t:parent:<missing id>", "t:parent:<id>",
	// "t:alias:<alias>" — and its TaskID is the task that carries it.
}

func TestAMissingOrderKeyIsRepairedToLast(t *testing.T) {
	// Roots a:"a" b:"b" and c with no Ord at all. A repair for c adds a
	// t:ord: label whose key sorts after "b", and c.Ord is that key on the
	// board, so the tree is drawn in the order the repair would make permanent.
}

func TestSeveralMissingOrderKeysGetDistinctAscendingKeys(t *testing.T) {
	// Roots a:"a", plus b and c with no Ord. Two repairs, with keys that are
	// distinct, both after "a", and ascending in (ID) order — the order the
	// unkeyed tasks already sorted in.
}

func TestAKeyedBoardNeedsNoRepairs(t *testing.T) {
	// The ordinary case: every task keyed, parented and aliased — len(Repairs) == 0.
	// A board that repairs itself on every read would write on every command.
}
```

Update the existing assertions in `board_test.go`, `alias_test.go` and `render/view_test.go` to read `.Message` where they read the string.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/task/ ./internal/render/`
Expected: FAIL — compile errors from the type change, plus the two new order-key tests.

- [ ] **Step 3: Implement the `Repair` type and the missing-key repair**

Add `Repair` to `internal/task/board.go`, give each of the three existing repair sites its `TaskID` and `Remove` (their `Message` strings stay exactly as they are), and add a pass after `nestAndSort` that walks each sibling list, assigns `KeyAfter` the greatest key seen to every task with an empty `Ord`, sets the field, and records the repair. Change `writeRepairs` in `internal/render/view.go` to take `[]task.Repair` and print each `Message`.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/task/ internal/render/
git commit -m "feat: repairs name the labels that would fix them, and fill in a missing order key"
```

---

### Task 4: Duplicate reserved labels resolve by operation order

**Files:**
- Modify: `internal/gitbug/repo.go:86-114`, `internal/task/snapshot.go`, `internal/task/labels.go`, `internal/task/board.go`
- Test: `internal/gitbug/repo_test.go`, `internal/task/labels_test.go`, `internal/task/board_test.go`

**Interfaces:**
- Consumes: Task 3's `Repair`; `bug.Snapshot.Operations` and `*bug.LabelChangeOperation.Added` from git-bug.
- Produces: `Snapshot.Labels` documented as *in the order the operation log last added them*; `Meta.Dropped []string`, the reserved labels that lost; `ParseLabels` resolving a repeated reserved field to the last-added one.

- [ ] **Step 1: Write the failing test for the snapshot order**

In `internal/gitbug/repo_test.go`:

```go
func TestSnapshotLabelsAreInTheOrderTheyWereAdded(t *testing.T) {
	// Create a task with labels ["t:ord:m"], then SetLabels adding "aaa",
	// then SetLabels adding "t:parent:<id>". Snapshots() returns Labels in
	// that order — not git-bug's own lexicographic order, which would put
	// "aaa" first.
}

func TestARelabelledTaskOrdersByItsLatestAddition(t *testing.T) {
	// A label removed and added again sits where its latest addition put it:
	// last. This is what makes "last wins" mean "most recent".
}
```

- [ ] **Step 2: Run it to verify it fails**

Run: `go test ./internal/gitbug/ -run TestSnapshotLabels -v`
Expected: FAIL — labels come back sorted.

- [ ] **Step 3: Order the labels in `toTaskSnapshot`**

Walk `snap.Operations` in order; for each `*bug.LabelChangeOperation`, record the index of each label it added, overwriting any earlier index for that label. Emit `snap.Labels` sorted by that index, with any label that no operation added — there should be none — keeping its existing position ahead of the rest. Document on `task.Snapshot.Labels` that this order is the entity's linearised operation order, which git-bug derives from the Lamport clocks and is therefore the same on every machine, and that it is the spec's "higher Lamport clock wins".

- [ ] **Step 4: Run it to verify it passes**

Run: `go test ./internal/gitbug/ -run 'TestSnapshotLabels|TestARelabelled' -v`
Expected: PASS

- [ ] **Step 5: Write the failing tests for the model**

In `internal/task/labels_test.go`:

```go
func TestARepeatedReservedFieldResolvesToTheLastOneAdded(t *testing.T) {
	// ParseLabels(["t:parent:bbb", "t:parent:aaa"]) gives Parent "aaa" —
	// the last, where the old rule gave the lexicographically smallest — and
	// Dropped ["t:parent:bbb"]. Same for a repeated t:ord:, t:alias:,
	// t:status: and t:cat:.
}

func TestAFieldSetOnceDropsNothing(t *testing.T) {
	// Dropped is nil for the ordinary label set.
}
```

In `internal/task/board_test.go`:

```go
func TestADuplicateReservedLabelBecomesARepair(t *testing.T) {
	// A task with two t:parent: labels: one repair whose Remove is the losing
	// label alone, whose Message names the task and the field, and the board
	// parents the task by the winner.
}
```

- [ ] **Step 6: Run them to verify they fail**

Run: `go test ./internal/task/ -run 'TestARepeated|TestAFieldSet|TestADuplicate' -v`
Expected: FAIL — `Dropped` undefined, and `ParseLabels` keeps the smallest.

- [ ] **Step 7: Implement last-wins in `ParseLabels` and the repair in `NewBoard`**

Replace the "lexicographically smallest" rule and its comment in `internal/task/labels.go` with "the last occurrence wins, earlier ones go to `Dropped`", explaining that `Snapshot.Labels` arrives in operation order and that a hand-built snapshot therefore gets a rule that is still deterministic. In `NewBoard`, turn each dropped label into one `Repair` on that task.

- [ ] **Step 8: Run the whole suite**

Run: `go test ./...`
Expected: PASS

- [ ] **Step 9: Commit**

```bash
git add internal/gitbug/ internal/task/
git commit -m "fix: a reserved label set twice resolves to the operation that set it last"
```

---

### Task 5: The healer

**Files:**
- Create: `internal/app/heal.go`, `internal/app/heal_test.go`
- Modify: `internal/app/create.go:63`, `internal/app/status.go:67`, `internal/app/edit.go:42,100`

**Interfaces:**
- Consumes: Task 3's `Repair` with its `TaskID`, `Add` and `Remove`; `gitbug.Repo.SetLabels`; `App.Reload`.
- Produces: `func (a *App) Heal() ([]task.Repair, error)` — writes every repair the current board carries, reloads, and returns what it wrote. It is called by `Create`, `SetStatus`, `Edit`, `SetCategory` and (from Tasks 6 and 7) `Move` and `Order`, before they do anything else.

- [ ] **Step 1: Write the failing tests**

In `internal/app/heal_test.go`, using `testrepo.New` as the other app tests do:

```go
func TestHealWritesTheRepairsTheBoardFound(t *testing.T) {
	// Create two tasks, then put the repository in a state that needs repair by
	// writing a stray label through the Repo (a second t:parent: on one task).
	// Heal returns one repair; a reload shows the losing label gone; a second
	// Heal returns none and writes nothing.
}

func TestHealIsASingleOperationPerTask(t *testing.T) {
	// A task carrying two separate inconsistencies is healed by one
	// SetLabels call — the add and the remove travel together.
}

func TestAMutatingCommandHealsFirst(t *testing.T) {
	// A board with a task missing its t:ord:. After any `Edit`, the task has
	// a t:ord: label, and the board reports no repairs.
}

func TestAReadDoesNotHeal(t *testing.T) {
	// The same board, opened and read through Board() only: the stray label
	// is still there, and Board().Repairs still reports it. `tasker list`
	// must not commit.
}

func TestHealingFailsBeforeItStartsWithoutAnIdentity(t *testing.T) {
	// testrepo.NewBare: a board needing repairs heals into git's own
	// user.email error, and nothing was written.
}
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/app/ -run 'TestHeal|TestAMutating|TestARead' -v`
Expected: FAIL — `a.Heal undefined`

- [ ] **Step 3: Implement `Heal` and call it from the mutating methods**

`Heal` groups the board's repairs by `TaskID`, writes one `SetLabels` per task with that task's adds and removes combined, reloads once at the end, and returns the repairs it wrote. A board with no repairs writes nothing and returns nil. Each of `Create`, `SetStatus`, `Edit` and `SetCategory` calls it as its first act, after its argument validation and before resolving any reference — a reference must resolve against the healed board.

- [ ] **Step 4: Run the suite**

Run: `go test ./...`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/app/
git commit -m "feat: a command that writes repairs the board first"
```

---

### Task 6: `tasker move`

**Files:**
- Create: `internal/app/move.go`, `internal/app/move_test.go`, `internal/cli/move.go`, `internal/cli/move_test.go`
- Modify: `internal/cli/root.go:143-151`

**Interfaces:**
- Consumes: Task 5's `Heal`; `Board.Depth`, `Board.Descendants`, `Board.Resolve`; `app.maxDepth`; `ordAfter` from `internal/app/create.go:266`; `gitbug.Repo.SetLabels`; `render.Headline`, `render.Context`; `cli.identify`, `cli.resolve`.
- Produces:
  - `var ErrMoveUnderSelf = errors.New("tasker: a task cannot be moved under itself or its own subtask")`
  - `var ErrSubtreeTooDeep = errors.New("tasker: the moved task has subtasks of its own and would nest more than three levels deep")`
  - `func (a *App) CheckMove(ref, parentRef string) error`
  - `func (a *App) Move(ref, parentRef string) (bool, error)` — `parentRef` empty means root. The bool is whether anything was written.
  - `func newMoveCmd(e *env) *cobra.Command`

- [ ] **Step 1: Write the failing app tests**

```go
func TestMoveReparentsATask(t *testing.T) {
	// Two stories, a task under the first. Move it under the second: its
	// ParentID is the second story, and its new key sorts after that story's
	// existing children.
}

func TestMoveToRootClearsTheParent(t *testing.T) {
	// A task moved with an empty parentRef becomes a root story, keyed after
	// the existing roots.
}

func TestMoveIsOneOperation(t *testing.T) {
	// The moved task's label history gains exactly one LabelChangeOperation —
	// read the task's operation count through a second Open before and after.
}

func TestMoveToTheSameParentWritesNothing(t *testing.T) {
	// Move reports false, and the task's key is untouched. Review Focus 4.
}

func TestMoveRefusesToNestPastThreeLevels(t *testing.T) {
	// A subtask (depth 3) cannot take a parent at depth 3: ErrTooDeep.
}

func TestMoveRefusesWhenTheMovedSubtreeWouldNotFit(t *testing.T) {
	// A story with a task and a subtask under it, moved under another story:
	// ErrSubtreeTooDeep. The moved task fits; its subtree does not.
}

func TestMoveRefusesAMoveUnderItsOwnDescendant(t *testing.T) {
	// ErrMoveUnderSelf, both for a direct child and for a grandchild, and for
	// the task itself as its own parent. Nothing is written. Review Focus 1.
}

func TestMovingAStoryUnderATaskDropsItsCategory(t *testing.T) {
	// A categorised story moved under a task loses its t:cat: label in the
	// same operation — only a root story has a category.
}

func TestCheckMoveAgreesWithMove(t *testing.T) {
	// Every refusal above comes back from CheckMove with nothing written, so
	// the command can validate every reference before the first write.
}
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/app/ -run TestMove -v`
Expected: FAIL — `a.Move undefined`

- [ ] **Step 3: Implement `CheckMove` and `Move` in `internal/app/move.go`**

`Move` heals, resolves both references, runs `CheckMove`'s validation, and — unless the task already has that parent — writes one `SetLabels` removing the old `t:parent:`, the old `t:ord:` and any `t:cat:` that is no longer allowed, and adding the new `t:parent:` and an `ordAfter` key under the new parent. Then reloads.

The depth rule: with `h` the height of the moved subtree (1 for a leaf, from `Board.Descendants`) and `d` the new parent's depth (0 for root), refuse when `d + h > maxDepth` — `ErrTooDeep` when the moved task alone does not fit, `ErrSubtreeTooDeep` when only its descendants do not.

- [ ] **Step 4: Run them to verify they pass**

Run: `go test ./internal/app/ -run TestMove -v`
Expected: PASS

- [ ] **Step 5: Write the failing CLI tests**

In `internal/cli/move_test.go`, following `status_test.go`:

```go
func TestMoveReportsEachTaskAndDrawsOneTree(t *testing.T) {
	// `move a1 a2 --parent b1`: a "Task a1 moved under b1" headline per task,
	// then one context tree with both rows marked "<<<".
}

func TestMoveToRootSaysSo(t *testing.T) {
	// `move a1 --root`: the headline reads "moved to root".
}

func TestMoveThatChangesNothingSaysSo(t *testing.T) {
	// The "was already there" headline, and no "<<<" on the row.
}

func TestMoveNeedsExactlyOneDestination(t *testing.T) {
	// Neither --parent nor --root, and both together, are each refused with a
	// message naming the two flags. Exit status 1.
}

func TestMoveValidatesEveryReferenceBeforeWriting(t *testing.T) {
	// `move a1 nope --root`: exit 1, the unknown-ref message, and a1 is still
	// where it was.
}
```

- [ ] **Step 6: Run them to verify they fail**

Run: `go test ./internal/cli/ -run TestMove -v`
Expected: FAIL — `unknown command "move"`

- [ ] **Step 7: Implement `newMoveCmd` in `internal/cli/move.go` and register it**

`Use: "move <ref>... (--parent <ref> | --root)"`, `Args: cobra.MinimumNArgs(1)`, flags `--parent`/`-p` and `--root`. The body follows `runStatus` exactly: resolve and `CheckMove` every reference first, then move them one at a time, printing a headline each, then one `render.Context` over the named and changed tasks with the changed ones highlighted. Add `cmd.AddCommand(newMoveCmd(e))` to `newRootCmd`.

- [ ] **Step 8: Run the suite**

Run: `go test ./...`
Expected: PASS

- [ ] **Step 9: Commit**

```bash
git add internal/app/ internal/cli/
git commit -m "feat: tasker move"
```

---

### Task 7: `tasker order`

**Files:**
- Create: `internal/app/order.go`, `internal/app/order_test.go`, `internal/cli/order.go`, `internal/cli/order_test.go`
- Modify: `internal/cli/root.go:143-151`

**Interfaces:**
- Consumes: Task 2's `PlaceAfter`, `PlaceFront`, `Placement`; Task 5's `Heal`; Task 6's `CheckMove` and the reparenting half of `Move`; `Board.Children`, `Board.Roots`.
- Produces:
  - `var ErrNothingToOrder = errors.New("tasker: name a task to place after the anchor, or use --front")`
  - `func (a *App) Order(anchorRef string, movedRefs []string) ([]*task.Task, error)`
  - `func (a *App) OrderFront(refs []string) ([]*task.Task, error)`
  - `func newOrderCmd(e *env) *cobra.Command`

Both return every task they wrote, in the order they wrote it, read off the board after the last write — the same shape `SetStatus` returns.

- [ ] **Step 1: Write the failing app tests**

```go
func TestOrderGroupsTheMovedTasksAfterTheAnchor(t *testing.T) {
	// Roots a, b, c, d in that order. Order(c, [a]) leaves them b, c, a, d.
}

func TestOrderKeepsTheOrderTheTasksWereNamedIn(t *testing.T) {
	// Order(a, [d, b]) leaves a, d, b, c.
}

func TestOrderWritesOnlyTheTasksThatMoved(t *testing.T) {
	// Order(a, [c]) returns c alone, and b's and d's label history is untouched.
}

func TestOrderPullsInATaskFromAnotherParent(t *testing.T) {
	// A task under story X named with an anchor under story Y is reparented to
	// Y and placed after the anchor, in one operation — not a move and then a
	// reorder. The depth and cycle rules of CheckMove still apply, and their
	// refusals come back unchanged.
}

func TestOrderRenormalisesASiblingSetWithNoRoom(t *testing.T) {
	// Two siblings sharing one t:ord: key, as concurrent inserts produce.
	// Ordering around them rewrites every sibling, one operation each, and the
	// resulting keys are distinct and ascending. Review Focus 2.
}

func TestOrderPlacesAnUnkeyedTask(t *testing.T) {
	// A task created through gitbug.Repo.Create with no t:ord: label at all —
	// a plain `git bug` bug — as the anchor, and as a moved task. The heal
	// gives it a key first, so neither is a special case here. Review Focus 3.
}

func TestOrderFrontLeadsTheSiblings(t *testing.T) {
	// OrderFront([c, b]) over roots a, b, c, d leaves c, b, a, d.
}

func TestOrderRefusesAnAnchorWithNothingToPlace(t *testing.T) {
	// Order(a, nil) is ErrNothingToOrder and writes nothing.
}
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/app/ -run TestOrder -v`
Expected: FAIL — `a.Order undefined`

- [ ] **Step 3: Implement `Order` and `OrderFront` in `internal/app/order.go`**

Both heal, resolve every reference, and validate before writing. `Order` reparents any named task that is not already a sibling of the anchor — same validation as `CheckMove`, same single operation carrying `t:parent:`, `t:ord:` and any dropped `t:cat:` — then calls `PlaceAfter` over the anchor's sibling set and writes one `SetLabels` per returned `Placement`, swapping that task's `t:ord:` label. `OrderFront` takes its parent from the first named task and calls `PlaceFront`.

A `Placement` for a task that is also being reparented is folded into that task's single operation rather than written twice.

- [ ] **Step 4: Run them to verify they pass**

Run: `go test ./internal/app/ -run TestOrder -v`
Expected: PASS

- [ ] **Step 5: Write the failing CLI tests**

```go
func TestOrderReportsWhatItGroupedAndDrawsOneTree(t *testing.T) {
	// `order a1 a2 a3`: the "Grouping after a1: a2, a3" line, then one context
	// tree with a2 and a3 marked "<<<" and the anchor unmarked — it did not move.
}

func TestOrderFrontSaysSo(t *testing.T) {
	// `order --front a2`: a line naming the tasks moved to the front.
}

func TestOrderWithOneRefIsRefused(t *testing.T) {
	// `order a1`: exit 1, a message naming --front as the other thing it might
	// have meant.
}

func TestOrderValidatesEveryReferenceBeforeWriting(t *testing.T) {
	// `order a1 nope`: exit 1 and nothing moved.
}
```

- [ ] **Step 6: Run them to verify they fail**

Run: `go test ./internal/cli/ -run TestOrder -v`
Expected: FAIL — `unknown command "order"`

- [ ] **Step 7: Implement `newOrderCmd` in `internal/cli/order.go` and register it**

`Use: "order <anchor> <ref>...", Short: "Group siblings after an anchor"`, with a `--front` flag that takes the whole argument list as the moved set instead. `Args: cobra.MinimumNArgs(1)`. The `Long` text explains the anchor rule in one paragraph and says that a task named from another parent is moved under the anchor's parent. Register it in `newRootCmd`.

- [ ] **Step 8: Run the suite and the vet pass**

Run: `go test ./... && go vet ./...`
Expected: PASS, no vet output.

- [ ] **Step 9: Update the README's command list with `move` and `order`**

`README.md` lists the commands tasker has; add the two, in the style of the entries already there.

- [ ] **Step 10: Commit**

```bash
git add internal/app/ internal/cli/ README.md
git commit -m "feat: tasker order"
```
