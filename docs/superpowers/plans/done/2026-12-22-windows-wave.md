# Windows Wave Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fix the open tickets that only Windows users run into: a board write that fails when another process is reading the ref, an editor that can't start because `vi` isn't on PATH, the mcp install PATH check missing short and hard-linked names, and setup-tasker's PowerShell commands, which have not yet been tried on a real system.

**Architecture:** Three small code fixes, then one task of checks on a real system. Task 1 retries the board ref's lock rename when Windows refuses it because another process has the file open. The check for that error lives in a pair of build-tagged files. Task 2 makes `editor.Command` check that the editor program exists, and on Windows fall back to the `vim.exe` that Git for Windows ships. Task 3 compares files with `os.SameFile`. Task 4 runs setup-tasker's Windows commands on this machine and corrects the skill to match what they do.

**Tech Stack:** Go 1.26, `os`/`syscall` on Windows, `golang.org/x/sys/windows` (already an indirect dependency), Markdown.

**Spec:** none. The decisions are in the description of story o4/1de6b10 (lplan, 2026-12-22).

## Global Constraints

- Every fix is tested first (TDD), and each ticket gets its own commit. Commit subjects name the ticket as `alias/id`.
- Windows-only behaviour goes in `_windows.go` / `_other.go` files (`//go:build windows` / `//go:build !windows`), not `runtime.GOOS` branches in shared code. The exception is a one-line guard in code that is otherwise portable.
- The editor is never started through a shell (`internal/editor` package rule). There is no Notepad fallback.
- Run the suite with `go test ./...`. CI runs it on `windows-latest`, `ubuntu-latest` and `macos-latest`.
- Never run `tasker done`. After each task's commit lands, `tasker review` the tickets named in its heading.

## Review Focus

1. **Another process reads the ref while tasker renames over it** (`git log refs/tasker/data`, a second tasker, an antivirus scan). Expected: the write waits a moment and succeeds. Pinned by Task 1's `TestWriteWaitsForAReaderOfTheRef`.
2. **A rename refused for good** (the ref file is read-only). Expected: the write fails within about a second with the rename error, not "the board kept changing". Pinned by Task 1's `TestWriteGivesUpOnARefThatStaysLocked`.
3. **A `core.editor` that is an absolute path with spaces** (`'C:/Program Files/Notepad++/notepad++.exe' -multiInst`). Expected: used exactly as written. Pinned by Task 2's `TestCommandKeepsAnAbsoluteEditor`.
4. **Git's default `vi` on Linux or macOS with no `vi` installed.** Expected: the hint error. tasker does not look for Git for Windows' copy there. Pinned by Task 2's `TestCommandNamesAMissingEditor`, which runs on every OS.
5. **`os.Executable` fails while mcp install runs.** Expected: a warning naming tasker on PATH, instead of skipping the check without a word. Pinned by Task 3's `"unknown self"` case.

---

### Task 1: A board write survives a rename that Windows refuses while the ref is being read (d4/4d1b2d6)

The plan moves this retry from `writeBoard`'s loop (decided in the lplan) into `boardRef.move`. `move` has five callers: `writeBoard`, the scope squash, merge (twice) and sync's fast-forward. Every one of them hits the same rename. `GoGitRepo.UpdateRef` (git-bug v0.12.0 `repository/gogit_refs.go:63`) deletes its lock file when the rename fails and compares `old` again under a fresh lock, so calling `move` again is safe.

**Files:**
- Create: `internal/gitbug/renamerefused_windows.go`, `internal/gitbug/renamerefused_other.go`
- Modify: `internal/gitbug/boardref.go` (`move`)
- Test: `internal/gitbug/renamerefused_windows_test.go` (package `gitbug_test`, `//go:build windows`)

**Interfaces:**
- Produces: `func renameRefused(err error) bool`. On Windows it is true when `err` wraps an `*os.LinkError` whose errno is `ERROR_ACCESS_DENIED` (5) or `ERROR_SHARING_VIOLATION` (32). Elsewhere it always returns false.
- Produces: `const renameRetryWindow = time.Second` and `const renameRetryPause = 5 * time.Millisecond` in `boardref.go`.

- [ ] **Step 1: Write the failing tests** in `renamerefused_windows_test.go`. Use `testrepo.New`, `create`, `openRepo`, `closeRepo`, `setLabels`, `labelsOf` from `process_test.go`. The ref file is `filepath.Join(dir, ".git", "refs", "tasker", "data")`.

