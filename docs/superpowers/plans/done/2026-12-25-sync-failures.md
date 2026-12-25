# Sync Failures and the Unsynced Count Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `tasker sync` reports common network failures in one clear line, can run without ever prompting, and can say what has not been sent.

**Architecture:** Everything stays in the network half of `internal/gitbug`. Git's standard error goes through a filter that passes lines on live and holds the ones it recognises; `netFailed` turns a recognised failure into its line. No-prompt mode is extra environment and process attributes on the same `gitNet`. The unsynced count is `changedHeads` against the tracking ref, exposed as `gitbug.Unsynced`.

**Tech Stack:** Go; `golang.org/x/sys` is already a dependency; nothing new.

**Spec:** `docs/superpowers/specs/2026-12-25-sync-completion-design.md` §S1

## Global Constraints

- Only `internal/gitbug` imports git-bug.
- Windows: no shell; session and process-group handling is Unix only.
- Git 2.29 stays the oldest supported version.
- Sync's order of writes, compare-and-swap rules and interrupt holds do not change.
- Tests use no outside network: local servers, local repositories and a fake ssh command.
- Exit codes do not change.
- Limits per network command: 10 minutes; 60 seconds in no-prompt mode.

## Review Focus

- A credential helper that prints a sign-in code to standard error: it shows at once, while git still waits.
- A push refused by the remote's hook, or with "Permission to X denied to Y" and a 403: git's own text stays, it is not called a credentials failure.
- curl's newer wording, `Failed to connect to … : Could not connect to server`, is recognised like `Connection refused`.
- An ssh command with quotes, spaces in its path or its own options keeps them all.
- A sync cancelled while ssh hangs leaves no ssh running.

---

### Task 1: One clear line for a known failure

**Files:**
- Create: `internal/gitbug/netfail.go` (the table and the filter), `internal/gitbug/netfail_test.go`
- Modify: `internal/gitbug/gitnet.go` (`gitNet`, `netError`, `netFailed`), `internal/gitbug/sync.go` (`SyncOptions.Progress`, `--progress` on push), `internal/cli/sync.go` (set `Progress`)
- Test: `internal/gitbug/gitnet_test.go`, `internal/gitbug/sync_test.go` (`TestSyncUnreachableRemoteChangesNothing` now expects the clear line and no `fatal:` on stderr)
- Docs: `README.md` §Sharing the board, `CHANGELOG.md`

**Interfaces:**
- Produces:
  - `type netFailure struct { kind failKind; reason string }` with kinds `failNone`, `failUnreachable`, `failCredentials`, `failHostKey`, `failNotFound`; `func (f netFailure) line(remote string) string`, without the `tasker: ` prefix.
  - `func classifyLine(line string) (f netFailure, held bool)`: `held` is also true for git's stock lines, whose kind is `failNone`.
  - `type stderrFilter`; `func newStderrFilter(out io.Writer) *stderrFilter`; `Write([]byte) (int, error)`; `func (f *stderrFilter) finish(failed bool) (netFailure, lastError string)`. `out` may be nil. Safe for the idle timer's goroutine.
  - `var stderrIdle = 100 * time.Millisecond`
  - `netError.failure netFailure`; `netFailed` uses `failure.line(remote)` when the kind is set.
  - `SyncOptions.Progress bool`: push gets `--progress`.

The texts, matched on one line, any case kept as git and ssh print it:

| Kind, reason | Contains |
|---|---|
| unreachable, `could not resolve host` | `Could not resolve host`, `Could not resolve hostname`, `Name or service not known`, `Temporary failure in name resolution` |
| unreachable, `connection refused` | `Connection refused`, `Could not connect to server` |
| unreachable, `connection timed out` | `Connection timed out`, `Operation timed out` |
| unreachable, `no route to host` | `No route to host` |
| unreachable, `network is unreachable` | `Network is unreachable` |
| credentials | `Authentication failed for`, `could not read Username`, `could not read Password`, `Permission denied (` |
| host key | `Host key verification failed`, `REMOTE HOST IDENTIFICATION HAS CHANGED` |
| not found | `does not appear to be a git repository`, `Repository not found`, or a `fatal: repository '…' not found` line |
| stock (held, no kind) | `Could not read from remote repository.`, `Please make sure you have the correct access rights`, `and the repository exists.` |

The first line with a kind decides. A timeout is `failUnreachable` with `timed out after <limit>`, whatever git printed.

- [ ] **Step 1: Write the failing table tests** in `netfail_test.go`: `TestClassifyLine` over real lines, among them:

