# Labels, comments and todo — design

Story a0/b1d5e1c. Settled in an lplan round on 2026-12-17. Builds the CLI and TUI write
side of the rework spec's §Labels and comments (2026-11-27-tasker-go-rework-design.md);
the MCP tools are h7/4052f8a's.

## Intent

The functional prototype replaces mcp-tasker. Agents need labels, comments and a todo
queue, and the MCP server (h7) is a thin layer over the app calls built here. Labels and
comments are already *shown*: `tasker view` and the TUI detail panel print "Labels:" and
"Comments:" (render.Detail). This wave adds the commands that write them, the todo
queue, and labels in list rows.

## Goals

### Labels (u8/6e31546)

- `tasker label <ref>... [--add a,b] [--remove c]`. Flags carry labels (repeatable,
  comma-separated); positionals are refs. Neither flag → refused, like `edit`.
- One SetLabels operation per task; the whole run is one board command (one commit,
  summary verb `label`). Labels a task already has, or removals it lacks, write nothing;
  a task whose labels did not change is reported "labels already up to date" and not
  highlighted.
- Output: per task the headline `Task <ref> labelled` (or the up-to-date wording), then
  the named tasks in context, as `edit` prints.
- Validation, before any write: a label is refused when it is empty, contains
  whitespace, a comma or a control character, or starts with `t:`. Case is kept. The
  same label in --add and --remove is refused.

### Comments (t0/561843c)

- `tasker comment <ref> [-m <text>]`. Without `-m` (and on a terminal) git's editor opens
  on an empty file; `-m -` reads the body from stdin. The body is trimmed of trailing
  whitespace; an empty body aborts with `tasker: empty comment, nothing written` and
  exit 1. Without `-m` and not on a terminal → refused, naming `-m`.
- One git-bug AddComment operation, under interrupt.Hold like every write; one board
  command (summary verb `comment`).
- Output: headline `Task <ref> commented`, then the task in context.

### Todo (o1/ff27558)

- `todo` is an ordinary label, not a `t:` one.
- `tasker todo <ref>... [--scope s]` adds `todo`, or `todo/s`.
- `tasker untodo <ref>... [--scope s]` removes `todo` and every `todo/*` label the task
  carries; with `--scope`, only `todo/s`.
- `tasker list --todo[=s]`: without a value it matches `todo` and any `todo/*`; with one,
  exactly `todo/s`. Shows the matching open tasks with the tasks above them, rendered
  the way `--rev` renders its set. Refused together with refs or `--rev`.
- The queue order is the board order; `tasker order` reorders it.

### Labels in rows (m1/2bb0f11)

- List rows (CLI and TUI, one renderer) show user labels after the title: `#todo #spec`.
- At most three, in the task's label order (sorted), then `+N` for the rest.
- Colour: each label a stable colour from a small palette (hash of the label) that
  avoids green (done) and blue (refs); `todo` and `todo/*` always yellow. A cancelled
  row draws its labels in the cancelled style. Without colour, the same text.
- `view` and the detail panel keep their "Labels:" line.

### TUI keys

- `t` toggles todo on the cursor row or the marked rows: if every target carries a
  todo label, untodo all (removing `todo` and every `todo/*`), else add `todo` to those
  without one. One command.
- `L` opens a one-line prompt `labels: ` prefilled with the labels the cursor task
  carries, or with the labels every marked task shares; on enter, labels added in the
  prompt are added to each target and labels deleted from it are removed. Labels only
  some marked tasks carry are not touched. Same validation as the CLI; a refusal shows
  in the status bar.
- `n` opens $EDITOR on an empty file and adds its text as a comment to the cursor task;
  an empty text writes nothing.
- All three refuse unreadable stubs, as the other write keys do.

### Board labels (j7/bd4f4a6)

Once `label` exists: every open or closed story that cites a spec gets `spec`, every
plan subtask gets `plan` (CLAUDE.md §Labels). A board step at the end of the plan, run
with the branch build; no commit.

## Non-goals

- MCP tools (h7/4052f8a).
- A general `--label` list filter (search, c2/37c3ec2).
- Editing or deleting comments.
- A separate queue order for todo.

## Constraints

- Windows: no shell assumptions; stdin and editor paths go through existing helpers.
- Stored text is filtered with stripControl wherever it is printed.
- README command table, TUI key table and CHANGELOG Unreleased are updated.

## Approaches

Chosen in the lplan round: labels as flags (positional `+x -y` clashes with cobra's flag
parsing); todo as a plain label with board order as queue order (no t:todo order key);
`#label` in rows (brackets read as status markers); TUI label prompt prefilled and
diffed (reuses the prompt widget; no picker).

## Left to the builder

- The palette's exact colours and hash.
- Where the label validation lives (app or task package), as long as CLI and TUI share it.
- Status-bar wording for the TUI keys' results.
