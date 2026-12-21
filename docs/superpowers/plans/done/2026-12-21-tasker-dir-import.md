# tasker upgrade imports .tasker/ Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `tasker upgrade` imports an mcp-tasker `.tasker/` tree onto the board, once, and prints an old-id → new-task table.

**Architecture:** A reader package `internal/dottasker` parses `.tasker/` into a tree of
plain structs and never touches the board. `app.ImportTasker` turns that tree into tasks,
writing labels directly (parent, order, status, `t:from:<old id>`) inside one `Command`,
then heals so open tasks get aliases in the same commit. The CLI runs it as a step of
`tasker upgrade` between the git-bug step and the superpowers step.

**Tech Stack:** Go, cobra, git-bug cache (through `internal/gitbug`), the `internal/task` model.

**Spec:** `docs/superpowers/specs/2026-11-27-tasker-go-rework-design.md` §Migration,
including its "Decided (2026-12-21)" subsection; the old format is
`references/mcp-tasker/DESIGN.md` (git-ignored copy of mcp-tasker; the parser to mirror is
`references/mcp-tasker/src/tasker/parse.py`).

## Global Constraints

- `.tasker/` is never written, renamed or deleted. No Python is run.
- The step makes one board commit, message `tasker: upgrade .tasker`; a rerun makes none.
- Rerun detection is board-wide: any task carrying `t:from:` means "already imported".
- Only open tasks get aliases. Closed tasks keep no alias.
- Paths go through `path/filepath`; files are read with CRLF turned into LF (Windows checkouts).
- Commit messages end with the repo's ticket refs in parentheses, `alias/id` form, as recent history does.

## Review Focus

1. A board with an open story whose old file says `done` above a `pending` subtask: statuses are written as recorded, then the folded heal pulls the story back to in progress and the report names it. (Task 2 test `TestImportTaskerPullsBackParentAheadOfWork`.)
2. A Windows checkout: CRLF files must parse the same as LF. (Task 1 test `TestReadCRLF`.)
3. A rerun after the user edited `.tasker/` (added a task, moved one): nothing is written, and the table still prints. (Task 2 test `TestImportTaskerRerunChangesNothing`.)
4. A board that already has stories: imported roots go after them, and existing tasks are untouched. (Task 2 test `TestImportTaskerAppendsAfterExistingRoots`.)
5. A malformed tree: nothing is written, and every problem is named with its path, not only the first. (Task 1 `TestReadCollectsEveryProblem`, Task 2 `TestImportTaskerRefusesBadTitleBeforeWriting`.)

---

### Task 1: `internal/dottasker` reader (j9/ad7931a)

**Files:**
- Create: `internal/dottasker/dottasker.go`
- Create: `internal/dottasker/dottasker_test.go`
- Create: `internal/dottasker/testdata/board/.tasker/...` (fixture, below)

**Interfaces:**
- Produces:
  ```go
  package dottasker

  type Task struct {
      ID          string      // old id, e.g. "s01t02"
      Title       string
      Description string      // body without the title and "## Subtasks"; "" when none
      Status      task.Status // as recorded (front matter, or the checkbox of an inline task)
      Archived    bool        // the task's story lives under archive/
      Path        string      // file it was read from, slash-separated, relative to the repo root;
                              // an inline task's is its parent's file
      Children    []*Task     // in import order
  }

  type Tree struct {
      Found bool     // <root>/.tasker exists
      Roots []*Task  // live and archived together, in import order
      Todo  []string // ids listed in .tasker/.todo, in file order; nil when absent
  }

  // ProblemsError lists every problem Read found, each "path: what".
  type ProblemsError struct{ Problems []string }
  func (e *ProblemsError) Error() string // "tasker: .tasker/ cannot be imported:\n  " + problems joined by "\n  "

  func Read(root string) (Tree, error)
  func (t *Task) Walk(fn func(t *Task, depth int)) // pre-order, depth 0 for t itself
  ```

