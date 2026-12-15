# Board only, git-bug import Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The board (`refs/tasker/data`) becomes tasker's only storage, and `tasker upgrade` becomes an import of git-bug tickets (`refs/bugs`) onto it, by copy or move.

**Architecture:** `internal/gitbug` loses the old-storage open path, the storage switch and the S4 upgrade machinery (staging, resume, parity, tracking boards); it gains `Import`, built from the per-entity conversion `convert.go` already has, writing one board commit through the board storage's compare-and-swap write. The CLI's `upgrade` asks copy or move. Tests that create git-bug data use a new test-only package instead of tasker's old storage.

**Tech Stack:** Go, git-bug v0.12 (forked cache with ChangeSource), go-git, cobra, the `git` binary.

**Spec:** `docs/superpowers/specs/2026-12-15-board-only-design.md`

## Global Constraints

- Story y2/d1552a7. Commit messages name tasks as `alias/id`; no commit step changes a ticket's status (CLAUDE.md, g1/7cdc779).
- Windows: no shell, no path assumptions; git runs as `exec.Command("git", ...)` with `--git-dir`.
- Every error text starts with `tasker:`.
- Until Task 5 lands, run `go test ./... && TASKER_TEST_STORAGE=board go test ./...`; from Task 5 on, `go test ./...`.
- `go vet ./...` clean after every task.
- Searches with `git grep`, never shell `grep` (repo rule).

## Review Focus

1. **Import into a board that already has tasks and a warm cache** - the tickets must show in `tasker list` on the next command, not as unreadable stubs. Test in Task 2.
2. **An old tasker ticket whose `t:alias:` clashes with a task already on the board** - both stay reachable, the board's duplicate-alias repair (lowest id keeps it) settles it on the next command. Test in Task 2.
3. **A plain git-bug ticket (no `t:` labels, closed or open)** - lists as a root story, done when closed, with an alias assigned by the next command. Test in Task 4 (CLI end to end).
4. **`tasker upgrade` run from a linked worktree** - imports into the common git dir's board, as every other command does. Test in Task 4.
5. **This repository's own state** - a board, `tasker.storage=board` left in config, no `refs/bugs`: every command works and `upgrade` says `No git-bug tickets to import.` Test in Task 5.

---

### Task 1: `internal/gitbugtest`, git-bug tickets for tests (g3/96560ec)

Test-only package that writes git-bug data into `refs/bugs` / `refs/identities` exactly as the git-bug CLI would, through git-bug's own cache over its own namespace (`repository.OpenDefault(gitDir, "git-bug")`, `cache.NewRepoCacheNoEvents(repo, nil)`). It imports only git-bug, never `internal/gitbug`, so it ships in no binary (g3/96560ec's last item).

**Files:**
- Create: `internal/gitbugtest/gitbugtest.go`, `internal/gitbugtest/gitbugtest_test.go`
- Modify: `internal/cli/upgrade_test.go` (`commentOnOld` uses `gitbugtest.Comment`)
- Delete: `internal/gitbug/oldstorage_testhook.go`

**Interfaces:**
- Produces (all `t.Fatal` on error; `dir` is any directory inside the repository):
  - `func Ticket(t testing.TB, dir, title, message string) string` - creates an open ticket, returns its 64-hex id. The first call in a repository creates a git-bug identity from `user.name`/`user.email` and sets `git-bug.identity` to it, as `git bug user new` would.
  - `func Comment(t testing.TB, dir, id, text string)`
  - `func Close(t testing.TB, dir, id string)`
  - `func Label(t testing.TB, dir, id string, labels ...string)`
  - `func Head(t testing.TB, dir, ns, id string) string` - commit of `refs/<ns>/<id>`, `""` when absent.

- [ ] **Step 1: Write the failing tests** in `gitbugtest_test.go`: `TestTicketWritesRefsBugs` (after `Ticket`, `Head(t, dir, "bugs", id) != ""` and `git config git-bug.identity` names a ref under `refs/identities`); `TestCommentCloseLabelAddCommits` (each call moves `Head` to a new commit whose parent is the old head).
- [ ] **Step 2: Run** `go test ./internal/gitbugtest/` - FAIL, package does not exist.
- [ ] **Step 3: Implement** the five functions. Each opens and closes its own cache; `Ticket` calls `Identities().NewFromGitUser` + `SetUserIdentity` only when `GetUserIdentity` returns `identity.ErrNoIdentitySet`.
- [ ] **Step 4: Replace** `gitbug.AddCommentOnOldStorageForTest` in `internal/cli/upgrade_test.go` with `gitbugtest.Comment`; delete `oldstorage_testhook.go`.
- [ ] **Step 5: Run** both suites (Global Constraints) - PASS.
- [ ] **Step 6: Commit** `gitbugtest: git-bug tickets for tests, out of the binary (y2/d1552a7, g3/96560ec)`.

