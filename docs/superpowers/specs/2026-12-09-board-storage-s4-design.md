# Board storage S4: tasker upgrade moves a repository onto the board — design

Date: 2026-12-09. Status: approved. Size: project.
Story: h9/e1deb09 under f3/7a6f984. Parent spec: `2026-12-04-board-storage-design.md` §S4;
decisions from z9/c5e15ca and u1/b215855.

## Intent

S1–S3 built the board (`refs/tasker/data`) behind `tasker.storage=board`, but only a fresh
repository can use it: a repository with tasks in git-bug's own refs (`refs/bugs/*`,
`refs/identities/*`) is refused. This repository is one: 256 task refs and one identity.
S4 adds `tasker upgrade`, which moves such a repository onto the board with nothing lost
and a backup kept. The parent spec's finish line for S4: this repository runs on the new
storage.

Today the old storage has one user: this repository. No teammate's clone and no remote holds
old refs that matter (`refs/remotes/origin/` holds two branch refs only). The design keeps
the general case correct (remote-tracking old refs are merged and converted, as z9 decided)
but does not build for teammates still on 0.4; that is Y3 (g7/dce5b92).

## Goals

1. `tasker upgrade` converts every old entity (tasks and identities) onto the board, with
   every commit's history kept: the same entity ids and the same operations. Signed histories
   are refused (below).
2. Conversion is deterministic: the same old history gives the same board tree on any machine.
3. Nothing old is deleted until a parity check, reading the converted board through git-bug,
   matches the old storage on everything a task shows.
4. A backup of every old ref exists before anything changes, and stays.
5. An interrupt (Ctrl+C, a crash, a power cut) at any point leaves a repository that either
   still works on the old storage or works on the board; running `tasker upgrade` again
   finishes the job.
6. Which tasks a remote already holds survives: `move --delete` keeps refusing them (u1/b215855).
7. After the upgrade, tasker uses the board with no further setup.

## Non-goals

- Importing a Python `.tasker/` tree (r7/e6f8123). `tasker upgrade` is the command it will
  join; this slice leaves room for it (below) and builds none of it.
- Old refs on a remote, or appearing on a board that already exists: importing them is Y3
  (g7/dce5b92). S4 refuses, with the way out.
- Pushing or fetching anything. S4 is local; the tracking boards it writes are what sync (Y1)
  later updates.
- Making the board the default, or a "run tasker upgrade" hint on every command: Y5 (v1/0581be4).
- General Ctrl+C handling for every command (q7/f6ddc3b) and concurrent fresh cache opens
  (c3/87fe23f): they stay on the board. S4 only states how upgrade behaves under both.

## Anti-goals

- An upgrade that loses or alters a task, a comment, an author, a timestamp or a signature,
  even one the parity check would not notice. Conversion copies bytes; it never rewrites
  operations.
- A half-built `refs/tasker/data` that tasker would open as the board.
- A moment where tasker, on any storage, silently writes to tasks the upgrade then throws away.

## Constraints

- git-bug v0.12.0 as pinned; the board layout and node format of the parent spec, unchanged.
- Works from Windows too: paths through `filepath`, git subprocesses as the package already
  runs them.
- `tasker.storage` stays the switch until Y5.

## Approaches

1. **Replay through git-bug**: read each task through git-bug and write it to the board as new
   operations. Rejected: git-bug re-signs and re-clocks what it writes, so node hashes differ
   per machine, against goal 2, which sync needs.
2. **Copy through the board storage's write path**, entity by entity. Rejected: one board
   commit per entity (hundreds), and an interrupt leaves a half-built `refs/tasker/data`.
3. **Convert at the git level into one staged board commit, check it through git-bug, then
   switch** (chosen by the user). Each old commit becomes one node; the whole board is one
   commit on a staging ref; the parity check reads it through the ordinary board storage;
   only then does `refs/tasker/data` appear.

Signed commits (decided by the user): **refused.** On the board git-bug checks a signature
against bytes the node builds (`nodeSignedData`), while an old signature covers the original
git commit object, so a copied signature can never verify. No old commit here is signed and
tasker never creates signing keys. The upgrade checks every old commit (local and tracking)
during step 3 before writing a ref, and if any carries a signature it aborts with nothing
changed but the backup and merge, naming the tasks. A node version that keeps the original
signed bytes is left to a later slice, if signed histories ever turn up.

Stray old refs after the upgrade (decided by the user): **refused, with the way out** — the
refusal that exists today, reworded. With one old-storage user, stray refs can only come from
an old binary on this machine, and refusing makes that write visible instead of stranding it
behind a warning. Parent spec §S4's "noticed and warned about" becomes "refused, with the
way out".

## Design

### The command

`tasker upgrade` takes no arguments and no flags. It opens the repository itself, never
through the ordinary storage choice, so it runs whatever `tasker.storage` says (a global
`tasker.storage=board` included, d5/ddc335c).

