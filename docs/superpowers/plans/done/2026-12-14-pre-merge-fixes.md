# Pre-merge fixes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Before `pre-release-wave` merges, stop the interrupt hold from killing the TUI mid-update (a2), name 40-hex refs in every upgrade result (i3), tidy the interrupt test hooks (e2) and the upgrade's edge cases (x4).

**Architecture:** `internal/interrupt` gains a caller-exits mode that `runTUI` switches on for the TUI's lifetime: a held signal then ends the hold silently and bubbletea, which got the same signal, quits after the running Update and restores the terminal. The upgrade fills `Outdated` on every state; `printUpgrade` already prints it after any state.

**Tech Stack:** Go, bubbletea v2.2.0, git-bug v0.12.0.

**Spec:** `docs/superpowers/specs/2026-12-14-pre-merge-fixes-design.md`

## Global Constraints

- Windows: only `os.Interrupt` and `syscall.SIGTERM`; `GOOS=windows go vet ./...` stays clean.
- Suite: `go test ./... && TASKER_TEST_STORAGE=board go test ./...` green after every task.
- Error values start with `tasker: `.
- Commits name tickets as alias/id; no step changes a ticket's status (no `tasker` writes at all).
- Searches with `git grep`, not shell `grep`.
- Commit messages end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus

1. The caller-exits mode left on after `runTUI` returns (error, panic): every later hold in the process would swallow signals. Restore with `defer`; Task 2's CLI test checks a hold after `Run` exits 130 again.
2. A second signal during a hung TUI write must still end the process ("tasker: interrupted", 130/143). Task 2 tests it.
3. `outdatedRefs` failing on NothingToUpgrade/AlreadyOnBoard must not turn those results into errors: ignore the error, as Finished does.
4. The lock-file cleanup must match only `backup-*.tmp.lock`; a `.bundle` or unrelated file stays. Task 4's test keeps a bundle beside it.
5. p6 with `ErrMultipleIdentitiesSet` must not say "cannot read"; with no id read, no double space before `(git-bug.identity)`. Task 4 tests both through a pure helper.

---

### Task 1: Interrupt test hooks (e2/717b908)

**Files:**
- Modify: `internal/interrupt/testhook.go`
- Modify: `internal/interrupt/interrupt_test.go:209-221`

**Interfaces:**
- Produces: `FakeForTest(exitFn func(int)) (send func(os.Signal), restore func())`, same signature; now also swaps `stderr` to `io.Discard`, and `restore` panics with `"interrupt: a hold is still open at restore"` when `Held()`; it restores all seams before panicking.

- [ ] **Step 1: Write the failing test** in `internal/interrupt/interrupt_test.go`:

```go
func TestFakeForTestRestorePanicsOnAnOpenHold(t *testing.T) {
	_, restore := FakeForTest(func(int) {})
	release := Hold()
	defer func() {
		if recover() == nil {
			t.Error("restore did not panic with a hold open")
		}
		release() // fakes are restored; notify/stop are real again, stop on a fresh hold is harmless
	}()
	restore()
}

func TestFakeForTestSilencesTheNotice(t *testing.T) {
	var buf bytes.Buffer
	old := stderr
	stderr = &buf
	defer func() { stderr = old }()
	send, restore := FakeForTest(func(int) {})
	release := Hold()
	send(os.Interrupt)
	release()
	restore()
	if buf.Len() != 0 {
		t.Errorf("notice reached the real stderr: %q", buf.String())
	}
	if stderr != &buf {
		t.Error("restore did not put stderr back")
	}
}
```

Note for the first test: `release()` after the restored seams calls the real `signal.Stop` on the session's channel, which is fine since it was never registered.

