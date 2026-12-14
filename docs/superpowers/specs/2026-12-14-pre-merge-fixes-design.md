# Pre-merge fixes for the pre-release wave — design

Date: 2026-12-14. Status: draft. Size: small changes.

## Intent

Branch `pre-release-wave` (story a3/4db3ed2) is in review. Before it merges, fix the one
behaviour it made worse (a signal during a TUI write) and finish three of its own promises:
the 40-hex refs line, clean test output, and the upgrade's edge cases.

## Goals

- **a2/39759ef, a signal during a TUI write.** The TUI's writes run inside bubbletea's
  Update. bubbletea already catches SIGINT and SIGTERM and quits only after the running
  Update, restoring the terminal; the interrupt hold must not exit before it. While the TUI
  runs, a held signal ends the hold quietly (no exit, no notice) and bubbletea quits as it
  did before the branch. A second signal during a hold still exits at once, so a hung write
  never traps the user; the terminal may then stay raw. Outside the TUI nothing changes.
- **i3/2abe2e6, 40-hex refs when there is nothing to upgrade.** `UpgradeResult.Outdated` is
  filled for every result state, and `printUpgrade` prints the "Left as they are" line after
  "Nothing to upgrade" and "already on the board" too.
- **e2/717b908, interrupt test hooks.** `FakeForTest` sends the notice to `io.Discard` and
  restores `stderr`; its `restore` panics if a hold is still open, so a leaked hold fails
  the test; its doc says the seams are package state, so tests using them must not run in
  parallel. `TestNoHoldOutsideWrites` keeps only its useful part (notify then stop around
  `Hold()()`), renamed to say so.
- **x4/3a04f92, upgrade tidy-ups.**
  - The stale-backup cleanup also removes `backup-*.tmp.lock` (git bundle's lock file).
  - The p6 message names what is wrong: no id configured (the config read failed or is
    empty) reads differently from several identities set, and neither prints an empty id.
  - A test pins that an x509-signed commit (`-----BEGIN SIGNED MESSAGE-----` in `gpgsig`)
    ends in `SignedError`, as SSH does.
  - `bundleHook` stays a no-op function: simpler to call than a nil check. Closed by this
    decision.

## Non-goals

- m3/862718f (a signal during an earlier write of a multi-write command), k9/52424c0
  (read-back tidy-ups), w8/5bf97d1 (CHANGELOG, done by prepare-release), i9/4322d8f.

## Approaches (a2)

1. **The TUI tells the hold that its caller quits (chosen).** A call in `interrupt`, made
   by `runTUI` before the program starts and undone when it returns, switches the held
   exit off. Small, keeps bubbletea's graceful shutdown, keeps the second-signal escape.
2. `tea.WithoutSignalHandler` and the hold restores the terminal before exiting: needs a
   terminal hook in `interrupt`, and a SIGTERM outside a write would kill the TUI with the
   terminal raw. Dropped.
3. No hold in the TUI at all: a signal during a hung write could then never end the
   process, since bubbletea's queue waits behind the hung Update. Dropped.

## Constraints

- Builds and behaves on Windows: `os.Interrupt` and `syscall.SIGTERM` only.
- Suite under both storages; error values start with `tasker: `.
- Commits name tickets as alias/id and never change a ticket's status.

## Left to the builder

- The name of the interrupt call (e.g. `CallerExits() (restore func())`) and how a test
  shows the TUI path neither exits nor prints during a held signal.
- Exact wording of the two p6 messages.
