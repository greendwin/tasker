# Fixes after 0.6.1 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fix the small bugs, settle the cheap decisions and clear the short nits the
fixes-wave spec lists, so 0.6.2 can be cut after the merge.

**Architecture:** Independent, ticket-sized changes across `internal/tui`, `internal/app`,
`internal/cli`, `internal/gitbug`, `internal/editor`, tests and the setup-tasker skill.
Each task is one ticket (or a pair touching the same code) with its own test and commit.

**Tech Stack:** Go, bubbletea v2 (TUI), git-bug storage under `refs/tasker/data`.

**Spec:** `docs/superpowers/specs/2026-12-24-fixes-wave-design.md`

## Global Constraints

- Run tasker as `go run ./cmd/tasker`, never the `tasker` on PATH. Never `tasker done`.
- Tests: `go test ./...`. New tests call `t.Parallel()` unless they swap a package-level
  seam, call a `*ForTest` hook or set env (CLAUDE.md §Testing).
- A failing test first for every code ticket; run it and see it fail.
- One commit per task; the subject ends with the ticket(s) as `(alias/id)`. After the
  commit, `go run ./cmd/tasker review <id>` for those tickets.
- Status-bar copy for f8: exactly `esc again to discard`.
- Refusal wording for done/cancel (q5): "unfinished subtasks"; review keeps "open".
- No CHANGELOG edits: prepare-release writes them.

## Review Focus

