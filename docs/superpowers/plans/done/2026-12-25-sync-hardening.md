# Sync hardening and easy fixes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Settle what TUI sync still needs before a release, finish the tidy-ups of a8/cd9c5d5,
and clear a set of small fixes.

**Architecture:** `internal/gitbug` gets one place per system that ends a network git with
everything it started, and starts local git children away from the terminal's Ctrl+C. The ssh
command of a no-prompt sync comes from git itself. Output changes stay in `internal/render`
and `internal/cli`.

**Tech Stack:** Go, `golang.org/x/sys/windows` (already a dependency), Bubble Tea v2.

**Spec:** none; the decisions agreed with the user are in this plan.

## Global Constraints

- No new dependencies. Only `internal/gitbug` imports git-bug.
- Interactive sync keeps its terminal: ssh and git must still be able to prompt.
- Cancelling never fails and never prints because a process could not be found.
- Text already stored on a board is never rewritten.
- Tests call `t.Parallel()` unless they swap a seam, call a `*ForTest` hook or set env.
- `go vet ./...` stays clean with `GOOS=windows` too. Windows test binaries
  (`GOOS=windows go test -c`) run from WSL.
- CHANGELOG entries go under `## Unreleased`.
- Never run `tasker done`. Commits end with `Co-Authored-By: Claude Code <noreply@anthropic.com>`.

## Review Focus

- ssh waiting for a password in an interactive sync: it still reads the terminal (Task 1).
- `ps` missing or hanging at a cancel: git alone is ended, within a second (Task 1).
- `done a b` where `a` was already finished: only `a` gets a line (Task 4).
- A many-task command that fails part-way: every written task is named (Task 4).
- An emoji joined with U+200D in a title: drawn whole (Task 5).

---

### Task 1: Ending git and its children (q0/16c9a11, c1/f84ec3b, y6/e8f3ca9, k2/9e3e8d7, d6/e5180f5)

**Files:** `internal/gitbug/session_unix.go`, `session_other.go` (becomes `session_windows.go`),
`gitnet.go`, `oldrefs.go`, `merge.go`; `internal/cli/sync_signal_unix_test.go`.

**Interfaces:**
- `runNet(cmd *exec.Cmd, noPrompt bool) error`, per system, replaces `ownSession` + `cmd.Run`.
  Unix, no prompt: a session of its own, killed as a group. Unix, interactive: cancel lists
  git's descendants with `ps -A -o pid=,ppid=` (at most 1s, errors ignored) and kills them
  with git. Windows, both: a kill-on-close Job Object; git starts suspended if simple.
- `ownGroup(cmd *exec.Cmd)`: Setpgid on Unix, `CREATE_NEW_PROCESS_GROUP` on Windows; used by
  every local git child (`gitExit`, `gitRun`).

- [ ] Test `TestInteractiveCancelLeavesNoChild`: as `TestNoPromptCancelLeavesNoChild` with
  `NoPrompt: false`; and one with `PATH` holding git but no `ps`, which still returns.
- [ ] Test `TestLocalGitHasItsOwnGroup` (Unix): `gitExit` with an alias or hook that prints its
  process group differs from the test's.
- [ ] Test on Windows: cancelling ends a grandchild process.
- [ ] Test `TestPartialMergeHoldsFromMoveToClassify`: `interrupt.Held()` is true at a seam
  between the move and `classifyHeld`.
- [ ] Test `TestSyncRealSignal` (Unix, serial, `internal/cli`): a fake `syncBoard` blocks on
  the context; a real SIGINT cancels it; exit status 130. A second case signals while an
  `interrupt.Hold` is open.
- [ ] Implement, run `go test ./internal/gitbug ./internal/cli ./internal/interrupt` and the
  Windows binaries, commit, `tasker review` the tickets.

### Task 2: The ssh command of a no-prompt sync (a6/c6fda85, z5/c488ffc)

**Files:** `internal/gitbug/noprompt.go`, `sync.go`, `noprompt_test.go`.

**Interfaces:** `noPromptSSH(getenv func(string) string, config func(key string) string) string`;
`gitConfigValue(gitDir, key string) string` runs `git config --get`, `""` when unset.

- [ ] Tests: `tortoiseplink`, by name or variant, gives `""`, since git adds `-batch` itself;
  a program named `putty` is an unknown one, the variant `putty` still gets `-batch`; a
  `core.sshCommand` in the file `GIT_CONFIG_SYSTEM` names is used.
- [ ] Implement, commit, review.

### Task 3: Sync and storage test gaps (d5/0d07ce3, z6/73037b1)

**Files:** `internal/gitbug/merge_test.go`, `busy_internal_test.go`.

- [ ] A partial merge whose board moves under it reruns the round and keeps both changes.
- [ ] An identity that fails to merge is named, with the tasks that depend on it.
- [ ] `isBusy` on a real `*sqlite.Error`, made by two connections to one database.
- [ ] Commit, review.

### Task 4: Quieter reports, aligned markers, one warning (n6/8014e66, a0/8a7a02c, u5/23edea6)

**Files:** `internal/cli/status.go`, `move.go`, `label.go`, `root.go`, `mcpinstall.go`,
`internal/render/list.go`, `color.go`, tests beside them.

- Two or more tasks and no error: a headline only for a task whose line says more than the
  tree does (already there, pulled back, subtasks reset). One task, or a failure: as today.
  `move --delete` is unchanged.
- `<<<` in a category group starts at the column after its longest marked row of at most 100
  columns, never before today's column 58. A longer row's marker follows its text.
- `printWarning` paints the prefix `tasker: warning:` with `Warn`; `mcp install` uses it.

- [ ] Tests for each rule, implement, CHANGELOG and README, commit, review.

### Task 5: Text, order and key-table fixes (p3/5f0665a, t2/7f7b190, s7/5a1fde5, y9/8dea0b5)

**Files:** `internal/task/userlabel.go`, `internal/render/list.go`, `view.go`,
`internal/app/order.go`, `internal/tui/keys.go`, `tree.go`.

- `ValidateLabel` refuses every `unicode.Cf` character. `StripControl` and
  `StripControlMultiline` drop them except U+200C and U+200D.
- `siblingsWith` keeps stubs when judging whether an order holds; they are never moved.
- `binding.onStub bool` replaces the key names in `hintEntries`.
- `UniqueStarts` is not computed with colour off.

- [ ] Tests, implement, commit, review.

### Task 6: The rest of the tidy-ups (a8/cd9c5d5)

**Files:** `internal/render/notice.go`, `internal/cli/status.go`, `internal/gitbug/gitnet.go`,
`renamerefused_move_windows_test.go`, `internal/testrepo`.

- `render.OpenSubtasks` takes the wording from its caller, not from the verb string.
- `netFailed` recognises an error that is already tasker's own by type, not by its text.
- The Windows move test cancels once the first rename was refused, not after 50 ms.
- `testrepo` keeps the user's go env file (`GOENV`) when it moves HOME.
- `CheckCategoryName` stays exported.

- [ ] Tests, implement, commit, review. Then a fresh reviewer, fixes, `/finalize-plan`.
