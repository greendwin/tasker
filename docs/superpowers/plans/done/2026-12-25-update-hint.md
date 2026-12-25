# Update hint Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** a sync tells the user when a newer tasker is released, asking at most once a day.

**Architecture:** `internal/update` owns the request, the kept answer, the setting and the version comparison, behind two calls: `Known` (no network) and `Check` (one request when a day has passed, then the same answer). `internal/cli` runs a check beside each sync, words the hint, and hands the TUI a function that returns the newer version; `internal/tui` only draws it.

**Tech Stack:** Go 1.26, `golang.org/x/mod` v0.42.0 (`semver`, `module`).

**Spec:** `docs/superpowers/specs/2026-12-25-sync-completion-design.md` §S4

## Global Constraints

- `internal/update` is the only non-test user of `net/http`.
- One HTTPS request to `https://github.com/greendwin/tasker/releases/latest`, redirect not followed; 2 seconds at most, from the start of the sync. Failure is silent.
- Nothing about the user or the repository is sent.
- The kept file is `tasker/update.json` in the user's cache folder; an unreadable one counts as none.
- A build of a checkout never checks or hints: `dev`, a pseudo-version, or `+dirty`.
- Tests use no outside network. Tests are `t.Parallel()` unless they swap a seam or set env.
- Never run `tasker done`.

## Review Focus

- The cache folder cannot be written: no request at all, or every sync would send one (Task 1)
- An attempt time in the future, after a clock change, does not switch checks off for good (Task 1)
- A tag or a kept version that is not a version, such as one with escape sequences, is never printed (Task 1)
- `tasker sync` whose standard error is not a terminal sends nothing, since nobody would see the hint (Task 2)
- A sync that failed is not held up by the check (Task 2)

---

### Task 1: `internal/update`

**Files:**
- Create: `internal/update/update.go`, `internal/update/update_test.go`
- Modify: `go.mod`

**Interfaces:**
- Produces: `type Checker struct { Current, Dir, File, URL string; Now func() time.Time }` (`Dir`: where git reads the setting; empty `File`, `URL` and nil `Now` mean the real ones); `func (c Checker) Known() string`; `func (c Checker) Check(ctx context.Context) string`. Both return the newer version without its `v`, or `""`. `const Latest` is the releases address.

- [x] **Step 1: Write the failing tests**, against an `httptest` server that redirects to `/greendwin/tasker/releases/tag/<tag>` and counts requests:
  - `TestCheckCompares`: running 0.7.1 with v0.8.0, v0.7.1 and v0.7.0 latest gives `0.8.0`, `""`, `""`; running 0.8.0-rc.1 with v0.8.0 gives `0.8.0`, with v0.7.1 `""`.
  - `TestCheckoutNeverAsks`: `dev`, a pseudo-version, `0.7.1+dirty` and `""`: no request, and no hint from a kept version either.
  - `TestCheckOncePerDay`: a second check within 24 hours sends nothing and still answers from the file; one after 24 hours asks; so does one whose kept time is in the future.
  - `TestFailedCheckCountsAsTheDays`: a server that answers 500, one that redirects elsewhere, and one that hangs past the limit: `""` or the version kept before, and no second request that day. The hanging one returns within the limit.
  - `TestCheckSetting`: `tasker.updateCheck` `false`, `0` and `maybe` switch it off; `true` and unset do not.
  - `TestDamagedFile`: counts as none; a kept version that is no version is not returned.
  - `TestCheckNeedsTheFile`: with a file that cannot be written, no request.
- [x] **Step 2: Run** `go test ./internal/update`; expect a build failure.
- [x] **Step 3: Implement.** The attempt is written (temporary file, then rename) before the request, keeping the version known so far. The setting is `git config --type=bool --get tasker.updateCheck` in `Dir`: exit 1 is unset, any other failure is off.
- [x] **Step 4: Run** `go test ./internal/update`; expect PASS.
- [x] **Step 5: Commit** `update: ask once a day whether a newer tasker is released`.

### Task 2: The hint in the CLI and the TUI

**Files:**
- Create: `internal/cli/update.go`, `internal/cli/update_test.go`
- Modify: `internal/cli/sync.go`, `internal/cli/tuisync.go`, `internal/cli/tui.go`, `internal/tui/{model,refresh,sync,keywindow}.go`, `README.md`, `CHANGELOG.md`
- Test: `internal/tui/sync_test.go`, `internal/tui/keywindow_test.go`

**Interfaces:**
- Consumes: `update.Checker`.
- Produces: in `tui`, `type NewVersion struct { Version, Get string }` and `Options.NewVersion func() NewVersion`, asked at start and after each sync; in `cli`, the seam `newUpdateChecker func(dir string) update.Checker`.

- [x] **Step 1: Write the failing tests:**
  - `TestSyncPrintsTheUpdateHint`: standard error ends with `tasker 0.8.0 is available (this is 0.7.1): go install github.com/greendwin/tasker/cmd/tasker@latest`; with the link-time stamp set, the releases address in place of the command.
  - `TestSyncUpdateHintNeedsATerminal`: no request and no hint. The same for `--status`.
  - `TestFailedSyncDoesNotWaitForTheCheck`: with a hanging server a failing sync returns well under the limit and hints nothing.
  - `TestTUINewVersion`: known from the file without a request before any sync; asked for by F5's sync.
  - TUI: `0.8.0 available` last in `TestStatusBarOrder`; the key window's edge `0.7.1 · 0.8.0: go install …@latest` in full at 80×24, `0.7.1 · 0.8.0 available` where that does not fit.
- [x] **Step 2: Run** `go test ./internal/cli ./internal/tui`; expect failures.
- [x] **Step 3: Implement.**
- [x] **Step 4: Run** `go vet ./... && go test ./...`; expect PASS. Once by hand, a check against the real address.
- [x] **Step 5: Document** the hint, the request and `git config --global tasker.updateCheck false` in README §Sharing the board, the sync help and the changelog.
- [x] **Step 6: Commit** `cli, tui: say when a newer tasker is released`.