1. f8: a prompt that opens prefilled (`L`, `M`'s category prompt) and is closed without
   edits closes on the first esc — "changed" means differs from the opening text, not
   non-empty. Pinned in Task 1.
2. f8: after the first esc, typing or pasting clears the pending discard, so a later
   single esc only arms again. Pinned in Task 1.
3. i8: moving a story from another category to the front of this one still writes; only
   a placement that already holds within the category is a no-op. Pinned in Task 2.
4. i8: the uncategorised group and a stub's group are categories for this rule too
   (compare `CatToWrite()`). Pinned in Task 2.
5. l3: an interrupt with no merge failure still prints only `tasker: interrupted` (the
   existing `TestSyncInterruptedExitStatus` must stay green). Checked in Task 8.

---

### Task 0: Commit the spec and the CLAUDE.md category rule

**Files:** `docs/superpowers/specs/2026-12-24-fixes-wave-design.md`, `CLAUDE.md`,
this plan.

- [ ] **Step 1:** `git add` the three files; commit `docs: fixes wave spec and plan; categories are milestones or kinds`.

---

### Task 1: f8 — a second esc discards changed text (f8/0172d2b)

**Files:**
- Modify: `internal/tui/prompt.go`, `internal/tui/inline.go`
- Test: `internal/tui/prompt_test.go`, `internal/tui/inline_test.go`

**Interfaces:**
- `prompt` gains `orig string` (set in `ask` from `p.line.String()`) and `armed bool`.
- `inlineEdit` gains `armed bool` (it already has `orig`).
- New const in `prompt.go`: `discardHint = "esc again to discard"`.

- [ ] **Step 1: Write the failing tests**
  - `TestPromptEscKeepsChangedText`: `asked(t, 40)`, send `a`, `esc` → `m.mode == modePrompt`,
    `m.msg == discardHint`; send `esc` → `modeNormal`, nothing submitted. Same for `ctrl+c`.
  - `TestPromptEscAfterTypingArmsAgain`: `a`, `esc`, `b`, `esc` → still `modePrompt`;
    `enter` submits `"ab"`.
  - `TestPromptUnchangedClosesOnFirstEsc`: an untouched prompt, and the `L` prompt opened
    prefilled and left as is, close on one `esc`.
  - `TestEditEscKeepsChangedTitle`: `e`, `x`, `esc` → `modeEdit`, row still holds the
    typed `x`; second `esc` → `modeNormal`, title unchanged, no source calls.
  - Update the existing cancel loops (`prompt_test.go` ~46, `TestEditEscCancels`) to send
    the key twice.
- [ ] **Step 2:** `go test ./internal/tui -run 'Prompt|Edit'` — new tests FAIL.
- [ ] **Step 3: Implement.** In `promptKey` and `editKey`, `esc`/`ctrl+c`: if the line
  differs from `orig` and not `armed`, set `armed` and `m.setStatus(discardHint, false)`;
  otherwise close. Every other key clears `armed`. A `gone` edit keeps single-esc. Paste
  (`tea.PasteMsg` into a prompt or edit) clears `armed` too.
- [ ] **Step 4:** `go test ./internal/tui` — PASS.
- [ ] **Step 5:** Commit `tui: a second esc discards typed text (f8/0172d2b)`.

---

### Task 2: i8 — root order judged within the category (i8/894b7ef)

**Files:**
- Modify: `internal/app/order.go`
- Test: `internal/app/order_test.go`, `internal/tui/movemode_test.go`

**Interfaces:**
- `siblingsWith(b *task.Board, parentID, cat string, moving []*task.Task) []*task.Task`:
  for `parentID == ""`, only roots whose `CatToWrite() == cat`, plus the movers.
  `Order` passes `anchor.CatToWrite()`, `OrderFront` passes `lead.CatToWrite()`.

- [ ] **Step 1: Write the failing tests**
  - `TestOrderFrontRootAlreadyFirstInItsCategoryWritesNothing`: categories one (S1) and
    two (S2), S1 earlier in board order; `OrderFront([S2])` returns `nil, nil` and the
    board tip is unchanged.
  - `TestOrderAfterAcrossAnotherCategorysRootWritesNothing`: two: X, S2; one: Y sitting
    between X and S2 in board order; `Order(X, [S2])` writes nothing.
  - `TestOrderFrontPullsAStoryFromAnotherCategory`: S3 in one, `MoveToCategory(S3, two)`
    then `OrderFront([S3])` puts S3 first in two (writes).
  - `TestOrderFrontUncategorisedGroup`: the same no-op for two uncategorised roots.
  - TUI: `TestMoveModeRootToWhereItIsSaysNothingMoved`: move S2 to "first story in two"
    → status `nothing moved`, marks kept, no write.
- [ ] **Step 2:** `go test ./internal/app ./internal/tui -run 'Order|MoveMode'` — FAIL.
- [ ] **Step 3:** Change `siblingsWith` and its two callers as in Interfaces.
- [ ] **Step 4:** `go test ./internal/app ./internal/tui ./internal/cli ./internal/mcpserver` — PASS.
- [ ] **Step 5:** Commit `app: order roots within their category; a no-op move writes nothing (i8/894b7ef)`.

---

### Task 3: s3 — move names the refs it did not try (s3/bfa7328)

**Files:** Modify `internal/cli/move.go` (`moveRun` loop); Test `internal/cli/move_test.go`.

- [ ] **Step 1:** `TestMoveOfSeveralRefsNamesTheOnesNotTried`: three refs, a reload hook
  failing the first read-back (as the existing read-back tests do); the error text ends
  with `not tried: <ref2>, <ref3>` using the refs as the user typed them.
- [ ] **Step 2:** Run it — FAIL.
- [ ] **Step 3:** On `break`, wrap `writeErr` as `fmt.Errorf("%w\nnot tried: %s", writeErr, strings.Join(rest, ", "))`, where `rest` is the remaining refs; keep `errors.Is(…, ErrReadBack)`.
- [ ] **Step 4:** `go test ./internal/cli -run Move` — PASS.
- [ ] **Step 5:** Commit `move: name the refs not tried after a failed read-back (s3/bfa7328)`.

---

### Task 4: b6 — label read-back reports only changed tasks (b6/c18b61a)

**Files:** Modify `internal/app/label.go`, `internal/cli/label.go`; Test
`internal/app/label_test.go`, `internal/cli/label_test.go`.

**Interfaces:** `SetLabels` returns `(changed bool, err error)` with `changed` true on a
read-back failure when the write changed labels: computed from `before`, `add`, `remove`
(an added label absent before, or a removed one present).

- [ ] **Step 1:** `TestSetLabelsReadBackFailureReportsTheChange` (app) and
  `TestLabelReadBackFailureHeadlinesOnlyChangedTasks` (cli: P already has `x`, Q has not;
  `label P Q --add x` with Q's read-back failing → headline for Q only, then the error).
- [ ] **Step 2:** Run — FAIL.
- [ ] **Step 3:** Implement; in `labelEach`'s read-back branch print headlines for
  `named[j]` where `changed[j]` (j < i) or j == i and `c`.
- [ ] **Step 4:** `go test ./internal/app ./internal/cli -run Label` — PASS.
- [ ] **Step 5:** Commit `label: a failed read-back names only the tasks that changed (b6/c18b61a)`.

---

### Task 5: q5 — "unfinished subtasks" for done and cancel (q5/2dc5d51)

**Files:** Modify `internal/app/status.go`, `internal/render/notice.go`,
`internal/tui/status.go` (~89), `internal/cli/status.go` (help strings for done/cancel),
`internal/mcpserver/write.go` (done/cancel descriptions), `README.md` (~436, ~481, ~500);
Tests: the files `git grep -l 'open subtasks'` lists.

**Interfaces:** `NeedsForceError` gains `To task.Status`; `Error()` says `unfinished`
unless `To` is review. `render.OpenSubtasks(b, t, open, verb, o)` keeps its signature and
words its lines by verb: `Finish`/`Cancel` → "unfinished subtasks", heading `Unfinished
subtasks:`; review keeps "open".

- [ ] **Step 1:** Update the expected strings in the tests for done/cancel to
  `has N unfinished subtasks`, `Finish its unfinished subtasks first, or use --force`,
  TUI `close N unfinished subtasks too? y/n`; review cases unchanged.
- [ ] **Step 2:** `go test ./...` — those FAIL.
- [ ] **Step 3:** Implement; set `To` where `NeedsForceError` is built.
- [ ] **Step 4:** `go test ./...` — PASS.
- [ ] **Step 5:** Commit `status: refusals over unfinished work say "unfinished subtasks" (q5/2dc5d51)`.

---

### Task 6: c4 — todo/all refused when added (c4/f0fd577)

**Files:** Modify `internal/app/label.go` (`CheckLabels`); Test `internal/app/label_test.go`,
`internal/tui/labels_test.go`, `internal/mcpserver/write_test.go`.

- [ ] **Step 1:** `TestCheckLabelsRefusesTodoAll`: adding `task.TodoScope(task.TodoAll)` →
  `errors.Is(err, task.ErrBadLabel)`, message names `todo/all` as reserved; removing it →
  nil. TUI `L` with `todo/all` shows the refusal; MCP `edit_task` labels refuses it.
- [ ] **Step 2:** Run — FAIL.
- [ ] **Step 3:** In `CheckLabels`'s add loop refuse `l == task.TodoScope(task.TodoAll)`
  with `fmt.Errorf("%w: %q is reserved: --todo=all means every scope", task.ErrBadLabel, l)`.
- [ ] **Step 4:** `go test ./internal/app ./internal/tui ./internal/mcpserver ./internal/cli` — PASS.
- [ ] **Step 5:** Commit `labels: todo/all cannot be added anywhere (c4/f0fd577)`.

---

### Task 7: l1 — reclaimed-alias notice survives a failed read-back (l1/b92ce43)

**Files:** Modify `internal/app/create.go` (read-back branch), `internal/cli/new.go`
(`createRun` read-back branch); Test `internal/cli/new_test.go`.

**Interfaces:** On a read-back failure `Creation.ReclaimedFrom` is the pre-write copy of
the reclaimed task with `Alias` cleared (it lost the alias).

- [ ] **Step 1:** `TestNewReadBackFailureStillSaysTheAliasWasReclaimed`: reuse the setup
  of `TestNewReclaimsAnAliasFromAClosedTask` plus a failing reload hook; stdout holds the
  headline and `render.Reclaimed`'s line.
- [ ] **Step 2:** Run — FAIL.
- [ ] **Step 3:** Implement both branches.
- [ ] **Step 4:** `go test ./internal/cli ./internal/app -run 'New|Create'` — PASS.
- [ ] **Step 5:** Commit `new: say the alias was reclaimed even when the read-back fails (l1/b92ce43)`.

---

### Task 8: l3 — Ctrl+C during a failed merge keeps the failed list (l3/8e306f3)

**Files:** Modify `internal/gitbug/sync.go` (`rounds`); Test
`internal/gitbug/sync_test.go`, `internal/cli/sync_internal_test.go`.

**Interfaces:** `interrupted(err error) error` in sync.go: `ErrSyncInterrupted`, or
`errors.Join(ErrSyncInterrupted, m)` when `errors.As(err, &m)` for a `*MergeFailedError`.
`rounds` returns it in both interrupt branches.

- [ ] **Step 1:** `TestInterruptedKeepsAMergeFailure` (gitbug, unit on `interrupted`);
  `TestSyncInterruptedDuringFailedMergeListsTheFailures` (cli: stub `syncBoard` to return
  `errors.Join(gitbug.ErrSyncInterrupted, &gitbug.MergeFailedError{…one failure…})`, a
  stubbed SIGINT; exit 130, stderr holds the failed task line and ends with
  `tasker: interrupted`).
- [ ] **Step 2:** Run — FAIL.
- [ ] **Step 3:** Implement `interrupted`; the Sync defer already leaves a
  `MergeFailedError` unwrapped and the CLI's `case errors.As(err, &m)` reports it.
- [ ] **Step 4:** `go test ./internal/gitbug ./internal/cli -run 'Sync|Interrupt'` — PASS,
  `TestSyncInterruptedExitStatus` included.
- [ ] **Step 5:** Commit `sync: an interrupt after a failed merge still lists the failures (l3/8e306f3)`.

---

### Task 9: r0 + m0 — warnings of a merge where nothing merged; rerun comment (r0/4345964, m0/6291c2b)

**Files:** Modify `internal/gitbug/merge.go` (`keepPartial`, the identity-write rerun);
Test `internal/gitbug/merge_test.go`.

- [ ] **Step 1:** `TestSyncMergeWhereNothingMergedKeepsTheWarnings`: like `failedMerge`
  but A adds only the corrupt task, and A's board carries an unknown top-level entry (as
  in `TestSyncMergeKeepsUnknownTopLevel`); `m.Merged.Warnings` names that entry.
- [ ] **Step 2:** Run — FAIL.
- [ ] **Step 3:** In `keepPartial`, when `scratchTip == local`, `s.add(SyncResult{Warnings: warnings})`. Add m0's comment at the identity-write rerun: writing our identity moved the board and the boards were not diverged after all, so the round starts again from the new tip.
- [ ] **Step 4:** `go test ./internal/gitbug -run Merge` — PASS.
- [ ] **Step 5:** Commit `sync: a merge that merged nothing still reports its warnings (r0/4345964, m0/6291c2b)`.

---

### Task 10: i7 — gitnet error-building nits (i7/aff7505)

**Files:** `internal/gitbug/gitnet*.go` and its tests.

- [ ] **Step 1:** Test: a git start failure (`PATH` without git, serial test) reads
  `tasker: cannot run git: …` without Go's `exec:` prefix; `netFailed` on an error that
  already starts with `tasker:` does not double it.
- [ ] **Step 2:** Run — FAIL.
- [ ] **Step 3:** Implement the three items of i7's description (deadline check via
  `errors.Is(ctx.Err(), context.DeadlineExceeded)`).
