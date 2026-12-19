# TUI round: modes, inline edit, move mode, visibility — design

Agreed through lplan on 2026-12-18 (all eight proposals accepted). Tickets: v3/2e48b54,
j3/e831392, n5/66dd6a3, e4/612bfe2, e6/bf5ffea.

## Intent

The TUI is the everyday way to work the board. Since the categories work it has every
write the CLI has, but four things still get in the way:

- moving a task means typing a parent ref;
- editing a title happens in a prompt at the bottom that can only append and backspace;
- a task you finish vanishes as you watch;
- `a` shows every closed task on the board when you only wanted to look inside one story.

The board has carried these as a "TUI round" since categories landed (n5: "after
categories"). This round does them, and gives the status bar a mode badge with key hints
that fit the row, so the new modes can be seen.

## Goals

### Visibility (e4, e6)

- **Finished stays (e4).** A task that had a row while it was open keeps its row for the
  rest of the session once it closes (done or cancelled), drawn with its closed marker
  as `list --all` draws it. That includes tasks closed by another process, for example an
  agent running `tasker done`, not only by this TUI's keys (the builder's call; the
  ticket's complaint is that a task "just disappears"). Folding and unfolding its
  category, `a` and `A` do not drop it. Quitting forgets it. Its ancestors stay drawn
  above it, as for any visible task.
  - "Had a row while open" is recorded at each rebuild: the open tasks drawn on screen.
    A closed task shown only because `a`/`A` revealed it is not kept, so hiding closed
    tasks again still hides it.
  - A deleted task is not kept: it no longer exists.
- **Per-story `a` (e6).**
  - `a` on a story row, or on any row inside a story, toggles that story's closed
    tasks. The story is the root of the row's tree. The story's own closed row is
    controlled the same way when the story is closed.
  - `a` on a category header (`(uncategorized)` included) toggles every story of that
    category in three states. If its stories are mixed (some shown, some not), all are
    shown. When all are shown, all are hidden. Other categories are untouched.
  - `A` is today's global toggle, `list --all`: every closed task, and the `[ ]`
    pending markers. Turning `A` off also clears every per-story choice, so nothing
    stays stuck open. While `A` is on, `a` changes nothing and the status bar says
    `A shows everything; press A to go back` (the builder's call).
  - The per-story choices last for the session only, like folds.
  - The `(+N subtasks)` counts follow what expanding would show: a story whose closed
    tasks are shown counts them, as `--all` does.
- render gains one input for all of this, in place of `Lines`'s `all` flag. The shape is
  the builder's call, for example
  `render.View{All bool; Folded map[string]bool; Shown map[string]bool /* story ids */; Kept map[string]bool /* task ids */}`.
  `list` and `list --all` print exactly what they print today.

### Mode badge and key hints (v3)

- Outside normal mode, the status bar starts with a badge:
  - `MOVE` in move mode;
  - `EDIT` while a title is edited in place;
  - `N MARKED` while N rows are marked.

  Normal mode with no marks has no badge.
- With colour on, the badge is reverse video on the badge's own colour. Without colour it
  is `[MOVE]`, `[EDIT]`, `[3 MARKED]`. Today's prefix `3 marked  esc clear` becomes the
  badge followed by an `esc clear` hint.
- The key hints after the badge depend on the mode and on the row under the cursor:
  - a task row shows the task keys (status, new, edit, todo, labels, note, move, order,
    `a` closed, detail);
  - a category header shows the header keys (fold, rename, order, `a` closed, new story,
    new category);
  - move and edit modes show only their own keys.

  The exact wording is the builder's call. The most-used keys come first, because hints
  are cut first when the bar is too narrow, as today.
- `esc` steps back one level:
  - in move mode it cancels the move and keeps the marks;
  - in edit mode it cancels the edit;
  - in normal mode it clears the marks.

### Edit a title in place (j3)

- `e` turns the title of the row under the cursor into an edit box in place. The row's
  ref, marker and indent stay. The bottom prompt is no longer used for titles. On a
  category header, `e` renames the category in place the same way (the builder's call,
  for consistency).
- Keys in the box:
  - `enter` saves (no write when the text is unchanged; an empty title is refused, as
    the CLI refuses it);
  - `esc` cancels;
  - `ctrl+e` opens `$EDITOR` with the whole task text (`# title` and the description,
    as `E` does) seeded with the title as typed. What the editor leaves is saved as `E`
    saves it. For a category, `ctrl+e` does nothing.
- One line editor is shared by the inline box and every bottom prompt (new task, labels,
  `#`, `M`, new category):
  - `←`/`→` move a character; `home`/`ctrl+a` and `end` go to the start and end;
  - `alt+b`/`alt+f` move a word;
  - `backspace`/`delete` delete a character; `ctrl+w` deletes the word before the
    cursor; `ctrl+k` deletes to the end; `ctrl+u` clears the line, as today;
  - a paste inserts at the cursor.

  `ctrl+e` keeps meaning the editor everywhere it does today, so end of line is `end`
  only.
- A title wider than the row scrolls sideways so that the cursor stays visible. The
  cursor is drawn as a reverse-video cell.
- If the task leaves the view while it is being edited (another process deleted or moved
  it), the edit closes and the status bar says nothing was saved.
- `E` is unchanged: it edits the title and description in the editor.

### Move mode (n5)

- `m` enters move mode. With marks, the movers are the marked tasks that are visible;
  otherwise the mover is the task under the cursor. Stubs are refused as today. On a
  category header with no marks, `m` does nothing, because `J`/`K` move categories.
- Movers are drawn dimmed and tagged `moving`. Neither they nor their descendants are
  targets.
- A placeholder row sits in a gap between two drawn rows. `j`/`k` (and `↓`/`↑`) move it
  gap to gap; `g`/`G` and `pgup`/`pgdown` work as they do for the cursor. A gap inside a
  mover's subtree is skipped.
- Level in a gap:
  - It starts at the deepest level, *attach*: first child of the row above.
  - `h`/`←` moves it one level up: sibling after the row above, then sibling after that
    row's parent, and so on up to story level in that row's category.
  - `l`/`→` moves it back toward attach.
  - The placeholder's indent and label show the result, for example
    `── here: first subtask of k4 "title"`, `── here: after k4`,
    `── here: story in sync`. The wording is the builder's call.
- Category headers are targets. The gap right after a header has one level: the first
  story in that category. For the `(uncategorized)` group that means ungroup. A folded
  category is a target only at its header, since its rows are not drawn.
- `enter` makes the move:
  - Every check runs before the first write, so a refusal writes nothing.
  - All writes are one user command: one board commit, through `Source.Command`, with a
    move summary.
  - Movers keep their board order relative to each other.
  - The rules are the CLI's (`move`, `order`, category moves): parent pull-back,
    cycles, stories gaining a category, subtasks becoming stories.
  - Afterwards the cursor lands on the first moved task (q6/6070af7), the marks clear,
    and the mode ends.
  - A refusal shows the error and stays in move mode, so another spot can be chosen
    (the builder's call).
- `esc` cancels and keeps the marks. `q`/`ctrl+c` quit as usual (nothing is written
  until `enter`). Every other key is ignored in move mode.
- When the board reloads during move mode, the placeholder is placed again near where it
  was. Movers that vanished are dropped, and when none are left the mode ends.
- `M` opens today's `move under (empty for root): ` prompt, unchanged, for a far or
  folded target.
- Prior art: GitButler's `but` TUI move mode.

### Docs

- README TUI section: update the key table (`a`/`A`, `e` inline, `m` move mode, `M`) and
  add a short paragraph on move mode and the badge. The editing keys are listed once for
  every prompt.
- CHANGELOG Unreleased: one bullet each for move mode, editing in place with the
  line-editing keys, finished tasks staying, and per-story `a`.

## Non-goals

These stay under u6/7258245:

- folding stories (s0);
- status toggles (i6);
- undo (q4);
- ctrl+arrow navigation between categories (m4);
- J/K on headers with marks (p8);
- the other TUI follow-ups.

Also out of scope: persisting folds or per-story choices across sessions, and a
`NORMAL` badge.

## Anti-goals

- A row disappearing as a side effect of a key that did not ask for it (the e4
  complaint).
- Move mode writing anything before `enter`, or writing part of a multi-task move after a
  refusal.
- Different line-editing keys in different prompts.

## Constraints

- Stack: Go, Bubble Tea v2 (`charm.land/bubbletea/v2`), `charmbracelet/x/ansi`; no new
  dependencies.
- TUI writes go through `Source`, one `Source.Command` per user action. New `Source`
  methods are allowed if move mode needs one (for example, making a subtask a story in a
  given category). `*app.App` and the CLI adapter implement them.
- The tree is still built by `render.Lines`. The TUI never draws its own rows, apart from
  the placeholder and the edit box overlaid on a row.
- Every key behaviour is tested through `Model.Update` against a hand-built board, as
  today. render changes are tested in `internal/render`.
- No line wider than the window; colour only through `render.Styles`.
- Windows: no terminal-specific escapes beyond what the TUI already uses (reverse video).
- `go test ./...` passes; `GOOS=windows go vet ./...` stays clean.

## Approaches

- **Chosen:** one spec and two plans on one branch. Plan 1 covers visibility (e4, e6),
  the badge and hints (v3) and inline edit (j3). Plan 2 covers move mode (n5), which
  relies on plan 1's mode badge and esc rule. Executed natively (every ticket edits the
  same Model and key switch), then one fresh opus review of the whole branch.
- Considered:
  - one plan (one review covering too much at once);
  - move mode as its own later wave (two merges for one feature set);
  - leaving the tickets under the u6 area story (it breaks the rule that a spec is a
    story).
- Move mode is considered with and without the ref prompt. It is kept on `M` because the
  placeholder cannot reach a folded or hidden target.
- e4 is considered with rows kept "until the next fold or toggle" (the ticket's OR). The
  whole session was chosen because it is more predictable.
- Emacs-exact `ctrl+e` (end of line, with `ctrl+x ctrl+e` for the editor) was considered.
  `ctrl+e` stays the editor, to match today's prompts.

## Settled after the builder check (my calls)

- **Kept rows and counts.** A kept task is drawn with its ancestors, like any visible
  task. Kept tasks do not change `(+N subtasks)`, because the count is only for subtasks
  that are not drawn. A story in the shown set counts under `Every`. `list` and
  `list --all` output stays byte-identical.
- **Positions next to hidden rows.**
  - *After X* means directly after X in board order, so closed siblings hidden after X
    end up after the moved tasks.
  - *First child of X* means before every sibling, hidden ones included (`OrderFront`).
  - A first story in a category comes before every story of that category.
  - A closed or kept row is a valid anchor. The CLI's rules decide what happens under a
    closed parent: a pull-back or a refusal, as `tasker move` gives.
- **Several movers.**
  - A marked task whose ancestor is also a mover moves with that ancestor and is dropped
    from the list.
  - The rest land together at the one spot, next to each other, in the order they are
    drawn in the tree. This is what `tasker move a b <parent>` followed by
    `tasker order` would give.
  - The move summary names them all.
- **No-op moves.** Gaps right next to a mover stay targets. A spot that changes nothing
  writes nothing: the mode ends with `nothing moved` and the marks are kept.
- **Folded categories and the panel.**
  - The gap after a folded header has its one level, first story.
  - `h`/`l` mean level in move mode, never fold.
  - Move mode works with the detail panel open. The cursor stays on its task while the
    placeholder moves, so the panel does not change.
- **Reloads.**
  - During an edit, the typed text and the cursor survive a reload. `enter` writes the
    text as typed, even if another process changed the title meanwhile (last writer
    wins, as with the CLI).
  - During move mode, the placeholder keeps its anchor row and level if that row is
    still drawn. Otherwise it takes the nearest gap at the same index.
- **`a` on a category.** The toggle reads the shown set only. If every story of the
  category is in it, `a` removes them all; otherwise it adds them all, whether or not a
  story has closed tasks. So it cannot get stuck. `a` on a kept row acts on its story.
- **Keys.** `m` is rebound to move mode, and the ref prompt moves to the free `M`. `esc`
  never touches `A` or the per-story choices.

## Left to the builder

- The render input's shape and how the kept and shown sets flow through `visible` and
  the subtask counts.
- Hint wording and order, badge colours, the placeholder's wording and drawing.
- How move mode maps a placeholder spot to `Move`/`Order`/`OrderFront`/category writes,
  and whether `Source` needs a new method for it.
- Where the shared line editor lives (for example, a `lineEdit` type with runes and a
  cursor that `prompt` embeds).
