# Board storage S2 and quick fixes — design

Date: 2026-12-06. Status: approved. Size: project (S2) plus a batch of small changes.
Story: z1/8713cee (S2) under f3/7a6f984. Parent spec: `2026-12-04-board-storage-design.md`
§S2, §Testing, §Left to the builder; decisions from g8/8797cc3.

## Intent

Under S1 every git-bug write on the board storage is its own board commit, named after an
entity (`tasker: bugs 1a2b3c4`). A cascading `done`, a multi-ref `move` or a TUI batch makes
several. S2 makes `git log refs/tasker/data` read as a list of commands: one
`tasker: <summary>` commit per command, self-heal in its own commit, and nothing lost when
another process writes at the same time.

The user prefers quality over speed: the bugs S2 would build on (n9/a5c367b, q0/34e920b,
r3/a0accc9) and the loose-object growth S2 adds to (c5/3ff66d7) are fixed in the same wave,
and the small tickets ready to fix are batched alongside (Part 2).

## Goals

1. One board commit per command, with a readable message naming tasks as `alias/id`.
2. Self-heal writes its own `tasker: heal` commit, never folded into a user's command.
3. Squash only when it is safe (g8/8797cc3): the command succeeded and each of its writes sits
   directly on the previous one. Otherwise the separate commits stay — correct, less tidy.
4. Board commits carry the author as configured now, not as it was when the App opened
   (n9/a5c367b).
5. Write paths resolve refs on a healed board, including `CheckMove` and `order`'s ref checks
   (q0/34e920b, r3/a0accc9).
6. Loose objects do not pile up without bound (c5/3ff66d7).
7. The watch has a periodic backstop (h4/96a20e8); concurrency is tested with two real
   processes (u5/a225176).

## Non-goals

- Changing the conflict contract of S1: each write still commits and moves the ref at once,
  and `ErrRefChanged` is still returned inside `UpdateRef`.
- Anything on the old storage beyond the scope calls being no-ops there.
- z4/c364464 (a write-failure seam between app and git-bug): S2's tests use the existing App
  hooks (`SetWriteForTest`, `SetPlaceForTest`), so it stays on the board.
- z6/978a86f, g5/25ee985, s1/865c399, q7/f6ddc3b: not called for by S2; moved from z1 up to
  f3/7a6f984.
- S3, S4, sync.

## Anti-goals

- A squash that drops another process's commit (the g8/8797cc3 interleaving case).
- A squash under a command's summary when the command failed partway.
- Heal repairs hidden inside a user's command commit.
- Bare aliases in commit messages (they are lasting text; CLAUDE.md).
- A git process started on every command for garbage collection.

## Constraints

- Windows, Linux, macOS; only `internal/gitbug` imports git-bug and go-git.
- Each CLI command opens its own App (`app.Open` in each `runX` or `withApp`); the TUI keeps
  one App (`app.OpenWatching`) for its lifetime.