- [ ] **Step 4:** `go test ./internal/gitbug` — PASS.
- [ ] **Step 5:** Commit `gitnet: tidy error building (i7/aff7505)`.

---

### Task 11: j4 — upgrade heal wording and the no-terminal heal (j4/bcb22d1)

**Files:** Modify `internal/cli/upgrade.go`; Test `internal/cli/upgrade_test.go`.

- [ ] **Step 1:** Tests: (a) no tickets, heal fails → error has no "The import landed";
  (b) tickets present, no `--copy`/`--move`, stdin not a terminal, board missing aliases →
  aliases are saved, then the `cannot ask here` refusal.
- [ ] **Step 2:** Run — FAIL.
- [ ] **Step 3:** The no-tickets and "Nothing imported" paths call `saveAliases` directly;
  the no-terminal case returns `errors.Join(saveAliases(e), errCannotAsk)`.
- [ ] **Step 4:** `go test ./internal/cli -run Upgrade` — PASS.
- [ ] **Step 5:** Commit `upgrade: heal wording when nothing was imported; heal before refusing to ask (j4/bcb22d1)`.

---

### Task 12: ab1 + i1 — editor fallback for vim; a non-Windows vi test (ab1/c27639b, i1/6358753)

**Files:** Modify `internal/editor/editor.go` (~110); Test
`internal/editor/gitvim_windows_test.go`, `internal/editor/editor_test.go`.

