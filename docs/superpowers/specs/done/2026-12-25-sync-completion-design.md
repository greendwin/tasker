# Finishing sync: failures, TUI sync, old remotes, update hint — design

Story: t8/336bd76. Slices: g9/cfd3ac1, r8/ec81b62, g7/dce5b92, m5/5bb7bfb. Builds on
`done/2026-12-18-sync-y2-design.md`. Amends `2026-12-04-task-storage-and-sync-design.md`
§Sync: **the sync timer is dropped**, so `tasker.sync.interval` is not built; F5 is enough.

## Goals

- A sync that cannot reach or enter the remote says so in one clear line.
- The TUI shows what has not been sent and syncs on F5 without ever blocking or prompting.
- A sync never puts a board beside old git-bug tickets that this board lacks.
- A sync tells the user when a newer tasker is released.

## Non-goals

- Syncing on a timer, or at start or exit.
- Counting incoming tasks: that needs the network.
- Importing a remote's old tickets during a sync, or deleting its old refs.
- Updating tasker itself.

## Slices

Each has its own plan and can be merged alone, in this order: S1, S3, S2, S4
(S3 first of the open ones: it is small, and the TUI has a line for its error).

### S1. Failures and the unsynced count (g9)

**Two modes.** `tasker sync` may prompt, as today, with a 10-minute limit per network
command. A new `SyncOptions.NoPrompt`, used by the TUI, never prompts and has a 60-second
limit per network command. With it, git runs:

- with `GIT_TERMINAL_PROMPT=0`, and `GIT_ASKPASS` set but empty, which also switches off
  `core.askPass` and `SSH_ASKPASS` for git;
- with `GCM_INTERACTIVE=never`, so Git Credential Manager opens no window;
- with `-o BatchMode=yes` added to the ssh command the user configured, looked up as git
  does: `GIT_SSH_COMMAND`, `core.sshCommand`, `GIT_SSH`, then `ssh`. plink variants get
  `-batch`. A command that is neither by name or by `ssh.variant` may take no options and
  is left alone; `SSH_ASKPASS_REQUIRE=never` and the missing terminal keep it from asking;
- without standard input, and on Unix in its own session, so no helper can read the
  terminal the TUI draws on. Cancelling kills the whole process group.

Stored credentials, credential helpers and ssh-agent keep working.

**Clear lines.** Git's messages are already forced to English (`LC_ALL=C`). A failure whose
standard error matches a known text is reported as one line in place of git's:

| Failure | Line |
|---|---|
| host name does not resolve | `cannot reach origin: could not resolve host` |
| connection refused, no route, connect timeout | `cannot reach origin: connection refused` (or the matching reason; `could not connect` when curl does not say which) |
| the time limit passed | `cannot reach origin: timed out after 60s` |
| credentials missing or refused | `origin refused your credentials` |
| ssh host key unknown or changed | `origin's ssh host key is not trusted` |
| no such repository, or no access to it | `origin was not found, or you have no access to it` |

The line has the usual `tasker: ` prefix in the CLI. In no-prompt mode the credential and
host-key lines end with `; run tasker sync in a terminal`. Any other failure keeps git's
full text and today's `tasker: git fetch origin: exited 128`. In no-prompt mode, where
nothing shows git's text, git's last `fatal:` or `error:` line takes the place of
`exited 128`. Exit codes do not change.

In a terminal, what git and its helpers print still appears as it comes. Only lines that
match the table, and git's stock lines after them ("Please make sure you have the correct
access rights…"), are held until git exits: dropped when the failure is recognised, printed
otherwise. An unfinished line is passed on after 100 ms, so a prompt is never held back.
Since git no longer writes to the terminal directly, push gets `--progress` when standard
error is one.

**Unsynced count.** The tasks and categories whose head here differs from the board last
seen on the remote (`changedHeads(local, tracking)`); before the first sync, all of them.
No network. A task that failed to merge stays in the count until it is resolved.

`tasker sync --status [--remote <name>]` prints it and exits 0:

```
3 tasks and 1 category not sent to origin.
Nothing to send to origin.
Never synced with origin: 12 tasks not sent.
```

`-v` lists them. Remote choice and its errors are those of `tasker sync`.

### S2. TUI sync (r8)

- **F5** in normal mode starts a sync in the background, in no-prompt mode, with the default
  remote. F5 during a sync says `already syncing`. The `?` window lists the key; the hints do only while something is
  unsynced and no sync is running.
- The status bar shows `syncing with origin…`, then the summary line the CLI prints
  (`Synced with origin: received 3 tasks, sent 1 task.`) or the error on one line. Never a
  dialog. Without a remote it shows sync's own error. When something moved before the
  sync failed, both are said: `received 3 tasks, then: cannot reach origin: timed out after
  60s`. A warning of a sync that succeeded follows its summary.
- The result waits until no prompt, question, edit or move is open, then stays until a key
  is pressed at least 2 seconds after it appeared: it answers no key, so the next one must
  not wipe it unread.
