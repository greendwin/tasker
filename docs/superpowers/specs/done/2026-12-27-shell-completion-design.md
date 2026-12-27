# Shell completion: refs, names and `--install`

Task: e0/4e2564f.

## Why

`tasker completion <shell>` is Cobra's stock command: it completes command and flag names
only, the README does not mention it, and setting it up means working out folders and
startup files by hand. mcp-tasker users may also have a stale `_tasker` file that calls the
binary in a way the Go version does not support.

## Goals

- One command sets completion up for bash or zsh.
- Tab on a ref shows which alias is which task; Tab on a category, status or label
  completes its name.
- The README says how to install it.

Non-goals: `--install` for fish and PowerShell (they keep printing their scripts);
finding tasks by title on Tab (`tasker search` does that); making board reads faster;
completing todo scopes and remotes.

It fails if it damages a startup file, or if Tab prints warnings or errors into the prompt.

## Approaches

How `--install` sets completion up:

- **A. A block in the shell's startup file (picked).** The same for both shells, visible,
  easy to remove, always matches the installed tasker, and overrides a stale `_tasker`
  file (tried on a real setup). Costs a dotfile edit and under 10 ms per shell start.
- **B. A script in a completion folder.** No dotfile edit for bash, but zsh has no standard
  per-user folder: tasker would have to guess one from `$fpath`, often edit `.zshrc`
  anyway, and work around zsh's completion cache.

What e0 covers:

- **1. An alias menu with titles, and longer names (picked).** Each Tab that needs the
  board reads it, about 0.6 s on this board.
- **2. Longer names only.** Smaller, but drops what e0 asks for.

## `tasker completion bash|zsh --install`

Without the flag the script is printed as today. With it, tasker adds this block at the end
of the startup file and prints the file it changed and that a new shell is needed. It asks
nothing.

```sh
# >>> tasker completion >>>
if command -v tasker >/dev/null; then
  (( $+functions[compdef] )) || { autoload -Uz compinit && compinit; }
  source <(tasker completion zsh)
fi
# <<< tasker completion <<<
```

The bash block has no `compinit` line and names `bash`. It loads bash-completion from where
`--install` found it when the startup file has not, and loads nothing when it is missing.

The printed bash script is Cobra's but for one change: it escapes every candidate, not only
a single one, so that category names with spaces complete to one word.

- **File:** `${ZDOTDIR:-$HOME}/.zshrc` or `~/.bashrc`, created if missing. A symlinked file
  is written through its link; permissions and every byte outside the block stay.
  A read-only file is left alone; any failure to write names this file and gives the line
  to add by hand.
- **Re-run:** an identical block changes nothing and says so; a different one between the
  markers, which may be indented, is replaced in place. Unpaired or repeated markers: write nothing, exit 1 and
  name the file.
- **bash-completion:** the bash script needs that package. When it is not in the usual
  places (system and Homebrew), the block is still written and a warning says to install it.
- **PATH:** warn when `tasker` on PATH is missing or is not this binary, as
  `mcp install` does, worded for the shell.
- `--install` with `--no-descriptions` is refused.
- The help of both commands leads with `--install`, replacing Cobra's `${fpath[1]}` recipe.

## What Tab completes

| Where | Offers |
|---|---|
| refs of `view`, `list`, `journal`, `edit`, `comment`, `label`, `todo`, `untodo`, `move`, the status commands; `search --parent` | aliases of open tasks, described by title |
| the parent of `add`; `move --parent`; the first ref of `order` | the same, then category names |
| the next refs of `order` | tasks after a task, categories after a category |
| `--cat`; the category of `cat rename` and `cat rm` | category names |
| `search --status` | statuses, without reading the board |
| `label --add`, `label --remove`, `search --label` | labels in use, never `t:` ones |
| `--color` | `auto`, `always`, `never` |

- Open means not done and not cancelled. Only `reset` offers closed tasks too, those that
  still have an alias; for the other commands a closed task's ref is typed by hand. An open task with no alias is offered by its id; stubs are left out.
- A ref typed up to its slash completes to `alias/id`: `l0/` to `l0/bd90e76`.
- Refs already on the line are not offered again. A command that takes one ref offers
  nothing after it.
- Comma-separated values (`--status`, `--add`, `--remove`) complete the part after the last
  comma.
- File names are never offered in these places, nor for titles and other free text.
- Completion never writes to the board. Outside a repository, or when the board cannot be
  read, it offers nothing and prints no warning or hint.

## Docs

- README: a "Shell completion" section under Installing: the two `--install` commands,
  the `bash-completion` requirement, how to remove the block, fish and PowerShell through
  `tasker completion <shell> --help`, and that macOS login bash reads `~/.bash_profile`,
  which must source `~/.bashrc`.
- `/setup-tasker` never edits shell profiles, so it lists the `--install` command for the
  user's shell under needs-you when the startup file has no block.

## Testing

- Installer: new file, append, re-run, replaced block, broken markers, symlink, `ZDOTDIR`,
  against a temporary home.
- Completion: through Cobra's `__complete` for each row of the table, including category
  names with spaces, and silence outside a repository.
- The real scripts sourced in bash and zsh, skipped where a shell is missing.

## Left to the builder

How the flag is attached to Cobra's generated commands, helper names, and exact wording.