- [ ] **Step 2:** `go test ./internal/interrupt/ -run FakeForTest` → both FAIL (no panic; notice in buf).
- [ ] **Step 3:** In `FakeForTest`, save and swap `stderr` (to `io.Discard`); `restore` restores `notify, stop, exit, took, stderr`, then panics if `Held()`. Doc gains: the seams are package state, so tests using `FakeForTest` (or the package's own fakes) must not run in parallel; restore panics on a leaked hold.
- [ ] **Step 4:** Rename `TestNoHoldOutsideWrites` → `TestHoldRegistersAndStopsOnce`, keeping only `Hold()()` and the `notified == 1 && stopped == 1` check.
- [ ] **Step 5:** `go test -v ./internal/interrupt/ ./internal/gitbug/` → PASS, and the output holds no `tasker: interrupted` line.
- [ ] **Step 6: Commit** `interrupt: FakeForTest silences the notice and catches a leaked hold (e2/717b908)`.

### Task 2: The TUI lets bubbletea quit (a2/39759ef)

**Files:**
- Modify: `internal/interrupt/interrupt.go`
- Modify: `internal/interrupt/interrupt_test.go`
- Modify: `internal/cli/tui.go:35-54`
- Test: `internal/cli/unreadable_internal_test.go` (or a new `internal/cli/tui_internal_test.go`, package `cli`)

**Interfaces:**
- Consumes: Task 1's `FakeForTest`.
- Produces: `func CallerExits() (restore func())` in `internal/interrupt`. While on (a counter under `mu`, so nested calls work; `restore` idempotent via `sync.Once`), `releaseOne` with a first signal and no second does nothing: no notice, no exit. `watch` is unchanged: a second signal still prints "tasker: interrupted" and exits.

- [ ] **Step 1: Write the failing tests** in `internal/interrupt/interrupt_test.go`:

```go
func TestCallerExitsReleaseIsSilent(t *testing.T) {
	f := useFakes(t)
	defer CallerExits()()
	release := Hold()
	f.send(t, os.Interrupt)
	release()
	if got := f.exitCodes(); len(got) != 0 {
		t.Errorf("exits = %v, want none", got)
	}
	if s := f.stderrText(); s != "" {
		t.Errorf("stderr = %q, want nothing", s)
	}
}

func TestCallerExitsSecondSignalStillExits(t *testing.T) {
	f := useFakes(t)
	defer CallerExits()()
	release := Hold()
	f.send(t, os.Interrupt)
	f.send(t, os.Interrupt)
	if got := f.exitCodes(); !sameCodes(got, 130) {
		t.Errorf("exits = %v, want [130]", got)
	}
	if s := f.stderrText(); s != "tasker: interrupted\n" {
		t.Errorf("stderr = %q", s)
	}
	release()
}

func TestCallerExitsRestore(t *testing.T) {
	f := useFakes(t)
	restore := CallerExits()
	restore()
	restore()
	release := Hold()
	f.send(t, syscall.SIGTERM)
	release()
	if got := f.exitCodes(); !sameCodes(got, 143) {
		t.Errorf("exits = %v, want [143]", got)
	}
}
```

And in package `cli`, `TestTUIHeldSignalLeavesQuittingToTheTUI`: on `testrepo.New(t)`, call `send, restore := interrupt.FakeForTest(func(c int){ exits = append(exits, c) })` with `defer restore()`; stub `runTUIProgram` with a func that opens `interrupt.Hold()`, calls `send(os.Interrupt)`, releases, and returns nil; `asTerminal(t, &out)`; `Run([]string{"--color","never","tui"}, ...)` == 0; `exits` empty. Then, still under the fakes, `Hold()`, `send(os.Interrupt)`, release → `exits == [130]` (the mode ended with `runTUI`).

- [ ] **Step 2:** `go test ./internal/interrupt/ ./internal/cli/ -run 'CallerExits|HeldSignal'` → FAIL (`CallerExits` undefined).
- [ ] **Step 3:** Implement `CallerExits` and the check in `releaseOne` (read the counter under `mu` with the rest of the session swap). In `runTUI`, `defer interrupt.CallerExits()()` right before `runTUIProgram`. Package doc gains a paragraph: a caller with its own handling of the signals (the TUI: bubbletea quits after the running update and restores the terminal) switches the held exit off with CallerExits; a second signal still exits at once, possibly leaving the terminal raw.
- [ ] **Step 4:** Both storages green; `GOOS=windows go vet ./...` clean.
- [ ] **Step 5: Commit** `interrupt, tui: a held signal in the TUI leaves quitting to bubbletea (a2/39759ef)`.

### Task 3: Outdated refs on every upgrade result (i3/2abe2e6)

**Files:**
- Modify: `internal/gitbug/upgrade.go:132-140`
- Test: `internal/gitbug/upgrade_test.go`, `internal/cli/upgrade_test.go`

**Interfaces:**
- Produces: `UpgradeResult.Outdated` filled (sorted, error ignored) for `NothingToUpgrade` and `AlreadyOnBoard`. Its doc comment drops any "only on" wording.

- [ ] **Step 1: Write the failing tests.** In `internal/gitbug/upgrade_test.go`:
  - `TestUpgradeNothingToUpgradeNamesOutdatedRefs`: `dir := newOldRepo(t)`; `tree := runGitIn(t, dir, "", "mktree")`; `commit := runGit(t, dir, "commit-tree", tree, "-m", "x")`; `runGit(t, dir, "update-ref", "refs/bugs/"+strings.Repeat("d", 40), commit)`; result `State == NothingToUpgrade` and `Outdated == []string{that ref}`.
  - `TestUpgradeAlreadyOnBoardNamesOutdatedRefs`: `upgradeRepo`, `upgrade` once, then add the same 40-hex ref; second result `State == AlreadyOnBoard`, `Outdated == []string{ref}`.
  - In `internal/cli/upgrade_test.go`, `TestPrintUpgradeNamesOutdatedWithNothingToUpgrade`: `printUpgrade(e, gitbug.UpgradeResult{State: gitbug.NothingToUpgrade, Outdated: []string{"refs/bugs/" + strings.Repeat("d", 40)}})` writes exactly `"Nothing to upgrade.\nLeft as they are (git-bug's outdated id format): refs/bugs/ddd…\n"` (this one already passes; it pins the output).
- [ ] **Step 2:** `go test ./internal/gitbug/ -run NamesOutdated` → the two gitbug tests FAIL (Outdated nil). If either state differs (the 40-hex ref counted as data), stop and report: the design assumed those refs never reach `upgradeRefs`.
- [ ] **Step 3:** In both cases, `outdated, _ := outdatedRefs(gitDir)` and set `Outdated: outdated`, with the same comment as Finished.
- [ ] **Step 4:** Both storages green.
- [ ] **Step 5: Commit** `gitbug: name 40-hex refs when there is nothing to upgrade (i3/2abe2e6)`.

### Task 4: Upgrade tidy-ups (x4/3a04f92)

**Files:**
- Modify: `internal/gitbug/upgrade.go:781-800` (cleanup), `:595-608` (p6 message)
- Test: `internal/gitbug/upgrade_test.go`, `internal/gitbug/convert_test.go`

**Interfaces:**
- Produces: `func userIdentityError(ids []string, err error) error` in `upgrade.go`; `checkUserIdentity` calls it with `strings.Fields(<git config --get-all output>)` (config error still ignored: it yields no ids).

- [ ] **Step 1: Write the failing tests.**
  - Extend `TestBackupRemovesStaleTemporaries`: also create `backup-20260101-000000-123.tmp.lock`; after backup it is gone, `kept` untouched.
  - `TestUserIdentityErrorWording` (table, pure):
    - `ids {"abc"}`, `err` = `errors.New("broken")` → message contains `"cannot read your git-bug identity abc (git-bug.identity)"`, `"broken"`, `"git config --unset git-bug.identity"`; `errors.Is(got, err)`.
    - `ids nil`, same err → contains `"cannot read your git-bug identity (git-bug.identity)"` (no double space).
    - `ids {"a","b"}`, `err` = `gbidentity.ErrMultipleIdentitiesSet` → equals exactly
      `"tasker: git-bug.identity is set more than once (a, b), and merging the remotes' tasks needs one: multiple user identities set\nKeep one with git config --unset-all git-bug.identity and git config git-bug.identity <id>, then run tasker upgrade again."`
      and does not contain `"cannot read"`; `errors.Is(got, gbidentity.ErrMultipleIdentitiesSet)`.
  - In `convert_test.go`: const `x509Sig = "-----BEGIN SIGNED MESSAGE-----\nMIIB\n-----END SIGNED MESSAGE-----"` next to `sshSig`, with the comment covering it; `TestConvertRefusesX509Signature` signs one task with it and calls `expectSignedConvert(t, dir, "bugs/"+id)`.
- [ ] **Step 2:** `go test ./internal/gitbug/ -run 'StaleTemporaries|UserIdentityError|X509'` → the first two FAIL; the x509 one may already pass (it pins the spec's "SSH and x509"); if it fails, stop and report.
- [ ] **Step 3:** The cleanup loop matches `backup-*.tmp` or `backup-*.tmp.lock` (update the function's doc line). Write `userIdentityError`: `ErrMultipleIdentitiesSet` → the exact text above; otherwise the current message, with the id part `" " + strings.Join(ids, ", ")` only when ids is non-empty. `bundleHook` unchanged.
- [ ] **Step 4:** Both storages green; `GOOS=windows go vet ./...` clean.
- [ ] **Step 5: Commit** `gitbug: upgrade tidy-ups: bundle lock leftovers, identity messages, x509 test (x4/3a04f92)`.
