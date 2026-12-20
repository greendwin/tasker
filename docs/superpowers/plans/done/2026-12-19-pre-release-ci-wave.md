# Pre-release CI Wave Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Story:** c7/b573aed · **Plan task:** b3/e93a5ca

**Goal:** CI runs on Linux, Windows and macOS for branches and tags, the release workflow's follow-ups (k6, r5, x9, y1) are fixed, and prepare-release can promote `0.6.0-rc.1` to `0.6.0`.

**Architecture:** `ci.yml` becomes the single test definition: an OS matrix, callable through `workflow_call`, which `release.yml` reuses as its gating test job. The remaining changes are trigger and GoReleaser settings, three un-skipped Go tests, and Markdown edits to the prepare-release skill.

**Tech Stack:** GitHub Actions (`actions/checkout@v4`, `actions/setup-go@v5`, reusable workflows), GoReleaser v2, Go 1.26.

**Spec:** docs/superpowers/specs/2026-12-19-pre-release-ci-wave-design.md

## Global Constraints

- Runners: `ubuntu-latest`, `windows-latest`, `macos-latest`; `fail-fast: false`; `defaults: run: shell: bash`.
- Release tag filter: `'v[0-9]+.[0-9]+.[0-9]+*'`.
- PR runs only for fork PRs: `github.event_name != 'pull_request' || github.event.pull_request.head.repo.full_name != github.repository`.
- No `.gitattributes`, no `core.autocrlf` override.
- Archive and checksum names in `.goreleaser.yaml` do not change (a contract with /setup-tasker).
- The agent pushes only branch `release-ci-fixes`, never `main`, never a tag. The executing host may be Windows: use only `git` and `go` commands, no `sed -i`, no shell-only tricks; commit messages in single-line `-m` form.
- A Windows/macOS failure that needs design work: `t.Skip("<reason> (<alias/id>)")` guarded by `runtime.GOOS`, with a new ticket under `y0: release and CI` (`go run ./cmd/tasker add y0/d2a7c74 "<title>" -d "..."`), never a deleted test.
- No CHANGELOG.md edits in this wave.
- Commit subjects end with the task's `(alias/id)` from the task heading, like earlier waves.
- Commit subjects: `ci:`, `release:`, `test:`, `docs:`, or the code area for a fix (`gitbug:`, `cli:` ...).

## Review Focus

