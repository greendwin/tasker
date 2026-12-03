# Subtask count shows what expanding would show — pre-merge wave — design

Date: 2026-12-03. Status: approved. Size: small changes.

## Intent

`(+N subtasks)` today counts every descendant at every depth once any of them is off
screen, so `o7 (+3 subtasks)` sits above a drawn p7. The annotation should preview
what expanding the row would show: its own subtasks that the current filter lets
through. Land this with the small follow-ups the review-leaves wave filed, before
`prototype-quick-wave` merges.

## Goals

- **m7 — the count rule** (list, Context, TUI and view rows alike):
  - Count the row's **direct** subtasks that pass the current filter: open ones in
    `list`; all in `list --all`; in `list --rev` those in review or leading to one;
    all in a `view` subtask row (view draws closed subtasks).
  - Show the hint only when at least one counted subtask is not drawn under the row.
    A row whose counted subtasks are all on screen has no hint.
  - Exception: the row has subtasks, none passes the filter, and none is drawn →
    show the total of its direct subtasks rather than `(+0 subtasks)`.
- **w3:** `(+1 subtask)` singular, `(+N subtasks)` plural.
- README: the sentence on `(+N subtasks)` and the o7/p7 example match the rule.
- **t3:** the TUI review refusal names the task with `render.Ref` (drops the local
  `refOf` copy).
- **n4:** `move --delete` failing part-way still reports every task already removed,
  including subtasks removed before a named task's own removal failed; tested with a
  failing write.
- **i4:** a test pins pgup whose page ends on a blank row: it lands on the line above.
- **r2:** README repairs paragraph wrapped to the file's width, and no longer says
  nothing in the repository changes (the next write writes repairs back).
- **u6** is cancelled: headlines after the loop in named order stay.

## Non-goals

- Collapsing rows in the TUI (s0). The TUI draws through `render.Lines`, so it takes
  the new count with no change of its own.
- q0, o0, e5, m6.

## Approaches

The count could be the whole subtree (today), hidden descendants only, or direct
subtasks. The user chose direct subtasks that would appear on expanding, under the
current filter, with the all-filtered exception above.

## Left to the builder

- How the filter is passed to the count (e.g. a predicate built where `vis` is built).
- n4's headline wording for subtasks removed before the failure.