```go
// A reader holding the ref open for 100ms delays the rename; the write still lands.
func TestWriteWaitsForAReaderOfTheRef(t *testing.T)
// f, _ := os.Open(ref); go func(){ time.Sleep(100*time.Millisecond); f.Close() }()
// r.SetLabels(id, []string{"x"}) in this goroutine: want nil error, labelsOf(...) contains "x"

// A read-only ref keeps refusing the rename: the write gives up with the rename error.
func TestWriteGivesUpOnARefThatStaysLocked(t *testing.T)
// os.Chmod(ref, 0o444); t.Cleanup(chmod back 0o644)
// start := time.Now(); err := SetLabels(...)
// want: err != nil; errors.As(err, new(*os.LinkError)); !strings.Contains(err.Error(), "kept changing")
// want: time.Since(start) < 3*time.Second
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/gitbug/ -run 'TestWriteWaitsForAReaderOfTheRef|TestWriteGivesUpOnARefThatStaysLocked' -count=1`
Expected: `TestWriteWaitsForAReaderOfTheRef` FAILs with `rename ...data.lock ...data: Access is denied`. The second may already pass. That's fine: it guards the retry's limit.

- [ ] **Step 3: Implement `renameRefused`** in the two build-tagged files. Use `errors.As` for `*os.LinkError`, then `errors.Is(le.Err, windows.ERROR_ACCESS_DENIED) || errors.Is(le.Err, windows.ERROR_SHARING_VIOLATION)`. `golang.org/x/sys` moves from indirect to direct in `go.mod` (`go mod tidy`).

- [ ] **Step 4: Retry in `boardRef.move`.** Keep calling `b.git.UpdateRef` while `renameRefused(err)`, `ctx.Err() == nil` and less than `renameRetryWindow` has passed since the first try. Wait `renameRetryPause` between tries, and return as soon as `ctx` is done. Return the last error unchanged. The `interrupt.Hold` and `duringMove` call stay where they are, so both happen once per `move`, not once per try. Extend `move`'s doc comment with a sentence on the retry.

- [ ] **Step 5: Run the package, then the whole suite**

Run: `go test ./internal/gitbug/ -count=1`, then `go test ./internal/gitbug/ -run TestTwoProcesses -count=10`, then `go test ./...`
Expected: all PASS. All ten `TestTwoProcesses` runs pass.

- [ ] **Step 6: Commit**

```bash
git add internal/gitbug/renamerefused_windows.go internal/gitbug/renamerefused_other.go internal/gitbug/renamerefused_windows_test.go internal/gitbug/boardref.go go.mod go.sum
git commit -m "gitbug: retry a board ref rename Windows refuses while the ref is read (d4/4d1b2d6)"
```
Then: `go run ./cmd/tasker review d4/4d1b2d6`.

---

### Task 2: An editor that isn't on PATH gets Git's vim on Windows, or a hint (aa2/da6f94e)

Git for Windows' `usr\bin\vi` is a `#!/bin/sh` script (`exec vim "$@"`), and Windows can't run a script directly. So even when that folder is on PATH, tasker can't start `vi` itself. What it can start is `vim.exe`, which sits next to it: `<exec-path>/../../../usr/bin/vim.exe`, where `git --exec-path` is `C:/Program Files/Git/mingw64/libexec/git-core`.

**Files:**
- Modify: `internal/editor/editor.go`
- Create: `internal/editor/gitvim_windows.go`, `internal/editor/gitvim_other.go`
- Test: `internal/editor/editor_test.go`, `internal/editor/gitvim_windows_test.go`

**Interfaces:**
- Consumes: nothing new. `Command(dir string) ([]string, error)` keeps its signature. `internal/cli/tui.go:49` and `internal/cli/editor.go:24` call it at resolve time, so the TUI holds the error before the first key press.
- Produces: `func gitVim(dir string) (string, bool)`. On Windows it is the path of Git's `vim.exe` when that file exists. Elsewhere it is always `"", false`.
- Produces: `func vimBesideExecPath(execPath string) string` (Windows file only): `filepath.Join(execPath, "..", "..", "..", "usr", "bin", "vim.exe")`, cleaned.

- [ ] **Step 1: Write the failing tests**

