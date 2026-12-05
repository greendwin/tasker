# Board Storage S1 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** With git config `tasker.storage=board`, a repository without old refs keeps its whole board in one commit chain at `refs/tasker/data`; without the setting, nothing changes.

**Architecture:** `internal/gitbug` opens git-bug with `repository.OpenDefault(gitDir, "tasker")` and replaces the `RepoData` of the returned `*repository.ComposedRepo` with `boardStorage`. `boardStorage` maps git-bug's commits onto *node trees* and git-bug's refs onto `head` blobs in sharded per-entity folders of the board tree, and moves `refs/tasker/data` one board commit per write with git-bug's own lock-file compare-and-swap. Board commit objects (author, message) are encoded with go-git and written as loose objects; nothing else bypasses git-bug.

**Tech Stack:** Go 1.26, git-bug v0.12.0 (`repository`, `repository/repotest`, `cache`), `github.com/git-bug/gitconfig` v0.2.0, go-git v5.19.3 (`plumbing/object`, `storage/filesystem`, `storage/filesystem/dotgit`, `go-billy/v5/osfs`), `github.com/ProtonMail/go-crypto/openpgp`.

**Spec:** `docs/superpowers/specs/2026-12-04-board-storage-design.md` — §Which storage a repository uses, §The board ref, §Tree layout, §The storage layer. Out of scope: S2 (command scope / squash), S3 (unreadable entities: hiding, warnings, heal protection), S4 (migration), sync.

## Global Constraints

- Only `internal/gitbug` imports `github.com/git-bug/...` and `github.com/go-git/...` (`isolation_test.go`).
- Windows, Linux, macOS: paths through `path/filepath`; no shell in product code.
- Board ref: `refs/tasker/data` = `GoGitRepo` namespace `"tasker"`, key `"data"`. Move it only with `GoGitRepo.UpdateRef(ctx, "tasker", "data", old, next)` (`old == ""` means "must not exist"); read it with `GoGitRepo.ResolveRef(ctx, "tasker", "data")`.
- Board ref and local storage live in the common git directory (`git rev-parse --git-common-dir`), shared by every worktree.
- New storage only when git config `tasker.storage` == `board`. Any other value or unset: today's code path exactly (`OpenDefault(gitDir, "git-bug")`, no adapter).
- New storage's local storage namespace: `"tasker"` (`<gitdir>/tasker`).
- Entity folder: `<ns>/<key[0:2]>/<key>/` holding `head` (blob `"<node hash>\n"`) and `nodes/<node hash>/`. A key shorter than 2 characters is an error.
- Node tree entries, exactly: `tasker-node` (blob `"1\n"`), `data` (tree), `parents` (blob, one lowercase hex hash per line, each `\n`-terminated; **absent** when there are no parents), `signature` (blob, only when signed).
- Board root: one tree per namespace, nothing else.
- Board commit: author = committer = git config `user.name` / `user.email`, falling back to `tasker` / `tasker@localhost`; first commit has **no** parent, every later one exactly the previous tip; message `tasker: <ns> <short key>` where short key is the first 7 characters, or the whole key when shorter.
- Exact error texts:
  - `tasker: this is a partial clone (cloned with --filter); tasker needs every object locally, so clone it again without --filter`
  - `tasker: this repository stores refs as reftable, which tasker cannot read yet`
  - `tasker: this repository uses SHA-256 object names, which tasker cannot read yet`
  - `tasker: tasker.storage=board is set, but this repository still has tasks in the old storage (refs/bugs, refs/identities); unset tasker.storage until migration is available`
  - `tasker: the board kept changing during this write; try again`
- The whole suite must pass both as `go test ./...` and as `TASKER_TEST_STORAGE=board go test ./...`.

## Review Focus