1. **macOS temp paths.** `t.TempDir()` lives under `/var/folders/...`, a symlink to `/private/var/...`; git prints the resolved path, so tests comparing paths from git with paths from Go can fail only on macOS (Task 2 fixes them with `filepath.EvalSymlinks` in the test helper, not in product code, unless product code compares the same way).
2. **Windows path separators and drive letters** in expected strings and in `safe.directory`/worktree tests (Task 2).
3. **A tag-triggered run skipping its tests.** The r5 `if` must not skip the job when `ci.yml` is called from `release.yml`: under `workflow_call`, `github.event_name` is the caller's (`push`), so the condition holds. Task 3 states it in the comment; the rc run confirms the test job ran before 0.6.0 is cut.
4. **`vnext`-style tags** must not start release.yml while `v0.6.0-rc.1` does (Task 3; verified by reading the filter against GitHub's pattern rules, `+` = one or more of the preceding character).
5. **Promotion duplicating bullets.** Cutting 0.6.0 after 0.6.0-rc.1 must leave one `## 0.6.0` section and no `## 0.6.0-rc.1` section (Task 6 walk-through).

---

### Task 1: OS matrix in ci.yml, reused by release.yml (u7/c99c063)

**Files:**
- Modify: `.github/workflows/ci.yml`
- Modify: `.github/workflows/release.yml`

**Interfaces:**
- Produces: `ci.yml` callable as `uses: ./.github/workflows/ci.yml` with no inputs and no secrets; its job id stays `test`.

- [ ] **Step 1: Edit `ci.yml`**

Add `workflow_call:` under `on:`. In job `test`: `runs-on: ${{ matrix.os }}`, `strategy: { fail-fast: false, matrix: { os: [ubuntu-latest, windows-latest, macos-latest] } }`, and a workflow-level `defaults: { run: { shell: bash } }`. Steps unchanged. Update the header comment: it now also says release.yml calls it.

- [ ] **Step 2: Edit `release.yml`**

Replace the whole `test` job with:

```yaml
  test:
    uses: ./.github/workflows/ci.yml
```

The `release` job keeps `needs: test`. Update the header comment ("Tests run first" → "ci.yml's tests run first, on every OS").

- [ ] **Step 3: Lint the workflows**

Run: `go run github.com/rhysd/actionlint/cmd/actionlint@latest`
Expected: no output, exit 0.

- [ ] **Step 4: Commit and push**

```
git add .github/workflows/ci.yml .github/workflows/release.yml
git commit -m "ci: test on Linux, Windows and macOS; release.yml reuses ci.yml"
git push -u origin release-ci-fixes
```

- [ ] **Step 5: Read the run**

The push starts one `ci` run with three jobs. Ask the user for the Actions result (or `gh run watch` if `gh` is authenticated). Record every failing test per OS; Task 2 works from that list.

### Task 2: Fix what the first matrix run found (u7/c99c063)

**Files:** decided by the failures. Expected to be `*_test.go` helpers; product code only when the product itself is wrong on that OS.

- [ ] **Step 1: Reproduce locally where possible**

On a Windows host: `go test ./<pkg> -run <TestName>`. Expected: the same failure as CI.

- [ ] **Step 2: Fix or skip, one cause per commit**

A fix: smallest change in the test or code; commit `<area>: <what was wrong on <OS>>`. A skip (design work needed): file the ticket first, then the guarded `t.Skip` naming its `alias/id`; commit `test: skip <test> on <OS> (<alias/id>)`.

- [ ] **Step 3: Push and re-read the run**

`git push`. Expected: all three jobs green. Repeat Steps 1–3 until green.

### Task 3: Release tag filter and single PR run (k6/4cabd16, r5/83ffd33)

**Files:**
- Modify: `.github/workflows/release.yml`
- Modify: `.github/workflows/ci.yml`

- [ ] **Step 1: k6 — tag filter**

In `release.yml`: `tags: ['v[0-9]+.[0-9]+.[0-9]+*']`. Header comment: "a pushed version tag (vX.Y.Z, vX.Y.Z-rc.N)".

- [ ] **Step 2: r5 — skip same-repo PR runs**

In `ci.yml`, job `test`: `if: github.event_name != 'pull_request' || github.event.pull_request.head.repo.full_name != github.repository`. One comment line above it: same-repo PRs are already tested by their branch push.

- [ ] **Step 3: Lint**

Run: `go run github.com/rhysd/actionlint/cmd/actionlint@latest`
Expected: exit 0.

- [ ] **Step 4: Commit and push**

```
git add .github/workflows/release.yml .github/workflows/ci.yml
git commit -m "ci: release only on version tags; same-repo PRs are not tested twice"
git push
```

Expected: the branch push runs all three jobs (the `if` holds for `push`).

### Task 4: Re-runnable release uploads (x9/4a02851)

**Files:**
- Modify: `.goreleaser.yaml`
- Modify: `.claude/skills/prepare-release/SKILL.md` (§9 Final output)

- [ ] **Step 1: GoReleaser setting**

Under `release:` add `replace_existing_artifacts: true` with a comment: a re-run after a partial upload replaces the assets already there.

- [ ] **Step 2: Check the config**

Run: `go run github.com/goreleaser/goreleaser/v2@v2.20.6 check`
Expected: `config is valid`.

- [ ] **Step 3: prepare-release note**

In §9's printed block, after the "After the push:" line add: `If the release run fails after uploading some assets, re-run its failed jobs: the assets already uploaded are replaced.`

- [ ] **Step 4: Commit and push**

```
git add .goreleaser.yaml .claude/skills/prepare-release/SKILL.md
git commit -m "release: a re-run replaces assets a failed run uploaded"
git push
```

### Task 5: Un-skip the pre-receive hook tests on Windows (y1/04db13b)

**Files:**
- Modify: `internal/gitbug/merge_test.go` (`TestSyncMergeThenPushRefusedIsPartial`)
- Modify: `internal/gitbug/sync_test.go` (`TestSyncPushRefusedByHookKeepsGitsReason`, `TestSyncCleansScratchAfterRefusals/hook refusal`)

- [ ] **Step 1: Remove the three `runtime.GOOS == "windows"` skips**

Drop the `runtime` import where it becomes unused.

- [ ] **Step 2: Run locally on Windows if available**

Run: `go test ./internal/gitbug -run "TestSyncMergeThenPushRefusedIsPartial|TestSyncPushRefusedByHookKeepsGitsReason|TestSyncCleansScratchAfterRefusals"`
Expected: PASS.

- [ ] **Step 3: Commit and push**

```
git add internal/gitbug/merge_test.go internal/gitbug/sync_test.go
git commit -m "test: run the pre-receive hook tests on Windows (y1/04db13b)"
git push
```

Expected: the Windows job is green. If the hook does not run there, revert this commit (`git revert HEAD`), push, and comment on y1 with the CI output (`go run ./cmd/tasker comment y1/04db13b -m "..."`).

### Task 6: prepare-release promotes a pre-release (t1/ffebf24)

**Files:**
- Modify: `.claude/skills/prepare-release/SKILL.md` (§3, §6, §9; stop table if a new stop is added)

- [ ] **Step 1: Define promotion in §6**

New first rule in §6: if the newest `## ` section of CHANGELOG.md is `## X.Y.Z-<pre> — <date>` for the X.Y.Z being released (the version from §4 has no pre-release part, or a later one of the same X.Y.Z), and tag `vX.Y.Z-<pre>` exists, rename that heading to `## <version> — <today>` and add bullets only for the commits `vX.Y.Z-<pre>..HEAD` that it does not already cover. The `## Unreleased` rule follows as the second case.

- [ ] **Step 2: §3 commit range for promotion**

One paragraph: when §6's promotion applies, the bullets come from `git log --no-merges <pre-release tag>..HEAD`; the summary in §9 still lists commits since the stable baseline. An empty range is allowed when promoting (the rc becomes the release as is), so §3's "nothing to release" stop does not fire then.

- [ ] **Step 3: Walk-through check**

Read the edited skill against this sequence and write the result in the commit body:
1. CHANGELOG has `## Unreleased` → cutting `0.6.0-rc.1` renames it to `## 0.6.0-rc.1 — <date>`.
2. Tag `v0.6.0-rc.1` exists, no new commits → cutting `0.6.0` renames the heading to `## 0.6.0 — <date>`, adds nothing, and leaves no `0.6.0-rc.1` section.
3. Re-run detection after step 2 written but not committed: newest section 0.6.0 > 0.5.0, no tag v0.6.0 → "resuming from checks".

Expected: each case has exactly one rule that applies.

- [ ] **Step 4: Commit and push**

```
git add .claude/skills/prepare-release/SKILL.md
git commit -m "docs: prepare-release promotes a pre-release section to the release"
git push
```

### Task 7: Close the wave

- [ ] **Step 1: Full checks**

Run: `go vet ./...` then `go test ./...`. Expected: both pass locally; the last branch run is green on all three OSes.

- [ ] **Step 2: Comment on i9**

`go run ./cmd/tasker comment i9/4322d8f -m "The upgrade tests pass on the windows-latest CI runner (release-ci-fixes). Still open: a manual upgrade with an interrupt and a rerun on Windows."`

- [ ] **Step 3: Hand over**

Run finalize-plan. The user merges, then runs prepare-release for `v0.6.0-rc.1`.
