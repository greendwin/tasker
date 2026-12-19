# Release CI Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A pushed `v*` tag publishes a GitHub Release with tasker binaries for linux, darwin and windows × amd64/arm64 plus `checksums.txt`, and every push runs `go vet` and `go test`.

**Architecture:** GoReleaser (config in `.goreleaser.yaml`) builds and publishes from a GitHub Actions workflow triggered by tags; a second workflow is plain CI. The release version reaches `tasker --version` through an `-ldflags -X` stamp, with the existing build-info path kept as the fallback for `go install` and local builds.

**Tech Stack:** Go 1.26, GoReleaser v2, GitHub Actions (`actions/checkout`, `actions/setup-go`, `goreleaser/goreleaser-action`).

**Spec:** docs/superpowers/specs/2026-12-19-setup-tasker-design.md (§Slice 1 — Release CI)

## Global Constraints

- Targets: linux, darwin, windows × amd64, arm64; `CGO_ENABLED=0`.
- Archive names: `tasker_<version>_<os>_<arch>.tar.gz`, `.zip` on Windows; `<version>` has no leading `v` (GoReleaser's `{{ .Version }}`). The binary (`tasker` / `tasker.exe`) sits at the archive root.
- Checksums file is named exactly `checksums.txt` (sha256).
- Releases run only on a pushed tag matching `v*`; tests must pass before anything is published.
- `tasker --version` in a released binary prints `tasker <version>` — never `dev`, a pseudo-version or `+dirty`.
- `prepare-release` still never pushes.
- Commit subjects use this repo's `<area>: <summary>` style (`release:`, `ci:`, `docs:`).

## Review Focus

1. **Release build stamped `+dirty`.** GoReleaser writes `dist/` into the checkout, and Go's VCS stamp counts untracked files, so a build-info version would read `0.6.0+dirty`. The ldflags stamp must win over build info (Task 1 test `stamp wins over build info`; Task 2 snapshot check).
2. **`go install …@vX.Y.Z` loses its version.** With no ldflags stamp, the fallback must still print the module version (Task 1 test `empty stamp falls back`).
3. **A pre-release tag (`v0.6.0-rc.1`)** must publish as a GitHub pre-release, not as "latest" — `/setup-tasker` will download "latest" (Task 2: `prerelease: auto`).
4. **A tag on a commit whose tests fail** must publish nothing (Task 2: the release job `needs` the test job).
5. **Windows archive layout.** `/setup-tasker` will unzip and expect `tasker.exe` at the root, not inside a folder (Task 2 snapshot check lists the zip).

---

### Task 1: Version stamp through ldflags

**Files:**
- Modify: `internal/cli/version.go`
- Test: `internal/cli/version_test.go`

**Interfaces:**
- Produces: package variable `version string` in `internal/cli` (set at link time with `-X github.com/greendwin/tasker/internal/cli.version=<v>`), and `pickVersion(stamp, buildInfo string) string`. `buildVersion()` keeps its signature.

- [ ] **Step 1: Write the failing test**

Add `TestPickVersion` to `internal/cli/version_test.go`, table-driven, `pickVersion(stamp, buildInfo)`:

| name | stamp | buildInfo | want |
|---|---|---|---|
| stamp wins over build info | `0.6.0` | `v0.6.0+dirty` | `0.6.0` |
| stamp with leading v | `v0.6.0` | `(devel)` | `0.6.0` |
| empty stamp falls back | `` | `v0.5.0` | `0.5.0` |
| nothing at all | `` | `` | `dev` |
| pre-release stamp | `0.6.0-rc.1` | `` | `0.6.0-rc.1` |

Keep `TestDisplayVersion` unchanged.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/cli -run TestPickVersion`
Expected: FAIL to compile — `undefined: pickVersion`.

- [ ] **Step 3: Implement**

In `internal/cli/version.go`: add `var version string` with a comment saying release builds set it with `-ldflags -X` and that it is empty otherwise; add `pickVersion(stamp, buildInfo string) string` — a non-empty stamp goes through `displayVersion`, else `displayVersion(buildInfo)`; `buildVersion()` passes `version` and `info.Main.Version` (or `""` when `ReadBuildInfo` fails) to it. Rewrite the `buildVersion` doc comment: the tag is still the single place a version is written; releases carry it through the ldflags stamp, `go install` and local builds through build info.

- [ ] **Step 4: Run tests and an ldflags build**

Run: `go test ./internal/cli -run 'TestPickVersion|TestDisplayVersion'` → PASS.
Run: `go build -ldflags "-X github.com/greendwin/tasker/internal/cli.version=9.9.9" -o <scratch>/tasker ./cmd/tasker && <scratch>/tasker --version` → `tasker 9.9.9`.

- [ ] **Step 5: Commit**

```bash
git add internal/cli/version.go internal/cli/version_test.go
git commit -m "release: --version prefers a link-time stamp over build info"
```

### Task 2: GoReleaser config and the release workflow

**Files:**
- Create: `.goreleaser.yaml`
- Create: `.github/workflows/release.yml`
- Modify: `.gitignore` (add `dist/`)

**Interfaces:**
- Consumes: `internal/cli.version` from Task 1.
- Produces: release assets `tasker_<version>_<os>_<arch>.tar.gz|.zip` and `checksums.txt` — the contract `/setup-tasker` (Slice 4) downloads against.

- [ ] **Step 1: Write `.goreleaser.yaml`** (`version: 2`)

- `project_name: tasker`
- one build: `main: ./cmd/tasker`, `binary: tasker`, `env: [CGO_ENABLED=0]`, `goos: [linux, darwin, windows]`, `goarch: [amd64, arm64]`, `flags: [-trimpath]`, `ldflags: ["-s -w -X github.com/greendwin/tasker/internal/cli.version={{ .Version }}"]`
- archives: `formats: [tar.gz]`, `format_overrides: [{goos: windows, formats: [zip]}]`, `name_template: "{{ .ProjectName }}_{{ .Version }}_{{ .Os }}_{{ .Arch }}"`, `files: [README.md, CHANGELOG.md]`
- `checksum: {name_template: checksums.txt, algorithm: sha256}`
- `release: {prerelease: auto}`
- `changelog: {disable: true}` — notes come from CHANGELOG.md, written by prepare-release.

- [ ] **Step 2: Validate and snapshot-build locally**

Use GoReleaser's latest v2 tag at execution time, pinned (`<v2tag>` below), the same tag in Step 3.
Run: `go run github.com/goreleaser/goreleaser/v2@<v2tag> check` → `1 configuration file(s) validated`.
Run: `go run github.com/goreleaser/goreleaser/v2@<v2tag> release --snapshot --clean`
Expected:
- `dist/` holds six archives named per Global Constraints plus `checksums.txt`;
- `unzip -l dist/tasker_*_windows_amd64.zip` lists `tasker.exe` at the root;
- `tar -xzf dist/tasker_*_linux_amd64.tar.gz -C <scratch> tasker && <scratch>/tasker --version` prints `tasker <snapshot version>` — not `dev`, no `+dirty`.

- [ ] **Step 3: Write `.github/workflows/release.yml`**

- `on: push: tags: ['v*']`; `permissions: contents: write`.
- job `test` (ubuntu-latest): checkout, `actions/setup-go` with `go-version-file: go.mod`, `go vet ./...`, `go test ./...`. Tests need a git identity: set `git config --global user.name/user.email` to `ci` / `ci@localhost` before `go test`.
- job `release` with `needs: test` (ubuntu-latest): checkout with `fetch-depth: 0`, setup-go as above, `goreleaser/goreleaser-action@v6` with `distribution: goreleaser`, `version: <v2tag>`, `args: release --clean`, `env: GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}`.

- [ ] **Step 4: Lint the workflow and ignore dist/**

Add `dist/` to `.gitignore` under a `# goreleaser` heading.
Run: `go run github.com/rhysd/actionlint/cmd/actionlint@latest .github/workflows/release.yml` → no output, exit 0.
Run: `git status --porcelain` → `dist/` not listed.

