# TUI status keys: deterministic, review on Shift+S

Task: `c2/0e28553`. Replaces "Status keys toggle" of `2026-12-24-tui-keys-design.md`.

## Why

- A second press of a status key goes back to the task's previous status, read from its
  history. The user does not remember that history, nor see it, so the result surprises:
  `s` on an in-progress task can send it to review.
- `r` (review) and `ctrl+r` (the review view) are easy to mix up, and setting review by
  hand is rare.

## Goals

- What a status key does depends only on the key and the status on screen.
- Review is `S`; `r` is unbound.

## Non-goals

- Undo of a status change: that is `q4` TUI undo/redo. Until it lands, a slip is put
  right by setting the right status by hand.
- The CLI, the MCP server, and the views (`F2`-`F4`, `ctrl+s`, `ctrl+t`, `ctrl+r`).

## Anti-goals

- A status key that does something other than its hint.
- Any memory of earlier statuses in the TUI, stored or of the session.

## Behaviour

A key sets its status; on a task already in that status it resets to pending.

| key | pending | in progress | in review | done | cancelled |
|---|---|---|---|---|---|
| `s` | in progress | pending | in progress | in progress | in progress |
| `S` | in review | in review | pending | in review | in review |
| `d` | done | done | done | pending | done |
| `x` | cancelled | cancelled | cancelled | cancelled | pending |
| `R` | nothing | pending | pending | pending | pending |

- With marked rows a key only sets its status, as today.
- Unchanged: the question about open subtasks before a close or a review, the effects on
  parents, refusing stubs.
- Hints: a key that would reset reads `reset` (`s reset`), in place of `back to <status>`.
  `R` has no hint on a pending task.
- `S` is hinted as `R` is: in the bar shown while Shift is held, and in the usual bar only
  with marked rows. The key window lists it on every terminal.
- The key window's status heading reads `(press again to reset)`.

## Approaches

- **A. A second press resets to pending.** Picked: it is the ticket's "fresh start", and
  `s` stays a quick on/off. Cost: a double press of `d` reopens the task as pending.
- **B. Keys only set; a second press does nothing.** No key has two meanings, but stopping
  a task takes `R`.
- **Going back only right after your own change**, by history otherwise pending. Dropped by
  the user: going back is undo's job.

## Constraints

- `Task.PrevStatus` stays: the app uses it to return a parent to review once rework beneath
  it is over. Only the TUI stops reading it.

## Left to the builder

- Tests: every cell of the table; marked rows only set; `r` writes nothing; the hints in
  both bars; the key window still fits uncut at 80x24.
- README's status table and text, and a CHANGELOG entry that calls out both changes as
  behaviour changes.
