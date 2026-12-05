# Prototype decisions and permanent ids Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Record the decisions taken for S2, S3 and S4, and make the permanent task id visible and accepted, so lasting text stops naming tasks by recyclable aliases.

**Architecture:** `render.Detail` writes its header ref as `alias/shortid`, which reaches both `tasker view` and the TUI detail panel. `task.Board.Resolve` accepts `alias/id` and resolves it by the id part. Everything else is documentation, board edits, and the user's two plan skills.

**Tech Stack:** Go, cobra, git-bug entities; markdown specs.

**Spec:** `docs/superpowers/specs/2026-12-06-prototype-decisions-and-ids-design.md`

**Board:** story y1/527a4fb, plan task r9/a89329f; decision tickets h0/82c91d3, g8/8797cc3, z9/c5e15ca, d5/ddc335c; r0/ffbd382; g1/7cdc779. No commit step changes a ticket's status. Tickets go to review in Task 3; closing them happens after merge.

## Global Constraints

- A task is named in lasting text (commit messages, task descriptions, specs, plans) as `alias/shortid` or by id. Aliases are for typing and for talking to the user. This plan follows the rule itself.
- shortid is the first 7 characters of the id: the length the README and `render.Ref` already use.
- A task without an alias keeps showing the short id alone; never `/abc1234` with nothing before the slash.
- Commit history and files under `done/` are never rewritten.
- Run tasker from this checkout: `go run ./cmd/tasker … --color never`.
- Tests: `go test ./... && TASKER_TEST_STORAGE=board go test ./...` must pass at every commit.

## Review Focus

1. **A task with no alias in `view`.** The header must read `abc1234: [ ] title` (short id once), not `/abc1234` or `abc1234/abc1234`. Pinned in Task 1.
2. **`alias/id` where the alias part now names a different task.** This is the recycled-alias case the form exists for, so it must resolve to the id's task silently. Pinned in Task 2.
3. **Malformed `alias/id` refs** (`e7/`, `/`, `e7/zz`) must fail as not found, never fall back to the alias. `/abc1234` resolves by the id. Pinned in Task 2.
4. **Colored output.** The header's `alias/shortid` must be one styled token, so copying it from a terminal doesn't pick up a stray escape sequence. Pinned in Task 1 with `Color: true`.
5. **Narrow TUI panel.** The longer header wraps without breaking the `alias/shortid` token in the middle when the width allows it. Covered by the existing `TestPanelWrapsToItsWidth` once its golden is updated; the implementer checks it by eye.

---

### Task 1: The view and detail header show `alias/shortid` (i8/3130ddb)

**Files:**
- Modify: `internal/render/list.go:350-410` (Row, Ref)
- Modify: `internal/render/view.go:34-42` (Detail)
- Test: `internal/render/view_test.go`. Update goldens in `internal/render/*_test.go`, `internal/cli/view_test.go` and `internal/tui/detail_test.go` wherever the Detail header appears.

**Interfaces:**
- Produces: `func render.HeaderRef(t *task.Task) string`, which returns `Ref(t) + "/" + shortid` when the task has an alias, and the short id alone otherwise. Task 5 relies on the form it prints.

- [ ] **Step 1: Write the failing tests** in `internal/render/view_test.go`:
  - `TestViewHeaderShowsAliasAndShortID`: `render.View(b, ad7, render.Options{})` starts with `"ad7/" + idAD7[:7] + ": "`.
  - `TestViewHeaderWithoutAliasShowsShortIDOnce`: a task spec with no alias; the first line starts with `id[:7] + ": "` and contains no `/`.
  - `TestViewHeaderColoredRefIsOneToken`: with `Options{Color: true}`, the first line contains `alias + "/" + shortid` uninterrupted by an escape sequence.
  - `TestListRowsKeepTheBareAlias`: a `render.List` row for ad7 still starts its ref with `ad7: `, so list rows are unchanged.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/render/ -run 'Header|BareAlias'`
Expected: FAIL. The header shows `ad7: `. `TestListRowsKeepTheBareAlias` passes already.

- [ ] **Step 3: Implement.**
  - Add `HeaderRef` beside `Ref` in `list.go`. Reuse Ref's stripping, and put the 7-character cut in one place both functions call.
  - Split `Row` into an unexported `row(t, ref string, level, deep, showPending, annots, s)`. `Row` keeps its signature and passes `Ref(t)`. `Detail`'s header line calls `row` with `HeaderRef(t)`. The subtask rows under it keep `Row`.
  - The `/shortid` part gets the same ref style as the alias.

- [ ] **Step 4: Update the goldens.** Every expected Detail or View header in the render, cli view and tui detail tests becomes `alias/shortid: …`. Only header lines change; a diff that touches any other line means the split went wrong.

- [ ] **Step 5: Run the suite under both storages**

Run: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`
Expected: PASS.