```go
{"fatal: unable to access 'https://h.invalid/x/': Could not resolve host: h.invalid", "cannot reach origin: could not resolve host"},
{"ssh: Could not resolve hostname h.invalid: Name or service not known", "cannot reach origin: could not resolve host"},
{"fatal: unable to access 'http://127.0.0.1:1/x/': Failed to connect to 127.0.0.1 port 1 after 0 ms: Connection refused", "cannot reach origin: connection refused"},
{"fatal: unable to access 'http://127.0.0.1:1/x/': Failed to connect to 127.0.0.1 port 1 after 0 ms: Could not connect to server", "cannot reach origin: connection refused"},
{"ssh: connect to host example.invalid port 22: Connection timed out", "cannot reach origin: connection timed out"},
{"fatal: Authentication failed for 'http://127.0.0.1/x.git/'", "origin refused your credentials"},
{"fatal: could not read Username for 'http://127.0.0.1': terminal prompts disabled", "origin refused your credentials"},
{"git@example.invalid: Permission denied (publickey).", "origin refused your credentials"},
{"Host key verification failed.", "origin's ssh host key is not trusted"},
{"fatal: '/x/missing' does not appear to be a git repository", "origin was not found, or you have no access to it"},
{"ERROR: Repository not found.", "origin was not found, or you have no access to it"},
{"fatal: repository 'http://127.0.0.1/x.git/' not found", "origin was not found, or you have no access to it"},
// no kind, not held: git's text stays
{"remote: Permission to a/b.git denied to c.", ""},
{"fatal: unable to access 'https://h/x/': The requested URL returned error: 403", ""},
{"remote: error: pre-receive hook declined", ""},
```

