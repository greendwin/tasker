---
name: prepare-release
description: Prepare a new tasker release or, with --rc, a release candidate (vX.Y.Z-rc.N) - pick the next version from commits since the last tag, write its CHANGELOG.md section, sync README drift, run go vet and go test, commit the release and create its tag locally. Never pushes. Use when the user says "prepare a release", "cut a release", "bump the version", or invokes /prepare-release.
metadata:
  internal: true
---

# prepare-release

A **tier-2** release skill: edit files, run checks, commit the release, tag it — all local. Never `git push`. The user reviews the commit and the tag, and pushes them themselves.

**The tag is the version.** tasker has no version constant. Release binaries get the tag through GoReleaser's `-ldflags -X github.com/greendwin/tasker/internal/cli.version` stamp (`.goreleaser.yaml`); local builds and `go install` read it from the module version Go stamps into the binary from git tags (`internal/cli/version.go`). "Bumping the version" therefore means writing a `CHANGELOG.md` section, committing it, and tagging that commit. There is no version string to edit anywhere.

Optional argument: `major`, `minor`, `patch`, or an explicit `X.Y.Z`. It sets the version directly. Without one, the skill works out the bump from the commits.

Optional flag `--rc`, alone or with the argument (`/prepare-release --rc`, `/prepare-release minor --rc`): cut a release candidate of that version instead of the version itself. The skill picks the `-rc.N` suffix (step 4).

---

## Flow overview

```
1. Pre-flight checks (and re-run detection)
2. Detect baseline tag
3. Read commits since baseline
4. Decide version
5. Draft CHANGELOG section + check README drift
6. Write CHANGELOG.md, README.md
7. go vet ./... && go test ./...
8. Commit the release and create its annotated tag (local only)
9. Print final output with the push commands
```

Every step has a stop condition. When one fires, leave whatever is already on disk, print why, and exit. Do not roll back: no `git reset`, no `git tag -d`, no `--amend`. The user reviews with `git diff` or `git show`.

Use only `git` and `go` commands, plus your own file reads and edits. Nothing shell-specific (`sed -i`, `sort -V`, `grep -P`): the repo is worked on from Windows as well as Linux.

---

## 1. Pre-flight checks

**Check A: tracked-file cleanliness.** Run `git status --porcelain`. Any line not starting with `??` means the tree is dirty.

**Check B: on `main`.** Run `git rev-parse --abbrev-ref HEAD`.

If either fails, show the specific problem (the dirty files or the branch name) and ask `Proceed anyway? [y/N]`. The default is no. Proceed only on an explicit `y`. There is no `--force`.

**Re-run detection.** The skill may be re-invoked after a failed check. If the newest `## X.Y.Z` section in `CHANGELOG.md` names a version greater than the highest stable tag (step 2), and no tag `vX.Y.Z` exists, a release is already in progress. There are two cases:

- **Not committed yet** (`git diff --quiet HEAD -- CHANGELOG.md` exits non-zero): the dirty `CHANGELOG.md`/`README.md` are expected, so skip Check A for those two files. Announce: "Detected in-progress release X.Y.Z, resuming from checks." Run step 2 and step 3 again to rebuild the commit list for the summary, keep X.Y.Z as the version (skip step 4), then jump to step 7.
- **Already committed but not tagged** (`CHANGELOG.md` matches HEAD): don't re-run steps 2–7. If HEAD's subject is the release commit subject from step 8, announce "Release X.Y.Z is committed but not tagged, tagging it", then create the tag (step 8b) and finish with step 9. If HEAD is some other commit, stop: "Release X.Y.Z was committed at an earlier commit; tag it by hand — the tag must point at the release commit."

In both cases the resumed release counts as a promotion for step 9 when a tag `vX.Y.Z-<pre>` exists for its version: the rename in step 6 left nothing in `CHANGELOG.md` that shows it, but the tag is still there. The promoted pre-release is the highest such tag, compared as in step 6's promotion rule. A resumed pre-release (`X.Y.Z-rc.N`) is a promotion when a lower `vX.Y.Z-rc.*` tag exists.