- [ ] **Step 5: Commit**

```bash
git add .goreleaser.yaml .github/workflows/release.yml .gitignore
git commit -m "release: GoReleaser publishes binaries for a pushed v* tag"
```

### Task 3: CI on every push

**Files:**
- Create: `.github/workflows/ci.yml`

- [ ] **Step 1: Write `.github/workflows/ci.yml`**

`on: [push, pull_request]`; one job on ubuntu-latest: checkout, setup-go (`go-version-file: go.mod`), the same git identity step as Task 2, `go vet ./...`, `go test ./...`. Skip the `push` run for tags (`branches: ['**']` under `push`) — the release workflow tests those.

- [ ] **Step 2: Lint**

Run: `go run github.com/rhysd/actionlint/cmd/actionlint@latest .github/workflows/ci.yml` → exit 0.

- [ ] **Step 3: Commit**

```bash
git add .github/workflows/ci.yml
git commit -m "ci: go vet and go test on every push and pull request"
```

### Task 4: prepare-release knows about the release workflow

**Files:**
- Modify: `.claude/skills/prepare-release/SKILL.md`

- [ ] **Step 1: Edit the skill**

- "The tag is the version" paragraph: release binaries get the tag through GoReleaser's `-ldflags -X …cli.version` stamp; local builds and `go install` still read it from build info. Still no version constant to edit.
- Step 8c: keep the local build check as is.
- Step 9 "Review, then push": after `git push origin vX.Y.Z` add the line `# pushing the tag runs .github/workflows/release.yml, which publishes the GitHub Release`, and add a line after the block: check the Actions run and the release page for the six archives and `checksums.txt`.
- Stop condition note in step 8: a pre-release tag (`-rc.N`) publishes as a GitHub pre-release.

- [ ] **Step 2: Verify**

Run: `grep -n "release.yml\|cli.version\|pre-release" .claude/skills/prepare-release/SKILL.md` → one match for each new point.

- [ ] **Step 3: Commit**

```bash
git add .claude/skills/prepare-release/SKILL.md
git commit -m "docs: prepare-release says a pushed tag publishes the release"
```
