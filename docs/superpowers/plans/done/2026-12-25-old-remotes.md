# Old git-bug remotes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a first sync never puts a board beside old git-bug tickets that this board lacks.

**Architecture:** `(*syncer).round` asks the remote for `refs/bugs/*` only when its fetch found no board, and compares the ids with the local board's heads. Missing ids stop the sync with a typed error whose text is the whole CLI message; the TUI slice words its own short line from the same type.

**Tech Stack:** Go 1.26, git 2.29+, git-bug v0.12.0.

**Spec:** `docs/superpowers/specs/2026-12-25-sync-completion-design.md` §S3

## Global Constraints

- Only `internal/gitbug` imports git-bug (and the test helper `internal/gitbugtest`).
- Windows: no shell. Git 2.29 stays the oldest supported version.
- Sync's order of writes, compare-and-swap rules and interrupt holds do not change.
- Tests use no outside network. Tests are `t.Parallel()` unless they swap a seam or set env.
- The remote's old refs are never deleted.
- Never run `tasker done`.

## Review Focus

- The clone has no board at all, and the remote only old tickets: the error, not `Up to date with origin.` (Task 1)
- One missing ticket: `1 git-bug ticket that is not` (Task 1)
- A remote ref such as `refs/bugs/main`, or an identity alone: not a ticket, sync goes on (Task 1)
- The remote disappears between the fetch and the question: the usual network line. (Covered by `netFailed`, the same path as the fetch.)
- A second sync after the board was sent is not slowed or blocked by new old tickets (Task 1, "a remote with a board is not asked")

---

### Task 1: Refuse a first sync beside unimported tickets

**Files:**
- Create: `internal/gitbug/oldtickets.go`, `internal/gitbug/oldtickets_test.go`
- Modify: `internal/gitbug/sync.go` (`round`), `internal/cli/sync.go` (help)
- Test: `internal/cli/sync_test.go`

**Interfaces:**
- Produces: `var ErrOldTickets error`; `type OldTicketsError struct { Remote string; Missing int }` with `Error() string` and `Is(target error) bool`; `func (s *syncer) checkOldTickets(ctx context.Context, local repository.Hash) error`.

- [x] **Step 1: Write the failing tests** in `oldtickets_test.go`. The remote is a bare repository a second repository pushed `refs/bugs/*` and `refs/identities/*` to, its tickets made with `gitbugtest.Ticket`.
  - `TestSyncRefusesMissingOldTickets`: 2 tickets, a local task. `errors.Is(err, ErrOldTickets)`, `Missing == 2`, the remote has no `refs/tasker/data`, no scratch or tracking ref is left, and `err.Error()` equals the spec's text with 2 for 14.
  - `TestSyncRefusesOldTicketsWithoutABoard`: the same with no local board and one ticket; the first line is `tasker: origin has 1 git-bug ticket that is not on this board, so nothing was sent.`
  - `TestSyncOldTicketsSomeImported`: one imported (fetch, `Import` move), then one more pushed to the remote: `Missing == 1`.
  - `TestSyncOldTicketsAllImported`: all imported, one then edited with git-bug on the remote: the sync sends the board and leaves the remote's `refs/bugs` as they were.
  - `TestSyncIgnoresOtherBugsRefs`: the remote has `refs/bugs/main` and identities only: the sync sends.
  - `TestSyncDoesNotAskARemoteWithABoard`: a synced remote then gets old tickets; the next sync of a new task succeeds.
- [x] **Step 2:** `go test ./internal/gitbug -run 'OldTickets|OtherBugsRefs|DoesNotAsk'`: fails to build, `ErrOldTickets` undefined.
- [x] **Step 3: Implement.** `checkOldTickets` runs `gitNet(ctx, gitDir, s.io, "ls-remote", "--refs", "--end-of-options", s.remote, "refs/bugs/*")`, keeps names `parseOldRef` accepts with no remote part and namespace `bugs`, and counts those absent from `commitHeads(ctx, s.objs.objects, local)`. `round` calls it when `remoteTip == ""`, after `local` is read and before `relate`.
- [x] **Step 4:** the same command passes.
- [x] **Step 5: CLI test** `TestSyncOldTicketsPrintedCommandsWork` in `internal/cli/sync_test.go`: `sync` exits 1; take the two indented lines from its standard error, run the first through `git` with the double quotes removed and the second through the CLI; the next `sync` exits 0 and the remote has the board.
- [x] **Step 6: Help.** The sync command's long text gains: a remote that has no board but has git-bug tickets this board lacks gets nothing, and sync prints how to import them.
- [x] **Step 7:** `go test ./...` and `go vet ./...` pass. Commit `sync: refuse a first sync beside git-bug tickets this board lacks (g7/dce5b92)`.

### Task 2: README and changelog

**Files:** Modify `README.md` §Sharing the board, `CHANGELOG.md` `## Unreleased`.

- [x] **Step 1:** README, after the paragraph on failed merges: the message as printed, that `--move` is needed because `--copy` skips tickets that were only fetched, that newer git-bug edits to an imported ticket are not noticed, that a ticket deleted here before the first sync counts as missing, and the command that deletes the remote's old refs once the whole team has moved:
  `git push origin --delete $(git ls-remote --refs origin "refs/bugs/*" "refs/identities/*" | cut -f2)`. Run it against a local bare remote first and confirm only those refs go.
- [x] **Step 2:** One changelog line. Commit `docs: syncing with a remote that has old git-bug tickets`.
