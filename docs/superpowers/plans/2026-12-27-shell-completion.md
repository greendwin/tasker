# Shell completion Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Tab completes refs, categories, statuses and labels, and `tasker completion bash|zsh --install` sets completion up.

**Architecture:** `internal/cli/complete.go` holds Cobra completion functions that read the board through `env`; each command attaches them. `internal/cli/completioninstall.go` adds `--install` to Cobra's generated `completion bash|zsh` commands and writes a marked block into the startup file. The root's default completion directive becomes "no file names".

**Tech Stack:** Go, Cobra v1.10.2.

**Spec:** `docs/superpowers/specs/2026-12-27-shell-completion-design.md`

## Global Constraints

- No new dependency. Without `--install`, `tasker completion <shell>` prints what it prints today.
- Completion never writes to the board; when the board cannot be read it offers nothing and prints no warning or hint.
- "Open" is not done and not cancelled, for every command. Stubs (`Unreadable != nil`) are never offered.
- Bytes of a startup file outside the block stay as they are.
- Tests call `t.Parallel()` unless they set env or swap a package-level seam.
- Commit messages end with `Co-Authored-By: Claude Code <noreply@anthropic.com>`.

## Review Focus

- A board with newer or damaged tasks: Tab offers the readable ones and stderr has no warning. Task 1, `TestCompleteIsQuiet`.
- A category name with a space completes to one shell word. Task 1, `TestCompleteCategories`; Task 2, `TestBashScript`.
- A title with a newline, tab or escape sequence stays one clean candidate line. Task 1, `TestDescribe`.
- A startup file with no final newline, or with CRLF lines: the block starts on its own line, and a re-run finds it. Task 2, `TestInstallKeepsTheRest`.
- A dotfile that is a symlink into a dotfiles repository stays a symlink. Task 2, `TestInstallThroughSymlink`.

---

### Task 1: Tab completes refs and names (e0/4e2564f)

**Files:**
- Create: `internal/cli/complete.go`
- Modify: `internal/cli/root.go` (`newRootCmd`) and the constructors in `view.go`, `list.go`, `journal.go`, `edit.go`, `comment.go`, `label.go`, `todo.go`, `move.go`, `order.go`, `status.go`, `new.go`, `cat.go`, `search.go`
- Test: `internal/cli/complete_test.go` (package `cli_test`), `internal/cli/complete_internal_test.go`

**Interfaces:**
- Consumes: `env.open`, `task.Board`, `Board.Lookup`, `task.ValidateLabel`, `task.IsReserved`.
- Produces, all in `complete.go`:
  - `func (e *env) completeRefs(max int) cobra.CompletionFunc`: open tasks as `alias\ttitle` (the id when there is no alias), without those `args` already name; nothing once `len(args) >= max`; `max` 0 means no limit.
  - `func (e *env) completeParent(exceptArgs bool) cobra.CompletionFunc`: the same for `--parent`; `move` leaves out its args, `search` does not (its args are text).
  - `func (e *env) completeCategories(cmd *cobra.Command, args []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective)`: names of `Board.Categories`.
  - `func (e *env) completeLabels(list bool, keep func(string) bool) cobra.CompletionFunc`: distinct labels of all tasks, open or closed, sorted, minus reserved ones and those `keep` refuses.
  - `func completeStatuses(...)`: a `CompletionFunc`; the five statuses in `Status` order, no board.
  - `func lastItem(toComplete string) (before, item string)`: splits after the last comma. List completers offer `before + candidate` and skip candidates already in `before`.
  - `func describe(ref, title string) string`: runs of whitespace and control characters in the title become one space.
  - `func (e *env) boardForCompletion() *task.Board`: nil on any error; closes the app and sets `e.opened = nil`, which keeps `warnUnreadable` silent.

- [ ] **Step 1: Write the failing tests**

Helper: `complete(t, dir, args...) ([]string, string)` runs `__complete` and returns the candidate lines and the directive line (`:4` is no file names). Assertions:

```go
// TestCompleteRefs: story A with subtask B (open) and C (done).
// each of view, list, journal, edit, comment, label, todo, untodo, move, order,
// start, review, reset, done, cancel, add with "" -> exactly {A\ttitle, B\ttitle}, ":4"
// view with A's first letter -> only refs with that prefix
// view A ""       -> none            add A ""  -> none
// done A ""       -> only B          done <A's id> "" -> only B
// move A --parent "" -> only B       search A --parent "" -> A and B
// view C's alias  -> none (closed)

// TestCompleteCategories: categories "feature complete" and "bugs"
// new --cat "", move A --cat "", search --cat "", cat rename "", cat rm "" -> both names
// new --cat fe -> "feature complete"     cat rename bugs "" -> none

// TestCompleteNames
// search --status ""  -> pending in-progress in-review done cancelled
// search --status in- -> in-progress in-review
// search --status done,in-r -> "done,in-review"
// search --status done,d    -> none
// labels spec and plan, spec on a done task:
// label A --add "" , label A --remove "", search --label "" -> plan spec
// label A --add plan,s -> "plan,spec"    no candidate starts with "t:"
// list --color "" -> auto always never

// TestCompleteNoFiles: new "", add A "", edit A --title "", search "", sync --remote "",
// todo A --scope "" -> none, ":4"

// TestCompleteIsQuiet: on newerRepo, on a testrepo.Damage'd board, and in a plain t.TempDir():
// view "" exits 0; stderr has neither "warning" nor "tasker:"; refs/tasker/data is unchanged;
// outside a repository there are no candidates; no stub is offered
```

Internal: `TestDescribe`: `describe("a1", "x\ny\tz\x1b[1m")` is `"a1\tx y z [1m"`. `TestLastItem`: `""`→`"",""`; `"a"`→`"","a"`; `"a,b"`→`"a,","b"`; `"a,"`→`"a,",""`.

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/cli -run 'TestComplete|TestDescribe|TestLastItem'`
Expected: FAIL, undefined `describe` and `lastItem`

- [ ] **Step 3: Implement `complete.go` and attach it**

- `newRootCmd`: `cmd.CompletionOptions.SetDefaultShellCompDirective(cobra.ShellCompDirectiveNoFileComp)`; `--color` gets `cobra.FixedCompletions`. Every completer returns `ShellCompDirectiveNoFileComp` and filters by prefix itself.
- `max` is 1 for `view`, `edit`, `comment` and `add`, 0 for the other ref commands. `cat rename` and `cat rm` complete categories for their first argument only.
- `label --add` keeps labels `task.ValidateLabel` accepts; `--remove` those without a comma; `search --label` is not a list (`list` false) and keeps all.
- `RegisterFlagCompletionFunc` fails only for an unknown flag: wrap it in one helper that panics.

- [ ] **Step 4: Run the package's tests**

Run: `go test ./internal/cli`
Expected: PASS

- [ ] **Step 5: CHANGELOG and commit**

Under `## Unreleased`: "Shell completion offers refs with their titles, categories, statuses and labels, where it used to offer file names. Only open tasks are offered."

```bash
git add internal/cli CHANGELOG.md
git commit -m "cli: Tab completes refs, categories, statuses and labels (e0/4e2564f)"
```

### Task 2: `completion bash|zsh --install` (e0/4e2564f)

**Files:**
- Create: `internal/cli/completioninstall.go`
- Modify: `internal/cli/root.go` (`runEnv`), `internal/cli/mcpinstall.go` (`pathWarning`)
- Modify: `README.md` (after the install steps, before "Setting up a repository"; and the Commands table), `CHANGELOG.md`, `skills/setup-tasker/SKILL.md` (steps 1 and 6)
- Test: `internal/cli/completioninstall_test.go` (package `cli`), `internal/cli/completionscript_test.go` (package `cli_test`)

**Interfaces:**
- Consumes: `stubTasker` and `testEnv` from the package's tests, Task 1's completions.
- Produces:
  - `func addCompletionInstall(e *env, root *cobra.Command)`: calls `root.InitDefaultCompletionCmd()`, then gives `bash` and `zsh` the `--install` flag, exclusive with `--no-descriptions`, wraps their `RunE` and replaces their `Long`. `runEnv` calls it after `SetOut`, because Cobra captures the output stream there.
  - `func startupFile(shell string) (string, error)`: `${ZDOTDIR:-$HOME}/.zshrc` or `$HOME/.bashrc`, with `os.UserHomeDir` when `HOME` is empty.
  - `func completionBlock(shell string) string`
  - `func withBlock(old, block string) (string, error)`: `old` with the block added or replaced; equal to `old` when in place; `errBrokenMarkers` unless the markers are absent or exactly one pair, begin first.
  - `var bashCompletionFiles []string`, a test seam.
  - `func pathWarning(runs string) (text, fix string)`: `runs` is `"the client will start"` for `mcp install` (its output stays the same) and `"your shell will run"` here.