- A merge that failed shows `2 tasks could not be merged; run tasker sync to see them`.
- Editing goes on during a sync. Both write the board by compare-and-swap, as two taskers do
  today, and received tasks appear through the board watcher.
- **Quitting** cancels a running sync: the screen closes first, then tasker waits for git to
  stop. Nothing more is printed unless the sync had already moved a board, or git has not
  stopped after 1 second: then `tasker: stopping the sync…`.
- The unsynced count shows as `3 unsynced`; nothing at zero, without a remote, or when no
  default remote can be chosen. It is computed in the background, at start, on every
  reload, after a write made in the TUI and after a sync; requests during a count make one
  more count.
  A sync run in another terminal that only sent tasks shows at the next of these.

Status bar, right side, first that applies: transient message, reload error, running sync,
unreadable tasks, unsynced count, repairs, update hint (S4).

### S3. Remotes with the old storage (g7)

When the fetch finds no board on the remote, and only then, sync asks once more:
`git ls-remote --refs <remote> 'refs/bugs/*'`. If this board lacks any of the ticket ids
listed, sync sends nothing and exits 1:

```
tasker: origin has 14 git-bug tickets that are not on this board, so nothing was sent.
Import them, then sync again:
  git fetch origin "+refs/bugs/*:refs/remotes/origin/bugs/*" "+refs/identities/*:refs/remotes/origin/identities/*"
  tasker upgrade --move
--move also deletes this clone's git-bug refs, after a backup; origin's are not touched.
```

- It must be `--move`: `--copy` skips tickets that were only fetched (checked by running both).
- If every id is on the board, sync goes on. A newer git-bug edit to an imported ticket is
  not noticed; the README says so.
- The quotes are double because `cmd.exe` hands single ones to git.
- A ticket imported and then deleted here before the first sync counts as missing: the board
  keeps no trace of it. Import it again and cancel it.
- Only names of the form `refs/bugs/<64 hex digits>` count.
- The TUI shows `origin has old tickets; run tasker sync to see how to import them`.
- The remote's old refs are never deleted. The README gives the `git push --delete` command
  for when the whole team has moved.

### S4. Update hint (m5)

- **When:** only as part of `tasker sync` or F5, at most one attempt a day. It starts with
  the sync and gives up after 2 seconds, so it adds at most that. Failure is silent, and
  counts as the day's attempt: the attempt is recorded before the request is sent. A sync
  that failed or was cancelled neither waits for the check nor hints.
- **What:** one HTTPS request to `https://github.com/greendwin/tasker/releases/latest`,
  redirect not followed; the version is the tag in its `Location`. GitHub leaves release
  candidates out of `latest`. Nothing about the user or the repository is sent.
- **Kept:** attempt time and version, in `tasker/update.json` in the user's cache folder,
  shared by all repositories. An unreadable file counts as none.
- **Never checks or hints:** a build of a checkout (`dev` or a pseudo-version), or with
  `git config --global tasker.updateCheck false`. The setting is read as git reads any, so
  one repository can set it too; a value that is not a boolean counts as false.
- **CLI:** after a successful sync, when standard error is a terminal and the known version
  is newer:

  ```
  tasker 0.8.0 is available (this is 0.7.1): go install github.com/greendwin/tasker/cmd/tasker@latest
  ```

  A downloaded release, told by its link-time version stamp, gets the releases page's
  address in place of the command.
- **TUI:** `0.8.0 available` at the bottom right, last in the order above. The kept version
  shows from the next start without a request. The `?` window has the
  command, on its bottom edge beside the version: `0.7.1 · 0.8.0: go install …@latest` with
  the path in full. An 80×24 window has no line left for it.

## Constraints

- Only `internal/gitbug` imports git-bug. The update check is its own package and is the
  only user of `net/http`.
- Windows: no shell; the session and process-group handling is Unix only.
- Git 2.29 stays the oldest supported version.
- Sync's order of writes, compare-and-swap rules and interrupt holds do not change.
- Tests use no outside network: local servers, local repositories and a fake ssh command.

## Testing

- S1: each table row from real git output (local HTTP server, fake ssh); an unknown failure
  keeps its text; a helper's line and an unfinished prompt pass through; no-prompt mode never
  runs an askpass program and adds BatchMode to each kind of configured ssh command; a
  cancelled sync leaves no child running; the count before the first sync, after an edit and
  after a sync.
- S2: keys work while a sync hangs; a second F5; quitting mid-sync; each result in the bar;
  the order of the right side; an edit made during a sync survives; a merge healed while the
  TUI has the board open.
- S3: tickets missing, all present, and some present; a remote with a board is not asked;
  the printed commands, run as printed, make the next sync succeed.
- S4: newer, same and older versions, a release candidate running, a checkout build, the
  setting, a slow server, a second sync the same day, a damaged file, standard error not a
  terminal.

## Documentation

Each slice updates README §Sharing the board, the command help and the changelog. S4 also
documents the request it makes and how to turn it off.
