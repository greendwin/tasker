# tasker

tasker keeps a project's task list inside the project's own git repository.
A task is stored in the format of [git-bug](https://github.com/git-bug/git-bug),
from whose code tasker's storage comes, so the list is versioned with the code,
travels with a clone, and needs no server and no account.

## Installing

With Go:

```
go install github.com/greendwin/tasker/cmd/tasker@latest
```

On macOS this is the only way: releases have no macOS binary.

On Linux and Windows without Go, download a release binary from the
[releases page](https://github.com/greendwin/tasker/releases): the archive
`tasker_<version>_<os>_<arch>.tar.gz` (`.zip` on Windows) for `linux` or
`windows` on `amd64` or `arm64`, and the release's `checksums.txt`. Check the archive
before you unpack it:

```
sha256sum -c --ignore-missing checksums.txt          # Linux
(Get-FileHash tasker_<version>_windows_amd64.zip).Hash   # Windows: compare with its line in checksums.txt
```

Put `tasker` in `~/.local/bin`, or `tasker.exe` in `%LOCALAPPDATA%\Programs\tasker`, and
make sure that folder is on your `PATH`. No `sudo` is needed.

### Shell completion

```
tasker completion bash --install
tasker completion zsh --install
```

Run the one for your shell, then open a new shell. Tab then completes commands and flags,
the refs of open tasks with their titles, categories, statuses and labels. After `reset` it
offers closed tasks as well.

The command adds a block between `# >>> tasker completion >>>` and
`# <<< tasker completion <<<` to `~/.bashrc` or `~/.zshrc`, and changes nothing else.
Running it again changes nothing; to undo it, delete the block.

- bash needs the `bash-completion` package. On macOS install a newer bash too (the stock
  3.2 is too old), and since a login bash reads `~/.bash_profile` there, have that file
  source `~/.bashrc`.
- zsh: a `ZDOTDIR` is followed only when it is exported.
- fish and PowerShell: `tasker completion fish --help` and
  `tasker completion powershell --help` say how to load the script.

### Setting up a repository

```
npx skills add greendwin/tasker
```

installs three agent skills: `setup-tasker`, `prepare-plan` and `finalize-plan`. Then
run `/setup-tasker` in Claude Code, in the repository. It checks that tasker is there
and current, runs `tasker upgrade`, makes git ignore `docs/superpowers/`, and writes a
`<!-- tasker:begin -->` block into CLAUDE.md that tells agents how this repository uses
the board. It changes nothing outside the repository: it prints the commands that
install or update tasker, register the MCP server and keep the board's commits out of
your `git log --all` aliases, for you to run. Re-running it changes nothing. It needs
tasker 0.12.0 or later.

Superpowers specs and plans belong on the board, as files on their tasks. When the repository
has some, it shows which file goes to which task and, on a yes, attaches them, checks each
against its copy on the board and takes them out of git. After a `tasker sync` they are on the
remote, as public as the repository.

When the repository keeps its tasks in a hand-written list, such as a `TODO.md`, it shows the
open items as a tree of tasks and creates them on a yes. The file stays as it is: delete it
once you have looked at the board. A rule in CLAUDE.md that sends agents to the file is
replaced too, if you agree. A re-run offers only the items that are not on the board yet.

`/prepare-plan` makes the board match a spec and its implementation plan
before the plan runs: the story, a subtask per piece of work, links from the plan's task
headings, and the planned tasks in progress. It attaches the spec to the story and the
plan to its task: the board holds them, and `docs/superpowers/` is git-ignored. Both skills
work with [superpowers](https://github.com/obra/superpowers) out of the box and do not need it:
name your own folders for specs and plans in CLAUDE.md.
`/finalize-plan` hands executed work over for review: it sets the tickets, the plan task
and a finished story to review, files follow-ups with the label
`followup`, and checks that the spec and plan on
the tickets are current. The CLAUDE.md block tells agents to run the first after writing
a plan and the second before finishing a branch, and to `tasker review` each ticket as
its commit lands.

tasker is a single binary and takes no configuration. It reads `user.name` and
`user.email` out of git config the first time it writes, and remembers the
identity it made from them in `git config tasker.identity`. In a git-bug
repository it reuses the identity `git-bug.identity` names instead, and leaves
that setting alone unless `tasker upgrade --move` deleted that identity.

What changed in each release is in [CHANGELOG.md](CHANGELOG.md).

## MCP server

`tasker mcp` serves the board to an agent over MCP on stdio, with the tools of
[mcp-tasker](https://github.com/greendwin/mcp-tasker). `tasker mcp install` prints the
commands that register it with Claude Code, one per scope, and installs nothing:
every project (recommended), this project for you alone, or this project for everyone
through its `.mcp.json`. Run the one you want:

```
claude mcp add --scope user tasker -- tasker mcp
```

The commands name `tasker` as found on PATH
(`go install github.com/greendwin/tasker/cmd/tasker@latest`); `install` warns when that
is not the binary you ran, when there is none, or when it cannot tell.

The server works on the repository it is started in, searching the folder and its
parents, so a user-scope registration serves whichever project the session is in.
Outside a git repository it still starts, and refuses each call with "not a git
repository". The `.mcp.json` by hand:

```json
{
  "mcpServers": {
    "tasker": {
      "command": "tasker",
      "args": ["mcp"]
    }
  }
}
```

Every ref accepts what the CLI does: an alias, an id, an id prefix or `alias/id`.

| Tool | Parameters | Result |
|---|---|---|
| `create_task` | `title`, `parent?`, `description?`, `category?` | mutation |
| `list_tasks` | `todo?` (bool), `todo_scope?`, `text?`, `status?[]`, `label?[]`, `category?`, `parent?`, `all?` (bool) | text |
| `view_tasks` | `task_refs[]` | text, with a `## Files` section for a task that has files |
| `view_files` | `task_ref`, `numbers?[]` | each file after a text line with its number and name: an image as image content, a UTF-8 text as text (64 KB in all, then cut), any other file as its size and the `tasker files <ref> <number> --save` command |
| `journal` | `task_refs?[]`, `count?`, `since?` | text, as `tasker journal` prints it, with the ref on every task's line |
| `edit_task` | `task_ref`, `title?`, `description?` | mutation |
| `start_task` | `task_ref` | mutation |
| `review_task`, `reset_task`, `cancel_task`, `finish_task` | `task_ref`, `force?` | mutation |
| `order_tasks` | `task_refs[]` (anchor first) | text: one compact line per task, in order |
| `move_task` | `task_ref`, `parent?`, `category?` | mutation |
| `comment_task` | `task_ref`, `body` | mutation |
| `label_task` | `task_ref`, `add?[]`, `remove?[]` | mutation |

A mutation is JSON `{id, alias, status, affected?, reclaimed?}`: the task's permanent id, its alias,
its status (`pending`, `in-progress`, `in-review`, `done` or `cancelled`) and, as
`alias/id`, every other task whose status the call changed; `reclaimed` is the closed task a new one
took its alias from. A refused call is a tool
error carrying tasker's own message. Text results list tasks as
`<sign> <alias>/<id>  <title>`, with ` (...)` after the title of a task that has a
description. The signs are `.` pending, `~` in-progress, `?` in-review, `x` done and `-`
cancelled. `finish_task` sets done, as `tasker done` does. Each write call is one commit (a write
that must repair the board first also makes a separate heal commit), and the server
never syncs.

## Coming from mcp-tasker

This tool replaces [mcp-tasker](https://github.com/greendwin/mcp-tasker), and both
install a command named `tasker`. Whichever comes first on your `PATH` hides the
other, so keep only this one.

`/setup-tasker` (see [Setting up a repository](#setting-up-a-repository)) does the move:
it spots mcp-tasker, prints the commands that uninstall it and install tasker, waits until
you have run them, runs [`tasker upgrade`](#tasker-upgrade), which brings over git-bug
tickets and superpowers specs and plans no task cites yet, and prints the commands that
replace mcp-tasker's MCP registration.

By hand: uninstall mcp-tasker with the one of these that matches how you installed it:

```
uv tool uninstall mcp-tasker
pipx uninstall mcp-tasker
pip uninstall mcp-tasker
```

Then install tasker as above and put its folder on `PATH`: `~/.local/bin`
(`%LOCALAPPDATA%\Programs\tasker` on Windows) for a release archive; for `go install`,
Go's bin directory, `$(go env GOPATH)/bin` (`%USERPROFILE%\go\bin` on Windows), or `GOBIN`
if you have set it. `command -v tasker` (`where.exe tasker` on Windows) tells you which
`tasker` runs; a shell that was already open may remember the old one until you run
`hash -r` or open a new one.

### Repositories that still have `.tasker/`

`tasker upgrade` imports mcp-tasker's `.tasker/` files onto the board, once: each old
task becomes a task with its title, description (minus the `## Subtasks` list), status,
parent and order, and a hidden `t:from:<old id>` label. Open tasks get aliases; closed
tasks get none and show as a short id. Stories under `archive/` arrive closed. Ids in
`.todo` get the `todo` label while open.

It prints a table of each old id and the task it became. Keep a copy: old ids such as
`s01t02` are not refs, `tasker view s01t02` does not find anything, and the table is how
you map them to the ids in old commits. `.tasker/` is left as it is. Once you have
checked the result, delete it in a commit of its own.

### Agents

`tasker mcp` is now tasker's own MCP server, with mcp-tasker's tools (see
[MCP server](#mcp-server)). If you registered mcp-tasker's server, remove that entry
first, since the name is already taken, then register this one:

```
claude mcp remove tasker
claude mcp add tasker -- tasker mcp
```

Remove it in the scope you added it to (`--scope user` or `--scope project`);
`tasker mcp install` prints the add for each scope.

### tasker upgrade

`tasker upgrade` imports a repository's git-bug tickets, under `refs/bugs/`,
onto the board, the single ref `refs/tasker/data`, with every identity under
`refs/identities/`. Each ticket keeps its comments, labels, authors and
timestamps, and becomes a story (one tasker wrote keeps its parent and
category). The import is one board commit.

It asks whether to copy or move:

- **copy** (`--copy`) leaves `refs/bugs` and `refs/identities` as they are, for
  git-bug to go on using. Tickets only fetched from a remote, never merged into
  `refs/bugs`, are counted but not imported: run `git bug pull`, then
  `tasker upgrade` again.
- **move** (`--move`) first merges each remote's fetched tickets into the local
  ones, as `git bug pull` would, imports, writes a bundle of the git-bug refs to
  `<gitdir>/tasker/backup-<date>.bundle`, and then deletes `refs/bugs`,
  `refs/identities` and their remote-tracking refs. A finished move removes the
  half-written backup files an interrupted one left, and names any earlier bundle.

Off a terminal it does not ask: run it with `--copy` or `--move`. It refuses
signed history, with nothing imported or deleted. In the same way it refuses
tickets in another format than git-bug 0.12's, and names them: older ones
[git-bug-migration](https://github.com/git-bug/git-bug-migration) can convert
(back up the repository first), newer ones may need a newer tasker.

Until a repository has a board, every command that reads it ends by saying how
many git-bug tickets are not on it, so they are not mistaken for lost.

Run it again at any time: tickets already on the board are skipped by id, so a
ticket you deleted from the board after a copy comes back. A ticket changed in
git-bug since an earlier import is kept as the board has it, and is listed; a
move then deletes nothing, so those edits are not lost. In a repository with
nothing to import it prints `No git-bug tickets to import.` Every run ends by saving
the aliases of the imported open tickets; when that fails (no git identity, an
interrupt), the import has landed and running `tasker upgrade` again saves them. Refs in git-bug's
outdated 40-hex id format are left as they are, and every run names them.

Then it imports superpowers specs and plans: the files in
`docs/superpowers/specs/` and `docs/superpowers/plans/` (not their `done/`
folders) that no task cites. A task cites a file when a `Spec:` or `Plan:` line
of its description names it; only the file name counts, so a path or a `§`
section after it makes no difference, and a closed task cites too. An uncited
spec becomes a root story titled from its `# ` heading (minus ` — design`), with
the label `spec` and the description `Spec: <file>`. An uncited plan becomes a
task `plan: <slug>` with the label `plan` and the description `Plan: <file>`,
under the story that holds its spec: an open story citing it, or one made for
it from the spec (a finished story is never reopened), or from the plan's
heading when it names no spec. Open tasks that cite a file gain `spec` (stories)
or `plan`. A file whose name has a space or an invisible character cannot be
cited, so it is skipped and the report lists it. New stories get no category,
and the report says how to file them. No file is changed, and a second run
changes nothing. This is the third step of every `tasker upgrade`, it asks
nothing, and its writes are one board commit.

Between the git-bug and superpowers steps, `tasker upgrade` imports mcp-tasker's `.tasker/`
tree, when there is one: one task per old task, with its title, description, status, parent
and order, and a `t:from:<old id>` label. Open tasks get aliases and closed ones none;
stories under `archive/` arrive closed. A task recorded ahead of its subtasks (done,
cancelled or in-review above less advanced work) is pulled back to in-progress or
in-review, since a task is never ahead of its children, and upgrade says which. Ids listed
in `.todo` get the `todo` label when open. It ends with a table of old id to task and,
since imported stories get no category, the command to file them. A malformed tree writes
nothing and every problem is listed with its file path. `.tasker/` is not changed, and a
rerun writes nothing and prints the table again. Its writes are one board commit,
`tasker: upgrade .tasker`; an import that fails partway takes back what it wrote. A rerun
names the old ids the board has no task for, such as those a killed import left out.

## Where the tasks live

In the repository you run it from, on the board: the single ref
`refs/tasker/data`, which holds every task. It is ordinary git data: it is
committed and versioned with the code, and `tasker sync` shares it with a remote
(see [Sharing the board](#sharing-the-board)). tasker finds the repository the
way git does, so it works from a subdirectory and from a linked worktree.

Each tasker write is a commit on that ref, so `git log --all` (and `gitk --all`,
`tig --all`) lists them next to your history. To leave them out, put
`--exclude=refs/tasker/*` right before `--all`: `git log '--exclude=refs/tasker/*' --all`.
`/setup-tasker` prints the commands that do that to your git aliases.

Everything tasker needs beyond a title and a description it stores in labels
under the prefix `t:`:

| label | what it holds |
| --- | --- |
| `t:alias:` | the short ref a task is addressed by |
| `t:ord:` | where it sits among its siblings |
| `t:parent:` | the task it belongs to |
| `t:status:` | pending, in progress, in review, done or cancelled |
| `t:kind:` | what a bug is: `t:kind:category` marks a category, which is a bug of its own |
| `t:cat:<category id>` | the category a story is grouped under, by the id of the category's bug |
| `t:file:` | a file on the task: `t:file:<number>:<hash>:<bytes>:<added, unix time>:<kind>:<name>`; `<kind>` is `png-300x200` for an image, `-` for any other file |
| `t:cleaned:` | `t:cleaned:<hash>:<added>:<when>`, both unix times: the file with that content, added at `<added>`, was cleaned up; its `t:file:` record stays |

The whole `t:` prefix is reserved. Those labels are never shown to you, and
category names are plain display text, so a name never becomes a label.

The files themselves are not on the board: each is a git blob held by its own ref,
`refs/tasker/files/<hash>`, which points at the blob and not at a commit, so `git log --all`
never lists it and a plain `git clone` does not fetch it. See [Files](#files).

## Sharing the board

`tasker sync [--remote <name>]` shares the board with one remote:

- when only this board changed since the two last matched, it pushes;
- when only the remote's changed, it fast-forwards this board;
- when both changed, it merges them task by task with git-bug's merge, heals the
  merged board (a done story over work that was reopened on the other side is
  pulled back, as every writing command does) and sends the merge.

It then prints one summary, and a line for each task it received or merged:

```
Synced with origin: received 3 tasks, merged 2 tasks, sent 5 tasks.
  received  b4/1a2b3c4  Fix the login page
  merged    d2/9a8b7c6  Sync: merge diverged boards
```

At most 10 task lines are printed, then `… and N more`; `-v` (`--verbose`)
lists every task, the sent ones too. When the boards are identical it prints
`Up to date with origin.`, and when only something other than a task or a
category moved, `Synced with origin: board changes only.`

When a task cannot be merged (its history on one side is damaged), sync sends
nothing. What did merge is kept on this board, and
sync lists the tasks that failed, with git-bug's reason, and exits 1. Fix or
remove those tasks on one side and sync again; a task this tasker cannot read
needs a newer tasker on this side. The next sync merges only what is left.

**A file synced to a public repository is public, and removing it does not take it
back.** Sync also sends the files that tasks name, fetches those missing here, and deletes
those that were cleaned up (see [Files](#files)). A file removed before it was ever synced
is not sent.

A remote that has no board yet may still hold tickets of git-bug, or of tasker
0.5 or older. When this board lacks any of them, sync sends nothing and exits 1:

```
tasker: origin has 14 git-bug tickets that are not on this board, so nothing was sent.

To import them:
    git fetch origin "+refs/bugs/*:refs/remotes/origin/bugs/*" "+refs/identities/*:refs/remotes/origin/identities/*"
    tasker upgrade --move

Then sync again. --move also deletes this clone's git-bug refs, after a backup; origin's are not touched.
```

It has to be `--move`, since `--copy` skips tickets that were only fetched. Sync
compares ids only: an edit made with git-bug to a ticket already imported is not
noticed, and a ticket imported and then deleted here counts as missing, so
import it again and cancel it. Once the remote has a board, sync no longer
looks. Sync never deletes the remote's old refs; when the whole team has moved,
this does, in a POSIX shell such as Git Bash:

```
git push origin --delete $(git ls-remote --refs origin "refs/bugs/*" "refs/identities/*" | cut -f2)
```

The remote is `--remote`, else `git config tasker.sync.remote`, else `origin`
when it exists, else the only remote; with several and none of those, sync
fails naming them. Sync needs git 2.29 or newer (`--no-write-fetch-head`).

`tasker sync --status` says what has not been sent, such as `3 tasks and 1
category not sent to origin.`, and `-v` lists the tasks. It compares the board
with what the last sync saw and does not contact the remote.

In the TUI, `F5` syncs with the default remote in the background. It never asks
for anything: stored credentials, credential helpers and ssh-agent work, and
where git would prompt, the status bar says to run `tasker sync` in a terminal.
There one git command may take 60 seconds. You can go on working meanwhile, and
the result stays on the status bar until you press a key. Quitting stops a
running sync. The bar also counts what has not been sent, as `3 unsynced`.

A sync, from the TUI or from the command in a terminal, also looks for a newer
tasker, at most once an hour for all your repositories. It sends one HTTPS request
to `https://github.com/greendwin/tasker/releases/latest`, with nothing about you
or the repository in it, and gives up silently after 2 seconds. When a newer
version is out, sync ends with:

```
tasker 0.8.0 is available (this is 0.7.1)

To update:
    go install github.com/greendwin/tasker/cmd/tasker@latest
```

A tasker from a release archive names the releases page there instead of `go install`.

The TUI says `0.8.0 available` at the bottom right and on the bottom edge of the
`?` window. The answer, or why there was none, is kept in `tasker/update.json` in
your cache folder. A tasker built from a checkout never asks. `tasker version`
asks at once, whenever the last check was, and says how to update. To turn the
check off:

```
git config --global tasker.updateCheck false
```

Plain `git push` and `git fetch` never carry the board: only sync moves it. On
the remote it is `refs/tasker/data`; sync keeps what it last saw of it in the
tracking board `refs/tasker/remotes/<remote>/data`, which nothing else writes.
Once a remote holds a task, `tasker move --delete` refuses it, so cancel it
instead.

Common failures are one line, naming the remote:

```
tasker: cannot reach origin: could not resolve host
tasker: origin refused your credentials
tasker: origin's ssh host key is not trusted
tasker: origin was not found, or you have no access to it
```

For any other failure git's own messages are shown, then the command that failed
and its exit code. One git command may take 10 minutes; after that sync
says `cannot reach origin: timed out after 10m`.

Ctrl+C or SIGTERM stops a sync, ending the git command it is waiting on and the
ssh it started, and exits (130 or 143) with `tasker: interrupted`; a sync whose
push already landed first prints its `Sent ...` line. A signal that comes while
sync records what it sent lets that finish: the sync then reports what it did
and exits with `tasker: interrupted after the sync finished`.

## Files

Attach any file to a task: a screenshot, a log, a spec, for whoever works on it,
a person or an agent. **A file synced to a public repository is public, and
removing it does not take it back.** Anyone who fetched it keeps it; look before
you sync. `tasker cleanup --unused` deletes a removed file from the remote, but
not from copies already made.

```
tasker attach d9                          # the clipboard: copied files, or else an image
tasker attach d9 shot.png crash.log       # files, in one step: all or none
tasker attach d9 shot.png --name overlap  # one file, under another name
tasker files d9                           # list them
tasker files d9 2 --save ~/tmp            # save, to a folder or (one file) a file name
tasker files d9 2 --open                  # open an image in the system's viewer
tasker files d9 2 --rename login          # or --remove
tasker attach d9 new.png --replace 2      # same number, same name
tasker attach d9 spec.md --update         # replace the file of that name, or attach it
```

`tasker view` and the TUI's detail panel list them as `Files:`. Numbers are
never reused on a task, even after a removal. In the TUI: `ctrl+v`, or `alt+v`
where the terminal keeps `ctrl+v` for its own paste (Windows Terminal does), or
`p`, attaches the clipboard, `o` opens the images, and dragging files onto the
terminal attaches them. See [the TUI](#the-tui).

- An image is a PNG, JPEG or GIF, told by its content. A PNG or JPEG is stored
  as a PNG with at most 256 colours, at its own pixel size, unless that is no
  smaller, and what is stored may be at most 1 MB. A GIF, an animated PNG, an
  image that carries a rotation, and anything given with `--original` are stored
  as the file is. An image that cannot be read is stored as a file.
- Any other regular file is stored as it is, at most 5 MB, an empty one too. A
  folder, a device or a pipe is refused.
- A file keeps the name it has, cleaned of folders, control characters and a
  leading dot (`.env.example` becomes `env.example`); `--name` and `--rename`
  give another, and a file that is not an image keeps its ending. Without a name
  it is `<alias>-<id>-<number>` and the image's ending, or `.bin`.
- `--name` and `--replace` need exactly one file. `--replace <n>` puts the file
  in place of number `<n>`, which keeps its number and name; the same content
  and name changes nothing.
- `--update` puts a file in place of the task's file with the same name, which
  keeps its number, or attaches it when there is none; run it again after every
  change. The name is the one stored, after cleaning, `--name` and an image's
  ending; the same content changes nothing. When several files have the name it
  refuses: choose with `--replace`. It needs exactly one file, not the
  clipboard, and does not go with `--replace`.
- `--save` writes to the current folder, or to the folder or file name given
  (a leading `~` is your home folder), and refuses to overwrite without
  `--force`. A saved file is never executable.
  `--open` opens images only; for any other file it says
  `not an image; use --save` and exits 1.
- The clipboard is read with PowerShell on Windows and WSL, `osascript` on
  macOS, and `wl-paste` or `xclip` on Linux. Files copied in a file manager
  (Explorer, Finder, a Linux file manager) are attached, else the image; text is
  not. Over SSH it is the remote machine's clipboard: give the files to
  `tasker attach` there. Files copied, pasted or dragged together may take 100
  MB in all. So far this is tried on Windows through WSL only: if it fails on a
  macOS or Linux desktop, use `tasker attach <ref> <file>`.
- `tasker sync` sends the files that tasks name, and fetches those missing here,
  whatever the status of the task. Nothing deletes a file by itself, not even
  after a task is done. Removing a file takes it off the task only; it stays
  here and on the remote until `tasker cleanup --unused`. A file removed,
  replaced or undone before it was ever synced never leaves this machine.

## Cleaning up

`tasker cleanup` shows what takes the space and changes nothing:

```
Board history   0.1 MB   cannot be freed
Files           0.2 MB   4 files

  type     files     size   on closed tasks
  png          2   0.2 MB   -
  log          1   0.1 MB   -
  example      1   0.1 MB   -

On no task   1 file, 0.1 MB   tasker cleanup --unused (on this machine)

Largest
  cbee17b  raw.png      144 KB  l3/af9e2c1  open
  df042c1  overlap.png    9 KB  l3/af9e2c1  open
```

With a remote, the report adds `(on this machine)`. A cleanup of files on tasks
ends with `To delete them on the remote too: tasker sync`; `--unused` prints no
such line, as it deletes on the remote itself. When the hashes given name files
of both kinds, the line is
`To delete the files of tasks on the remote too: tasker sync`. Sizes are what
git takes on disk, compressed. The type is the ending of the name, `none`
without one. The ten largest files are listed, with the hash to give to the
commands below.

| command | what it cleans up |
| --- | --- |
| `tasker cleanup <hash>...` | these files, on every task that names them, open ones too; 4 characters of a hash are enough; a file that no task has goes as with `--unused` |
| `tasker cleanup --closed [<n>d] --type png,log` | files of these types that only closed tasks have; with `<n>d`, only tasks closed and files attached more than `<n>` days ago; `--type all` is every type |
| `tasker cleanup --unused [--type png,log]` | files that no task has: removed from a task, or of a deleted one |

It lists the files with their size and tasks, then asks; only `y` or `yes` goes
on. `--yes` does not ask, and without a terminal and without `--yes` it lists
and refuses. It cannot be undone, and nothing is cleaned up by itself.

```
$ tasker cleanup --closed --type log
  c654b98  old.log  1 KB  l3/af9e2c1

1 file, 0.1 MB
This cannot be undone.
Clean up? [y/N] y
Cleaned up 1 file, 0.1 MB
git gives the space back at a later git gc.

To delete them on the remote too:
    tasker sync
```

- The task keeps the record, with its number and name, and shows
  `cleaned up <date>`.
- Under `--closed`, a file also on an open task stays, and so does one that is
  under a name of another type on some task; so do all files while the board has
  a task this tasker cannot read: it might name them. The command says what
  stayed and why.
- Files on tasks, by hash or with `--closed`, are freed on the remote at the
  next `tasker sync`, and in other clones at theirs.
- `--unused`, and a hash of a file that no task has, need the board on the
  remote to be the same as here (run `tasker sync` first), and delete the files
  there at once, and here. Another clone keeps its copy until it runs
  `tasker cleanup --unused` too. A file that no commit of the board ever named
  stays on the remote, and is listed.
- git gives the space back at a later `git gc`; a host does it on its own
  schedule. The board's own history cannot be freed.

## Nesting

A story, a task beneath it, a subtask beneath that, and as many levels below
as the work needs. Only a story carries a category; everything below one is grouped by
the story it belongs to, and a task moved out to the root takes that story's
category with it.

## Categories

A category is a stored entity with a name, a place in the order and a stable id,
not just a tag on a story. It is made explicitly with `tasker cat new`; a
mistyped name on `new --cat` is refused rather than creating one. A category
keeps its place when it is reordered and survives being empty, and it goes away
only through `tasker cat rm`, which refuses while any story, open or closed,
still uses it. Ordering a root story next to an anchor in another category moves
it into the anchor's category.

Wherever a command takes a category, it resolves by exact name or by a unique
prefix of at least three characters. Where a ref could be either a task or a
category (`add`, `move --parent`, `order`), the task wins. `tasker list` hides a
category with no visible stories unless `--all` is given; the TUI hides only one
whose stories are all closed, until `A`, and marks one without stories `empty`.

### Upgrading to first-class categories

Older boards kept the category as a slug label, `t:cat:<slug>`. Those convert on
the first command that writes: each slug becomes a category (an existing
category with the same name is reused, and slugs that differ only in case
become one) and its stories are repointed. No action
is needed, but upgrade every clone: tasker 0.3 and earlier shows the category
bugs as stray root tasks, and `tasker cat <ref> [<slug>]` is gone, replaced by
the commands below.

## Five statuses

| marker | status |
| --- | --- |
| `[ ]` | pending |
| `[~]` | in progress |
| `[~] **review**` | in review |
| `[x]` | done |
| `[x]` | cancelled, which also dims the whole row |

Labels show after the title as `#label`, at most three, then `+N`; `todo`
labels come first.

With colour on, a task's ref is blue with a steel blue digit (`k9`: `k` blue, `9`
steel blue), and a hash after it is dim. A task without an alias is shown by the
start of its id, and the part that is not dim is how much of it has to be typed.

`tasker list` hides closed tasks and prints pending ones with no marker;
`tasker list --all` shows both.

tasker never closes a parent or moves it into review for you: close it, or review it,
yourself. Starting a task starts that task alone: a pending parent stays pending above
work in progress until you start it. A task is never further along than its work, so
closing or reviewing a task with open work beneath it is refused unless `--force` is
given, which carries that work along. Work picked back up beneath a closed or reviewed
parent pulls it back, only as far as needed: to review when the work went to review,
otherwise to in progress. `add`, and moving or ordering open work under such a parent,
pull it back the same way. It stays there when that work is finished, since the subtasks
may not be all of the parent's work: review it again when it is ready. A whole story can
be reviewed, and `done --rev` then closes it with its tasks. Refs can be given in any
order, parents and subtasks mixed.

## Refs

A task is addressed by its alias: a letter and a digit, like `j4`. There are
260 of those, and when they are all in use a new task takes the alias of the
oldest closed task that holds one — closed work is work you no longer address.
A task that has lost its alias is addressed by the first seven characters of
its id, which is also what every command accepts, along with any unambiguous
prefix of one. Only when no closed task holds a short alias does tasker move
into the three-character space, `aa1` to `zz0`, for 7020 in all.

Because aliases are reused, they are for typing and for talking about a task
now. `view` shows a task as `alias/id`, like `j4/3f9a2c1`, and that is the
form to write anywhere meant to last: a commit message, a task description, a
spec. Every command accepts it and resolves it by the id alone, so it still
finds the right task after the alias has moved on to another one.

## A session

```
$ tasker cat new backend
Category backend created

$ tasker new "Build authentication" --cat backend
Task o7 created

backend                                                  1 story
  o7: Build authentication                               <<<

$ tasker add o7 "Implement JWT tokens"
Task p7 added

backend                                                  1 story
  o7: Build authentication
    p7: Implement JWT tokens                             <<<

$ tasker add p7 "RS256 signing"
Task o2 added

backend                                                  1 story
  o7: Build authentication
    p7: Implement JWT tokens
      o2: RS256 signing                                  <<<

$ tasker add p7 "Key rotation"
Task k5 added

backend                                                  1 story
  o7: Build authentication
    p7: Implement JWT tokens
      o2: RS256 signing
      k5: Key rotation                                   <<<

$ tasker start o2
Task o2 started

backend                                                  1 story
  o7: Build authentication
    p7: Implement JWT tokens
      o2: [~] RS256 signing                              <<<
      k5: Key rotation

$ tasker done o2
Task o2 finished

backend                                                  1 story
  o7: Build authentication
    p7: Implement JWT tokens
      o2: [x] RS256 signing                              <<<
      k5: Key rotation

$ tasker done p7
Task p7 has unfinished subtasks
Finish its unfinished subtasks first, or use --force

Unfinished subtasks:
  k5: [ ] Key rotation

$ tasker edit p7 --desc "Tokens expire after an hour."
Task p7 updated

backend                                                  1 story
  o7: Build authentication
    p7: Implement JWT tokens                             (+1 subtask) <<<

$ tasker view p7
p7/98ae9b2: [ ] Implement JWT tokens

Tokens expire after an hour.

Subtasks:
  o2: [x] RS256 signing
  k5: Key rotation
```

Every command that writes says what it did in one headline, and then prints the
part of the tree it touched, with `<<<` against the rows it changed. Given
several tasks, `label`, `move`, `todo` and the status commands leave the
headlines to the tree, except for a task it cannot speak for, such as one that
`was already finished`. `(+N subtasks)` says how many more subtasks expanding the
row would show.

## Commands

| command | what it does |
| --- | --- |
| `tasker list [<ref>...] [--all] [--rev] [--todo[=<scope>\|all]]` | print the tree, grouped by category; `--all` also shows closed tasks and empty categories; `<ref>...` shows only those tasks' subtrees; `--rev` only the tasks awaiting review, with the tasks above them; `--todo` (or `--todo=all`) only the tasks marked todo in any scope (`--todo=<scope>`: only `todo/<scope>`), with the tasks above them, and with `--all` the closed ones still marked; give only one of the three |
| `tasker search [<text>...] [--status <s,...>] [--label <l>]... [--cat <cat>] [--parent <ref>] [--all]` | print the open tasks that match, with the tasks above them; every word of `<text>` must be in the title, the alias or the description, in any case, and a word `'#tag'` must start one of the labels; `'!word'` and `'!#tag'` leave out the tasks that have it; `--status` means any of those given, `--label` (exact, repeatable) all of them, `--parent` every level below; `--all` or a closed `--status` brings closed tasks in |
| `tasker view <ref>` | print one task with its description, labels, files, subtasks and comments |
| `tasker attach <ref> [<file>...] [--name <name>] [--original] [--replace <n>] [--update]` | attach files to a task, or what the clipboard holds without a file; several files go in one step; `--name` and `--replace` need one file; `--replace` puts it in place of file `<n>`; `--update` puts one file in place of the one with its name, or attaches it (see [Files](#files)) |
| `tasker files <ref> [<n>...] [--save [<path>] [--force] \| --open \| --rename <name> \| --remove]` | list the files of a task; `--save` writes them to a folder (the current one by default) or, for one file, to a file name, and refuses to overwrite without `--force`; `--open` shows the images in the viewer; `--rename` and `--remove` need numbers |
| `tasker cleanup [<hash>... \| --closed [<n>d] --type <t> \| --unused [--type <t>]] [--yes]` | alone, show what takes the space; else list files, ask, and delete them (see [Cleaning up](#cleaning-up)) |
| `tasker journal [<ref>...] [-n <count>] [--since <date\|age>]` | print what changed on the board, newest first, each command with the tasks it changed; the last 20, or all since a date (`2026-12-20`) or an age (`30m`, `12h`, `3d`, `2w`); `<ref>...` only the commands that touched those tasks or anything below them, and also shows what `tasker upgrade` imported for them |
| `tasker new <title> [--cat <cat>] [-d/--desc <text>] [-e]` | create a story, in an existing category; `-e` then opens it in git's editor |
| `tasker add <parent> <title> [-d/--desc <text>] [-e]` | create a task beneath another; if `<parent>` is a category (and no task), a story in it; `-e` then opens it in git's editor |
| `tasker edit <ref> [-t/--title <text>] [-d/--desc <text>]` | change a title or a description; `--desc ""` clears it, and with neither flag the task opens in git's editor as `# title`, a blank line, then the description (deleting the `# ` line keeps the title) |
| `tasker label <ref>... [--add <l,...>] [--remove <l,...>]` | add or remove labels; an added label is not empty, has no whitespace, comma or control character and does not start with `t:`; removal accepts any label except `t:` ones, and takes `a,b` as one label when a named task has it |
| `tasker comment <ref> [-m <text> \| -m -]` | add a comment; without `-m` git's editor opens, `-m -` reads stdin |
| `tasker todo \| untodo <ref>... [--scope <s>]` | mark tasks `todo`, or `todo/<s>`; without `--scope` a task with any todo label is left as it is; `untodo` removes every todo label, or only `todo/<s>`; the scope `all` is reserved |
| `tasker cat new <name>` | create a category, ordered last |
| `tasker cat rename <cat> <name>` | rename a category |
| `tasker cat rm <cat>` | delete a category; refused while any story uses it |
| `tasker cat list` | print the categories in order with their story counts |
| `tasker move <ref>... --parent <ref> \| --root \| --cat <cat> \| --no-cat \| --delete [--force]` | reparent one or more tasks, or make them root stories in a category or in none; `--parent` also takes a category. `--delete` removes a task created by accident from this clone (`--force` takes its subtasks too); it is refused once a remote holds the task — cancel it instead — and is CLI only |
| `tasker order <anchor> <ref>... \| --front <ref>...` | group siblings directly after an anchor, or lead them to the front; given only categories, it orders the categories; a root story ordered next to an anchor in another category moves into that category |
| `tasker start \| review \| reset \| done \| cancel <ref>...` | move tasks between statuses; `reopen` is an alias of `reset`, `reset --force` resets the subtasks too, and `done --rev` finishes every task awaiting review (refs then optional); `done`, `review` and `cancel` refuse a task with unfinished subtasks (open ones, for `review`) unless `--force` carries them along |
| `tasker sync [--remote <name>] [-v]` | send, receive and merge the board with one remote (see [Sharing the board](#sharing-the-board)) |
| `tasker sync --status [--remote <name>] [-v]` | say what has not been sent, without the network |
| `tasker tui` | work on the tree full-screen, refreshing as the tasks change |
| `tasker upgrade [--copy\|--move]` | import git-bug tickets, mcp-tasker's `.tasker/`, and superpowers specs and plans onto the board (see [tasker upgrade](#tasker-upgrade)) |
| `tasker version` | print the version, the latest release and, for an outdated tasker, how to update it; asks GitHub each time, unless [the check is off](#sharing-the-board) |
| `tasker completion bash\|zsh [--install]` | set shell completion up; without `--install`, print the script (see [Shell completion](#shell-completion)) |

`done`, `review` and `cancel` take `--force`. Every command takes `--color=auto|always|never`,
and `NO_COLOR` in the environment turns colour off whatever the terminal is.
`tasker --version` (or `-V`) prints the release the binary was built from and sends nothing.

## The TUI

`tasker tui` shows the same tree full-screen and lets you work on it: mark
rows, change status, create, edit, move and reorder tasks, with the same
rules as the commands. It redraws on its own within a couple of seconds when
the tasks change, including when an agent runs `tasker done` in another
terminal or worktree.

A key that changes tasks acts on the marked rows, or on the task under the
cursor when nothing is marked. Marks are dropped for rows that leave the view,
and `esc` clears them (a filter first, when one is on). Closing a task that has unfinished subtasks, or
reviewing one that has open subtasks, asks first, unless those subtasks are
marked too.

Press `?` for a window that lists every key, grouped the way these tables are,
with related keys such as `k j` sharing a line; `esc`, `?` or `q` closes it, and
`ctrl+c` quits. The window's bottom edge carries tasker's version, and how to
get a newer one once a sync has found it. The
status bar shows only a handful of hints, worded for the row under the cursor,
and always ends with `? keys`. While `Shift` is held it shows what the capital
keys do there instead, in terminals with the kitty keyboard protocol (Ghostty and
kitty, for example); in other terminals the bar does not change.

Moving around:

| keys | what they do |
| --- | --- |
| `↑` `k` / `↓` `j` | move the cursor a line |
| `ctrl+↑` / `ctrl+↓` | jump to the previous / next category header |
| `home` `g` / `end` `G` | jump to the first or last line |
| `pgup` / `pgdown` | move a screenful |
| `←` `h` / `→` `l` | fold or unfold the category under the cursor |

Status. Each key sets its status; pressed on a task already in that status, it
resets the task to pending. With marked rows the keys only set.

When a key would also move unfinished subtasks, the status bar asks, and the tree
shows the new status of them and the task as a dimmed box: nothing has changed
yet. Press the same key again to go
ahead, or `esc` to cancel. The key answers 0.7 seconds after its last press, so
a double press by accident changes nothing; after the answer it rests as long
before it acts again, unless you press another key in between.

| keys | what they do |
| --- | --- |
| `s` `S` `d` `x` | start / review / done / cancel, or reset to pending |
| `R` | reset to pending |

Editing:

| keys | what they do |
| --- | --- |
| `enter` `e` | edit the title in place; on a category header, rename the category (refused on `(uncategorized)`, which is not a category; `ctrl+e` in the box opens the editor) |
| `E` | edit the title and description (the editor) |
| `c` / `C` | new task / new subtask: an empty row, `**: ` and an edit box, opens where the task will land; `enter` creates it, `ctrl+e` opens the editor with the title as typed |
| `N` | new category |
| `u` / `U` | undo / redo the last action made in this TUI |

Labels and comments:

| keys | what they do |
| --- | --- |
| `t` | toggle todo on the task, or on the marked tasks |
| `L` | edit labels (a prompt; with marks, the labels they all share); `tab` and `shift+tab` complete a label from those on the board |
| `n` | add a comment (the editor) |
| `ctrl+v` `alt+v` `p` | attach the clipboard (copied files, else an image) to the task under the cursor, marks ignored; `alt+v` is for terminals that keep `ctrl+v` for themselves, such as Windows Terminal |
| `o` | open the image of the task under the cursor in the system's viewer. Of several a window asks which one, starting on the newest: `enter` or `o` opens it, `a` opens all and `esc` closes the window. It opens no other file, and the bar says how many it did not and names `tasker files <ref> --save` |

Marking and moving:

| keys | what they do |
| --- | --- |
| `y` | copy the task's ref, such as `a1/527a4fb`; with marks, the refs of all marked tasks, separated by spaces, and clear the marks. The terminal does the copying (OSC 52), over SSH too; one that does not support it, such as macOS Terminal, or tmux without `set-clipboard on`, ignores it without a word |
| `space` | mark or unmark the task, then move down a line |
| `shift+↓` `J` / `shift+↑` `K` | mark the task, then move a line; started on a marked task, unmark each one instead; the opposite key takes the last step back, until you press any other key |
| `esc` | clear the filter; without one, clear the marks |
| `#` | set the category of the story (empty ungroups it) |
| `m` | move mode: place the task, or the marked tasks, with a placeholder row; on a category header without marks, the category |
| `M` | move under a parent named by ref (empty makes it a story) |

View:

| keys | what they do |
| --- | --- |
| `/` `ctrl+f` | show only the tasks that contain the words typed in their title, alias or description, or have the label of a `#tag`; `!` before a word leaves those tasks out |
| `F2` `ctrl+s` | show only the active tasks: in progress or in review; the same key again shows all |
| `F3` `ctrl+t` / `F4` `ctrl+r` | the same for the tasks marked todo / in review |
| `tab` | show or hide the detail panel |
| `ctrl+u` / `ctrl+d` | scroll the detail panel |
| `a` | show the closed tasks of the story under the cursor, or hide them when all are on screen; on a category header, of every story in it |
| `A` | show every closed task, like `list --all`, or hide them all |
| `F5` | sync the board with the default remote (see [Sharing the board](#sharing-the-board)) |
| `?` | list every key |
| `q` `ctrl+c` | quit; while the clipboard or a paste is still read, the first press only says so |

The mouse wheel moves the cursor a line at a time, or in move mode the
placeholder; over the detail panel it scrolls the panel. With `ctrl` held it
jumps between categories like `ctrl+↑` / `ctrl+↓`, wherever the pointer is;
some terminals keep `ctrl` with the wheel for their zoom. With `shift` held it
marks or unmarks rows like `shift+↑` / `shift+↓`, in terminals that pass it on: many keep
`shift` with the mouse for themselves. Clicks do nothing. To
select text with the mouse, hold `Shift` while dragging (in some terminals
another key, such as `Option` in iTerm2).

`(+3 closed)` after a title counts the closed subtasks a row hides, and
`(2 images)` or `(1 file)` the files of the task that were not cleaned up.

A category whose stories are all closed is left out, with its header; `A` brings
it back, and so does a new open story in it. A category without stories stays.

A task that closes while you watch keeps its row until you hide closed tasks
with `a` or `A`, go to another view, or end a filter with `esc`. A sync with
`F5` hides, once it is done, those that were closed when it started. What `a`
or `A` shows stays.

An empty title creates nothing, and the status bar says so.

`u` undoes the actions made in this TUI session, one per press, and `U` brings them back until you make a new action. Only this session's own actions count, and every kind that writes to the board is covered except comments, which stay (`u` says so when it passes one), and a sync, which is not undone. What someone else changed since is left alone, and the status bar says so. A new task disappears when undone, unless it was pushed, changed or commented on since, or has subtasks: then it is cancelled, and open subtasks are closed with it once you press the key again to answer the question. A new task whose status has moved on is left alone.

`/` narrows the tree while you type. `enter` keeps the filter and goes to the
first match, `↑` `↓` `pgup` `pgdown` `ctrl+↑` `ctrl+↓` do the same and move on
from there, `shift+↑` `shift+↓` mark or unmark from there, `/` again edits its text, and
`esc` drops the text. `esc`, while you type or later, stays on the task under the cursor and shows it in the whole
tree, and so does the view's own key pressed again. When nothing matched, the
cursor goes back to where it was before the filter. Each view remembers its
place until you quit. A word `#tag` narrows to the tasks with a label that
starts with it, in any case, and a lone `#` to those with any label; every word
and every tag must match. A `!` before one turns it around: `!word` leaves out
the tasks that contain the word, `!#tag` those with such a label, and `!#` those
with any label. The labels a tag can become are listed after the
text: `tab` completes it with the first, again with the next, and `shift+tab`
goes back. A text and `F2`, `F3` or `F4` narrow each other. The tasks above a
match are drawn dimmed, folded categories with a match are open, and closed
tasks are found when `a` or `A` shows them. A task that matched, or that you
created, stays until the filter changes, so a task you finish under `F4` does
not vanish under the cursor. Marks on tasks that the filter hides are
dropped, and `shift+↑` `shift+↓` pass the dimmed tasks without marking them,
though they do unmark them.
The status bar names the filter on its left (`FILTER auth`, `REVIEW auth`).

In move mode the tasks being moved are dimmed and a `── here:` row stands
where they would go. For one task, or for siblings that sit together, it
starts in the gap before the first moved row, so `enter` straight away moves
nothing; marks spread apart, or a task right after a hidden closed sibling,
have no such gap, and the row starts right above the dimmed rows the cursor is
in, or below the cursor when its row does not move. `j` `k` move it from gap to gap, skipping gaps
where nothing would move and stepping over the dimmed rows whole, `ctrl+↑` `ctrl+↓`
take it to the first story of a category, `h` `l` change its level
(the first subtask of the row above, after that row, after its parent, up to
story level), `enter` moves them there in one commit and `esc` cancels,
keeping the marks. Below a category header it means the first story of that
category; below `(uncategorized)`, no category. A refusal is shown and the mode
stays, so another place can be picked.

With a category the row stops only between categories, and it starts where the
category is. `(uncategorized)` is not one and stays last.

The status bar names the mode on its left (`EDIT`, `MOVE`, or `ALL` while `A`
shows the closed tasks, the filter and the number of marks) and lists the keys of
the row under the cursor.

A write that takes longer than a moment shows a spinner with `saving…` at the
right of the status bar, and a slow reload one with `loading…`. Keys pressed
meanwhile wait and then act in order. `q` and `ctrl+c` wait too, so a write is
never cut off. A sync, a read of the clipboard or of pasted files and the opening
of images show the same spinner, but hold up no keys.

In a prompt, in the edit box and on a new row, `enter` accepts and `esc` cancels. When the
text changed (the filter prompt aside), the first `esc` or `ctrl+c` keeps it and the status bar reads
`esc again to discard`; a second one discards it, and any other key between
the two cancels the pending discard. When saving the edit box or a new row
fails, it stays open with the text and the status bar shows the error, so
`enter` can try again. The text is edited with `←`
`→` (a character), `alt+b` `alt+f` (a word), `home` `ctrl+a` / `end`,
`backspace` / `delete`, `ctrl+w` (the word before the cursor), `ctrl+k` (to the
end) and `ctrl+u` (the whole line); a paste goes in at the cursor.

Files. The clipboard is read in the background, and the bar says `reading the
clipboard…`. A paste in the tree of the paths of existing files, or files
dragged onto the terminal, attaches them to the task under the cursor; a path
with no file here gets a hint, and any other paste is ignored there. While you
type the title of a new task, `ctrl+v` or `alt+v` holds what the clipboard has
(`1 file, added on enter`, or `1 image, added on enter`; `p` is a letter there),
`enter` creates the task with it and `esc` drops it; renaming a task refuses it.
A paste or a drag while a title is typed is held too when all of it is absolute
paths of existing files, and is text otherwise. `u` takes an attach back. Over
SSH the clipboard is the remote machine's, and a pasted path must name a file
there: drag the file onto the terminal if it sends dragged files over, or use
`tasker attach <ref> <file>` there.

The detail panel is what `tasker view` prints for the task under the cursor.
It sits beside the tree, or replaces it in a window narrower than 60 columns.
When the board needed repairs to be drawn, the status bar says how many.

Tasks open in git's editor (`GIT_EDITOR`, `core.editor`, `VISUAL`,
`EDITOR`, in git's order), started without a shell. On Windows, git's default `vi`, which
tasker cannot start, opens as the `vim.exe` Git for Windows ships. The file reads `# title`,
a blank line, then the description; deleting the `# ` line keeps the title,
and `## ` is description, not a title. With `E`, an editor that fails, or leaves the text as it was,
changes nothing. With `ctrl+e` on a new task, the task is made from what the
editor leaves, so a title left as typed is still created; an editor that fails
creates nothing, and with no editor at all the create row stays open with the
title as typed.

## Tasks tasker did not write

The board (one ref, `refs/tasker/data`) is shared with whatever else writes to it, so it can
hold a task with no order key, a `t:parent:` pointing at nothing, two tasks
claiming one alias, a parent cycle, or a parent further along than its work (from
older data, or a subtask added under a closed task by something else). tasker
renders such a board rather than refusing it: it resolves the conflicts for
display, and `tasker view` reports what it had to do. The lowest id keeps a
disputed alias, a task whose parent does not exist is shown as a story, a cycle
is broken, and a parent ahead of its work is shown pulled back (in review over
work in review, otherwise in progress). `tasker view` changes
nothing; the next command that writes writes the repairs back.

## Development

`go test -count=1 -timeout 30m ./...` runs the suite (on Windows the largest
packages can pass the default limit of 10 minutes); tests run in parallel within
each package. On Windows most of their time is spent creating and opening small
files under `%TEMP%`, where each test's repository lives, and real-time virus scanning sees
every one. Pointing `TMP` and `TEMP` at a folder on a Dev Drive, or one excluded
from scanning, makes the suite faster still. This is optional: the suite does
not depend on it.

## License

Copyright © 2026–2027 Evgeniy A. Cymbalyuk.

tasker is free software under the GNU General Public License, version 3 or (at
your option) any later version (GPL-3.0-or-later): see [LICENSE](LICENSE). It
comes with no warranty.

It is built on [git-bug](https://github.com/git-bug/git-bug), © Michael Muré and
contributors, under the same license. Release archives list the licenses of every
library in the binary in `THIRD_PARTY_LICENSES`.

The text `/setup-tasker` writes into a project's CLAUDE.md
(`skills/setup-tasker/tasker-block.md`) may be used, changed and shared without
conditions. Using tasker puts no conditions on your project or its board.
