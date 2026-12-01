# Categories round: first-class categories — design

Date: 2026-12-01. Status: approved. Size: project.
Tickets: g3 (with w4, t2), b2, y9, s7. Not included: a3 (unrelated hierarchy bug).

## Intent

Today a category is a `t:cat:<slug>` label on a root story. That has three problems the
user wants gone:

1. You type the full slug every time, and a typo silently creates a new category.
2. You cannot point at a category by a short prefix the way you point at tasks.
3. A category is not a thing: it has no order of its own and vanishes when its last
   story leaves. This is the main reason for the change. Categories must *behave* like
   entities: keep their place when reordered and survive being empty.

Success: categories are created once, by name; afterwards `feat` means Features
everywhere a category is accepted; categories reorder with `J`/`K`; an empty one still
exists.

This reverses the rework spec's §Hierarchy decision "Category is an attribute, not a
node" (`2026-11-27-tasker-go-rework-design.md`). That section gets a short note pointing
here; the rest of the rework spec stands.

## Goals

- A category is a stored entity with a display name, its own order, and a stable id.
- Categories are created explicitly; every command that takes a category resolves an
  existing one by name prefix and refuses an unknown name.
- Rename is a single write; delete is allowed only for an empty category.
- `move` assigns many stories to a category at once (b2), via `--cat` or `--parent`.
- Categories reorder: `J`/`K` on a TUI header, `tasker order` on the CLI (y9).
- TUI header shows the story count only when folded (s7); blank line between groups.
- Existing boards convert without user action.

## Non-goals

- a3 (adding under a closed task) — fixed separately.
- MCP exposure of categories — belongs to the MCP server story (h7).
- Category descriptions, colours, nesting, or labels on categories.
- Compatibility with older tasker binaries reading a converted board (see Constraints).

## Anti-goals

- Any path where a mistyped name creates a category. Creation is only `cat new` and the
  TUI create-category key.
- A category disappearing because its stories moved or closed.

## Constraints

- Built on git-bug 0.12 through `internal/gitbug` only; its cache knows bugs and
  identities, nothing else.
- Must sync through `refs/bugs/` like tasks, so f3 (sync) needs no extra refspec.
- Concurrent edits from two clones resolve deterministically, same as the rest of the
  board (Lamport order for repeated fields, lowest id wins for duplicates).
- Pre-1.0: removing `tasker cat <ref> [<slug>]` is an accepted breaking change, noted in
  CHANGELOG and README.
- A board converted by this version shows category bugs as stray root tasks in tasker
  ≤ 0.3. Accepted; README says to upgrade every clone.

## Approaches

- **A — a category is a git-bug bug with a reserved marker (chosen).** Reuses the cache,
  live refresh, healing, conflict rules and `refs/bugs/` sync; almost no new storage code.
  Cost: plain `git bug ls` lists categories as bugs, legibly titled.
- **B — a custom git-bug entity under `refs/categories/`.** Invisible to git-bug users,
  but the cache cannot hold it: tasker would need its own loader, change watching,
  conflict handling, and f3 a second refspec. Several times the work for an invisible
  gain.
- Dropped: one "registry" record listing categories — concurrent edits overwrite each
  other, and rename would still relabel every story.

## Design

### Storage

- A category is a git-bug bug labelled `t:kind:category`. Its title is the display name.
  It carries `t:ord:<key>`: a fractional key among categories, a sibling set of its own,
  separate from root stories.
- A story points at its category with `t:cat:<category id>` (full id). Only root
  stories carry it, as today.
- Deleting closes the category bug (git-bug status closed). A closed category is ignored
  everywhere; the deletion syncs like any other write and a fetch cannot resurrect it.
- Rename edits the bug's title. No story is touched.
- `t:kind:` joins the reserved prefixes in `internal/task/labels.go`.
- Categories are not tasks: the board keeps them apart from `Board.Tasks`, they get no
  alias, no status, no parent, and never appear as rows of tasks.

### Names and references

- A name is trimmed and non-empty. Names are unique case-insensitively among live
  categories; `cat new` and `cat rename` refuse a duplicate.
- A category ref resolves, case-insensitively: an exact name match first (any length);
  otherwise a name prefix of at least 3 characters matching exactly one category; an
  ambiguous prefix errors listing the candidates; no match errors with
  `no category "<ref>" (create it with: tasker cat new <name>)`.
