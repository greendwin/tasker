# Board storage S4: tasker upgrade Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `tasker upgrade` moves a repository from git-bug's per-entity refs onto the board (`refs/tasker/data`), with a backup, a parity check, and safe reruns after an interrupt.

**Architecture:** Conversion happens at the git level in `internal/gitbug`: each old commit becomes one node, all entities go into one staged board commit at `refs/tasker/upgrade`, a second `Repo` opened on that staging ref is compared with the old storage, and only then does the switch run (config, `refs/tasker/data`, one transaction deleting the old refs). `internal/app` wraps it; `internal/cli` adds the verb.

**Tech Stack:** Go, git-bug v0.12.0 (`repository`, `cache`, `entity`), go-git object encoding, the git binary for `bundle`, `config` and `update-ref --stdin`.

**Spec:** `docs/superpowers/specs/2026-12-09-board-storage-s4-design.md` (parent: `2026-12-04-board-storage-design.md` §S4). Story h9/e1deb09 under f3/7a6f984.

## Global Constraints

- Suite: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`; plus `go vet ./...` and `GOOS=windows go build ./... && GOOS=darwin go build ./...` at the end.
- Paths through `filepath`; git subprocesses as `gc.go` runs them (`exec.Command("git", "--git-dir="+gitDir, …)`).
- Error texts start with `tasker: `.
- Name tasks as `alias/id` in commit messages; commit steps never change a ticket's status.
- Backup path: `<gitdir>/tasker/backup-<UTC yyyymmdd-hhmmss>.bundle`. Staging ref: `refs/tasker/upgrade`. Tracking boards: `refs/tasker/remotes/<remote>/data`. Throwaway cache namespace: `tasker-upgrade` (removed afterwards).
- Board commit message for the conversion: `tasker upgrade: <n> tasks, <m> identities from the old storage` + newline.
- Upgrade tests build old-storage repositories explicitly (unset `tasker.storage`), so they run the same under both suite modes.

## Review Focus

1. A history with a git-bug merge commit (an entity edited on two clones and merged): nodes come out parents first, every commit once, and git-bug reads the board entity back — Task 3 test `TestConvertMergeHistoryParentsFirst`.
2. Rerun after the user's old binary wrote to `refs/bugs` between parity and delete: the rerun converts the new state and completes, nothing lost — Task 6 test `TestUpgradeRerunAfterOldStorageChanged`.
3. Global `tasker.storage=board` with old refs in the repo: upgrade still runs (it never goes through `usesBoard`) — Task 5 test `TestUpgradeWithGlobalBoardSetting`.
4. A task created on the old storage with comments, labels, a category and a parent: everything shows the same after upgrade through the CLI — Task 7 test `TestUpgradeEndToEnd`.
5. Running `tasker upgrade` twice in a row: second run says "Already on the board." and changes nothing — Task 5 test `TestUpgradeTwiceIsNoop`.

---

### Task 1: The board ref name is a parameter

**Files:**
- Modify: `internal/gitbug/boardref.go`, `internal/gitbug/open.go`, `internal/gitbug/storage.go` (error texts naming `boardRefName`)
- Test: `internal/gitbug/boardref_test.go`

**Interfaces:**
- Produces: `boardRef` gains fields `ns, key string`; `openBoardRef(git, gitDir, configDir)` keeps meaning `refs/tasker/data`; new `openBoardRefAt(git *repository.GoGitRepo, gitDir, configDir, ns, key string) *boardRef`; `(*boardRef).name() string` (`"refs/"+ns+"/"+key`) used in error texts. `tip`, `move` use the fields.
- Produces: `openBoard(dir string, ref func(git *repository.GoGitRepo, gitDir, configDir string) *boardRef, cacheNamespace string) (*Repo, error)` — the board branch of `open` factored out, without the `usesBoard` and old-refs checks, no change source. `open` calls the same internals for the ordinary board.

- [ ] **Step 1: Write the failing test** `TestBoardStorageOnAnotherRef`: in a board repo create a task, `git update-ref refs/tasker/upgrade refs/tasker/data`, `git update-ref -d refs/tasker/data`; `openBoard(dir, at("tasker","upgrade"), "tasker-upgrade")` → `Snapshots()` holds the task; `refs/tasker/data` still absent; `<gitdir>/tasker-upgrade` exists.
- [ ] **Step 2: Run** `go test ./internal/gitbug -run TestBoardStorageOnAnotherRef` — Expected: FAIL (undefined `openBoard`).
- [ ] **Step 3: Implement** the fields, `openBoardRefAt`, `name()`, and `openBoard`; `open`'s board branch keeps its checks and then shares the code.
- [ ] **Step 4: Run** `go test ./internal/gitbug && TASKER_TEST_STORAGE=board go test ./internal/gitbug` — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "gitbug: the board ref name is a parameter (h9/e1deb09)"`

