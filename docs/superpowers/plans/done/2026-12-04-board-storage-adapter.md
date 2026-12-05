# Board Storage Adapter Implementation Plan

> **Superseded (2026-12-04)** by `2026-12-04-board-storage-design.md`; slice S1 is
> `2026-12-04-board-storage-s1.md`. Not executed; kept for reference only.

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** tasker stores every task and identity in one commit chain, `refs/tasker/board`, through a git-bug `RepoData` adapter; no new per-entity ref is ever written.

**Architecture:** `internal/gitbug` opens git-bug with `repository.OpenDefault(gitDir, "tasker")` and replaces the `RepoData` field of the returned `*repository.ComposedRepo` with `boardStorage`. `boardStorage` maps git-bug's refs onto `head` blobs in per-entity folders of the board tree, maps git-bug's commits onto *node trees*, and moves `refs/tasker/board` one commit per write with a compare-and-swap. Board commits are written with a go-git handle of tasker's own (git-bug's commits carry no author or message). A repository that still has legacy `refs/bugs/*` and no board keeps opening the old way until slice 2 (migration) lands.

**Tech Stack:** Go 1.26, git-bug v0.12.0 (`repository`, `repository/repotest`, `cache`), go-git v5 (becomes a direct dependency), `github.com/ProtonMail/go-crypto/openpgp` for node signatures.

**Spec:** `docs/superpowers/specs/2026-12-04-task-storage-and-sync-design.md` (§Storage layout, §The board branch, made harmless, §The adapter). Out of scope here: §Sync and `RepoRemote` (slice 3), §Migration (slice 2), TUI sync (slice 4).

## Global Constraints

