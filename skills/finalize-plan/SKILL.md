---
name: finalize-plan
description: Use when a superpowers implementation plan, or a wave of tickets done without a plan file, has finished executing and its work should be handed over for manual review and merge - tasker tasks need syncing and setting to in-review, review findings need filing, and fully implemented plans and specs under docs/superpowers need moving to done/.
---

# Finalize Plan

Hand executed work over for review. The user reviews, merges into main, and marks
tasks done **themselves** - this skill never runs `tasker done`.

Run `tasker`, or the command the repository's CLAUDE.md names for it. Pass
`--color never` on every call.

## The model

Read [model.md](model.md) before step 1: how specs, plans and plan headings map onto
stories, plan tasks and tickets, and how tasks are named and cite files. Never edit a
description or a plan file to change a path.

## Without a plan file

Work agreed in chat, one commit per ticket, has no plan file. A session that ran a plan
follows that plan; only without one, and with no plan named as the argument:
- step 1: the tickets are the `alias/id` in the subjects of the branch's commits,
  `git log --reverse --format='%h %s' <main branch>..HEAD` (on the main branch itself,
  `@{upstream}..HEAD`). Show the list of tickets and commits before changing anything, and
  name each commit whose subject has no ticket. No ticket in any subject: say so and
  stop. Never guess a ticket from what a commit changed;
- step 2: that list is the mapping; there is no plan heading to check. `view` each ticket:
  what its commits leave undone keeps it in progress, and the report says what is missing;
- step 3: there is no plan task. The story of a ticket goes to review only when it has no
  open subtask left outside review and is not a long-lived area story;
- step 4: "the source story" is the story of the ticket the finding came from;
- steps 5 and 6: nothing to move, no commit;
- steps 7 and 8: as written, without the files.

## Steps

**1. Map.** For the plan just executed (argument, or the one this session ran): read its
`**Spec:**` line and the repo's CLAUDE.md (or AGENTS.md, wherever its tasker block is);
find the plan task and its story with `list --all` + `view`. Missing
one? Create it per the repo's CLAUDE.md conventions, citing the file by name, and say so.

**2. Verify.** `git log --oneline <plan's own commit>..HEAD`, where the plan's own commit is
prepare-plan's `docs: link <plan name> tasks to the board`
(`git log --format=%h -1 --grep 'docs: link <plan name>'`), else the commit that added the plan file. For each `### Task` and each
task it names, find its commits (a ticket may have several). A plan task that only
touches the tracker (e.g. "close the tickets") needs no commit - skip it.

**3. Set review.** Tickets already in review (moved there as their commits landed) are
accepted as they are; `review` only what execution missed:
- every ticket with a commit that is not in review or done yet (a ticket with subtasks: review
  those subtasks);
- every code task in the plan has a commit → `review` the plan task;
  otherwise → leave it in progress and note what is missing;
- the story goes to review only when every section of its spec that describes work is
  covered by tasks in review or done, counting tasks reviewed in this same call - the
  same section-level check as prepare-plan's step 2. A story whose spec still has unbuilt
  sections (later slices, plans not yet written) stays as it is, even when every
  subtask it has today is in review. A story with no subtasks at all is a leaf and gets
  `review` like a ticket.
A qualifying story goes in the same call as the rest, last: `review <tickets> <plan> <story>`.
Never `done`, never `--force` (it would pull unrelated open subtasks into review).

Then say on each ticket which commits did it, those already in review included: one
comment per ticket, one line per commit found in step 2, oldest first, as
`git log --reverse --format='%h %s'` prints them:

```sh
git log --reverse --format='%h %s' --no-walk=sorted <sha>... | tasker comment <ticket> -m -
```

`view` the ticket first: a commit whose whole subject one of its comments has already is
left out, even under another hash, and with none left there is no comment, so a rerun adds
nothing, not even after a rebase. The subject is what lasts: a rebase or squash before the
merge gives the commits other hashes, and `git log --grep` still finds them by the ticket's
name. The description stays as it is: its last lines are the `Spec:` and `Plan:` citations.