- [ ] **Step 2: Write the failing filter tests**: `TestStderrFilterPassesOtherLinesAtOnce` (a helper's line is in `out` before `finish`); `TestStderrFilterPassesAnUnfinishedPrompt` (`"code: "` with no newline is in `out` within a second, and once only); `TestStderrFilterDropsARecognisedFailure` (stock lines dropped too); `TestStderrFilterPrintsHeldLinesOtherwise` (stock lines with no kind come out in order at `finish(true)`; everything held comes out at `finish(false)`); `TestStderrFilterSplitLine` (a known line written in two halves with no pause is held). `\r` ends a line as `\n` does and is kept.
- [ ] **Step 3: Run** `go test ./internal/gitbug -run 'Classify|StderrFilter'`. Expected: FAIL to compile.
- [ ] **Step 4: Implement `netfail.go`.** An unfinished line is passed on after `stderrIdle` without a write; the rest of that line then passes straight through.
- [ ] **Step 5: Run** the same command. Expected: PASS.
- [ ] **Step 6: Write the failing sync tests**: a missing path gives exactly `tasker: origin was not found, or you have no access to it` and empty stderr; a closed local port gives `tasker: cannot reach origin: connection refused`; a local HTTP server answering 401 with `GIT_TERMINAL_PROMPT=0` set gives `tasker: origin refused your credentials`; one answering 500 keeps `tasker: git fetch origin: exited 128` and git's `fatal:` on stderr; a silent server with `netTimeout` at 50 ms gives `tasker: cannot reach origin: timed out after 50ms`. `errors.As` still finds the `*exec.ExitError`.
- [ ] **Step 7: Wire the filter** into `gitNet` and `netFailed`, and add `Progress`. `gitNet`'s own error text (`timed out after 50ms`) stays for callers that do not go through `netFailed`.
- [ ] **Step 8: Run** `go test ./internal/gitbug ./internal/cli ./internal/app`. Expected: PASS.
- [ ] **Step 9: Docs**: README gets the failure lines in one short paragraph; a changelog entry.
- [ ] **Step 10: Commit** `sync: common network failures are one clear line (g9/cfd3ac1)`.

### Task 2: No-prompt mode

**Files:**
- Create: `internal/gitbug/noprompt.go`, `internal/gitbug/noprompt_test.go`, `internal/gitbug/session_unix.go` (`//go:build unix`), `internal/gitbug/session_other.go` (`//go:build !unix`)
- Modify: `internal/gitbug/gitnet.go`, `internal/gitbug/sync.go`

**Interfaces:**
- Consumes: `netFailure`, `stderrFilter.finish`'s `lastError` from Task 1.
- Produces:
  - `SyncOptions.NoPrompt bool`. `Stdin` is then ignored and `Stderr` may be nil.
  - `netIO.NoPrompt bool` and `netIO.SSHCommand string` (`""` leaves the environment's).
  - `func noPromptSSH(getenv func(string) string, cfg *gitconfig.Config) string`: the value for `GIT_SSH_COMMAND`, `""` when the command is to be left alone.
  - `func ownSession(cmd *exec.Cmd)`: Unix sets `Setsid` and a `Cancel` that kills the process group; elsewhere it does nothing.
  - `var quietNetTimeout = 60 * time.Second`

Environment added in this mode: `GIT_TERMINAL_PROMPT=0`, `GIT_ASKPASS=`, `SSH_ASKPASS_REQUIRE=never`, `GCM_INTERACTIVE=never`, and `GIT_SSH_COMMAND` when `noPromptSSH` returns one.

`noPromptSSH` takes the first set of `GIT_SSH_COMMAND`, `core.sshCommand`, `GIT_SSH` (a program, not a command line: single-quoted for the shell), `ssh`. The variant is `GIT_SSH_VARIANT`, else `ssh.variant`, else the base name of the command's first word, quotes and `.exe` removed, any case. `ssh` appends ` -o BatchMode=yes`; `plink`, `putty` and `tortoiseplink` append ` -batch`; anything else, `simple` included, returns `""`.

- [ ] **Step 1: Write the failing `TestNoPromptSSH`** with these cases:

| Set | Want |
|---|---|
| nothing | `ssh -o BatchMode=yes` |
| `GIT_SSH_COMMAND=ssh -i "/a b/key"` | `ssh -i "/a b/key" -o BatchMode=yes` |
| `core.sshCommand=ssh -p 2222` | `ssh -p 2222 -o BatchMode=yes` |
| both of the above | the `GIT_SSH_COMMAND` one |
| `GIT_SSH=/opt/my tools/ssh` | `'/opt/my tools/ssh' -o BatchMode=yes` |
| `GIT_SSH_COMMAND="C:/Program Files/PuTTY/plink.exe"` (quotes in the value) | the same with ` -batch` |
| `GIT_SSH_COMMAND=my-wrapper` | `""` |
| the same with `ssh.variant=ssh` | `my-wrapper -o BatchMode=yes` |
| `GIT_SSH_VARIANT=simple` | `""` |

- [ ] **Step 2: Write the failing sync tests**, over a local 401 server and a fake `ssh` script (skipped on Windows):
  - `TestNoPromptNeverRunsAskpass`: with `GIT_ASKPASS`, `SSH_ASKPASS` and `core.askPass` naming a script that creates a file, the file is absent and the error is `tasker: origin refused your credentials; run tasker sync in a terminal`.
  - `TestNoPromptPassesBatchModeToSSH`: the fake ssh records its arguments; they contain `-o BatchMode=yes`.
  - `TestNoPromptHostKeyLine`: the fake ssh prints `Host key verification failed.` and exits 255; the error is `tasker: origin's ssh host key is not trusted; run tasker sync in a terminal`.
  - `TestNoPromptUnknownFailureNamesGitsReason`: an HTTP 500 gives an error holding git's `The requested URL returned error: 500`, on one line, with a nil `Stderr`.
  - `TestNoPromptCancelLeavesNoChild`: the fake ssh writes its pid and sleeps; cancelling returns `ErrSyncInterrupted` within 5 seconds and the pid is gone.
  - `TestNoPromptStillUsesACredentialHelper`: a helper script giving a user and password makes the server see an `Authorization` header.
- [ ] **Step 3: Run** `go test ./internal/gitbug -run NoPrompt`. Expected: FAIL to compile.
- [ ] **Step 4: Implement**, with the `; run tasker sync in a terminal` ending only on the credential and host-key lines.
- [ ] **Step 5: Run** `go test ./internal/gitbug` and `GOOS=windows go vet ./internal/gitbug`. Expected: PASS, no findings.
- [ ] **Step 6: Commit** `sync: a mode that never prompts, for the TUI (g9/cfd3ac1)`.

### Task 3: What has not been sent

**Files:**
- Create: `internal/gitbug/unsynced.go`, `internal/gitbug/unsynced_test.go`
- Modify: `internal/app/sync.go`, `internal/cli/sync.go`, `README.md` (§Sharing the board, the command table), `CHANGELOG.md`
- Test: `internal/cli/sync_test.go`

**Interfaces:**
- Produces:
  - `type UnsyncedResult struct { Remote string; IDs []string; Never bool }`: `IDs` sorted; `Never` when this clone has no tracking board for `Remote`.
  - `func gitbug.Unsynced(dir, remote string) (UnsyncedResult, error)`: remote chosen by `chooseRemote`, no network.
  - `func app.Unsynced(dir, remote string) (gitbug.UnsyncedResult, error)`, which the TUI slice will use.
  - `tasker sync --status`, with `--remote` and `-v`.

- [ ] **Step 1: Write the failing `internal/gitbug` tests**: before the first sync every id with `Never`; after `syncOK` none; after `editTask` that id only; after a second clone's edit is received none; no remote gives `ErrNoRemote`; an empty repository gives no ids. The remote is moved away first in one of them, to prove it is not contacted.
- [ ] **Step 2: Run** `go test ./internal/gitbug -run Unsynced`. Expected: FAIL to compile.
- [ ] **Step 3: Implement `Unsynced`** with `openObjects`, `optionalRef` and `changedHeads`.
- [ ] **Step 4: Write the failing CLI tests** for the exact output and exit code 0:

```
Never synced with origin: 2 tasks not sent.
Nothing to send to origin.
1 task not sent to origin.
1 task and 1 category not sent to origin.
```

  With no ids the line is `Nothing to send to origin.`, also before the first sync. `-v` adds one line per task, `  <alias/id>  <title>`, sorted by ref. `--status` leaves every ref unchanged.
- [ ] **Step 5: Implement the flag**, counting with `nameChanged(board, ids).summary()`.
- [ ] **Step 6: Run** `go vet ./... && go test ./...`. Expected: PASS.
- [ ] **Step 7: Docs**: README and the command's long help describe `--status`, and that it uses no network; a changelog entry.
- [ ] **Step 8: Commit** `sync --status: what has not been sent (g9/cfd3ac1)`.