- The suite runs under both storages: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`.

## Approaches

**Chosen: a command wrapper on App with begin/end on `gitbug.Repo`.** App gets
`Command(fn)`; the CLI calls it once per writing command, the TUI once per action. The board
storage records the command's writes and squashes at the end. The old storage implements
begin/end as no-ops. One of the two mechanisms the parent spec offers.

Rejected:
- **Passing the scope in `context.Context`.** Nothing between App and git-bug takes a
  context today (every gitbug method makes `context.Background()`); threading one through
  every App and Repo signature is churn for the same result.
- **Buffering all writes in memory and committing once at the end.** Breaks the conflict
  contract: git-bug would believe writes landed that had not.

**c5, chosen: `git gc --auto` only when needed.** After a command that wrote to the board,
tasker counts files in `objects/17` (git's own sample) and starts `git gc --auto` only past
git's threshold. Rejected: noting it as a known limit (thousands of loose files in a long
agent session); deferring it to sync (sync is a later story).

## Design

### The command wrapper (`internal/app`)

```go
// Command runs fn as one user command: heal first, under its own commit, then fn.
// fn returns the command's summary (built after it resolved its refs) and its error.
func (a *App) Command(fn func() (Summary, error)) error
```

1. **Heal first.** `Command` begins a scope with the summary `heal`, calls `Heal`, and ends
   that scope (squash as below; the body lists the repaired tasks as `alias/id` and title).
   No repairs → no write, no commit.
2. **Then the command.** Begin a second scope, run `fn`, end the scope with fn's summary and
   whether fn returned an error.
3. The `Heal` calls already inside each App write method stay; after step 1 they normally
   find nothing. If one does write inside the command (another process created a repair in
   between), the command scope is marked **not squashable** and its separate commits stay —
   the heal never hides inside the command's commit.
   Heal runs even when the command then writes nothing (a refusal, an edit with no
   change); today every writing path already heals before resolving refs, so this changes
   nothing a user sees (builder-check call).
4. Because step 1 runs before fn resolves anything, `CheckMove` and `order`'s ref checks
   (`namesCategory`, `checkCategoryRefs`) now see a healed board. This closes q0/34e920b and
   r3/a0accc9; their tests pin it (a ref that means something different after healing is
   judged on the healed board).
5. **Nesting is refused**: `Command` inside `Command` returns an error (a programming bug,
   caught by tests). Writes made outside any `Command` behave as in S1: one commit each,
   with the S1 entity message.

Callers:
- **CLI:** every writing command (`new/add` including `-e`, `edit`, `start/review/done/
  reset/cancel`, `move` including `--delete`, `order`, `cat …`) wraps its whole run — every
  App call it makes — in one `Command`.
- **TUI:** each user action (one key that writes: a status change on the marked batch, a
  move batch, an order step, create, edit, category actions) is one `Command`.

### Summaries (commit messages)

`Summary` holds a verb, the tasks named (each as `alias/id`, from `render`'s ref form), an
optional quoted title, and an optional target (`under k5/77de310`, `to <category>`,
`root`). Formatting:

- Subject: `tasker: <verb> <refs…> [<target>]`, e.g.
  `tasker: done y1/527a4fb z5/1e2f3a4`, `tasker: move c4/9a01b2c under k5/77de310`,
  `tasker: new q3/0b1c2d4 "TUI inline title edit"`.
- **The subject names only the tasks the user named** (decided by the user): the refs the
  command was given, resolved after heal. Tasks the command changed on its own (a cascade
  closing a parent, parents pulled back, subtasks removed by `--delete --force`) go in the
  body, grouped by what happened to them (`also done: y1/527a4fb <title>`).
- More than three named tasks: the first three, then `(+N more)`; the body then also lists
  every named task as `alias/id title`, one per line.
- The TUI uses the CLI's verb for the same act (`done`, `move`, `order`, `edit`, …), so the
  log does not show which front end ran it.
- Heal: `tasker: heal`, the body listing the repaired tasks.
- Category commands name the category by its name.

### The scope in the board storage (`internal/gitbug`)

`Repo.Begin()` and `Repo.End(summary string, ok bool) error`. On the old storage both do
nothing. On the board storage:

- **Begin** re-reads `user.name` / `user.email` from git config (n9/a5c367b), sanitized as today. Every commit written in the
  scope uses that identity. Writes outside a scope read the identity per write.
- **Each write** in the scope (`boardStorage.write`, unchanged otherwise) appends
  `{parent, commit}` to the scope's list after its ref move lands.
- **End**, when the list is empty: nothing. Otherwise squash when all hold:
  - `ok` is true and the scope is not marked not-squashable;
  - each write after the first has the previous write's commit as its parent;
  - the ref's tip is still the last write's commit.
  Then write one commit with the last commit's tree, the first write's parent as its
  parent (none if that was empty) and the summary as message, and move the ref with a compare-and-swap from the
  last commit. If the swap fails (another writer just moved it), keep the separate commits:
  End returns nil — a lost squash is not an error.
- **A single write** goes through the same path: its commit is replaced by one with the
  summary as message.
- A fresh repository's identity commit is a write like any other and folds in.
- *Builder-check call:* the squash sits on the first write's parent, not on the tip at
  Begin. A command that waits in `$EDITOR` (`edit`, `new -e`) while another process writes
  still squashes, and no other process's commit is dropped, since nothing of theirs lies
  between the first write's parent and the last write. The editor wait stays inside the
  scope, so `new -e` is one command.

### Loose objects (c5/3ff66d7)

After `End` (or a write outside a scope) on the board storage, if the command wrote
anything: read `gc.auto` (default 6700; `0` disables), count entries in
`<common gitdir>/objects/17`, and if the count exceeds `ceil(gc.auto / 256)` (git's own
estimate), start `git gc --auto` and wait for it (git detaches the actual work itself when
`gc.autoDetach` is on, its default). Failure to start git, or its failure, does not fail the
command: `End` returns it as a warning beside its error, `Command` passes it up, the CLI
prints it as one line on stderr and the TUI shows it in the status bar (builder-check call:
a raw stderr line would break the TUI screen). Under tests the git call goes through a seam so tests can see it ran.
Board storage only. The spec's c5 note is replaced by this rule.

### Watch backstop (h4/96a20e8)

`boardSource` wraps `repository.Merge(repository.NewAutoSource(gitDir, poll),
repository.Periodic(30*time.Second))`, so a missed fsnotify event is caught within 30
seconds. The heads diff already drops events with nothing changed.

### Two-process concurrency test (u5/a225176)

A test in `internal/gitbug` re-execs the test binary (guarded by an environment variable) as
two processes writing to the same board at once: different entities both land in a linear
chain; the same entity ends with git-bug's retry and nothing lost. Also one S2 case: two
processes each running a multi-write command — the result keeps every write, and a command
whose writes interleaved keeps its separate commits.

## Testing

- A cascading command (`done` on a task whose parent completes) writes one board commit
  with the summary; `git log` shows it with the configured author.
- A multi-ref CLI command and a TUI batch each write one commit.
- A command whose second write fails (`SetWriteForTest`) keeps its separate commits; none
  carries the summary.
- A write from another writer between two of the command's writes leaves the separate
  commits and loses nothing (the g8/8797cc3 C0 → A1 → B1 → A2 case).
- A board with repairs: a command writes `tasker: heal` then its own commit.
- A heal write inside the command (repair appearing after the wrapper's heal) leaves the
  command unsquashed.
- Changing `user.email` between two commands of one App (TUI) changes the next commit's
  author.
- q0/r3: `CheckMove` and `order`'s checks on a board whose refs resolve differently after
  heal.
- Summaries: subject forms above; `(+N more)` with the full body; `alias/id` everywhere.
- gc: count over threshold runs the seam, under it does not, `gc.auto=0` never does.
- Watch: a change with fsnotify events dropped is seen through the periodic source (via a
  short period in the test).
- Nesting `Command` fails.
- The old storage: every test above that touches commits is board-only; the rest of the
  suite still passes on both storages.

## Part 2: quick fixes

Each has one clear fix; batched as one plan.

- **m0/b9e4548**: the unknown `tasker.storage` refusal names an empty-file origin as
  "git -c or GIT_CONFIG_* environment variables", not "the command line".
- **w2/efcf9f6**: `TestListCountsOnlyWhenSomethingIsHidden` checks the singular `subtask`
  (or is dropped if the newer count tests already cover it — builder's check).
- **b8/32b6265**: one helper (`render.FilterFor(all)`) used by `render.Lines` and `runList`.
- **a9/3bfd014**: the `/* */` comment in `view_test.go` moves to a line comment above.
- **f5/f155a14**: the pgup test uses `m.treeHeight()` instead of `4`.
- **l0/f67a45e**: a delete test where a subtask fails midway: the first subtask reported,
  neither the second nor the story.
- **x9/ffab5bd**: add a narrow-panel case that fails if `/` becomes a wrap breakpoint.
- **l6/6189139**: `checkCategoryRefs` wraps the `AmbiguousError` it already has instead of
  resolving again.
- **g4/c5f5951**: the legacy category spelling comment says the earliest-created story's
  spelling wins, without promising when the label was written.

## Board changes (at prepare-plan)

- Move z6/978a86f, g5/25ee985, s1/865c399, q7/f6ddc3b from z1/8713cee to f3/7a6f984.
- Move c5/3ff66d7 from v1/0581be4 under z1/8713cee.
- z1/8713cee gets the S2 plan; Part 2 gets its own story with one plan.
- Update the parent spec §S2 (command wrapper, summary format, heal-first) and §Change
  watching / c5 when the work lands.

## Left to the builder

- Names and exact shape of `Summary`, `Command`, `Begin`/`End`.
- How `End`'s author re-read reaches git config (reuse `gitconfig.Discover` as `Open` does).
- Exact gc message on failure; the test seam's shape.
- Whether the two-process test lives in one file or beside the existing `TestConcurrent*`.
