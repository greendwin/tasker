---
name: setup-tasker
description: Use when setting tasker up in a repository, or right after `npx skills add greendwin/tasker` - installs or updates the tasker binary (replacing mcp-tasker), imports old git-bug and superpowers data with tasker upgrade, registers the MCP server, writes the tasker block into CLAUDE.md, and offers to keep the board out of git log --all aliases. Safe to re-run.
---

# Setup tasker

Bring this repository and this machine to a working tasker: a current binary, old data
on the board, the MCP server registered, the tasker block in CLAUDE.md, and log aliases
that leave the board out. Re-running it on a repository that is already set up changes
nothing.

**Ask first.** Anything that changes the machine outside this repository - installing,
uninstalling, registering the MCP server - is shown as the exact command first and runs
only on a yes. Never `sudo`; never edit shell profiles or the Windows registry: print
the line for the user to run instead.

Work through the steps in order. Each ends with one line each for what you **found**,
what you **changed**, and what **needs the user**. On Windows, run the PowerShell form
of each command.

## 1. The tasker binary

**Find it.** `command -v tasker` finds the one that runs; `which -a tasker` lists every
one on PATH, first the one that runs. On Windows, `where.exe '$PATH:tasker'` does both: its
first line runs. Without `$PATH:`, where.exe also lists the current folder first, which no
MCP client runs. A second `tasker` behind the first is reported under needs-you, with its
`--version` and whether it is mcp-tasker: a program started with another PATH order would
run it.

**mcp-tasker?** The old Python mcp-tasker is also called `tasker`; tell them apart with
`tasker tui --help`: it exits non-zero for mcp-tasker. When it is mcp-tasker, pick its
uninstall command - `uv tool uninstall mcp-tasker` if `uv tool list` lists it, else
`pipx uninstall mcp-tasker` if `pipx list` does, else `pip uninstall mcp-tasker` - show
it, and run it on a yes. The same commands work in PowerShell. **If the user declines,
stop here** and report: tasker cannot be installed next to it. Nothing else is changed.
**If the uninstall fails** (a system or Homebrew Python refuses it, or it needs `sudo`),
stop here too and report the command and its error under needs-you: the user removes
mcp-tasker, then runs `/setup-tasker` again.

**Version.** `tasker --version` prints `tasker <version>`. A build from a checkout counts
as current, so skip the install: `tasker dev` (`go run`), or a Go pseudo-version ending in
`<14-digit time>-<12-hex commit>` after a `-` or a `.`, perhaps with `+dirty` (`go build`,
as in `tasker 0.6.0-rc.1.0.20261220222813-b135a7545768`). This rule wins over the version
checks below. Otherwise read the latest release: the tag
at the end of the `Location` header of `https://github.com/greendwin/tasker/releases/latest`

- `curl -sI https://github.com/greendwin/tasker/releases/latest | grep -i '^location:'`
- Windows: `curl.exe -sI https://github.com/greendwin/tasker/releases/latest | Select-String '^location:'`
  (`curl.exe` ships with Windows 10 and later; Windows PowerShell 5.1 has no `-SkipHttpErrorCheck`)

Install when tasker is missing, was mcp-tasker, is below 0.6.0, or is older than the
latest release. If the latest release can't be read (offline, no `Location` header), a
tasker at 0.6.0 or later stays: say so under needs-you. **If the user declines an
install:** with no tasker, or one below 0.6.0, stop here and report; otherwise go on with
the one there.

**Install.** With `go` on PATH:
`go install github.com/greendwin/tasker/cmd/tasker@latest`. When it fails (Go too old to
fetch the toolchain tasker needs, a blocked module proxy), show its error; on Linux or
Windows, offer the release archive below instead, on a yes. On macOS, or when
that fails or is declined too, stop here with the error under needs-you; a tasker at 0.6.0
or later stays instead, and the steps go on with it.

