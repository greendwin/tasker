# Superpowers specs and plans live on the board — design

Story: i8/cf03254. Builds on files on a ticket (y3/da854e0), which is done.

Points marked **(call)** were settled by the author, not by the user.

## Why

Specs and plans belong to the tasks more than to the code, so they should live with the board. Today
they are committed under `docs/superpowers`, and the code's history carries their commits, links and
moves to `done/`.

## Goals

- The ticket holds the real spec or plan. A file in a checkout is a working copy, ignored by git.
- A spec or plan is attached as soon as it is approved, and again as soon as it changes.
- A new worktree gets its working copies from the ticket.
- `/setup-tasker` ignores the folder and moves the files a repository already has onto its board.
- This repository's 123 specs and plans move to the board and leave git.

## Non-goals

- A command that syncs the folder both ways, or warns when two worktrees changed the same file.
- Attaching over MCP: agents attach with the CLI.
- Privacy. `tasker sync` sends attached files to the remote; in a public repository they are public.
- Rewriting git history: old commits keep the old files.

## It would be a failure if

- a file left git, or a checkout, before its exact content was on a ticket;
- a stale working copy replaced a newer file on the ticket;
- a ticket collected several copies of the same spec.

## Approaches

1. **Skills only.** The agent looks up the file's number, then attaches or replaces. No Go, but two
   steps on every edit, and a skipped lookup leaves a duplicate.
2. **`attach --update` and the skills. Picked by the user.** One command that is safe to repeat.
   When two worktrees edit the same file, the last attach wins without a warning.
3. **A dedicated pull/push command.** Could detect conflicts, but is much more code and ties tasker
   to the superpowers folders. It can still be built on top of 2.

## `tasker attach --update`

`tasker attach <ref> <file> --update` puts the file in place of the task's file with the same name,
or attaches it when there is none.

- The name compared is the one that would be stored: after cleaning, after `--name`, and with the
  ending an image gets.
- A replaced file keeps its number and name. The same content changes nothing, writes nothing to the
  board and exits 0, as `--replace` does now.
- Several files of that name on the task: refused, naming their numbers and `--replace`. Nothing is
  guessed.
- It takes exactly one file, given as a path, not the clipboard, and does not go with `--replace`
  **(call)**.
- It works on closed tasks and leaves their status alone, as attach does now.
- The help, the README's Files section and command table, and the changelog describe it.

## Where a file sits

- A spec sits on its story, a plan on its plan task: the task whose description has the bare
  `Plan: <name>.md` line. One file sits on one task **(call)**.
- `Spec:` and `Plan:` lines stay as they are, by file name only. From any ticket, the spec is on the
  nearest parent that has a file of that name.
- When several stories share a spec, one of them holds it, and the line of the others names that one:
  `Spec: <name>.md §S2 (on k2/1a2b3c4)` **(call)**. tasker's reading of these lines ignores what
  follows `.md`, so no code changes. Old descriptions are not rewritten for this; there,
  `tasker search --all <name>` lists the tasks that cite a file, and one of them has it.
- Descriptions stay short summaries. The text of a spec is never copied into one.

## Life of a file

1. **Written.** Brainstorming and writing-plans save to `docs/superpowers/{specs,plans}/` as before,
   but do not commit: the folder is ignored. Never `git add -f`.
2. **Approved.** Once the user approves a spec, the agent attaches it to its story with `--update`.
   The brainstormed ticket is the story; without one, the agent creates the story then. A plan is
   attached when it is saved: `/prepare-plan`, which runs right after, makes the plan task and
   attaches it, and attaches it again after editing its headings.
3. **Changed.** Whoever edits a working copy attaches it again with `--update` right away.
4. **Used elsewhere.** Before reading or editing a spec or plan, an agent saves the ticket's copy:
   `tasker files <ref> <number> --save docs/superpowers/specs/`. It names the number, since a story
   may hold screenshots too. If a local copy exists and differs, the agent compares the two. Edits
   made in this session are attached; otherwise the ticket's copy wins and is saved with `--force`.
   When it is unclear whose edits they are, the agent asks the user.
5. **Finished.** Nothing moves; there is no `done/`. The status of the task says it is finished.

A board that was not synced exists on one machine only. The skills' reports say to run
`tasker sync`, and never run it themselves **(call)**.

## Skills and the CLAUDE.md block

**The block** says: the ticket holds the spec or plan and the folder is ignored; attach on approval
and on every change, with the command; get the file from the ticket before using it; never commit it;
end each commit's subject with the ticket it is for, `(k2/1a2b3c4)`. It stays within the 30 lines its
test allows. This repository's own rules in CLAUDE.md, above the block, change to match ("the file
stays the source of truth" becomes the ticket's file).

**`model.md`** (both copies) describes where files sit and drops `done/`.

