# The board model

How specs and plans map onto tasker tasks. prepare-plan and finalize-plan share this
file; keep both copies identical.

**Folders.** `<specs>/` and `<plans>/` below are the folders the repository's CLAUDE.md (or
AGENTS.md) names for specs and plans. When it names none, they are those of superpowers,
`docs/superpowers/specs/` and `docs/superpowers/plans/`. A spec or plan that the user names,
or that this session wrote somewhere else, is used from where it is. Superpowers itself is
not needed: any spec and plan in Markdown will do.

| File | Task | Linked by |
|---|---|---|
| spec `<specs>/<name>.md` | story (a spec may have several) | description ends `Spec: <name>.md [§sections]` |
| plan `<plans>/<name>.md` | the plan task | description ends `Plan: <name>.md` |
| plan heading `### Task N: … (k2/1a2b3c4, i9/5d6e7f8)` | the tickets that task implements | `alias/id` in the heading; each ticket's description ends `Plan: <name>.md §Task N` |

**Which task is the plan task.** A plan that implements exactly one leaf subtask (one
slice, one ticket): that subtask is the plan task, its description ends
`Plan: <name>.md`, and the plan's headings carry no `alias/id`. A plan that implements
several subtasks: a subtask `plan: <slug>` under the story is the plan task, with the
description `Plan: <name>.md`, and each covered ticket is linked from the plan heading
(`### Task N`) of the task that implements it, its description ending
`Plan: <name>.md §Task 1, 3` (every number, no ranges). Only the plan task carries the
bare `Plan:` line.

**Plan headings.** Superpowers plans have a heading `### Task N: <title>` for each task. In a
plan written another way, the heading of each piece of work takes its place: it carries the
`alias/id`s, and the ticket cites its text, `Plan: <name>.md §<heading>`. A plan with no such
headings is linked by its plan task alone. Never rewrite a plan to fit.

**Naming.** Write every task as `alias/id`, the way `tasker view` prints it
(`y1/527a4fb`). Aliases are reused, so a bare alias can name another task later; every
command accepts `alias/id` and resolves it by the id.

**Citations.** Tasks cite files by name only; match a citation by its file name. `Spec:` and `Plan:` lines are always a
description's last lines, `Spec:` first: when you add to a description, keep them last.
Write descriptions with real newlines, not `\n`.

**Labels.** The story gets `spec`; the plan task and every linked ticket get `plan`.
A follow-up, a task filed for something found during other work, gets `followup`.

**Files.** The ticket holds the real spec or plan; the folders hold working copies.

- The spec is a file on its story, the plan a file on its plan task; one file is on one
  task. From another ticket, look at the nearest parent that has a file of that name.
- When several stories share a spec, one holds it and the `Spec:` line of the others names
  that one: `Spec: <name>.md §S2 (on k2/1a2b3c4)`. In older descriptions without that,
  `tasker search --all <name>` lists the tasks that cite the file, and one of them has it.
- Put it on the task when the user approves it, and again after every change:
  `tasker attach <alias/id> <path> --update`. It replaces the file of the same name; the
  same content changes nothing.
- Before reading or editing one, take the task's copy: `tasker files <alias/id>` gives its
  number, and `tasker files <alias/id> <number> --save <specs>/` (or
  `<plans>/`) saves it. When a local copy exists, save the task's to a temporary folder
  instead and compare the two:
  - the same: go on;
  - different, by edits made in this session: attach the local copy;
  - different otherwise: the task's copy may be newer, or the user edited the local one by
    hand, and git may have no copy of it. So never overwrite it unasked: show the difference and
    ask which one to keep. The task's is saved over the local one with `--force`; the local
    one is attached.
- `docs/superpowers/` is git-ignored: never commit the files there, and never force them past
  the ignore rule. In a folder that the repository keeps in git, they are committed as its
  other files are. Nothing moves when the work is finished: the status of the task says so.
- The files reach other machines with `tasker sync`, which the user runs. In a public
  repository they are public from then on.
