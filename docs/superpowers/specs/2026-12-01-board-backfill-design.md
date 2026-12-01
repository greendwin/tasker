# Board backfill: specs as tasker stories — design

Date: 2026-12-01. Status: approved. Size: small change (board data + CLAUDE.md).

## Intent

The tasker board should answer both "what is next" and "can an agent pick this up and
run". Today the unfinished parts of the rework spec live only in
`docs/superpowers/specs/`, and the finished work has no trace on the board.

## Convention (decided now)

A task's label says how far it has been worked out:

- `spec` — the design is settled; a story with it is ready to be planned.
- `plan` — the task carries an implementation plan, ready to execute.
- no label — a placeholder or a user-written ticket; brainstorm it first.

Labels are applied once tasker has its own `label` command (Polish slice). Until then
the convention is recorded in `CLAUDE.md` and in the Polish story.

## Goals

- Open stories, category `features`, one per unfinished slice of
  `2026-11-27-tasker-go-rework-design.md`: Sync and journal (§Sync, §Journal,
  §Configuration), MCP server (§MCP), Search (§Search), Migration (§Migration),
  Polish (§CLI, §Suggested slicing item 10).
- Each description: a 3–6 line summary of the spec's decisions, then a
  `Spec: <path> §<section>` line.
- Polish gets a subtask "apply spec/plan labels to existing tasks".
- Closed history stories, one per finished piece, each with a short summary, its spec
  path, and a done subtask per plan naming its file in `docs/superpowers/plans/done/`
  (or `plans/` for the quick round): read and write path, hierarchy and order, TUI
  read-only, TUI interactive, versioning, mcp-tasker migration guide, quick round.
- The quick-round story names k2, i9, x5, e8, j6, e9, i5 rather than moving them.
- `CLAUDE.md` documents the label convention and that agents creating tasks from
  specs/plans follow it.

## Non-goals

- Touching g3, its subtasks, the TUI-round tickets, or `later`.
- Applying labels via raw `git bug`.
- Moving the quick-round plan to `plans/done/` (waits for the release).

## Approaches

- Pointer + summary in the description (chosen): the file stays the source of truth.
- Full spec text copied in: self-contained, but drifts and the rework spec is long.

## Left to the builder

- Exact summary wording and story titles.
