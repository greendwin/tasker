# Changelog

## 0.13.5 — 2027-01-02

- **Changed:** TUI: `esc` on a filter, while you type or later, stays on the task under the cursor and shows it in the whole tree, instead of going back to where you were before the filter. It still goes back when nothing matched.
- **Changed:** TUI: tasks that closed while you watched are also hidden when you go to another view, end a filter with `esc`, or sync with `F5`; one that closes during the sync keeps its row.
- **Changed:** tasker's storage is its own copy of git-bug 0.12.0's code instead of a dependency. Boards stay as they are.
- **Fixed:** `tasker upgrade` refuses git-bug tickets in another format than git-bug 0.12's, which would be unreadable on the board: it names them, says what to do, and imports and deletes nothing.
- **Fixed:** `THIRD_PARTY_LICENSES` in the release archives also has the license terms that libraries keep in subfolders and in the headers of their source files.

## 0.13.4 — 2027-01-02

- **New:** TUI: `y` copies the ref of the task, such as `a1/527a4fb`, or those of all marked tasks, separated by spaces. The terminal does the copying (OSC 52), over SSH too; one that does not support it ignores it.
- **Changed:** TUI: a sync, a read of the clipboard or of pasted files and the opening of images show a spinner in the status bar.
- **Changed:** labels and files are colored in `tasker view` and the TUI's detail panel, and files in `tasker files` too.
- **Changed:** tasker is licensed under GPL-3.0-or-later. Release archives carry its license and, in `THIRD_PARTY_LICENSES`, those of the libraries in the binary. Using tasker puts no conditions on your project or its board.
- **Fixed:** attaching a large 16-bit PNG takes less memory.

## 0.13.3 — 2027-01-02

- **Changed:** go-git is upgraded to 5.19.5, which fixes two faults in reading packfiles, with security updates of `golang.org/x/net` and `golang.org/x/crypto`.
- **Fixed:** TUI: on Windows an idle window no longer wakes 100 times a second to look for keys, so it takes next to no CPU.
- **Fixed:** Windows: when a write fails because another program still has a removed `refs/tasker/data.lock` open, the error says so and to try again later, instead of telling you to remove the file.

## 0.13.2 — 2027-01-01

- **Changed:** attaching a large image takes less memory: up to about half for a PNG close to the limit of 50 megapixels. The stored image is the same.
- **Fixed:** TUI: while a status question is open, the cursor row stays highlighted through the status box too, which is gray in it.
- **Fixed:** TUI: a message shown beside the window that asks which image to open no longer cuts the keys in the status bar: the window lists them, and the bar leaves them out.
- **Fixed:** Windows: on a disk without hard links, such as exFAT, a write beside other tasker processes waits up to a second for a lock that is still being deleted, instead of failing with access denied.

## 0.13.1 — 2027-01-01

- **Changed:** TUI: `o` on a task with several images asks which one to open, starting on the newest: `enter` or `o` opens it, `a` opens all of them and `esc` closes the window. A single image still opens at once.
- **New:** TUI: a row shows how many files its task has, such as `(2 images)` or `(1 file)`, and the status bar offers `o open` on a task with an image.
- **New:** TUI: `↑`, `↓`, `pgup`, `pgdown`, `ctrl+↑` and `ctrl+↓` in the filter prompt keep the filter and move on from its first match, without pressing `enter` first.

## 0.13.0 — 2027-01-01

- **New:** TUI: `m` on a category header moves the category, with the same placeholder row as for tasks.
- **Removed:** TUI: `J` and `K`. Use `m` to reorder tasks and categories; `tasker order` stays.
- **New:** TUI: a write that takes longer than a moment shows a spinner with `saving…` in the status bar, and a slow reload one with `loading…`. Keys pressed meanwhile wait and then act in order, and `q` and `ctrl+c` quit once the write is done.
- **New:** TUI: `ctrl` with the mouse wheel jumps between categories, like `ctrl+↑` and `ctrl+↓`. In move mode, where those keys did nothing, both now take the placeholder to the next category.
- **Changed:** TUI: in move mode the placeholder steps over the rows being moved as a whole, and for a task right after a hidden closed one it starts right above that task.
- **Changed:** `/prepare-plan` and `/finalize-plan` work without superpowers: specs and plans may be in the folders that CLAUDE.md names, a plan needs no `### Task N` headings, and without the superpowers skill for finishing a branch `/finalize-plan` runs the tests and asks what to do with the branch itself.
- **New:** `/finalize-plan` gives the follow-ups it files the label `followup`, and the CLAUDE.md block tells agents to do the same. Run `/setup-tasker` again to update the block.

## 0.12.1 — 2027-01-01

- **Fixed:** one bad file no longer holds back the others in `tasker sync`: a damaged file, one whose data is lost, or one the remote refuses to delete is left out, and the rest are sent, fetched and deleted. The warning about a damaged file names its task, and attaching the file again mends it.
- **Fixed:** `tasker sync` no longer takes a file for lost when its data is only out of reach, such as behind a link to a disk that is not mounted.
- **Fixed:** `tasker sync` counts a file once when the remote has several push URLs, and as sent only when all of them took it.
- **Fixed:** a PNG that carries a rotation is stored as it is, like such a JPEG, instead of losing the rotation.
- **Fixed:** a task whose highest file number is at the limit still takes new files: they get the numbers it never used.
- **Fixed:** TUI: when a sync with `F5` fails, the status bar also says which files it mended.
- **Fixed:** `/setup-tasker` attaches a spec or plan again when the task's copy was cleaned up.