In `editor_test.go`. Set up the environment the way `TestCommandFollowsGitsOrder` does: `testrepo.New`, and unset `GIT_EDITOR`/`VISUAL`.

```go
// A program that is not on PATH fails at resolve time, with the way out.
func TestCommandNamesAMissingEditor(t *testing.T)
// EDITOR=no-such-editor-4b1d; _, err := Command(dir)
// want err.Error() == `tasker: cannot find the editor "no-such-editor-4b1d"; set one with git config --global core.editor <command>`

// An absolute path, spaces and all, is kept as written.
func TestCommandKeepsAnAbsoluteEditor(t *testing.T)
// exe := filepath.Join(t.TempDir(), "my editor"+ext) (ext ".exe" on Windows), written 0o755
// git config core.editor "'"+exe+"' -w"; want Command == []string{exe, "-w"}
```

In `gitvim_windows_test.go` (`//go:build windows`, package `editor`):

```go
func TestVimBesideExecPath(t *testing.T)
// vimBesideExecPath(`C:\Program Files\Git\mingw64\libexec\git-core`) == `C:\Program Files\Git\usr\bin\vim.exe`

// Git's default vi, with only git.exe's folder on PATH, becomes Git's vim.exe.
func TestCommandFallsBackToGitsVim(t *testing.T)
// git, _ := exec.LookPath("git"); PATH = filepath.Dir(git); EDITOR=vi
// skip unless vimBesideExecPath(git --exec-path) exists
// want Command == []string{that path}
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/editor/ -count=1`
Expected: `TestCommandNamesAMissingEditor` FAILs (Command returns no error), and `TestCommandFallsBackToGitsVim` FAILs (it returns `["vi"]`). `TestVimBesideExecPath` FAILs to compile until Step 3.

- [ ] **Step 3: Implement.** After `Split`, `Command` checks `argv[0]` with `exec.LookPath`. If that succeeds, `argv` is returned unchanged. If it fails and `argv[0] == "vi"`, `gitVim(dir)` replaces `argv[0]` when it finds the file. Otherwise `Command` returns the hint error above, with the exact text from the test. `gitVim` runs `git --exec-path` in `dir`, the same way `Command` runs `git var`. Update `Command`'s doc comment.

- [ ] **Step 4: Run the package, then the suite**

Run: `go test ./internal/editor/ -count=1`, then `go test ./...`
Expected: PASS. CLI and TUI tests that stub `runEditor` or `Options.Editor` are unaffected. If one breaks because it relied on a missing editor resolving without an error, fix that test's setup, not the check.

- [ ] **Step 5: Commit**

```bash
git add internal/editor/
git commit -m "editor: Git for Windows' vim when vi is not runnable; a hint when no editor is found (aa2/da6f94e)"
```
Then: `go run ./cmd/tasker review aa2/da6f94e`.

---

### Task 3: mcp install's PATH check compares files, not path strings (c5/c8d50bf)

**Files:**
- Modify: `internal/cli/mcpinstall.go` (`sameFile`, `pathWarning`)
- Test: `internal/cli/mcpinstall_test.go`, `internal/cli/mcpinstall_windows_test.go`

**Interfaces:**
- Consumes: the test seams `lookTasker`, `selfExecutable`, and `stubTasker`/`runInstall`/`tempFile` from `mcpinstall_test.go`.
- Produces: the warning `tasker: warning: cannot tell whether tasker on PATH (<onPath>) is this binary: <err>`.

- [ ] **Step 1: Write the failing tests.** Add two cases to `TestMcpInstallPathCheck`:

```go
// "hard link": hard := filepath.Join(t.TempDir(), "tasker"); os.Link(self, hard) == nil → check("hard link", hard, nil, "")
// "unknown self": selfExecutable = func() (string, error) { return "", errors.New("boom") }
//   want stderr "tasker: warning: cannot tell whether tasker on PATH (" + other + ") is this binary: boom\n"
```

In `mcpinstall_windows_test.go` (`//go:build windows`):

```go
// An 8.3 short name of this binary is this binary.
func TestMcpInstallPathCheckShortName(t *testing.T)
// short := syscall.GetShortPathName of self; t.Skip if short == self (8.3 names off on this volume)
// stubTasker(t, short, nil, self); want no warning
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/cli/ -run 'TestMcpInstallPathCheck' -count=1`
Expected: FAIL on "hard link" (a "not this binary" warning appears) and on "unknown self" (no warning). The short-name test FAILs or skips.

