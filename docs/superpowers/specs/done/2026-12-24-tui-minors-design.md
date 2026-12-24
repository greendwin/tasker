# TUI minors: Shift hints, two-tone refs, version, new-task row — design

Agreed through brainstorming on 2026-12-24. Story: i6/0598365. Tickets: p8/8c93805,
g2/56d5071, k9/a337e2d, n8/42ac012, q9/9fc358b.

Items marked *(call)* were settled by the writer, not asked for by the user.

## Intent

Five small things that make the TUI nicer to read and its keys easier to find:

- the bar shows what the capital keys do while Shift is held, where the terminal can
  report it;
- task refs look the way the old Python tasker drew them, and a ref without an alias shows
  how much of the id has to be typed;
- the key window says which version is running;
- the row a new task is typed on looks like a task.

## Goals

### Shift swaps the hints (g2/56d5071)

- While Shift is held in normal mode, the status bar shows the capital keys that act at the
  cursor in place of the usual hints. Releasing Shift brings the usual hints back.

  ```
               s start  r review  d done  enter edit  c new  space mark  m move  ? keys
  Shift held:  C new subtask  E editor  L labels  M move under  J K order  R reset  A show closed  ? keys
  ```

- The capital keys are the ones in the key table: `C E N L M J K R A G`. `G` (bottom) is
  left out of the bar *(call)*. `#` and `?` are symbols, not capitals, and their place on
  the keyboard depends on the layout: `#` is left out, `?` still ends the bar *(call)*.
- A key shows only where it would do something, by the same checks as today's hints:
  - on a task: `C E L M J K R A`; `R` drops out on a pending task and reads
    `back to <status>` when it would toggle back, as `statusHint` words it;
  - on a category header: `N new category`, `J K order` and `A`, plus any other capital
    that acts there; keys that need a task drop out;
  - with marks: the capitals that act on marks; the mark badge stays;
  - with a stub among the targets: the capitals that write drop out.
- `A` reads `show closed` or `hide closed`, by what it would do *(call)*.
- Hints that do not fit are dropped whole from the end, as today.
- The usual bar does not change: `N`, `J K` and `R` keep the hints they have there, because
  other terminals never show the second set.
- **Terminals.** Shift alone is reported only by terminals with the kitty keyboard protocol
  (Ghostty, which the user runs, is one). tasker asks for key press and release reports and
  uses them if they come. Any other terminal behaves exactly as today, with no message.
- **Only in normal mode.** The reports are asked for only there. Prompts, title editing,
  the create row, move mode, the key window and `$EDITOR` get the keyboard as they do today.
- Every key does what it did before while the reports are on: capitals, symbols, `ctrl+`
  keys, holding `j` to repeat, and keys on a non-Latin layout. `space` with Shift held still
  marks. A key release never acts as a key press, and Shift alone does not clear the status
  message as other keys do.
- The Shift hints never stick. Leaving normal mode, or a key press that arrives without
  Shift, ends them, so a release the terminal never delivered (the window lost focus) is
  repaired by the next key *(call)*.

### Two-tone refs (k9/a337e2d, q9/9fc358b)

The old tasker's palette: ANSI blue, and `slate_blue3` (256-colour 62). Changed by the user
after trying it (2026-12-25): where the table says slate, an alias's digit is now pale blue
(256-colour 111), and the rest of a hash is the ANSI blue, dimmed.

| ref | blue | slate |
|---|---|---|
| alias `k9`, `ab1` | the letters | the digit |
| short id `336bd76`, no alias | the shortest unique start | the rest |
| `k9/a337e2d` (a view's header) | `k` | `9/a337e2d` *(call)* |

- The same at every depth: the dimmed subtask ref (`Styles.RefDeep`) goes.
- The shortest unique start is the shortest prefix that `Board.Lookup` resolves to this
  very task. That covers closed tasks and stubs too, and a prefix that is another task's
  alias does not count. If even all seven characters do not resolve to it, or the task is no
  longer on the board (a `deleted` headline), the whole ref is blue.
- It applies to task rows in the TUI and the CLI (`list`, `view` and the rows other commands
  print), which share `render.row`, and to the ref in `Task <ref> <verb>` headlines
  *(call)*. Refs inside plain sentences and status messages stay plain.
- Cancelled refs stay dim and struck through as a whole. Stub rows (`?? 336bd76`) and the
  cursor row, which is drawn without colour, do not change.
- With colour off the output is byte for byte what it is today. MCP output does not change.

### Version in the key window (p8/8c93805)

- The key window's bottom edge carries the version, dim, near its right corner:

  ```
  └──────────────────────────── 0.7.0 ─┘
  ```

- It is the version `tasker --version` prints, `dev` included.
- It takes no row and never widens the window. When it does not fit the edge, the edge is
  plain, as the title does on the top edge.

### New-task row (n8/42ac012)

- The create row starts with `**: ` at the new task's indent, and the edit box follows
  right after it:

  ```
    k3: Existing task
    **: Fix the thing
  ```

- It applies to `c` and `C`, for stories and subtasks. The row stays in reverse video.
- `**: ` is always that, whatever the real row will have: a three-character alias, or the
  `[ ]` marker `A` adds, puts the finished title a few cells further right *(call)*.
- On a narrow row the edit box still keeps at least half of it; the indent is cut first,
  then `**: ` *(call)*.

## Non-goals

- The update check (m5/5bb7bfb): its own round, after this one.
- Shift hints in move mode, prompts or the key window.
- A fallback for terminals that do not report Shift.
- A setting for any of this.
- New keys, or changes to what a key does.

## Anti-goals

- A key that stops working, or types something else, because the terminal supports the
  keyboard protocol.
- A bar left showing the Shift hints when Shift is not held.

## Constraints

- Go, Bubble Tea v2.2.0, already a dependency; no new one.
- `internal/render` stays free of storage, and hints come from the one key table in
  `internal/tui/keys.go`.
- Finding unique starts must not make drawing a board noticeably slower: `Board.Lookup`
  sorts every id on each call, so calling it per prefix per row is too slow.
- Tests cover each goal. Shift is tested by feeding the model key press and release
  messages, and by checking that the view asks for the reports in normal mode only.
- The user checks Shift by hand in Ghostty before the merge.
- README and CHANGELOG are updated where they describe any of this.

## Approaches

Ref colours, the one real choice:

- **A. The old look at every depth (picked by the user).** One palette covers both colour
  tickets, and unique starts can be seen on subtasks. Subtask refs are no longer dim, so
  only the indent shows depth.
- **B. Two tones, dimmed on subtasks.** Keeps depth in the colour, but the digit and the
  unique start are hard to see on most rows, and dim text differs between terminals.

Shift: reports asked for in normal mode only, over asking all the time, which would also
change how typed text reaches the prompts for no gain. The user chose to support Shift
where the terminal does, and nothing elsewhere.

The version and the new-task row each have one sensible place: where the window's edge and
the row are drawn now.

## Left to the builder

- Which protocol flags give Shift on its own and still keep the text of typed keys.
- How the key table holds the Shift hint: a second hint per binding, or another way.
- The order of the Shift hints beyond the sketch, and their exact words.
- How unique starts are computed and handed to the row drawing.
- Names, and how the version reaches the TUI.