On macOS without Go, stop here: releases have no macOS binary. Report under needs-you that
the user installs Go (https://go.dev/dl/), then runs `/setup-tasker` again. A tasker at
0.6.0 or later stays instead: say so under needs-you and go on with it.

On Linux or Windows without Go, or after a failed `go install`, download a release archive
(when the latest release can't be read, only `go install` works). `<version>` is
the latest tag without its `v`; `<os>` is `linux` or `windows`; `<arch>` is `amd64` (from `x86_64`/`AMD64`) or
`arm64` (from `aarch64`/`arm64`). From
`https://github.com/greendwin/tasker/releases/download/v<version>/` fetch
`tasker_<version>_<os>_<arch>.tar.gz` (`tasker_<version>_windows_<arch>.zip` on Windows)
and `checksums.txt` into a new temporary folder. Check the archive before extracting:

- Linux: `sha256sum -c --ignore-missing checksums.txt`
- Windows: `(Get-FileHash <archive> -Algorithm SHA256).Hash`, compared (case ignored)
  with the archive's line in `checksums.txt`

**On a mismatch, stop** and report it: never install an archive that fails the check.
Then extract `tasker` into `~/.local/bin` (create it if missing), or `tasker.exe` into
`%LOCALAPPDATA%\Programs\tasker`.

**On PATH?** The install folder is `~/.local/bin` (`%LOCALAPPDATA%\Programs\tasker`)
for an archive; for `go install` it is `go env GOBIN` when that prints a folder, else
`$(go env GOPATH)/bin`. Run `which -a tasker` again (a new `where.exe '$PATH:tasker'` on
Windows):

- **The first one is the binary just installed** (`tasker --version` shows the new
  version): done.
- **The folder is not on PATH:** print the line for the user's shell, and edit nothing:
  - bash/zsh: `export PATH="$HOME/.local/bin:$PATH"` (add it to `~/.bashrc` or `~/.zshrc`)
  - fish: `fish_add_path ~/.local/bin`
  - `go install`: the same, with its folder
  - Windows: `[Environment]::SetEnvironmentVariable('Path', [Environment]::GetEnvironmentVariable('Path', 'User') + ';' + "$env:LOCALAPPDATA\Programs\tasker", 'User')`, then open a new terminal
- **An older `tasker` comes first** (the folder is on PATH, but behind another one):
  report both paths and versions under needs-you, and suggest removing the older binary
  or putting the new folder first. Edit nothing.

Until the new tasker is first on PATH, run the later steps with its full path.

**Shell completion.** Only with tasker 0.10.0 or later, or a build from a checkout: older ones
have no `--install`. When the user's shell is bash or zsh and its startup file
(`~/.bashrc`, or `.zshrc` in `$ZDOTDIR` or the home folder) has no
`# >>> tasker completion >>>` line, put `tasker completion <shell> --install` under
needs-you. Don't run it: it edits a shell profile.

## 2. Old data

Look for each, and say what `tasker upgrade` does with it:

- **git-bug tickets:** `git for-each-ref refs/bugs --count=1` prints a line. upgrade
  turns each ticket into a story, with its history and authors. Ask: **copy** (keep
  git-bug working, `--copy`) or **move** (delete `refs/bugs` after a backup bundle,
  `--move`).
- **superpowers files:** `docs/superpowers/specs/` or `docs/superpowers/plans/` hold
  files outside `done/`. upgrade makes stories and plan tasks for the ones no task cites,
  and labels open tasks that cite one. It asks nothing and changes no file.
- **`.tasker/`:** mcp-tasker's files. upgrade imports them once, asks nothing and leaves
  `.tasker/` in place. Tell the user to keep the printed old-id table (old ids are not
  refs), and to delete `.tasker/` in a commit of their own after looking at the result.

On a re-run (`git rev-parse -q --verify refs/tasker/data` prints a hash), don't ask
again: use `--copy`, which skips tickets already on the board, and mention `--move` as the way to
retire git-bug. upgrade may ask to file new stories in a category: list that under
needs-you with its command, never pick a category yourself.

If there are git-bug tickets, `.tasker/` or superpowers files, run `tasker upgrade --copy` or
`tasker upgrade --move` (just `tasker upgrade` without git-bug tickets) and show its
report. It only adds what is not on the board yet, so a re-run is safe.

## 3. The MCP server

`claude` not on PATH (another agent reads this repository): skip this step and put
`tasker mcp install`'s output under needs-you.

`claude mcp get tasker`: "not registered" only when it exits non-zero and its stderr starts with
`No MCP server named` (the refusal is on stderr, not stdout). Any other failure (non-zero with
other output, or `claude` erroring out): report it under needs-you, install nothing, and go on
to step 4. Registered with the command `tasker mcp` (or a path to a tasker binary, then `mcp`)
→ in place.
Otherwise (exit 0 with another command, such as mcp-tasker's server, or not registered):
run `tasker mcp install`, which prints one `claude mcp add` command per scope, show
them, and run the one the user picks - the project scope writes `.mcp.json` in the
repository, still only on a yes. On a no, the commands go under needs-you. When replacing an old registration, first run
`claude mcp remove tasker -s <its scope>` (the scope from the `Scope:` line `claude mcp get` printed).

## 4. The CLAUDE.md block

The block is [tasker-block.md](tasker-block.md), inserted **word for word**: never
reword it, never merge it with the file's own rules.

**Target file:** first look for the marker lines below in both `CLAUDE.md` and
`AGENTS.md` at the repository root. A file that already holds a block is the target,
even when the other file exists too; blocks in both files: write nothing, report it and
ask the user to keep one. With no block anywhere: `CLAUDE.md`; else `AGENTS.md` when
only that exists; else a new `CLAUDE.md`. A `CLAUDE.md` that is a symlink to
`AGENTS.md`, or holds only an `@AGENTS.md` import, means `AGENTS.md`.

In the target, find the marker lines - whole lines, exactly `<!-- tasker:begin -->` and
`<!-- tasker:end -->`:

- **One of each, begin first:** replace everything from the begin line through the end
  line with the block. Already identical → change nothing and say "in place". When it
  differs (an older block, or edits made inside the markers), show the diff and name the
  replaced lines under changed: edits belong above the block.
- **Neither:** append the block at the end of the file, after a blank line (end the
  last line first if it has no newline). A new file holds the block alone.
- **Anything else** (only one marker, two blocks, end before begin): write nothing;
  report it and ask the user to fix the markers.

Apart from that blank line, every byte outside the markers stays as it was. Write the
block with the file's own line endings (CRLF in a CRLF file). Don't move or rewrite the
file's own rules: where they differ from the block, the block defers to them ("unless
this file's own rules say otherwise").

**The skills it names.** The block tells agents to run `/prepare-plan` and
`/finalize-plan`. Check they are installed: a `prepare-plan/SKILL.md` and a
`finalize-plan/SKILL.md` under `.claude/skills/` in the repository or under
`~/.claude/skills/` (`%USERPROFILE%\.claude\skills\` on Windows), or among the
skills you can run (a plugin or your agent's own skills folder may provide them).
Missing → under needs-you: `npx skills add greendwin/tasker` installs them.

## 5. Log views

`git log --all` walks every ref, the board's too, so a log alias with `--all` shows each
board write as a commit. No git setting stops that: the alias needs
`--exclude=refs/tasker/*` right before its `--all`. `--exclude` applies only to the next
`--all`, and `refs/tasker/*` also covers the tracking refs
`refs/tasker/remotes/<remote>/data`.

**Find them.** `git config --show-scope --show-origin --get-regexp '^alias\.'` lists every
alias with the file it is in. A name listed more than once is in effect only as the last
one: look at that one and leave the others alone. An alias is a **log view** when it runs
`log`, `rev-list`, `shortlog` or `whatchanged`, or is a `!` alias that runs `git log`,
`gitk` or `tig`. A log view with `--all` as a whole word is **in place** when it already
names `refs/tasker`, and **to fix** otherwise. An alias whose whole text is another
alias's name (`ll = lg1`) is reported as fixed through that one. `--all` anywhere else
(`fetch --all`, `push --all`, `branch --all`) never shows the board: ignore it.

**Fix.** The new value is the old one with `--exclude=refs/tasker/*` put right before every
`--all`; in a `!` alias write it `'--exclude=refs/tasker/*'`, so the shell does not expand
it. Write it back to the file the alias came from:
`git config --file <file> alias.<name> '<new value>'`, quoted for the shell you run it in -
the value may hold quotes of its own (`'\''` inside single quotes in a POSIX shell, `''`
in PowerShell). Windows PowerShell 5.1 cuts a value holding `"` short without an error
(it stored `log --format="%h %s" ...` as `log --format=%h`): there, run that command from
Git Bash with the POSIX quoting, or from PowerShell 7.3 or later. Show all the commands in one list: one yes runs them, and the user may name
aliases to leave out. An alias in the system config (scope `system`) needs admin rights:
its command goes under needs-you instead.

After each write, `git config --file <file> --get alias.<name>` must print the new value
exactly. When it doesn't, write the old value back the same way and report both.

**No log view at all** (no alias in any scope is one, with `--all` or without): when
`git config --get alias.lga` prints nothing, offer to run
`git config --global alias.lga "log --graph --oneline --decorate --exclude=refs/tasker/* --all"`,
and run it on a yes.

Nothing is remembered: a declined fix, or a declined `lga`, is offered again on the next
run. Under needs-you, say once what this step can't reach: `gitk --all` or `tig --all`
typed by hand, aliases in shell profiles, and graph views in other tools (lazygit, VS
Code's Git Graph) still show the board; there, exclude `refs/tasker/*`.

## 6. Report

Sum the steps up in three lines - found, changed, needs-you - then list everything
the steps put under needs-you, for example the PATH line and the completion
command from step 1, alias commands from step 5, restarting Claude
Code so the MCP server loads, committing the file the block went into, or sharing the board
(`tasker sync`).
