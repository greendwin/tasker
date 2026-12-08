# Hardening wave: storage Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Group 2 of the hardening wave: git config read as git reads it in a linked worktree (z6/978a86f, b0/455c5e4), `gc.auto` read as git reads it (w5/7b0dee6), a damaged entity no longer fails `Open` on a fresh cache (f2/80d82cf), and the board storage's edge cases (g5/25ee985).

**Architecture:** One `loadConfig(dir)` in `internal/gitbug` replaces the three `gitconfig.Discover(gitDir)` blocks; it discovers from the worktree root, while objects, refs and `<gitdir>/tasker` stay in the common git dir. `openCache` calls a tolerant `ensureClocks` before git-bug's cache opens, so git-bug always finds usable clocks and never runs its own strict scan. The edge cases are local fixes in `storage.go`, `node.go`, `boardtree.go`, `boardref.go`.

**Tech Stack:** Go, git-bug v0.12.0 (`repository`, `util/lamport`, `cache`), `github.com/git-bug/gitconfig` v0.2.0, the `git` binary in test helpers.

**Spec:** `docs/superpowers/specs/2026-12-08-hardening-wave-design.md` §Group 2 (parent: `2026-12-04-board-storage-design.md` §S3 known limits).

## Global Constraints

- Windows, Linux, macOS: paths via `path/filepath`; only `internal/gitbug` imports git-bug, gitconfig and go-git (`isolation_test.go`).
- The board ref, the objects and the local storage `<gitdir>/tasker` live in the **common** git dir, shared by every worktree; only the config is read from the worktree.
- Clock names are git-bug's: `bugs-create`, `bugs-edit` (`fmt.Sprintf("%s-create", bug.Namespace)`, `"%s-edit"`). Identities have no clocks.
- Error texts start with `tasker: `; errors about the board ref name `refs/tasker/data`.
- Suite: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`. Board-only tests use `newRepo(t, "board")` (`gitbug_test`) or `newBoardRepo(t)` (`gitbug`).
- Commit messages name tickets as `alias/id`; no commit step changes a ticket's status.

## Review Focus

1. **tasker run from a subdirectory of a linked worktree** — the worktree's config is still the one read. Test in Task 1 (`TestWorktreeSubdirReadsTheWorktreeConfig`).
2. **A bare repository** (no `.git` entry anywhere above) — the config is still found, from the git dir. Test in Task 1 (`TestBareRepoReadsItsConfig`).
3. **The only task on the board is damaged and the cache is gone** — `Open` succeeds, the clocks start at 1, and a new task can be created. Test in Task 4 (`TestFreshCacheWithOnlyADamagedTaskStillWrites`).
4. **Two processes open a fresh cache at once** — both opens succeed (the rebuild is the same create-then-witness git-bug uses). Test in Task 4 (`TestConcurrentFreshOpensBothSucceed`, goroutines).
5. **`gc.auto` written as a bare key or junk** (`[gc]\n\tauto`, `auto = lots`) — no error, git's default threshold. Test in Task 3 (`TestGCAutoReadsAsGitDoes`).

---

### Task 1: One config loader, read from the worktree (z6/978a86f, b0/455c5e4)

**Files:**
- Create: `internal/gitbug/config.go`, `internal/gitbug/config_test.go` (`package gitbug_test`)
- Modify: `internal/gitbug/open.go` (`open`, `checkRepoFormat`), `internal/gitbug/scope.go` (`readIdentity`, `begin`), `internal/gitbug/gc.go` (`gcAuto`, `collect`), `internal/gitbug/boardref.go` (`boardRef`, `openBoardRef`), `internal/gitbug/storage.go` (`write`)

**Interfaces:**
- Produces:
  - `func loadConfig(dir string) (*gitconfig.Config, error)` — `dir` is any directory inside a worktree, or a git dir. It walks up from `filepath.Abs(dir)` to the nearest directory holding a `.git` entry (file or folder) and calls `gitconfig.Discover` on that directory; with none found it uses `repository.FindGitDir(dir)`. Errors: `tasker: reading the git config of <dir>: <err>`.
  - `boardRef.configDir string` — the directory `loadConfig` is given for this repository; `openBoardRef(git *repository.GoGitRepo, gitDir, configDir string) *boardRef`.
  - `readIdentity(configDir string)` and `gcAuto(configDir string)` take the config dir; `collect` still counts `objects/17` in `gitDir`.

- [ ] **Step 1: Write the failing tests** in `config_test.go`, each with `git commit --allow-empty` in the main worktree and `git worktree add <t.TempDir()>/wt`:
  - `TestWorktreeConfigPicksTheStorage`: `git config extensions.worktreeConfig true`; `git -C wt config --worktree tasker.storage board`; `create(t, wt, "x")` → `git for-each-ref refs/tasker/data` is non-empty and `refs/bugs/` is empty.
  - `TestWorktreeSubdirReadsTheWorktreeConfig`: as above, but `create` from `wt/sub` (a new folder) → same.
  - `TestWorktreeAuthorFromWorktreeConfig`: board set in the common config; `extensions.worktreeConfig true`; `git -C wt config --worktree user.name "WT User"`; `create(t, wt, "x")` → `git log -1 --format=%an refs/tasker/data` is `WT User`.
  - `TestIncludeIfOnBranchMatchesTheWorktree`: `wt` on branch `side`; a file holding `[tasker]\n\tstorage = board\n`; `git config includeIf.onbranch:side.path <file>` → `create(t, wt, "x")` writes `refs/tasker/data`.
  - `TestBareRepoReadsItsConfig`: `testrepo.NewBare(t)`, `git config tasker.storage board` in it → `create` writes `refs/tasker/data`.
  - `TestOpenRefusesImplicitPartialClone` (in `open_test.go` beside `TestOpenRefusesPartialClone`): append `[extensions]\n\tpartialClone\n` to `.git/config` → `errors.Is(err, gitbug.ErrPartialClone)`.

- [ ] **Step 2: Run** `go test ./internal/gitbug/ -run 'Worktree|IncludeIf|BareRepoReadsItsConfig|ImplicitPartialClone'` — expected: FAIL (storage, author or refusal wrong).

- [ ] **Step 3: Implement `loadConfig`** and use it in `open` (on `dir`), `readIdentity` and `gcAuto` (on `boardRef.configDir`); delete the three `Discover`+`Load` blocks. In `checkRepoFormat`, `extensions.partialClone` refuses when it is present in the local or worktree scope at all, valueless or empty included (a `repoEntry`-style lookup beside `repoValue`).

- [ ] **Step 4: Run** the Step 2 tests, then the suite — expected: PASS.

- [ ] **Step 5: Commit**
```bash
git add internal/gitbug
git commit -m "fix(gitbug): read git config from the worktree, one loader for open, identity and gc (z6/978a86f, b0/455c5e4)"
```

### Task 2: Scope tidying from b0 (b0/455c5e4)

**Files:**
- Modify: `internal/gitbug/storage.go` (`write`), `internal/gitbug/scope.go` (`Unsquashable`)
- Test: `internal/gitbug/storage_test.go` (`package gitbug`), `internal/gitbug/scope_test.go`

**Interfaces:**
- Consumes: `readIdentity(configDir)` from Task 1.
- Produces: `func (s *boardStorage) markUnsquashable()` — sets `cur.unsquashable` under `mu` when a scope is open; `Repo.Unsquashable` calls it.

- [ ] **Step 1: Write the failing tests**
  - `TestUnscopedWriteThatChangesNothingReadsNoIdentity` (`storage_test.go`): `s := openStorage(t, newBoardRepo(t))`; then append `[bad` to `.git/config`; `s.write(ctx, "bugs", "ab12", func(root repository.Hash) (repository.Hash, bool, error) { return root, false, nil })` → `nil`.
  - `TestScopeSquashesACommandIntoOneCommit`: replace the trimmed `cat-file -p` check with the raw object from `git cat-file commit refs/tasker/data` read **without trimming** (a `gitRaw` helper beside `gitOut`): it ends with `"\n\ntasker: done x\n"` and not with `"\n\n"`.

- [ ] **Step 2: Run** `go test ./internal/gitbug/ -run 'ChangesNothingReadsNoIdentity|ScopeSquashesACommand'` — expected: the first FAILS (config error); the second passes already and pins the behaviour.

- [ ] **Step 3: Implement**: in `write`, read the identity outside a scope only after `edit` reports `changed`, once per call (not once per retry round); `Repo.Unsquashable` calls `markUnsquashable`.

- [ ] **Step 4: Run** the suite — expected: PASS.

- [ ] **Step 5: Commit**
```bash
git add internal/gitbug
git commit -m "refactor(gitbug): unscoped writes read the author only when they write; Unsquashable through the scope (b0/455c5e4)"
```

### Task 3: `gc.auto` as git reads it (w5/7b0dee6)

**Files:**
- Modify: `internal/gitbug/gc.go` (`gcAuto`)
- Test: `internal/gitbug/gc_test.go` (`package gitbug`)

**Interfaces:**
- Consumes: `loadConfig` from Task 1.

- [ ] **Step 1: Write the failing tests**
  - `TestGCAutoReadsAsGitDoes`: table over the `gc.auto` written into a repo's `.git/config` → `gcAuto(dir)`: `6k` → 6144, `1m` → 1048576, `1g` → 1073741824, `0` → 0, `lots` → `defaultGCAuto`, a bare `[gc]\n\tauto` key → `defaultGCAuto`; never an error.
  - `TestCollectAtTheThreshold`: `r, _, calls := gcRepo(t, "1k", 4)` (1024/256 = 4) → `r.board.collect()` makes no `runGC` call; write a fifth file into `objects/17` → `collect()` makes one call. `collect` is called directly, so no write adds objects of its own.

- [ ] **Step 2: Run** `go test ./internal/gitbug/ -run 'GCAuto|CollectAtTheThreshold'` — expected: FAIL (`6k` reads as default).

- [ ] **Step 3: Implement**: `gcAuto` uses `cfg.Int("gc.auto", defaultGCAuto)`; any error gives `defaultGCAuto`.

- [ ] **Step 4: Run** the Step 2 tests — expected: PASS.

- [ ] **Step 5: Commit**
```bash
git add internal/gitbug
git commit -m "fix(gitbug): gc.auto takes k/m/g suffixes; the threshold is pinned (w5/7b0dee6)"
```

### Task 4: tasker rebuilds the clocks, skipping damaged entities (f2/80d82cf)

**Files:**
- Create: `internal/gitbug/clocks.go`, `internal/gitbug/clocks_test.go` (`package gitbug`)
- Modify: `internal/gitbug/open.go` (`openCache`), `internal/testrepo/testrepo.go` (`Damage`), `docs/superpowers/specs/2026-12-04-board-storage-design.md` §S3 (the clock known limit), `docs/superpowers/specs/2026-12-07-board-storage-s3-design.md` (the same limit, if it states it)

**Interfaces:**
- Produces:
  - `func ensureClocks(ctx context.Context, repo repository.Repo) error` — does nothing when `bugs-create` and `bugs-edit` are both usable (exists, and `Time()` does not fail with `lamport.ErrClockNotExist` or `lamport.ErrClockCorrupt`). Otherwise it reads the clocks of every head `repo.ListRefs(ctx, "bugs")` returns, skipping any entity whose clocks cannot be read, and for each clock calls `repo.GetOrCreateClock(name, max(t, 1))` then `Witness(t)` (git-bug's `rebuildClock`).
  - `func entityClocks(ctx context.Context, repo repository.Repo, head repository.Hash) (create, edit lamport.Time, err error)` — git-bug's `readClockNoCheck`: the head commit's `create-clock-<n>` / `edit-clock-<n>` tree entries, then first parents down to the root for the creation time; an error when a commit or tree cannot be read, an entry does not parse, or either time is 0.
  - `openCache` calls `ensureClocks` before `cache.NewRepoCacheNoEvents`, on both storages; its error is `tasker: rebuilding the task clocks of <gitDir>: <err>`.

- [ ] **Step 1: Change `testrepo.Damage`** to write the junk tree **without** the `edit-clock-1` entry, and drop the comment explaining it.

- [ ] **Step 2: Write the failing tests** in `clocks_test.go` (both storages via `testrepo.New`):
  - `TestFreshCacheOpensWithADamagedTask`: `a, b` created; `Damage(a)`; `DropCache` → `Snapshots` gives `[b]` and unreadable `[{ID: a}]`.
  - `TestCorruptClockIsRebuiltPastADamagedTask`: `a, b` created and opened once; `Damage(a)`; overwrite the `bugs-edit` clock file under the local storage (`<gitdir>/git-bug` or `<gitdir>/tasker`) with junk → `Open` succeeds, `Snapshots` as above.
  - `TestRebuiltClocksCoverTheReadableTasks`: after `DropCache` and `Open`, `r.git.GetClock("bugs-edit")` and `"bugs-create"` are ≥ the times `entityClocks` reads for `b`.
  - `TestFreshCacheWithOnlyADamagedTaskStillWrites`: one task, damaged, `DropCache` → `Open` succeeds and `Create("new", "", nil)` succeeds.
  - `TestConcurrentFreshOpensBothSucceed`: two tasks, `DropCache`, two goroutines `Open` at once → both succeed.
  - `TestSnapshotsReportsANeverLoadedDamagedEntity` (existing, `unreadable_test.go`) keeps passing with the new `Damage`.

- [ ] **Step 3: Run** `go test ./internal/gitbug/ -run 'FreshCache|CorruptClock|RebuiltClocks|ConcurrentFreshOpens|NeverLoaded'` — expected: FAIL (`Open` fails: "edit lamport time not set").

- [ ] **Step 4: Implement** `clocks.go` and the `openCache` call.

- [ ] **Step 5: Run** the suite, both storages — expected: PASS.

- [ ] **Step 6: Update the specs**: in the board storage spec §S3 replace the "Known limit: whenever a clock file is missing or corrupt…" bullet with one line: when a clock file is missing or corrupt, tasker rebuilds the clocks before git-bug opens, skipping entities it cannot read, so a damaged entity is a stub on a fresh cache too (f2/80d82cf). Same in the S3 design doc wherever it records that limit.

- [ ] **Step 7: Commit**
```bash
git add internal/gitbug internal/testrepo docs/superpowers/specs
git commit -m "fix(gitbug): tasker rebuilds the clocks, so a damaged task never fails Open on a fresh cache (f2/80d82cf)"
```

### Task 5: Board storage edge cases (g5/25ee985)

**Files:**
- Modify: `internal/gitbug/storage.go` (`ReadCommit`), `internal/gitbug/node.go` (`readNode`), `internal/gitbug/unreadable.go` (`markerIsNewer`), `internal/gitbug/boardtree.go` (`entityPath`, `boardHeads`, `boardHead`), `internal/gitbug/boardref.go` (`tip`)
- Test: `internal/gitbug/storage_test.go`, `internal/gitbug/node_test.go`, `internal/gitbug/boardtree_test.go` (all `package gitbug`)

**Interfaces:**
- Produces: `var errBadEntityName` (text `tasker: bad entity name`), wrapped with the namespace and key quoted.

- [ ] **Step 1: Write the failing tests**
  - `TestReadCommitOnABlobIsNotFound`: store a blob → `s.ReadCommit(ctx, blob)` is `repository.ErrNotFound` (as `GoGitRepo.ReadCommit` answers).
  - `TestMarkerFolderIsNotANode`: a tree holding a **tree** named `tasker-node` and a `data` tree → `readNode` gives `ok == false, err == nil`; `markerIsNewer` on it gives `newer == false, ok == true`.
  - `TestEntityPathRefusesBadNames`: `("", "ab12")`, `("bu/gs", "ab12")`, `("bugs", "ab/12")`, `("bugs", "ab\x0012")`, `("bugs", "ab\n12")`, `("bu\tgs", "ab12")` → `errors.Is(err, errBadEntityName)`; `("bugs", "ab12")` still gives `bugs/ab/ab12`.
  - `TestBrokenBoardRefNamesTheRef`: point `refs/tasker/data` at a blob with `git update-ref` → `s.ListRefs(ctx, "bugs")` fails and the error contains `refs/tasker/data`.
  - `TestMalformedHeadNamesTheEntity`: a board commit (git plumbing, as `testrepo.boardCommit` builds one) whose `bugs/ab/ab12…/head` blob is `junk\n` → `ListRefs` fails; the error contains `refs/tasker/data` and the entity key.

- [ ] **Step 2: Run** `go test ./internal/gitbug/ -run 'ReadCommitOnABlob|MarkerFolder|EntityPathRefuses|BrokenBoardRef|MalformedHead'` — expected: FAIL.

- [ ] **Step 3: Implement**:
  - `ReadCommit`: a hash that is not a tree is `repository.ErrNotFound` (match the error `GoGitRepo.ReadTree` gives for a non-tree object, or check the object type first).
  - `readNode` and `markerIsNewer`: a `tasker-node` entry counts only when it is a blob; otherwise the tree is not a node.
  - `entityPath`: refuse an empty namespace, `/`, and any byte below 0x20 or 0x7f in namespace or key, besides the existing short-key check.
  - `tip`: errors wrapped as `tasker: refs/tasker/data: <err>`.
  - `boardHeads` / `boardHead`: a head blob that is not 40 lowercase hex characters (after trimming the newline) is `tasker: refs/tasker/data: entity <ns>/<key>: malformed head "<text>"`; a read error of an entity's tree or head names `<ns>/<key>` the same way.

- [ ] **Step 4: Run** the suite, both storages — expected: PASS.

- [ ] **Step 5: Commit**
```bash
git add internal/gitbug
git commit -m "fix(gitbug): board storage edge cases: blob commits, marker type, entity names, errors naming the ref (g5/25ee985)"
```