Format rules (mirror `parse.py`):
- Root entries of `.tasker/` and `.tasker/archive/`: `<id>-<slug>.md` (basic) or `<id>-<slug>/` with `README.md` (extended). Ids match `^s\d+(t(\d{2})+)?$`. Ignore dotfiles, `archive` itself, and anything else that does not start with `s<digits>`.
- A file starts with a `---` line; front matter runs to the next `---` line; keys `id`, `status` (`pending`, `in-progress`, `in-review`, `done`, `cancelled`), `slug`, `order` (integer). An unknown key is a problem. A front-matter `id` that differs from the file name's id is a problem.
- After the front matter, skip blank lines; the first line must be `# <title>`.
- The rest splits into sections at lines starting with `## `. `## Subtasks` is the subtask list; every other section (and the lead block) is kept: each section's lines blank-stripped at both ends, sections joined with `"\n\n"`.
- Subtask lines (blank lines skipped, anything else a problem):
  - link form `- [c] [ID](target): Title`
  - inline form `- [c] ID: Title`
  - `c` is ` ` pending, `~` in-progress, `x` done. A `~~` anywhere in the line means cancelled, and the `~~` around the entry or title is stripped. `[~]` with a title starting `**review** ` means in-review, and the tag is stripped.
- A link target is resolved inside the extended parent's directory (`target` ending `/` is a directory with `README.md`). A missing target is a problem. A file task's status comes from its own front matter.
- Child files in an extended directory that the list does not link come after the listed children, by id.
- Siblings with an `order:` come first, ascending (stable). Roots sort by `(order is unset, order, id)`, where ids compare by their numeric parts (`s9` < `s10`).
- An id must extend its parent's id (`s01` → `s01tNN`, `s01t02` → `s01t02NN`). A duplicate id anywhere in the tree is a problem.
- `Archived` is set on every task of a story under `archive/`.
- `.todo`: one id per line, blank lines skipped. `.recent` and `.closed` are ignored.

Fixture `internal/dottasker/testdata/board/.tasker/` (hand-written, each file valid). Titles that tests depend on: s01 `Basic story`, s02 `Extended story`, s02t01 `Child`.
- `s01-basic.md`: status `in-progress`, description `Lead text.` plus a `## Notes` section, and `## Subtasks` with `- [ ] s01t01: Inline pending`, `- [~] s01t02: **review** Inline review`, `- [x] ~~s01t03: Inline cancelled~~`, `- [x] s01t04: Inline done`.
- `s02-extended/README.md` (status `pending`, `order: 1` → s02 sorts before s01) linking `[s02t01](s02t01-child.md)` and `[s02t02](s02t02-nested/)`; `s02t01-child.md` (status `done`); `s02t02-nested/README.md` (status `pending`) with inline `- [ ] s02t0201: Deep`; plus an unlisted `s02t03-stray.md` (status `pending`), which comes last.
- `s10-ten.md`, status `pending` (sorts after `s01`, not between `s01` and `s02`, by numeric id).
- `archive/s03-old.md`: status `done`, with an inline `- [ ] s03t01: Left open`.
- `.todo`: `s01t01` and `s99`.

- [ ] **Step 1: Write the failing tests** in `dottasker_test.go`:
  - `TestReadMissingDir`: on `t.TempDir()`, `Read` returns `Tree{Found: false}` and a nil error.
  - `TestReadFixture`: `Read("testdata/board")`. Flatten with `Walk` to `ID:status:depth` strings, and assert the order is
    `s02:pending:0 s02t01:done:1 s02t02:pending:1 s02t0201:pending:2 s02t03:pending:1 s01:in-progress:0 s01t01:pending:1 s01t02:in-review:1 s01t03:cancelled:1 s01t04:done:1 s03:done:0 s03t01:pending:1 s10:pending:0`.
    (Archived `s03` sorts among the roots by id, after `s01`/`s02` and before `s10`.) Also assert: `s01.Description == "Lead text.\n\n## Notes\n\n…"` (exact fixture text); `s01t02.Title == "Inline review"`; `s01t03.Title == "Inline cancelled"`; `s03` and `s03t01` are `Archived`, `s01` is not; `s01t01.Path == ".tasker/s01-basic.md"`; `Todo == []string{"s01t01", "s99"}`.
  - `TestReadCRLF`: copy the fixture into a temp dir with every `\n` turned into `\r\n`; the flattened result and the descriptions equal those of the LF read.
  - `TestReadCollectsEveryProblem`: a temp `.tasker/` holding `s01-a.md` with no front matter, `s02-b.md` with `status: bogus`, and `s03-c/README.md` linking a missing `s03t01-x.md`. `Read` returns a `*ProblemsError` with exactly 3 problems, each starting with its path (`.tasker/s01-a.md: `, `.tasker/s02-b.md: `, `.tasker/s03-c/README.md: `).
  - `TestReadDuplicateID`: `s01-a.md` and `archive/s01-b.md` give one problem naming `s01`.
