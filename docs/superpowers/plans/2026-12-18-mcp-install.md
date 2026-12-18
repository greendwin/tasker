# tasker mcp install Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `tasker mcp install [--user|--project]` prints how to register the server, and `tasker mcp` serves (refusing every call) where no git repository is found.

**Architecture:** A cobra subcommand under `mcp` in `internal/cli/mcpinstall.go`, with the PATH look-up behind package variables for tests. The server gains a board-less mode: `mcpserver.NewWithoutBoard(err, version)` registers every tool and `do` returns the stored error; `runMcp` picks it when opening fails with git-bug's `repository.ErrNotARepo`.

**Tech Stack:** Go, cobra, go-sdk v1.9.1 (`mcp`), git-bug v0.12 (`repository.ErrNotARepo`).

**Spec:** docs/superpowers/specs/2026-12-18-mcp-install-design.md

## Global Constraints

- `install` never runs `claude` and never writes a file; it does not open the board.
- The printed command always names bare `tasker`.
- Scope flags `--user` and `--project` are mutually exclusive.
- PATH check warnings go to stderr through `printWarning`; exit status stays 0.
- Windows: `exec.LookPath`, compare after `filepath.EvalSymlinks` + `filepath.Clean` (case-insensitive compare via `strings.EqualFold` on Windows); no shell grep in tests or code.
- Only `repository.ErrNotARepo` turns into the board-less server; every other open failure exits 1 as today.

## Review Focus

- `tasker` on PATH is a symlink to the running binary (`go install` into a symlinked bin dir) → no warning. Test: `TestMcpInstallPathCheck` "symlink" case.
- `install` run outside any git repository → prints normally (it must not open the board). Test: `TestMcpInstallOutsideRepo`.
- Both `--user` and `--project` → refused by cobra with exit 1. Test: `TestMcpInstallScopes` "both".
- Session started in a subfolder of a repository → server opens the board normally (existing parent search); unchanged, covered by gitbug tests.
- A tool call in the board-less server → tool error with the full message, not a crash on the nil app. Test: `TestWithoutBoardRefusesEveryTool`.

---

### Task 1: `tasker mcp install` (e7/d6d4a9e)

**Files:**
- Create: `internal/cli/mcpinstall.go`
- Modify: `internal/cli/mcp.go` (add the subcommand)
- Test: `internal/cli/mcpinstall_test.go` (package `cli`, internal: it sets the seams)

**Interfaces:**
- Produces: `func newMcpInstallCmd(e *env) *cobra.Command`; package vars `lookTasker = func() (string, error) { return exec.LookPath("tasker") }` and `selfExecutable = os.Executable`.

- [ ] **Step 1: Write the failing tests**

`TestMcpInstallScopes` (table, seams set so PATH matches → no warning; stdout exact):
- `install` → `claude mcp add tasker -- tasker mcp\n`
- `install --user` → `claude mcp add --scope user tasker -- tasker mcp\n`
- `install --project` → starts with `claude mcp add --scope project tasker -- tasker mcp\n`, and contains the `.mcp.json` block below (exact), introduced by a line saying it is the file to commit instead
- `install --user --project` → exit 1, stderr starts with `tasker:` / cobra's "if any flags in the group" error, stdout empty
- `install extra` → exit 1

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

`TestMcpInstallPathCheck` (temp dir files; stdout always the plain command, exit 0):
- "same": look-up and executable return the same file → stderr empty
- "symlink": look-up returns a symlink to the executable (skip when `os.Symlink` fails, e.g. Windows without privilege) → stderr empty
- "other": different files → stderr is one `tasker: warning:` line containing both paths and `the client will start`
- "missing": look-up returns `exec.ErrNotFound` → stderr `tasker: warning:` line containing `go install github.com/greendwin/tasker/cmd/tasker@latest`

`TestMcpInstallOutsideRepo`: run in `t.TempDir()` (no git) → exit 0, stdout the plain command.

- [ ] **Step 2: Run to see them fail**

Run: `go test ./internal/cli -run TestMcpInstall`
Expected: FAIL (unknown command "install").

- [ ] **Step 3: Implement `newMcpInstallCmd` in `internal/cli/mcpinstall.go`**

