# Board storage S2 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** One board commit per user command (`tasker: <summary>`), heal in its own commit, fresh author per command, loose objects collected, a periodic watch backstop and a two-process concurrency test (z1/8713cee).

**Architecture:** `gitbug.Repo` gets `Begin`/`End`: on the board storage a scope records each write's `{parent, commit}` and `End` squashes them into one commit when safe; on the old storage both are no-ops. `app.App.Command` runs heal under its own scope and then the command under another; the CLI calls it once per writing command, the TUI once per action, each building a `render.Summary` that formats the message.

**Tech Stack:** Go, git-bug v0.12.0 (`repository`, `cache`), go-git object encoder, `github.com/git-bug/gitconfig`, cobra, bubbletea.

**Spec:** `docs/superpowers/specs/2026-12-06-board-storage-s2-design.md` (parent: `2026-12-04-board-storage-design.md` §S2).

## Global Constraints

- Windows, Linux, macOS: paths via `path/filepath`; only `internal/gitbug` imports git-bug and go-git (`isolation_test.go`).
- Each write still commits and moves `refs/tasker/data` at once; `ErrRefChanged` is still returned inside `UpdateRef`.
- Squash only when the command succeeded, the scope is not marked unsquashable, each write after the first has the previous write's commit as parent, and the tip is still the last write's commit. Squash parent = the first write's parent.
- A failed squash compare-and-swap is not an error: the separate commits stay.
- Commit subject `tasker: <verb> <named refs…> [<target>]`; tasks as `alias/id` (`render.HeaderRef`); only the tasks the user named; more than three → first three then `(+N more)`; heal is `tasker: heal`. Messages end in `\n`.
- gc: `gc.auto` default 6700, `0` disables; run `git gc --auto` only when entries in `<common gitdir>/objects/17` exceed `ceil(gc.auto / 256)`. Board storage only. A gc failure never fails the command.
- Watch backstop period: 30 seconds.
- Suite: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`; tests that count or read board commits skip unless `testrepo.BoardStorage()` (or use `newRepo(t, "board")` in `internal/gitbug`).
- Commit messages name tasks as `alias/id`; no commit step changes a ticket's status.

## Review Focus

1. **A command waiting in `$EDITOR` while another process writes** (`tasker edit`, `new -e`): must still end as one commit on top of the other process's commit, which stays. Test in Task 1 (`TestScopeSquashesOnTheFirstWritesParent`).
2. **A command that writes nothing** (refusal, edit with no change, `done` on a done task): must leave no board commit at all, and no empty squash. Tests in Task 1 (`TestEndWithoutWritesWritesNothing`) and Task 4 (`TestRefusedCommandWritesNoCommand`).
3. **A command that fails after its writes landed** (e.g. the reload fails, k3/df01c69): keeps its separate commits, loses nothing. Test in Task 3 (`TestCommandErrorKeepsSeparateCommits`).
4. **`user.email` changed while the TUI is open**: the next command's commit carries the new author. Test in Task 1 (`TestBeginRereadsTheAuthor`).
5. **The old storage**: `Begin`/`End` do nothing and every command still works with no board ref created. Test in Task 1 (`TestScopeIsANoOpOnTheOldStorage`).

---

### Task 1: Scope and squash in the board storage (n9/a5c367b)

**Files:**
- Create: `internal/gitbug/scope.go`
- Modify: `internal/gitbug/storage.go` (`boardStorage` fields; `write` records into the scope and takes its identity), `internal/gitbug/boardref.go` (`commit` takes the identity as an argument; `boardRef` keeps `gitDir`), `internal/gitbug/open.go` (no identity read at open; `Repo.board` set), `internal/gitbug/repo.go` (`Repo.board *boardStorage`)
- Test: `internal/gitbug/scope_test.go`

**Interfaces:**
- Produces:
  - `func (r *Repo) Begin() error` — starts a scope; error if one is open (`ErrScopeOpen`).
  - `func (r *Repo) End(message string, ok bool) (warning, err error)` — closes the scope; squashes when safe; `warning` is reserved for gc (Task 2), nil here.
  - `func (r *Repo) Unsquashable()` — marks the open scope so `End` never squashes; no-op without a scope.
  - `var ErrScopeOpen = errors.New("tasker: a command is already open")`
  - unexported: `func readIdentity(gitDir string) (commitIdentity, error)` (gitconfig `Discover`+`Load`, then `sanitizeIdentity`); `type scope struct { who commitIdentity; writes []scopeWrite; unsquashable bool }`; `type scopeWrite struct { parent, commit repository.Hash }`.
  - On the old storage (`r.board == nil`) all three do nothing and return nil.

- [ ] **Step 1: Write the failing tests** in `scope_test.go`, all on `newRepo(t, "board")` unless named otherwise:

```go
func TestScopeSquashesACommandIntoOneCommit(t *testing.T)
// Begin; Create; SetLabels; SetClosed; End("tasker: done x\n", true)
// rev-list --count refs/tasker/data == 1 (fresh repo: the identity commit folds in too)
// git log -1 --format=%B refs/tasker/data == "tasker: done x\n"