- [ ] **Step 2: Run** `go test ./internal/dottasker/`. Expected: FAIL (package does not build).
- [ ] **Step 3: Implement** `Read`, `Walk` and `ProblemsError` in `dottasker.go` following the rules above. It reads everything first and collects problems; it returns `ProblemsError` instead of a partial tree.
- [ ] **Step 4: Run** `go test ./internal/dottasker/`. Expected: PASS.
- [ ] **Step 5: Commit** `dottasker: read mcp-tasker's .tasker/ tree`.

### Task 2: `app.ImportTasker` (b7/2710cf2)

**Files:**
- Modify: `internal/task/labels.go` (add `FromPrefix = "t:from:"`, a `Meta.From` field, and its `ParseLabels` case, so a duplicate is dropped like any other field)
- Modify: `internal/task/task.go` (add `From string // old .tasker/ id, from t:from:; "" for tasks not imported`), and set it where `board.go` copies `Meta` into `Task`
- Modify: `internal/task/labels_test.go` (one case: `t:from:s01` parses to `From`, and two `t:from:` labels drop the first)
- Create: `internal/app/dottasker.go`
- Create: `internal/app/dottasker_test.go`

**Interfaces:**
- Consumes: `dottasker.Read`, `dottasker.Tree`, `dottasker.Task`, `(*dottasker.Task).Walk`, `*dottasker.ProblemsError` (Task 1).
- Produces:
  ```go
  type TaskerRow struct {
      OldID string
      Task  *task.Task // read off the board after the writes and the heal
      Depth int        // number of ancestors on the board
  }
  type TaskerResult struct {
      Found   bool        // .tasker/ exists
      Already bool        // the board already held imported tasks; nothing was written
      Rows    []TaskerRow // every task carrying t:from:, in board tree order
      Open    int         // rows whose task is open
      Stories []*task.Task // open imported roots with no category; nil when Already
  }
  // Call inside Command: its writes are meant to be one commit.
  func (a *App) ImportTasker(root string) (TaskerResult, error)
  ```

Behaviour:
- `Read(root)`; return its error as is. When `!Found`, return `TaskerResult{}`.
- If any readable task has `From != ""`: return `Already: true` with `Rows`/`Open` built from the board, and write nothing.
- Validate every task with `checkTitle` and `checkDescription` before writing. Collect failures as `"<Path>: <old id>: <error>"` into one `*dottasker.ProblemsError`.
- Status to write: as recorded, except that an `Archived` task that is not closed becomes `StatusCancelled`.
- Walk parents first. For each task, `a.repo.Create(title, description, labels)` with labels `t:ord:<key>`, `t:parent:<new parent id>` for children, the `t:status:` label from `task.StatusLabel`, and `t:from:<old id>`. When `StatusLabel` says closed, follow with `a.repo.SetClosed(id, true)`. Run each create through `a.place`. Write no alias label.
- Order keys: children of one parent get `task.SpreadKeys(len(children))`. Roots chain `task.KeyAfter` from the greatest `Ord` among the board's existing roots.
- After the writes: `a.reloadAfterWrite()`, then `a.Heal()`, so the open tasks get aliases in the same command scope. Build `Rows` from the board.
- `.todo`: after the heal, for each listed id that was imported and is open, `a.SetLabels(newID, []string{task.TodoLabel}, nil)`. Ignore unknown ids.

