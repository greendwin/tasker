# Setup-tasker Slice 2 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `tasker start` also starts every pending ancestor, read-back headlines say what each write actually did, and `tasker tui --help` is pinned as the way `/setup-tasker` tells tasker apart from mcp-tasker.

**Architecture:** The start rule is one extra step in `app.planStatuses`, so the CLI, the MCP `start_task` tool and the TUI (through `cli.tuiSource`) all get it from `SetStatuses`. The headline fix is CLI-only (`printAlsoWritten`, and the two `printPulledBack` calls in `order.go`). e4 needs no product code: a CLI test keeps `tui --help` working outside a repository.

**Tech Stack:** Go, cobra, the repo's `testrepo` fixtures.

**Spec:** docs/superpowers/specs/2026-12-19-setup-tasker-design.md (§Slice 2 — tasker changes the workflow needs; decisions in §Left to the builder)

## Global Constraints

- Ancestors in review or done are left to the existing pull-back rule; only **pending** ancestors are raised, and only by `start` (target in-progress). `review`, `done`, `cancel`, `reset`, placement (`add`, `move`, `order`) and `Heal` are unchanged.
- A stub (a task written by a newer tasker) is never written: the raise walks `Board.PullChain`, which stops before the first stub.
- `--version` output stays `tasker <version>`.
- Commit subjects name the ticket as `alias/id`. No plan step changes a ticket's status.
- Run the suite with `go test ./...`.

## Review Focus

1. Two named tasks sharing pending ancestors (`start a b`, both under story S): S is written once, and the command is one board commit.
2. A mixed chain (story S pending, parent P done, leaf L done; `start L`): P is pulled back to in-progress *and* S is raised. Neither rule hides the other.
3. Naming a task and its pending ancestor together (`start S L`): S is written once, as a named task, and the summary does not also list it under "also started".
4. A pending ancestor above a stub: the raise stops at the stub and never writes past it.
5. A read-back failure after a start that raised ancestors: the headline says "started", never "pulled back".

---

### Task 1: Read-back headlines name what the write did (i1/cd69e41)

When the board can't be read back, headlines replace the tree. Today `printAlsoWritten` (`internal/cli/status.go`) calls every written ancestor of a named task "pulled back", and `order.go` passes re-keyed siblings to `printPulledBack`. After this task, a task is headlined "pulled back" only when its write lowered its status, a task raised or forced gets the verb's own action, and siblings that were only re-keyed get no headline.

**Files:**
- Modify: `internal/cli/status.go` (`printAlsoWritten`)
- Modify: `internal/cli/order.go` (the two read-back branches calling `printPulledBack(e, notIn(written, ids), o)`, at about lines 123 and 319)
- Test: `internal/cli/partial_internal_test.go`

**Interfaces:**
- Produces: `func notChildrenOf(ts []*task.Task, parentID string) []*task.Task` in `internal/cli/order.go`. It returns `ts` without the tasks whose `ParentID == parentID`. Task 2's read-back test relies on `printAlsoWritten`'s new rule.

- [ ] **Step 1: Write the failing tests** in `internal/cli/partial_internal_test.go`, using the existing `seedApp`, `mustCreate`, `testEnv`, `failReload`, `runStatus`, `verbNamed`, `runOrder` helpers:

```go
// A --force close carries a subtask along; when the read-back fails its
// headline says it was finished, not pulled back (i1).
func TestStatusReadBackFailureHeadlinesAForcedTaskWithTheVerb(t *testing.T) {
	// seed: X root, S under X, Y under S (all pending)
	// run: runStatus(e, verbNamed(t, "done"), []string{X.ID, Y.ID}, true, false) with failReload
	// want: errors.Is(err, app.ErrReadBack)
	// want: out contains "Task "+render.Ref(S)+" finished"
	// want: out does not contain render.Ref(S)+" pulled back"
}

// Ordering under a parent re-keys siblings that were not named; when the
// read-back fails they get no headline (i1).
func TestOrderReadBackFailureLeavesReKeyedSiblingsOut(t *testing.T) {
	// seed: P root with children c1, c2, c3 (pending)
	// run: runOrder(e, []string{c3.ID, c1.ID}, false) with failReload  // c1 after c3; c2 may be re-keyed
	// want: errors.Is(err, app.ErrReadBack)
	// want: out contains no "pulled back" at all
}
```