Room for r7: the command is a list of sources, each "detect, then bring onto the board". S4
ships one source, the git-bug refs. r7 adds `.tasker/` later as a second.

### What it finds, and what it does

| Old refs | `refs/tasker/data` | `refs/tasker/upgrade` | Action |
|---|---|---|---|
| none | absent | absent | "Nothing to upgrade." exit 0 |
| none | present | absent | set the config if unset; "Already on the board." |
| none | absent/present | present | a run stopped after deleting old refs: finish it (steps 7–8) |
| present | absent | any | full run, steps 1–8 (a leftover staging ref is replaced) |
| present | present | present, same commit as data or a child of it | a run stopped between the switch and the delete, or a stopped resume: rerun steps 2–8, carrying the board's entities that have no old ref (see Resuming) |
| present | present | absent, or not data nor a child of it | refuse: a board already exists beside old refs (Y3); the message is today's refusal |

Step 1 (the backup) runs again on every run until `refs/tasker/data` exists.

"Old refs" are `refs/bugs/<id>`, `refs/identities/<id>` and
`refs/remotes/<r>/{bugs,identities}/<id>` for any `<r>`, where `<id>` is a 64-hex entity
id; other names under those prefixes (a branch `bugs/fix-login`) are not tasker's.

### The steps

1. **Backup.** `git bundle create <gitdir>/tasker/backup-<UTC yyyymmdd-hhmmss>.bundle` with
   every old ref (local and tracking). The bundle is kept; its path is printed. An empty set
   never reaches here.
2. **Merge.** For each remote `<r>` that has old tracking refs, merge them into the local old
   refs with git-bug's merge (the old storage's cache `MergeAll`). Entities whose local copy
   this build cannot read (newer or damaged) are not merged: they are converted as they are,
   local and tracking side alike (builder-check call). Any other entity with
   `MergeStatusInvalid` or an error aborts the upgrade; the message lists the entities. The
   merges that did succeed stay: they are ordinary old-storage writes, the same a git-bug
   pull would make, and the backup holds the refs from before them (builder-check call).
3. **Convert.** Snapshot the old ref → hash map. For each local old entity: walk its commit
   DAG parents first (post-order from the head; each commit once; parents in the commit's
   own parent order), and write one node per commit with `storeNode`: the commit's tree as
   `data` and the parents' node hashes as `parents`. The entity's `head` is the node of its ref's commit. All entities go into
   one board tree (`bugs/…`, `identities/…`, layout unchanged), committed as one board commit
   with no parent, author from the repo's identity config as board commits already do, and
   the message `tasker upgrade: <n> tasks, <m> identities from the old storage`. Point
   `refs/tasker/upgrade` at it.
   For each remote `<r>` with old tracking refs, build its tracking board the same way from
   `refs/remotes/<r>/{bugs,identities}/*` (their commits are in the local histories after
   step 2, so the nodes are shared), and point `refs/tasker/remotes/<r>/data` at it. These
   refs are written unconditionally (replaced on a rerun); nothing reads them until step 6.
4. **Parity check.** Open the staging board through git-bug with the board storage reading
   `refs/tasker/upgrade` (the board ref name becomes a parameter of `openBoardRef`) and a
   throwaway cache namespace (`<gitdir>/tasker-upgrade`, removed afterwards), so the real
   board cache is built by the first ordinary command. Open the old storage read-only beside
   it. For every entity id, local and tracking:
   - both sides have it, or neither does;
   - readable on both sides or unreadable on both, with the same newer/damaged verdict;
   - for readable bugs: the same operation ids in the same order (an operation id hashes its
     whole serialized content: author, time, kind, payload), the same `task.Snapshot`, and
     the same create author; for identities, the same version count and the same last version;
   - for tracking boards: the same set of entity ids as the tracking refs, and each entity's
     head node is the node of its tracking ref's commit.
   Any difference aborts with nothing deleted and names the first few entities and fields.