func TestScopeSingleWriteTakesTheMessage(t *testing.T)
// Create outside a scope (count c); Begin; SetLabels; End("tasker: edit y\n", true)
// count == c+1, last subject "tasker: edit y"

func TestEndWithoutWritesWritesNothing(t *testing.T)
// Begin; End("tasker: x\n", true): tip unchanged

func TestEndNotOkKeepsSeparateCommits(t *testing.T)
// Begin; two writes; End(msg, false): two new commits, neither subject is msg

func TestUnsquashableKeepsSeparateCommits(t *testing.T)
// Begin; write; Unsquashable(); write; End(msg, true): two commits kept

func TestInterleavedWriterKeepsSeparateCommits(t *testing.T)
// the g8/8797cc3 case: r1.Begin; r1 write (A1); r2 (second Repo on dir) write (B1); r1 write (A2);
// r1.End(msg, true): chain is C0 -> A1 -> B1 -> A2; B1's change is present; no commit has msg

func TestScopeSquashesOnTheFirstWritesParent(t *testing.T)
// r1.Begin; r2 writes (B1); r1 writes twice; r1.End(msg, true):
// tip's parent is B1, tip subject is msg, B1 kept

func TestBeginRereadsTheAuthor(t *testing.T)
// open r; Begin/write/End; git config user.email new@example.com; Begin/write/End:
// last commit's %ae == "new@example.com"; also a write outside any scope after a config change uses the new email

func TestBeginTwiceFails(t *testing.T)   // second Begin returns ErrScopeOpen

func TestScopeIsANoOpOnTheOldStorage(t *testing.T)
// newRepo(t, ""): Begin; Create; End(msg, true) all nil; refs/tasker/data does not exist
```

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/gitbug -run 'Scope|EndWithout|EndNotOk|Unsquashable|Interleaved|BeginRereads|BeginTwice'`
Expected: FAIL to compile (`r.Begin undefined`).

- [ ] **Step 3: Implement** in `scope.go` and the files above.
  - `boardStorage` gets `mu sync.Mutex` and `cur *scope`. `write` takes its identity from `cur.who` inside a scope, else from `readIdentity` per write; after a successful `move` it appends `{tip, commit}` to `cur.writes`.
  - `boardRef.commit(ctx, tree, parent, msg string, who commitIdentity)`; drop the `who` field and the read in `open.go`; keep `gitDir` on `boardRef` (Task 2 needs it).
  - `End`: no writes → nil. Squash when `ok && !unsquashable`, `writes[i].parent == writes[i-1].commit` for every i>0, and the current tip equals the last commit. The squash commit: tree of the last commit, parent `writes[0].parent` (none when empty), `message`, author `cur.who`; move with `boardRef.move(ctx, last, squash)`; `ErrRefChanged` → return nil. Clear `cur` in every path.
  - `Repo` gets `board *boardStorage` set in `open` for the board storage.

- [ ] **Step 4: Run the tests** — same command. Expected: PASS. Then `go test ./internal/gitbug && TASKER_TEST_STORAGE=board go test ./internal/gitbug` — PASS (S1 tests of `boardMessage` and identity sanitizing still pass).

- [ ] **Step 5: Commit**

```bash
git add internal/gitbug
git commit -m "feat(gitbug): command scope squashes a command's board commits; author read per command (z1/8713cee, n9/a5c367b)"
```

