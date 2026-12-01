# Quick round: list and command polish

Date: 2026-12-01. Status: approved.

## Intent

Triage of the tickets on the board split the work into three rounds: this quick
round, first-class categories (g3, with t2, w4, b2), and the TUI round (n5, j3,
v3, q6, y4). Postponed: f6, b5, q4 (category `later`). This round clears the
small, unambiguous items so they ship in one release before the larger designs.

## Goals

- **k2** — `list` no longer prints a leading blank line (it was kept for parity
  with the Python tool, `render/list.go` `tree()`).
- **i9** — one blank line between category groups in `list`.
- **x5** — without `--all`, pending rows drop the blank marker column
  (`x5:     title` becomes `x5: title`). Pending titles no longer align with
  `[~]` rows; accepted.
- **e8** — `-V` as a short form of `--version`.
- **j6** — a task moved to the root takes the category of the root story it
  came from. `move --help` and the README change to match.
- **e9** — `tasker edit <ref>` with neither `--title` nor `--desc` opens git's
  editor (the same resolution the TUI's `E` uses). The file reads like a commit
  message: first line the title, the rest the description. Unchanged text
  changes nothing; a failing editor is an error and changes nothing.
- **i5** — remove the three-level depth limit: `maxDepth`, `ErrTooDeep`,
  `ErrSubtreeTooDeep`, the help texts (root, new/add, move), the README
  paragraph, and the tests that pin the limit. Deep refs keep the dim style at
  depth 3 and below.

## Non-goals

- b2 (`cat` with several refs) moves to the categories round: several refs make
  `cat <ref>... [<slug>]` ambiguous, and `cat`'s syntax is redesigned there.
- Anything about categories or the TUI.

## Approaches

Each item has one obvious fix, so no alternatives were weighed. Build: one
commit per item, test first, released together.

## Left to the builder

- Exact wording of the changed help texts and README lines.
- Whether the context trees other commands print (`Context`) follow the same
  spacing as `list` — they should, since they share `tree()`.