### Task 2: Pushed state from tracking boards

**Files:**
- Modify: `internal/gitbug/storage.go:261-271`
- Test: `internal/gitbug/delete_test.go`, `internal/cli/delete_test.go`

**Interfaces:**
- Produces: `ResolveTrackingRef(remote, ns, key)` reads `refs/tasker/remotes/<remote>/data` (absent → `ErrNotFound`), then `boardHead(…, ns, key)` (`""` → `ErrNotFound`). `ListTrackingRefs(remote, ns)` → `boardHeads` of that tree. `RemoveTrackingRef` stays `nil`. Helper `trackingTree(ctx, remote) (repository.Hash, error)` resolving the ref through `s.ref.git`.

- [ ] **Step 1: Write the failing tests**: `TestBoardPushedFromTrackingBoard` (board repo, remote `origin` configured, tasks a and b; tracking ref `refs/tasker/remotes/origin/data` = a commit whose tree holds only a's entity, built with `git update-ref` from a copy of the board taken after creating a — `Pushed(a)` true, `Pushed(b)` false); `TestBoardPushedNoTrackingBoard` (no tracking ref → false, no error). In cli: `TestMoveDeleteRefusesTaskOnTrackingBoard` (board only, `requireBoard`) — `move --delete a` prints the already-pushed refusal.
- [ ] **Step 2: Run** `TASKER_TEST_STORAGE=board go test ./internal/gitbug ./internal/cli -run 'Pushed|TrackingBoard'` — Expected: FAIL (`Pushed(a)` false).
- [ ] **Step 3: Implement** as in Interfaces.
- [ ] **Step 4: Run** the full suite under both storages — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "gitbug: the board reads pushed state from refs/tasker/remotes/<r>/data (h9/e1deb09)"`

### Task 3: Converting old entities into one board tree

**Files:**
- Create: `internal/gitbug/convert.go`
- Test: `internal/gitbug/convert_test.go`

**Interfaces:**
- Consumes: `storeNode`, `boardWithHead` (existing).
- Produces:
  - `var ErrSignedHistory = errors.New("tasker: the old storage holds signed commits, which the board cannot keep")`
  - `type oldHeads map[string]map[string]repository.Hash` — namespace (`"bugs"`, `"identities"`) → key → commit.
  - `convert(ctx context.Context, git *repository.GoGitRepo, heads oldHeads, nodes map[repository.Hash]repository.Hash) (root repository.Hash, err error)` — `nodes` maps old commit → node and is shared between calls (local, then each tracking set). Returns a `*SignedError` (wraps `ErrSignedHistory`, field `IDs []string`, sorted, every entity with a signed commit) before writing anything when any commit in any walked history has a signature; conversion first walks every history, then stores.
  - `oldHeadsOf(ctx, git, prefix string) (oldHeads, error)` — `prefix` `""` reads `refs/bugs`, `refs/identities`; `"remotes/<r>/"` reads the tracking ones.

Walk (the one algorithm the tests do not pin): iterative post-order from the head; for a commit, visit its parents in `Commit.Parents` order first; a commit already in `nodes` or on the visited set is skipped; on leaving a commit, `storeNode(node{Data: c.TreeHash, Parents: mapped parents})`.

- [ ] **Step 1: Write the failing tests**:
  - `TestConvertIsDeterministic`: an old-storage repo A with tasks (create, label, comment); repo B gets A's history by `git fetch <A> 'refs/bugs/*:refs/bugs/*' 'refs/identities/*:refs/identities/*'` → `convert` in A and in B gives the same `root`.
  - `TestConvertMergeHistoryParentsFirst`: entity edited in two clones, fetched and merged with git-bug `MergeAll` → `convert` → open the root as a board (`openBoard` on a test ref) → the snapshot equals the old one; node count equals commit count.
  - `TestConvertRefusesSignedHistory`: point `refs/bugs/<id>` at a go-git commit with `PGPSignature: "x"` whose parent is the real head → `errors.As(err, &signed)` with `signed.IDs == []string{id}`; no tree or ref written (`git for-each-ref refs/tasker` empty).
- [ ] **Step 2: Run** `go test ./internal/gitbug -run TestConvert` — Expected: FAIL (undefined `convert`).
- [ ] **Step 3: Implement** `convert` and `oldHeadsOf` in `convert.go`.
- [ ] **Step 4: Run** the same — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "gitbug: convert old git-bug histories into board nodes, parents first (h9/e1deb09)"`

### Task 4: Parity check

**Files:**
- Create: `internal/gitbug/parity.go`
- Test: `internal/gitbug/parity_test.go`

**Interfaces:**
- Consumes: `openBoard` (Task 1), `Repo.Snapshots`.
- Produces:
  - `var ErrParity = errors.New("tasker: the converted board does not match the old storage")`; `*ParityError{Diffs []string}` wrapping it, `Error()` lists the first 5 diffs then `and N more`.
  - `checkParity(ctx context.Context, old, staged *Repo, tracking map[string]trackingPair) error` where `trackingPair{heads oldHeads; root repository.Hash; nodes map[repository.Hash]repository.Hash}`.
  - Compares, per spec step 4: the same entity ids; readable vs unreadable with the same `Newer`; for bugs the same operation ids in order (`snap.Operations[i].Id()`), the same `toTaskSnapshot`, and the same create author (`snap.Author.Id()`); for identities the same name, email, login, avatar URL and last-modification lamport; for each tracking pair the same ids, and each head in `root` equals `nodes[old head]`.
  - Each diff reads `<ns> <id[:7]>: <field>` (e.g. `bugs 1a2b3c4: title`).

- [ ] **Step 1: Write the failing tests**: `TestParityMatchesAConversion` (convert, stage, open, check → nil); `TestParityCatchesADroppedOperation` (test seam: rewrite one entity's head in the staged tree to its parent's node → `ErrParity`, diff names `bugs <id>: operations`); `TestParityCatchesAMissingEntity`; `TestParityKeepsUnreadable` (old entity damaged with `testrepo.Damage`-style corruption on the old storage → unreadable on both → nil).
- [ ] **Step 2: Run** `go test ./internal/gitbug -run TestParity` — Expected: FAIL.
- [ ] **Step 3: Implement** `checkParity`.
- [ ] **Step 4: Run** the same — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "gitbug: parity check between the old storage and a converted board (h9/e1deb09)"`

### Task 5: Upgrade, first run and the state table

The code added a fourth state, `Finished` (an earlier run had deleted the old refs); the stop-at-delete row expects it, not `AlreadyOnBoard`.

**Files:**
- Create: `internal/gitbug/upgrade.go`
- Test: `internal/gitbug/upgrade_test.go`

**Interfaces:**
- Consumes: Tasks 1–4.
- Produces:
  - `type UpgradeResult struct { State UpgradeState; Tasks, Identities int; Remotes []string; Backup string }`; `type UpgradeState int` with `NothingToUpgrade`, `AlreadyOnBoard`, `Upgraded`.
  - `func Upgrade(dir string) (UpgradeResult, error)`.
  - `var ErrBoardBesideOldRefs = errors.New("tasker: a board already exists beside old refs")`.
  - Test seam: `var upgradeStep = func(step string) error { return nil }` called after each named step (`"backup"`, `"merge"`, `"convert"`, `"parity"`, `"config"`, `"switch"`, `"delete"`), and `SetUpgradeStepForTest(f) (restore func())`.
- Steps and table exactly as the spec's "What it finds" and "The steps". Upgrade opens the old storage with `repository.OpenDefault(gitDir, oldNamespace)` + `openCache` directly, never through `usesBoard`. Backup: `git bundle create <path> <every old ref>` (refs passed on stdin with `--stdin`). Merge: for each remote holding old tracking refs, skip entities whose local copy `Snapshots` lists as unreadable, `MergeAll` the rest; any `MergeStatusInvalid`/`MergeStatusError` → error listing ids. Commit author: `readIdentity(configDir)`. Config: `git config --local tasker.storage board` unless the local file already has it. Delete: `git update-ref --stdin` with `start`, `delete <ref> <old>` per ref, `prepare`, `commit`.
  - Step order is the spec's after the builder-check: config (5) before switch (6).

- [ ] **Step 1: Write the failing tests**:
  - `TestUpgradeConvertsTheOldStorage`: old repo with 3 tasks (one with a comment, labels, a parent) → `Upgraded`, `Tasks==3`, `Identities==1`; `git for-each-ref` shows `refs/tasker/data` and no `refs/bugs`, `refs/identities`, `refs/tasker/upgrade`; `git config --local tasker.storage` == `board`; the backup file exists and `git bundle list-heads` lists 4 refs; `gitbug.Open` → same snapshots as before.
  - `TestUpgradeNothingToUpgrade` (fresh repo → `NothingToUpgrade`, no backup written).
  - `TestUpgradeTwiceIsNoop` (second run → `AlreadyOnBoard`, `refs/tasker/data` unchanged).
  - `TestUpgradeAlreadyOnBoardSetsConfig` (board exists, config unset → set).
  - `TestUpgradeRefusesBoardBesideOldRefs` (board created first, then an old ref written with `git update-ref` → `ErrBoardBesideOldRefs`, nothing changed).
  - `TestUpgradeWithGlobalBoardSetting` (`GIT_CONFIG_GLOBAL` file with `tasker.storage=board`, old refs → `Upgraded`).
  - `TestUpgradeMergesAndConvertsTracking`: clone B of repo A both old storage; B fetches A's `refs/bugs/*` into `refs/remotes/origin/bugs/*` (and identities); edit one task in A only → upgrade B → B's board holds A's edit; `refs/tasker/remotes/origin/data` exists; `Pushed` true for A's tasks, false for a task created only in B.
  - `TestUpgradeAbortsOnSignedHistory` → `ErrSignedHistory`; old refs intact; `git for-each-ref refs/tasker` empty; config unset; backup exists.
- [ ] **Step 2: Run** `go test ./internal/gitbug -run TestUpgrade` — Expected: FAIL (undefined `Upgrade`).
- [ ] **Step 3: Implement** `Upgrade` in `upgrade.go`.
- [ ] **Step 4: Run** the full suite under both storages — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "gitbug: tasker upgrade converts the old storage onto the board (h9/e1deb09)"`

### Task 6: Interrupts and reruns

**Files:**
- Modify: `internal/gitbug/upgrade.go`
- Test: `internal/gitbug/upgrade_test.go`

**Interfaces:**
- Consumes: `upgradeStep` seam (Task 5).
- Produces: rerun rows of the table: staging present → steps 2–8 again with step 6's CAS from the staging commit (or from absent); old refs gone + staging present → steps 7–8 (delete staging) and, if `refs/tasker/data` absent, point it at staging first. `var ErrOldStorageChanged = errors.New("tasker: the old storage changed during the upgrade; close other tasker sessions and run tasker upgrade again")`, returned when the delete transaction fails because a ref moved.

- [ ] **Step 1: Write the failing tests**:
  - `TestUpgradeResumesAfterEachStep`: table over `backup, merge, convert, parity, config, switch, delete`; the seam returns an error at that step; then `Upgrade` again with no seam → `Upgraded` (or `AlreadyOnBoard` after `delete`), final state as in `TestUpgradeConvertsTheOldStorage`; snapshots unchanged.
  - `TestCommandsRefusedMidUpgrade`: stop after `config` → `gitbug.Open` fails with `ErrOldRefsOnBoard` whose text says to run `tasker upgrade`.
  - `TestUpgradeRerunAfterOldStorageChanged`: seam at `switch` writes a label to a task through a raw old-storage open (`repository.OpenDefault` + `cache`), then lets the step proceed → `ErrOldStorageChanged`, old refs intact; rerun → `Upgraded`, the label is on the board.
- [ ] **Step 2: Run** `go test ./internal/gitbug -run 'TestUpgradeResumes|TestCommandsRefusedMid|TestUpgradeRerun'` — Expected: FAIL.
- [ ] **Step 3: Implement** the rerun rows and the transaction failure mapping.
- [ ] **Step 4: Run** the full suite under both storages — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "gitbug: tasker upgrade resumes after an interrupt (h9/e1deb09)"`

### Task 7: The tasker upgrade verb, refusal text and docs

**Files:**
- Create: `internal/app/upgrade.go`, `internal/cli/upgrade.go`
- Modify: `internal/gitbug/open.go` (`oldRefsError`), `internal/cli/root.go` (AddCommand), `README.md` (§Importing and §Where the tasks live), `CHANGELOG.md` (Unreleased), `docs/superpowers/specs/2026-12-04-board-storage-design.md` §S4 ("noticed and warned about" → "refused with the way out; see 2026-12-09-board-storage-s4-design.md")
- Test: `internal/cli/upgrade_test.go`, `internal/gitbug/open_test.go`

**Interfaces:**
- Consumes: `gitbug.Upgrade`, `UpgradeResult`.
- Produces: `app.Upgrade(dir string) (gitbug.UpgradeResult, error)`; `newUpgradeCmd(e *env) *cobra.Command` (`Use: "upgrade"`, `Args: cobra.NoArgs`, short help "Move this repository's tasks onto the board").
- Output (stdout): `Nothing to upgrade.` / `Already on the board.` / for `Upgraded`:
  ```
  Upgraded 3 tasks and 1 identity onto the board.
  Tracking boards: origin
  Backup: <path>
  ```
  (the tracking line only when `Remotes` is non-empty; singular/plural by count).
- `oldRefsError`: no board → ends `Run tasker upgrade to move them onto the board.`; board present → `The board already exists. If these are leftovers, delete them with git update-ref -d <ref>; the backup from tasker upgrade is in <gitdir>/tasker/.`; staging ref at the board's commit → `Run tasker upgrade to finish the upgrade.`

- [ ] **Step 1: Write the failing tests**: `TestUpgradeEndToEnd` (old repo; `new`, `add` under it, `cat new`, filing, a comment via the git-bug cache — then `upgrade` prints the summary; `list --all` and `view` output byte-identical to before); `TestUpgradeVerbNothingToUpgrade`; `TestOldRefsErrorTexts` (three cases above).
- [ ] **Step 2: Run** `go test ./internal/cli ./internal/gitbug -run 'Upgrade|OldRefsError'` — Expected: FAIL.
- [ ] **Step 3: Implement** the verb, `app.Upgrade`, the refusal texts; update README (what upgrade does, the backup, rerun after an interrupt; `.tasker/` import still future), CHANGELOG, spec §S4 line.
- [ ] **Step 4: Run** `go vet ./... && go test ./... && TASKER_TEST_STORAGE=board go test ./... && GOOS=windows go build ./... && GOOS=darwin go build ./...` — Expected: vet silent, all PASS, builds succeed.
- [ ] **Step 5: Commit** `git commit -m "cli: tasker upgrade; old-refs refusal points at it; docs (h9/e1deb09)"`