### Task 2: Collect loose objects after a write (c5/3ff66d7)

**Files:**
- Create: `internal/gitbug/gc.go`
- Modify: `internal/gitbug/scope.go` (`End` calls it), `internal/gitbug/storage.go` (a write outside a scope calls it, ignoring the result)
- Test: `internal/gitbug/gc_test.go` (package `gitbug`, internal)

**Interfaces:**
- Consumes: `boardRef.gitDir`, `End` from Task 1.
- Produces:
  - `func (s *boardStorage) collect() error` — reads `gc.auto` (default 6700) through gitconfig; returns nil when it is 0 or when `objects/17` holds ≤ `ceil(gc.auto/256)` entries; else calls `runGC(gitDir)`.
  - `var runGC = func(gitDir string) error` — `exec.Command("git", "--git-dir="+gitDir, "gc", "--auto")`, waited on.
  - `func SetGCForTest(f func(gitDir string) error) (restore func())` — exported for `cli` tests (Task 4), in the style of `app.SetWriteForTest`.
  - `End` returns `collect()`'s error as `warning` (wrapped: `tasker: collecting loose objects: %w`) when the scope wrote anything.

- [ ] **Step 1: Write the failing tests**

```go
func TestCollectRunsGCPastTheThreshold(t *testing.T)
// board repo; git config gc.auto 256 (threshold 1); create 2 files in .git/objects/17;
// runGC replaced by a recorder (restored by t.Cleanup); Begin/write/End: recorder called once with the common git dir

func TestCollectSkipsUnderTheThreshold(t *testing.T)   // gc.auto 6700, empty objects/17: not called
func TestCollectNeverRunsWhenGCAutoIsZero(t *testing.T) // gc.auto 0, many files: not called
func TestGCFailureIsAWarning(t *testing.T)
// runGC returns errors.New("boom"): End returns warning containing "boom", err nil, squash still made
```

- [ ] **Step 2: Run them** — `go test ./internal/gitbug -run 'Collect|GCFailure'` — FAIL (`runGC` undefined).
- [ ] **Step 3: Implement `collect` and `runGC`** in `gc.go`; wire into `End` and the out-of-scope write.
- [ ] **Step 4: Run them** — PASS; then both storages for `./internal/gitbug` — PASS.
- [ ] **Step 5: Commit**

```bash
git add internal/gitbug
git commit -m "feat(gitbug): run git gc --auto when loose objects pass git's threshold (c5/3ff66d7)"
```

### Task 3: `render.Summary` and `App.Command` (q0/34e920b, r3/a0accc9)

**Files:**
- Create: `internal/render/summary.go`, `internal/app/command.go`
- Modify: `internal/app/app.go` (`scope` field), `internal/app/heal.go` (inside a command, a Heal that writes calls `a.repo.Unsquashable()`)
- Test: `internal/render/summary_test.go`, `internal/app/command_test.go`

**Interfaces:**
- Consumes: `Repo.Begin`, `Repo.End`, `Repo.Unsquashable` (Task 1).
- Produces:

```go
// render
type Summary struct {
    Verb   string       // "done", "move", "new", "edit", "order", "cat new", ...
    Named  []*task.Task // the tasks the user named, in the order given
    Words  []string     // non-task operands: a category name, a quoted title (already quoted)
    Target string       // "under k5/77de310", "root", "to <category>", "after <ref>", or ""
    Also   []SummaryGroup
}
type SummaryGroup struct { Label string; Tasks []*task.Task } // "also done", "pulled back", "removed"
func (s Summary) Message() string
```

  - `Message`: subject `tasker: <Verb> <HeaderRef of first ≤3 Named> [(+N more)] <Words…> [<Target>]`, single spaces, no trailing space; body (after a blank line) only when there is something to list: every Named as `HeaderRef title` when more than three, then each non-empty `Also` group as `<Label>: HeaderRef title` lines. Ends in `\n`.

