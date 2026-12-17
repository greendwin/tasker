# Sync Pre-merge Fixes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close the six sync follow-ups on `sync-y1` before it merges.

**Architecture:** The fixes stay inside `internal/gitbug` (`gitnet.go`, `sync.go`,
`relate.go`) and `internal/cli/sync.go`. There is one task per ticket. Task 1 changes
`gitExit`'s signature first, because later tasks build on it.

**Tech Stack:** Go, the git CLI (≥ 2.29), git-bug's repository package.

**Spec:** docs/superpowers/specs/2026-12-17-sync-premerge-fixes-design.md

## Global Constraints

- Windows compatibility is required: no shell assumptions in code, and paths go through
  `filepath`.
- Every error starts with `tasker:`, exactly once.
- Name tasks `alias/id` in commit messages. No step changes a ticket's status.
- Run the suite with `go test ./...`. It must pass at the end of every task.
- Commit messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus

- A git that times out must say `timed out after`, not `signal: killed`. This is pinned
  in `TestGitNetTimesOut` (Task 1).
- A sync killed between fetch and cleanup must leave other syncs' scratch refs alone.
  This is pinned by `TestSyncLeavesOtherSyncsScratch` (Task 2).
- An accepted push whose tracking update loses a race must not print Up to date. This
  is pinned by `TestSyncSentThenTrackingRaceStillReportsSent` (Task 3).
- The mixed count wording must read the same in the moved line and the diverged message
  (Task 4).
- A board that fails to open after a sync must still show what moved (Task 5).

---

### Task 1: git failures say what happened (p0/3a3772f)

**Files:** Modify `internal/gitbug/gitnet.go`, `internal/gitbug/sync.go`,
`internal/gitbug/relate.go`. Test in `internal/gitbug/gitnet_test.go`,
`internal/gitbug/sync_test.go`.

**Interfaces:**
- Produces `gitExit(gitDir string, args ...string) (code int, stdout, stderr string, err error)`.
  `err` is set when git could not run or was killed by a signal (`ExitCode() == -1`).
  Its text is `git <args[0]>: killed by signal`.
- Produces `gitFailed(what string, code int, stderr string) error`. It returns
  `tasker: git <what> exited <code>`, followed by `: ` and the stderr with trailing
  whitespace trimmed, when the stderr is non-empty. `what` is the command and the
  arguments worth naming, for example `update-ref refs/tasker/remotes/origin/data`.
- `gitNet` keeps its signature. A failure returns an error reading
  `git <args[0]>: <reason>`, where reason is `exited <N>`, `timed out after <d>` or
  `killed by signal`.
  - `<d>` is `netTimeout` formatted by `shortDuration`, which removes trailing zero
    units: `10m0s` becomes `10m`, and `50ms` stays `50ms`.
  - Timeout means `ctx.Err() == context.DeadlineExceeded` after `Run`.
  - The `*exec.ExitError` stays wrapped (`%w`).
- Callers in `sync.go` wrap the fetch error as `tasker: git fetch <remote>: …` and the
  push error as `tasker: git push <remote>: …`. That is, the remote comes right after the
  command, and the gitNet error is not prefixed a second time.

- [ ] **Step 1: Tests (failing):**
  - `TestGitNetTimesOut`: add a check that `err.Error()` contains `timed out after 50ms`
    and does not contain `signal`.
  - `TestGitExitCodes`: add a case for `merge-base --is-ancestor <a> 0123456789012345678901234567890123456789`.
    Its code is 128 and its stderr is non-empty.
  - `TestIsAncestorUnknownCommitErrs` in `relate_test.go` (or `gitnet_test.go`):
    `isAncestor` with an unknown hash returns an error that contains `exited 128` and
    `fatal:`.
  - `TestSyncTrackingUpdateFailureNamesGitsReason` in `sync_test.go`:
    - Setup: a clone with one task, synced once. Then write a second task and create
      `<gitdir>/refs/tasker/remotes/origin/data.lock` (an empty file, made with
      `os.WriteFile` and the path built with `filepath.Join`).
    - Expect: Sync returns an error that starts with `tasker: git update-ref
      refs/tasker/remotes/origin/data exited`, contains `.lock` and contains `tasker:`
      exactly once.
    - Remove the lock in `t.Cleanup`.
  - `TestSyncUnreachableRemoteChangesNothing` (existing): add a check that the error
    contains `git fetch origin:`.