- [ ] **Step 6: Commit**

`feat(render): view and the TUI detail panel show the task as alias/id`

### Task 2: Every command accepts `alias/id` (s6/9bb0c85)

**Files:**
- Modify: `internal/task/resolve.go:47-87`
- Test: `internal/task/resolve_test.go`
- Modify help text: `internal/cli/{root,move,new,edit,order,view,status}.go` (every "<ref> is an alias, a task id, or an unambiguous id prefix" string), and `README.md` §Refs (lines 175-183).

**Interfaces:**
- Consumes: nothing from Task 1.
- Produces: `Board.Resolve(ref)` accepts `alias/id`. Category refs are unchanged, because categories have no aliases.

- [ ] **Step 1: Write the failing tests** in `internal/task/resolve_test.go`, on the board from `TestResolve` (a1→`abc123def`, a2→`abc999fff`, no alias→`ffffffff0`):
  - `TestResolveAliasSlashID`: `a1/abc123d` resolves to `abc123def`, and `a1/abc123def` (full id) does too.
  - `TestResolveAliasSlashIDIgnoresARecycledAlias`: `a2/abc123d` resolves to `abc123def`.
  - `TestResolveAliasSlashIDUnknownIDFails`: `a1/fff0000` returns ErrNotFound, even though `a1` exists.
  - `TestResolveAliasSlashIDMalformed`: `a1/` and `/` return ErrNotFound; `/abc123d` resolves to `abc123def`.
  - `TestResolveAliasSlashIDAmbiguous`: `a1/abc` returns `*AmbiguousError`.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/task/ -run 'AliasSlash'`
Expected: FAIL (not found).

- [ ] **Step 3: Implement.** In `Resolve`, a ref containing `/` takes the text after the first `/` and runs only the full-id and id-prefix lookups on it, never the alias lookup. An empty id part is ErrNotFound. Refs without `/` behave exactly as today.

- [ ] **Step 4: Help text and README.** Each ref sentence becomes: `<ref> is an alias, a task id, an unambiguous id prefix, or alias/id as view prints it.` Adjust the plural sentences to match. `root.go`'s Long text adds that aliases can be reused, so lasting notes should use the id. README §Refs gets the same two points. Update any cli help golden this changes.

- [ ] **Step 5: Run the suite under both storages**

Run: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`
Expected: PASS.

- [ ] **Step 6: Commit** `feat(task): resolve alias/id refs by the id part`

### Task 3: Record the decisions in the specs and on the board (m9/73d626c, h0/82c91d3, g8/8797cc3, z9/c5e15ca, d5/ddc335c, r0/ffbd382)

No code. Docs, then board edits outside any commit step.

**Files:**
- Modify: `docs/superpowers/specs/2026-12-04-board-storage-design.md` §Which storage a repository uses (line 142), §S2 (270-286), §S3 (288-317), §S4 (319-338)
- Modify: `docs/superpowers/specs/2026-12-04-task-storage-and-sync-design.md` §The board branch, made harmless (around line 140)
- Modify: `docs/superpowers/specs/2026-11-27-tasker-go-rework-design.md` §MCP (line 421)
- Modify: `docs/superpowers/specs/2026-12-06-prototype-decisions-and-ids-design.md` (one correction, step 4)

- [ ] **Step 1: Board storage spec.** Write each decision from the design's §Decisions taken into the section it belongs to, replacing what it contradicts:
  - **§S3, h0/82c91d3.** Replace "their aliases are never reused" and the hidden-alias promise. Add the placeholder unreadable task and the unreadable-identity refusal.
  - **§S4, z9/c5e15ca and migration.** Add the tracking ref `refs/tasker/remotes/<remote>/data`. Order the steps: backup, merge, convert. Add the parents-first walk and the full parity field list. Replace "Open for S4" with the explicit `tasker upgrade` decision, shared with r7/e6f8123.
  - **§S2, g8/8797cc3.** Add the consecutive-writes squash rule, no squash on failure, one scope around multi-ref commands, and the identity commit folding in.
  - **§Which storage, d5/ddc335c and r0/ffbd382.** Make "until Y5" read "until the sync story's Y5 (v1/0581be4)". Note that Y5 retires `tasker.storage`, because explicit migration keeps unmigrated repositories on old storage.

  Name tasks as `alias/id` in new text.