```go
// app
func (a *App) Command(fn func() (render.Summary, error)) (warning string, err error)
```

  - Steps: refuse nesting (`ErrCommandOpen`); `a.scope = scopeHeal`; `Begin`; `Heal`; `End("tasker: heal\n"+body, err == nil)` where the body lists repaired tasks (`HeaderRef title`); then `a.scope = scopeCommand`; `Begin`; `summary, ferr := fn()`; `End(summary.Message(), ferr == nil)`; reset `a.scope`. Warnings from either `End` are joined into `warning`. A heal error returns before `fn` runs. `fn`'s error is returned as is.
  - `var ErrCommandOpen = errors.New("tasker: a command is already running")`.
  - `Heal` inside `scopeCommand` that writes anything calls `a.repo.Unsquashable()`.

- [ ] **Step 1: Write the failing tests**

```go
// render/summary_test.go
func TestSummarySubjectNamesTasksAsAliasID(t *testing.T)
// Verb "done", Named [y1/527a4fb-like task, z5] -> "tasker: done y1/527a4fb z5/1e2f3a4\n"
func TestSummaryMoreThanThreeNamed(t *testing.T)
// 5 named -> subject ends "(+2 more)"; body lists all 5 as "alias/id title"
func TestSummaryTargetAndWords(t *testing.T)
// move ... Target "under k5/77de310"; new with Words [`"TUI inline title edit"`]
func TestSummaryAlsoGroupsGoInTheBody(t *testing.T)
// Also [{"also done", [y1]}] -> "\n\nalso done: y1/527a4fb Parent\n"
func TestSummaryTaskWithoutAliasUsesShortID(t *testing.T)

// app/command_test.go (board-only tests skip unless testrepo.BoardStorage())
func TestCommandWritesOneCommitForACascade(t *testing.T)
// story with one open child; Command{SetStatuses([child], done) ; Summary{done, [child]}}:
// one new commit, subject "tasker: done <child alias/id>"
func TestCommandHealsInItsOwnCommitFirst(t *testing.T)
// setRawLabels to create a repair (as heal_test.go does); Command{SetLabels-type write}:
// last two subjects "tasker: heal" then the command's
func TestCommandSeesAHealedBoard(t *testing.T)    // both storages: inside fn, len(a.Board().Repairs)==0 && len(a.Board().Conversions)==0
func TestCommandErrorKeepsSeparateCommits(t *testing.T)
// SetWriteForTest fails the second status write of a two-task SetStatuses: the first write's commit stays, no commit has the summary
func TestHealInsideACommandLeavesItUnsquashed(t *testing.T)
// fn creates a repair (setRawLabels through a second repo) then calls a write method (which heals): >1 commit, none with the summary
func TestCommandInsideCommandFails(t *testing.T)   // both storages: ErrCommandOpen
```

- [ ] **Step 2: Run them** — `go test ./internal/render ./internal/app -run 'Summary|Command|HealInside'` — FAIL to compile.
- [ ] **Step 3: Implement** `Summary`, `Message`, `Command`, the scope field and the `Heal` check.
- [ ] **Step 4: Run them** on both storages — PASS.
- [ ] **Step 5: Commit**

```bash
git add internal/render internal/app
git commit -m "feat(app): Command heals in its own commit, then runs one command in one scope (z1/8713cee, q0/34e920b, r3/a0accc9)"
```

### Task 4: Every writing CLI command runs in one `Command`

**Files:**
- Modify: `internal/cli/status.go` (`runStatus`), `move.go` (`runMove`, `runDelete`), `new.go` (`runCreate`, including `-e`), `edit.go` (`runEdit`), `order.go` (`runOrder`, `runOrderFront`, `runOrderCategories`), `cat.go` (`cat new`, `cat rename`; `withApp` stays for reads), `internal/cli/root.go` if a shared helper fits (`printWarning(e, w string)` → one line on stderr)
- Test: `internal/cli/command_test.go`

**Interfaces:**
- Consumes: `App.Command`, `render.Summary` (Task 3).
- Each run function opens the App as today, then puts everything from ref resolution to the last write inside `a.Command(func() (render.Summary, error) {...})`; output printing may stay inside or after. The summary per command:
  - status verbs: `Verb` = verb name, `Named` = the resolved named refs (with `--rev`, the review tasks it added after them), `Also` = `{"also <changed>", written tasks not named}`.
  - `move`: `Verb "move"`, `Named` the moved tasks, `Target` `under <HeaderRef>` / `root` / `to <category name>`; pulled-back parents in `Also{"pulled back"}`. `move --delete`: `Verb "delete"`, removed subtasks in `Also{"removed"}`.
  - `new`/`add`: `Verb "new"`, `Named` the created task, `Words` the quoted title (`strconv.Quote`), `Target "under <parent>"` when given.
  - `edit`: `Verb "edit"`, `Named` the task.
  - `order`: `Verb "order"`, `Named` the moved refs, `Target "after <anchor>"` or `"first"`; categories: names in `Words`.
  - `cat new`/`cat rename`: `Verb "cat new"` / `"cat rename"`, `Words` the names.
  - A non-empty warning prints as one line on stderr after the command's own output.

