# The journal — design

Date: 2026-12-27. Status: approved. Size: feature. Story: a1/c5b61fe.

Replaces §Journal of `2026-11-27-tasker-go-rework-design.md`, written before the board
existed: the journal reads board commits, not operations alone.

## Intent

A read-only, chronological log of what changed on the board, for the user and for an agent.

## Decisions

1. **Nothing new is stored.** The journal is a view of the commits of `refs/tasker/data`.
   Since storage S2 a command is one commit, so an entry is a command and a cascade is
   already grouped. What changed comes from the git-bug operations that commit added, joined
   by operation id; git-bug still interprets them.
2. **One shared reader** under `tasker journal` and the MCP tool `journal`.
3. **Structured values.** The reader returns before and after per field, not text.

## Entries

- An entry is a headline (the commit's subject without `tasker: `) and one line per changed
  task: its title and its **net** change, the state before the command against the state
  after. A field set and set back is not a change.
- A long title is cut, so that the change stays in sight.
- Fields: status, title, parent, category, labels added and removed, description edited,
  comments added. Aliases are left out, as most new tasks take over an old one's,
  unless an entry has nothing else to say. Order keys are
  never printed: a task the command named whose order alone changed reads `reordered`, and
  the others are counted. Categories are changed entities too.
- A line names its task's `alias/id` unless it is the entry's only one and the headline
  has it. Titles and refs are those the task had after that command.
- The author is shown only when the printed entries have more than one.

```
2026-12-27
  10:14  todo c2/0e28553
           TBD: status keys revamp · +todo
  01:42  review m6/f189ce4
           filter: opened from far down … · pending → in-review
```

## Special commits

- Sync merges are hidden; the commits they bring are listed themselves, those of a partial
  merge once a later sync completes it. So are commits that only record
  an author.
- Self-heal commits are `heal` entries.
- An import (`tasker upgrade`) is one entry with its task count. Narrowed to tasks, the
  journal unfolds it: each imported write of theirs is an entry with its own date and author.
- A deleted or unreadable task gets no change line; the entry keeps the commit's words.
- A generic commit (`tasker: bugs da6f94e`) gets a headline built from its changes.

## Selection

- Newest first, the last 20.
- `-n <count>` changes the count; it must be positive.
- `--since <when>`: `2026-12-20` is local midnight that day; an age is a whole number and
  `m`, `h`, `d` or `w`. It lifts the default count; a given `-n` still caps it. Anything else
  is refused, naming the forms.
- `<ref>...` keeps the entries that touched those tasks or anything now below them; a kept
  entry lists all its changes.
- Nothing selected prints `No journal entries.`, exit 0.
- MCP: `task_refs`, `count`, `since`, same meaning and defaults; text, uncolored, the ref on
  every task's line.

## Non-goals

- Undo (q4/36b2ae4).
- A TUI journal view: a task under u6/7258245.
- Interpreting the operations of a deleted task.

## Testing

- Reader: cascade in one entry; net change; labels; import folded and unfolded; deleted
  task; two clones merged, each entry once; a git config that changes `git log` output.
- Rendering: headline, refs, authors, built headlines, control characters stripped.
- CLI and MCP: selection, refusals, empty result.
