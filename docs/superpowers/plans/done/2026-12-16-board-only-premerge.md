# Board-only: fixes before merge — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make the git-bug import ship whole on branch `board-only`: open tasks always have
an alias, tasker keeps its identity in `tasker.identity`, copy brings authors along, and
the hint, move edges, messages and tests are tidied.

**Architecture:** The alias rule is one more repair in `task.NewBoard`, saved by `Heal`.
Identity moves out of git-bug's config: `Repo.Identity` resolves it itself and every write
passes it as author through git-bug's `*Raw` operations. The rest are local changes in
`internal/gitbug` (import, open, oldrefs) and `internal/cli`.

**Tech Stack:** Go; git-bug v0.12 cache (`github.com/git-bug/git-bug/cache`),
`github.com/git-bug/gitconfig`; tests with the repo's `testrepo` and `gitbugtest`.

**Spec:** `docs/superpowers/specs/2026-12-16-board-only-premerge-design.md`

## Global Constraints

- Story y2/d1552a7. Commit messages name tasks as `alias/id`. No commit step changes a
  ticket's status.
- Every error text starts with `tasker:`.
- Windows: no shell, no path assumptions; git runs as `exec.Command("git", ...)` with
  `--git-dir`; file names matched with `filepath.Match` on the base name, never `Glob`.
- tasker never writes `refs/bugs`, `refs/identities` or `git-bug.identity` — except
  unsetting a `git-bug.identity` that names an identity found only on the board (spec §c1
  path 3).