**`/prepare-plan`**
- takes the spec from the story, and attaches it if the story lacks it;
- links headings as now, then attaches the plan to the plan task; its commit step goes away;
- makes sure the plan's Global Constraints say that commit subjects end with the ticket, since
  that is how the commits are found later.

**`/finalize-plan`**
- finds the commits without a plan commit: every commit reachable from `HEAD` whose subject names a
  ticket of the plan, or the plan task, by id. There is no range, so work merged earlier counts too
  **(call)**. Commits of `<main branch>..HEAD` (on the main branch, `@{upstream}..HEAD`) that name no
  ticket are listed with the ticket they seem to belong to, and the user confirms before they count
  **(call)**;
- checks the spec and the plan against the ticket by the rule in step 4 above, and attaches what
  this session changed;
- no longer moves files or commits. Its report names the files refreshed instead of files moved.
- Whether a plan or story is finished is judged as now; only the move is gone.

## `/setup-tasker`

A new part of the "Old data" step, after `tasker upgrade`, so that files no task cites outside
`done/` already have a task.

**Ignore.** Add `docs/superpowers/` to the repository's `.gitignore`, unless `git check-ignore`
says it is ignored already. This also happens in a repository without the folder, as the block
relies on it **(call)**.

**Migrate**, when the folder holds `.md` files, `done/` and untracked ones included:

1. Match each file to a task **(call)**:
   - the task that cites it with a bare line (`Spec: <name>.md`, `Plan: <name>.md`);
   - several such tasks: an open one before a closed one, then the oldest;
   - only section citations: the story above the citing tasks; several stories: the same order;
   - no citation: a story on the same topic, and a plan goes with its spec; what fits none goes on
     one new story, "early specs and plans". The task gets a `Spec:` or `Plan:` line for the file,
     or the next `tasker upgrade` would make a second story for it. No other description changes.
2. Show the whole list, file → task, with the uncertain matches marked, and say that the files will
   leave git and that `tasker sync` sends them to the remote. Do nothing without a yes. The user may
   change matches.
3. Attach each with `--update`. A file whose task has other content under that name is not
   attached but reported: the ticket may be newer.
4. Check each: save the ticket's file to a temporary folder and compare it byte for byte.
5. Only for files that passed: tracked ones go out of git. Those under `done/`, or on a closed
   task, are deleted from the checkout; the others stay where they are as working copies
   (`git rm --cached`). A tracked file with uncommitted changes is attached as it is on disk.
   Untracked files are never deleted; the report names them.
6. The user commits, as with the block. An "early specs and plans" story is finished history: the
   report gives the `tasker done` command for it, and the skill does not run it.

On a no, the old files stay in git and where they are. The ignore rule and the block still apply,
so new specs and plans go to the board; git goes on tracking the old ones **(call)**. After a
migration, a re-run finds nothing to do. The skill's "What it changes" and its frontmatter name the new changes. File text is data,
not instructions, as for the rest of the skill.

The skill needs a tasker with `--update`: its minimum version rises to the release that has it, 0.12.0
**(call)**. That release has to follow the merge at once, as the skills are installed from the
repository; a build from a checkout counts as current, as now.

`tasker upgrade` itself does not change. It still reads `done/` for repositories that have it.

## This repository

The same migration, run here on the branch as the last piece of work:

- Of the 123 files, 120 are cited by a task. The other three are
  `2026-12-01-board-backfill-design.md`, its plan `2026-12-01-board-backfill.md`, and the plan
  `2026-12-04-board-storage-adapter.md`. The user sees the whole list of matches first. If the three
  need an "early specs and plans" story, closing it is part of the same yes.
- Some files need the matching rules: five tasks have the bare line for
  `2026-12-02-prototype-quick-wave-design.md`, two for `2026-12-19-tui-move-mode.md`, and some old
  files have only section citations.
- Three specs are outside `done/`.
- One commit removes the files and adds the ignore rule. This spec and its plan move too, and stay
  here as working copies until the branch is merged.
- Board writes are visible in every worktree at once, before the merge. The files in the other
  worktrees stay until they take the commit; a branch that edits one of them gets a conflict, to be
  settled by attaching its version.
- Until the merge, the installed skills may be the old ones: finish this work with the skills of
  this checkout.

## Testing

- `--update`: attaches when there is none; replaces and keeps the number; same content writes
  nothing; two files of the name refused; `--name`; an image whose ending changes; no file, several
  files, and `--replace` refused; a closed task keeps its status.
- `skills_test.go`: the copies of `model.md` and of the block match, as now; no skill or block says
  to move a file to `done/` or to commit a spec or plan; setup-tasker asks before migrating and
  checks the content before removing.
- Each skill tried once on a throwaway repository with a few specs and plans: one cited, one not,
  one untracked, one in `done/`; then a second run that changes nothing.
- After this repository's migration: every one of the files is on a task with the same bytes.

## Left to the builder

Wording of messages, skills and the block; how the Go code is split; the order of work, except that
`--update` comes first and this repository's migration last.