---

### Task 2: `gitbug.Import`, copy mode

**Files:**
- Create: `internal/gitbug/import.go`, `internal/gitbug/import_test.go`
- Modify: `internal/gitbug/convert.go` (extract `convertNodes`), `internal/gitbug/storage.go` (message-taking write)

**Interfaces:**
- Consumes: `gitbugtest.*` (Task 1); `oldHeadsOf`, `walkOld`, `storeNode`, `boardHead`, `boardWithHead`, `parseOldRef`, `outdatedRefs`, `optionalRef` (existing).
- Produces:
  ```go
  type ImportMode int
  const ( ImportCopy ImportMode = iota; ImportMove )
  type ImportResult struct {
      Tickets, Identities int // imported by this run
      Already        int      // tickets on the board with the same history
      Changed        []string // "bugs/<id>" / "identities/<id>", sorted: on the board with another head, kept as the board has it
      TrackingOnly   int      // copy: tickets only under refs/remotes/*/bugs, not imported
      Backup         string   // move: bundle written (Task 3)
      Deleted        bool     // move: old refs deleted (Task 3)
      StagingRemoved bool     // a 0.5 refs/tasker/upgrade was deleted (Task 3)
      Outdated       []string
  }
  func Import(dir string, mode ImportMode) (ImportResult, error) // ImportMove returns an error until Task 3
  func CountTickets(dir string) (local, trackingOnly int, err error)
  func convertNodes(ctx context.Context, git *repository.GoGitRepo, gitDir string, heads oldHeads, nodes map[repository.Hash]repository.Hash) error // nodes: old commit → node; *SignedError, writing nothing, on any signed commit
  func (s *boardStorage) writeBoard(ctx context.Context, message string, edit func(root repository.Hash) (next repository.Hash, changed bool, err error)) error
  ```
  `convert` becomes `convertNodes` plus the root-building loop (kept until Task 4 deletes its last caller). `write` becomes `writeBoard(ctx, boardMessage(ns, key), edit)`.

Import, copy mode: open the git objects of the common git dir (same preamble as `open`: `FindGitDir`, `loadConfig`, `checkRepoFormat`, `OpenDefault(gitDir, boardNamespace)`, `boardObjects`), build a `boardStorage` over `openBoardRef`, read local heads with `oldHeadsOf(ctx, objects, "")`, `convertNodes` them, then one `writeBoard` whose edit, for each `bugs` then `identities` key: board head absent → `boardWithHead(..., nodes[old])` and count; equal to `nodes[old]` → `Already` (bugs only); different → `Changed`. The edit recomputes these on every retry round. Commit message: `tasker upgrade: N tickets, M identities from refs/bugs\n`. No tickets locally → nothing written, zero result. `TrackingOnly` = keys under `refs/remotes/*/bugs/` not under `refs/bugs/`, counted once each.