- Aliases chosen by the repair are deterministic: same board → same aliases.
- Tests: `go test ./...` and `go vet ./...` clean. Search with `git grep`.
- Commit trailer: `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Review Focus

1. `tasker.identity` names an identity the board lacks (board deleted, config copied) →
   treated as unset, falls through to paths 2–4; never an error (Task 2 test).
2. Two alias-less open tasks with the same `CreatedAt` → ordered by id; the same aliases
   on every run (Task 1 test).
3. A task whose duplicate alias was cleared gets a fresh alias in the same heal, written
   as one label operation (Task 1 tests).
4. `tasker upgrade` run twice → the second run imports nothing and changes no alias
   (Task 1 test).
5. `tasker.identity` set twice → the last value is used, as `git config --get` does
   (Task 2 test).

---

### Task 1: Every open task has an alias (k0/9b226b2)

**Files:**
- Modify: `internal/task/board.go` (new pass in `NewBoard`), `internal/task/alias.go`
- Modify: `internal/cli/upgrade.go` (heal after a successful import)
- Test: `internal/task/alias_test.go`, `internal/app/heal_test.go` (or the file holding the heal tests), `internal/cli/upgrade_test.go`

**Interfaces:**
- Produces: `func assignMissingAliases(b *Board, ids []string)` called in `NewBoard`
  right after `resolveAliasDuplicates`; `func (b *Board) firstFreeAlias(taken map[string]bool) string`
  ("" when all 7020 are taken).
- Repair: `Repair{TaskID, Add: []string{AliasPrefix + alias}, Message: fmt.Sprintf("task %s: had no alias, given %s", id, alias)}`.

- [ ] **Step 1: Write the failing tests** in `internal/task/alias_test.go`:
  - `TestOpenTaskWithoutAliasGetsTheFirstFreeOne`: snapshots a1 (open, alias a1), X (open,
    no alias), Y (closed, no alias) → X.Alias == "a2", one repair adding `t:alias:a2`,
    Y.Alias == "".
  - `TestMissingAliasesGoOldestFirst`: two alias-less open tasks, older one gets `a1`; equal
    `CreatedAt` → lower id gets `a1`; building the board twice gives the same aliases.
  - `TestMissingAliasSkipsStubsAndTakenAliases`: a closed task holding `a1` keeps it (no
    reclaim) and the open task gets `a2`; an unreadable stub gets none.
  - `TestMissingAliasMovesToThreeCharacters`: all 260 two-character aliases held → `aa1`.
  - `TestDuplicateLoserGetsAFreshAlias`: two tasks claim `a1`; the higher id ends with
    `a2`; `b.Repairs` for that TaskID remove `t:alias:a1` and add `t:alias:a2`.
  - `TestHealGivesTheDuplicateLoserOneOperation` (in `internal/app`, beside the heal tests):
    after `Heal`, the loser's entity gained one label operation, ending with `t:alias:a2`.
- [ ] **Step 2: Run** `go test ./internal/task -run 'Alias'` — FAIL (no assignment).
- [ ] **Step 3: Implement** `assignMissingAliases`: candidates are tasks with
  `!Status.Closed()`, `Alias == ""`, `Unreadable == nil`, sorted by (`CreatedAt`, `ID`);
  `taken` is every alias still held after `resolveAliasDuplicates`; each gets
  `firstFreeAlias` (lowest `AliasSeq` index not taken) and is marked taken.
- [ ] **Step 4: Run** `go test ./internal/task` — PASS.
- [ ] **Step 5: Write the failing CLI tests** in `internal/cli/upgrade_test.go`:
  - `TestUpgradeGivesImportedOpenTicketsAliases`: two open and one closed git-bug ticket
    (`gitbugtest.Ticket`, `gitbugtest.Close`), `upgrade --copy`, then `list` shows the two
    open ones under aliases (`a1`, `a2` by age) and `list --all` shows the closed one by
    short id; `git log -1 refs/tasker/data` subject is `tasker: heal`.
  - `TestUpgradeTwiceKeepsAliases`: run `upgrade --copy` twice; `list` output identical.
- [ ] **Step 6: Implement** in `runUpgrade`: after `app.Import` returns with
  `res.Tickets > 0` (whether or not `ErrImportChanged`), open the app the way other
  commands do (`e.open`) and run `e.command(a, func() (render.Summary, error) { return render.Summary{}, nil })`,
  so `Command`'s heal commit saves the aliases; an empty summary writes no second commit.
- [ ] **Step 7: Run** `go test ./internal/cli -run Upgrade` then `go test ./... && go vet ./...` — PASS.
- [ ] **Step 8: Commit**
  `git commit -m "task: every open task gets an alias; upgrade saves them at once (k0/9b226b2)"`

### Task 2: tasker keeps its identity in `tasker.identity` (c1/6fc08fc)

**Files:**
- Modify: `internal/gitbug/identity.go`, `internal/gitbug/write.go`
- Modify: `README.md` (where tasker keeps its identity), `CHANGELOG.md` (Unreleased)
- Test: `internal/gitbug/identity_test.go`, `internal/gitbug/identity_internal_test.go`

**Interfaces:**
- Produces: `const identityKey = "tasker.identity"`;
  `func (r *Repo) author() (*cache.IdentityCache, error)` — the identity every write uses;
  `Identity() (string, error)` stays and returns `author()`'s id.
- Writes call `r.cache.Bugs().NewRaw(author, now, title, message, nil, nil)`,
  `ForceChangeLabelsRaw(author, now, add, remove, nil)`, `OpenRaw`/`CloseRaw(author, now, nil)`,
  `SetTitleRaw(author, now, title, nil)`, `EditCreateCommentRaw(author, now, body, nil)`,
  `now := time.Now().Unix()`. No call to `cache.GetUserIdentity` or `SetUserIdentity` remains
  in the board Repo (the git-bug-namespace Repo in `oldrefs.go` keeps its own).

- [ ] **Step 1: Write the failing tests** in `identity_test.go`, each checking both keys with
  `git config --get-all`:
  - `TestIdentityUsesTaskerIdentity`: `tasker.identity` names a board identity → used;
    nothing created; `git-bug.identity` untouched.
  - `TestIdentityCarriesTheConfiguredGitBugIdentity` (update): after the carry
    `tasker.identity` == git-bug's id, `git-bug.identity` unchanged.
  - `TestIdentityMovesABoardOnlyGitBugIdentity`: a board created by an earlier write with
    `git-bug.identity` set by hand to that board identity's id and no `refs/identities` →
    `tasker.identity` set to it, `git-bug.identity` unset, same author id on the next task.
  - `TestIdentityCreatedSetsOnlyTaskerIdentity`: nothing configured → new identity,
    `tasker.identity` set, `git-bug.identity` absent.
  - `TestIdentityIgnoresATaskerIdentityTheBoardLacks`: `tasker.identity` = 64 hex of no
    identity → falls through to create; no error.
  - `TestIdentityLastTaskerIdentityWins`: two `tasker.identity` values (`git config --add`),
    the last names a board identity → that one is used.
  - `TestTaskerNewInAGitBugRepoActsAsTheGitBugUser` keeps passing.
- [ ] **Step 2: Run** `go test ./internal/gitbug -run Identity` — FAIL.
- [ ] **Step 3: Implement** `author()` in `identity.go`, resolving in the spec's order:
  (1) last `tasker.identity` value that resolves via `r.cache.Identities().Resolve`;
  (2) `git-bug.identity` with a `refs/identities` ref → `carryConfiguredIdentity`, then set
  `tasker.identity`; (3) `git-bug.identity` resolving on the board with no
  `refs/identities` ref → set `tasker.identity`, `UnsetAll("git-bug.identity")` in the same
  `Config().Update`; (4) `requireGitUser`, `Identities().NewFromGitUser`, set
  `tasker.identity`. Writes under the existing `interrupt.Hold`. Cache the resolved
  identity on `Repo` for the rest of the run. Update the doc comments of `Identity` and
  `carryConfiguredIdentity`.
- [ ] **Step 4: Switch `write.go`** to the `*Raw` calls above, each taking `author()` once
  per write.
- [ ] **Step 5: Run** `go test ./... && go vet ./...` — PASS; `git grep -n "GetUserIdentity\|SetUserIdentity" -- internal/gitbug ':!*_test.go'` shows only `oldrefs.go`.
- [ ] **Step 6: Docs**: README (identity section, or "Where the tasks live"): tasker
  keeps its identity id in `git config tasker.identity`; in a git-bug repository it reuses
  `git-bug.identity`'s identity and leaves that setting alone. CHANGELOG Unreleased: replace
  the identity-reuse line with this.
- [ ] **Step 7: Commit**
  `git commit -m "gitbug: tasker keeps its identity in tasker.identity, not git-bug's (c1/6fc08fc)"`

### Task 3: Copy imports identities only fetched from a remote (p1/c4e0622)

**Files:**
- Modify: `internal/gitbug/import.go`
- Test: `internal/gitbug/import_test.go`

**Interfaces:**
- Consumes: `splitOldRefs(snapshot) (heads oldHeads, remotes map[string]oldHeads)`.
- Produces: `func trackingIdentities(heads oldHeads, remotes map[string]oldHeads) map[string]repository.Hash`
  — ids under `identities` in some remote but not in `heads`, each at the head of the first
  remote by `sortedKeys` order.

- [ ] **Step 1: Write the failing test** `TestImportCopyBringsIdentitiesOnlyInTrackingRefs`:
  a ticket whose author identity exists only as `refs/remotes/origin/identities/<id>`
  (create it in a second repo, fetch with `+refs/identities/*:refs/remotes/origin/identities/*`
  and `+refs/bugs/*:refs/bugs/*`); `importCopy` → `res.Identities` counts it, the board has
  `identities/<id>`, and the imported ticket reads through `Open` with that author.
  Second case: the same id under two remotes with different heads → the head from
  `origin` (before `upstream`).
- [ ] **Step 2: Run** `go test ./internal/gitbug -run TrackingRefs` — FAIL.
- [ ] **Step 3: Implement**: in `Import`, add `trackingIdentities` to `heads["identities"]`
  before `convertNodes` (copy and move alike; after a move's merge there are none left).
- [ ] **Step 4: Run** `go test ./... && go vet ./...` — PASS.
- [ ] **Step 5: Commit**
  `git commit -m "gitbug: copy imports identities only fetched from a remote (p1/c4e0622)"`

### Task 4: The unimported-tickets hint (a6/4b0bc66)

**Files:**
- Modify: `internal/gitbug/open.go` (`open`), `internal/cli/root.go`, `internal/cli/tui.go`,
  `internal/tui/model.go` (`Options`)
- Modify: `docs/superpowers/specs/done/2026-12-15-board-only-design.md` §Opening a repository
- Test: `internal/gitbug/open_test.go`, `internal/cli/root_test.go`, `internal/cli/tui_test.go`

**Interfaces:**
- Produces: `func hintText(n int) string` in `internal/cli` (the two existing sentences,
  "" for 0); `tui.Options.Warning string` shown with `setStatus(w, true)` when the model
  starts.

- [ ] **Step 1: Write the failing tests**:
  - `TestOpenWithAnUnlistableRefsBugsHasNoHint` (gitbug, internal): make
    `unimportedTickets` fail (a seam `listBugsForTest` or a ref name git cannot list) →
    `Open` succeeds, `UnimportedTickets() == 0`.
  - `TestTUIStartsWithTheHint` (cli): a repo with one git-bug ticket and no board, the TUI
    run through the existing test seam (`runTUIProgram`) receives
    `Options.Warning == "tasker: 1 git-bug ticket is not on the board; tasker upgrade imports it."`.
  - Strengthen `TestHintNamesUnimportedTicketsBeforeTheBoardExists`: assert exit code 0.
- [ ] **Step 2: Run** them — FAIL.
- [ ] **Step 3: Implement**: `open` treats a listing error as 0 unimported; CLI builds the
  hint with `hintText` for both stderr and `tui.Options.Warning`; the TUI shows it in the
  status bar until the next key, like other warnings.
- [ ] **Step 4: Amend the done spec**: the hint shows until the board exists, the command
  that creates it included; a listing failure shows none; the TUI shows it at start.
- [ ] **Step 5: Run** `go test ./... && go vet ./...` — PASS.
- [ ] **Step 6: Commit**
  `git commit -m "cli: the git-bug hint in the TUI, and never a failure (a6/4b0bc66)"`

### Task 5: Move edges and tests (q0/486739a, s7/61c53b0, l4/9e693be)

**Files:**
- Modify: `internal/gitbug/oldrefs.go` (`merge`, `backupOldRefs`)
- Modify: `docs/superpowers/specs/done/2026-12-15-board-only-design.md` §`tasker upgrade` step 3
- Test: `internal/gitbug/import_test.go`

**Interfaces:**
- Produces: `const staleBackupAge = 24 * time.Hour`.

- [ ] **Step 1: Write the failing tests**:
  - `TestMoveMergeFailureNamesTheMergedRemotes`: two remotes, `origin` merges, `upstream`
    holds an entity that fails to merge → error lists the failure and says
    `merged already: origin`; nothing imported, `refs/bugs` keeps origin's merge.
  - `TestBackupKeepsAnotherRunsFreshTemporaries`: a `backup-x.tmp` and `backup-x.tmp.lock`
    with mtime now survive `backupOldRefs`; ones with mtime 25 hours ago are removed
    (`os.Chtimes`). Update `TestBackupRemovesStaleTemporaries*` to age their files.
  - `TestBackupRemovesItsOwnTemporaryOnFailure`: `bundleHook` fails → no `backup-*.tmp`
    of this run left.
  - Move tests: `TestMoveLeavesOutdatedRefs` (a 40-hex `refs/bugs/<40hex>` survives a move
    and is listed in `Outdated`); `TestMoveImportsTrackingOnlyTickets` (a ticket only under
    `refs/remotes/origin/bugs` is merged, imported and its tracking ref deleted);
    `TestMoveKeepsARefCreatedMidMove` (via `SetImportStepForTest`, create a new
    `refs/bugs/<id>` after the snapshot → it survives, every snapshot ref is deleted);
    `TestMoveInterruptedAtBackupDeletesNothing` (step seam fails at backup → old refs and
    board import stay, rerun finishes); `TestMoveAfterBoardEditOfAnIdentity` (copy, edit
    the identity on the board, move → not Changed, deleted);
    `TestMoveMergesUnindexedEntities` (a local readable entity missing from git-bug's
    cache index is merged with its remote edit).
- [ ] **Step 2: Run** `go test ./internal/gitbug -run 'Move|Backup'` — the new behaviour
  tests FAIL; the pinning tests may pass (say so in the report).
- [ ] **Step 3: Implement**: `merge` records the remotes whose `MergeAll` had no failure
  and the error adds `merged already: <names>` (or `merged already: none`);
  `backupOldRefs` removes `backup-*.tmp`/`.tmp.lock` only when `ModTime` is older than
  `staleBackupAge`, and removes its own temp (and `.lock`) on every failure path.
- [ ] **Step 4: Amend the done spec** step 3: a failure stops the move before the import;
  remotes merged before it stay merged into `refs/bugs`, as with `git bug pull`.
- [ ] **Step 5: Run** `go test ./... && go vet ./...` — PASS.
- [ ] **Step 6: Commit**
  `git commit -m "gitbug: move names merged remotes on failure, keeps others' backup temporaries; move tests (q0/486739a, s7/61c53b0, l4/9e693be)"`

### Task 6: Wording and output nits (q8/421a09c, z5/2f91f24, c6/ff7fd1d, l4/9e693be)

**Files:**
- Modify: `internal/gitbug/import.go`, `internal/gitbug/oldrefs.go`, `internal/cli/root.go`,
  `cmd/tasker/main.go`, `internal/cli/upgrade.go`, `CHANGELOG.md`
- Test: `internal/cli/upgrade_test.go`, `internal/gitbug/import_test.go`,
  `internal/gitbugtest/gitbugtest_test.go`, `internal/gitbug/identity_test.go`

- [ ] **Step 1: Write the failing tests**:
  - `TestUpgradePromptCountsIdentities`: only identities to import → prompt reads
    `Copy 1 identity onto the board and keep refs/bugs, or move it (delete refs/bugs afterwards)? [c/m/q] `;
    tickets and identities → `Copy 2 git-bug tickets and 1 identity onto the board …`.
  - `TestUpgradeReportsStepsDoneBeforeAFailure`: staging ref removed, then the import fails
    (signed history) → stdout still has `Removed refs/tasker/upgrade left by an earlier tasker upgrade.`
  - `TestUserIdentityErrorSaysTheConfigReadFailed`: `userIdentityError(nil, errors.New("boom"))`
    contains `reading git config failed: boom`.
  - gitbugtest: `TestCloseAndLabel` asserts the git-bug snapshot is closed and carries the
    label.
- [ ] **Step 2: Run** them — FAIL.
- [ ] **Step 3: Implement**:
  - q8: `oldTracking` error → `tasker: listing git-bug's tracking refs`; `merge` doc and
    other user-facing "old" wording in `oldrefs.go` → git-bug's refs; root `Short` →
    `Track tasks in the current git repository`; `cmd/tasker/main.go` doc to match;
    CHANGELOG: a leftover `refs/tasker/upgrade` is deleted, or refused when it is the only
    copy of the tasks.
  - z5: the prompt counts tickets and identities (`count`), the subject pronoun follows
    the total ("them"/"it"); `Import` returns the partial `ImportResult` with its error and
    `runUpgrade` prints `printStagingRemoved` (and `Imported …` when `Tickets+Identities > 0`)
    before returning the error.
  - c6: `userIdentityError` with no ids: `tasker: reading git config failed: <err>; check git-bug.identity with git config --get-all git-bug.identity`.
  - l4 rest: hint tests assert exit codes; delete the redundant "git-bug's own identity"
    subtest of `TestIdentityIgnoresAStaleConfiguredId`; keep one of `bugRefs`/`gitBugRefs`.
- [ ] **Step 4: Run** `go test ./... && go vet ./...` — PASS.
- [ ] **Step 5: Commit**
  `git commit -m "upgrade: clearer prompt, partial reports, git-bug wording (q8/421a09c, z5/2f91f24, c6/ff7fd1d, l4/9e693be)"`