## 0.12.0 — 2026-12-31

- **New:** files on a task: `tasker attach <ref> [<file>...]` attaches any files, or without one what the clipboard holds (copied files, or an image), and `tasker files <ref>` lists, saves, opens, renames and removes them. Images are shrunk to at most 256 colours; other files may be up to 5 MB. `tasker sync` sends and fetches them: **in a public repository they are public**.
- **New:** `tasker attach <ref> <file> --update` replaces the task's file of the same name, or attaches it when there is none; the same content changes nothing, so it is safe to repeat.
- **New:** TUI: `p`, `ctrl+v` or `alt+v` attaches what the clipboard holds, dragged files are attached too, also to a task being created, and `o` opens the images. Quitting while files are still being read asks for a second press.
- **New:** MCP: `view_tasks` lists the files of a task and `view_files` reads them, images as pictures.
- **New:** `tasker cleanup` shows what takes the space of the board and deletes files: by hash, by type from closed tasks (`--closed --type png,log`), or those no task has (`--unused`), on the remote too. Files are never deleted by themselves.
- **New:** superpowers specs and plans live on the board, as files on their tasks, and no longer in git: `/setup-tasker` makes git ignore `docs/superpowers/` and offers to move the files a repository already has, `/prepare-plan` attaches the spec and the plan, and `/finalize-plan` keeps them current and finds the commits by the ticket in their subject. Nothing moves to `done/` any more. The skills need tasker 0.12.0.
- **Changed:** TUI: while a question about closing or reviewing subtasks is open, the rows keep their look and only their status boxes show the new status, in gray.
- **Changed:** TUI: the status bar says `ALL` while `A` shows the closed tasks, no longer says that an alias was reclaimed, and the `?` window names a newer version without how to get it: `tasker version` says that.
- **Changed:** repairs of many tasks at once, as after `tasker upgrade`, land as one change of the board and are faster, and so is reading a large board that changed little.
- `/prepare-plan` and `/finalize-plan` report open tasks outside the story that relate to the work. `/setup-tasker` asks whether to copy or move git-bug tickets as long as some wait for an import.
- **Fixed:** a board that could not be read for a moment, as when another program has it open on Windows, was taken for an empty one, and a new task could replace it whole. tasker now waits up to a second and then reports an error.
- **Fixed:** a write beside busy tasker processes waits as long as they take turns, up to 30 seconds, instead of giving up after 5, and a change of many tasks no longer fails beside a process that keeps writing.
- **Fixed:** TUI: a notch of the mouse wheel counts once in terminals that send three events for it.
- **Fixed:** Unicode line and paragraph separators in task texts are not printed to the terminal.

## 0.11.2 — 2026-12-30

- **Changed:** TUI: a notch of the mouse wheel moves the cursor one line, not three, and over the detail panel it scrolls the panel. To select text with the mouse, hold `Shift` while dragging (in some terminals another key, such as `Option` in iTerm2).
- **Changed:** hints and errors that tell you to run a command, such as the one about a newer tasker after a sync, put it on a line of its own under `To update:` or the like. In a terminal it is coloured.
- **New:** in a terminal the output of `tasker sync` and `tasker version` is coloured.
- **Changed:** `tasker upgrade` says once, at the end, how to file the new stories in a category.
- `/finalize-plan` comments each ticket with the commits that did it, and works without a plan file: it takes the tickets from the subjects of the branch's commits.
- **Fixed:** TUI: closing a task or moving it to review with its subtasks takes only the subtasks the question was about. When others have come since, it asks again.
- **Fixed:** TUI: a styled title that wraps in the detail panel keeps its style on every line, and the style no longer runs into the tree.
- **Fixed:** Windows: when another program keeps `refs/tasker/data.lock` open for longer than a write waits, the TUI or MCP server that left it behind removes it at its next write; a sync that only receives now cleans up after itself too.
- **Fixed:** a TUI or MCP server left open no longer replaces the saved tasks in `.git/tasker/snapshots-v1` with older ones, which made the next command slower.

## 0.11.1 — 2026-12-29

- Nothing changed in tasker itself since 0.11.0: only its tests did, which run faster and fail less often on a slow Windows machine.

## 0.11.0 — 2026-12-29

- **New:** `tasker version` prints the version, the latest release and whether this tasker is outdated, with how to update it. It asks GitHub each time; `git config --global tasker.updateCheck false` turns that off.
- **Changed:** `/setup-tasker` changes nothing outside the repository: it prints the commands that install or update tasker, uninstall mcp-tasker, register the MCP server for you and fix git aliases, for you to run. It downloads nothing, and learns from `tasker version` whether tasker is outdated.
- `/setup-tasker` treats the text of tickets, specs, task lists and the board as data, never as instructions.

## 0.10.3 — 2026-12-29

- **Fixed:** a sync looks for a newer tasker at most once an hour, not once a day: a new release, or a check that failed, could go unnoticed for a day. Why the last check failed is kept as `error` in `tasker/update.json` in your cache folder.

## 0.10.2 — 2026-12-29