- [ ] **Step 1: Write the failing tests** in `internal/app/dottasker_test.go`. Add a helper `importTasker(t, dir) app.TaskerResult` that runs `ImportTasker` inside one `Command` with `render.Summary{Verb: "upgrade", Words: []string{".tasker"}}` when something was written, like `importSuperpowers`. Add a helper that copies `internal/dottasker/testdata/board` into a `testrepo.New` dir.
  - `TestImportTaskerFixture`: 13 rows, in the order Task 1's flattened list gives. `Open` is 8 (s02, s02t02, s02t0201, s02t03, s01, s01t01, s01t02, s10), and s03t01, open under archive, is cancelled. Every open row has an alias and every closed row has none. Parents and depths match the tree. `boardCommits` grows by exactly 1 (heal included in the command commit; no separate heal commit since the board started healthy). s01t01 carries `todo`. Commit message of the tip is `tasker: upgrade .tasker`.
  - `TestImportTaskerPullsBackParentAheadOfWork`: in a temp `.tasker/` (not the shared fixture), `s05-x.md` has `status: done` and inline `- [ ] s05t01: open`. After import the board shows s05 in progress above s05t01 pending (the folded heal pulled it back, inside the one commit), and the result's `PulledBack` holds s05.
  - `TestImportTaskerRerunChangesNothing`: import, add `s11-new.md` to `.tasker/`, import again. The result has `Already` true, the same 13 rows, `boardCommits` unchanged, and no task titled from s11.
  - `TestImportTaskerAppendsAfterExistingRoots`: create story "Existing" first. After import, `Board().Roots[0]` is still "Existing", followed by the imported roots in fixture order.
  - `TestImportTaskerRefusesBadTitleBeforeWriting`: a `.tasker/s01-a.md` whose title holds `\x1b`. The error is a `*dottasker.ProblemsError` naming `.tasker/s01-a.md`. `boardCommits` is unchanged, or the ref is absent.
  - `TestImportTaskerNoDir`: returns `Found` false and writes nothing.
- [ ] **Step 2: Run** `go test ./internal/app/ -run ImportTasker` and `go test ./internal/task/`. Expected: FAIL.
- [ ] **Step 3: Implement** the `labels.go`/`task.go` change and `ImportTasker`.
- [ ] **Step 4: Run** `go test ./internal/app/ ./internal/task/`. Expected: PASS.
- [ ] **Step 5: Commit** `app: import a .tasker/ tree onto the board`.

### Task 3: the upgrade step and its report (b9/4d6e6e4)

**Files:**
- Modify: `internal/cli/upgrade.go`
- Modify: `internal/cli/upgrade_test.go`
- Test fixture: reuse `internal/dottasker/testdata/board` (copy it into the test repo)

**Interfaces:**
- Consumes: `app.ImportTasker`, `app.TaskerResult`, `app.TaskerRow` (Task 2); `app.RepoRoot`, `e.open`, `e.command`, `render.Ref`, `render.StripControl`, `count`.

Behaviour:
- Replace each `return runSuperpowers(e)` in `runUpgrade` with `return runLaterSteps(e)`. That function runs `runDotTasker(e)`, then `runSuperpowers(e)`, and stops at the first error.
- `runDotTasker`: get `RepoRoot`. With no `<root>/.tasker` directory, print `No .tasker/ to import.` and open no board. Otherwise open the board and run `ImportTasker` in `e.command`. The summary is `{Verb: "upgrade", Words: []string{".tasker"}}` when rows were written, and empty when `Already`. Set `e.noTicketHint = true`, as `runSuperpowers` does.
- Report (exact copy):
  - First run: `.tasker: imported <count(n,"task")> (<m> open).`
  - Rerun: `.tasker: already imported (<count(n,"task")>), nothing changed.`
  - Then one line per row: `"  " + strings.Repeat("  ", depth) + oldID + " → " + render.Ref(task) + " " + render.StripControl(task.Title)`. `render.Ref` gives the alias, or the short id for a closed task.
  - Then, when `Stories` is non-empty: `File the new stories in a category: tasker move <ref> --cat <category>`.