- Where an argument can be a task or a category (`add <parent>`, `move --parent`, the
  `order` anchor, the TUI `m` prompt), a task ref (alias, id, id prefix) wins; a category
  is tried only when no task matches.
- Where an argument can only be a category (`--cat`, `cat` subcommands, the TUI `#`
  prompt), it resolves as a category only.

### Healing and conversion

These are repairs in the existing `task.NewBoard` / `app.Heal` model: computed in memory
on every load, written on the next command that writes.

A `t:cat:` value is classified as one of:

- **A live category's id** — a normal reference.
- **A closed category's id — dangling** (deleted in one clone while another assigned a
  story): the story shows as uncategorized; Heal removes the label.
- **Id-shaped but unknown** (64 hex characters matching no bug in this clone — the
  category's bug has not been fetched yet): the story shows as uncategorized and Heal
  leaves the label alone, so nothing bogus is written into shared history. *(Builder
  call.)*
- **Legacy slug** — anything else.
  - If a live category has the same name case-insensitively, the slug maps onto it: in
    memory the stories show under it, and Heal repoints them. No new bug. *(Builder
    call.)*
  - Otherwise, in memory each distinct slug appears as a category named after the slug,
    sorted after real ones, alphabetically, as today. Heal creates one category bug per
    such slug (keys in that order, after existing categories) and repoints every story
    carrying it.
- **Duplicate names** among live categories (two clones converting or creating
  "Features" at once): the oldest category survives (earliest creation time, ties on
  lowest id), so a long-lived category keeps its order; stories of the others are
  repointed to it and the others are closed. *(Builder call: oldest rather than lowest
  id.)*
- **Missing or duplicate category order keys** heal exactly as task keys do.

### CLI

```
tasker cat new <name>              create, ordered last
tasker cat rename <cat> <name>     rename
tasker cat rm <cat>                delete; refused unless no story (open or closed) uses it
tasker cat list                    every live category in order, with open/total counts
tasker new <title> --cat <cat>     existing category only
tasker add <cat> <title>           story in that category (t2); a task ref wins
tasker move <ref>... --cat <cat>   each becomes a root story in <cat>
tasker move <ref>... --parent <cat>  same, when <cat> matches no task
tasker move <ref>... --no-cat      each becomes an uncategorized root story
tasker move <ref>... --root        unchanged: takes the category of the story it came from (j6)
tasker order <anchor> <ref>...     also orders categories when anchor and refs are all categories
```

- `move` takes exactly one of `--parent`, `--root`, `--cat`, `--no-cat`.
- `cat rm` on a category in use refuses with the story count and suggests
  `tasker move <refs> --no-cat` or `--cat <other>`.
- `order` mixing categories and tasks is refused.
- `tasker cat <ref> [<slug>]` is removed.

### Rendering (`list` and TUI)

- Groups appear in category order; `(uncategorized)` stays last.
- `list`: a category with no visible stories is hidden without `--all`; with `--all`,
  every live category appears, empty ones as a bare header.
- TUI: every live category always appears, an empty one as a header marked `empty`, so
  a category just created is there to `c`, `e`, `J`/`K` on. `a` still only toggles
  closed tasks. (Decided by the user: the TUI is where categories are managed.)
- One blank line between category groups, in the TUI as already in `list` (i9).
- TUI header (s7): open shows the name only; folded shows `Name (3 stories)`.
- `list` headers keep their story count as today. *(Builder call: s7 is about the TUI's
  folding; `list` never folds.)*

### TUI

- `J`/`K` on a header moves the category among the categories shown.
- `#` prompts for a category ref, prefilled with the story's category name; an unknown
  ref is refused in the status bar; empty input ungroups.
- `m` prompt accepts a category ref (task wins), like `--parent`.
- `c` on a header creates a story in that category (exists today).
- w4: a separate key asks for a name and creates a category.
- `e` on a header renames the category.
- Delete stays CLI-only (`cat rm`).

### Documentation

- README: storage table (`t:kind:`, `t:cat:<id>`), `cat` subcommands, `move` flags,
  TUI keys, upgrade note.
- CHANGELOG: breaking `cat` change.
- Rework spec §Hierarchy: one-line note pointing to this design.

## Left to the builder

- The w4 key (suggest `N`), and exact message wording.
- How `cat list` lays out its columns.
- Internal type names and package placement for categories.