For the order test, pick refs that make `task.Placement` re-key a sibling that wasn't named: check with a quick `t.Log(written)` while writing the test, then remove the log. If no three-child order re-keys a sibling, use the smallest fixture that does.

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/cli -run 'TestStatusReadBackFailureHeadlinesAForcedTaskWithTheVerb|TestOrderReadBackFailureLeavesReKeyedSiblingsOut' -v`
Expected: FAIL. The forced task and the sibling are headlined "pulled back".

- [ ] **Step 3: Implement**

- `printAlsoWritten`: drop the `above` map. For each written task that wasn't named, with `prior := b.Tasks[t.ID]`: the action is `"pulled back"` when `prior != nil && t.Status.Rank() < prior.Status.Rank()`, otherwise `v.action(prior.Status)` (when `prior == nil`, use `v.changed`). Update its doc comment: headlines name what the write did.
- `order.go`: in both read-back branches, replace `notIn(written, ids)` with `notChildrenOf(notIn(written, ids), <destination parent id>)`. The destination is `anchor.ParentID` in the grouping branch and `lead.ParentID` in the front branch. Pulled-back ancestors are the destination parent and the tasks above it, so they're never its children. Siblings that were only re-keyed always are.

- [ ] **Step 4: Run the CLI tests**

Run: `go test ./internal/cli`
Expected: PASS. This includes the existing `TestStatusReadBackFailureReportsThePulledBackStory` and the order test that expects "Task <story> pulled back".

- [ ] **Step 5: Commit**

```bash
git add internal/cli/status.go internal/cli/order.go internal/cli/partial_internal_test.go
git commit -m "cli: read-back headlines name what the write did; re-keyed siblings get none (i1/cd69e41)"
```

### Task 2: start raises pending ancestors (v3/af73955)

**Files:**
- Modify: `internal/app/status.go` (`planStatuses`, and the `SetStatuses` doc comment)
- Test: `internal/app/status_test.go`, `internal/app/statuses_test.go`, `internal/app/unreadable_test.go`
- Test: `internal/cli/status_test.go`, `internal/cli/partial_internal_test.go`, `internal/cli/tuisource_test.go`
- Test: `internal/mcpserver/write_test.go`
- Modify: `README.md` (the status-rule paragraph under "## Five statuses", starting "tasker never closes a parent…")

**Interfaces:**
- Consumes: Task 1's `printAlsoWritten` rule (a raised ancestor's headline is `v.action(prior)`, which gives "started").
- Produces: no new API. `SetStatuses(refs, task.StatusInProgress, force)` now also returns raised ancestors among the written tasks, ordered deepest first after the targets.

- [ ] **Step 1: Update the two app tests that encode the old rule**

- `TestReopeningStopsAtTheFirstAncestorThatIsAlreadyOpen` (`status_test.go`): the closed chain still stops at the open `branch`, but the pending `story` is now raised. Want `got == []string{branch, sub, story}`, and `story` in-progress. `other` stays pending. Rename it `TestReopeningStopsAtTheFirstOpenAncestorAndRaisesAPendingStory`, and rewrite the comment's last sentence to describe the new rule.
- `TestSetStatusesDeduplicatesAndSkipsNoOps` (`statuses_test.go`): want `[]string{first, parent, story}` (seedTree's chain, written deepest first). `WriteCount(first)` stays 2.

- [ ] **Step 2: Write the new failing app tests** in `internal/app/status_test.go`:

```go
// v3: start raises every pending ancestor up to the root, deepest first,
// after the task itself; a done sibling and the parent's siblings are untouched.
func TestStartRaisesPendingAncestors(t *testing.T) {
	// seedTree: story > parent > first, second (all pending)
	// got := setStatus(t, dir, first, task.StatusInProgress, false)
	// want got == []string{first, parent, story}; all three in-progress; second pending
}

// Two started tasks sharing ancestors write each ancestor once, in one commit.
func TestStartingSiblingsRaisesTheirAncestorsOnce(t *testing.T) {
	// seedTree; setStatuses(t, dir, []string{first, second}, InProgress, false)
	// want: written ids are first, second, parent, story — each exactly once
	// want: testrepo.WriteCount(t, dir, story) == 2 (creation + one start)
}

// A mixed chain: the done parent is pulled back and the pending story above it
// is raised, by the one command.
func TestStartUnderADoneParentBelowAPendingStory(t *testing.T) {
	// seedTree; setStatus(parent, Done, true)   // parent and first, second done; story pending
	// setStatus(first, InProgress, false)
	// want story, parent, first all in-progress; second done
}

// A named ancestor counts as named, not raised: it is written once.
func TestStartNamingAPendingAncestorWritesItOnce(t *testing.T) {
	// seedTree; setStatuses([]string{story, first}, InProgress, false)
	// want story, parent, first in-progress; each id once in the result
}