The user can force a fresh run by reverting `CHANGELOG.md`.

## 2. Detect the baseline tag

The baseline is the highest **stable** tag: `git tag --list "v*"`, keeping only names that are exactly `v<digits>.<digits>.<digits>`. Compare them **numerically, part by part**: `v0.10.0` is higher than `v0.9.0`. Never use string order.

The baseline's version (without the `v`) is the **current version**.

**Stop:** no stable tag at all. "No release tag found; prepare-release needs an existing release to diff from."

## 3. Read commits since baseline

`git log --no-merges --format="%H %s" <baseline>..HEAD`

**Stop:** the list is empty. "Nothing to release since `<baseline>`."

**Promoting a pre-release.** When step 6's promotion rule applies (a tagged `vX.Y.Z-<pre>` whose section is the newest in `CHANGELOG.md`), the section already covers the commits up to that tag, so the new bullets come only from `git log --no-merges --format="%H %s" vX.Y.Z-<pre>..HEAD`. That range may be empty — the pre-release becomes the release as is — and the "nothing to release" stop above checks only the baseline range, never this one. The summary in step 9 still lists every commit since the stable baseline.

Keep the list. For vague subjects (`chore:`, `ref:`, `refactor:`, or no prefix), read the body or `git show --stat <hash>` to learn what actually changed.

## 4. Decide version

tasker is pre-1.0, so the semver rules are applied the 0.x way:

- **minor**: any breaking change, or any new user-visible feature (`feat:`, a new command or flag, changed output, a changed `--help`).
- **patch**: only fixes, docs, and internal work.
- **major**: only when the user asks for it.

**Hidden breaking changes.** Read past the prefix for these:
- the `t:` label vocabulary (`internal/task/labels.go`): a renamed or reinterpreted label changes how existing boards read;
- a removed or renamed command or flag;
- changed output that agents parse (`list`, `view`, the one-line confirmations commands print);
- a raised `go` line in `go.mod`.

**Prefix tally** as a sanity check: count `feat:`/`fix:`/other. If the tally disagrees with the bump (say, several `feat:` but you propose patch), say so in the reasoning.

**Explicit argument validation:**
- Not greater than the current version: stop. "Cannot release X.Y.Z: not greater than current A.B.C."
- `git rev-parse -q --verify refs/tags/vX.Y.Z` succeeds: stop. "vX.Y.Z already exists."
- **Major 2 or above: stop** unless `go.mod`'s module path already ends in `/vN` for that major. Go ignores a `v2+` tag on a module path with no `/vN` suffix, so `--version` would print a pseudo-version. "A vN release needs the module path changed to …/vN first; that is a separate change."
- Pre-release (`X.Y.Z-rc.N`): allowed. It gets a CHANGELOG section like any other.

**Release candidate (`--rc`).** First decide `X.Y.Z` as above, from the argument or the commits; the validation above applies to `X.Y.Z` itself, so `vX.Y.Z` must not exist yet. Then list `git tag --list "vX.Y.Z-rc.*"`, keep the names whose part after `-rc.` is all digits, and take the highest `N` compared as a number (`rc.10` is higher than `rc.9`). The version is `X.Y.Z-rc.<N+1>`, or `X.Y.Z-rc.1` when there is none. `--rc` with an explicit pre-release argument (`0.6.0-rc.2 --rc`): stop. "`--rc` picks the rc number itself; pass `0.6.0` or drop `--rc`."

A later rc of the same `X.Y.Z` takes over the previous rc's CHANGELOG section (step 6, promotion), and releasing `X.Y.Z` without `--rc` promotes the last rc the same way.

## 5. Draft the CHANGELOG section + check README drift

Nothing is written yet.

### CHANGELOG section

**Learn the style.** Read the two newest sections of `CHANGELOG.md` and match their voice. At the time of writing, the house style is:

- the heading is `## X.Y.Z — YYYY-MM-DD`, with an em dash and today's date;
- a flat bullet list with no sub-headings. An intro sentence appears only on a first release; don't add one;
- bullets phrased for users, never commit subjects copied verbatim. Commands and flags go in backticks, with their usage when it's new;
- order: new commands and features → improvements → docs → one closing `Bug fixes:` bullet with comma-separated items.

**Drafting rules:**
- Curate, don't enumerate. Collapse related commits into one bullet.
- Drop pure churn: plans, specs, sandbox and `.gitignore` chores, test-only commits, review-wave refactors with no visible effect.
- A fix to something added in this same release isn't a bug fix for users. Fold it into that feature's bullet, or drop it.
- One line per bullet is the norm.

### README drift

The README documents the user-facing surface. Check it only where this release's commits touched that surface:

- **`## Commands` table**: compare with the cobra commands in `internal/cli/*.go` (each `newXxxCmd`, its `Use` and its flags), and with `go run ./cmd/tasker --help`.
- **`## A session` transcript**: if a command's output format changed, the transcript must match what tasker prints now. Run the commands in a scratch repo to get real output rather than editing by hand.
- **`## Installing`**: only if the install path or the Go requirement changed.

If no commit touches these, report "README: no drift detected for this release." Otherwise make surgical edits: add a row, fix a flag, re-capture a transcript block. Don't rewrite sections, don't restyle prose that is merely dated, and don't audit areas this release didn't touch.

## 6. Write the files

No approval gate. Write immediately:

1. Write the CHANGELOG section by the first of these rules that applies. One section per version: a release never leaves a section for its own pre-release behind.
   - **Promotion.** The newest versioned section is a pre-release of the version being released — `## A.B.C-<pre> — <date>`, where this release is `A.B.C` itself or a later pre-release of the same `A.B.C` (`0.6.0-rc.2` after `0.6.0-rc.1`; compare pre-release identifiers part by part, numeric parts as numbers, as in step 4, so `rc.10` is later than `rc.9`) — and tag `vA.B.C-<pre>` exists: rename that heading to `## <version> — <today>` and add bullets only for the commits `vA.B.C-<pre>..HEAD` (step 3) that it does not already cover. If a `## Unreleased` section sits above it, move its bullets into the renamed section and remove the `## Unreleased` heading.
   - **Unreleased.** `CHANGELOG.md` has a `## Unreleased` section: it is this release's notes so far. Rename its heading to `## X.Y.Z — YYYY-MM-DD` and add the drafted bullets that it does not already cover.
   - **New section.** Otherwise insert the new section directly under `# Changelog`, above the previous release.
2. Apply the README edits, if any.

## 7. Checks

Run `go vet ./...`, then `go test ./...`. This is the acceptance gate.

- **Pass**: go to step 8.
- **Fail caused by this skill's edits** (rare, since it only touches Markdown; for example a test that pins README text): fix the edit and re-run **once**. If it still fails, stop.
- **Fail not caused by this skill**: stop. "Check failure unrelated to release prep; fix it and re-run. Pre-existing failures are out of scope."

Never skip or disable tests to get green.

## 8. Commit and tag (local only)

Only after step 7 passed.

**a. Commit.** Stage exactly the files this skill wrote — `git add CHANGELOG.md`, plus `git add README.md` if step 6 edited it. Never `git add -A` or `git add .`: anything else dirty in the tree (Check A override) stays out of the release commit. Then:

```
git commit -m 'chore: update version to `X.Y.Z`'
```

The subject is fixed, with the version in backticks, matching earlier release commits (for example the 0.3.0 one). Keep the single quotes: in double quotes a POSIX shell runs the backticks as a command, and PowerShell treats a backtick as its escape character. Add a trailer only if your harness requires one.

If the commit fails (a hook rejects it, nothing staged): stop and print the error. Don't tag, don't retry with `--no-verify`.

**b. Tag** the release commit — HEAD, right after step 8a:

```
git tag -a vX.Y.Z -m "tasker X.Y.Z"
```

