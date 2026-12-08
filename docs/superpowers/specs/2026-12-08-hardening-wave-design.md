# Hardening wave — design

Date: 2026-12-08. Status: approved. Size: small changes, in three groups, two plans.

## Intent

Clear the bugs and loose ends left by the board storage slices S1–S3 and the status
round before S4 (h9/e1deb09) builds migration on top of them. No new feature. Chosen
through `/next-wave` (waves B and C, plus z6, f2, g5, b0).

## Goals

### Group 1 — report what landed when the board cannot be read back

A write lands, then the reload after it fails. Today `done` prints right headlines
beside a stale tree, and `move`, `add` and `order` report nothing. The rule, for every
writing command (decided): **headlines yes, tree no.** Each command reports what it
wrote as the task stood before the write plus what that write set — the shape
`SetStatuses` already has (`plannedTasks`) — then the error ("written, but the board
could not be read back"), and draws no context tree. In the TUI the status bar lists
what landed and the next refresh redraws.

- **p0/a59e17e** — `runMove` reports a task as moved whenever `Move` says moved, even
  with an error (the follow-up parent-status write failed). Re-running must not be the
  only way to see the move landed.
- **k3/df01c69** — `Move`, `Create` and `writeOrder` return what landed (moved task,
  created task, placed tasks, pulled ancestors) as copies when their final reload
  fails, instead of nothing; `runMove`, `runCreate`, `runOrder` print them.
- **x8/72a5d11** — `runStatus` skips `render.Context` when `SetStatuses` returns a
  reload error.
- **d3/d5d0ee5** — `applyChanges`' callers report pulled-back ancestors as copies at
  the status each write set, not off the stale board, when the pull-back reload fails.
- **j9/3a2d245** — the TUI reports ancestors pulled back by a `Create` that then failed
  (it needs `Create` to return them with the error, as `Move` does).

### Group 2 — storage hardening

- **z6/978a86f + b0/455c5e4: one config loader.** `gitconfig.Discover` already finds a
  linked worktree's own git dir, `config.worktree` and `safe.directory` path when given
  the worktree folder; tasker gives it the common git dir instead (`open.go`,
  `scope.go` `readIdentity`, `gc.go` `gcAuto`). One helper loads the config from the
  worktree root (found by walking up from the start dir); the three callers use it, so
  `includeIf onbranch:/gitdir:`, `extensions.worktreeConfig` and `safe.directory` match
  git. Objects, refs and `<gitdir>/tasker` stay in the common dir. Also from z6: an
  implicit `extensions.partialClone` key (no value) is refused like a valued one. Also
  from b0: an unscoped write reads the identity only when it writes; `Unsquashable`
  goes through the scope helpers; the squash test checks the trailing newline.
- **f2/80d82cf: tasker rebuilds the clocks (decided, option A).** Before git-bug's
  cache opens (`openCache`, both storages), when the `bugs-create` or `bugs-edit` clock
  is missing or corrupt, tasker scans every entity's clocks the way git-bug's
  `readAllClocksNoCheck` does but **skips** an entity whose commits, trees or clock
  entries cannot be read, and creates the clocks (`GetOrCreateClock` + `Witness`, as
  git-bug does, safe against a concurrent rebuild). git-bug then finds usable clocks
  and never runs its strict scan. A skipped entity becomes a stub through S3's existing
  never-loaded check. Removes the known limit in the board storage spec §S3 and the
  empty edit-clock entry in `testrepo.Damage`.
- **g5/25ee985: boardStorage edge cases.** `ReadCommit` on a blob returns
  `repository.ErrNotFound`; `readNode` accepts `tasker-node` only as the expected object
  type; `entityPath` refuses an empty namespace and `/`, NUL or control characters in
  namespace or key; a `refs/tasker/data` pointing at a missing or non-commit object, or
  a malformed head blob, fails with an error naming the ref and, for an entity, its id.
- **w5/7b0dee6** — `gcAuto` reads `gc.auto` as git does, with k/m/g suffixes
  (`Config.Int`); a test pins the boundary: exactly ceil(gc.auto/256) entries in
  `objects/17` do not trigger gc, one more does.

### Group 3 — easy fixes

- **r6/0e598db** — S3 spec §Showing them: drop "delete" from the TUI's refused group
  actions (only CLI `cat rm` deletes, refused through `ResolveCategory`).
- **t4/dfcac55** — rewrap the two overlong lines in the board storage spec's S2 gc
  paragraph.
- **v7/bb27046** — the S3 test gaps listed in the ticket: FiledUnder order with several
  stories under one stub and sort of several stubs; a real OrderFront assertion in
  `TestSiblingsOfAStubCanBeReordered`; the `: <error>` part in
  `TestDamagedTaskWarnsByName`; the leftover `_ = out`; the e2e heal step asserts a
  heal; Context of a subtask of a filed story; a non-vacuous expandCount test; a
  Color:true test for the dimmed `??` row. PullChain-before-a-stub stays untested
  (unreachable while stubs are always pending).
- **n1/3f9c712** — one `(*Unreadable).Text()` for the stub text used by
  `AmbiguousError` candidates and `UnreadableError`; one count-and-wording helper for
  `render.UnreadableWarnings` and `render.UnreadableStatus`.
- **r1/0d68df5** — the CLI does not print the unreadable warnings again after the TUI
  exits (the TUI's status bar already showed them).
- **c0/6bdf6f8** — `App.Command` closes the scope in a `defer`, so a panic inside `fn`
  leaves no open scope.
- **b7/931aa89** — the TUI status bar ranks error > warning > notice: a notice after a
  warning from the same action is shown after it, never in its place.
- **n3/f4b9027** — the `tasker: heal` commit body lists the repairs that were written,
  not the planned ones; a test asserts the body.
- **q3/fe3cfb7** — `render.Summary` parses digits with `strconv`; an empty `Verb` is
  refused (tested).
- **o4/de845ed** — a test fails if the board branch of `Open` stops wrapping its watcher
  with `withBackstop`.
- **h3/25ca3ab** — the two-process test checks each squash commit is on the board ref's
  first-parent chain; a helper whose peer fails to start gives up instead of polling to
  the test timeout; the poll interval is a named constant.

## Non-goals

- S4 migration, sync, and the other open stories.
- The other storage follow-ups: s1 (read performance), q7 (Ctrl+C lock), j5 (stale
  watching snapshot), y8 (`decide:` on `c` beside a stub).
- A patched board for drawing trees after a failed reload.

## Approaches

- **f2:** (A, chosen) tasker rebuilds the clocks tolerantly before git-bug opens —
  works on both storages, no git-bug change, ~40 lines repeating git-bug's scan;
  (B) patch git-bug to skip damaged entities — cleaner, but a fork until upstream takes
  it; (C) keep the limit and only improve the error.
- **Group 1:** (1, chosen) headlines from copies, no tree — one rule for every command,
  reuses `SetStatuses`' shape; (2) draw from a board patched with the copies — same
  output as a normal write, but new machinery for a rare failure that draws whatever it
  does not patch wrongly, silently.
- **Packaging:** (1, chosen) one design, two plans — plan 1 group 2 (storage, the risky
  part, reviewed alone), plan 2 groups 1 and 3 (small edits above the storage layer);
  (2) one plan — one review over ~21 tickets in every package; (3) three waves — more
  paperwork, groups 1 and 3 share files.

## Calls made by Claude (correct if wrong)

- b7's ranking (error > warning > notice; notice appended after a warning).
- c0 uses `defer`; a panic still crashes the CLI.
- r1: no warnings after the TUI exits.
- f2: an entity with a missing or malformed clock entry is skipped like a damaged one.
- g5: errors name `refs/tasker/data` and the entity id.

## Left to the builder

- How copies are built in `Move`, `Create` and `writeOrder` (as `plannedTasks` does)
  and the exact "could not be read back" wording.
- How the worktree root is found for the config loader.
- Where the clock rebuild lives in `internal/gitbug` and how it reads clock entries.