- [ ] **Step 1: Write the failing tests** (board-only, `testrepo.BoardStorage()` skip):

```go
func TestDoneWritesOneCommitWithItsSummary(t *testing.T)
// tasker done <child> whose parent... : one new commit, subject "tasker: done <alias/id>"
func TestMoveOfTwoTasksIsOneCommit(t *testing.T)     // "tasker: move a/… b/… under p/…"
func TestNewWithEditorIsOneCommit(t *testing.T)      // new -e with a fake $EDITOR the CLI tests already use
func TestOrderWritesOneCommit(t *testing.T)
func TestRefusedCommandWritesNoCommand(t *testing.T) // done on a parent with open work, no --force: tip unchanged (healthy board)
func TestCommandWarningGoesToStderr(t *testing.T)
// gitbug.SetGCForTest(func(string) error { return errors.New("boom") }) and gc.auto 256 with 2 files in objects/17:
// tasker done <task> exits 0; stderr has exactly one line containing "boom"; stdout as without the warning
```

- [ ] **Step 2: Run them** — `TASKER_TEST_STORAGE=board go test ./internal/cli -run 'OneCommit|RefusedCommand|Warning'` — FAIL (several commits per command).
- [ ] **Step 3: Wrap each run function** as described.
- [ ] **Step 4: Run the whole suite on both storages** — `go test ./... && TASKER_TEST_STORAGE=board go test ./...` — PASS (existing golden output unchanged).
- [ ] **Step 5: Commit**

```bash
git add internal/cli
git commit -m "feat(cli): each writing command is one board commit named after what it did (z1/8713cee)"
```

### Task 5: Every TUI action runs in one `Command`

**Files:**
- Modify: `internal/tui/model.go` (`Source` gains `Command`), `status.go` (`writeStatus`), `move.go` (`reparent`, the category move at :43), `order.go`, `create.go` (:61, :114), `edit.go` (:87), `categories.go`, `move.go` `finishWrite` (shows a warning in the status bar when there is no error)
- Modify: `internal/tui/fixtures_test.go` (`fakeSource.Command` calls fn and counts calls)
- Test: `internal/tui/command_test.go`, `internal/cli/tuisource_test.go`