- **An agent and the TUI write different tasks at the same moment** — both writes land, neither sees an error, the board is one linear chain. Pinned by `TestConcurrentWritesToDifferentEntitiesBothLand` (Task 4).
- **Two processes edit the same task at once** — git-bug's own retry absorbs the conflict; both edits are in the task, and no process's cache holds an edit the ref lacks. Pinned by `TestConcurrentEditsOfOneTaskBothLand` (Task 5).
- **`tasker.storage=board` set globally, then tasker run in a repository that still has old refs** (like this one) — refused with the exact message, nothing written. Pinned by `TestOpenRefusesBoardWithOldRefs` (Task 5).
- **A linked worktree** — sees and extends the same board as the main worktree. Pinned by `TestBoardIsSharedByWorktrees` (Task 5).
- **A node whose marker says version 2** — never read as a valid node. Pinned by `TestReadNodeRejectsUnknownVersion` (Task 1).

---

### Task 1: Node codec

**Files:**
- Create: `internal/gitbug/node.go`
- Test: `internal/gitbug/node_test.go` (package `gitbug`)

**Interfaces:**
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
  const nodeMarker = "tasker-node"
  var errUnknownNodeVersion = errors.New("tasker: node written by a newer tasker")
  func storeNode(ctx context.Context, s objectStore, n node) (repository.Hash, error)
  // readNode: ok false, err nil when h is a tree without a marker; errUnknownNodeVersion
  // (wrapped, naming the version) when the marker is not "1\n".
  func readNode(ctx context.Context, s objectStore, h repository.Hash) (n node, ok bool, err error)
  // nodeSignedData is the canonical bytes a node's signature covers.
  func nodeSignedData(data repository.Hash, parents []repository.Hash) []byte
  ```

- [ ] **Step 1: Write the failing tests** — store objects through `repotest.NewGoGitRepo(t, false)` (a `*repotest.GoGitRepo` embedding `*repository.GoGitRepo`).
  - `TestNodeRoundTrip`: a node with a data tree and parents `[p1, p2]` reads back equal, `ok == true`, parents in order.
  - `TestRootNodeHasNoParentsEntry`: `ReadTree(storeNode(node{Data: d}))` names are exactly `data`, `tasker-node`.
  - `TestSameNodeSameHash`: storing the same node twice (two different repositories) gives the same hash.
  - `TestReadNodeOnPlainTreeIsNotANode`: a tree with one blob `ops` → `ok == false`, `err == nil`.
  - `TestReadNodeRejectsUnknownVersion`: a tree with `tasker-node` = `"2\n"` and a `data` tree → `errors.Is(err, errUnknownNodeVersion)`.
  - `TestNodeSignedDataIsStable`: `nodeSignedData(d, []repository.Hash{p1, p2})` == `"tasker-node 1\ndata " + d + "\nparent " + p1 + "\nparent " + p2 + "\n"`.
- [ ] **Step 2: Run** `go test ./internal/gitbug -run 'TestNode|TestRootNode|TestSameNode|TestReadNode' -v` — Expected: FAIL (undefined: storeNode).
- [ ] **Step 3: Implement** `node.go` per the Interfaces block.
- [ ] **Step 4: Run** the same command — Expected: PASS.
- [ ] **Step 5: Commit**
  ```bash
  git add internal/gitbug/node.go internal/gitbug/node_test.go go.mod go.sum
  git commit -m "feat(gitbug): node trees standing in for git-bug commits (S1)"
  ```

### Task 2: Board tree editing

**Files:**
- Create: `internal/gitbug/boardtree.go`
- Test: `internal/gitbug/boardtree_test.go` (package `gitbug`)

**Interfaces:**
- Consumes: `objectStore`, `node`, `storeNode`, `readNode` (Task 1).
- Produces:
  ```go
  // entityPath is "<ns>/<key[0:2]>/<key>"; error for len(key) < 2.
  func entityPath(ns, key string) (string, error)
  // boardHeads lists the heads of one namespace; root "" (no board) gives an empty map.
  func boardHeads(ctx context.Context, s objectStore, root repository.Hash, ns string) (map[string]repository.Hash, error)
  // boardWithHead sets ns/key's head and copies head and every ancestor node not yet in the
  // entity's nodes/ (walking parents until a node already present). root "" starts empty.
  func boardWithHead(ctx context.Context, s objectStore, root repository.Hash, ns, key string, head repository.Hash) (repository.Hash, error)
  // boardWithout drops ns/key's folder, and any shard or namespace tree left empty;
  // changed is false when there was nothing to drop.
  func boardWithout(ctx context.Context, s objectStore, root repository.Hash, ns, key string) (next repository.Hash, changed bool, err error)
  ```

- [ ] **Step 1: Write the failing tests**
  - `TestBoardWithHeadAddsAncestors`: nodes n1 ← n2 ← n3; `boardWithHead("", "bugs", k, n3)` → `boardHeads("bugs") == {k: n3}`; `nodes/` lists exactly n1, n2, n3.
  - `TestBoardWithHeadStopsAtKnownNodes`: then n4 (parent n3) and merge n5 (parents n4 and a fresh n2'); `nodes/` gains exactly n4, n5, n2'.
  - `TestBoardIsShardedByIdPrefix`: key `"ab12…"` lands at `bugs/ab/ab12…/head`.
  - `TestBoardKeepsOtherNamespaces`: write `bugs/a…`, `identities/b…`, `update-ref/c…`; every namespace's heads intact; root names are exactly `bugs`, `identities`, `update-ref`.
  - `TestBoardWithoutDropsTheFolder`: removing the only `bugs` entity leaves no `bugs` root entry, `changed == true`; removing again → same root, `changed == false`.
  - `TestBoardDepthIsConstant`: a 50-node chain gives 50 entries under `nodes/`, each a direct child.
  - `TestEntityPathRejectsShortKeys`: `entityPath("bugs", "a")` errors.
- [ ] **Step 2: Run** `go test ./internal/gitbug -run 'TestBoard|TestEntityPath' -v` — Expected: FAIL.
- [ ] **Step 3: Implement** `boardtree.go`. Rewrite only the trees on the path from root to the entity folder.
- [ ] **Step 4: Run** — Expected: PASS.
- [ ] **Step 5: Commit**
  ```bash
  git add internal/gitbug/boardtree.go internal/gitbug/boardtree_test.go
  git commit -m "feat(gitbug): sharded board tree with flat per-entity node folders (S1)"
  ```

### Task 3: Board ref and board commits

**Files:**
- Create: `internal/gitbug/boardref.go`
- Test: `internal/gitbug/boardref_test.go` (package `gitbug`)
- Modify: `go.mod`, `go.sum` (go-git becomes direct)

**Interfaces:**
- Produces:
  ```go
  type commitIdentity struct{ Name, Email string }
  type boardRef struct {
      git     *repository.GoGitRepo
      objects *filesystem.ObjectStorage // write-only: board commit objects
      who     commitIdentity
  }
  // openBoardRef: objects = filesystem.NewObjectStorage(dotgit.New(osfs.New(gitDir)),
  // cache.NewObjectLRUDefault()) on the common git dir. No *gogit.Repository is opened.
  func openBoardRef(git *repository.GoGitRepo, gitDir string, who commitIdentity) *boardRef
  // tip returns the board commit and its tree (via git.ReadCommit); both "" when absent.
  func (b *boardRef) tip(ctx context.Context) (commit, tree repository.Hash, err error)
  // commit encodes object.Commit{Author=Committer=b.who at time.Now(), TreeHash, ParentHashes, Message}
  // into a plumbing.MemoryObject and stores it with b.objects. parent "" = no parent.
  func (b *boardRef) commit(ctx context.Context, tree, parent repository.Hash, msg string) (repository.Hash, error)
  // move: GoGitRepo.UpdateRef(ctx, "tasker", "data", old, next).
  func (b *boardRef) move(ctx context.Context, old, next repository.Hash) error
  func boardMessage(ns, key string) string // "tasker: bugs 1a2b3c4"; whole key when shorter than 7
  ```

- [ ] **Step 1: Write the failing tests** (`testrepo.New`, then `repository.OpenGoGitRepo(gitDir, repository.NewRepoConfig(...))` — or open via `OpenDefault` and type-assert, whichever the builder finds shorter)
  - `TestBoardCommitCarriesAuthorAndMessage`: `git log -1 --format=%an%n%ae%n%s <hash>` prints `Test User`, `test@example.com`, the message.
  - `TestFirstBoardCommitHasNoParent`: `commit(tree, "", m)` → `git rev-list --parents -n1 <hash>` prints the hash alone; `git fsck --strict` passes.
  - `TestMoveIsCompareAndSwap`: `move("", c1)` ok; `move("", c2)` → `ErrRefChanged`; `move(c1, c2)` ok; `tip` returns c2 and its tree.
  - `TestBoardMessage`: `("bugs", "1a2b3c4d5")` → `"tasker: bugs 1a2b3c4"`; `("bugs", "k")` → `"tasker: bugs k"`.
- [ ] **Step 2: Run** `go test ./internal/gitbug -run 'TestBoardCommit|TestFirstBoard|TestMove|TestBoardMessage' -v` — Expected: FAIL.
- [ ] **Step 3: Implement** `boardref.go`; `go get github.com/go-git/go-git/v5@v5.19.3 github.com/go-git/go-billy/v5@v5.9.2` (the versions git-bug already pins).
- [ ] **Step 4: Run** — Expected: PASS.
- [ ] **Step 5: Commit**
  ```bash
  git add internal/gitbug/boardref.go internal/gitbug/boardref_test.go go.mod go.sum
  git commit -m "feat(gitbug): authored board commits and compare-and-swap on refs/tasker/data (S1)"
  ```

### Task 4: `boardStorage`, the `RepoData` adapter

**Files:**
- Create: `internal/gitbug/storage.go`
- Test: `internal/gitbug/storage_test.go` (package `gitbug`)

**Interfaces:**
- Consumes: Tasks 1–3.
- Produces:
  ```go
  type boardStorage struct {
      objects *repository.GoGitRepo
      ref     *boardRef
  }
  var _ repository.RepoData = (*boardStorage)(nil)
  func newBoardStorage(objects *repository.GoGitRepo, ref *boardRef) *boardStorage
  const boardRetries = 10
  ```
  Mapping (anything unlisted delegates to `objects`):
  - `StoreCommit(tree, parents...)` → `storeNode`. `StoreSignedCommit` → also `Signature` = detached armored-or-binary signature (builder's choice, round-trips through `ReadCommit`) of `nodeSignedData` when the key is non-nil.
  - `ReadCommit(h)` → `readNode`; not a node → `repository.ErrNotFound`; `Commit{Hash: h, Parents, TreeHash: n.Data}` plus `SignedData`/`Signature` readers when signed.
  - `ReadTree(h)` → node: entries of `n.Data`; otherwise `objects.ReadTree(h)`.
  - `ListCommits(h)` → `h` and its ancestors via `parents`, in the order `GoGitRepo.ListCommits` uses (the conformance suite pins it).
  - `ListRefs(ns)` → `boardHeads` of the tip tree, as `map[key]Hash` with the keys git-bug passed (git-bug's `ListRefs` returns full ref names — match whatever `GoGitRepo.ListRefs` returns, the suite checks it). `ResolveRef` absent → `ErrNotFound`.
  - `UpdateRef(ns, key, old, next)`: up to `boardRetries` rounds: `tip`; current head of ns/key ≠ `old` → `ErrRefChanged`; `boardWithHead` → `ref.commit(tree, tipCommit, boardMessage(ns, key))` → `ref.move(tipCommit, commit)`; `ErrRefChanged` from `move` → next round. Exhausted → the exact retry error.
  - `RemoveRef(ns, key)`: same loop with `boardWithout`; `changed == false` → return nil, no commit.
  - `ListTrackingRefs` → empty map; `ResolveTrackingRef` → `ErrNotFound`; `RemoveTrackingRef` → nil.

- [ ] **Step 1: Write the conformance test** `TestBoardStorageConformance`: subtests running `repotest.RepoDataTest`, `repotest.RepoDataUpdateRefTest`, `repotest.RepoDataSignatureTest`, each on a fresh `boardStorage` over `repotest.NewGoGitRepo(t, false)`.
- [ ] **Step 2: Write the concurrency and shape tests**
  - `TestConcurrentWritesToDifferentEntitiesBothLand`: two `boardStorage`s on one repository; 2 goroutines × 20 `UpdateRef("bugs", distinct 64-hex keys, "", node)`; all nil; `ListRefs("bugs")` has 40 keys; `git rev-list --count refs/tasker/data` is 40 and `git rev-list --merges refs/tasker/data` is empty.
  - `TestConcurrentWritesToOneEntityConflict`: both `UpdateRef("bugs", k, "", different nodes)` concurrently; exactly one returns `ErrRefChanged`.
  - `TestWritesCreateNoPerEntityRefs`: after writes, `git for-each-ref --format=%(refname)` lists only `refs/tasker/data` (plus branches).
  - `TestTrackingRefsAreEmpty`: `ListTrackingRefs("origin", "bugs")` is empty; `ResolveTrackingRef` → `ErrNotFound`.
- [ ] **Step 3: Run** `go test ./internal/gitbug -run 'TestBoardStorage|TestConcurrentWrites|TestWritesCreate|TestTrackingRefs' -v` — Expected: FAIL.
- [ ] **Step 4: Implement** `storage.go`; `go mod tidy` if `repotest` pulls testify into `go.sum`.
- [ ] **Step 5: Run** — Expected: PASS, every conformance subtest included.
- [ ] **Step 6: Commit**
  ```bash
  git add internal/gitbug/storage.go internal/gitbug/storage_test.go go.mod go.sum
  git commit -m "feat(gitbug): RepoData adapter over refs/tasker/data (S1)"
  ```

### Task 5: Opening a repository, and the suite under both storages

**Files:**
- Create: `internal/gitbug/open.go` (moves `open` out of `repo.go`), `internal/gitbug/open_test.go` (package `gitbug_test`)
- Modify: `internal/gitbug/repo.go` (drop `open`, `namespace` const; package comment no longer promises git-bug CLI sharing for the new storage)
- Modify: `internal/testrepo/testrepo.go` (storage switch and helpers)
- Modify tests tied to `refs/bugs`: `internal/gitbug/write_test.go:355-375` and `internal/app/status_test.go:447` (`commitCount` → `testrepo.WriteCount`), `internal/gitbug/delete_test.go:38,70`, `internal/app/delete_test.go:98`

**Interfaces:**
- Consumes: Tasks 3–4.
- Produces:
  ```go
  // gitbug
  var (
      ErrPartialClone  = errors.New("tasker: this is a partial clone (cloned with --filter); tasker needs every object locally, so clone it again without --filter")
      ErrReftable      = errors.New("tasker: this repository stores refs as reftable, which tasker cannot read yet")
      ErrSHA256        = errors.New("tasker: this repository uses SHA-256 object names, which tasker cannot read yet")
      ErrOldRefsOnBoard = errors.New("tasker: tasker.storage=board is set, but this repository still has tasks in the old storage (refs/bugs, refs/identities); unset tasker.storage until migration is available")
  )
  // checkRepoFormat refuses what neither storage can read. cfg from gitconfig.Discover(gitDir) then Load().
  func checkRepoFormat(cfg *gitconfig.Config) error
  // usesBoard: cfg.Value("tasker.storage", "") == "board".
  func usesBoard(cfg *gitconfig.Config) bool
  // hasOldRefs: any refs/bugs/*, refs/identities/*, or refs/remotes/<r>/{bugs,identities}/* for a configured remote.
  func hasOldRefs(ctx context.Context, git *repository.GoGitRepo, remotes map[string]string) (bool, error)

  // testrepo
  // BoardStorage reports TASKER_TEST_STORAGE == "board"; New/NewBare then set tasker.storage=board.
  func BoardStorage() bool
  // WriteCount is how many separate writes built task id, on either storage
  // (old: git rev-list --count refs/bugs/<id>; board: entries under its nodes/ folder).
  func WriteCount(t *testing.T, dir, id string) int
  // TaskStored reports whether task id is still in storage (old: refs/bugs/<id>; board: its folder in refs/tasker/data).
  func TaskStored(t *testing.T, dir, id string) bool
  ```
  `open(dir, source)` in order:
  1. `FindGitDir`; `gitconfig.Discover(gitDir)` + `Load()`; `checkRepoFormat` (`extensions.partialClone` set or any `remote.<name>.promisor` true → `ErrPartialClone`; `extensions.refStorage == "reftable"` → `ErrReftable`; `extensions.objectFormat == "sha256"` → `ErrSHA256`). Runs for both storages.
  2. Not `usesBoard` → today's path, unchanged: `OpenDefault(gitDir, "git-bug")`, cache, source.
  3. `OpenDefault(gitDir, "tasker")`; `composed := repo.(*repository.ComposedRepo)`; `objects := composed.RepoData.(*repository.GoGitRepo)`; `hasOldRefs` (with `composed.GetRemotes()`) true → close, `ErrOldRefsOnBoard`.
  4. Identity from `cfg.Value("user.name", "tasker")` / `cfg.Value("user.email", "tasker@localhost")`; `composed.RepoData = newBoardStorage(objects, openBoardRef(objects, gitDir, who))`; `cache.NewRepoCacheNoEvents(composed, source(gitDir))`.

- [ ] **Step 1: Write the failing tests** in `open_test.go` (each sets `tasker.storage` itself, independent of the env switch)
  - `TestBoardStorageIsOptIn`: no setting → after `Create`, `refs/bugs/<id>` exists and `refs/tasker/data` does not; with `tasker.storage=board` → the reverse.
  - `TestBoardRoundTripsThroughOpen`: with the setting, create a story and a subtask, close, reopen; `Snapshots` shows both with the parent link.
  - `TestBoardCommitsAreOneChain`: three writes → `git log --all --format=%s` has as many lines as `git rev-list --count refs/tasker/data`, every subject starts `tasker: `.
  - `TestConcurrentEditsOfOneTaskBothLand`: two `gitbug.Open` handles on one board repo; goroutines each add a distinct label to the same task 10 times; all calls succeed; a fresh `Open` shows all 20 labels; each handle's own `Snapshots` after its last write shows its own labels.
  - `TestOpenRefusesBoardWithOldRefs`: create a task without the setting, then set it → `Open` returns `ErrOldRefsOnBoard`, `refs/tasker/data` absent. Also with only `refs/remotes/origin/bugs/<x>` present (copy a ref there, delete `refs/bugs/*`, `git remote add origin <url>`).
  - `TestBoardIsSharedByWorktrees`: `git worktree add`; a write from the worktree is visible from the main one, and the board commit's parent is the previous tip.
  - `TestPushedIsFalseOnBoard`: with the setting and a remote `origin` configured, `Pushed(id)` is false for a created task (spec §`move --delete` and "pushed").
  - `TestOpenRefusesPartialClone`: `extensions.partialClone=origin` → `ErrPartialClone` (both storages); likewise `remote.origin.promisor=true`.
  - `TestOpenRefusesReftable`: `git init --ref-format=reftable` → `ErrReftable` (skip when git < 2.45).
  - `TestOpenRefusesSHA256`: `git init --object-format=sha256` → `ErrSHA256`.
- [ ] **Step 2: Run** `go test ./internal/gitbug -run 'TestBoardStorageIsOptIn|TestBoardRoundTrips|TestBoardCommitsAre|TestConcurrentEdits|TestOpenRefuses|TestPushedIsFalse|TestBoardIsShared' -v` — Expected: FAIL.
- [ ] **Step 3: Implement** `open.go` as listed.
- [ ] **Step 4: Add the testrepo switch and helpers**; replace both `commitCount` copies with `testrepo.WriteCount` and the `show-ref refs/bugs/<id>` check with `testrepo.TaskStored`. The two pushed tests (`internal/gitbug/delete_test.go:38`, `internal/app/delete_test.go:98`) start with `if testrepo.BoardStorage() { t.Skip("the board storage has no remote tracking until sync") }`.
- [ ] **Step 5: Run** `go test ./... && TASKER_TEST_STORAGE=board go test ./...` — Expected: both PASS.
- [ ] **Step 6: Run** `go run ./cmd/tasker list` in this checkout — Expected: today's board, unchanged.
- [ ] **Step 7: Commit**
  ```bash
  git add internal/gitbug/open.go internal/gitbug/open_test.go internal/gitbug/repo.go internal/testrepo/testrepo.go internal/gitbug/write_test.go internal/gitbug/delete_test.go internal/app/status_test.go internal/app/delete_test.go
  git commit -m "feat(gitbug): open through the board storage when tasker.storage=board (S1)"
  ```

### Task 6: Change watching on the board ref

**Files:**
- Create: `internal/gitbug/changes.go`
- Modify: `internal/gitbug/open.go` (`OpenWatching` on the board gets the new source), `internal/gitbug/isolation_test.go` (also reject `github.com/go-git/` outside `internal/gitbug`)
- Test: `internal/gitbug/changes_test.go` (package `gitbug`); existing `watch_test.go` must pass under both storages

**Interfaces:**
- Consumes: `boardStorage` (Task 4).
- Produces:
  ```go
  // boardSource turns moves of refs/tasker/data into Changes naming the entities whose
  // head changed, appeared or vanished.
  type boardSource struct {
      inner   repository.ChangeSource // repository.NewAutoSource(gitDir, poll)
      storage *boardStorage
  }
  func (s boardSource) Subscribe(ctx context.Context, namespaces []string) (<-chan repository.Change, error)
  ```
  Subscribes `inner` to `[]string{"tasker"}` (watches `refs/tasker/` and `packed-refs`), remembers the last heads per requested namespace, and on each inner event emits `Change{Keys: ns → changed keys}`; when the board cannot be read, an empty `Change{}`; when nothing in the requested namespaces changed, nothing.

- [ ] **Step 1: Write the failing tests**
  - `TestBoardSourceNamesTheChangedTask`: subscribe to `["bugs"]`; another `boardStorage` writes `bugs/<k>`; the next Change has `Keys["bugs"] == [k]`.
  - `TestBoardSourceIgnoresOtherNamespaces`: a write to `identities/<k>` while subscribed to `["bugs"]` emits nothing within 300 ms.
  - Extend `TestOnlyGitbugPackageImportsGitBug` for `github.com/go-git/`.
- [ ] **Step 2: Run** `go test ./internal/gitbug -run 'TestBoardSource|TestOnlyGitbug' -v` — Expected: FAIL on the source tests.
- [ ] **Step 3: Implement** `changes.go`; the old-storage path keeps `NewAutoSource` as today.
- [ ] **Step 4: Run** `go test ./internal/gitbug && TASKER_TEST_STORAGE=board go test ./internal/gitbug ./internal/tui` — Expected: PASS, every existing watch test included.
- [ ] **Step 5: Commit**
  ```bash
  git add internal/gitbug/changes.go internal/gitbug/changes_test.go internal/gitbug/open.go internal/gitbug/isolation_test.go
  git commit -m "feat(gitbug): watch refs/tasker/data for changes from other processes (S1)"
  ```

### Task 7: Docs and whole-branch check

**Files:**
- Modify: `CHANGELOG.md` (an `## Unreleased` section above 0.4.0), `CLAUDE.md` (testing line)

- [ ] **Step 1: Write the CHANGELOG entry**: "Experimental: with `git config tasker.storage board`, a repository with no tasks yet keeps its whole board in one ref, `refs/tasker/data`, instead of one ref per task. Such a board cannot be shared yet (no sync), and repositories with existing tasks refuse the setting until migration lands. tasker now refuses partial clones, reftable and SHA-256 repositories with a clear message."
- [ ] **Step 2: Add to CLAUDE.md** under a `## Testing` heading: "Run the suite under both storages: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`."
- [ ] **Step 3: Run** `go vet ./... && go test ./... && TASKER_TEST_STORAGE=board go test ./...` — Expected: vet silent, all PASS.
- [ ] **Step 4: Run** `GOOS=windows go build ./... && GOOS=darwin go build ./...` — Expected: success.
- [ ] **Step 5: Smoke-test in a scratch repo**: `git init`, `git config tasker.storage board`, `go run <checkout>/cmd/tasker new "a"`, `add <alias> "b"`, `done <b>`; `git log --all --oneline` shows one chain of `tasker: …` commits; `git for-each-ref` lists `refs/tasker/data` and no `refs/bugs/*`; `git fsck --strict` is clean.
- [ ] **Step 6: Run** `go run ./cmd/tasker list` in this checkout — Expected: today's board, unchanged.
- [ ] **Step 7: Commit**
  ```bash
  git add CHANGELOG.md CLAUDE.md
  git commit -m "docs: opt-in board storage in the changelog; test under both storages (S1)"
  ```