- [ ] **Step 3: Implement.** `sameFile` runs `os.Stat` on both paths and returns `os.SameFile` when both stats succeed. Only when a stat fails does it fall back to today's `EvalSymlinks` + `Clean` + `EqualFold` comparison. In `pathWarning`, a `selfExecutable` error returns the new warning (with no fix command) instead of `"", ""`.

- [ ] **Step 4: Run the package, then the suite**

Run: `go test ./internal/cli/ -count=1`, then `go test ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/cli/mcpinstall.go internal/cli/mcpinstall_test.go internal/cli/mcpinstall_windows_test.go
git commit -m "mcp install: compare the PATH tasker by file identity; warn when this binary is unknown (c5/c8d50bf)"
```
Then: `go run ./cmd/tasker review c5/c8d50bf`.

---

### Task 4: setup-tasker's Windows commands, tried on a real system (u3/df5d28e, q3/5423037, m8/bd7b40a)

This task has no Go code. The plan fixes the experiments and how to decide from their results. The skill text follows whatever the runs show. Do every experiment in a scratch folder with `GIT_CONFIG_GLOBAL` pointed at a scratch file, so the user's own `~/.gitconfig` is never written. Run each PowerShell experiment twice: under `pwsh` (7.6) and under `powershell.exe` (5.1).

**Files:**
- Modify: `skills/setup-tasker/SKILL.md` (§1 The tasker binary, §3 The MCP server, §5 Log views)
- Modify: `skills/skills_test.go` only if a rule below needs pinning

- [ ] **Step 1: u3. Every tasker on PATH.** Put two `tasker.exe` copies in two scratch folders at the front of `$env:Path`. Run `where.exe tasker` and `Get-Command tasker -All`. Also run `uv tool list` and `pipx list` if they are installed. If they aren't, record that.
Record: `go run ./cmd/tasker comment u3/df5d28e "<commands, versions, outputs>"`.

- [ ] **Step 2: q3. Quoting.** In a scratch repo that has a board (`go run ./cmd/tasker new x`), write each alias below with the skill's own form, `git config --file <scratch> alias.<name> '<value>'`, quoted for the shell. Read it back with `--get`.
  - `lgq` = `log --format='%h %s' --exclude=refs/tasker/* --all` (holds `'`; PowerShell doubles it as `''`)
  - `lgd` = `log --format="%h %s" --exclude=refs/tasker/* --all` (holds `"`)
  - `lgx` = `!git log --oneline '--exclude=refs/tasker/*' --all` (a `!` alias)
  Then run `git lgq`, `git lgd` and `git lgx`. None of them may list a `tasker:` board commit.
Record: `go run ./cmd/tasker comment q3/5423037 "<each shell × alias: read-back ok?, board hidden?>"`.

- [ ] **Step 3: m8. claude mcp get.** Run `claude mcp get tasker`, and `claude mcp get no-such-server`. Record the exact output, the format of the scope line, and the exit codes.
Record: `go run ./cmd/tasker comment m8/bd7b40a "<outputs>"`.

- [ ] **Step 4: Edit SKILL.md to match the results.**
  - §1: say that `where.exe tasker` already lists every match, so it is the Windows form of `which -a tasker`. Say that `uv tool list` and `pipx list` are the same commands on Windows.
  - §5: if Step 2 showed that 5.1 mangles a value holding `"`, add one sentence: under Windows PowerShell 5.1, write such an alias from Git Bash (`bash -c '…'` with the POSIX quoting), or from PowerShell 7.3+. If both shells passed, say nothing new. Fix any form that failed.
  - §3: correct the wording of "registered with the command…" and "the scope `claude mcp get` printed" if the real output differs.

- [ ] **Step 5: Run the suite**

Run: `go test ./skills/ ./...`
Expected: PASS. The existing pins still hold: `## 5. Log views`, `--exclude=refs/tasker/*`, `alias.lga`, and no bare `--exclude=refs/tasker`.

- [ ] **Step 6: Commit**

```bash
git add skills/
git commit -m "skills: setup-tasker's Windows forms as tried on a real system (u3/df5d28e, q3/5423037, m8/bd7b40a)"
```
Then: `go run ./cmd/tasker review u3/df5d28e q3/5423037 m8/bd7b40a`.