- [ ] **Step 1:** Windows: `commandEnv(t, "vim")` case expecting Git's vim.exe.
  `!windows` (`editor_other_test.go`, `//go:build !windows`):
  `TestViNotFoundOffWindowsNamesVi`: `EDITOR=vi`, PATH holding only a `git` link →
  `NotFoundError{Name: "vi"}`.
- [ ] **Step 2:** Run the !windows test — it passes today (it pins behaviour); the
  Windows test fails on CI only.
- [ ] **Step 3:** `if argv[0] == "vi" || argv[0] == "vim"`.
- [ ] **Step 4:** `go test ./internal/editor`; `GOOS=windows go vet ./internal/editor`.
- [ ] **Step 5:** Commit `editor: Git for Windows' vim also for EDITOR=vim; pin the vi path off Windows (ab1/c27639b, i1/6358753)`.

---

### Task 13: w6 — a cancelled rename retry reports the cancellation (w6/373d2b7)

**Files:** Modify `internal/gitbug/boardref.go` (`move`); Test
`internal/gitbug/renamerefused_windows_test.go`.

- [ ] **Step 1:** Windows test: a refused rename (as the existing test provokes it) and a
  ctx cancelled during the retry → `errors.Is(err, context.Canceled)`.
- [ ] **Step 2:** `GOOS=windows go vet ./internal/gitbug`.
- [ ] **Step 3:** `case <-ctx.Done(): return ctx.Err()`; update the doc comment.
- [ ] **Step 4:** `go test ./internal/gitbug`.
- [ ] **Step 5:** Commit `gitbug: a cancelled rename retry returns ctx.Err() (w6/373d2b7)`.