- [ ] **Step 2: Run** `go test ./internal/gitbug/ -run 'GitNet|GitExit|IsAncestor|Tracking|Unreachable'`.
  Expected: FAIL.
- [ ] **Step 3: Implement** the interfaces above, and update every `gitExit` caller
  (`relate.go` ×2, `sync.go` ×3) to use `gitFailed` for non-zero exits.
- [ ] **Step 4: Run** `go test ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `gitbug: git failures name the command, remote and git's reason (p0/3a3772f)`.

### Task 2: each sync fetches into its own scratch refs (t6/ab950bd)

**Files:** Modify `internal/gitbug/sync.go`. Test in `internal/gitbug/sync_test.go`.

**Interfaces:**
- `syncer` gains `scratch string`, the namespace without the `refs/` prefix:
  `tasker/sync/<16 lowercase hex from crypto/rand>`.
  - `Sync` sets it once, before the round loop. A `crypto/rand` failure is returned as
    `tasker: …`.
  - `scratchPrefix()` returns `"refs/" + s.scratch + "/"`.
  - `round` uses `s.scratch` where it built `scratchNS` from the remote.

- [ ] **Step 1: Tests (failing):**
  - `TestSyncLeavesOtherSyncsScratch`: before syncing, use `update-ref` to create
    `refs/tasker/sync/origin/data` and `refs/tasker/sync/other/data`, both at the local
    board's commit. These stand for another run's scratch refs, and the old path for
    origin. Sync. Both refs are still there, and exactly those two refs are under
    `refs/tasker/sync/`.
  - `TestSyncLeavesOtherRefsAlone` (existing) still passes unchanged.
- [ ] **Step 2: Run** `go test ./internal/gitbug/ -run 'Scratch|OtherRefs'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `gitbug: each sync fetches into its own scratch refs (t6/ab950bd)`.

### Task 3: a push stays reported after a lost tracking update (t7/960fbd2)

**Files:** Modify `internal/gitbug/sync.go`. Test in `internal/gitbug/sync_test.go`.

**Interfaces:**
- `syncer` gains `sent []string`, which is nil until a push is accepted.
- `push` sets `s.sent = changed` right after git accepts the push, before
  `setTracking`.
- On `relEqual`, when `s.sent != nil`, `round` returns
  `SyncResult{Remote, SyncSent, s.sent}`.

- [ ] **Step 1: Test (failing)** `TestSyncSentThenTrackingRaceStillReportsSent`:
  - Setup: remote and clone A. Write task X and sync. Then write task Y.
  - `onSyncRound`: in round 1, use `update-ref` to point `originTracking` at A's
    local board commit (the one with Y, taken with `refOf` before syncing). It differs
    from the value the round read, so the push's tracking compare-and-swap loses.
  - Expect: Sync returns `SyncSent` with `Changed == [Y]`, the remote's board equals
    A's, and `originTracking` equals A's board.
- [ ] **Step 2: Run** `go test ./internal/gitbug/ -run TrackingRace`. Expected: FAIL
  (Up to date).
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `gitbug: a sync whose push landed reports Sent after a lost tracking update (t7/960fbd2)`.

### Task 4: sync wording for unnamed changes and mixed counts (c9/2dd161e)

**Files:** Modify `internal/cli/sync.go`, `README.md`, `CHANGELOG.md` (the Unreleased
sync bullet, only if it mentions the wording). Test in
`internal/cli/sync_internal_test.go`, `internal/cli/sync_test.go`.

**Interfaces:**
- `movedLine(dir, remote, nothingNamed bool, n changedNames)`. The flag is renamed
  from `identitiesOnly`. When it is true, the line is `Sent board changes to <remote>.`
  or `Received board changes from <remote>.`
- `changedNames.summary()`, with T = len(named) + unreadable and C = categories:
  - The task part is `count(T, "task")`, then ` (N this tasker cannot read)` when
    0 < unreadable < T. When unreadable == T it is `count(T, "task") + " this tasker
    cannot read"`.
  - The category part is `count(C, "category", "categories")`.
  - Present parts are joined with ` and `. With none, the summary is `no tasks`, as
    today.

- [ ] **Step 1: Tests (failing):**
  - `TestMovedLineNothingNamed` replaces `TestMovedLineIdentityOnly`. It expects
    `Sent board changes to origin.` and `Received board changes from origin.`
  - `TestChangedNamesSummary` is table-driven over `changedNames` values:
    - `{named: [a]}` → `1 task`
    - `{named: [a], unreadable: 1, categories: 1}` → `2 tasks (1 this tasker cannot read) and 1 category`
    - `{unreadable: 2}` → `2 tasks this tasker cannot read`
    - `{categories: 2}` → `2 categories`
    - `{named: [a, b], categories: 1}` → `2 tasks and 1 category`
    - `{}` → `no tasks`
