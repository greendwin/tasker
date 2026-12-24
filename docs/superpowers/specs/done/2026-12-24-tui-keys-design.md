# TUI keys: one key table, toggling statuses, hints that fit the row — design

Agreed through brainstorming on 2026-12-24. First wave on the road to feature complete
(search, TUI sync, sync robustness, journal, undo/redo, shell completion follow it).
Tickets folded in: i6/90db6f8, s6/df4b314, r9/c5a90c8, m4/64626e4, p2/16dd419.

Builds on the fixes wave (r7/53f4e03, `2026-12-24-fixes-wave-design.md`), which lands
first: its f8 (a second esc discards changed text) and i8 (root order judged within the
category) change the same TUI code this wave rewrites.

## Intent

The TUI's keys grew one at a time, and it shows:

- five status keys (`s r d x o`) that each set one fixed status; `o` reads as nothing,
  and a status set by mistake has no quick way back;
- `enter` opens the detail pane, which `tab` already does, while editing a title, the
  most common edit, sits on `e`;
- the status bar prints one fixed list of about twenty keys per row kind
  (`internal/tui/tree.go:15`), cut off on a normal terminal and never saying what a key
  will do to *this* task;
- there is no list of every key.

The waves after this one (search, TUI sync, undo) each need keys (`/` and match
stepping, `F5`, undo/redo). Settling the whole map once, with one place every key lives,
beats squeezing each new key in.

## Goals

### One key table

- Every normal-mode key is an entry in one table in `internal/tui`. An entry has:
  - its key or keys (`"s"`, `"up", "k"`);
  - its group in the key window (moving around, status, editing, labels and comments,
    marking and moving, view);
  - where it applies: a check on the context (task row, category header, empty board,
    marked rows);
  - a function that words its hint for the row under the cursor (`start`,
    `back to review`);
  - whether it appears in the status bar, and its rank there;
  - the action.
- Key handling, the status-bar hints and the key window all read the table. The big
  `switch` in `Model.key` (`internal/tui/model.go:216`) goes.
- Edit, move, prompt and confirm modes keep their own key handling; their hints may stay
  fixed strings. Whether they also become tables is the builder's call.

### Status keys toggle

| key | sets | pressed on a task already in that status |
|---|---|---|
| `s` | in progress | back to its previous status |
| `r` | in review | back to its previous status |
| `R` | pending (reset) | back to its previous status |
| `d` | done | back to its previous status |
| `x` | cancelled | back to its previous status |

- `o` is removed; `R` replaces it.
- **Previous status** is the status the task had before its current one, read from the
  task's own history, so it survives quitting the TUI and covers statuses set by an
  agent, the CLI or another TUI. A task with no earlier status (created straight into
  its current one) goes back to pending.
- **With marked rows** a status key only sets its status, never goes back: marked tasks
  can each have a different previous status, so "back" has no single meaning.
- Everything else about a status write is unchanged: the confirm before closing or
  reviewing open subtasks, starting raises pending ancestors, stubs are refused, the
  report of what landed. Going back does not undo those side effects (subtasks a done
  closed stay closed; ancestors a start raised stay raised).

### `enter` edits