---

### Task 14: k9 — read-back tidy-ups (k9/52424c0)

**Files:** `internal/app/heal.go`, `internal/app/app.go`, `internal/cli/cat.go`,
`internal/app/category.go`, `internal/cli/order.go`, `internal/app/order.go`.

- [ ] **Step 1:** Tests for the two behaviour items: an order whose final placement
  re-keys only neighbours then fails its read-back prints a headline; a category order
  whose write and read-back both fail names what landed.
- [ ] **Step 2:** Run — FAIL.
- [ ] **Step 3:** `writeOrder` returns the moved ids explicitly (`landedOf` stops
  inferring); `writeCategoryOrder` returns what it wrote with the error; `NewCategory`
  returns the stand-in with its error and cat.go drops its TrimSpace copies; the heal
  field comment states the conversions-vs-repairs invariant; wrap heal.go:18.
- [ ] **Step 4:** `go test ./internal/app ./internal/cli` — PASS.
- [ ] **Step 5:** Commit `read-back tidy-ups (k9/52424c0)`.

---

### Task 15: b4 + a5 + q7 — test fixes (b4/adb080a, a5/85f60e2, q7/b93d6ed)

**Files:** `internal/cli/upgrade_test.go`, `internal/testrepo/testrepo.go`,
`internal/cli/mcpinstall_test.go`, `internal/cli/mcpinstall.go` (Long help).