`Use: "install"`, `Short: "Print how to register tasker mcp with Claude Code"`, `Long` explains the three scopes and the PATH check; `cobra.NoArgs`; bool flags `user`, `project` with `MarkFlagsMutuallyExclusive`. Writes to `e.stdout`; never calls `e.open`. PATH check: `sameFile(a, b string) bool` resolving both with `filepath.EvalSymlinks` then `filepath.Clean` (EqualFold on `runtime.GOOS == "windows"`); a resolve error counts as different. Register with `cmd.AddCommand(newMcpInstallCmd(e))` in `newMcpCmd`.

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/cli -run 'TestMcp'`
Expected: PASS (including the existing `TestMcpRefusesArguments`: `mcp extra` must still exit 1).

- [ ] **Step 5: Commit**

```bash
git add internal/cli/mcp.go internal/cli/mcpinstall.go internal/cli/mcpinstall_test.go
git commit -m "mcp: tasker mcp install prints the claude mcp add command"
```

### Task 2: server outside a repository; docs (g5/ebe6ef6)

**Files:**
- Modify: `internal/mcpserver/server.go`, `internal/cli/mcp.go`, `README.md`, `CHANGELOG.md`
- Test: `internal/mcpserver/server_test.go`, `internal/cli/mcp_internal_test.go`

**Interfaces:**
- Produces: `func NewWithoutBoard(err error, version string) *Server` in mcpserver; in cli, package var `mcpTransport = func() mcp.Transport { return &mcp.StdioTransport{} }`.

- [ ] **Step 1: Write the failing tests**

`TestWithoutBoardRefusesEveryTool` (mcpserver): server from `NewWithoutBoard(errors.New("tasker: not a git repository: X, or any of its parents"), "test")` over in-memory transports; `ListTools` returns the same tool names as a normal server; calling `list_tasks` `{}` and `create_task` `{"title":"t"}` each gives `IsError` with that exact text.

`TestMcpOutsideRepoServes` (cli internal): `mcpTransport` replaced by the server half of `mcp.NewInMemoryTransports()` (restore with `t.Cleanup`); run `mcp` with dir `t.TempDir()` in a goroutine; the client lists tools, calls `list_tasks`, gets `IsError` with text starting `tasker: not a git repository:`; closing the client ends the command with exit 0.

- [ ] **Step 2: Run to see them fail**

Run: `go test ./internal/mcpserver ./internal/cli -run 'WithoutBoard|OutsideRepo'`
Expected: FAIL (undefined `NewWithoutBoard`; `mcp` exits 1 outside a repo).

- [ ] **Step 3: Implement**

`Server` gets `openErr error`; `NewWithoutBoard` registers the same tools with a nil app; `do` returns `openErr` first when set (before touching `s.a`). In `runMcp`: when `e.openWatching()` fails with `errors.Is(err, repository.ErrNotARepo)`, serve `mcpserver.NewWithoutBoard(err, buildVersion())` (no app to close); else return err. Both paths use `mcpTransport()` and the existing signal handling.

- [ ] **Step 4: Docs**

README MCP section: lead with `tasker mcp install` and its three scopes (one line each, as the spec lists them), the PATH warning, that user scope works in any repository (the server finds the repository from the session's folder) and that outside one every call is refused; keep the manual `.mcp.json` below. CHANGELOG Unreleased: one bullet for `tasker mcp install` and the board-less server.

- [ ] **Step 5: Verify**

Run: `gofmt -l .` (nothing outside .superpowers), `go vet ./...`, `go test ./...`, `go test -race ./internal/mcpserver ./internal/cli -run 'Mcp|WithoutBoard'`.
Expected: all PASS. Then a real check: `go build -o /tmp/tk ./cmd/tasker`, and in a non-git temp dir pipe an `initialize` request into `/tmp/tk mcp` → it answers instead of exiting 1.

- [ ] **Step 6: Commit**

```bash
git add internal/mcpserver/server.go internal/mcpserver/server_test.go internal/cli/mcp.go internal/cli/mcp_internal_test.go README.md CHANGELOG.md
git commit -m "mcp: serve outside a repository, refusing each call; document tasker mcp install"
```
