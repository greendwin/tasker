# Review is for leaves — pre-merge wave — design

Date: 2026-12-02. Status: approved. Size: small changes.

## Intent

Land `prototype-quick-wave` clean: fix the findings its final review filed, take two
small TUI items, and settle y6 by a rule rather than a special case — only a task
without subtasks is reviewed. A parent's status speaks for its children: in progress
while work is open beneath it, done once all of it is done or cancelled.

## Goals

- **Review is leaf-only.** `review` refuses a task that has subtasks:
  "tasker: <ref> has subtasks; only a task without subtasks goes to review". Refused
  whole, before any write, like the other refusals. The TUI's review key on a parent,
  or on a marked batch that holds one, writes nothing and says the same in the status
  bar (warn style).
- **Heal** turns a parent found in review into in progress: shown by `view`, written
  back by the next write, like the other repairs.
- `done --rev` needs no special case any more: it finishes leaves and auto-close
  finishes their parents. The `forced`/`allIn` path in `runStatus` (3b7b90d) is removed.
  y6 is cancelled.
- **Findings:**
  - i7: TUI — the cursor follows its own task after a marked batch move; capture it
    before the write.
  - u4: `move --delete` prints a "deleted" headline for every named task that was
    removed, also one removed with its forced parent and those removed before a
    part-way failure.
  - l5: "has 1 subtask" / "has N subtasks".
  - p5: `reset --force` on a pending task whose subtasks were reset says so instead of
    "was already pending".
  - d1: only an unindented `#` (not `##`) first line is a title.
  - d6: `done [<ref>...] [--rev]` in done's usage line.
  - m7: check whether `(+N subtasks)` should count only hidden subtasks; fix, or cancel
    m7 if it already does.
- **h8:** category actions on the (uncategorized) group say why they do nothing.
- **d9:** pgup/pgdn step by display rows (blank lines between categories count).

## Non-goals

- A pending parent going to in progress when a child starts (unchanged).
- u1 (folded into f3), g1 (left for the user), y4 (cancelled, covered by j3).

## Approaches

One sensible way for the rule: refuse at `plan()` time, as close/force refusals are,
and repair old data in Heal. Letting parents enter review automatically was
considered and rejected by the user: a parent is never in review.

## Left to the builder

- Exact status-bar wording for h8 and p5's headline.
- Where in Heal the review repair sits.
