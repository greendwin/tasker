# Pre-release CI wave — design

Date: 2026-12-19. Status: approved. Size: small changes.

## Intent

The release CI from Slice 1 of `2026-12-19-setup-tasker-design.md` (j3/04609b2) has never
published anything, and CI has only ever run on Linux while the release ships Windows and
macOS binaries. This wave fixes the release/CI follow-ups its review left, runs the tests
on all three systems, and proves `release.yml` with a pre-release tag before 0.6.0.

## Goals

### CI matrix

- `ci.yml` runs `go vet ./...` and `go test ./...` on `ubuntu-latest`, `windows-latest`
  and `macos-latest`, `fail-fast: false`. `defaults: run: shell: bash` on every runner.
- Small Windows or macOS failures the first matrix run uncovers are fixed in this wave.
  A failure that needs real design work is skipped on that OS with a `t.Skip` naming a
  new ticket filed under `y0: release and CI`, so the wave ends green.
- No `.gitattributes` and no `core.autocrlf` override: Go drops CR from raw string
  literals and the repo has no testdata fixtures. A line-ending failure is fixed in the
  test.
- `ci.yml` also runs `on: workflow_call`; `release.yml`'s test job becomes
  `uses: ./.github/workflows/ci.yml`, so a tag is tested on the same matrix and the
  release job still `needs` it.

### Release and CI tickets

- **k6** — `release.yml` triggers on tags `'v[0-9]+.[0-9]+.[0-9]+*'`: `v0.6.0` and
  `v0.6.0-rc.1` start a release, `vnext` does not.
- **r5** — `ci.yml` keeps `push` on every branch and `pull_request`; its job runs on a
  `pull_request` event only when the PR comes from a fork:
  `if: github.event_name != 'pull_request' || github.event.pull_request.head.repo.full_name != github.repository`.
  Branch pushes stay the main CI signal (branches are merged locally, PRs are rare).
- **x9** — `.goreleaser.yaml` sets `release.replace_existing_artifacts: true`, so
  re-running a release job that died mid-upload succeeds. prepare-release's final output
  says so in one line.
- **y1** — the three tests skipped with "the pre-receive hook is a shell script" run on
  Windows (Git for Windows runs hooks through its own sh). If the Windows runner shows the
  hook does not run, the skips return and y1 records what CI showed.

### Pre-release promotion in prepare-release

- Cutting `X.Y.Z` when the newest CHANGELOG section is a pre-release of the same
  `X.Y.Z` (`## X.Y.Z-rc.N — <date>`, tagged): rename that heading to
  `## X.Y.Z — <today>` and add bullets only for commits since that pre-release tag. One
  section per version, so the 0.6.0 release page carries every 0.6.0 bullet. The same
  rule applies to `rc.2` after `rc.1`.
- This ships before the rc is cut.

### Release sequence (after merge, by the user)

1. prepare-release cuts `v0.6.0-rc.1`; the user pushes `main` and the tag.
2. The release page shows a pre-release with six archives and `checksums.txt`.
3. prepare-release cuts `v0.6.0` by promotion; the user pushes it.

## Non-goals

- l9/a094b96 supply-chain hardening (SHA-pinned actions, signing, SBOM): an open question.
- i9/4322d8f's manual upgrade with an interrupt and a rerun on Windows: CI runs the
  automated tests only. i9 gets a comment and stays open.
- No CHANGELOG bullets from this wave: CI work is invisible to users; the release-binaries
  bullet comes from j3's commits when prepare-release cuts the rc.

## Process

- Branch `release-ci-fixes`; the agent pushes this branch (never `main`, never a tag) to
  run CI. Executed inline by one agent: each task is push → wait for runners → fix.
