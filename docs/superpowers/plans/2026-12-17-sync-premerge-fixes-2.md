# Sync pre-merge fixes, round 2: implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task by task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fix the six sync follow-ups that must land before `sync-y1` merges.

**Architecture:** `internal/gitbug/sync.go` gains a context, a partial-sync error, warnings and a
merged sent list. `internal/cli/sync.go` owns the signals and prints partial results and
warnings. `internal/cli/root.go` maps an exit-status error to its code.

**Tech Stack:** Go, the git binary, cobra.

**Spec:** docs/superpowers/specs/2026-12-17-sync-premerge-fixes-2-design.md

## Global Constraints

- Windows compatibility is required: `os.Interrupt` and `syscall.SIGTERM` only, and no shell.
- Every error starts with `tasker:` exactly once. Warnings go through `printWarning`.
- Exit statuses: 130 for SIGINT and 143 for SIGTERM, as in `internal/interrupt`.
- Run the tests with `go test ./...`. Each commit names its ticket as `alias/id` and ends with
  `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`. Commits change no ticket status.

## Review Focus

- Ctrl+C during the push's network call, then a second Ctrl+C during cleanup.
- A signal while `setTracking` holds the interrupt: the update finishes, and the sync either
  reports and exits 130, or retries.
- A PartialSyncError whose board then fails to open: the moved line uses short ids, then the
  error follows.

---

### Task 1: Error text (d1/b53029f)

**Files:** `internal/gitbug/gitnet.go` and the tests that pin the `exited N` text.

- [ ] `gitFailed` writes `tasker: git %s: exited %d`. Update every test that expects the old
  text (`git grep -n "exited 1\|exited 128" -- '*_test.go'`). `go test ./...`. Commit.

### Task 2: Two pushes merge (x7/6e3d265)

**Files:** `internal/gitbug/sync.go`, `internal/gitbug/sync_test.go`

- [ ] Test `TestSyncTwoPushesReportBoth`. In round 1 the push lands, and `duringSyncRound` moves
  tracking so the CAS is lost, as t7's test does. Before round 2, a new local task is written.
  Expect Sent with both ids, sorted.
- [ ] `push` merges `changed` into `s.sent` (union, sorted) and returns `s.sent`. Commit.

### Task 3: Landed but unrecorded (h5/83fa98e)

**Files:** `internal/gitbug/sync.go`, `internal/cli/sync.go`, and tests in both packages.

- [ ] Add `PartialSyncError{Sent SyncResult; Err error}` with `Error` and `Unwrap`.
- [ ] Test: a stale `data.lock` on the tracking ref before the first push. Sync returns a
  PartialSyncError whose Sent names the task, with the text from the spec.
- [ ] CLI test: stdout carries the moved line, stderr the error, and the exit status is 1.
- [ ] In `push`, a `setTracking` error becomes a PartialSyncError. In the CLI, `errors.As`
  prints the moved line through `reportMoved`, then returns the error. Commit.

### Task 4: Cleanup warning (l8/e626838)

**Files:** `internal/gitbug/sync.go`, `internal/cli/sync.go`, and tests.

- [ ] Add `SyncResult.Warnings`. The round's deferred cleanup appends a warning when the round
  finished without error, and returns an error otherwise.
- [ ] Test through a seam, `clearScratchHook`, that makes the final cleanup fail. Expect a
  successful result with the warning. A CLI test checks the stderr line. Commit.

### Task 5: Interrupt (l2/c98f837)

**Files:** `internal/gitbug/sync.go`, `internal/cli/sync.go`, `internal/cli/root.go`, and tests.

- [ ] Add `SyncOptions.Context` and `ErrSyncInterrupted`. Sync passes the context to each round.
  When a round fails with the context done, Sync returns `ErrSyncInterrupted`, wrapped in a
  PartialSyncError when `s.sent` is set.
- [ ] gitbug test: cancel the context in `duringSyncRound` before the push. Expect
  `ErrSyncInterrupted` and no refs left under `refs/tasker/sync/`.
- [ ] Add a CLI `exitStatusError{code int; err error}`, which `runEnv` maps to its code after
  printing the message. Sync's RunE uses `syncSignals()`, a test seam, to get a context and the
  signal received. It maps an interrupted error to status 130 or 143, and a finished sync with a
  signal received to the `interrupted after the sync finished` line.
- [ ] CLI test through the seam: a context cancelled before the sync starts gives
  `tasker: interrupted` and exit 130. Commit.

### Task 6: Tests for x6 (u4/069a703)

**Files:** `internal/cli/root.go` (seam), `internal/cli/sync_internal_test.go`

- [ ] Add the test-only seam `env.appOpen`; nil means `app.Open`.
- [ ] Add the three tests from spec §Tests for x6. Commit.