- [ ] **Step 2: Sync spec.** Above "The board branch, made harmless", add a note that the remote placement is decided: hidden `refs/tasker/data` on the remote, tracked at `refs/tasker/remotes/<remote>/data`, with board-storage-design §S4 as the source. The branch table below is superseded; leave it for its reasoning.
- [ ] **Step 3: Rework spec §MCP.** `{id, status, affected?}` gets the id as `id`, plus an `alias` field.
- [ ] **Step 4: Correct the design doc.** In §Decisions taken (z9/c5e15ca), replace "(CI on push, banners, protection rules)" with "(it shows in the branch list and in hosting banners, and branch rulesets must exclude it; CI does not run, since the board has no workflow files)". The sync spec already shows CI never runs on a board branch.
- [ ] **Step 5: Commit** `docs: record S2, S3 and S4 decisions; MCP returns ids; remote board is a hidden ref`
- [ ] **Step 6: Board (not in a commit step).** Use `go run ./cmd/tasker edit <ref> --desc …`, keeping each `Spec:`/`Plan:` line last.
  - Append a `Decided:` line to h0/82c91d3, g8/8797cc3, z9/c5e15ca and d5/ddc335c, then `review` all four.
  - `review` r0/ffbd382 after its fix.
  - Update the summaries of h9/e1deb09 (explicit `tasker upgrade`, tracking ref), r7/e6f8123 (one `tasker upgrade` for both formats), v1/0581be4 (retires `tasker.storage`; upgrade hint), j2/4d4452e (remote placement settled), and h7/4052f8a (id as `id`).

### Task 4: The rule in CLAUDE.md and the user's plan skills (e3/88fa4ba, g1/7cdc779)

**Files:**
- Modify: `CLAUDE.md` §Task board
- Modify (outside the repo): `~/.claude/skills/prepare-plan/SKILL.md`, `~/.claude/skills/finalize-plan/SKILL.md`

- [ ] **Step 1: CLAUDE.md.** Add a `### Naming tasks` subsection:
  - Commit messages, task descriptions, specs and plans name a task as `alias/id` (as `view` prints it) or by id. Aliases are for typing and talking to the user, because they get reused.
  - Under §Tasks created from specs and plans, add the g1/7cdc779 rule: plans never change a ticket's status in a commit step. Executed tickets go to review through finalize-plan, and the user marks them done after merge.
- [ ] **Step 2: Commit** `docs: name tasks by alias/id in lasting text; plans leave ticket status to review (g1/7cdc779)`
- [ ] **Step 3: Draft the skill edits** from the design's goal 6, and show the user the diff of both files. Wait for their go-ahead before saving.
  - **prepare-plan:** the model table row and step 3 headings use `(k2/3f9a2c1, …)`.
  - **finalize-plan:** the model table; step 2 finds commits by id and still accepts a bare alias for older plans; step 4 `while doing <alias/id>`; step 7's `tasker done` command.
  - **Both:** the conditional line "If `view` prints the task header as `alias/id`, write that form; otherwise the alias."
- [ ] **Step 4: Save them** after approval. They are not in this repository, so there is no commit.

### Task 5: Convert bare aliases in open tasks and active docs (y3/1611cb3)

Runs after Tasks 1 and 2 are merged into the working branch, so `view` prints the form and `alias/id` resolves.

**Files:**
- Modify: every `.md` directly in `docs/superpowers/specs/` and `docs/superpowers/plans/` (not `done/`), this plan included.
- Board: descriptions of open tasks.

- [ ] **Step 1: Build the alias → id table.** Use `go run ./cmd/tasker list --all --color never` for the aliases, and `view` for each alias referenced. Alternatively, write a throwaway `main` that prints `Alias, ID[:7]` from `app.Open(".").Board().Tasks`; never commit it.
- [ ] **Step 2: Find the references.**
  - In the docs, grep for `\b[a-z][0-9]\b` and `\([a-z][0-9](, [a-z][0-9])*\)`.
  - On the board, check every open task's description.
  - Judge each hit by hand. `a1`, `h4`, `S2` or `p3` can be ordinary text (slice names like S2 and Y5 are not aliases), and the table tells you which aliases exist. Leave a hit that is not a task reference alone.
- [ ] **Step 3: Rewrite the docs.** Each task reference becomes `alias/shortid`, using the alias as it was when the text was written, which is today's alias for everything still on the board. A reference to a task no longer on the board stays as it is, and you list it in the report.
- [ ] **Step 4: Verify.** For every rewritten ref, `go run ./cmd/tasker view <alias/id> --color never` shows the task the text meant.
- [ ] **Step 5: Commit** `docs: name tasks by alias/id in active specs and plans`
- [ ] **Step 6: Board.** Rewrite bare aliases in open tasks' descriptions the same way with `tasker edit --desc`, including `Found by: … while doing <alias>` lines. Report what changed.