- A `*dottasker.ProblemsError` is returned as the command's error, so it prints and exits non-zero. The superpowers step then does not run.
- Help text: in `Long`, after the git-bug paragraph, add: "Then mcp-tasker's .tasker/ tree, when there is one, is imported once: one task per old task, with its title, description, status, parent and order; open tasks get aliases, and a table maps each old id to its task. .tasker/ is left as it is; a later run imports nothing and prints the table again." Change `Short` to `Import git-bug tickets, .tasker/ and superpowers files onto the board`.

- [ ] **Step 1: Update and write the tests.** Every existing expectation in `upgrade_test.go` that names the step lines gains `No .tasker/ to import.\n` between the git-bug line and the superpowers line (e.g. `TestUpgradeNothingToImport` wants `"No git-bug tickets to import.\nNo .tasker/ to import.\nNo superpowers specs or plans.\n"`). New tests:
  - `TestUpgradeImportsDotTasker`: on the fixture, `mustRun(t, dir, "upgrade", "--copy")` output contains `.tasker: imported 13 tasks (8 open).`, a row matching `^    s02t01 → [0-9a-f]{7} Child$` (closed child, depth 1), a row `^  s01 → [a-z]{1,2}[0-9] Basic story$`, and the category hint. Afterwards `.tasker/` is byte-for-byte unchanged: compare a hash of the walked tree before and after.
  - `TestUpgradeDotTaskerRerun`: the second run prints `.tasker: already imported (13 tasks), nothing changed.` and the same row lines.
  - `TestUpgradeDotTaskerProblems`: a malformed file makes `upgrade --copy` fail with stderr naming the file, and no `.tasker:` success line.
  - `TestUpgradeReferenceBoard`: the root is `os.Getenv("TASKER_REFERENCE_BOARD")`, else `../../references/mcp-tasker` (relative to the package). `t.Skip` when `<root>/.tasker` is missing. Copy its `.tasker/` into a test repo, run `upgrade --copy`, and assert the first line's task count equals the number of ids `Read` finds, and that a second run says `already imported`.
- [ ] **Step 2: Run** `go test ./internal/cli/ -run Upgrade`. Expected: the new tests FAIL, and the edited old ones FAIL on the missing line.
- [ ] **Step 3: Implement** `runLaterSteps`, `runDotTasker`, `printDotTasker` and the help text.
- [ ] **Step 4: Run** `go test ./...`. Expected: PASS. Then run once against the real board: `TASKER_REFERENCE_BOARD=/work/references/mcp-tasker go test ./internal/cli/ -run ReferenceBoard -v`. Expected: PASS, not SKIP.
- [ ] **Step 5: Commit** `upgrade: import .tasker/ as a step between git-bug and superpowers`.

### Task 4: README and the setup-tasker skill (d4/f98682c, w5/9dd2439)

**Files:**
- Modify: `README.md` (the section "Repositories that still have `.tasker/`", around line 141, and the paragraph "Importing a `.tasker/` tree is not built yet…", around line 228)
- Modify: `skills/setup-tasker/SKILL.md` (the `.tasker/` bullet, around line 93)

- [ ] **Step 1:** Rewrite the README section "Repositories that still have `.tasker/`" around `tasker upgrade`. Running it imports the tree once: what carries over, the old-id table (keep a copy, since old ids are in commits), open tasks get aliases, archived stories arrive closed, and `.tasker/` is left for the user to delete in a commit after checking. Drop the `uvx` / `tasker-legacy` wrappers. Replace the "not built yet" paragraph with a short description of the `.tasker/` step, written in the same style as the superpowers paragraph before it, saying it runs between the git-bug and superpowers steps.
- [ ] **Step 2:** In `SKILL.md`, change the `.tasker/` bullet to say upgrade imports it once, asks nothing and leaves `.tasker/` in place. Tell the user to keep the printed table and to delete `.tasker/` in a commit of their own after looking.
- [ ] **Step 3: Run** `go test ./skills/ ./...`. Expected: PASS (the skills package has content checks).
- [ ] **Step 4: Commit** `docs: README and setup-tasker describe the .tasker/ import`.