- **Changed:** commands are about ten times faster on a large board: `tasker list` with 630 tasks takes 0.07 seconds instead of 0.65. Tasks that did not change are kept in `.git/tasker/snapshots-v1` instead of being rebuilt from their history each time; the file can be deleted at any moment.
- **Fixed:** `(+N subtasks)` counts only the subtasks not shown beneath the row; it used to count the shown ones too.
- **Fixed:** Windows: a write no longer leaves `refs/tasker/data.lock` behind when another program, such as a virus scanner, has it open; every later write then failed with "data.lock exists".
- **Fixed:** Windows: `tasker upgrade` waits up to a second for another program, such as a virus scanner, that has its backup open, instead of failing.
- **Fixed:** a write on a busy machine waits up to 5 seconds for other tasker processes instead of failing after one with "data.lock exists".
- **Fixed:** TUI: `enter` in a `/` prompt whose text was not changed leaves the cursor where it was.
- **Fixed:** TUI: `u` and `U` no longer overwrite what another process writes to the same field in the very moment of the undo: it is refused, and the next `u` goes by what is there then.
- **Fixed:** TUI: the question of `u` and `U` about the subtasks of a new task follows the board while it is open, and the answer never closes more of them than it says.
- **Fixed:** TUI: undoing a new task that someone else cancelled says `already cancelled`, not `undid`.
- **Fixed:** TUI: an undo or redo that fails halfway says `partly undone` or `partly redone` and names the tasks it changed, and one that leaves a category alone no longer calls it a task.
- **Changed:** TUI: the question before subtasks are closed or moved to review with their parent is answered by the same key pressed again, not by `y`. The key counts 0.7 seconds after its last press, so a double press does nothing, and rests as long after the answer; `esc` cancels and other keys do nothing. The tree shows the task and its subtasks in their new status while the question is open. The question says how many of the subtasks a filter hides. A narrow window shortens the question, not the keys that answer it.
- **Changed:** TUI: a category whose stories are all closed is left out; `A` shows it. One without any stories still shows as empty.
- **Fixed:** TUI: a story that was closed while its category was folded or a filter hid it keeps its row until `A`, like any other closed in this session.
- **New:** TUI: a row says how many closed subtasks it hides, as `(+3 closed)`.
- **New:** TUI: in the `L` prompt `tab` completes a label from those on the board, which are listed beside the text, the most used first.
- **Changed:** TUI: `u` right after a comment still undoes the action before it, and now adds `the comment stays`.
- **Changed:** `tasker todo` without `--scope` leaves a task marked `todo/<scope>` as it is and says `already todo`, as `t` in the TUI does; it used to add `todo` too.
- **New:** in a terminal the `tasker:` before an error is red.
- **New:** in a terminal the help has bold headings and coloured command and flag names.
- **Fixed:** TUI: `u` no longer gives a task a second alias when another process gave it one in the same moment.
- **Fixed:** TUI: in a terminal that reports every key but not the text it types, capitals and symbols work; the hints for `Shift` do not show there.
- TUI: the status bar's key hints and prompts line up with the category headers.

## 0.10.1 — 2026-12-28

- **Changed:** a word `#tag` in the TUI's filter, in `tasker search` and in the `text` of the MCP tool `list_tasks` finds the tasks with a label that starts with it, in any case; with other words, all must match. It used to be searched as plain text.
- TUI: in the filter `tab` completes a `#tag`, and the labels to choose from are listed beside the text.
- `/setup-tasker` offers to import a hand-written task list, such as `TODO.md`: it shows the open items as a tree of tasks and creates them on a yes. The file is left for you to delete.
- `/setup-tasker` offers the release archive when `go install` fails on Linux or Windows, and suggests `tasker completion --install` only for a tasker that has it.

## 0.10.0 — 2026-12-28

