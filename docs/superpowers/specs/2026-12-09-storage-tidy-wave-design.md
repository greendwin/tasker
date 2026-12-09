# Storage tidy wave — design

Date: 2026-12-09. Status: approved. Size: small changes.

## Intent

Small, settled follow-ups that the board storage stories (S2, S3) and the hardening wave
left behind. They ride along with S4 (h9/e1deb09, `2026-12-09-board-storage-s4-design.md`)
so the backlog shrinks while the last storage slice is built. None of them changes what a
command does on success. One plan, one batch, the same shape as the prototype quick wave.

## Goals

- **f9/600f0e6** — `tui needs a terminal` (internal/cli/tui.go) and `UnreadableError.Error`
  (internal/task/unreadable.go) start with `tasker: `, like every other error value. What the
  user sees from `Run` is unchanged (Run strips and re-adds the prefix); wrapped and TUI
  texts become consistent. Tests that compare `Error()` follow.
- **v8/08954a2** — `runTUI` sets `e.tuiRan` only once the TUI has started and drawn, so a
  `tui.Run` that fails at once still lets `warnUnreadable` print the warnings. The builder
  picks the signal (a start callback from `tui.Run`, or Run's error kind); a test drives a
  start failure and sees the warnings.
- **d8/3628b83** — when `move --delete` fails part-way on a named story, the drawn context
  includes that story (with what is left under it), not only the parents of removed tasks.
- **w6/bab6ab7** — `Heal` calls `Unsquashable` only when it writes a repair or a conversion,
  after `netRepairs` has dropped the ones that change nothing. A test: a board whose only
  reported repair nets to nothing keeps the command's single squashed commit.
- **z7/b39fd47** — the eight gitbug tidy-ups as listed in the ticket (absolute configDir once;
  gitOut via gitRaw; clamp or comment the gc.auto int; drop the redundant parents check in
  clocks.go; fold or comment the skipped entity's edit time; check the object type before
  ReadData in ReadCommit; comment validHash as SHA-1 only, since SHA-256 repos are refused;
  .git-file gitdir: comment). No behaviour change beyond the ReadCommit probe order.
- **k1/dd35d2f** — the gitbug test gaps as listed in the ticket.
- **b9/a577e4f** — CLI tests: a board-commit subject test for each writing command; rename
  the misnamed NoCommand test; clarify the warning test's message. The dedupe of named tasks
  moves into `render.Summary` if that reads simpler; otherwise it stays, with a comment.
- **d4/cfa751b** — sweep internal/tui/command_test.go and the touched action files: stale or
  imprecise comments fixed, test names matching what they check.
- **v5/99a812d** — S3 spec Delete bullet says the refusal text comes from `UnreadableError`;
  the board storage spec's overlong lines are rewrapped to its 93-column width.
- Move `2026-12-07-board-storage-s3-design.md` into `specs/done/` (S3, k7/0c85d8f, is done).
  Its open follow-ups (j5/9e2dc3b, y8/b4efdbf) cite it by name, which stays valid.

## Non-goals

Anything with an open choice: the read-back reporting follow-ups (v2, i1, b4, s3, l1), the
`decide:` tickets, q7/f6ddc3b and c3/87fe23f.

## Approaches

One plan for all of it, one task per ticket group (errors and TUI start: f9, v8; move
--delete context: d8; heal: w6; gitbug: z7, k1; CLI/TUI tests: b9, d4; docs: v5 and the
spec move). Separate plans per ticket were the alternative; rejected as the noise the batch
exists to avoid.

## Left to the builder

How v8 learns the TUI has drawn; whether b9's dedupe moves; the exact test names.