5. **Config.** Set `tasker.storage=board` in the repository's own config (`git config --local`),
   unless that file already has it. From here, with old refs still present, every ordinary
   command is refused (today's refusal), so nothing tasker opens normally can write to either
   side until step 7 (builder-check call: config before the switch closes the gap).
6. **Switch.** Point `refs/tasker/data` at the staging commit with a compare-and-swap from
   "absent", or, on a rerun, from the previous staging commit.
7. **Delete old refs.** One `git update-ref --stdin` transaction deleting every old ref with
   its expected hash from the snapshot of step 3. If any ref moved since (another tasker
   process wrote to the old storage), the transaction fails as a whole and the upgrade stops
   with "the old storage changed during the upgrade; close other tasker sessions and run
   tasker upgrade again". The rerun converts again (see Resuming) and completes.
8. **Finish.** Delete `refs/tasker/upgrade`. Print the summary: tasks and identities
   converted, tracking boards written per remote, the backup's path.

**Resuming** (old refs and a staging ref present, `refs/tasker/data` absent or at the
staging commit): run steps 2–8 again; step 6 moves `refs/tasker/data` by compare-and-swap from
the old staging commit to the new one. This is safe: while old refs sit beside a board config,
every ordinary command is refused, so no board commit can have landed on top of the staging
commit, and the old refs (which an old binary may have changed) are the truth. Conversion is
deterministic, so an unchanged old storage gives the same commit tree again (builder-check
call: rerun replaces rather than refuses).

### Interrupts and other processes

No signal handling is added (q7/f6ddc3b stays open). Killed at any point:
- before step 5: the old storage is untouched apart from step 2's merge writes; the staging
  and tracking refs are inert; rerun starts over.
- between 5 and 7: commands are refused (board config beside old refs) with the message
  pointing at `tasker upgrade`, which resumes.
- between 7 and 8: the board works; rerun deletes the staging ref.
- while a ref lock is held: the stale `.lock` makes the next run fail with git's existing
  message, as for any command today.

A tasker process left open on the old storage (a TUI) keeps its old view. Its writes before
step 7 make step 7 fail safely; its writes after step 7 recreate old refs, which the next
command refuses with the way out. The upgrade prints nothing about other processes beyond
step 7's message. Concurrent fresh opens (c3/87fe23f) do not arise from upgrade itself: the
parity check uses its own cache namespace.

### Pushed state on the board

`boardStorage.ResolveTrackingRef(remote, ns, key)` reads `refs/tasker/remotes/<remote>/data`
and looks up `<ns>/<key[0:2]>/<key>/head`: found → that head; no such ref or entry →
`ErrNotFound`. `ListTrackingRefs` lists the same tree's namespace. `RemoveTrackingRef` stays a
no-op: `Remove` is only reached for tasks no remote holds. `Repo.Pushed` is unchanged and
starts working on the board.

### Refusal text

`oldRefsError` (old refs on a board repo) drops "until migration is available". Two cases:
- no `refs/tasker/data`: "run tasker upgrade to move them onto the board";
- `refs/tasker/data` present: "the board already exists; if these are leftovers, delete them
  with git update-ref -d <ref>; to keep them, run git bundle create <file> <ref> first; the
  backup from tasker upgrade is in <gitdir>/tasker/; it holds only the refs the upgrade
  found".
  (Importing them is Y3.) When a staging ref matching the board is present, it says to run
  `tasker upgrade` to finish instead.

### Docs

- Parent spec §S4: "Old refs appearing later … warned about" → refused with the way out;
  point at this spec.
- README: a `tasker upgrade` section (what it does, the backup, rerun after an interrupt);
  the line about `.tasker/` import stays as future work. CHANGELOG entry.
- `tasker --help` lists `upgrade`.

## Testing

Both storages where the suite opens repositories, as today; upgrade tests build an old-storage
repository and upgrade it.

- A board after upgrade: every task, comment, label, status, parent, category, author and
  timestamp as before; `git for-each-ref` shows `refs/tasker/data` and no old refs; the
  config is set; commands run.
- Deterministic: two repositories with the same old history give the same board tree hash.
- Merge commits in an entity history (M→[P1,P2], P1→R, P2→R) convert parents first; a
  history with a signed commit is refused with no board ref written.
- Remote tracking refs: merged; tracking board written; `move --delete` refuses a pushed task
  and allows an unpushed one; a merge failure aborts before the conversion, with no board,
  staging or tracking board ref written; an unreadable entity with a tracking ref is carried
  without merging.
- Parity check: a deliberately broken conversion (a test seam that drops an op or alters a
  node) aborts with the old refs intact.
- An unreadable entity (newer format, damaged) in the old storage is carried and stays
  unreadable with the same verdict.
- Interrupts: stop after each step (test seam) and rerun; each ends on the board with nothing
  lost. A changed old ref before step 7 fails the transaction, and a rerun converts the
  changed storage and completes.
- Table rows: nothing to upgrade; already on the board; board beside foreign old refs refused.
- Refusal texts for both cases. Global `tasker.storage=board` with old refs: upgrade runs.
- Windows: paths in the backup name and cache namespace via `filepath`; cross-OS builds.

## Left to the builder

- Where the conversion lives (`internal/gitbug/upgrade.go` expected) and how the app and CLI
  layers call it.
- The exact wording of the summary and abort messages, within the content above.
- How many differing entities the parity abort lists (a few, then "and N more").
- How test seams for interrupts and broken conversions are injected.
- Whether the staging and tracking board commits reuse the board commit writer of
  `boardref.go` or a sibling.