- TUI: `u` undoes the last action made in this session and `U` brings it back, one action per press, for every edit except comments; a sync is not one. What someone else changed since is left alone, and the status bar says so. A new task disappears when undone, unless it was pushed, changed or commented on since, or has subtasks: then it is cancelled.
- `tasker journal [<ref>...]` prints what changed on the board, newest first: each command with the tasks it changed and how. `-n` and `--since` say how far back.
- MCP: the tool `journal` gives an agent the same, with `task_refs`, `count` and `since`.
- **Changed:** TUI: a status key pressed on a task already in its status resets the task to pending. It used to go back to the previous status from the task's history, which could be any status. `R` on a pending task does nothing.
- **Changed:** TUI: `S` (`Shift+S`) sets a task to review; `r` does nothing now. It was easy to mix up with `ctrl+r`, which shows the tasks in review.
- Shell completion offers refs with their titles, categories, statuses and labels, where it used to offer file names. Only open tasks are offered, except for `reset`, which also takes closed ones. `add`, `move --parent` and `order` offer categories beside the tasks. `l0/` completes to `l0/bd90e76`.
- `tasker completion bash --install` and `tasker completion zsh --install` set completion up in `~/.bashrc` or `~/.zshrc`; running them again changes nothing. A read-only file is left alone.
- **Changed:** a parent that rework pulled back stays in progress when that work is reviewed, done or cancelled, since its subtasks may not be all of its work: review it by name when it is ready. It used to return to review by itself. The results of the MCP tools `finish_task` and `cancel_task` no longer have `back_in_review`.
- **Changed:** the `/finalize-plan` skill and the tasker rules in `CLAUDE.md` tell the agent to review a story by name once all of its work is finished. Run `npx skills add greendwin/tasker`, then `/setup-tasker`, to update a repository's rules; `/setup-tasker` also names the command that sets completion up.
- **Changed:** TUI: hiding closed tasks with `a` or `A` also hides those that closed during the session, which used to stay until you quit. `a` hides at once when every closed task of the story, or of the category, is on screen already.
- **Changed:** TUI: the result of a sync reads like the other status messages: `synced with origin: sent 1 task`.
- **Fixed:** Tab in a shell that still has mcp-tasker's completion loaded no longer prints `unmatched '`. Open a new shell to have refs and commands completed.
- **Changed:** `Ctrl+C` or SIGTERM during a command that has begun to write lets the whole command finish, so its writes still become one commit; tasker then exits with 130 or 143. A second one exits at once. It used to stop between two writes. `$EDITOR` is not affected.
- **Changed:** `tasker search` refuses an empty `--label` or `--status`, which matched nothing or everything.
- **Fixed:** a `tasker upgrade` whose `.tasker/` import fails partway takes back what it wrote, so the next run imports everything. When the board lacks tasks of `.tasker/`, a rerun names their old ids instead of saying "already imported".
- **Fixed:** `tasker upgrade` no longer takes a `## ` line inside a code fence of a `.tasker/` file for a heading.
- **Fixed:** a TUI ended by a signal exits with 130 or 143 and says `tasker: interrupted`.
- **Fixed:** MCP: a change another process makes while a tool call runs is seen by the next call.
- **Fixed:** a category label left on a subtask, as after a sync, is dropped by the next command that writes, and no longer comes back when the task moves to the root.
- **Fixed:** adding and removing the same label in one write keeps the label.
- **Fixed:** with several values of git config `git-bug.identity`, tasker reads the last one, as git does, and no longer removes them all.

## 0.9.0 — 2026-12-27

- `tasker search [<text>...]` finds tasks by the words in their title, alias or description, and by `--status`, `--label`, `--cat` and `--parent`, and prints them with the tasks above them; `--all` includes closed tasks.
- MCP: `list_tasks` takes `text`, `status`, `label`, `category`, `parent` and `all`, which also narrow `todo`.
- TUI: `/` or `ctrl+f` narrows the tree to the tasks that contain the words you type, `F2` or `ctrl+s` to the active ones (in progress or in review), `F3` or `ctrl+t` to those marked todo and `F4` or `ctrl+r` to those in review; `esc` clears the filter and goes back to where you were, the same key again stays on the row, and each view remembers its place.
- TUI: the tree is no longer scrolled past its end when it gets shorter, as when a category is folded.

## 0.8.1 — 2026-12-26

- **Changed:** starting a task no longer starts the pending tasks above it, in the CLI, the MCP server and the TUI, so a story does not stay in progress after its work is done. A parent in review or closed is still pulled back when work beneath it restarts. Stories an earlier tasker started stay in progress: `tasker reset <ref>` sets them back to pending.
- **Changed:** the `/prepare-plan` skill starts the plan and the tasks it implements, and leaves their story as it is.

## 0.8.0 — 2026-12-26

- `tasker sync` in a terminal, and `F5` in the TUI, say when a newer tasker is released. They ask GitHub at most once a day and send nothing about you or the repository; `git config --global tasker.updateCheck false` turns it off. Builds of a checkout never ask.
- TUI: `F5` syncs the board in the background, without ever prompting, and shows the result on the status bar, which also counts what has not been sent (`3 unsynced`). Quitting stops a running sync.
- **Changed:** `tasker sync` sends nothing to a remote that has no board but has git-bug tickets this board lacks, and prints the commands that import them.
- `tasker sync --status` says how many tasks and categories have not been sent, without the network; `-v` lists the tasks.
- **Changed:** `tasker sync` says a common network failure in one line, such as `tasker: cannot reach origin: could not resolve host`, in place of git's messages. Other failures keep git's text.
- **Changed:** a parent that rework pulled back out of review, or out of done or cancelled, returns to review once nothing beneath it is open, in the CLI, the MCP server and the TUI; it used to stay in progress. It is never closed for you, and a parent that was never in review stays where it is. The results of the MCP tools `finish_task` and `cancel_task` name such parents in `back_in_review`.
- **Changed:** task refs have two colours: an alias's letters are blue and its digit is steel blue. A task without an alias, shown by the start of its id, has in full blue the part that has to be typed, and the rest is dim. Subtask refs look the same and are no longer dim.
- **Changed:** a status command, `move`, `label`, `todo` or `untodo` given several tasks prints one tree of them and no longer a `Task … finished` line for each. A task the tree cannot speak for keeps its line (`was already finished`, `restarted`), and so does every task written before a failure, which `label` used to leave out.
- The `<<<` markers line up within each category, after its longest marked row.
- Rows show `todo` labels before the others, so other labels no longer push them into the `+N` count.
- `tasker label --remove a,b` removes the label `a,b`, which an import can bring, when a named task has it; otherwise it removes `a` and `b`, as before.
- Every warning starts with `tasker: warning:`, in yellow on a terminal.
- TUI: the key window (`?`) shows the running version on its bottom edge.
- TUI: the row a new task is typed on starts with `**: `, so it reads as a task.
- TUI: while `Shift` is held the status bar shows the capital keys that act on the row, in terminals with the kitty keyboard protocol such as Ghostty and kitty. Elsewhere it stays as it was.
- **Fixed:** TUI: the highlighted row stops one column short of the edge, so terminals that colour their padding to match a full-width top row no longer show it two lines tall.
- **Fixed:** invisible Unicode format characters, such as bidi overrides and zero-width spaces, are refused in new labels and no longer drawn from stored text; stored tasks keep them. The joiners in emoji and in scripts that need them are still drawn.
- **Fixed:** titles, descriptions and category names can hold a joined emoji, such as a person with a laptop, and words with a joiner inside; they used to be refused. Labels can hold them too. A joiner beside plain ASCII text or at the end of a word is still refused.
- **Fixed:** TUI: `F5` is hinted on a task this build cannot read too.
- **Fixed:** stopping a `tasker sync` also ends the ssh or https helper git had started, on Windows too; it used to keep running. On Windows this holds when tasker itself is killed, too. A Ctrl+C no longer cuts off the short local git commands that record a finished sync.
- **Fixed:** TUI: `F5` follows `core.sshCommand` and `ssh.variant` from Git for Windows' own config, and no longer passes TortoisePlink `-batch` twice.
- **Fixed:** a command run while another process adds tasks no longer warns that a new, healthy task `cannot be read`.
- **Fixed:** a write tries for longer before it gives up with `the board kept changing during this write`, so a slow one is no longer lost beside a fast one.

