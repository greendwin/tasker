# Board storage S3 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Entities this build cannot read (newer format, or damaged) are skipped without being touched, the readable tasks linked to them keep their links, and they show as `??` rows in a virtual `needs a newer tasker` group (k7/0c85d8f).

**Architecture:** The board storage hides newer-format entities from git-bug while listing heads and records them; `Repo.Snapshots` returns them together with damaged entities as `[]task.Unreadable`. `task.NewBoardWith` adds one stub `*Task` per unreadable id, so every tree walk works unchanged; `Board.Resolve` refuses stubs, which is the one place writes are refused. Render draws the stubs in a virtual group after `(uncategorized)`; the CLI prints warnings at the end of `Run`, the TUI in its status bar.

**Tech Stack:** Go, git-bug v0.12.0 (`repository`, `cache`), cobra, bubbletea, the `git` binary in test helpers.

**Spec:** `docs/superpowers/specs/2026-12-07-board-storage-s3-design.md` (parent: `2026-12-04-board-storage-design.md` §S3, §Testing).

## Global Constraints

- Windows, Linux, macOS: paths via `path/filepath`; only `internal/gitbug` imports git-bug and go-git (`isolation_test.go`). Test helpers may run `git`.
- This build's node version is `1`; any other `tasker-node` content is "newer format". A missing marker is damage, not newer.
- Nothing this build writes changes an unreadable entity's folder; no repair ever names a stub; no automatic status change writes to a stub.
- Stubs: `Unreadable != nil`, empty title and alias, `StatusPending`, no parent, no order key, roots, sorted by id.
- Exact texts: group header `needs a newer tasker`, annotated `1 task` / `N tasks`; stub row `?? <id7>` (newer) or `?? <id7> cannot be read` (damaged); refusal `<id7> needs a newer tasker` / `<id7> cannot be read`; CLI warnings `tasker: warning: 1 task needs a newer tasker` / `tasker: warning: N tasks need a newer tasker` (newer only, no line when 0), then one `tasker: warning: task <id7> cannot be read: <error>` per damaged entity (`: <error>` omitted when there is none); identity refusal `tasker: this board needs a newer tasker: identity <id7> uses a newer format`.
- Suite: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`; board-only tests skip unless `testrepo.BoardStorage()` (or use `newRepo(t, "board")` in `internal/gitbug`).
- Commit messages name tasks as `alias/id`; no commit step changes a ticket's status.

## Review Focus

1. **An entity a newer tasker rewrote after this build indexed it** (the `<gitdir>/tasker` cache holds it at an old commit, the board head is now a `2` node): must be a "newer" stub, not "cannot be read", and must not fail the read. Test in Task 3 (`TestSnapshotsReportsAnIndexedEntityThatTurnedNewer`).
2. **A task deleted by another process between cache load and read** (in `AllIds()`, no ref any more): silently absent, not a damaged stub. Test in Task 3 (`TestSnapshotsSkipsAVanishedTask`).
3. **`done` on a readable subtask whose parent is a stub, with the subtask's own parent chain needing a pull-back**: the subtask changes, nothing is written to the stub, no error. Test in Task 4 (`TestPullBackStopsAtAStub`).
4. **A prefix that matches both a stub and a readable task**: ambiguous, listing the stub as `<id> (needs a newer tasker)`. Test in Task 1 (`TestAmbiguousPrefixNamesAStub`).
5. **The TUI marks a stub and a readable task, then a status key**: the whole batch is refused, nothing written. Test in Task 6 (`TestBatchWithAStubIsRefused`).

---

### Task 1: Stubs in `task.Board`

**Files:**
- Create: `internal/task/unreadable.go`, `internal/task/unreadable_test.go`
- Modify: `internal/task/task.go` (field), `internal/task/board.go` (`NewBoardWith`, `dropUnknownParents`, `healAheadParents`, `fillMissingOrderKeys`, new `PullChain`), `internal/task/resolve.go`, `internal/task/category.go` (`ResolveCategory`), `internal/task/alias.go` if it walks titles/aliases of every task

**Interfaces:**
- Produces:
  - `type Unreadable struct { ID string; Newer bool; Reason string }` — `Newer` false means damaged; `Reason` is the load error text, "" when none.
  - `Task.Unreadable *Unreadable` — nil on every readable task.
  - `func NewBoardWith(snaps []Snapshot, unreadable []Unreadable) *Board`; `NewBoard(snaps)` stays and calls it with nil.
  - `Board.FiledUnder map[string][]*Task` — stub id → readable root stories whose `t:cat:` names it, sorted (Ord, ID); those stories get `CatID = UnreadableGroup`.
  - `const UnreadableGroup = "needs a newer tasker"` — the `CatID` / group key of the virtual group (cannot collide with a hex id).
  - `func (b *Board) Stubs() []*Task` — stubs in id order.
  - `var ErrUnreadable = errors.New("task: unreadable")`; `type UnreadableError struct{ Task *Task }` with `Error()` = `<id7> needs a newer tasker` or `<id7> cannot be read`, and `Is(ErrUnreadable)`.
  - `func (b *Board) PullChain(id string) []*Task` — `Ancestors(id)` cut before the first stub.

- [ ] **Step 1: Write the failing tests** in `internal/task/unreadable_test.go`:
  - `TestStubKeepsItsChildren`: snapshot `k9` with `t:parent:<S>`, unreadable `{ID: S, Newer: true}` → `b.Tasks[S].Unreadable.Newer`, `b.Children[S] == [k9]`, `b.Tasks[k9].ParentID == S`, `len(b.Repairs) == 0`, `b.Depth(k9) == 2`, `b.Ancestors(k9) == [stub]`.
  - `TestStubIsAPendingRootWithNoKey`: stub in `b.Roots`, `Status == StatusPending`, `Ord == ""`, `Alias == ""`, no repair for it from `fillMissingOrderKeys` or `healAheadParents` (give it a done child: still no repair).
  - `TestStoryFiledUnderAStub`: root story with `t:cat:<S>` → `b.FiledUnder[S] == [story]`, `story.CatID == UnreadableGroup`, no repair.
  - `TestResolveRefusesAStub`: `Resolve(S)`, `Resolve(S[:7])`, `Resolve("/"+S)` → `errors.Is(err, ErrUnreadable)`, message `S[:7]+" needs a newer tasker"`; damaged stub → `S[:7]+" cannot be read"`. `ResolveCategory(S)` → same error.
  - `TestAmbiguousPrefixNamesAStub`: a readable task and a stub sharing a prefix → `*AmbiguousError` whose `Candidates()` contains `S+" (needs a newer tasker)"`.
  - `TestPullChainStopsBeforeAStub`: chain `k9 → p → S` → `PullChain(k9) == [p]`; with no stub, equals `Ancestors`.
  - `TestCycleThroughStubLinksStillBreaks`: readable `a`↔`b` cycle beside a stub still breaks as before (stubs never have a parent, so they cannot be in a cycle).

- [ ] **Step 2: Run** `go test ./internal/task/ -run 'Stub|Unreadable|PullChain|AmbiguousPrefixNamesAStub'` — expected: FAIL (undefined names).

- [ ] **Step 3: Implement.** `NewBoardWith` adds stubs to `b.Tasks` before the passes; `ids` includes them. `dropUnknownParents` treats a stub id as known. `healAheadParents` and `fillMissingOrderKeys` skip stubs (a stub without an Ord sorts after keyed siblings by id already). After `healCategories`, fill `FiledUnder` from roots whose `Cat` is a stub id. `AmbiguousError.Candidates` prints a stub's title as `needs a newer tasker`. Alias allocation must not trip on stubs' empty alias.

- [ ] **Step 4: Run** `go test ./internal/task/` — expected: PASS.

- [ ] **Step 5: Commit** `feat(task): unreadable entities are stubs on the board (k7/0c85d8f)`.

### Task 2: The board storage hides newer-format entities

**Files:**
- Create: `internal/gitbug/unreadable.go`, `internal/gitbug/unreadable_test.go`
- Modify: `internal/gitbug/storage.go` (`ListRefs`, `ResolveRef`), `internal/gitbug/open.go` (identity check), `internal/testrepo/testrepo.go` (helpers)

**Interfaces:**
- Produces:
  - `func (s *boardStorage) hidden(namespace string) []string` — ids the last listing of namespace hid, sorted.
  - `var ErrNeedsNewer = errors.New("tasker: this board needs a newer tasker")`; open returns `fmt.Errorf("%w: identity %s uses a newer format", ErrNeedsNewer, id[:7])`.
  - `testrepo.MakeNewer(t, dir, id string) (restore func())` — board only: writes a node with marker `2\n`, the current head node's `data` tree and the current head as parent, makes it the entity's head in a new board commit; `restore` points the head back at the old node in another commit. `namespace` is `bugs`; `testrepo.MakeNewerIdentity(t, dir, id)` does the same under `identities`.
  - `testrepo.BoardFolder(t, dir, id string) string` — `git rev-parse refs/tasker/data:bugs/<id[:2]>/<id>`, the folder's tree hash.
  - `testrepo.DropCache(t, dir string)` — removes `<gitdir>/tasker` and `<gitdir>/git-bug`, as on a fresh clone.

The helpers use plumbing on a temporary index (`GIT_INDEX_FILE`): `git mktree` builds the node tree, `git read-tree --prefix=bugs/<xx>/<id>/nodes/<node>/` adds it, `git update-index --cacheinfo` replaces `head`, `git write-tree`, `git commit-tree -p <tip>`, `git update-ref refs/tasker/data <new> <tip>`.

- [ ] **Step 1: Write the failing tests** (board only, `newRepo(t, "board")`):
  - `TestListRefsHidesANewerEntity`: create tasks A and B, `MakeNewer(A)` → reopen: storage `ListRefs("bugs")` has B, not A; `ResolveRef("bugs", A)` is `ErrNotFound`; `hidden("bugs") == [A]`.
  - `TestNewerEntityFolderSurvivesWrites`: record `BoardFolder(A)` after `MakeNewer`, then edit B twice and create C through `Repo` → `BoardFolder(A)` unchanged.
  - `TestMarkerCheckIsCachedByHead`: count marker reads through a test seam (`readMarkerHook`) → two `ListRefs` calls with no board change read each head's marker once.
  - `TestNewerEntityIsNotReportedByTheWatcher`: `boardSource` heads omit A.
  - `TestFreshCloneOpensWithANewerEntity`: `MakeNewer(A)`, `DropCache` → `Open` succeeds and lists B.
  - `TestNewerIdentityRefusesToOpen`: `MakeNewerIdentity` on the repo's identity → `Open` error `errors.Is(err, ErrNeedsNewer)`, text contains `identity <id7> uses a newer format`.
  - `TestMissingMarkerIsNotNewer`: a head node with no marker is not hidden (it is damage, handled in Task 3).

- [ ] **Step 2: Run** `go test ./internal/gitbug/ -run 'Newer|MarkerIsCached|MissingMarker'` — expected: FAIL.

- [ ] **Step 3: Implement.** In `unreadable.go`: a `map[repository.Hash]bool` (head → newer) guarded by `s.mu`, filled by reading the head tree's `tasker-node` blob (not `readNode`, which errors on an unknown version); `ListRefs` and `ResolveRef` drop newer heads and `ListRefs` records `hidden`. `boardSource.heads` already uses `ListRefs`. In `open.go`, after the storage is built and before `openCache`, list `identities` and refuse with `ErrNeedsNewer` when any is hidden.

- [ ] **Step 4: Run** `go test ./internal/gitbug/` and the same with `TASKER_TEST_STORAGE=board` — expected: PASS.

- [ ] **Step 5: Commit** `feat(gitbug): the board hides entities written in a newer format (k7/0c85d8f)`.

### Task 3: `Snapshots` reports unreadable entities

**Files:**
- Modify: `internal/gitbug/repo.go` (`Snapshots`), every `Snapshots()` caller (`internal/app/app.go` `Reload`, tests in `internal/gitbug` and `internal/app`), `internal/app/app.go` (`Unreadable()`), `internal/testrepo/testrepo.go` (`Damage`)
- Test: `internal/gitbug/unreadable_test.go`, `internal/app/unreadable_test.go`

**Interfaces:**
- Consumes: `task.Unreadable`, `task.NewBoardWith` (Task 1); `boardStorage.hidden` (Task 2).
- Produces:
  - `func (r *Repo) Snapshots() ([]task.Snapshot, []task.Unreadable, error)` — unreadable sorted by id.
  - `App.Reload` builds `task.NewBoardWith(snaps, unreadable)`.
  - `testrepo.Damage(t, dir, id string)` — both storages: a new head whose git-bug data is a tree holding one blob `junk` (board: a version-`1` node with that `data` and the old head as parent; old storage: a commit with that tree on `refs/bugs/<id>`), so git-bug fails to load the entity.

- [ ] **Step 1: Write the failing tests:**
  - `TestSnapshotsReportsANewerEntity` (board): `MakeNewer(A)` → snapshots lack A, unreadable `== [{A, Newer: true, ""}]`.
  - `TestSnapshotsReportsAnIndexedEntityThatTurnedNewer` (board): open once (A indexed), close, `MakeNewer(A)`, reopen without `DropCache` → same result, no error.
  - `TestSnapshotsReportsADamagedEntity` (both storages): open once, `Damage(A)`, reopen → A unreadable with `Newer == false`, `Reason != ""`; B still read.
  - `TestSnapshotsReportsANeverLoadedDamagedEntity` (both storages): `Damage(A)`, `DropCache` → A unreadable, `Reason == ""`.
  - `TestSnapshotsSkipsAVanishedTask`: an id in the cache whose ref was removed by another `Repo` → absent from both lists, no error.
  - `TestReloadBuildsStubs` (`internal/app`): after `MakeNewer` of a parent, `a.Board().Tasks[parent].Unreadable != nil` and its subtask is still its child.

- [ ] **Step 2: Run** `go test ./internal/gitbug/ ./internal/app/ -run 'Snapshots|ReloadBuildsStubs'` — expected: FAIL.

- [ ] **Step 3: Implement `Snapshots`.** Refs = the storage's `ListRefs("bugs")` (board: refreshes `hidden`) or `r.git.ListRefs("bugs")` (old). For each id in `AllIds()`: hidden → newer, skip; `Resolve` fails → damaged with the error if the id has a ref, else skip (vanished). Every id with a ref but not in `AllIds()` → damaged, `Reason ""`. Hidden ids not yet reported → newer. Update every caller to the three-value form.

- [ ] **Step 4: Run** the suite on both storages — expected: PASS.

- [ ] **Step 5: Commit** `feat(gitbug): Snapshots reports unreadable entities instead of failing (k7/0c85d8f)`.

### Task 4: Commands never write to a stub

**Files:**
- Modify: `internal/app/status.go` (pull-back chains, lines ~214 and ~277: `Ancestors` → `PullChain`), `internal/app/move.go` (~190), `internal/app/heal.go` if it can target a stub, any `a.board.Tasks[...]` lookup that could land on a stub as a write target (`order.go` anchor/lead parents)
- Test: `internal/app/unreadable_test.go`

**Interfaces:**
- Consumes: `Board.PullChain`, `ErrUnreadable` (Task 1); `testrepo.MakeNewer` (Task 2); `Reload` with stubs (Task 3).

All tests skip unless `testrepo.BoardStorage()`. Fixture: story P with subtask K (and K's own subtask L), then `MakeNewer(P)`, reopen.

- [ ] **Step 1: Write the failing tests:**
  - `TestEveryWriteRefusesAStub`: for `SetStatuses([P])`, `Edit(P, …)`, `Move(P, "")`, `Move(K, P)` (P as destination), `Order(P, [K])`, `Order(K, [P])`, `Delete(P, false)`, `MoveToCategory(P, "")`, `RenameCategory(P, "x")`, `RemoveCategory(P)`, `Create("x", P, "", "")`: `errors.Is(err, task.ErrUnreadable)`, and `testrepo.BoardFolder(P)` unchanged.
  - `TestPullBackStopsAtAStub`: L done, K done; reopen L (`SetStatuses([L], pending)`) → K pulled back, nothing written to P (`BoardFolder(P)` unchanged), no error.
  - `TestSubtaskOfAStubCanBeMovedOut`: `Move(K, "")` → K is a root; P's folder unchanged.
  - `TestHealNeverTouchesAStub`: run `Command` with a no-op fn twice → no heal commit names P, `BoardFolder(P)` unchanged, K's `t:parent:<P>` label still there.

- [ ] **Step 2: Run** `TASKER_TEST_STORAGE=board go test ./internal/app/ -run 'Stub'` — expected: FAIL on the pull-back and any write path that bypasses `Resolve`.

- [ ] **Step 3: Implement**: pull-back chains use `PullChain`; any write target reached without `Resolve` is checked with `t.Unreadable != nil` and refused with `&task.UnreadableError{Task: t}`.

- [ ] **Step 4: Run** the suite on both storages — expected: PASS.

- [ ] **Step 5: Commit** `feat(app): commands refuse stubs and never write to them (k7/0c85d8f)`.

### Task 5: Render the virtual group

**Files:**
- Modify: `internal/render/list.go` (`groupRoots`, `appendTree`, `header`, `Row` for stubs), `internal/render/view.go` (`Detail` of a stub), new `internal/render/unreadable.go` (warning texts)
- Test: `internal/render/unreadable_test.go`

**Interfaces:**
- Consumes: `Board.Stubs`, `Board.FiledUnder`, `task.UnreadableGroup` (Task 1).
- Produces:
  - `func UnreadableWarnings(b *task.Board) []string` — the CLI warning lines without the `tasker: warning: ` prefix, in Global Constraints order.
  - `func UnreadableStatus(b *task.Board) string` — one line for the TUI: `N tasks need a newer tasker` / `1 task needs a newer tasker`, plus `; M cannot be read` when there are damaged ones; "" when none.
  - `Line.Cat == task.UnreadableGroup` on the virtual group's lines.

- [ ] **Step 1: Write the failing tests** (boards built with `task.NewBoardWith`, `Color: false`):
  - `TestListDrawsTheUnreadableGroupLast`: a categorized story, an uncategorized one, stubs S1 (with child K) and S2 (with a story filed under it) and S3 (damaged, alone) → output ends with the groups `…`, `(uncategorized)`, then `needs a newer tasker` annotated `3 tasks` at the annotation column, rows `  ?? <S1[:7]>`, `    <K row>`, `  ?? <S2[:7]>`, `    <story row>`, `  ?? <S3[:7]> cannot be read`, in id order of the stubs. Golden string.
  - `TestUnreadableGroupInListAllAndLines`: the same group in `ListAll` and in `Lines` (TUI form, headers with glyphs); each of its lines has `Cat == task.UnreadableGroup`.
  - `TestNoUnreadableGroupWithoutStubs`: existing goldens unchanged.
  - `TestViewOfAStub`: `View(b, S1)` == `?? <S1[:7]>: needs a newer tasker\n\nSubtasks:\n  <K row>\n`; damaged: `?? <id7>: cannot be read: <reason>` (no `: <reason>` when empty).
  - `TestUnreadableWarnings`: 2 newer + 1 damaged with reason → `["2 tasks need a newer tasker", "task <id7> cannot be read: <reason>"]`; 1 newer → `["1 task needs a newer tasker"]`; only damaged without reason → `["task <id7> cannot be read"]`.
  - `TestUnreadableStatus`: `2 tasks need a newer tasker; 1 cannot be read`, `1 task needs a newer tasker`, `""`.

- [ ] **Step 2: Run** `go test ./internal/render/ -run 'Unreadable|ViewOfAStub'` — expected: FAIL.

- [ ] **Step 3: Implement.** `groupRoots` collects stubs into a last group keyed `task.UnreadableGroup`, only when `b.Stubs()` is non-empty (filters never hide a stub: it is pending). `appendTree` for a stub draws `b.Children[id]` then `b.FiledUnder[id]`, each with its own subtree. Stub rows use the style closed rows use, with `?? <id7>` in place of the ref and title. Stub text is ids and fixed words only, so no control-character stripping is needed for it.

- [ ] **Step 4: Run** `go test ./internal/render/` — expected: PASS.

- [ ] **Step 5: Commit** `feat(render): unreadable entities show in a needs-a-newer-tasker group (k7/0c85d8f)`.

### Task 6: Warnings in the CLI and the TUI; the virtual group is not a category

**Files:**
- Modify: `internal/cli/root.go` (`env` remembers the opened App; `Run` prints warnings), `internal/cli/list.go`, `view.go`, `edit.go`, `cat.go`, `tui.go` (open through `e.open()` / a watching twin so every command is covered), `internal/tui/refresh.go` (`statusRight`), `internal/tui/categories.go` (refusals), `internal/tui/fixtures_test.go` (stub boards)
- Test: `internal/cli/unreadable_test.go`, `internal/tui/unreadable_test.go`

**Interfaces:**
- Consumes: `render.UnreadableWarnings`, `render.UnreadableStatus`, `task.UnreadableGroup` (Task 5); `testrepo.MakeNewer`, `testrepo.Damage` (Tasks 2–3).

- [ ] **Step 1: Write the failing tests:**
  - CLI (board only, story P with subtask K, `MakeNewer(P)`): `TestListWarnsAboutNewerTasks` — `list` exits 0, stdout contains the group, stderr's last line is `tasker: warning: 1 task needs a newer tasker`. `TestEveryCommandWarnsOnce` — `view K`, `done K`, `list` each print that line exactly once, after the command's own output; a refused `done P` prints `tasker: <P[:7]> needs a newer tasker` and the warning. `TestDamagedTaskWarnsByName` (both storages, `Damage(A)`) — stderr has `tasker: warning: task <A[:7]> cannot be read: …` and no count line.
  - TUI (fake source with stubs): `TestStatusBarShowsUnreadableCount` — `statusRight` is `1 task needs a newer tasker` in warn style; a transient message or reload error wins over it; it wins over the repairs count. `TestUnreadableGroupIsNotACategory` — rename, delete, reorder (`J`/`K`) on its header and moving a story into it are refused with `needs a newer tasker is not a category`. `TestStubRowRefusesActions` — a status key on a `??` row shows the source's `ErrUnreadable` text in the status bar. `TestBatchWithAStubIsRefused` — marks on a stub and a readable task, then `d` → error shown, the readable task unchanged.

- [ ] **Step 2: Run** `go test ./internal/cli/ ./internal/tui/ -run 'Unreadable|Warns|Stub'` (and with `TASKER_TEST_STORAGE=board`) — expected: FAIL.

- [ ] **Step 3: Implement.** `env.open` (and a watching variant for `tui`) records the App; `Run` prints `render.UnreadableWarnings(app.Board())` lines after `cmd.Execute`, on success and on error, after the error line — once per run. `statusRight` returns `render.UnreadableStatus` in warn style after the message and the reload error, before the repairs count. Category actions treat `task.UnreadableGroup` like `(uncategorized)`, with their own message. Stub-row refusals come from the App unchanged.

- [ ] **Step 4: Run** the suite on both storages — expected: PASS.

- [ ] **Step 5: Commit** `feat(cli,tui): warn about unreadable tasks; the needs-a-newer-tasker group is not a category (k7/0c85d8f)`.

### Task 7: End to end, alias reuse, and the parent spec

**Files:**
- Test: `internal/app/unreadable_test.go`
- Modify: `docs/superpowers/specs/2026-12-04-board-storage-design.md` §S3 (how it was built)

**Interfaces:**
- Consumes: everything above.

- [ ] **Step 1: Write the tests** (board only):
  - `TestNewerTaskSurvivesAWriteAndAHealByteForByte`: P with subtask K, `MakeNewer(P)`; `BoardFolder(P)` recorded; run `done K`, `new X`, `move K ""`, a heal-only `Command` → `BoardFolder(P)` unchanged; until the move, K keeps `t:parent:<P>`.
  - `TestHiddenAliasMayBeReusedAndIsRepairedLater`: P has alias `ab`; `restore := MakeNewer(P)`; create tasks with a seeded rand until one gets `ab` (or allocate directly through `Board.AllocateAlias` with a rand that yields `ab`); `restore()`, reopen → exactly one of the two keeps `ab` (the lower id; the higher-id claimant's alias is cleared), the other has none (addressed by its id), and `Repairs` records it.
  - `TestFreshCloneWithNewerTaskListsAndWrites`: `MakeNewer(P)`, `DropCache` → `list` succeeds with the group, `new Y` succeeds.

- [ ] **Step 2: Run** `TASKER_TEST_STORAGE=board go test ./internal/app/ -run 'Newer|HiddenAlias|FreshClone'` — expected: PASS (they exercise finished work; if one fails, fix the owning code, not the test).

- [ ] **Step 3: Update the parent spec §S3** to match what was built: stubs in `task.Board` and the virtual group; damaged detection by comparing refs with git-bug's loaded ids (never-loaded entities) plus per-id load failures; warnings counted for newer entities only.

- [ ] **Step 4: Run** `go test ./... && TASKER_TEST_STORAGE=board go test ./...` and `GOOS=windows go build ./... && GOOS=darwin go build ./...` — expected: PASS.

- [ ] **Step 5: Commit** `test: S3 end to end; docs: board storage spec records how S3 was built (k7/0c85d8f)`.