- `enter` on a task row edits its title in place (today's `e`). `e` stays as a second key
  for it.
- `enter` on a category header renames the category in place (today's `e` there). Folding
  stays on `h`/`l` (left/right).
- The detail pane is `tab` only.
- **Create edits inline (r9).** `c` and `C` open an empty edit row in the tree where the
  new task will land (the end of its parent's subtasks, or of its category for a story),
  instead of the status-bar prompt. `enter` creates it, `ctrl+e` moves to the editor with
  the title as typed (as the prompt does today), and an empty title creates nothing.
  `esc` behaves as the fixes wave's f8 makes it behave in every text entry (typed text
  needs a second `esc` to discard); the inline create row keeps that.

### Hints that fit the row

- The status bar's left side shows a handful of entries (about five to seven) that apply
  at the cursor, in rank order, worded for the row: on a pending task `s start`, on a task
  that went from review back to in progress `s back to review`. It always ends with
  `? keys`, which is never cut off.
- With marked rows it shows the batch keys (`esc clear` first, then the status keys,
  `m move`, `# cat`), and status hints read as plain sets.
- On a narrow terminal, entries drop from the end, whole, before `? keys`.
- The mode badge (`EDIT`, `MOVE`, `N MARKED`) and the right side of the bar are unchanged.

```
 s stop  r review  d done  enter edit  space mark  ? keys
```

### The key window

- `?` opens a window drawn over the tree listing every normal-mode key, grouped, with each
  group's heading. `esc`, `?` or `q` closes it; other keys do nothing while it is open,
  except `ctrl+c`, which quits.
- It comes from the key table, so it cannot list a key that does not exist or miss one
  that does. Its key texts and wording are window-only fields of the table, short enough
  for two columns at 80 cells; the status-bar hints and the README's tables keep theirs.
- Each group is a heading over its keys, one binding a line, the key texts in a column
  aligned within the window column. Related keys share a line (`k j`, `g G`,
  `pgup pgdn`, `h l`, `enter e`, `c C`, `m M`, `J K`, `ctrl+d u`, `a A`): the first of
  a pair names both, its partner is drawn on its line and not again.
- The status keys flow side by side under one heading that says they toggle:
  `status  (press again to go back)`, then `s start`, `r review`, ... without a
  `/ back` on each.
- Groups, whole and in table order, stack into columns of even height: 3 from 120 cells
  wide, 2 from 80, 1 below, and fewer when the chosen count does not fit. A blank line
  sets off each group from the one above it in its column. Every key fits
  uncut at 80x24. A window too tall for the terminal ends in
  `… more on a taller terminal`; it does not scroll.
- Whether keys that do not apply at the cursor are dimmed is the builder's call.

```
┌─ keys ───────────────────────────────────────────────────────────────────────┐
│ moving around                           labels and comments                  │
│   k j        up / down                    t         toggle todo              │
│   ctrl+↑ ↓   previous / next category     L         edit the labels          │
│   g G        top / bottom                 n         add a comment            │
│   pgup pgdn  page up / down                                                  │
│   h l        fold / unfold              marking and moving                   │
│                                           space     mark and go down         │
│ status  (press again to go back)          esc       clear the marks          │
│   s start   r review  d done              m M       move / under a parent    │
│   x cancel  R reset                       J K       order down / up          │
│                                           #         set the category         │
│ editing                                                                      │
│   enter e    edit the title             view                                 │
│   enter      rename (on a category)       tab       details                  │
│   E          edit in the editor           ctrl+d u  scroll details down / up │
│   c C        new task / subtask           a A       closed: subtasks / all   │
│   N          new category                 ?         keys                     │
│                                           q         quit                     │
│                                                            esc / ? / q close │
└──────────────────────────────────────────────────────────────────────────────┘
```

### Navigation and move mode

- **`ctrl+up` / `ctrl+down` (m4)** jump to the previous / next category header.
- **Move mode starts before the selection (p2).** For one task, or for siblings that sit
  together, `m` puts the placeholder in the gap just before the first moved row, not after
  the cursor, at the level in that gap that leaves the moved tasks where they are
  (`internal/tui/movemode.go` lists a gap's spots deepest first, so level 0 there would
  nest under the row above). `enter` straight away moves nothing. With marks spread apart,
  or when the first mover sits behind a hidden closed sibling, no spot keeps them in place,
  and the placeholder opens below the cursor. `j`/`k` skip every gap where *every* spot
  would leave every moved task where it is; a gap with at least one real spot stays
  reachable. For marked rows that are not adjacent, few gaps qualify, and that is fine.
  (Planner's call: the ticket asks only that stepping skip the selected rows; this reading
  never hides a real spot.)

## Non-goals

- Keys for later waves: `/` and match stepping (search), `F5` (sync), undo/redo. The
  table must make adding them a new entry, but they are not bound here. Note for search:
  the design's `n`/`N` for match stepping collide with `n` (comment) and `N` (new
  category); that wave decides.
- User-configurable key bindings.
- Previous status in the CLI or MCP (`tasker view`, a `back` verb). The task carries it;
  only the TUI uses it now.
- Undo. Toggling back a status is not undo: it is a new status write, and the history
  keeps both.
- Collapsing stories (s0) and the other TUI tasks not named above.

## Anti-goals

- A hint that says one thing while the key does another.
- A status key that silently does something other than its hint, e.g. going back on a
  marked set.
- Losing typed text to a stray `esc`.

## Constraints

- No new dependencies: the TUI draws everything itself with `render.Styles`, and
  `--color never` keeps working.
- The TUI's existing promises hold: one commit per write, no refresh needed, the cursor
  follows what it acted on.

## Approaches

1. **Own key table** (picked). Keys, groups, context checks, hint wording and actions in
   one entry, read by dispatch, hints and the key window. Hint and action cannot drift;
   no new dependency; fits the hand-drawn TUI. Costs the line cut-off and the window
   layout as our own code, and touches every key's path once.
2. **Charm `bubbles/key` + `bubbles/help`.** Bindings with help text (`SetHelp`,
   `SetEnabled` work per frame), a width-aware short help and a column full help. Saves
   the cut-off and the column layout, but the action stays in our `switch`, the full help
   has no group headings, and it brings `bubbles` and `lipgloss` v2 and a second styling
   system beside `render.Styles`. Worth it only if more Charm components were coming.
3. **Keep the switch, hand-write hints per context.** Smallest change, but every key in
   three places that can disagree: today's problem multiplied.

## How (decided)

- **Previous status is worked out at load.** `internal/gitbug/repo.go` already walks each
  task's git-bug snapshot timeline (for comment times). The same walk derives the status
  after each status-bearing change (open/close, `t:status:` label changes, applying
  `task.DeriveStatus`) and records the one before the current as a new field on
  `task.Task` (for example `PrevStatus`; empty when there is none). Looking it up per key
  press would be too late: the hint needs it on every cursor move.
- **One status write is two operations, and the step between them is not a status.**
  `app.write` (`internal/app/status.go:418`) sets the `t:status:` label, then calls
  `SetClosed`, each its own operation with its own timestamp. Read one at a time they
  leave a status nobody set: in progress → done passes through pending (label removed,
  still open), in review → cancelled through pending (`cancelled` on an open task),
  cancelled → pending through done (label removed, still closed). The derivation drops
  those: a label operation directly followed by an open/close operation on the same task,
  by the same author, within a few seconds, is one step, and only the status after the
  open/close counts. Consecutive equal statuses then collapse. (Planner's call: it works
  on histories already on boards, written by the CLI, MCP, heal and the `.tasker/`
  import, without changing the write path. Each operation is its own commit, so time is
  the only signal: the window is 2 seconds, and a real reset followed by a done within
  2 seconds by the same author reads as one step; past that they stay two.)
  Tests cover each of the three transitions above, and a reset and a done 3 seconds apart.

## Left to the builder

- The table's exact shape, and how contexts are expressed.
- The ranks, i.e. which keys make the status bar per context.
- The key window's layout and size on small terminals, and dimming.
- Whether the mode key handlers become tables too.
- The exact wording of hints.
- Where the empty create row is drawn when the parent is folded or its subtasks hidden.

## Testing and docs

- Every table entry is reachable, and the key window lists exactly the table (a test pins
  it, so a new key cannot skip the window).
- Toggling: each status key on a task in that status goes to the previous status, from a
  history written by the CLI as well as by the TUI; marked rows never go back.
- Previous status derivation: a task created in progress; several operations in one
  write; a done → reset → done history.
- Hints per context and at narrow widths, `? keys` always present.
- Create inline, `esc` on it with and without typed text (f8's double `esc`).
- README's TUI section and CHANGELOG describe the new keys; `o` removed and `enter`
  changed are called out as behaviour changes.
