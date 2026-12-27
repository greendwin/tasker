# TUI undo and redo

Task: `q4/36b2ae4`.

Marked **(call)**: decided by the writer, not by the user; open to change at review.

## Why

A slip in the TUI (a wrong key, a batch on the wrong marks, a move to the wrong parent) has
to be put right by hand, and what it changed on the side (closed subtasks, a pulled-back
parent) is easy to miss. The status keys of `2026-12-27-status-keys-design.md` no longer
step back through history, and leave slips to undo.

## Goals

- `u` takes back the last action made in this TUI, exactly and whole; pressed again, the one
  before it. `U` brings them back, one press each.
- It never overwrites or loses what someone else wrote.
- Each undo and redo is an ordinary commit on the board, named as such in the journal.

## Non-goals

- Undo of what the CLI, an agent or another TUI did; `tasker undo`; an MCP tool.
- Undo after the TUI is quit: the list lasts for the session **(call)**.
- Picking a point to go back to. The TUI journal view, `x7/ea06214`, is the place for it
  **(call)**.
- Undo of view keys (folds, filters, marks) and of a sync.
- Taking back a comment: tasker has no way to remove one.

## Anti-goals

- An undo that changes something the action did not, without saying so.
- Moving the board ref back.
- A reverse written by hand for each action.

## Behaviour

### Steps

- A step is one TUI action that wrote to the board: one key press or one submitted prompt,
  with all its side effects. All of them count: status, title, description, labels, todo,
  move, order, category, new task, new category, new category name or order.
- An action that failed midway but wrote something is a step too, of what it wrote. Every
  action therefore gives its summary on failure as well; a few return an empty one today.
- The heal commit that can precede an action is not part of the step.
- `u` takes the newest step off the undo list and reverts it; the step it makes goes on the
  redo list. `U` does the same the other way. A new action empties the redo list.
- A step with nothing to take back is passed over, silently, for the next one: only
  comments, or everything already back as it was **(call)**. A step passed over is dropped.
- A step whose every change was changed since writes nothing; the message says so, the step
  is dropped, and the next `u` goes on to the one before **(call)**.
- When a revert fails with an error, the error is shown and the step stays, so `u` again
  finishes it. The step it makes then covers the commits of every try **(call)**.
  A read-back failure (`ErrReadBack`) is not such a failure: the write landed.

### Reverting a step

Redo is the revert of the undo's own commit; there is one operation, and no second set of
rules. The step's commits give each task's net before and after. Each field is judged on its
own: equal to *after* → write *before*; equal to *before* already → nothing to do; anything
else → *changed since*, left alone.

- **Title, description, status**: as above.
- **User labels**: an added one still held is removed, a removed one still missing is added;
  otherwise nothing to do. Labels never count as changed since.
- **Place** (parent, category, order) is one field when the step changed the parent or the
  category: judged on parent and category alone, and the old order key is restored with
  them. When the step changed only the order, it is judged on all three. A place is also
  left alone when its parent or category is gone, or the move would make a loop.
- **Alias**: restored when no other task holds it, otherwise left out without a word: aliases
  are reused by design.
- **Comments**: passed over.
- **Category name**: left alone when another live category has the old name now.
- A task that is gone from the board, or that this tasker cannot read, is left alone.

Statuses must still fit the tree after the revert **(call)**:

- A status that would put a task ahead of a subtask the step did not touch, as *done* over a
  subtask an agent has opened since, is left alone: `it has open subtasks`. The same goes
  for redoing a done, a review or a cancel. Only undoing a creation asks (below).
- Work reopened under a parent that was closed meanwhile pulls the parent back, as every
  status command does, and the message names it: `pulled back a1/…`.
- The board's usual repair runs last, in the same commit (`healFolded`), as a safety net.
  With the two rules above it should find no status to correct.

### New tasks and categories

Undoing the creation of a task; the first row that fits applies:

| the task now | `u` |
|---|---|
| its status is not the one it was created with | leaves it alone, `changed since`: someone has worked on it (the user's choice) |
| has subtasks | cancels it; open ones raise the question `x` asks (`close 2 unfinished subtasks too? y/n`); any answer but `y` leaves the step where it was |
| pushed, or changed or commented on since | cancels it |
| as it was created, no remote holds it | removes it |

- "Changed" is its title, description, labels, parent or category. Its alias and order
  do not count: other actions shift them.
- A creation left alone leaves its whole step alone. Otherwise the rest of the step is
  reverted as usual: a pulled-back parent, an alias taken from a
  closed task.
- A category: removed when unpushed, unchanged and empty; closed, as `cat rm` does, when
  pushed or renamed and empty; left alone while stories are in it.
- `U` after a removal brings the same task back: same id and history. If its alias has been
  given to another task, it gets a new one, and the other keeps its own **(call)**. If the
  task is on the board again by itself, there is nothing to do. `U` after a cancel reopens it.
- `U` does not bring back, or reopen, a category while another has its name: `the name is
  taken` **(call)**. The board's repair would otherwise merge the two.
- "Pushed" is what `Repo.Pushed` knows, as for `Delete`. A push it does not know of, or one
  running at that moment, can bring a removed task back at the next sync **(call)**.

### Commits and the journal

The commit repeats the step's command with `undo` or `redo` in front:

```
  15:42  redo done c2/0e28553
           TBD: status keys revamp · in-progress → done
  15:41  undo done c2/0e28553
           TBD: status keys revamp · done → in-progress
  15:40  done c2/0e28553
           TBD: status keys revamp · in-progress → done
```

Undoing a redo reads `undo done` again, never `undo redo done`. The entry of an undone
creation has no lines below it, since the task is gone; its subject names the task.

### Keys and messages

- `u` and `U` in the normal mode, on any row; one line in the key window's editing group,
  `u U  undo / redo`. The window must still fit uncut at 80x24.
- The bar shows `u undo` last, only when there is something to undo; while Shift is held,
  `U redo` likewise **(call)**.
- The status bar, until the next key:

| case | text |
|---|---|
| done | `undid: done c2/0e28553` / `redid: done c2/0e28553` |
| partly | `undid: done a1/… b2/…; 1 task left as it is: changed since` |
| not at all | `not undone: done c2/0e28553: changed since` (a warning) |
| cancelled instead | `undid: new a1/c5b61fe "journal"; cancelled, it is already pushed` / `…; cancelled, it has changed since` |
| empty list | `nothing to undo` / `nothing to redo` |

- Other reasons to leave something read in the same place: `the parent is gone`,
  `it has stories`, `it has open subtasks`, `the name is taken`. With several reasons, the first is given.
- The cursor goes to the first task the revert changed that has a row, else it stays
  **(call)**. Marks, folds and filters stay as they are.

## Approaches

- **A. Remember each action's commits and read them back through the journal.** Picked by the
  user. Exact, side effects included, never mixed with another writer's change, and a new
  action is undoable for free. Cost: the storage has to report a command's commits, a new
  write that puts values back, and a read of git per `u`.
- **B. Each action records its own reverse.** No storage work and instant, but about a dozen
  reverses, and the existing writes have side effects of their own, so a reverse can change
  more than the action did.
- **Moving the board back to an earlier commit**: loses others' writes, breaks once synced.
- **Finding the user's actions in the board's history**, to survive a restart: an agent's
  commits can carry the same git name.

## How it is built

- **`internal/gitbug`, commits of a command**: `End` knows them: the squash commit, or the
  scope's own writes when it is not squashed. They have to reach the TUI, also when the
  command failed. Another writer's commits in between are never among them.
- **`internal/gitbug`, reading a step**: the journal reader's `changes` over the packs of
  those commits together, plus the tasks they removed: a head in a commit's parent that the
  commit lacks. A removed task gives no change today; the journal's output stays as it is.
- **`internal/gitbug`, bringing a task back**: point its ref at the head it had in the parent
  of the commit that removed it. Tried in a throwaway test: the task returns whole and
  can be written to. The board's own history keeps the objects.
- **`internal/app`, the revert**: one method that takes a step's commits, plans every write
  against the healed board, writes, folds the heal in, reloads, and reports what it wrote,
  what it left and why. With open subtasks under a task it would cancel, it refuses with
  `ErrNeedsForce` before any write, unless forced. Bring back first, then fields, statuses
  in the order `heal` uses for closes and reopens, removals last.
- **`internal/tui`**: the two lists live in the model and are fed in `(*Model).command`, the
  one place every TUI write goes through; undo and redo run as commands themselves without
  counting as new actions.

## Constraints

- Only `internal/gitbug` imports git-bug and go-git.
- `u` and `U` stay out of the way of the `shortcuts` branch, which changes the status keys in
  the same table and is not merged yet.
- A revert is a new write in a task's history, so `PrevStatus` reads it like any other.

## Documentation

- README: the keys, and a short paragraph on what undo covers. CHANGELOG: an entry.
- `2026-11-27-tasker-go-rework-design.md` says twice that there is no undo: add a note there
  pointing here.

## Testing

- `gitbug`: the commits reported for a squashed, an unsquashed, a failed and an interleaved
  command; removed tasks found; a task brought back.
- `app`: every rule of "Reverting a step" and every row of the creation table, each also
  reverted back (redo); a parent closed meanwhile; an interleaved writer.
- `tui`: each kind of action undone and redone to an equal board; several steps back and
  forth; a new action empties the redo list; the messages; the subtask question both ways;
  the key window at 80x24.

## Left to the builder

- Names and signatures, how the commits travel through `Command`, and the form of the list.
- The rank of the hints, and shortening a message that does not fit.