**4. File follow-ups** - only after step 3's `review` call, so the story's review was
judged on the plan's work alone. Every finding from this session that no commit fixed
gets a task: reviewer notes, deferred or out-of-scope items, TODOs added in the diff, open
questions, plan steps that were skipped. **A finding you are unsure about is still filed** -
the user can cancel a task; a finding that is not filed is lost.
- Parent: where the repository's CLAUDE.md says follow-ups go (for example, the matching
  area story). Without such a rule:
  - by default the source story (the one this plan belongs to), whatever its status,
    as a subtask - `tasker add <story> "<title>" --desc "<description>"`;
  - a finding about another area → the story whose spec covers that area and that
    finished most recently (in review or done). A done story is still a valid parent:
    the new subtask reopens it - say so in the report;
  - no story fits → a new root story,
    `tasker new "<title>" --cat <category> --desc "<description>"`, and say why in the
    report. Category: the source story's category if it has one; else the existing
    category that fits the kind (`bugs`, `usability`, ...). A subtask takes its story's
    category - no `--cat`.
- After the adds, `view` each parent story. If tasker moved it out of the status it had
  (e.g. out of review because of the new pending subtask), report that - never put it back
  with `review --force`, which would pull the follow-ups into review unread. tasker
  does not return it to review when the follow-ups are finished: whoever finishes the
  last one reviews the story by name, if all of its work is finished.
- Title: the problem in one line; an open product question starts with `decide:`.
- Description: `Found by: <reviewer/stage> while doing <alias/id>.` + the finding in full +
  for `decide:`, the options someone raised, or `Options: not discussed yet`.

**5. Move finished files** into `done/` with `git mv` (create the folder if missing):
- this plan, when its plan task is in review or done and every code task in it has a
  commit;
- this plan's spec, when its story went to review in step 3.
Nothing else moves.

**6. Commit** the moves and nothing else: `docs: move finished <names> to done/`.

**7. Report**, in this order:
- Moved files (old → new), each with one line on why it counts as fully implemented.
- Files left in place and what is still open in each.
- Tasks set to review (`alias/id`), each ticket with its commit sha(s), and tickets that
  were already in review.
- Follow-ups filed (`alias/id` (under story `alias/id`), title), plus any parent story
  whose status changed (reopened, moved out of review) and any root story with why
  no story fit.
- Related tasks outside the story: open ones, root stories included, whose title or
  description names a problem, command, function or file that the commits changed (an old
  bug the work fixed, say), each `alias/id` with what relates it and whether the work
  seems to finish it, or `none`. Look in `list` and `view` the ones whose title comes
  close. Only report them: the user decides whether to link, review or close them.
- The command to run after merging: `tasker done <alias/id list>` - the tickets, plan
  tasks and stories in review from this plan, **minus stories with open follow-ups**:
  list those as "in progress until follow-ups <alias/id list> are finished or cancelled
  and the story is reviewed again". Say which stories stay open awaiting later plans.

**8. Hand over the branch.** After the report, invoke `superpowers:finishing-a-development-branch`
with the Skill tool and follow it to the end. Its test step runs the full suite the way the
repo's CLAUDE.md says (every storage or mode it lists, not just its default test command).
Whatever the user picks - a merge done in this session included - the tasks stay in review:
do not run `tasker done`; when the merge lands, give the done command from step 7 again.

## Common mistakes

- Moving a spec because the current plan finished, while its story still has unbuilt
  sections.
- Dropping a finding because it seems minor - file it; cancelling is the user's call.
- Filing a follow-up as a new root story when a finished story fits it.
- Filing follow-ups before the step 3 `review` call - they would keep the story out of review.
- Putting a story with open follow-ups into the `done` command, or `--force`-ing it.
- Reviewing a story whose spec still has unbuilt sections, or using `--force` on review.
- Writing a full path into a task, or patching paths after a move.
- Writing the commits into a ticket's description, or repeating a comment a rerun finds,
  as when a rebase only changed the hashes.
- Stopping because there is no plan file, when the commit subjects name the tickets.
- Running `tasker done` - that is the user's step after merge, even when the merge was
  option 1 of finishing-a-development-branch in this session.
- Stopping at the report without step 8, or running the branch menu before the moves are
  committed.