**Interfaces:**
- Consumes: `App.Command` (promoted through `tuiSource`'s embedded `*app.App`), `render.Summary`.
- Produces: `Command(fn func() (render.Summary, error)) (warning string, err error)` on `tui.Source`. Each user action that writes wraps all of its source calls in exactly one `Command`, with the CLI's verb for the same act (`done`, `start`, `review`, `reset`, `cancel`, `move`, `order`, `new`, `edit`, `cat new`, `cat rename`). `CheckMove` calls of `reparent` move inside the same `Command` so they see the healed board.

- [ ] **Step 1: Write the failing tests**

```go
// tui/command_test.go
func TestEachWritingActionIsOneCommand(t *testing.T)
// table over: status key on 2 marked rows, reparent of 2 marked rows, J order step, create, edit title, N category:
// fakeSource.commands == 1 after each, and the Summary.Verb is the CLI verb
func TestWarningShowsInTheStatusBar(t *testing.T) // fakeSource.Command returns warning "w": status bar shows "w"

// cli/tuisource_test.go (board-only)
func TestTUIMoveBatchIsOneBoardCommit(t *testing.T)
// tuiSource over a real App; Command{Move a; Move b}: one new commit "tasker: move a/… b/… under p/…"
```

- [ ] **Step 2: Run them** — `go test ./internal/tui ./internal/cli -run 'OneCommand|WarningShows|TUIMoveBatch'` — FAIL.
- [ ] **Step 3: Implement** the interface method and wrap each action.
- [ ] **Step 4: Run the whole suite on both storages** — PASS.
- [ ] **Step 5: Commit**

```bash
git add internal/tui internal/cli
git commit -m "feat(tui): each action is one board commit (z1/8713cee)"
```

### Task 6: Periodic watch backstop (h4/96a20e8)

**Files:**
- Modify: `internal/gitbug/repo.go` (`OpenWatching`), `internal/gitbug/changes.go` if the merge sits in `boardSource`
- Test: `internal/gitbug/watch_test.go`

**Interfaces:**
- Produces: `const watchBackstop = 30 * time.Second`; `OpenWatching` passes `repository.Merge(repository.NewAutoSource(gitDir, poll), repository.Periodic(watchBackstop))` on the board storage (the old storage keeps `NewAutoSource` alone; the backstop is a board fix, spec §Change watching).
- Unexported seam `var backstopPeriod = watchBackstop` so a test can shorten it.

- [ ] **Step 1: Write the failing test**

```go
func TestPeriodicBackstopSeesAMissedChange(t *testing.T)
// board repo; boardSource{inner: repository.Periodic(50*time.Millisecond), storage}; subscribe "bugs";
// a second Repo creates a task; a Change naming it arrives within 2s
```

  `TestPeriodicBackstopSeesAMissedChange` uses a `boardSource` whose only inner source is the periodic one, so it passes only through the backstop path; the existing watch tests keep covering fsnotify through `OpenWatching`.

- [ ] **Step 2: Run** — `TASKER_TEST_STORAGE=board go test ./internal/gitbug -run 'Backstop'` — FAIL (`backstopPeriod` undefined).
- [ ] **Step 3: Implement** the merged source.
- [ ] **Step 4: Run** both storages for `./internal/gitbug` — PASS.
- [ ] **Step 5: Commit**

```bash
git add internal/gitbug
git commit -m "feat(gitbug): board watch has a 30s periodic backstop (h4/96a20e8)"
```

### Task 7: Two-process concurrency test (u5/a225176)

**Files:**
- Create: `internal/gitbug/process_test.go`

**Interfaces:**
- `TestMain`-free re-exec: the test runs `os.Args[0]` with `-test.run=TestHelperWriter` and env `TASKER_HELPER_WRITER=<dir>:<mode>`; `TestHelperWriter` returns at once unless that variable is set, otherwise opens the repo and performs its writes.

- [ ] **Step 1: Write the tests**

```go
func TestTwoProcessesWriteDifferentTasks(t *testing.T)
// board repo with tasks A and B; two helper processes each SetLabels 20 times on their own task, started together;
// both exit 0; every label present; rev-list --parents shows a linear chain (each commit one parent)
func TestTwoProcessesWriteTheSameTask(t *testing.T)
// both label task A 20 times with distinct labels: all 40 labels present
func TestTwoProcessesRunningCommandsLoseNothing(t *testing.T)
// each helper runs 10 scopes of 2 writes; all writes present; every scope either squashed or kept whole (no commit with a scope's message has a parent that is not on the chain)
func TestHelperWriter(t *testing.T)
```

- [ ] **Step 2: Run** — `TASKER_TEST_STORAGE=board go test ./internal/gitbug -run TwoProcesses -count=3` — PASS (these test existing behaviour; a failure is a real bug to fix in Task 1's code).
- [ ] **Step 3: Commit**

```bash
git add internal/gitbug/process_test.go
git commit -m "test(gitbug): concurrency with two processes (u5/a225176)"
```

### Task 8: The parent spec matches what was built

**Files:**
- Modify: `docs/superpowers/specs/2026-12-04-board-storage-design.md` (§S2: the `Command` wrapper, heal first, squash on the first write's parent, subject names only named tasks; §Change watching: backstop shipped; §Writing board commits: author read per command; a short gc paragraph replacing the c5 open question)

- [ ] **Step 1: Edit the spec** as listed; name tickets as `alias/id`.
- [ ] **Step 2: Run** `go test ./... && TASKER_TEST_STORAGE=board go test ./...` — PASS.
- [ ] **Step 3: Commit**

```bash
git add docs/superpowers/specs/2026-12-04-board-storage-design.md
git commit -m "docs: board storage spec records how S2 was built (z1/8713cee)"
```