- [ ] **Step 2: Run** `go test ./internal/cli/ -run 'MovedLine|Summary'`. Expected: FAIL.
- [ ] **Step 3: Implement.** In the README, replace the "When what moved is only
  identities" paragraph with one saying that a push or fast-forward that changed no task
  or category prints `Sent board changes to origin.`
- [ ] **Step 4: Run** `go test ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `cli: sync says board changes when nothing named moved, and joins counts with and (c9/2dd161e)`.

### Task 5: sync shows what moved when the board then fails to open (x6/58b2410)

**Files:** Modify `internal/cli/sync.go`. Test in `internal/cli/sync_internal_test.go`.

**Interfaces:**
- In the moved path, when `e.open()` fails, print
  `movedLine(res.Direction, res.Remote, len(res.Changed) == 0, nameChanged(nil, res.Changed))`
  to stdout, then return the open error.
- After each sync board open closes the app (moved path and `divergedError`), set
  `e.opened = nil`.

- [ ] **Step 1: Tests (failing):**
  - `TestSyncMovedLineWhenOpenFails`:
    - Setup: build an `env` with an `onOpen` hook that records each app it is given.
      This is the pattern from `partial_internal_test.go:59`. Create a remote and a clone
      with a task (use the existing sync test helpers in package `cli`).
    - Make the open after the sync fail by pointing `env.dir` at the clone while a
      package-level open stub returns an error.
      - If no such seam exists, add `var openForSync = (*env).open` in `sync.go` and
        override it in the test.
    - Expect: stdout holds `Sent 1 task to origin: <7-char id>.`, and the error is the
      stub's error.
  - `TestSyncLeavesNoOpenedApp`: after a successful `sync` that moved the board, run
    through the internal env. `e.opened` is nil.
- [ ] **Step 2: Run** `go test ./internal/cli/ -run 'OpenFails|NoOpenedApp'`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `cli: sync prints what moved even when the board then fails to open (x6/58b2410)`.

### Task 6: remaining sync test gaps (m6/fc88e9a)

**Files:** Modify `internal/gitbug/gitnet_test.go`, `internal/gitbug/relate_test.go`,
`internal/gitbug/relate.go` (comments only), `internal/gitbug/sync_test.go`,
`internal/app/delete_test.go`, `internal/cli/sync_test.go`.

- [ ] **Step 1: Tests and cleanups:**
  - `TestGitEnvDropsLowercaseLocationVars`: `t.Setenv("git_dir", t.TempDir())`. No entry
    of `gitEnv()` has a name whose `strings.ToUpper` is `GIT_DIR`.
  - `TestDivergedSidesUnknownCommitErrs`: `divergedSides` with an unknown hash returns an
    error containing `exited 128`.
  - `TestSyncCleansScratchAfterRefusals`:
    - After a push refused by a pre-receive hook (skip on Windows), nothing is under
      `refs/tasker/sync/`.
    - After a diverged refusal, nothing is under `refs/tasker/sync/` either.
  - `TestMoveDeleteRefusedAfterSync`: after the sync, create a second task. Its
    `CheckDelete` returns nil, while the synced one is still refused.
  - `TestSyncTwoTasksPlural`: expect exactly the sorted order. That is
    `sort.Strings` over the two `alias/id` refs, which is how `nameChanged` sorts.
  - `TestSyncPushRefusedByHookKeepsGitsReason`:
    - Skip at the top when `runtime.GOOS == "windows"`.
    - Replace the nil-skip with `t.Fatal("Sync succeeded despite the refusing pre-receive hook")`.
  - Rename `hash` to `toHash` in `relate_test.go`, at every use.
  - In `relate.go`, the `case 1:` in `isAncestor` gets `// not an ancestor`. In
    `divergedSides` it gets `// no common commit: each side against the other`.
  - `TestWriteAfterSyncOrdersAfterReceivedEdits` gets a doc comment saying that Sync
    records no clocks: the next board open witnesses the received ones, and that is what
    this test guards.
- [ ] **Step 2: Run** `go test ./...`. Expected: PASS. Each new test was confirmed to
  fail first by breaking the behaviour it pins, where it pins behaviour.
- [ ] **Step 3: Commit** `test: close the sync test gaps (m6/fc88e9a)`.
