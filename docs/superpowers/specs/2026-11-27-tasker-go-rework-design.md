# tasker on git-bug — design

Date: 2026-11-27
Status: approved design, not yet planned

## Intent

Rebuild [mcp-tasker](https://github.com/greendwin/mcp-tasker) in Go, keeping its task
model and its feel, but storing tasks as git-bug entities in git refs instead of markdown
files in `.tasker/`.

The current tool works, and the model it encodes — hierarchical tasks, five statuses,
parents that close themselves when their children are finished, one tracker that both a
person and an agent drive — is worth keeping as-is. What does not work is the storage.
Markdown files live in the working tree, so parallel worktrees collide on them, and
reordering tasks rewrites a pile of files for what should be a one-line change. git-bug
stores each entity in its own git ref as an append-only operation log, which removes both
problems: nothing touches the working tree, and a reorder is one operation on one task.

Four smaller things change with it: `q01`-style ids become short typeable aliases;
reordering becomes a first-class operation; a TUI replaces the print-and-retype CLI loop
for interactive work; and syncing stops depending on remembering to run `git bug push`.

### Why now

The markdown storage is actively in the way: worktree collisions are a daily friction,
and reordering is expensive enough to avoid. Go also removes the Python startup cost on a
tool that agents invoke constantly.

## Goals

- Preserve the task model exactly: story → task → subtask, the five statuses
  (pending, in-progress, in-review, done, cancelled), parent auto-close.
- Preserve the dual audience: everything reachable from the CLI, from the TUI, and over
  MCP, with the same vocabulary in all three.
- Store everything in git-bug entities, so worktrees never collide and nothing lands in
  the working tree.
- Make reordering cheap — one operation per moved task.
- Replace `s01t02` with short aliases a person can type and an agent can repeat.
- Interoperate with git-bug: a bug created with plain `git bug` appears in tasker as a
  root-level pending story, and git-bug's labels and comments are first-class tasker
  features.
- Sync without ceremony: one `tasker sync`, plus a TUI that shows when it is needed and
  can do it on a timer.

## Non-goals

- A web UI. git-bug ships one; we are not building another.
- Bridges to GitHub/GitLab/Jira. git-bug's own bridges keep working on the same data,
  independently of tasker.
- Per-worktree isolation of task state, or undo of an agent's edits. See Approaches.
- Multi-repository views, time tracking, assignees, due dates.
- User-level tasks outside a git repository. Today's tool falls back to `XDG_DATA_HOME` /
  `LOCALAPPDATA`; git-bug needs a repository, and standing up a private one as a fallback
  is deferred rather than designed now.
- Closing tasks from commit messages (`fixes a1`). Cheap to add once aliases are stable,
  but new scope. Note this is unrelated to parent auto-close, which stays — see Status.

## Anti-goals

These would mean the rework failed even if it shipped:

- A design where a person has to run `git bug` by hand to fix something tasker did.
- A tracker where an agent in a worktree and a person in the main checkout see different
  task state.
- A TUI that needs a manual refresh to show an edit made locally. (git-bug's own termui
  does this; it is the specific thing to avoid.)
- Network access on the hot path of an ordinary operation.

## Constraints

- **Go.** Speed of invocation matters; agents call this constantly.
- **Windows is a supported platform**, alongside Linux and macOS. This constrains the
  `$EDITOR` suspend/resume path and the ref-watching mechanism in particular. Paths go
  through `path/filepath`; nothing assumes a POSIX shell.
- **git-bug is a dependency, not a fork.** It is pre-1.0 and its Go API moves; pin a
  version in `go.mod` and keep the surface we touch small and wrapped.
- **Task state is global to the repository.** git-bug entities live at
  `refs/<namespace>/<id>`, which git shares across all worktrees (verified: only
  `refs/worktree/*` and `HEAD` are per-worktree). There is no branch dimension for bug
  refs and none is being invented.
- **Operations are append-only and merge by union.** Nothing is ever truly deleted or
  rewritten; corrections are new operations.

## Approaches

The question was where to put the things git-bug's bug entity does not have: a parent
link, a sibling order, and three statuses beyond open/closed.

Two findings narrowed it. Per-operation metadata is immutable by design
(`SetMetadataOperation.Apply` refuses to overwrite an existing key), so the obvious
bridge-style channel cannot hold mutable state. And unknown operation types survive a
round trip through vanilla git-bug untouched (`entity/dag/op_unknown.go` keeps the raw
JSON and re-marshals it verbatim), so inventing operations was genuinely on the table.

**A — reserved labels on real bugs (chosen).** Encode parent, order, status, category and
alias as labels with a `t:` prefix. Labels accept any safe one-line string, and a single
`LabelChangeOperation` carries both additions and removals, so a reparent or a reorder is
one atomic operation on one task. We reuse git-bug's bug entity, its cache, its query
engine and its merge semantics wholesale. A bug created by plain `git bug` simply has none
of these labels and falls out as a root-level pending story with no special-casing.

**B — custom operations.** Define our own `dag.Definition` over the `bugs` namespace with
`SetParentOp`, `SetOrderOp`, `SetTaskStatusOp`. A cleaner model with no label noise. Not
chosen: we would stand up our own entity and cache plumbing instead of reusing git-bug's,
which works against the speed goal; we would squat on operation-type numbers upstream may
later claim; and hierarchy would become invisible to every other git-bug client, including
when something goes wrong and we want to inspect it with a second tool.

**C — a sidecar entity** in its own ref namespace, keyed by bug id, holding the task
metadata so bugs stay pristine. Not chosen: it splits one logical edit across two entities
with no atomicity, and buys a benefit — untouched bugs — that is worth nothing here,
because tasker is the only interface anyone uses.

The cost of A is accepted knowingly: `t:` labels are visible clutter in vanilla git-bug
views, and a person running `git bug label` by hand can break an invariant. tasker
validates on read and self-heals (below).

A second decision, on isolating and undoing an agent's edits, was settled the same way:
**tasker behaves as a global tracker and does not fight git-bug's model.** A journal of
recent operations is provided for visibility; there is no undo command, and putting tasks
back is a manual (if batched) action. (The TUI has an undo since
`2026-12-27-tui-undo-redo-design.md`.)

## Data model

### Label vocabulary

All tasker-owned labels carry the `t:` prefix and are hidden from the user-facing label
list in every view.

| Label | Meaning |
|---|---|
| `t:parent:<entity-id>` | Parent task. Absent means a root-level story. Full id, not a prefix. |
| `t:ord:<key>` | Sort key among siblings. Fractional index string. |
| `t:status:in-progress` | Open and being worked on. |
| `t:status:in-review` | Open and awaiting review. |
| `t:status:cancelled` | Closed as abandoned rather than finished. |
| `t:cat:<slug>` | Category. Only meaningful on root stories. |
| `t:alias:<alias>` | The short alias, allocated at creation. |

### Status

tasker's five statuses derive from git-bug's open/closed plus one optional label:

| git-bug | `t:status:` | tasker |
|---|---|---|
| open | — | pending |
| open | `in-progress` | in-progress |
| open | `in-review` | in-review |
| closed | — | done |
| closed | `cancelled` | cancelled |

Done needs no label, and a plain `git bug` user closing a bug gets "done" for free. A bug
created outside tasker is open with no labels, which reads as a pending root story —
exactly the required behaviour, with no special case.

Superseded by 2026-12-06-status-rule-design.md: parents never close by themselves.

**Parent auto-close**, as today: When every child of a task reaches done or cancelled,
tasker closes the parent as done. It only ever promotes a parent that is pending,
in-progress or in-review.

Superseded by 2026-12-06-status-rule-design.md: parents never close by themselves, and
work picked back up pulls them back only as far as needed.

The cascades in the other directions, which the current tool leaves implicit:

- A child moving back out of done or cancelled **reopens its ancestors** as in-progress,
  as far up as the chain was auto-closed. A done story with a pending task under it is not
  a state worth being able to reach.
- Cancelling a task **cancels its open descendants**. Abandoning a story abandons its
  work; the alternative is orphaned pending subtasks under a cancelled parent.

Each cascade is one operation per affected task, and the whole cascade is one journal
entry.

### Hierarchy

Superseded for categories by `2026-12-01-categories-round-design.md`: a category is now an entity.

Three real levels — story → task → subtask — plus a category grouping stories. The data
model is a single parent pointer and could nest further; the CLI and TUI enforce the
three-level cap when moving or creating.

### Ordering

Each task carries a fractional index key in `t:ord:`, ordered lexicographically among its
siblings. Inserting or moving a task computes a key strictly between its new neighbours
and writes one `LabelChangeOperation` removing the old key and adding the new one. No
other task is touched — this is the property markdown storage could not give us.

Moving a task to a different parent is the same single operation, swapping both the
`t:parent:` and `t:ord:` labels at once.

Root stories are ordered among themselves, as one sequence; a category is a grouping
applied over that sequence, not a separate ordering scope. So recategorising a story does
not move it, and a story is in the same relative position whether or not categories are
collapsed.

Two worktrees inserting concurrently can produce two tasks with the same key; ties break
on entity id, so the order is deterministic everywhere without a repair write. Key
generation must not degenerate on repeated insertion at the same position — keys grow in
length, and the builder should cap growth and renormalise a sibling set when keys exceed a
threshold (renormalising writes one operation per sibling, so it should be rare).

### Aliases

Short, typeable, stable: `<letter><digit>` (`a1` … `z9`, 260 slots), extending to
`<letter><letter><digit>` (`aa1` … `zz9`) when those run out.

They cannot be derived from the entity hash — 260 slots collide at around twenty tasks —
so they are **allocated and stored**: at creation, tasker takes the lowest free alias and
writes it as a `t:alias:` label in the same operation that creates the task.

Two worktrees can allocate the same alias concurrently. On read, if two tasks claim one
alias, the task with the lower entity id keeps it and tasker reallocates the other,
writing one label-change operation. The rule is deterministic, so two machines reaching
the same conclusion independently converge.

Aliases are never recycled, not even when a task is closed — an alias in an old agent
transcript should still resolve. A `tasker alias compact` command renumbers everything if
the space is ever exhausted; it is explicitly a disruptive, opt-in operation.

Anywhere a task is named, tasker accepts an alias, a full entity id, or an unambiguous id
prefix (git-bug's `ResolvePrefix` handles the last). The canonical entity id remains
available and is what `t:parent:` stores, so aliases are a presentation concern that can
be rewritten without touching the graph.

Aliases are the only way to name a task. The relative shortcuts `q` (last referenced) and
`p` (its parent) are dropped, along with the `ta`–`tz` active-task aliases: every task now
has a permanent alias that is just as short, and the shortcuts only existed because
`s01t02` was not.

This removes the persisted "last referenced task" pointer entirely, and with it the `<<<`
recency marker in list output — there is no recency to mark. The TUI has a cursor, which
is the thing that marker was standing in for.

### Identity

git-bug attributes every operation to an identity, and will not write without one. tasker
never asks: on the first write in a repository, it creates the identity from
`user.name` and `user.email` in git config, the same values the user's commits already
carry, and reuses it from then on. If git config has no user configured, tasker fails with
the same message git itself would give, pointing at `git config user.email` — that is a
repository the user cannot commit to either, so there is nothing tasker-specific to
explain.

Identities are themselves entities, in their own `refs/identities/*` namespace. Sync must
cover that namespace as well as `refs/bugs/*`, or a collaborator receives operations
signed by an author they cannot resolve.

### Labels and comments

git-bug's own, exposed directly: a task's labels (minus the `t:` ones) are editable from
the CLI, the TUI and MCP, and comments are shown in the detail panel and addable from all
three. Nothing is reimplemented.

**The TODO list is a label.** Today it is `.tasker/.todo`, git-ignored and local to a
checkout. It becomes an ordinary `todo` label — shared, synced, and visible like any
other. `tasker todo` and `tasker untodo` are shortcuts for adding and removing it, and
`--todo` filters are shorthand for a label filter.

Deliberately *not* a reserved `t:` label: scoping it later needs no new vocabulary from
us, because `todo/team-a` and `todo/team-b` are labels a user can create today. A `--todo`
filter with no argument matches `todo` and any `todo/*`; with an argument it matches that
scope exactly.

### Title and description

A task's title is the bug's title. Its description is the message of the create
operation — git-bug's own first-comment convention — so editing a description is an edit
of that comment, which keeps its history for free and renders correctly in any other
git-bug client.

The "extended" task (a folder with a README instead of a single file) has no equivalent
and is not carried over. It described how a task was stored, and storage is no longer the
user's problem: every task simply has a description, empty or not.

### Slug

Dropped. Slugs existed to name files (`s01t01-design-login-flow.md`), and there are no
files. Aliases cover readable references; a slug that names nothing is a field every
surface has to keep in sync for no gain. `edit_task` loses the parameter.

### Self-healing

tasker validates on read and repairs deterministically, writing a correcting operation:

- Two `t:parent:` labels → keep the one from the operation with the higher Lamport clock.
- Two tasks claiming one alias → lower entity id keeps it.
- Missing `t:ord:` → assign a key placing the task last among its siblings.
- `t:parent:` pointing at a missing entity → treat as a root story and drop the label.
- A cycle in the parent chain → break it at the edge with the higher Lamport clock.

Repairs are logged to the journal so they are not silent.

## Sync

Outdated: sync is now designed in 2026-12-04-board-storage-design.md (stories f3/7a6f984 and y2/d1552a7).

Network access never happens on the path of an ordinary operation. Writes go to local refs
and return.

- `tasker sync` does the whole round trip for both the `bugs` and `identities` namespaces:
  fetch, merge, push, retrying the push after a re-fetch if it is rejected as
  non-fast-forward.
- `tasker init` configures the fetch refspecs once (`+refs/bugs/*:refs/remotes/<remote>/bugs/*`
  and the same for `identities`), so a plain `git fetch` keeps the remote-tracking refs
  current whether or not tasker is involved.
- The TUI shows an unsynced count in the status bar — the number of local entity heads
  that differ from their remote-tracking ref. `F5` syncs. With `sync.interval` set, it
  also syncs on a timer in the background; sync never blocks the UI, and a failure shows
  in the status bar rather than in a modal.

Local edits are reflected immediately and never require a refresh: the TUI reloads after
its own writes, and watches the refs for changes made by other processes (an agent in
another worktree, a `git fetch`). The builder picks the watch mechanism — fsnotify over
the common git directory's refs, with a polling fallback — and must handle `packed-refs`
rewriting as well as loose ref files, on Windows as well as POSIX.

## Configuration

tasker's settings live in git config under a `tasker.` prefix (`tasker.sync.interval`,
`tasker.sync.remote`, and so on), read with the usual local/global/system precedence. This
keeps configuration per-repository by default, out of the working tree, and overridable
per machine — and means there is no config file to add to `.gitignore`.

`list` and the TUI default to showing open work: done and cancelled tasks are hidden
unless asked for, as today.

## Search

Outdated: search is now designed in 2026-12-26-search-design.md (story c2/37c3ec2).

A tree of a few hundred tasks needs finding, not just scrolling, and the current tool has
no answer for it.

**In the TUI**, `/` starts an incremental filter. It matches against title, alias and
description as you type, and the tree keeps the ancestors of every match so a hit never
appears without the story it belongs to. `n`/`N` step between matches, `esc` clears.

**On the CLI and over MCP**, filtering is structured: `--status`, `--label`, `--cat`,
`--parent` and a free-text term, combinable, with the free-text term matching the same
three fields. git-bug's own query language and its indexes sit underneath; the builder
should use them where the shapes line up rather than scanning every entity.

Search covers closed tasks when asked (`--all`), since finding the thing you finished
last month is most of why you search.

## Journal

Outdated: see 2026-12-27-journal-design.md (story a1/c5b61fe).

Read-only, and nearly free: every git-bug entity already carries its full operation log
with author and timestamp. `tasker journal` reads them across all tasks and shows recent
operations in time order — who changed what, on which task. Ordering is by wall-clock
timestamp with the Lamport clock as a tiebreak, which is approximate across machines and
good enough for a display. Self-healing repairs appear here too.

There is no undo. Putting tasks back after an abandoned branch is a status change, done in
bulk from the TUI. (The TUI has an undo since `2026-12-27-tui-undo-redo-design.md`;
the CLI still has none.)

## CLI

The verbs carry over from today's tasker, so muscle memory and any existing agent
instructions survive: `new`, `add`, `start`, `review`, `done`, `cancel`, `reopen`, `move`,
`list`, `view`, `edit`. Added: `sync`, `journal`, `comment`, `label`, `cat`, `todo`,
`untodo`, `search`, `tui`, `mcp`, `init`, `upgrade`, `alias compact`.

Two commands are gone. `tasker archive` had no job left: it existed to keep completed
stories out of listings that showed everything, and listings now hide closed work by
default. `tasker resolve` performed three-way merges on conflicted task files; git-bug
merges operation logs automatically, so there is nothing to resolve.

List rendering is preserved verbatim — `[ ]` / `[~]` / `[x]` markers, blue ids with a
dimmer suffix, green for done, dim strikethrough for cancelled, the `**review**` tag,
`(+N subtasks)`, and the convention of omitting the marker for pending tasks unless
`--all` is given. The `<<<` recency marker goes with the recency pointer. Shell completion
covers aliases.

## TUI

Visually the current `tasker list` output, with chrome around it.

**Layout.** A full-width tree by default; a detail panel on the right, toggled with a key,
showing the selected task's description, labels and comments. Status bar along the bottom
with key hints and the unsynced indicator. Categories are collapsible group headers in the
tree, not a separate rail.

**Interaction**, taking the batch model from GitButler: `space` marks rows, and a status
change, reparent or reorder then applies to the whole marked set at once. `J`/`K` move the
cursor row among its siblings, writing one operation per moved task. Single keys for the
status transitions, task creation and category assignment.

**Editing** splits by length. Short values — title, status, category, labels, order — are
edited in the TUI with a prompt or a picker. Long values — description, comment bodies —
suspend the TUI and open `$EDITOR`, resuming on exit. Creating a task prompts for a title
inline, with a key to drop into `$EDITOR` for the details, so the fast path stays one
line.

Built with Bubble Tea (my call). git-bug's own termui uses gocui; Bubble Tea fits
multi-select and modal editing better and has the stronger Windows story.

## MCP

Same server (`tasker mcp`) and deliberately the same tool names and shapes as today, so
existing project instructions keep working. Carried over unchanged except for the id
format:

| Tool | Notes |
|---|---|
| `create_task(title, parent?, description?)` | |
| `list_tasks(todo?)` | `todo` is now a label filter; see Labels. |
| `view_tasks(task_refs[])` | Batched, trimmed markdown, one block per ref. A bad ref still becomes an error stub rather than failing the batch. |
| `edit_task(task_ref, title?, description?)` | `slug` removed. |
| `start_task` / `review_task` / `reset_task(force?)` / `cancel_task(force?)` / `finish_task(force?)` | |
| `order_tasks(task_refs[])` | Anchor-first grouping of siblings, unchanged. Now one operation per moved task instead of a multi-file rewrite. |

Added:

| Tool | Why |
|---|---|
| `move_task(task_ref, parent)` | CLI-only today. With three levels rather than two, an agent that finds a subtask belongs elsewhere needs to say so. |
| `comment_task(task_ref, body)` | An agent's findings land on the task, where they show up in the detail panel. |
| `label_task(task_ref, add?, remove?)` | Also how an agent puts a task on the TODO list. |

The compact renderings stay as they are, including the terser status signs MCP uses
(`.` pending, `~` in-progress, `?` in-review, `x` done, `-` cancelled) rather than the
CLI's `[ ]`/`[~]`/`[x]` markers — they cost fewer tokens and agents never see the CLI
output. Responses stay terse: `{id, alias, status, affected?}`: the task's permanent id as
`id`, and its alias as a separate `alias` field, since aliases are reused.

MCP calls never sync. An agent's edits land locally and go out on the next `tasker sync`
or TUI timer tick.

## Migration

Existing `.tasker/` repositories are imported, not abandoned. `tasker upgrade` is the
entry point: it does everything `init` does, and is what you run in a repository that has
an older version's data.

- `init` — a repository with no tasker data. Configures refspecs, nothing to import.
- `upgrade` — a repository with a `.tasker/` tree. Configures refspecs, then imports.

The import walks `.tasker/`, creating one git-bug entity per task: title, description and
status carry over, hierarchy becomes `t:parent:` labels, the existing file order becomes
`t:ord:` keys so nothing is reshuffled, and each task gets a freshly allocated alias. The
"extended" distinction (a task as a folder with a README rather than a single file)
disappears, since it only ever described how a task was stored.

Archived stories import as closed tasks, which the default listing hides — the same
outcome archiving was for.

It prints a mapping from old ids to new aliases (`s01t02 → c4`), because the old ids are
sitting in commit messages, documents and agent instructions, and a table is the only
thing that makes those recoverable.

`upgrade` does not delete `.tasker/`. Removing it is a commit the user makes, after
looking at the result. Re-running `upgrade` on an already-imported repository reports
what it would do and changes nothing — an importer that can double-import a tracker is a
trap.

### Decided (2026-12-21)

- **No init step.** Board-only storage has no `init` command and no refspec to configure,
  so the `init`/refspec lines above no longer apply; `upgrade` only imports.
- **Code:** a reader package, `internal/dottasker`, parses the tree with no board access.
  `app.ImportTasker` writes every old task straight to the repository with its final
  parent, order key and status labels, parents first, closing the closed ones, in one
  board commit. It does not go through `Create`'s rules (pull-back, force): statuses are
  written as recorded. The heal folded into the same commit then gives the open tasks
  their aliases, as after the git-bug import, and pulls back any parent ahead of its
  children (done, cancelled or in-review above less advanced work); the report names each
  one.
- **Glyphs:** private-use glyphs (unicode Co) are accepted in titles and descriptions
  product-wide, since git-bug accepts them and real boards carry powerline glyphs.
- **Rerun:** every imported task carries the hidden label `t:from:<old id>`. When any task
  on the board has one, the step imports nothing and prints the table again from those
  labels. All or nothing per board — mcp-tasker renumbers ids on `move`, so a per-task
  match would double-import moved tasks.
- **Aliases:** only open tasks get one (from heal). Closed and archived tasks are named in
  the table by short id.
- **Step order:** after the git-bug step, before the superpowers step (so `Spec:` lines of
  imported tasks count as citations). It asks nothing and makes one commit,
  `tasker: upgrade .tasker`. Without `.tasker/` it prints one line and opens no board.
- **Content:** title from the `# ` heading, or the bullet text of an inline task.
  Description is everything after the title but the `## Subtasks` section, other sections
  kept verbatim, CRLF read as LF. Status from the front matter of a file task, from the
  checkbox of an inline one (`**review**` → in-review, `~~…~~` → cancelled); the front
  matter wins over the parent's bullet. Slug and form are dropped.
- **Order:** mcp-tasker's display order. Siblings with an `order:` front-matter value come
  first, ascending; then the parent's `## Subtasks` list order; child files the list does
  not name come last, by id. Roots by `order:`, then id. Imported roots go after the
  board's existing roots.
- **Archive:** archived tasks keep their closed status; anything still open under
  `archive/` imports as cancelled. Imported stories get no category; the report lists the
  open ones with the `tasker move <ref> --cat <category>` hint.
- **Bad input:** the whole tree is parsed first. Any problem (no front matter, a malformed
  or duplicate id, a title or description tasker refuses, a `## Subtasks` link to a missing
  file) stops the step before any write, listing every problem with its path.
- **Side files:** open tasks named in `.tasker/.todo` get the `todo` label; `.recent` and
  `.closed` are ignored. Only `.tasker/` at the repository root is read, not a legacy
  `tasker/` or the user-level folder.
- **Report:** a `.tasker:` section, `imported N tasks (M open).`, then the table indented
  by depth with titles (`s12t13 → b7 Assign shortcuts for active todo`), then the category
  hint. A rerun prints `already imported (N tasks), nothing changed.` and the same table.
- **Dates:** imported tasks are created now, by the configured identity; old dates are not
  recovered from git history.
- **Old ids as references** (`tasker view s01t02` through `t:from:`) are a follow-up, not
  part of the import.

## Suggested slicing

Vertical slices, each ending somewhere usable:

1. **Read path** — open a repository through git-bug's cache, derive the task model from
   labels, `tasker list` and `tasker view`.
2. **Write path** — create tasks, allocate aliases, status transitions, parent auto-close,
   the CLI verbs for all of it.
3. **Hierarchy and order** — fractional keys, `move`, reorder, renormalisation, the
   self-healing validator.
4. **TUI, read-only** — tree, categories, detail panel toggle, live local refresh.
5. **TUI, interactive** — creation, status keys, multi-select batch operations, reorder,
   `$EDITOR` integration.
6. **Sync and journal** — `init` refspec, `tasker sync`, unsynced indicator, background
   timer, `tasker journal`.
7. **MCP server.**
8. **Search** — structured filters on the CLI and over MCP, incremental `/` filter in the
   TUI.
9. **Migration** — `tasker upgrade`, the importer, the id mapping table.
10. **Polish** — `alias compact`, completions, labels and comments across all three
    surfaces.

## Left to the builder

- The git-bug API surface to depend on, and how thin a wrapper to put around it given the
  pre-1.0 churn.
- The fractional index alphabet and the exact renormalisation threshold.
- The ref-watching mechanism and its Windows behaviour.
- Caching strategy on top of git-bug's cache if first-run cost on a large repository turns
  out to matter.
- Whether `tasker init` should also install anything in the repository beyond the refspec.
- How to behave when two tasker processes write concurrently in the same repository —
  git-bug's cache has its own locking, and the question is whether to wait on it or fail
  fast with a clear message. An agent and a TUI running side by side make this routine,
  not exceptional.