- Only `internal/gitbug` imports `github.com/git-bug/...` and `github.com/go-git/...` (`isolation_test.go` already guards git-bug; extend it to go-git in Task 6).
- Windows, Linux, macOS: paths through `path/filepath`; no POSIX shell in product code.
- Local board ref: `refs/tasker/board` = git-bug namespace `"tasker"`, key `"board"` (use `GoGitRepo.UpdateRef/ResolveRef` with those, which gives git's lock-file compare-and-swap).
- Remote branch name: git config `tasker.sync.branch`, default `tasker/board`; tracking ref `refs/remotes/<remote>/<branch>`.
- Sync remote: git config `tasker.sync.remote`, else `origin` if configured, else the only remote, else none.
- git-bug local storage directory: `<gitdir>/tasker` (was `<gitdir>/git-bug`).
- Node tree entries, exactly: `tasker-node` (blob, content `1\n`), `data` (tree), `parents` (blob, one lowercase hex hash per line, `\n`-terminated, empty blob when none), `signature` (blob, only when signed).
- Entity folder entries: `head` (blob, hex hash + `\n`) and one tree per node, named by the node hash.
- Board root entries: `README.md` plus one tree per namespace. Never any other root file.
- tasker never writes a ref under `refs/heads/`.
- Board commit author/committer: git config `user.name` / `user.email`, falling back to `tasker` / `tasker@localhost`.

## Review Focus

- **An agent and the TUI writing different tasks at the same moment** — both writes must land; neither may get an error. Pinned by `TestConcurrentWritesToDifferentTasksBothLand` (Task 4).
- **A fresh clone that has fetched `origin/tasker/board` but has no local board** — must show the fetched tasks, and the first write must extend that chain (its parent is the fetched tip). Pinned by `TestOpenSeedsBoardFromTrackingRef` (Task 5).
- **This repository itself, which still has 133 legacy `refs/bugs/*`** — `go run ./cmd/tasker list` must keep showing them until slice 2. Pinned by `TestOpenKeepsLegacyStorageUntilMigrated` (Task 5).
- **One task on the board that this build cannot read** — every command still works and warns once on stderr. Pinned by `TestSnapshotsSkipsAnUnreadableTask` (Task 7) and `TestListWarnsAboutUnreadableTasks` (Task 7).
- **`git log --all` after a few writes** — shows board commits only (one chain), no node trees as commits, and no `refs/bugs/*` is created. Pinned by `TestWritesCreateNoPerEntityRefs` (Task 5).

---

### Task 1: Node codec

**Files:**
- Create: `internal/gitbug/node.go`
- Test: `internal/gitbug/node_test.go` (package `gitbug`, internal)

**Interfaces:**
- Consumes: `*repository.GoGitRepo` for object reads and writes.
- Produces:
  ```go
  // objectStore is the part of git-bug's RepoData the board code writes through.
  type objectStore interface {
      StoreData(ctx context.Context, data []byte) (repository.Hash, error)
      ReadData(ctx context.Context, hash repository.Hash) (io.ReadCloser, error)
      StoreTree(ctx context.Context, mapping []repository.TreeEntry) (repository.Hash, error)
      ReadTree(ctx context.Context, hash repository.Hash) ([]repository.TreeEntry, error)
  }
  type node struct {
      Data      repository.Hash
      Parents   []repository.Hash
      Signature []byte // nil when unsigned
  }
  func storeNode(ctx context.Context, s objectStore, n node) (repository.Hash, error)
  // readNode reads tree h; ok is false (and err nil) when h is a tree but not a node.
  func readNode(ctx context.Context, s objectStore, h repository.Hash) (n node, ok bool, err error)
  // nodeSignedData is the canonical bytes a node's signature covers.
  func nodeSignedData(data repository.Hash, parents []repository.Hash) []byte
  ```

- [ ] **Step 1: Write the failing tests** — open a repo with `repotest.NewGoGitRepo(t, false)` and take its `RepoData.(*repository.GoGitRepo)`.
  - `TestNodeRoundTrip`: store a node with a data tree and two parents; `readNode` returns `ok == true` and an equal `node` (parents in order).
  - `TestNodeWithoutParentsHasEmptyParentsBlob`: `ReadTree(storeNode(...))` has exactly the entries `data`, `parents`, `tasker-node`; reading `parents` gives `""`.
  - `TestReadNodeOnPlainTreeIsNotANode`: a tree with one blob `ops` → `ok == false`, `err == nil`.
  - `TestNodeSignedDataIsStable`: `nodeSignedData(d, []Hash{p1, p2})` equals `"tasker-node 1\ndata " + d + "\nparent " + p1 + "\nparent " + p2 + "\n"`.
- [ ] **Step 2: Run** `go test ./internal/gitbug -run 'TestNode|TestReadNode' -v` — Expected: FAIL (undefined: storeNode).
- [ ] **Step 3: Implement** `node.go` as the Interfaces block says. A tree is a node iff it has a `tasker-node` blob entry; a marker whose content is not `1\n` is reported as an error `unknown node format %q` (the caller treats the entity as unreadable).
- [ ] **Step 4: Run** the same command — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "feat(gitbug): node trees standing in for git-bug commits"`

### Task 2: Board tree editing

**Files:**
- Create: `internal/gitbug/board.go`
- Test: `internal/gitbug/board_test.go` (internal)

**Interfaces:**
- Consumes: `objectStore`, `storeNode`, `readNode` (Task 1).
- Produces:
  ```go
  const boardReadme = "README.md"
  // emptyBoard is a board tree holding only the README.
  func emptyBoard(ctx context.Context, s objectStore) (repository.Hash, error)
  // boardHeads lists the entity heads of one namespace; root "" means no board.
  func boardHeads(ctx context.Context, s objectStore, root repository.Hash, ns string) (map[string]repository.Hash, error)
  // boardWithHead sets ns/key's head and adds head and every ancestor node not yet in the
  // entity's folder (walking parents until a node already present). root "" starts from emptyBoard.
  func boardWithHead(ctx context.Context, s objectStore, root repository.Hash, ns, key string, head repository.Hash) (repository.Hash, error)
  // boardWithout drops ns/key's folder; a missing folder is not an error.
  func boardWithout(ctx context.Context, s objectStore, root repository.Hash, ns, key string) (repository.Hash, error)
  ```
- README content (exact copy):
  ```
  # tasker board

  This branch holds the task board of this repository, written by tasker
  (https://github.com/greendwin/tasker). It is not code: do not merge it into
  another branch. Leave it with `git switch -`.

  To hide it from CI rules, rulesets or graph views, exclude `tasker/**`.
  ```

- [ ] **Step 1: Write the failing tests**
  - `TestBoardWithHeadAddsAncestors`: nodes n1 ← n2 ← n3 (each `storeNode` with the previous as parent); `boardWithHead(.., "", "bugs", "k", n3)` → `boardHeads(.., "bugs")` is `{"k": n3}` and the entity folder lists `head`, n1, n2, n3.
  - `TestBoardWithHeadStopsAtKnownNodes`: after the above, add n4 (parent n3) and a merge node n5 (parents n4 and a fresh n2'); the folder gains exactly n4, n5, n2'.
  - `TestBoardKeepsOtherNamespacesAndReadme`: write `bugs/a` then `identities/b` then `update-ref/c`; each namespace's heads are intact and the root's entries are `README.md`, `bugs`, `identities`, `update-ref`.
  - `TestBoardWithoutDropsTheFolder`: removing `bugs/a` leaves `bugs/` absent from heads (`map{}`), and removing it again returns the same root without error.
  - `TestBoardDepthIsConstant`: a chain of 50 nodes yields a folder of 51 entries, and every node is a direct child of the folder.
- [ ] **Step 2: Run** `go test ./internal/gitbug -run TestBoard -v` — Expected: FAIL.
- [ ] **Step 3: Implement** `board.go`. Tree entry order is whatever git-bug's `StoreTree` produces (it sorts).
- [ ] **Step 4: Run** — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "feat(gitbug): board tree with flat per-entity node folders"`

### Task 3: Board ref and board commits

**Files:**
- Create: `internal/gitbug/boardref.go`
- Test: `internal/gitbug/boardref_test.go` (internal)
- Modify: `go.mod` (go-git direct)

**Interfaces:**
- Consumes: nothing from earlier tasks.
- Produces:
  ```go
  type commitIdentity struct{ Name, Email string }
  type boardRef struct {
      git *repository.GoGitRepo
      gg  *gogit.Repository // opened with DetectDotGit and EnableDotGitCommonDir
      who commitIdentity
  }
  // tip returns the board commit and its tree; both "" when refs/tasker/board is absent.
  func (b *boardRef) tip(ctx context.Context) (commit, tree repository.Hash, err error)
  // commit writes a board commit (author = committer = b.who, time.Now()).
  func (b *boardRef) commit(ctx context.Context, tree repository.Hash, parents []repository.Hash, msg string) (repository.Hash, error)
  // move is a compare-and-swap of refs/tasker/board from old ("" = absent) to next;
  // repository.ErrRefChanged when it moved meanwhile.
  func (b *boardRef) move(ctx context.Context, old, next repository.Hash) error
  // trackingTip returns the commit and tree of refs/remotes/<remote>/<branch>; "" when absent.
  func (b *boardRef) trackingTip(remote, branch string) (commit, tree repository.Hash, err error)
  func openBoardRef(git *repository.GoGitRepo, workDir string, who commitIdentity) (*boardRef, error)
  ```

- [ ] **Step 1: Write the failing tests** (use `testrepo.New` and `repository.OpenGoGitRepo`)
  - `TestBoardCommitCarriesAuthorAndMessage`: `commit(tree, nil, "bugs 1a2b3c4")` → `git log -1 --format=%an%n%ae%n%s <hash>` prints `Test User`, `test@example.com`, `bugs 1a2b3c4`.
  - `TestMoveIsCompareAndSwap`: `move("", c1)` ok; `move("", c2)` → `ErrRefChanged`; `move(c1, c2)` ok; `tip` returns c2 and its tree.
  - `TestTrackingTipReadsTheRemoteBranch`: `git update-ref refs/remotes/origin/tasker/board <c1>` → `trackingTip("origin", "tasker/board")` returns c1; for `"upstream"` returns `""` and no error.
  - `TestBoardRefWorksFromALinkedWorktree`: `git worktree add` a second worktree; a `boardRef` opened there sees the `tip` written from the main one.
- [ ] **Step 2: Run** `go test ./internal/gitbug -run 'TestBoardCommit|TestMove|TestTrackingTip|TestBoardRefWorks' -v` — Expected: FAIL.
- [ ] **Step 3: Implement** `boardref.go`; `go get github.com/go-git/go-git/v5@v5.19.3` (keep the version git-bug pins).
- [ ] **Step 4: Run** — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "feat(gitbug): board ref with authored commits and compare-and-swap"`

### Task 4: `boardStorage`, the `RepoData` adapter

**Files:**
- Create: `internal/gitbug/storage.go`
- Test: `internal/gitbug/storage_test.go` (internal)

**Interfaces:**
- Consumes: Tasks 1–3.
- Produces:
  ```go
  type boardStorage struct {
      objects *repository.GoGitRepo
      ref     *boardRef
      remotes func() (map[string]string, error) // git-bug's GetRemotes
      branch  string
  }
  var _ repository.RepoData = (*boardStorage)(nil)
  func newBoardStorage(objects *repository.GoGitRepo, ref *boardRef, remotes func() (map[string]string, error), branch string) *boardStorage
  // boardRetries bounds the compare-and-swap retries of one write.
  const boardRetries = 10
  ```
  Method mapping (everything not listed delegates to `objects`):
  - `StoreCommit(tree, parents...)` → `storeNode(node{Data: tree, Parents: parents})`.
  - `StoreSignedCommit(tree, key, parents...)` → as above with `Signature` = `openpgp.DetachSign` of `nodeSignedData(tree, parents)` when `key != nil`.
  - `ReadCommit(h)` → `readNode`; not a node → `repository.ErrNotFound`. `Commit{Hash: h, Parents, TreeHash: n.Data}`, plus `SignedData`/`Signature` readers when signed.
  - `ReadTree(h)` → node: the entries of `n.Data`; otherwise `objects.ReadTree(h)`.
  - `ListCommits(h)` → `h` and all ancestors via `parents`, oldest first (same order contract as `GoGitRepo.ListCommits`).
  - `ListRefs(ns)`, `ResolveRef(ns, key)` → `boardHeads` of the current tip tree; absent → `ErrNotFound`.
  - `UpdateRef(ns, key, old, next)`: loop up to `boardRetries`: read tip; current head of ns/key ≠ `old` → `ErrRefChanged`; `boardWithHead` → `ref.commit(tree, [tip], ns+" "+key[:7])` → `ref.move(tip, commit)`; `ErrRefChanged` from `move` → retry. Exhausted → `fmt.Errorf("tasker: the board kept changing during this write; try again")`.
  - `RemoveRef(ns, key)`: same loop with `boardWithout`, message `"remove "+ns+" "+key[:7]`; nothing to remove → no commit.
  - `ListTrackingRefs(remote, ns)`, `ResolveTrackingRef(remote, ns, key)` → `boardHeads` of `ref.trackingTip(remote, s.branch)`'s tree.
  - `RemoveTrackingRef` → no-op, returns nil (tracking refs move only by fetching).

- [ ] **Step 1: Write the conformance test** `TestBoardStorageConformance`: for each of `repotest.RepoDataTest`, `repotest.RepoDataUpdateRefTest`, `repotest.RepoDataSignatureTest`, run it in a subtest against a fresh `boardStorage` over `repotest.NewGoGitRepo(t, false)`.
- [ ] **Step 2: Write the concurrency tests**
  - `TestConcurrentWritesToDifferentTasksBothLand`: two `boardStorage` values on one repository; 2 goroutines × 20 `UpdateRef("bugs", distinct keys, "", node)`; every call returns nil; `ListRefs("bugs")` has 40 keys; `git rev-list --count refs/tasker/board` is 40.
  - `TestConcurrentWritesToOneTaskConflict`: both storages `UpdateRef("bugs", "k", "", different nodes)`; exactly one returns `ErrRefChanged`.
  - `TestTrackingRefsReadTheTrackingBoard`: a board with `bugs/k`; `git update-ref refs/remotes/origin/tasker/board refs/tasker/board`; `ResolveTrackingRef("origin", "bugs", "k")` returns k's head; `"upstream"` → `ErrNotFound`.
- [ ] **Step 3: Run** `go test ./internal/gitbug -run 'TestBoardStorage|TestConcurrent|TestTrackingRefs' -v` — Expected: FAIL.
- [ ] **Step 4: Implement** `storage.go`.
- [ ] **Step 5: Run** — Expected: PASS, including every conformance subtest.
- [ ] **Step 6: Commit** `git commit -m "feat(gitbug): RepoData adapter over refs/tasker/board"`

### Task 5: Open through the board

**Files:**
- Modify: `internal/gitbug/repo.go` (`open`, `Repo`, package comment about sharing data with the git-bug CLI)
- Create: `internal/gitbug/syncconfig.go`, `internal/gitbug/open_test.go` (package `gitbug_test`)
- Modify: `internal/gitbug/delete.go` (doc comments only: tracking board, not `refs/remotes/<remote>/bugs/<id>`)
- Modify tests that assume `refs/bugs/<id>`: `internal/gitbug/delete_test.go:37`, `internal/gitbug/write_test.go:363`, `internal/app/delete_test.go:98`, `internal/app/status_test.go:447`
- Modify: `internal/cli/root.go:106` help text and `internal/cli/root_test.go:27`

**Interfaces:**
- Consumes: Tasks 3–4.
- Produces:
  ```go
  const defaultSyncBranch = "tasker/board"
  // syncBranch is tasker.sync.branch, or defaultSyncBranch. cfg is
  // composed.RepoConfig.Config().Read() (*gitconfig.Config from github.com/git-bug/gitconfig).
  func syncBranch(cfg *gitconfig.Config) string
  // syncRemote is tasker.sync.remote, else "origin" when configured, else the only
  // remote; "" when none can be chosen.
  func syncRemote(cfg *gitconfig.Config, remotes map[string]string) string
  // ErrPartialClone: tasker refuses partial clones.
  var ErrPartialClone = errors.New("tasker: this is a partial clone (cloned with --filter); tasker needs every object locally, so clone it again without --filter")
  // ErrReftable: go-git cannot read git's reftable ref storage.
  var ErrReftable = errors.New("tasker: this repository stores refs as reftable, which tasker cannot read yet")
  ```
  `open(dir, source)` becomes, in order:
  1. `FindGitDir`; refuse a partial clone (`extensions.partialClone` set, or any `remote.<name>.promisor = true`) with `ErrPartialClone`, and `extensions.refStorage = reftable` with `ErrReftable`.
  2. **Legacy (temporary, removed by slice 2):** if `refs/bugs/*` or `refs/identities/*` exist and `refs/tasker/board` does not, open exactly as today (`OpenDefault(gitDir, "git-bug")`, no adapter). Mark it `// Legacy storage until tasker upgrade migrates it (f3, slice 2).`
  3. `OpenDefault(gitDir, "tasker")`; take `composed := repo.(*repository.ComposedRepo)` and `objects := composed.RepoData.(*repository.GoGitRepo)`.
  4. Build `boardRef` (identity from `composed.GetUserName()`/`GetUserEmail()`, fallback `tasker`/`tasker@localhost` on error or empty) and `boardStorage` with `syncBranch`.
  5. **Seed:** board absent, `syncRemote` non-empty and its tracking tip present → `move("", trackingCommit)`; `ErrRefChanged` is ignored (someone else wrote first).
  6. `composed.RepoData = storage`, then `cache.NewRepoCacheNoEvents` as today. `Repo.git` keeps the composed repo, so `Pushed` reads tracking heads through the adapter unchanged.

- [ ] **Step 1: Write the failing tests** in `open_test.go`
  - `TestWritesCreateNoPerEntityRefs`: `Create` two tasks; `git for-each-ref` lists `refs/tasker/board` and nothing under `refs/bugs/` or `refs/identities/`; `git log --all --format=%s` has exactly as many lines as `git rev-list --count refs/tasker/board`.
  - `TestBoardHasReadmeAndNamespaces`: after one `Create`, `git ls-tree --name-only refs/tasker/board` is `README.md`, `bugs`, `identities`.
  - `TestOpenSeedsBoardFromTrackingRef`: clone A writes a task; in repo B (`git remote add origin <A>`; `git fetch origin refs/tasker/board:refs/remotes/origin/tasker/board`), `Open` shows A's task; B `Create`s one; `git rev-parse refs/tasker/board^` in B equals A's tip.
  - `TestOpenSeedsFromConfiguredRemoteAndBranch`: as above with `tasker.sync.remote=up` and `tasker.sync.branch=meta/board`.
  - `TestOpenKeepsLegacyStorageUntilMigrated`: create a legacy task with the test helper `gitbug.CreateLegacyTaskForTest(t, dir, title)` (new, in `export_test.go`: `repository.OpenDefault(gitDir, "git-bug")` + `cache.NewRepoCacheNoEvents` + `Bugs().New(title, "")`, i.e. git-bug's own storage). Then `gitbug.Open` lists that title, a `Create` through it writes `refs/bugs/<id>`, and `refs/tasker/board` does not exist.
  - `TestOpenRefusesPartialClone`: `git config extensions.partialClone origin` → `Open` returns `ErrPartialClone`; same for `remote.origin.promisor true`.
  - `TestOpenRefusesReftable`: `git init --ref-format=reftable` (skip when the installed git is older than 2.45) → `Open` returns `ErrReftable`.
  - Unit tests for `syncRemote`: no remotes → `""`; `{origin, up}` → `origin`; `{up}` → `up`; `{a, b}` → `""`; configured `b` → `b`.
- [ ] **Step 2: Run** `go test ./internal/gitbug -run 'TestWrites|TestBoardHas|TestOpen|TestSyncRemote' -v` — Expected: FAIL.
- [ ] **Step 3: Implement** `open` as listed above, and `syncconfig.go`.
- [ ] **Step 4: Update the `refs/bugs/<id>` tests**:
  - `commitCount` (both copies): count node folders instead — `git ls-tree --name-only refs/tasker/board:bugs/<id>` lines minus 1 (the `head` entry). Keep the doc comment's meaning: number of separate writes.
  - Pushed tests: replace `update-ref refs/remotes/origin/bugs/<id> refs/bugs/<id>` with `update-ref refs/remotes/origin/tasker/board refs/tasker/board`.
  - `TestRemoveDropsTheTask`: assert `git cat-file -e refs/tasker/board:bugs/<id>` fails.
  - Help text: `"A task is a git-bug entity kept on the board, refs/tasker/board, so the task list\n"`-style rewording; root test wants `"refs/tasker/board"`.
- [ ] **Step 5: Run** `go test ./...` — Expected: PASS (the whole existing suite now runs on board storage).
- [ ] **Step 6: Run** `go run ./cmd/tasker list` in this checkout — Expected: the current board (legacy path), unchanged.
- [ ] **Step 7: Commit** `git commit -m "feat(gitbug): open tasks through the board; seed fresh clones; refuse partial clones"`

### Task 6: Change watching on the board ref

**Files:**
- Create: `internal/gitbug/changes.go`
- Modify: `internal/gitbug/repo.go` (`OpenWatching` passes the new source), `internal/gitbug/isolation_test.go` (go-git guard)
- Test: `internal/gitbug/watch_test.go` (existing tests must pass unchanged), `internal/gitbug/changes_test.go` (internal)

**Interfaces:**
- Consumes: `boardStorage` (Task 4).
- Produces:
  ```go
  // boardSource turns changes of refs/tasker/board into Changes naming the entities
  // whose head moved.
  type boardSource struct {
      inner   repository.ChangeSource // repository.NewAutoSource(gitDir, poll)
      storage *boardStorage
  }
  func (s boardSource) Subscribe(ctx context.Context, namespaces []string) (<-chan repository.Change, error)
  ```
  It subscribes `inner` to `[]string{"tasker"}` (the directory of `refs/tasker/board` plus packed-refs), keeps the last seen heads per requested namespace, and on each inner event emits `Change{Keys: ns → keys whose head changed, appeared or vanished}`; if reading the board fails, it emits an empty `Change{}` (meaning "compare everything").
- [ ] **Step 1: Write the failing test** `TestBoardSourceNamesTheChangedTask` (internal): subscribe to `["bugs"]`, write `bugs/a` through another `boardStorage`; the next Change has `Keys["bugs"] == ["a"]`.
- [ ] **Step 2: Extend** `TestOnlyGitbugPackageImportsGitBug` to also reject `github.com/go-git/` outside `internal/gitbug`.
- [ ] **Step 3: Run** `go test ./internal/gitbug -run 'TestBoardSource|TestOnlyGitbug' -v` — Expected: FAIL on the source test.
- [ ] **Step 4: Implement** `changes.go`; in the legacy path of `open` keep `NewAutoSource` as today.
- [ ] **Step 5: Run** `go test ./internal/gitbug -v -run 'Watch|Changed|BoardSource|OnlyGitbug'` — Expected: PASS, including every existing `watch_test.go` test.
- [ ] **Step 6: Commit** `git commit -m "feat(gitbug): watch the board ref for changes from other processes"`

### Task 7: Unreadable tasks are skipped, with a warning

**Files:**
- Modify: `internal/gitbug/repo.go` (`Snapshots`, new `Unreadable`)
- Modify: `internal/app/app.go` (`Unreadable`)
- Create: `internal/cli/open.go`; modify the 8 `app.Open(e.dir)` call sites in `internal/cli/{move,view,cat,order,status,new,list,edit}.go` to call it
- Test: `internal/gitbug/unreadable_test.go`, `internal/cli/unreadable_test.go`

**Interfaces:**
- Produces:
  ```go
  // gitbug: ids of tasks the last Snapshots call could not load, sorted.
  func (r *Repo) Unreadable() []string
  // app: how many tasks the last Reload skipped.
  func (a *App) Unreadable() int
  // cli: app.Open plus the one-line warning.
  func openApp(e *env) (*app.App, error)
  ```
  Warning (stderr, exact): `tasker: warning: %d task(s) on the board need a newer tasker and are not shown\n`. The TUI shows nothing yet (slice 4 adds it to the status bar).
- Test fixture `plantUnreadable(t, dir) string` (in each test file, git binary only): after one `Create`, write a node tree (`tasker-node` = `1\n`, `data` = an empty tree, `parents` = empty blob) with `git mktree`, an entity folder `head` + that node, insert it as `bugs/<64 hex zeros but last digit 1>` into the board tree, `git commit-tree -p refs/tasker/board`, `git update-ref refs/tasker/board`. Returns the planted id.
- [ ] **Step 1: Write the failing tests**
  - `TestSnapshotsSkipsAnUnreadableTask`: `Snapshots` returns the one good task and no error; `Unreadable()` is `[planted id]`.
  - `TestListWarnsAboutUnreadableTasks`: `cli.Run([]string{"list"}, ...)` exits 0, stdout lists the good task, stderr is exactly the warning with `1`.
- [ ] **Step 2: Run** `go test ./internal/gitbug ./internal/cli -run Unreadable -v` — Expected: FAIL.
- [ ] **Step 3: Implement**: `Snapshots` records ids whose `Resolve` fails and continues; `App.Reload` keeps the count; `openApp` prints when it is non-zero.
- [ ] **Step 4: Run** `go test ./...` — Expected: PASS.
- [ ] **Step 5: Commit** `git commit -m "feat: skip tasks this build cannot read, with a warning"`

### Task 8: Whole-branch check

- [ ] **Step 1: Run** `go vet ./... && go test ./...` — Expected: no output from vet, all PASS.
- [ ] **Step 2: Run** `GOOS=windows go build ./... && GOOS=darwin go build ./...` — Expected: success.
- [ ] **Step 3: Smoke-test in a scratch repo**: `git init`, `go run <checkout>/cmd/tasker new "a"`, `... add <alias> "b"`, `... done <b>`, then `git log --all --oneline` shows 3+ board commits on one chain and `git for-each-ref` lists only `refs/tasker/board` (plus `HEAD`'s branch if any).
- [ ] **Step 4: Run** `go run ./cmd/tasker list` in this checkout — Expected: the existing board, unchanged (legacy path).