// review, done and cancel do not raise a pending ancestor.
func TestOnlyStartRaisesPendingAncestors(t *testing.T) {
	// for each of InReview, Done, Cancelled on a fresh seedTree: set first to it
	// want story and parent still pending
}
```

And in `internal/app/unreadable_test.go`:

```go
// The raise stops at a stub: start L under K under stub P raises K and
// leaves P's folder byte for byte.
func TestStartRaiseStopsAtAStub(t *testing.T) {
	// dir, p, k, l := stubFixture(t); before := testrepo.BoardFolder(t, dir, p)
	// a.SetStatuses([]string{l}, InProgress, false) → no error
	// want K in-progress; BoardFolder(p) == before
}
```

- [ ] **Step 3: Run them to verify they fail**

Run: `go test ./internal/app -run 'Raise|Raising|Reopening|Deduplicates|PendingStory|OnlyStart' -v`
Expected: FAIL. The ancestors stay pending.

- [ ] **Step 4: Implement the rule in `planStatuses`** (`internal/app/status.go`)

After `back = append(back, a.pullBacks(lowered, after)...)` and before the force judge: when `s == task.StatusInProgress`, walk `a.board.PullChain(c.task.ID)` for each target `c`. Every ancestor whose status after the command (`after[id]` if set, else the board's) is pending is set to in-progress in `after` and appended to `ahead` as `change{task: anc, to: task.StatusInProgress}`. Keep walking past non-pending ancestors, because a pending story can sit above an in-progress parent. The existing deepest-first sort of `ahead` puts raised ancestors after the targets. Extend the doc comments on `SetStatuses` ("Nothing moves a parent ahead…") and `planStatuses` to state the one exception: start raises pending ancestors.

- [ ] **Step 5: Run the app tests**

Run: `go test ./internal/app`
Expected: PASS

- [ ] **Step 6: Add the CLI, TUI-source and MCP tests**

- `internal/cli/status_test.go`, `TestStartRaisesAPendingStoryAndSaysSo`: on `seedCommandTree`, `mustRun(t, dir, "start", first)`. The story and parent rows are marked `<<<`, and both are in-progress on the board. The board commit's body (`git log -1 --format=%b refs/tasker/data`, run in `dir`) contains `"also started: "+render.TaskLine(story)` and the same for the parent. `render.Summary` writes the `Also` groups into the body, not the subject.
- `internal/cli/partial_internal_test.go`, `TestStatusReadBackFailureHeadlinesARaisedAncestorAsStarted`: a pending story with a pending child, `failReload`, run `start child`. The output contains `"Task "+render.Ref(story)+" started"` and no "pulled back".
- `internal/cli/tuisource_test.go`, `TestTUISourceStartRaisesPendingAncestors`: through `tuiSource{a}.SetStatuses([]string{child.ID}, task.StatusInProgress, false)`, the returned tasks include the story, and `s.Board()` shows it in-progress.
- `internal/mcpserver/write_test.go`, `TestStartReportsRaisedAncestors`: seed parent > kid, call `start_task` on kid. The mutation's `Affected` is `[]string{ref(parent)}`, the board shows parent in-progress, and there is one commit.

- [ ] **Step 7: Run them**

Run: `go test ./internal/cli ./internal/mcpserver`
Expected: PASS without further product changes (all paths go through `SetStatuses`). If one fails, fix the path's reporting, not the rule.

- [ ] **Step 8: README**

In the "## Five statuses" paragraph, after "tasker never closes a parent or moves it into review for you: close it, or review it, yourself.", add a sentence along these lines: "Starting a task starts every pending task above it too, so a story is never left pending above work in progress; `review`, `done` and the other commands leave pending parents as they are."

- [ ] **Step 9: Run the suite and commit**

Run: `go test ./...`
Expected: PASS

```bash
git add internal/app internal/cli internal/mcpserver README.md
git commit -m "app: start raises pending ancestors, in the CLI, MCP and TUI (v3/af73955)"
```

### Task 3: pin `tui --help` as the mcp-tasker probe (e4/a69218e)

`/setup-tasker` tells tasker apart from mcp-tasker by running `tasker tui --help`. Every Go tasker since 0.2 exits 0 on it, and mcp-tasker exits 1 with "No such command". This task keeps that true: the probe must work without a repository, because the skill runs it before anything is set up.

**Files:**
- Test: `internal/cli/root_test.go`
- Modify: `internal/cli/tui.go` only if the test fails (e.g. the command opens the repository before cobra handles `--help`)

**Interfaces:**
- Produces: the contract "`tasker tui --help` exits 0 and prints help, in any directory". Slice 4's setup-tasker skill relies on it.

- [ ] **Step 1: Write the test**

```go
// e4: /setup-tasker tells tasker from mcp-tasker (which also prints
// "tasker <version>") by `tasker tui --help`: tasker exits 0 anywhere,
// mcp-tasker has no tui command. Keep this passing outside a repository.
func TestTUIHelpExitsZeroOutsideARepository(t *testing.T) {
	dir := t.TempDir() // not a git repository
	var out, errOut bytes.Buffer
	if code := cli.Run([]string{"tui", "--help"}, &out, &errOut, dir); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "tui") {
		t.Errorf("no help text:\n%s", out.String())
	}
}
```

- [ ] **Step 2: Run it**

Run: `go test ./internal/cli -run TestTUIHelpExitsZeroOutsideARepository -v`
Expected: PASS. If it fails, make `tui` print help before opening the repository, then rerun.

- [ ] **Step 3: Commit**

```bash
git add internal/cli/root_test.go
git commit -m "test: pin tui --help outside a repository as the mcp-tasker probe (e4/a69218e)"
```
