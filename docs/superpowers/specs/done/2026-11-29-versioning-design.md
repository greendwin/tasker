# Versioning, change notes and prepare-release — design

## Intent

`tasker --version` prints `dev` even for a local `go install ./cmd/tasker` of a
tagged release. Tags `v0.1.0` (`1def538`) and `v0.2.0` (`2a8fb62`) now exist. We
want the binary to report the version the tags give it, a change log covering
both releases, and a project skill that prepares the next release.

## Goals

- `tasker --version` reports the version Go stamps into the binary from git tags.
- `CHANGELOG.md` with sections for 0.2.0 and 0.1.0, rebuilt from history.
- `.claude/skills/prepare-release/` for this Go repo.

## Non-goals

- Release automation in CI, binaries on GitHub releases, `-ldflags` build scripts.
- Changing how tasker is installed.

## Anti-goals

- A version written in two places (source and tag) that can disagree.
- A skill that commits, tags or pushes on its own.

## Approaches

- **A. The tag is the version (chosen).** Read `debug.ReadBuildInfo().Main.Version`.
  Go 1.24+ stamps it from VCS tags in local builds as well as `go install …@vX.Y.Z`.
  It can't drift from the tags. The trade-off is that untagged builds show a
  pseudo-version such as `0.2.1-0.20261129210407-f63d96ac7b80`, plus `+dirty`
  when the tree has uncommitted changes.
- **B. A version constant bumped by the skill.** Always clean, but every commit
  after a release still claims that release, and the constant can drift from the
  tags. Rejected.
- **C. `-ldflags -X`.** Neither plain `go install` nor `@latest` passes it, so it
  would still print `dev`. Rejected.

## Design

### `--version`

- Replace `const version = "dev"` in `internal/cli/root.go` with a value derived from
  build info. Output stays `tasker <version>`.
- A small pure function maps the stamped string to what's printed:
  - `v0.2.0` → `0.2.0` (strip the leading `v`)
  - pseudo-versions and `+dirty` are passed through, minus the `v`
  - `(devel)`, empty, or no build info → `dev`
- Table tests cover the mapping. The `ReadBuildInfo` call itself stays a thin wrapper.

### `CHANGELOG.md`

- At the repo root. Newest first, one `## X.Y.Z — YYYY-MM-DD` section per release,
  with the date taken from the tagged commit.
- User-facing bullets, not commit subjects. Related commits are collapsed into one
  bullet, internal churn is dropped, and fixes are grouped.
- `0.1.0` covers everything up to `v0.1.0`. `0.2.0` covers `v0.1.0..v0.2.0`, including
  the mcp-tasker migration guide.
- The README gets a one-line link to it.

### `prepare-release` skill

This is mcp-tasker's skill adapted to Go. Because the tag sets the version, a
"bump" here means writing a CHANGELOG section and printing the tag command.

1. **Pre-flight:** the tracked tree is clean and the branch is `main`. Otherwise ask
   before proceeding.
2. **Baseline:** the highest stable `vX.Y.Z` tag. If there's none, stop.
3. **Commits:** `git log --no-merges <baseline>..HEAD`. If there are none, stop.
4. **Version:** semver as applied to 0.x: breaking changes or new user-visible
   features → minor, fixes and internal-only work → patch. An optional argument
   (`major|minor|patch|X.Y.Z`) overrides this. Refuse a version that isn't greater
   than the baseline or is already tagged.
5. **Draft:** a CHANGELOG section in the house style, calibrated from the existing
   sections.
6. **README drift:** only where this release's commits changed a user-facing surface
   the README documents.
7. **Write** `CHANGELOG.md` and any README edits. No other files.
8. **Check:** `go vet ./...` and `go test ./...`. Retry once if the failure was
   caused by the skill's own edits, otherwise stop.
9. **Report:** commits, the chosen version and why, the notes written, and the
   commands to run yourself (`git add`, `git commit -m "chore: release vX.Y.Z"`,
   `git tag -a vX.Y.Z -m "tasker X.Y.Z"`, `git push`, `git push origin vX.Y.Z`).

**Resume on re-run:** if CHANGELOG already has a section newer than the highest tag,
skip to step 8.

The skill never runs mutating git commands, never edits `go.mod`/`go.sum`, and never
touches CI configuration.

## Left to the builder

- The exact wording of the 0.1.0 and 0.2.0 bullets.
- Where the README link goes.
- Whether the version helper lives in `root.go` or a new `version.go`.