- [ ] **Step 1:** b4: backup-path assertions compare after `filepath.EvalSymlinks` +
  `filepath.Clean` on both sides. a5: `testrepo.New` and `NewBare` set
  `core.longpaths true`. q7: `TestMcpInstallColorPerStream` modelled on
  `TestARefusalIsPaintedForTheStreamItIsPrintedOn` — stdout plain, stderr holds
  `\x1b[93mtasker: warning:`; the Long help says a user-scope server refuses calls
  outside a repository.
- [ ] **Step 2:** `go test ./internal/cli ./internal/testrepo` — PASS.
- [ ] **Step 3:** Commit `tests: Windows-safe backup paths, long paths, per-stream mcp install colour (b4/adb080a, a5/85f60e2, q7/b93d6ed)`.

---

### Task 16: c3 — setup-tasker reads "not registered" precisely (c3/f63743c)

**Files:** `skills/setup-tasker/SKILL.md` (~125).

- [ ] **Step 1:** Replace "go by the exit code" with: not registered only when
  `claude mcp get tasker` exits non-zero and its output says `No MCP server named`; any
  other failure stops and is reported.
- [ ] **Step 2:** Read §3 as an agent would; commit `skills: setup-tasker tells "not registered" from other mcp get failures (c3/f63743c)`.

---

### Task 17: x3 — race run over cli (x3/8700fa2)

- [ ] **Step 1:** `CGO_ENABLED=1 go test -race -timeout 30m ./internal/cli`.
- [ ] **Step 2:** No race → comment on x3 with the commit tested and mark it in review.
  A race → fix it in a commit naming x3 when small; else file it under w3 and comment.

---

### Task 18: Settled without code (h6/7752fcc, a8/1f922fa, j6/0682cab)