Annotated, like every earlier tag. Never `-f`: if `vX.Y.Z` exists by now, stop and report it. A pre-release tag (`vX.Y.Z-rc.N`) publishes as a GitHub pre-release once pushed, never as the latest release.

**c. Verify.** `git describe --exact-match HEAD` must print `vX.Y.Z`. Then build into a scratch directory outside the repo (`go build -o <scratch>/tasker ./cmd/tasker`) and run `<scratch>/tasker --version`: it should print `tasker X.Y.Z`. A `+dirty` suffix means files outside the release were dirty in the tree — report it, it does not undo the release. Any other version (a pseudo-version, `dev`): report it and stop before step 9's push commands.

## 9. Final output

Print one summary block:

```
Release prep complete: vX.Y.Z

Commits since v<baseline> (<N>):
  - <subject 1>
  - <subject 2>

Version: X.Y.Z (patch|minor|major)
Reasoning: <why this bump, including uncertainty or a prefix-tally disagreement>

=== CHANGELOG.md (written) ===

## X.Y.Z — YYYY-MM-DD
- <note 1>
- <note 2>

README: <edits applied, or "no drift detected for this release.">

Changed files:
  CHANGELOG.md   <N> +
  README.md      <N> +, <M> -   (or: unchanged)

Checks: go vet ok, go test ok

Committed: <short sha> chore: update version to `X.Y.Z`
Tagged:    vX.Y.Z (annotated) -> <short sha>
Built:     tasker --version -> tasker X.Y.Z

Review, then push (run yourself):
  git show vX.Y.Z
  git push
  git push origin vX.Y.Z
  # pushing the tag runs .github/workflows/release.yml, which publishes the GitHub Release

After the push: check the Actions run, then the release page for the four archives and checksums.txt.
If the release run fails after uploading some assets, re-run its failed jobs: the assets already uploaded are replaced.

To undo instead (nothing has left this machine):
  git tag -d vX.Y.Z
  git reset --soft HEAD~1
```

The commands go on separate lines, never joined with `&&` (Windows PowerShell 5.1 rejects it). Only that one tag is pushed, never `--tags`.

If step 6 promoted a pre-release (on a resumed run: re-run detection found its tag), add "Promoted from A.B.C-<pre>: <N> commits since vA.B.C-<pre>." under the version line.

If the user passed an explicit version that differs from what the commits suggest, add "User-specified X.Y.Z (commits suggest <bump>)."

Do **not** run the push or undo commands. Print them and stop.

---

## Stop conditions: quick reference

| When | Action |
|---|---|
| Dirty tracked tree / not on `main`, user declines | Stop, report the files or branch |
| No stable `vX.Y.Z` tag | Stop, "needs an existing release" |
| Zero commits since baseline | Stop, "nothing to release" |
| Explicit version ≤ current, or tag exists | Stop, report invalid version |
| `--rc` with an explicit pre-release version | Stop, "`--rc` picks the rc number itself" |
| Major ≥ 2 without a `/vN` module path | Stop, "change the module path first" |
| Checks fail, not skill-caused | Stop, "fix pre-existing and re-run" |
| Checks still fail after one retry | Stop, report what remains |
| Commit fails (hook, nothing staged) | Stop, report the error; no tag |
| Tag `vX.Y.Z` exists at step 8b | Stop, report it; never `-f` |
| Built binary does not print `tasker X.Y.Z` | Stop before the push commands, report what it printed |

## What this skill never does

- Never pushes — no `git push` of any kind, no `--tags`. Committing and tagging stop at the local repository.
- Never commits anything but the files it wrote, never amends, resets, force-tags or deletes a tag, and never skips hooks (`--no-verify`).
- Changes no refs other than the one release commit on `main` and the one new tag.
- Never edits `go.mod` or `go.sum`, and never adds a version constant or `-ldflags` build step. The tag is the only place the version lives.
- Never touches CI configuration.
- Never edits files other than `CHANGELOG.md` and `README.md`.
- Never rewrites CHANGELOG sections of past releases, or README sections this release didn't touch.