- [ ] **Step 1: Write the failing tests** in `import_test.go` (repositories from `testrepo.New`, tickets from `gitbugtest`):
  - `TestImportCopyBringsTicketsAndIdentities` - 2 tickets (one closed, one commented): result `Tickets == 2`, `Identities == 1`; `Open(dir)` `Snapshots()` holds both ids with their titles, the closed one closed; `refs/bugs` heads unchanged (`gitbugtest.Head` before == after).
  - `TestImportCopyRerunSkips` - second run: `Tickets == 0`, `Already == 2`, board tip unchanged.
  - `TestImportReportsATicketChangedSinceTheLastImport` - import, `gitbugtest.Comment`, import: `Changed == []string{"bugs/" + id}`, the board head is the first import's.
  - `TestImportBesideExistingTasksWithAWarmCache` (Review Focus 1) - `Open` + create a tasker task + `Snapshots` (warms the cache) + `Close`; import; `Open` again: snapshots hold the task and the ticket, `unreadable` empty.
  - `TestImportedAliasClashIsRepaired` (Review Focus 2) - a tasker task with alias A; a ticket labelled `t:alias:<A>`; import; `app.Open` + `Heal`: both ids still resolve by id, exactly one holds A (the lower id).
  - `TestImportRefusesSignedHistory` - reuse `convert_test.go`'s signed-commit helper: `errors.Is(err, ErrSignedHistory)`, board absent.
  - `TestCountTicketsCountsLocalAndTrackingOnly` - one local ticket, one ref only under `refs/remotes/origin/bugs/` (`git update-ref` to a second ticket's commit, then delete its local ref): `(1, 1)`.
  - `TestImportCopyCountsTrackingOnly` - same setup: `TrackingOnly == 1`, that ticket not on the board.
- [ ] **Step 2: Run** `go test ./internal/gitbug/ -run 'Import|CountTickets'` - FAIL, `Import` undefined.
- [ ] **Step 3: Implement** `convertNodes`, `writeBoard`, `CountTickets`, `Import` (copy) as above.
- [ ] **Step 4: Run** both suites - PASS (the existing convert and upgrade tests still pass on the wrapper).
- [ ] **Step 5: Commit** `gitbug: import git-bug tickets onto the board, copy mode (y2/d1552a7)`.

---

### Task 3: `gitbug.Import`, move mode

**Files:**
- Modify: `internal/gitbug/import.go`, `internal/gitbug/import_test.go`, `internal/gitbug/export_test.go`

**Interfaces:**
- Consumes: Task 2; existing `merge` / `mergeFilter` / `checkUserIdentity` / `userIdentityError` / `mergeFailure` / `oldTracking` (move `oldTracking` out of `parity.go` into `import.go`), `oldRefHashes`, `splitOldRefs`, `backupOldRefs`, `updateRefs`, `movedRefs`, `oldRefNames`.
- Produces:
  ```go
  var ErrImportChanged = errors.New("tasker: these changed in git-bug since an earlier import, so nothing was deleted")
  type ImportChangedError struct{ Refs []string } // Error(): ErrImportChanged text, then "  <ref>" per line, then "Run tasker upgrade --copy to keep refs/bugs as it is."; Unwrap → ErrImportChanged
  var importStep = func(step string) error { return nil } // called with "import" after the board write, "backup" after the bundle; tests only, set through export_test.go
  ```

Move mode, in order:
1. A leftover `refs/tasker/upgrade` (0.5) is deleted first (`updateRefs` `delete` at its commit) and `StagingRemoved` set, in both modes.
2. Merge each remote's tracking refs into the local old refs with the existing `merge` over a cache opened on `oldNamespace` (as `upgrader.run` step 2 does today); any failure aborts with nothing on the board.
3. Snapshot `oldRefHashes`; import the local heads as in copy mode; `importStep("import")`.
4. `Changed` non-empty → return the result with `&ImportChangedError{Refs: Changed}`; nothing deleted.
5. `backupOldRefs(gitDir, sortedKeys(snapshot))` → `Backup`; `importStep("backup")`.
6. Delete every snapshot ref at its snapshot commit in one `updateRefs` transaction (local and `refs/remotes/*/bugs|identities`); on failure `movedRefs` decides between `ErrOldStorageChanged` and git's error, as today. `Deleted = true`.

- [ ] **Step 1: Write the failing tests:**
  - `TestImportMoveDeletesOldRefsAndKeepsABackup` - after move: no ref under `refs/bugs`, `refs/identities`, `refs/remotes/*/bugs`; `git bundle verify <Backup>` passes and `git bundle list-heads` lists the old refs.
  - `TestImportMoveMergesFetchedEdits` - ticket pushed to a bare remote with `git push origin 'refs/bugs/*:refs/bugs/*'`, a second clone comments and pushes, the first fetches `refs/bugs/*:refs/remotes/origin/bugs/*`; move: the board's ticket has the comment.
  - `TestImportMoveRefusesToDeleteChangedTickets` - copy, comment, move: `errors.Is(err, ErrImportChanged)`, `refs/bugs` still there, no bundle written.
  - `TestImportMoveInterruptedAfterImportResumes` - `importStep` fails on `"import"`; rerun: `Tickets == 0`, `Already == n`, `Deleted`.
  - `TestImportRemovesALeftoverStagingRef` - `git update-ref refs/tasker/upgrade <any commit>`; copy import: ref gone, `StagingRemoved`.
- [ ] **Step 2: Run** `go test ./internal/gitbug/ -run ImportMove` - FAIL.
- [ ] **Step 3: Implement** move mode.
- [ ] **Step 4: Run** both suites - PASS.
- [ ] **Step 5: Commit** `gitbug: import by move: merge, backup, delete, refuse changed tickets (y2/d1552a7)`.

---

### Task 4: `tasker upgrade` asks copy or move; the S4 upgrade goes

**Files:**
- Modify: `internal/cli/upgrade.go`, `internal/cli/upgrade_test.go`, `internal/app/upgrade.go`, `README.md` (§Moving onto the board → §Importing git-bug tickets), `CHANGELOG.md` (Unreleased)
- Delete: `internal/gitbug/parity.go`, `parity_test.go`, `upgrade_test.go` (cases still meaningful move to `import_test.go`), and from `upgrade.go` everything only the S4 run used: `Upgrade`, `UpgradeState`/`UpgradeResult`, `SetUpgradeStepForTest`, `upgradeStep`, `resumable`, `runPlan`/`planRun`, `upgradeRefs`, `upgrader` (keep `merge` and its helpers, moved to `import.go`), `carriedHeads`, `earlierBoards`, `carryOver`, `finishUpgrade`, `leftoversHint`, `writeBoards`, `trackingPair`, `parity`, `setBoardConfig`, `localBoardConfig`, `ErrBoardBesideOldRefs`; `convert` (root-building wrapper) and its tests move onto `convertNodes`. What stays in `upgrade.go` is renamed `oldrefs.go`.

**Interfaces:**
- Consumes: `gitbug.Import`, `gitbug.CountTickets`, `gitbug.ImportResult`, `gitbug.ErrImportChanged` (Tasks 2-3).
- Produces: `func app.Import(dir string, mode gitbug.ImportMode) (gitbug.ImportResult, error)`, `func app.CountTickets(dir string) (local, trackingOnly int, err error)` (pass-throughs replacing `app.Upgrade`).

CLI behaviour (exact texts; `count` pluralises):
- `--copy`, `--move`: `MarkFlagsMutuallyExclusive`.
- `CountTickets` first; `local+trackingOnly == 0` → `No git-bug tickets to import.`, then the outdated line if any, exit 0, no prompt.
- No flag, stdin a terminal (`isTerminal(stdin)` seam as for stdout): prompt on stdout `Copy N git-bug tickets onto the board and keep refs/bugs, or move them (delete refs/bugs afterwards)? [c/m/q] `; `c`/`m` (case-insensitive, trimmed) choose; anything else or EOF → `Nothing imported.`, exit 0.
- No flag, stdin not a terminal → error `tasker: upgrade cannot ask here; run it with --copy (keep refs/bugs) or --move (delete refs/bugs)`, exit 1, nothing changed.
- Output, in order, each only when it applies:
  - `Removed refs/tasker/upgrade left by an earlier tasker upgrade.`
  - `Imported N tickets and M identities.` / `Imported N tickets and M identities (K already on the board).`
  - `Kept as the board has them (changed in git-bug since an earlier import): bugs/<7 hex>, ...`
  - `Not imported: N tickets only fetched from a remote; run git bug pull, then tasker upgrade again.`
  - `Deleted refs/bugs and refs/identities; backup in <Backup>.`
  - `Left as they are (git-bug's outdated id format): ...` (existing line).
- `ErrImportChanged`: the result lines print first, then the error.
- `Short: "Import git-bug tickets onto the board"`; `Long` states copy vs move, that reruns skip tickets already imported, and the backup in move mode.

- [ ] **Step 1: Write the failing tests** in `internal/cli/upgrade_test.go` (replace the S4 ones):
  - `TestUpgradeNothingToImport` - exact stdout `No git-bug tickets to import.\n`.
  - `TestUpgradeCopyEndToEnd` (Review Focus 3) - one open and one closed plain git-bug ticket; `upgrade --copy`; stdout `Imported 2 tickets and 1 identity.\n`; then `list --all --color never` shows both titles as root rows, the closed one `[x]`, each with an alias.
  - `TestUpgradeMoveEndToEnd` - stdout ends with `Deleted refs/bugs and refs/identities; backup in ` + path + `.\n`; `refs/bugs` gone.
  - `TestUpgradeAsksOnATerminal` - terminal seam on, stdin `m\n`: moved; stdin `q\n`: `Nothing imported.`, refs intact.
  - `TestUpgradeRefusesWithoutAFlagOffATerminal` - exit 1, the exact error, nothing imported.
  - `TestUpgradeRefusesBothFlags` - exit 1.
  - `TestUpgradeFromALinkedWorktree` (Review Focus 4) - `git worktree add`; run in the worktree with `--copy`; the main checkout's `list` shows the ticket.
  - `TestUpgradeChangedTicketsRefuseTheMove` - copy, comment, `--move`: the `Kept as the board has them` line, then the error, exit 1.
  - Keep `TestUpgradePrintsOutdatedRefs` and `TestUpgradeVerbTakesNoArguments`, adapted.
- [ ] **Step 2: Run** `go test ./internal/cli/ -run Upgrade` - FAIL.
- [ ] **Step 3: Implement** the CLI and `app` pass-throughs; delete the S4 code and tests listed under Files.
- [ ] **Step 4: Docs** - README §Importing git-bug tickets: copy vs move, the prompt and flags, reruns skip imported tickets, changed tickets are kept as the board has them and block a move, move keeps `<gitdir>/tasker/backup-<date>.bundle`, a ticket deleted from the board comes back on a rerun, tickets only fetched need `git bug pull` first. CHANGELOG Unreleased: `tasker upgrade` imports git-bug tickets (copy or move) instead of moving the old storage.
- [ ] **Step 5: Run** `git grep -n "parity\|planRun\|carryOver\|Upgraded\b" -- internal` - no hits outside comments being deleted; both suites PASS; `go vet ./...` clean.
- [ ] **Step 6: Commit** `upgrade: import git-bug tickets by copy or move; the S4 upgrade goes (y2/d1552a7)`.

---

### Task 5: The board is the only storage (w1/64bdfaf, g3/96560ec)

**Files:**
- Modify: `internal/gitbug/open.go`, `internal/gitbug/repo.go`, `internal/gitbug/config.go` (if `usesBoard` lives there), `internal/gitbug/delete.go`, `internal/app/app.go`, `internal/cli/root.go`, `internal/testrepo/testrepo.go`, every test file with `testrepo.BoardStorage()` (`git grep -l "BoardStorage()"`: about 15 files), `internal/gitbug/open_test.go`, `internal/gitbug/config_test.go`, `README.md`, `CHANGELOG.md`, `CLAUDE.md` §Testing, `docs/superpowers/specs/2026-12-04-board-storage-design.md`

**Interfaces:**
- Consumes: `oldRefsOf`-style listing of local `refs/bugs` (`parseOldRef`).
- Produces:
  - `func (r *Repo) UnimportedTickets() int` - at open, when `refs/tasker/data` is absent: the number of local `refs/bugs/<id>` refs; else 0.
  - `func (a *App) UnimportedTickets() int` - pass-through.
  - `func openObjects(dir, cacheNamespace string) (repo repository.Repo, composed *repository.ComposedRepo, objects *repository.GoGitRepo, gitDir, absDir string, err error)` - the one open preamble (absDir, FindGitDir, loadConfig, checkRepoFormat, OpenDefault, type assertions) used by `open`, `openBoard` (if still used) and `Import` (g3/96560ec item 1).

Changes:
- `open` always opens the board. Gone: `usesBoard`, `ErrUnknownStorage`, the old-storage branch, `oldRefs` refusal, `oldRefsError`, `ErrOldRefsOnBoard`, `boardAndStaging`, `shownOldRefs` if unused. `tasker.storage` is not read anywhere.
- `Repo.Snapshots` and `Pushed` keep only their board branches (`r.board` is never nil).
- `cli`: after the unreadable warnings, `warnUnreadable` prints `tasker: 1 git-bug ticket is not on the board; tasker upgrade imports it.` / `tasker: N git-bug tickets are not on the board; tasker upgrade imports them.` when `UnimportedTickets() > 0` (not after the TUI ran).
- `root.go` help (line ~176) and README §Where the tasks live: tasks live in `refs/tasker/data`; nothing about `refs/bugs` or `tasker.storage` (w1/64bdfaf). README loses every `tasker.storage` mention.
- `testrepo`: `BoardStorage` and `TASKER_TEST_STORAGE` go; `WriteCount` keeps the board branch; each `if testrepo.BoardStorage()` keeps its board side, each `!BoardStorage()` side and old-storage-only test goes. `newOldRepo` in `convert_test.go` becomes `testrepo.New`.
- `CLAUDE.md` §Testing: `Run the suite: go test ./...`.
- CHANGELOG Unreleased: **Breaking** - the board is the only storage; `tasker.storage` is ignored; a repository still on tasker's old storage runs tasker 0.5's `tasker upgrade` first, or imports its tasks with this `tasker upgrade` (hierarchy and categories come across; its remotes' "already pushed" state does not).
- Board-storage spec: a note under §Which storage a repository uses and §S4: superseded by `2026-12-15-board-only-design.md`.

- [ ] **Step 1: Write the failing tests** in `open_test.go` / `cli/root_test.go`:
  - `TestOpenIgnoresTaskerStorage` - `tasker.storage` set to `old` (and, separately, valueless): `Open` succeeds on the board.
  - `TestOpenAcceptsRefsBugsBesideTheBoard` - a board task plus a `gitbugtest.Ticket`: `Open` succeeds, `UnimportedTickets() == 0`, snapshots hold only the board task.
  - `TestHintNamesUnimportedTicketsBeforeTheBoardExists` - 2 tickets, no board: `tasker list` stderr ends `tasker: 2 git-bug tickets are not on the board; tasker upgrade imports them.\n`; after `tasker new x`, the next `list` prints no hint.
  - `TestThisRepositorysState` (Review Focus 5) - board with a task, `tasker.storage=board`, no `refs/bugs`: `list` exit 0 with no hint; `upgrade` prints `No git-bug tickets to import.\n`.
- [ ] **Step 2: Run** `go test ./internal/gitbug/ ./internal/cli/ -run 'Ignores|BesideTheBoard|Hint|ThisRepository'` - FAIL.
- [ ] **Step 3: Implement** the open changes, `openObjects`, `UnimportedTickets`, the hint.
- [ ] **Step 4: Remove the storage switch** from `testrepo` and every test (`git grep -n "BoardStorage\|TASKER_TEST_STORAGE\|tasker.storage" -- '*.go'` - no hits but the two `Ignores` tests).
- [ ] **Step 5: Docs** as listed above.
- [ ] **Step 6: Run** `go test ./...` and `go vet ./...` - PASS, clean.
- [ ] **Step 7: Commit** `gitbug: the board is the only storage; hint at unimported git-bug tickets (y2/d1552a7, v1/0581be4, w1/64bdfaf, g3/96560ec)`.

---

### Task 6: The configured git-bug identity comes onto the board

**Files:**
- Modify: `internal/gitbug/identity.go`, `internal/gitbug/identity_test.go`

**Interfaces:**
- Consumes: `convertNodes` (Task 2), `boardStorage.UpdateRef` (a normal board write, so inside a command scope it joins the command's one commit), `optionalRef`.

`Repo.Identity`: when `GetUserIdentity` fails with "not found" and `git-bug.identity` names `<id>` with a local `refs/identities/<id>`: `convertNodes` that one head, `r.board.UpdateRef(ctx, "identities", id, "", nodes[head])` under `interrupt.Hold`, then `GetUserIdentity` again (git-bug's cache `Resolve` reads an entity by id from the storage, index or not) and return its id. `git-bug.identity` is not written. Only when the config is unset, or names an identity found nowhere, does it create one and set the config as today. The doc comment's sentence about `tasker.storage` goes.

- [ ] **Step 1: Write the failing tests:**
  - `TestIdentityCarriesTheConfiguredGitBugIdentity` - `gitbugtest.Ticket` (creates and configures a git-bug identity X); `Open`; `Identity()` returns X; `git config git-bug.identity` still X; the board holds `identities/X` at the converted head.
  - `TestTaskerNewInAGitBugRepoActsAsTheGitBugUser` - same setup, CLI `tasker new t`: the new task's author id (via `Repo` snapshot) is X.
  - `TestIdentityStillCreatedWhenConfigNamesNothing` - `git-bug.identity` set to an id with no ref anywhere: a new identity, config rewritten to it.
- [ ] **Step 2: Run** `go test ./internal/gitbug/ -run Identity` - FAIL.
- [ ] **Step 3: Implement** in `identity.go`.
- [ ] **Step 4: Run** `go test ./...` - PASS.
- [ ] **Step 5: Commit** `gitbug: reuse the configured git-bug identity instead of replacing it (y2/d1552a7)`.

---

## After the plan (finalize-plan, not commit steps)

Re-check against the new code, for the user to cancel or keep: t8/c976083, x3/22e3df5, s5/19b5d77, i0/493812f, e9/899bb76, v4/dda9a24, s7/61c53b0, i9/4322d8f, c6/ff7fd1d (upgrade code they name is gone or rewritten); v1/0581be4 and w1/64bdfaf (done by Task 5); g3/96560ec (items 1 and 4 done here; `trackingTree`/`trackingRefName` left for the sync Y1 plan); g7/dce5b92 re-scoped in the sync design.
