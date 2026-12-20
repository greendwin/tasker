---
name: setup-tasker
description: Use when setting tasker up in a repository, or right after `npx skills add greendwin/tasker` - installs or updates the tasker binary (replacing mcp-tasker), imports old git-bug and superpowers data with tasker upgrade, registers the MCP server, and writes the tasker block into CLAUDE.md. Safe to re-run.
---

# Setup tasker

Bring this repository and this machine to a working tasker: a current binary, old data
on the board, the MCP server registered, and the tasker block in CLAUDE.md. Re-running
it on a repository that is already set up changes nothing.

**Ask first.** Anything that changes the machine outside this repository - installing,
uninstalling, registering the MCP server - is shown as the exact command first and runs
only on a yes. Never `sudo`; never edit shell profiles or the Windows registry: print
the line for the user to run instead.

Work through the steps in order. Each ends with one line each for what you **found**,
what you **changed**, and what **needs the user**. On Windows, run the PowerShell form
of each command.

## 1. The tasker binary

**Find it.** `command -v tasker` (`where.exe tasker` on Windows).

**mcp-tasker?** The old Python mcp-tasker is also called `tasker`; tell them apart with
`tasker tui --help`: it exits non-zero for mcp-tasker. When it is mcp-tasker, pick its
uninstall command - `uv tool uninstall mcp-tasker` if `uv tool list` lists it, else
`pipx uninstall mcp-tasker` if `pipx list` does, else `pip uninstall mcp-tasker` - show
it, and run it on a yes. **If the user declines, stop here** and report: tasker cannot be
installed next to it. Nothing else is changed.

**Version.** `tasker --version` prints `tasker <version>`. `tasker dev` (a build from a
checkout) counts as current: skip the install. Otherwise read the latest release: the tag
at the end of the `Location` header of `https://github.com/greendwin/tasker/releases/latest`

- `curl -sI https://github.com/greendwin/tasker/releases/latest | grep -i '^location:'`
- Windows: `(Invoke-WebRequest -Method Head -MaximumRedirection 0 -SkipHttpErrorCheck https://github.com/greendwin/tasker/releases/latest).Headers.Location`

Install when tasker is missing, was mcp-tasker, is below 0.6.0, or is older than the
latest release.

**Install.** With `go` on PATH:
`go install github.com/greendwin/tasker/cmd/tasker@latest`.

Without Go, download a release archive. `<version>` is the latest tag without its `v`;
`<os>` is `linux`, `darwin` or `windows`; `<arch>` is `amd64` (from `x86_64`/`AMD64`) or
`arm64` (from `aarch64`/`arm64`). From
`https://github.com/greendwin/tasker/releases/download/v<version>/` fetch
`tasker_<version>_<os>_<arch>.tar.gz` (`tasker_<version>_windows_<arch>.zip` on Windows)
and `checksums.txt` into a new temporary folder. Check the archive before extracting:

- Linux: `sha256sum -c --ignore-missing checksums.txt`
- macOS: `shasum -a 256 -c --ignore-missing checksums.txt`
- Windows: `(Get-FileHash <archive> -Algorithm SHA256).Hash`, compared (case ignored)
  with the archive's line in `checksums.txt`

**On a mismatch, stop** and report it: never install an archive that fails the check.
Then extract `tasker` into `~/.local/bin` (create it if missing), or `tasker.exe` into
`%LOCALAPPDATA%\Programs\tasker`.

**On PATH?** Run `command -v tasker` again (a new `where.exe tasker` on Windows) and
check it is the binary just installed (`tasker --version`). If the folder is not on PATH,
print the line for the user's shell, and edit nothing:

- bash/zsh: `export PATH="$HOME/.local/bin:$PATH"` (add it to `~/.bashrc` or `~/.zshrc`)
- fish: `fish_add_path ~/.local/bin`
- `go install`: the same, with `$(go env GOPATH)/bin`
- Windows: `[Environment]::SetEnvironmentVariable('Path', [Environment]::GetEnvironmentVariable('Path', 'User') + ';' + "$env:LOCALAPPDATA\Programs\tasker", 'User')`, then open a new terminal

Until tasker is on PATH, run the later steps with its full path.

## 2. Old data

Look for each, and say what `tasker upgrade` does with it:

- **git-bug tickets:** `git for-each-ref refs/bugs --count=1` prints a line. upgrade
  turns each ticket into a story, with its history and authors. Ask: **copy** (keep
  git-bug working, `--copy`) or **move** (delete `refs/bugs` after a backup bundle,
  `--move`).
- **superpowers files:** `docs/superpowers/specs/` or `docs/superpowers/plans/` hold
  files outside `done/`. upgrade makes stories and plan tasks for the ones no task cites,
  and labels open tasks that cite one. It asks nothing and changes no file.
- **`.tasker/`:** mcp-tasker's files. Not imported yet: say so, and point to the
  README's "Coming from mcp-tasker" section for reading them.

If there are git-bug tickets or superpowers files, run `tasker upgrade --copy` or
`tasker upgrade --move` (just `tasker upgrade` without git-bug tickets) and show its
report. It only adds what is not on the board yet, so a re-run is safe.

## 3. The MCP server

`claude mcp get tasker`. Registered with the command `tasker mcp` → in place.
Otherwise (not registered, or registered to something else such as mcp-tasker's server):
run `tasker mcp install`, which prints one `claude mcp add` command per scope, show
them, and run the one the user picks. When replacing an old registration, first run
`claude mcp remove tasker -s <its scope>` (the scope `claude mcp get` printed).

## 4. The CLAUDE.md block

The block is [tasker-block.md](tasker-block.md), inserted **word for word**: never
reword it, never merge it with the file's own rules.

**Target file:** `CLAUDE.md` at the repository root; else `AGENTS.md` when only that
exists; else a new `CLAUDE.md`.

In the target, find the lines `<!-- tasker:begin -->` and `<!-- tasker:end -->`:

- **One of each, begin first:** replace everything from the begin line through the end
  line with the block. Already identical → change nothing and say "in place".
- **Neither:** append the block at the end of the file, after a blank line.
- **Anything else** (only one marker, two blocks, end before begin): write nothing;
  report it and ask the user to fix the markers.

Every byte outside the markers stays as it was. A repository rule that contradicts the
block belongs above the block, in the file's own words: the block defers to it ("unless
this file's own rules say otherwise").

## 5. Report

One line each: found, changed, needs-you. End with what the user still has to do, for
example the PATH line from step 1, restarting Claude Code so the MCP server loads, or
committing CLAUDE.md.
