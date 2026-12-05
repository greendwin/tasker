# Prototype decisions and permanent ids — design

Date: 2026-12-06. Status: approved. Size: small change.

## Intent

The user prefers polish and quality over pushing ahead. Before S2 starts, settle the open
decisions that would otherwise shape later storage and sync work wrongly, and stop writing
aliases into anything meant to last. Aliases are volatile: they are recycled once all 260 are
in use, renumbered by `alias compact`, and (after h0/82c91d3 below) repaired when two tasks claim one.
Ids are permanent, so lasting references must use them.

## Decisions taken (to record in the specs)

- **h0/82c91d3 (S3), alias reuse is accepted.** A hidden newer-format entity's alias may be reused;
  a newer build that later sees two tasks with one alias gives one of them a fresh alias (the
  existing duplicate repair). Writes to an unreadable task are refused by id. Subtasks of an
  unreadable task show under a placeholder unreadable task in `task.Board` (no nil parent).
  An unreadable identity makes the whole board refuse to open with "needs a newer tasker".
  The board layout does not change.
- **z9/c5e15ca (S4 and sync), where a remote keeps the board.** On a remote the board is the hidden
  ref `refs/tasker/data`, not a branch. tasker keeps each remote's board at
  `refs/tasker/remotes/<remote>/data`, updated only by `tasker sync`. S4 converts old
  `refs/remotes/<r>/{bugs,identities}/*` into that ref, which is how `move --delete` keeps
  knowing what was pushed (u1/b215855). Rejected: a `tasker/board` branch, which hosting treats as a
  branch (it shows in the branch list and in hosting banners, and branch rulesets must
  exclude it; CI does not run, since the board has no workflow files).
- **z9/c5e15ca, the rest of the S4 outline.** Back up first; then merge each remote's old tracking
  refs into the local old refs with git-bug's merge (any failure aborts before anything is
  deleted); then convert. Conversion walks each entity's commits parents first (a post-order
  DAG walk, not git-bug's `ListCommits` order). The parity check compares everything a task
  shows: title, description, status, labels, parent, category, comments, timestamps,
  authors and operation count.
- **S4 and r7/e6f8123, migration is explicit.** One `tasker upgrade` brings any old format onto the
  board: git-bug refs (S4) and the Python `.tasker/` tree (r7/e6f8123). Until it runs, every command,
  reads and writes, keeps working on the old storage. After Y5, commands print a one-line
  hint to run `tasker upgrade`.
- **g8/8797cc3 (S2), the squash rule.** Squash only when every write of the command sits directly on
  the previous one of the command (each write records its parent) and the command succeeded;
  otherwise the separate commits stay. Multi-ref commands (`done a b c`, `move`, TUI batches)
  open one scope around the whole loop, so App needs a scope wrapper the CLI and TUI call
  once per command. A fresh repository's identity commit folds into the command's commit.
- **d5/ddc335c, no per-repository override.** Left as is while the board is opt-in. Explicit
  migration makes the override unnecessary after Y5: a repository with old refs stays on
  them until upgraded, and Y5 retires `tasker.storage`.

## Goals of this wave

1. **Record the decisions.** Update `2026-12-04-board-storage-design.md` §S2, §S3, §S4 and
   `2026-12-04-task-storage-and-sync-design.md` (remote ref placement) as above; fix r0/ffbd382
   ("until Y5" names the sync story). In `2026-11-27-tasker-go-rework-design.md` §MCP,
   responses return the id as `id` and the alias as a separate `alias` field. Record the
   relevant decision on h0/82c91d3, z9/c5e15ca, g8/8797cc3, d5/ddc335c, h9/e1deb09, r7/e6f8123, v1/0581be4 and h7/4052f8a, then close h0/82c91d3, g8/8797cc3, z9/c5e15ca and d5/ddc335c.
2. **Ids visible.** `render.Detail` (used by `view` and the TUI detail panel) writes the
   header as `alias/shortid: [ ] title`, where shortid is the 7-character id prefix the
   README already uses. A task without an alias shows the short id alone, as today.
3. **`alias/id` accepted as a ref.** `task.Board.Resolve` (and category refs if they take the
   same form, a builder's check) splits on `/`, resolves by the id part (full or unambiguous
   prefix) and ignores the alias part; an unknown id part fails even when the alias part names
   a task. Help text and README §Refs describe the form and say aliases are for typing.
4. **The rule, written down.** CLAUDE.md: anything meant to last (commit messages, task
   descriptions, specs, plans) names a task as `alias/id` or by id; aliases are for talking
   to the user and for typing. g1/7cdc779: plans never mark tickets done in a commit step; ticket
   status is left to review and finalize-plan.
5. **Convert existing references.** Open tasks' descriptions and the specs and plans outside
   `done/` that name tasks by bare alias switch to `alias/id`. Commit history and `done/`
   files stay as they are.
6. **The user's own skills (outside the repo, approved by the user).** Only where an alias
   lands in lasting text; reports to the user keep aliases.
   - `prepare-plan`: plan headings `### Task N: … (k2/3f9a2c1, i9/b07e4d2)` (model table
     and step 3).
   - `finalize-plan`: the model table (heading and commit messages use `alias/id`); step 2
     finds a ticket's commits by id, still accepting a bare alias for older plans; step 4
     `Found by: … while doing <alias/id>.`; step 7's after-merge `tasker done` command uses
     `alias/id`.
   - Both: one conditional line, since they serve other repositories whose tasker may be
     older: "If `view` prints the task header as `alias/id`, write that form; otherwise the
     alias." Shown to the user as a diff before it is saved.

## Non-goals

- S2 itself and the tickets under it (n9/a5c367b, h4/96a20e8, z6/978a86f, g5/25ee985, s1/865c399, u5/a225176, q7/f6ddc3b); the next wave.
- Ids in TUI tree rows or `list` output.
- Building the MCP server; only its spec changes.
- Rewriting commit history or files in `done/`.

## Approaches

- Id display: **(A) `alias/id` in the header**, chosen by the user, so the form for docs is
  exactly what is on screen; (B) a separate dim `id` line, rejected because the user would
  assemble the form by hand.
- Wave scope: **decisions and ids first, S2 next as its own wave**, chosen by the user over
  pulling S2 tickets forward.

## Left to the builder

- Exact help and README wording.
- Whether the header colours the `/shortid` part dimmer than the alias (my call: same style
  as the alias, so it copies as one token).
- How to find bare aliases in docs: a table of current alias → id from `tasker list --all`,
  applied by hand with review, not a blind regex (aliases like `a1` collide with ordinary
  text).

## Testing

`go test ./... && TASKER_TEST_STORAGE=board go test ./...`. New tests: the header form in
`view` and the TUI detail panel (with and without an alias); `Resolve` on `alias/id` with a
matching alias, a mismatched alias, an unknown id, and an ambiguous id prefix.
