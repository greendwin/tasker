# Pre-release wave Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fix the real issues a 0.4.0 user meets after updating (Ctrl+C during a write,
upgrade error texts, 40-hex refs) and close the easy fixes, before the next release.

**Architecture:** A new leaf package `internal/interrupt` holds SIGINT/SIGTERM while a
write runs; gitbug takes the hold around every board ref move and every Repo write. The
upgrade fixes stay inside `internal/gitbug` (upgrade.go, convert.go) and its CLI printer.
The rest are independent small changes grouped by area.

**Tech Stack:** Go, cobra, bubbletea TUI, git-bug v0.12.0.

**Spec:** `docs/superpowers/specs/2026-12-10-pre-release-wave-design.md`

## Global Constraints

- Suite: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`.
- Error values start with `tasker: `.
- Builds and behaves on Windows too: no `syscall.Kill`, no unix-only signals in non-test
  code; `os.Interrupt` and `syscall.SIGTERM` only.
- Interrupted exit statuses: 130 for SIGINT, 143 for SIGTERM.
- Never hold a signal while tasker waits for the user ($EDITOR, a prompt).
- Name tasks as `alias/id` in commit messages; commit steps never change a ticket's status.
- Doc lines wrap at the file's own width (board storage spec: 93 columns).

## Review Focus

1. Ctrl+C while `tasker edit` has the editor open: tasker still ends at once, as before
   (the edit's writes come after the editor) — Task 1 test `TestNoHoldOutsideWrites`.
2. Two Ctrl+C during one write: the second ends the process at once — Task 1 test
   `TestSecondSignalExitsAtOnce`.
3. A hold taken inside a hold (a Repo write whose board ref move holds again): one exit,
   at the outer release — Task 1 test `TestNestedHoldExitsAtOuterRelease`.
4. An upgrade with both a 64-hex and a 40-hex old ref: the 64-hex one is converted, the
   40-hex one named and left — Task 2 test `TestUpgradeNamesOutdatedRefs`.
5. A history mixing a PGP-signed and an SSH-signed commit: one `SignedError` naming both
   entities, nothing written — Task 2 test `TestConvertRefusesSSHSignature`.

---

### Task 1: Hold interrupts during writes (q7/f6ddc3b)

**Files:**
- Create: `internal/interrupt/interrupt.go`, `internal/interrupt/interrupt_test.go`
- Modify: `internal/gitbug/boardref.go` (`move`), `internal/gitbug/write.go` (Create,
  SetLabels, SetClosed, SetTitle, SetDescription), `internal/gitbug/delete.go` (Remove),
  `internal/gitbug/identity.go` (the branch that creates the identity)
- Test: `internal/gitbug/write_test.go`

**Interfaces:**
- Produces: `func interrupt.Hold() (release func())` — while any hold is open, SIGINT and
  SIGTERM are caught instead of ending the process. When the last open hold is released
  and a signal arrived meanwhile, the process exits with 130 (SIGINT) or 143 (SIGTERM).
  A second signal during a hold exits at once with the first signal's status. Holds nest
  (a counter under a mutex); `release` is idempotent.
- Produces: `func interrupt.Held() bool` — whether a hold is open (for tests).
- Test seams in `interrupt`: `var notify = signal.Notify`, `var stop = signal.Stop`,
  `var exit = os.Exit`.
- Test seam in gitbug: `var duringMove func()` — called inside `boardRef.move` while held.

- [ ] **Step 1: Write the failing tests** in `internal/interrupt/interrupt_test.go`, each
  replacing `notify` to capture the channel and `exit` to record the status:
  - `TestHoldExitsAfterReleaseWhenSignalled`: Hold, send `os.Interrupt`, `exit` not called;
    release → `exit(130)` once.
  - `TestHoldExitsWith143OnSIGTERM`: as above with `syscall.SIGTERM` → `exit(143)`.
  - `TestReleaseWithoutSignalDoesNotExit`: Hold, release → `exit` never called, `stop`
    called, `Held()` false.
  - `TestSecondSignalExitsAtOnce`: Hold, send two `os.Interrupt` → `exit(130)` before
    release.
  - `TestNestedHoldExitsAtOuterRelease`: Hold, Hold, signal, inner release → no exit;
    outer release → `exit(130)`.
  - `TestNoHoldOutsideWrites`: with no hold open, `notify` was never called (the default
    signal behaviour is untouched).
- [ ] **Step 2: Run** `go test ./internal/interrupt` — Expected: FAIL (package missing).
- [ ] **Step 3: Implement `internal/interrupt`.** One package-level state: open-hold
  count, the channel, the first signal seen. A goroutine started by the first Hold reads
  the channel; the second signal calls `exit` directly.
- [ ] **Step 4: Run** `go test ./internal/interrupt` — Expected: PASS.
- [ ] **Step 5: Write the failing gitbug test** `TestBoardWriteHoldsInterrupts` (board
  storage only, `requireBoard`): set `duringMove` to record `interrupt.Held()`; run a
  `Create` and a scope `Begin`/`End` that squashes → every recorded value is true, and
  `interrupt.Held()` is false afterwards.
- [ ] **Step 6: Run** `TASKER_TEST_STORAGE=board go test ./internal/gitbug -run HoldsInterrupts`
  — Expected: FAIL.
- [ ] **Step 7: Implement**: `boardRef.move` takes `defer interrupt.Hold()()` around
  `UpdateRef` and calls `duringMove` when set; each listed Repo write method takes the hold
  for its whole body (this covers the old storage's ref locks). The upgrade's in-process
  ref moves go through `boardRef.move` already; its `git update-ref` subprocess cleans
  its own lock on SIGINT, so it needs nothing.
- [ ] **Step 8: Run** the suite under both storages — Expected: PASS.
- [ ] **Step 9: Commit**
  `git commit -m "interrupt, gitbug: hold Ctrl+C while a write runs (q7/f6ddc3b)"`

### Task 2: Upgrade texts and leftovers (p6/899daae, t2/e400c49, e8/b883ba0, y5/0fdb403, x5/bf432fe, b2/a53b79f)

**Files:**
- Modify: `internal/gitbug/upgrade.go` (merge step, `backupOldRefs`, `UpgradeResult`,
  old-ref listing), `internal/gitbug/convert.go` (`walkOld`, `convert`, `SignedError`),
  `internal/cli/upgrade.go` (`printUpgrade`),
  `docs/superpowers/plans/done/2026-12-09-board-storage-s4.md`
- Test: `internal/gitbug/upgrade_test.go`, `internal/gitbug/convert_test.go`,
  `internal/cli/upgrade_test.go`, `internal/cli/delete_test.go`

**Interfaces:**
- Produces: `UpgradeResult.Outdated []string` — full names of the old refs in git-bug's
  outdated 40-hex id format (`refs/bugs/<40-hex>`, `refs/identities/<40-hex>`, and their
  `refs/remotes/<r>/…` forms), sorted; set on `Upgraded` and `Finished`.
- Produces: `SignedError.IDs` entries as `<namespace>/<id>` (e.g. `bugs/1a2b…`), so a bug
  and an identity with the same key stay two entries.
- Produces: `func commitSigned(gitDir string, h repository.Hash) (bool, error)` in
  convert.go — reads `git cat-file commit <h>` and reports whether its header (the lines
  before the first blank line) has a `gpgsig` or `gpgsig-sha256` line.

- [ ] **Step 1: Write the failing tests**:
  - `TestUpgradeNamesTheUnreadableOwnIdentity` (p6): old refs with a remote's tracking refs,
    `git-bug.identity` naming an identity whose ref is damaged → error contains the
    identity id, `git config --unset git-bug.identity` and `tasker upgrade`; no board, no
    staging ref, old refs untouched.
  - `TestConvertRefusesSSHSignature` (t2): one entity whose commit carries an SSH
    `gpgsig` header (written with `git hash-object -t commit -w`) and one PGP-signed →
    `errors.As(err, &*SignedError)`, `IDs` names both, nothing written.
  - `TestSignedErrorKeepsNamespaces` (x5): a bug and an identity sharing a key, both
    signed → two entries.
  - `TestUpgradeNamesOutdatedRefs` (e8): a 64-hex and a 40-hex `refs/bugs` ref →
    `res.Outdated == []string{"refs/bugs/<40-hex>"}`, the 40-hex ref still exists, the
    64-hex task is on the board. CLI test `TestUpgradePrintsOutdatedRefs`: output ends
    with `Left as they are (git-bug's outdated id format): refs/bugs/<40-hex>`.
  - `TestBackupRemovesStaleTemporaries` (y5): a `backup-20260101-000000-123.tmp` in
    `<gitdir>/tasker/` → gone after the backup step; existing `*.bundle` files untouched.
  - x5's remaining items: `TestBackupLeavesOnlyWholeBundles` fails the bundle step between
    create and rename through a new seam `var bundleHook func(tmpPath string) error`
    (called after `git bundle create`, before the rename) → no `backup-*.bundle` and no
    `.tmp` left; `TestConvertIsDeterministic` also converts one repo twice with different
    starting `nodes` maps and compares trees; the signed-commit convert test writes its
    commit with `git hash-object -t commit -w`, not through `ref.objects`.
- [ ] **Step 2: Run** `go test ./internal/gitbug ./internal/cli -run 'Upgrade|Convert|Signed|Backup'`
  — Expected: FAIL.
- [ ] **Step 3: Implement**:
  - p6: before `MergeAll`, when `git-bug.identity` is set, resolve it through the old
    cache; on failure return
    `tasker: cannot read your git-bug identity <id> (git-bug.identity), which merging the
    remotes' tasks needs: repair it, or run git config --unset git-bug.identity and tasker
    upgrade again`. Exact wording is the builder's; the id, the config key and both ways
    out must be in it.
  - t2: in `walkOld`, when `ReadCommit` fails, ask `commitSigned`; signed → mark the entity
    signed and stop walking it (no error); not signed → the read error as today. Thread
    `gitDir` into `convert`/`walkOld`. Update the doc comment that says SSH comes out as a
    read error.
  - x5: `SignedError.IDs` as `<ns>/<key>`; adjust its `Error()` text.
  - e8: list outdated refs with the same `for-each-ref` as `oldRefsNow` (a name that
    `isOldRef` rejects but whose last part is 40 hex digits under `bugs/` or
    `identities/`); `printUpgrade` prints the line above when `Outdated` is not empty.
  - y5: `backupOldRefs` removes `backup-*.tmp` in the folder before `CreateTemp`.
  - x5: drop the one-element loop in `internal/cli/delete_test.go`.
  - b2: under Task 5 of the S4 plan add one line: "The code added a fourth state,
    `Finished` (an earlier run had deleted the old refs); the stop-at-delete row expects
    it, not `AlreadyOnBoard`."
- [ ] **Step 4: Run** the suite under both storages — Expected: PASS.
- [ ] **Step 5: Commit**
  `git commit -m "gitbug, cli: upgrade names the identity, refuses any signature, lists outdated refs (p6/899daae, t2/e400c49, e8/b883ba0, y5/0fdb403, x5/bf432fe, b2/a53b79f)"`

### Task 3: Read-back reporting follow-ups (b4/5b7443a, s9/2da01a5, f8/0e321c7, k8/67bd07a)

**Files:**
- Modify: `internal/task` (new `ErrReadBack` home), `internal/app/app.go:107-130`,
  `internal/app/category.go` (`OrderCategories`), `internal/tui/status.go:66`,
  `internal/cli/{cat,edit,order,new}.go`, the files f8 lists
- Test: `internal/app/category_test.go`, `internal/cli/cat_test.go`,
  `internal/cli/edit_test.go`, and the files k8 lists

**Interfaces:**
- Produces: `task.ErrReadBack` (same text as today); `app.ErrReadBack` stays as
  `var ErrReadBack = task.ErrReadBack`, so cli code is unchanged; `internal/tui` imports
  `task`, not `app`, for it.

- [ ] **Step 1: Write the failing tests**:
  - `TestOrderCategoriesJoinsWriteAndReloadErrors`: write and reload both fail →
    `errors.Is(err, writeErr)` and `errors.Is(err, ErrReadBack)`.
  - `TestCatCommandsHeadlineOnFailedReadBack` (table: `cat new`, `cat rename`, `cat rm`,
    category `order`) and `TestEditHeadlinesOnFailedReadBack`: reload fails after the
    write → stdout holds the command's usual headline, no tree; the error is printed.
  - `TestTUIDoesNotImportApp`: `go list -deps ./internal/tui` has no
    `internal/app` (follow the shape of `isolation_test.go`).
  - k8's items, each as its ticket lists them.
- [ ] **Step 2: Run** `go test ./internal/app ./internal/cli ./internal/tui` — Expected: FAIL.
- [ ] **Step 3: Implement** b4 (`errors.Join` in `OrderCategories`; the headline on a
  failed read-back, as status and move already do), s9, and f8's items as listed. f8's
  "Heal reads Snapshots() a second time" and the stub-phrase item are refactors with no
  new test; the suite pins them.
- [ ] **Step 4: Run** the suite under both storages — Expected: PASS.
- [ ] **Step 5: Commit**
  `git commit -m "app, cli, tui: read-back follow-ups: category and edit headlines, ErrReadBack in task (b4/5b7443a, s9/2da01a5, f8/0e321c7, k8/67bd07a)"`

### Task 4: Small fixes and docs (k2/9ade304, q6/dad4b31, y4/1550861, w4/ee5840d)

**Files:**
- Modify: `internal/gitbug/open_test.go` (`gitOut`), `internal/tui/command_test.go`,
  `internal/cli/delete_internal_test.go`, `internal/gitbug/config.go` (`loadConfig`),
  `docs/superpowers/specs/2026-12-04-board-storage-design.md`, `CLAUDE.md`,
  `internal/cli/root.go:176`, `README.md:116`
- Test: `internal/cli/root_test.go` (help text golden, if one exists)

- [ ] **Step 1: Tighten the tests (q6)**: `TestErrorWinsOverWarning` requires the status
  to equal `boom`; `TestMoveDeleteFailedStoryIsDrawn` requires that the surviving child
  of Story B is not headlined as deleted. Run them — Expected: PASS (they pin today's
  behaviour; a FAIL is a real bug to report, not to paper over).
- [ ] **Step 2: k2**: `gitOut` returns `strings.TrimSpace(gitRaw(t, dir, args...))`.
- [ ] **Step 3: y4**: check every `loadConfig` caller (`git grep -n "loadConfig("`); all
  pass an absolute dir → drop its `filepath.Abs` and say so in its doc comment;
  otherwise keep it and comment which caller needs it.
- [ ] **Step 4: Docs**:
  - `CLAUDE.md`: "this repository's tasker board (`refs/tasker/data`)".
  - Help (`root.go:176`) and README (`:116`): tasks live under `refs/bugs`, or with
    `tasker.storage=board` in the one ref `refs/tasker/data`. Update the help golden.
  - w4: rewrap the board storage spec's prose lines past 93 columns (lines 3, 6, 23, 24,
    26, 290-308, 341, 414, 427 as of the ticket; recount); tables and the tree stay.
- [ ] **Step 5: Run** the suite under both storages — Expected: PASS.
- [ ] **Step 6: Commit**
  `git commit -m "small fixes: gitOut, tighter tests, loadConfig, help and docs name the board (k2/9ade304, q6/dad4b31, y4/1550861, w4/ee5840d)"`