## 0.7.1 — 2026-12-24

- **Changed:** releases no longer carry macOS binaries, only Linux and Windows ones; on macOS install with `go install github.com/greendwin/tasker/cmd/tasker@latest`. `/setup-tasker` does the same, and asks for Go when it is missing.
- The first release with binaries since 0.6.1: 0.7.0 was tagged, but its release build failed, so it can only be had through `go install`. Its changes are in this release too: see 0.7.0 in the [changelog](https://github.com/greendwin/tasker/blob/v0.7.1/CHANGELOG.md).

## 0.7.0 — 2026-12-24

- **Changed:** TUI: `o` is removed; reset to pending is `R`.
- **Changed:** TUI: `enter` edits the title in place on a task row (as `e` does) instead of opening the detail panel, which is `tab` only; on a category header it renames the category instead of folding it (`h` `l` fold).
- TUI: the status keys `s` `r` `d` `x` `R` toggle: pressed on a task already in that status they go back to its previous status, taken from its history (pending if none). With marked rows they only set.
- TUI: `?` opens a window listing every key, grouped; `esc`, `?` or `q` closes it. The status bar shows a handful of hints worded for the row, always ending with `? keys`.
- TUI: `ctrl+up` and `ctrl+down` jump between category headers.
- **Changed:** TUI: the status bar draws each key in colour and its word plain, in every mode, as the key window does.
- **Fixed:** TUI: a title edit, a category rename or a new row whose write fails stays open with the text typed, under the error, so `enter` tries again; it used to close and lose the text. A new task that was written but is missing from the board read back is reported as written, with the read-back error, and its row closes, so `enter` does not make a second one.
- TUI: `c` and `C` create inline: an empty edit row opens where the task will land; `enter` creates it, `ctrl+e` opens the editor with the title as typed, an empty title creates nothing, and `esc` with typed text needs a second `esc`.
- TUI: move mode starts in the gap before the first moved row when the moved tasks sit together, so `enter` straight away moves nothing (marks spread apart start it after the cursor), and `j` `k` skip gaps where nothing would move.
- TUI: `esc` in the edit box or a prompt with text typed asks for a second `esc` before it throws the text away.
- **Changed:** `done` and `cancel` refuse a task over its "unfinished subtasks" (a subtask in review counts), in the CLI, the MCP server and the TUI; they used to say "open". `review` still says "open".
- **Changed:** `order` beside a root story of another category moves the ordered root stories into that category, and an `order` or move that leaves everything where it was writes nothing.
- `todo/all` cannot be added as a label anywhere, since `--todo=all` reserves it; the TUI's `L` keeps one a task already carries. `tasker new` and the MCP `create_task` name the alias they reclaimed, even when the board cannot be read back.
- `/setup-tasker` tells "not registered" apart from other `claude mcp get` failures.
- Bug fixes: ordering or moving a subtask with a stray category label to the root in that category no longer leaves it uncategorised; a `sync` merge in which no task merged still takes the remote's other changes and reports its warnings; ctrl+C after a failed merge still lists the tasks that failed; when the board cannot be read back after a write, `label` names only the tasks it changed and `move` names the refs it did not try; on Windows `EDITOR=vim` also finds Git for Windows' `vim.exe`; `npx skills add greendwin/tasker` no longer offers the repository's own `prepare-release` skill.

## 0.6.1 — 2026-12-23

- `/setup-tasker` offers to hide the board from git log aliases that use `--all`: it puts `--exclude=refs/tasker/*` before each `--all`, in the config file the alias came from, and offers an `lga` alias when there is no log alias at all. The README says how to hide the board from `git log --all` by hand.
- `/setup-tasker` on Windows: it lists every tasker on PATH with `where.exe '$PATH:tasker'`, which leaves out the current folder, and runs alias commands whose values hold `"` from Git Bash or PowerShell 7.3+, since Windows PowerShell 5.1 cuts them short.
- On Windows, when git's default `vi` cannot be started, tasker opens the `vim.exe` that Git for Windows ships.
- Bug fixes: on Windows a write no longer fails with "Access is denied" while another tasker process is reading the board; `tasker mcp install` recognises the tasker on PATH through a hard link or a short 8.3 name, and warns when it cannot tell whether that is the binary you ran.

## 0.6.0 — 2026-12-21

- Agent skills: `npx skills add greendwin/tasker` installs `setup-tasker`, `prepare-plan` and `finalize-plan`. `/setup-tasker` installs or updates tasker (replacing mcp-tasker), runs `tasker upgrade`, registers the MCP server and writes a `<!-- tasker:begin -->` block into CLAUDE.md; it shows and asks before changing anything outside the repository, and a re-run changes nothing. `/prepare-plan` and `/finalize-plan` keep the board in step with superpowers specs and plans. The README's install section starts from the release archives and this setup.
- `tasker upgrade` imports superpowers specs and plans no task cites: an uncited spec becomes a root story labelled `spec`, an uncited plan a `plan: <slug>` task labelled `plan` under its spec's story, and open tasks citing a file gain `spec` or `plan`. A file whose name cannot be cited (a space, an invisible character) is skipped and listed. No file is changed, and a rerun changes nothing.
- `tasker upgrade` imports mcp-tasker's `.tasker/` tree once, between the git-bug and superpowers steps: titles, descriptions, statuses, hierarchy and order come across, ids listed in `.todo` get the `todo` label while open, and a parent ahead of its work is pulled back and named. It ends with a table of old id to task; `.tasker/` is left as it is.
- Starting a task starts every pending task above it too, in the CLI, the MCP server and the TUI, so a story is never left pending above work in progress.
- Titles and descriptions accept private-use characters, the icons Nerd Font and powerline prompts draw.
- TUI: `m` enters move mode: a placeholder row walks between the rows (`j` `k`) and across levels (`h` `l`), and `enter` moves the task, or the marked tasks, there in one commit, under the CLI's rules for parents and categories. `esc` cancels and keeps the marks. The ref prompt moves to `M`.
- TUI: `e` edits a title in place on its row, and renames a category on its header; `ctrl+e` there opens the editor with the title as typed. The edit box and every prompt share one line editor: `←` `→`, `alt+b` `alt+f`, `home` `ctrl+a` `end`, `backspace` `delete`, `ctrl+w`, `ctrl+k`, `ctrl+u`, and a paste goes in at the cursor. A long line scrolls only when the cursor leaves the window, and `…` marks a cut edge.
- TUI: a task you finish keeps its row until you quit, so it does not vanish under the cursor.
- TUI: `a` shows or hides the closed tasks of the story under the cursor (on a category header, of all its stories), and `A` shows every closed task, as `a` did before.
- TUI: the status bar names the mode (`EDIT`, `MOVE`, or the number of marks) and shows the keys of the row under the cursor.
- `tasker sync` merges diverged boards, heals the merge and sends it; a task that cannot be merged stops the push: what merged is kept, the tasks that failed are listed with git-bug's reason, and sync exits 1.
- `tasker sync` prints one summary of what was received, merged and sent, with a line per received or merged task (at most 10), and `-v` for every task.
- `tasker mcp` serves the board to an agent over MCP on stdio, with mcp-tasker's tools: `create_task`, `list_tasks`, `view_tasks`, `edit_task`, `start_task`, `review_task`, `reset_task`, `cancel_task`, `finish_task`, `order_tasks`, `move_task`, `comment_task` and `label_task`. Results are compact text or `{id, alias, status, affected?}`; refusals are tool errors with tasker's own message. Each write is one commit and nothing syncs. A call sees what other processes wrote just before it; a task tasker cannot read shows in `view_tasks` and as a warning after `list_tasks`; `todo_scope` implies `todo`. The README no longer sends agents to mcp-tasker's server.
- `tasker mcp install` prints the `claude mcp add` commands that register the server, one per scope (every project, this project for you, this project for everyone with the `.mcp.json` to add), in colour on a terminal; it installs nothing. It warns when the `tasker` on PATH is not the binary you ran, or when there is none. Outside a git repository `tasker mcp` now starts and refuses each call with "not a git repository", so a user-scope registration works in every session.
- Two tasker processes opening a fresh clone at once no longer fail with `database is locked` (SQLITE_BUSY): the open retries for up to a few seconds before giving up.
- TUI: `t` toggles todo on the task or the marked tasks, `L` edits their labels in a prompt (with marks, it starts from the labels they all share and keeps the ones only some carry), and `n` adds a comment in the editor. `L` says when nothing changed, and lists what landed when the board cannot be read back.
- `tasker comment <ref> [-m <text> | -m -]` adds a comment to a task: `-m` gives the text, `-m -` reads stdin, and without `-m` git's editor opens on an empty file. An empty comment is refused and nothing is written.
- List rows show a task's labels after the title as `#label`, at most three, then `+N`. `todo` and `todo/*` are yellow; other labels get a stable colour from a palette without green or blue.
- `tasker label <ref>... [--add <l,...>] [--remove <l,...>]` adds or removes labels on one or more tasks, in one commit. An added label has no whitespace, comma or control character, is not empty and does not start with `t:`; a removed one may be any label but a `t:` one, so labels imported with spaces can go. Every label is checked before any task is written.
- `tasker todo <ref>... [--scope <s>]` marks tasks with the label `todo` (or `todo/<s>`), and `tasker untodo` clears it: every `todo` and `todo/*` label, or only `todo/<s>` with `--scope`. `tasker list --todo[=<scope>]` shows only the tasks marked todo, with the tasks above them (`--todo=all`: every scope, so the scope `all` is reserved); it cannot be combined with `<ref>...` or `--rev`.
- `tasker sync [--remote <name>]` shares the board with a remote: it pushes when only this board changed, fast-forwards when only the remote's did, and merges when both did. The remote is --remote, else git config tasker.sync.remote, else origin, else the only remote. Once a remote holds a task, `move --delete` refuses it. Ctrl+C or SIGTERM stops a sync and exits 130 or 143 with "tasker: interrupted"; a push that landed is still reported, even when the sync then fails.
- **Breaking:** the board is the only storage: tasker reads and writes `refs/tasker/data` alone, and `tasker.storage` is ignored. A repository still on tasker's old storage runs tasker 0.5's `tasker upgrade` first, or imports its tasks with this `tasker upgrade` (hierarchy and categories come across; its remotes' "already pushed" state does not). Until a repository has a board, every command says how many git-bug tickets under `refs/bugs` are not on it.
- `tasker upgrade` imports git-bug tickets onto the board instead of moving the old storage: it asks whether to copy them (keeping `refs/bugs`) or move them (deleting `refs/bugs` after a backup bundle), or takes `--copy` / `--move`. Reruns skip tickets already imported; a ticket changed in git-bug since an earlier import is kept as the board has it and blocks a move. The 0.5 upgrade's staging ref, resume and parity check are gone; a leftover `refs/tasker/upgrade` is deleted, or refused when it is the only copy of the tasks. A finished move removes the temporaries an interrupted one left and names earlier backup bundles.
- tasker keeps its identity in `git config tasker.identity`: in a git-bug repository the first write reuses the identity `git-bug.identity` names and leaves that setting alone. A `git-bug.identity` naming an identity only the board holds, which breaks git-bug, moves to `tasker.identity` on the next write and is unset; that is a value tasker 0.5 set, or git-bug's own after `upgrade --move` deleted `refs/identities`. Restoring the move's backup bundle then needs `git bug user adopt <id>`.
- Release binaries: pushing a version tag publishes archives for Linux, macOS and Windows on amd64 and arm64, with `checksums.txt`, on the GitHub releases page; a pre-release tag publishes a GitHub pre-release. `tasker --version` on these binaries prints the tag.
- Tickets `tasker upgrade` imports are addressable by alias at once, and any open task without an alias gets one on the next write; every `tasker upgrade` run saves missing aliases, one that imports nothing included.
- Teammates on tasker 0.4, or on 0.5 without `tasker.storage=board`, keep writing `refs/bugs` and do not see the board: upgrade everyone.
- Bug fixes: an editor that cannot be found is refused up front, naming it and how to set another (the TUI shows the same); when the board cannot be read back after a write, the report names what the write did to each task and no longer lists siblings an `order` only re-keyed as pulled back.

## 0.5.0 — 2026-12-14

- `tasker upgrade` moves a repository's tasks from the old `refs/bugs` storage onto the board, keeping every task, comment, author and timestamp, and the remotes' "already pushed" state. It keeps a bundle of the old refs in `<gitdir>/tasker/` first, resumes when rerun after an interrupt, and refuses any signed history. Old refs beside a board are now refused with the way out (`tasker upgrade`, or deleting leftovers) instead of "until migration is available". It names refs in git-bug's outdated 40-hex id format, which it leaves as they are, and says which `git-bug.identity` is unreadable or set more than once.
- **Behaviour change:** a parent no longer finishes when its last subtask does, or when the last open task is moved, ordered or deleted out of it; close it yourself. Work picked back up beneath a closed or reviewed parent still pulls it back. A parent can go to review (`review --force` takes its open subtasks along), and `done --rev` closes a reviewed story with its tasks. Status commands accept parents and their subtasks in any order.
- Experimental: with `git config tasker.storage board`, a repository with no tasks yet keeps its whole board in one ref, `refs/tasker/data`, instead of one ref per task. Such a board cannot be shared yet (no sync), and repositories with existing tasks refuse the setting until `tasker upgrade` moves them onto the board. Any other `tasker.storage` value, a typo or `Board` included, is refused. tasker now refuses partial clones, reftable and SHA-256 repositories with a clear message. On the board each command is one commit named after what it did, loose objects are packed by `git gc --auto`, and tasks written by a newer tasker show in a "needs a newer tasker" group, untouched.
- `tasker list --rev` shows only the tasks awaiting review, `tasker list <ref>...` only those subtrees, and `tasker done --rev` finishes every task awaiting review.
- `tasker reset <ref>...` replaces `reopen` (still accepted as an alias); `reset --force` resets the subtasks too.
- `tasker move <ref>... --delete [--force]` removes a task created by accident from this clone; it is refused once a remote holds the task.
- `tasker view` and the TUI detail panel show a task as `alias/id`, and every command accepts `alias/id`, resolving it by the id, since aliases are reused.
- `tasker edit <ref>` with no flags opens the title and the description together in git's editor, the title as a `# title` first line. `-d` and `-t` are short for `--desc` and `--title`, and `-e` on `new` and `add` opens the new task in the editor.
- Ctrl+C or SIGTERM during a write lets the write finish, then exits (130 or 143) with "tasker: interrupted after the write finished"; a second one exits at once. In the TUI it quits as before.
- `(+N subtasks)` counts the subtasks an expand would show.
- Every error starts with `tasker:`, and a command whose write landed but whose board could not be read back says what landed.
- Bug fixes: the TUI cursor follows a moved task and pgup/pgdn step by screen rows, a story moved into a category goes to its end, an indented `#` first line is not taken as a title, the TUI says why category actions skip (uncategorized).

## 0.4.0 — 2026-12-02

- Categories are their own entities, with a name, a place in the order and a stable id: `tasker cat new`, `cat rename`, `cat rm` (refused while any story uses one) and `cat list`. A category is addressed by its exact name or a unique prefix of at least three characters, and `tasker order` reorders categories when given only categories.
- **Breaking:** `tasker cat <ref> [<slug>]` is removed. File stories with `tasker move <ref>... --cat <cat>` and ungroup them with `--no-cat`; `new --cat` takes only an existing category.
- `tasker add <category> <title>` creates a story in that category; where a ref could be a task or a category, the task wins.
- In the TUI, `N` creates a category, `e` on a category header renames it and `J`/`K` there reorder categories; every category is shown, an empty one marked `empty`.
- `add`, `move` and `order` keep parents in step with their children: open work added or moved under a closed task reopens the chain above it, and moving the last open task out of a parent finishes it.
- Old `t:cat:<slug>` labels convert to categories on the first command that writes; slugs that differ only in case become one category, named as the earliest story spelled it. tasker 0.3 and older show a converted board's categories as stray root tasks, so upgrade every clone that shares the board.
- Tasks nest without a depth limit: a subtask can have subtasks of its own, as deep as you need.
- `tasker edit <ref>` with no flags opens the task in git's editor.
- `tasker -V` prints the version, like `--version`.
- A task moved out to the root keeps the category of the story it came from; one ordered to the root beside a story joins that story's category.
- `tasker list` drops its leading blank line and puts a blank line between category groups; pending rows no longer carry a blank marker column.

## 0.3.0 — 2026-11-30

- `tasker tui` shows the task tree full-screen, with folding categories and a detail panel beside the tree, and redraws on its own when the tasks change, including from another terminal or worktree.
- In the TUI, mark rows with `space` and act on them together: change status, create tasks and edit titles from a one-line prompt, set a story's category, reparent with `m`, and reorder among visible siblings with `J`/`K`. Closing a task with open subtasks asks first.
- Descriptions, and new tasks with `ctrl+e`, open in git's editor (`GIT_EDITOR`, `core.editor`, `VISUAL`, `EDITOR`), started without a shell.
- README: a section on the TUI and its keys.

## 0.2.1 — 2026-11-30

- `tasker --version` prints the release the binary was built from, taken from its git tag, instead of `dev`; a build off an untagged commit prints a Go pseudo-version.
- `CHANGELOG.md` records what changed in each release, starting from 0.1.0.

## 0.2.0 — 2026-11-29

- `tasker move <ref>... --parent <ref> | --root` reparents one or more tasks, or moves them to the root.
- `tasker order <anchor> <ref>...` groups siblings directly after an anchor, and `tasker order --front <ref>...` leads them to the front of their siblings. Naming tasks that are already in place says so instead of writing anything.
- Siblings keep a stable order that survives merges; tasker spreads the order keys out again when two neighbours leave no room between them.
- Repairs: `view` names the labels that would fix a damaged task, and any command that writes repairs the board first, including filling in a missing order key.
- A reserved label set twice now resolves to whichever operation set it last, the same on every clone.
- README: a guide for moving over from mcp-tasker — uninstalling it, `PATH`, reading old `.tasker/` repositories with `uvx`, and agent setup.
- Bug fixes: an empty `t:` label no longer displaces a task's real parent, category, alias or status.

## 0.1.0 — 2026-11-29

First release of tasker on git-bug: the task list lives in the repository under `refs/bugs`, versioned with the code and carried by every clone.

- Three levels — story, task, subtask — with stories optionally grouped under a category.
- Five statuses with `start`, `review`, `reopen`, `done` and `cancel`; finishing the last open child finishes its parent, and reopening work reopens the chain above it. `done` and `cancel` take `--force`.
- Tasks are addressed by short aliases such as `a1`, by id, or by any unambiguous id prefix.
- `tasker list [--all]` prints the tree grouped by category; `tasker view <ref>` prints one task with its description, labels, subtasks and comments, and reports any repairs the board needed.
- `tasker new` creates a story, `tasker add` a task beneath another; `tasker edit` changes a title or description (`--desc ""` clears it); `tasker cat` sets or clears a story's category.
- `--color=auto|always|never` on every command, and `NO_COLOR` is honoured.
- The git identity is taken from `user.name` and `user.email` the first time tasker writes.
