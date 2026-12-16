# Premerge follow-ups — design

Date: 2026-12-16. Status: approved. Size: small changes. Built in one plan with sync Y1
(`2026-12-14-sync-y1-design.md`, j2/4d4452e), these first.

## Intent

Close the small leftovers of the board-only premerge wave (o5/626abca) and the
pre-release wave while that code is fresh, before sync adds to it. Each ticket names its
fix; nothing here changes behaviour a user sees except wording.

## Goals

- **o8/8acb76d, premerge test gaps.**
  - `TestIdentityLastTaskerIdentityWins` uses two board identities, so last-value-wins
    is told apart from any-value-that-resolves.
  - A repository with only tracking-only identities and no tickets: upgrade prompts for
    `1 identity`.
  - A long hint in a narrow TUI status bar.
  - The `ErrImportChanged` + failed heal `errors.Join` path, pinned as it prints: the
    changed-tickets error with its advice, then the heal error on a line of its own,
    each behind one `tasker:` (two errors, two lines; no prefix doubled).
  - The plural (`them`) forms of the fetched-only-tickets prompt lines are pinned.
  - `TestMoveMergesUnindexedEntities` closes `old` once; `import_test.go` (~1220 lines)
    is split by topic.
  - Not done: a move importing tracking identities left after the merge. Judged
    effectively unreachable; the plan records why.
- **z3/00c4214, wording and style nits.** The over-long doc comment on `change`
  (`internal/gitbug/write.go`); goimports grouping in `gitbugtest_test.go`; `oldTracking`
  and `mergeFailure` comments say git-bug's refs, not "old"; the move merge error's
  `merged already: ...` line reworded (builder's wording).
- **q9/a3b1569.** `TestTUIHeldSignalLeavesQuittingToTheTUI` points the interrupt notice
  at a buffer and asserts it stays empty, instead of being renamed.
- **h1/a1eac32.** A sub-case of that test whose fake `runTUIProgram` fails: a later
  held signal exits 130.
- **w8/5bf97d1** is cancelled, not built: CHANGELOG 0.5.0 already has the Ctrl+C hold,
  the 40-hex refs and the `git-bug.identity` messages, and README mentions the 40-hex
  refs.

## Non-goals

- The other premerge-wave tickets (v9, y7, h8, d9): open questions or larger work.

## Approaches

Each item had one sensible way. For q9 two were weighed: rename the test to speak of
exits only, or let it see the notice (chosen: it then guards the silence it is named
for).

## Left to the builder

- How `import_test.go` is split; the new `merged already` wording.
