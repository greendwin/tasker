# Pre-release wave — design

Date: 2026-12-10. Status: approved. Size: small changes.

## Intent

The next release after 0.4.0 ships `tasker upgrade` and the experimental board
(`tasker.storage=board`). This repository, the only one on the old storage, has been
upgraded. Before the release, this wave fixes the real issues a 0.4.0 user meets after
updating, and closes the easy fixes in one batch. Hardening the upgrade's resume paths
waits for a later version.

## Goals

**Real issues**

- **q7/f6ddc3b, Ctrl+C during a write.** While tasker writes, SIGINT and SIGTERM are
  held: the hold covers each write and the scope's closing squash (End), never a whole
  command, since `new -e` opens $EDITOR between writes. The write finishes, then tasker
  exits as interrupted (exit status 130 for SIGINT). A signal during one write of several
  stops the command when that write's hold ends: the later writes and the squash do not
  run, and Heal repairs the separate commits, as before. Outside a write the signal acts
  at once, as today. Never held while tasker waits for the user ($EDITOR, a confirm
  prompt). Covers both storages and the upgrade's ref writes.
- **p6/899daae, unreadable own identity.** When the upgrade's merge stops because it cannot
  read the user's own identity (`git-bug.identity`), the error names that identity and the
  way out: repair it, or unset `git-bug.identity` and run `tasker upgrade` again. Still
  fails closed with nothing written.
- **t2/e400c49, SSH and x509 signatures.** The conversion reads each commit's raw header
  for `gpgsig`, so any signature, PGP or not, ends in the signed-history refusal
  (`SignedError`), not a raw read error.
- **e8/b883ba0, 40-hex old refs.** The upgrade leaves `refs/bugs/<40-hex>` refs (git-bug's
  outdated id format) as they are, and its output names them, so they do not vanish from
  `list` without a word. Decided here; the ticket's question is closed by this wave.

**Easy fixes**

- k2/9ade304: `gitOut` returns `strings.TrimSpace(gitRaw(...))`.
- w4/ee5840d: rewrap the listed prose lines of `2026-12-04-board-storage-design.md` to 93
  columns; tables and the tree diagram stay.
- q6/dad4b31: `TestErrorWinsOverWarning` requires the status to be exactly `boom`;
  `TestMoveDeleteFailedStoryIsDrawn` checks the surviving child is not headlined deleted.
- y4/1550861: drop `loadConfig`'s `filepath.Abs` if every caller passes an absolute path,
  else leave it with a comment.
- s9/2da01a5: move `ErrReadBack` out of `internal/app` (package `task`, or through
  `Source`) so `internal/tui` no longer imports app.
- b4/5b7443a: `OrderCategories` joins the write and reload errors (`errors.Join`); on a
  failed read-back `cat new`, `cat rename`, `cat rm`, category `order` and `edit` print
  the headline of what landed ("headlines yes, tree no").
- f8/0e321c7 and k8/67bd07a: the read-back plan's tidy-ups and test gaps, as listed.
- x5/bf432fe: the S4 test gaps, as listed, including `SignedError.IDs` keeping the
  namespace of each id.
- b2/a53b79f: a note in the finished S4 plan that the code added `Finished`.
- y5/0fdb403: the backup step removes stale `backup-*.tmp` files before it bundles.
- Docs: `CLAUDE.md` names the board as `refs/tasker/data`; the help text
  (`internal/cli/root.go`) and README say where tasks live for both storages. w1/64bdfaf
  stays open for Y5, when the board becomes the default.

## Non-goals

- The upgrade-resume hardening: t8/c976083, x3/22e3df5, s5/19b5d77, i0/493812f,
  v4/dda9a24, e9/899bb76, g3/96560ec, i9/4322d8f.
- Context cancellation through app and gitbug (that plumbing comes with sync, Y1).
- c3/87fe23f, the read-back headline bugs v2/84f5201, i1/cd69e41, s3/bfa7328, l1/b92ce43,
  and the move bugs o2/b263a52, w9/9ec15fa.
- Cutting the release itself (`prepare-release` runs after this wave).

## Approaches

- **q7:** holding the signal around writes (chosen: one place, small) versus
  `signal.NotifyContext` in the CLI root with a context threaded through app and gitbug
  in place of 15 `context.Background()` calls (cleaner cancellation, but it doubles the
  wave; sync needs it and will bring it). A hung write then ignores one Ctrl+C; a second
  signal or SIGKILL still ends it.
- **p6:** merging without the user's identity is not possible, since git-bug's
  `MergeAll` needs it, so only the error changes.
- The rest had one sensible way each.

## Left to the builder

- Where the hold sits (around the command scope from its first write to `End`, or
  around each ref update), as long as no wait for user input is held and a scope's
  squash is never cut off.
- Whether a second signal during a hold exits at once.
- Exact wording of the p6 error and of the e8 line.