- [ ] Comment and cancel: h6/7752fcc ("kept: the count is what an expand shows, decided
  in the fixes wave"), a8/1f922fa ("kept: one refused task at a time"), j6/0682cab
  ("accepted gap: no non-root way to fake ownership").

### Task 19: Full suite

- [ ] `go vet ./...` and `go test ./...` — all PASS.

---

## Follow-ups before merge

Spec §Follow-ups before merge. Same Global Constraints. Each ticket stays under its area
story.

### Task 20: e9 — order moves a root story into the anchor's category (e9/6860e92)

**Files:** Modify `internal/app/order.go` (`checkReparenting`, `writeOrder`); Test
`internal/app/order_test.go`, `internal/cli/order_test.go`.

**Interfaces:** `checkReparenting(moving, newParentID, newParent, cat string)`: when
`newParentID == ""` a root mover whose `CatToWrite()` differs from `cat` is reparenting.
`writeOrder`'s root path (`newParentID == ""`) removes `t:cat:<m.Cat>` when `m.Cat != ""`
and adds `t:cat:<rootCat>` when `rootCat != ""`.

- [ ] **Step 1:** `TestOrderMovesARootStoryIntoTheAnchorsCategory` (X in "two", S1 in
  "one": `Order(S1, X)` writes X with category one, placed after S1);
  `TestOrderFrontMovesARootStoryIntoTheLeadsCategory`; one into the uncategorised group
  (category dropped); CLI `order X S1` prints a moved line, not `Already after`.
- [ ] **Step 2:** Run — FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test ./internal/app ./internal/cli ./internal/tui ./internal/mcpserver -run 'Order|Move'` — PASS.
- [ ] **Step 5:** Commit `order: a root story from another category joins the anchor's (e9/6860e92)`.

### Task 21: h6 — MCP create_task names the reclaimed alias (h6/3f33f54)

**Files:** Modify `internal/mcpserver/server.go` (`Mutation`), `internal/mcpserver/write.go`
(create_task handler and description); Test `internal/mcpserver/write_test.go`.

**Interfaces:** `Mutation.Reclaimed string` with tag `json:"reclaimed,omitempty"`, set to
`taskRef(created.ReclaimedFrom)`. On a read-back error the returned error is wrapped so
its text ends with `render.Reclaimed`'s line (no colour, no trailing newline).

- [ ] **Step 1:** `TestCreateTaskReportsTheReclaimedAlias` (close a task, create one that
  takes its alias: result's `reclaimed` is the closed task's alias/id) and
  `TestCreateTaskReadBackFailureNamesTheReclaimedAlias`.
- [ ] **Step 2:** Run — FAIL.
- [ ] **Step 3:** Implement; document `reclaimed` in create_task's description only.
- [ ] **Step 4:** `go test ./internal/mcpserver` — PASS.
- [ ] **Step 5:** Commit `mcp: create_task names the alias it reclaimed (h6/3f33f54)`.

### Task 22: b2 — a landed partial merge is classified with Ctrl+C held (b2/b75d2f6)

**Files:** Modify `internal/gitbug/merge.go` (`keepPartial`); Test
`internal/gitbug/sync_test.go` (or the file holding the partial-merge tests).

**Interfaces:** after `board.move` succeeds, `defer interrupt.Hold()()` scope covers
`s.classify(context.Background(), …)`, as `setTracking` does.

- [ ] **Step 1:** A test that cancels ctx once the partial commit has landed (a seam
  after `board.move`, e.g. the existing `duringMove` hook or a new `*ForTest` one):
  Sync returns an error that `errors.As` a `*MergeFailedError` whose result is Landed.
- [ ] **Step 2:** Run — FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test ./internal/gitbug ./internal/cli -run 'Sync|Merge|Interrupt'` — PASS.
- [ ] **Step 5:** Commit `sync: a landed partial merge keeps its failed list through ctrl+c (b2/b75d2f6)`.

### Task 23: a8 — cheap tidy-ups (a8/cd9c5d5)

**Files:** as each item names. Items (one commit, or a few grouped by package):
- `internal/tui`: one helper for f8's arm/clear shared by promptKey and editKey; an armed
  ctrl+c test in the edit box; a category-rename double-esc test; an edit-mode paste test.
- `internal/task/place_test.go`: `TestPlaceFrontStillPlacesMoversGivenOutOfOrder` asserts
  the resulting key order.
- `internal/cli` move (s3): the test names refs by alias; a test for the non-read-back
  break path.
- The label fake source's `werr` passthrough gets a comment; `write.go`
  openSubtasksError comment rewrapped; the tui fixture fake uses "open" for review.
- Removing an existing `todo/all` through `SetLabels` and CLI `label --remove`, tested.
- `gitbug/merge.go` keepPartial doc sentence rewritten.
- upgrade: the refusal line comes before the heal error; drop the redundant
  `noTicketHint = true` sets after the early one.
- editor: the i1 test asserts the hint text names `vi`.
- Tests: mcp install Long help line; TestUpgradeMoveEndToEnd stops slicing on `.bundle.`;
  testrepo `removeAll` over a read-only tree.
- README: any other key between the two escs cancels the pending discard.

Left in a8: CheckCategoryName export, OpenSubtasks' verb coupling, netFailed's guard, the
50ms timer, the go env file.

- [ ] **Step 1:** New tests first; run — the behaviour ones FAIL (Join order).
- [ ] **Step 2:** Implement; `go vet ./...`, `go test ./...` — PASS.
- [ ] **Step 3:** Commit(s) ending `(a8/cd9c5d5)`; comment on a8 with what is left.

### Task 24: Full suite

- [ ] `go vet ./...` and `go test ./...` — all PASS.