- [ ] **Step 1: Write the failing tests**

Serial, with `HOME` and `ZDOTDIR` set to temporary folders and `stubTasker(t, self, nil, self)`. The zsh block is exactly the spec's; the bash one:

```sh
# >>> tasker completion >>>
if command -v tasker >/dev/null; then
  source <(tasker completion bash)
fi
# <<< tasker completion <<<
```

```go
// TestInstallNewFile (both shells): file == block, exit 0,
//   stdout "Added tasker completion to <path>. Open a new shell to use it.\n"
// TestInstallKeepsTheRest: "a" -> "a\n\n"+block;  "a\n" -> "a\n\n"+block;
//   "a\r\n" -> "a\r\n\n"+block, and a file whose block has CRLF line ends gets one block, not two;
//   text after an existing older block survives byte for byte; mode 0600 stays 0600 (not on Windows)
// TestInstallAgain: file unchanged, mtime included, stdout "tasker completion is already in <path>.\n"
// TestInstallReplaces: older text between the markers -> the block, stdout "Updated tasker completion in <path>. Open a new shell to use it.\n"
// TestInstallBrokenMarkers: begin only, end only, two pairs, end before begin -> exit 1, file unchanged,
//   stderr "tasker: <path> has unpaired or repeated tasker completion markers; remove them and run this again\n"
// TestInstallThroughSymlink: the link stays a link, its target has the block (skip where symlinks fail);
//   a dangling link -> exit 1, nothing created
// TestInstallZdotdir: ZDOTDIR wins for zsh and is ignored for bash
// TestInstallWarnings: no bash-completion file -> block written, exit 0, stderr
//   "tasker: warning: bash-completion was not found; install that package, or Tab will not work in bash\n"; never for zsh;
//   another tasker on PATH -> the warning ends "; your shell will run the one on PATH"
// TestInstallFlags: --install --no-descriptions -> exit 1, no file; fish --install -> exit 1;
//   zsh without --install -> stdout starts "#compdef tasker", no file
```

`completionscript_test.go` builds tasker once into a temporary folder that goes first on `PATH`:

```go
// TestBashScript (skip without bash or a bash-completion file, and on Windows): source bash-completion and
//   <(tasker completion bash), set COMP_WORDS, COMP_CWORD, COMP_LINE, COMP_POINT and COMP_TYPE=9 for
//   "tasker new --cat fe", call __start_tasker: COMPREPLY is the one word "feature\ complete"
// TestZshBlock (skip without zsh, and on Windows): --install into an empty ZDOTDIR, then
//   zsh -d -i -c 'echo ${_comps[tasker]}' prints "_tasker"
```

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/cli -run 'TestInstall|TestBashScript|TestZshBlock'`
Expected: FAIL, unknown flag `--install`

- [ ] **Step 3: Implement**

Resolve the file with `filepath.EvalSymlinks` when `os.Lstat` finds it. Write the new content to a temporary file in the target's folder with the target's mode (0644 for a new file), then rename it over the target, so a failed write leaves the old file whole. Compare marker lines with a trailing `\r` trimmed. `Long` for both shells leads with `tasker completion <shell> --install`, then `source <(tasker completion <shell>)` for the current session; bash also names the `bash-completion` package.

- [ ] **Step 4: Run the suite**

Run: `go vet ./... && go test ./...`
Expected: PASS

- [ ] **Step 5: Docs**

- README, "### Shell completion" under Installing: both `--install` commands; what they write and where; remove the block to undo; bash needs `bash-completion`; on macOS a login bash reads `~/.bash_profile`, which must source `~/.bashrc`; `ZDOTDIR` counts only when exported; fish and PowerShell: `tasker completion <shell> --help`. A row in the Commands table.
- CHANGELOG: "`tasker completion bash --install` and `tasker completion zsh --install` set completion up in `~/.bashrc` or `~/.zshrc`; running them again changes nothing."
- SKILL.md, end of step 1: when the user's shell is bash or zsh and its startup file has no `# >>> tasker completion >>>` line, put `tasker completion <shell> --install` under needs-you and do not run it (it edits a shell profile). Step 6 names it among the needs-you examples.

Run: `go test ./skills/...`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add internal/cli README.md CHANGELOG.md skills
git commit -m "cli: completion bash|zsh --install (e0/4e2564f)"
```
