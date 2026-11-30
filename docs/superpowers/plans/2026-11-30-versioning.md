# Versioning Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `tasker --version` reports the tag-derived version, the repo has a `CHANGELOG.md` covering 0.1.0 and 0.2.0, and a project `prepare-release` skill prepares future releases.

**Architecture:** The version comes from `runtime/debug.ReadBuildInfo().Main.Version`, which Go stamps from VCS tags. A pure mapping function turns that string into what is printed. Because the tag is the version, a release means a CHANGELOG section plus a tag. The skill writes the section and prints the tag command.

**Tech Stack:** Go (go.mod `go 1.26.0`, toolchain 1.27), cobra, standard `testing`. The skill is Markdown under `.claude/skills/`.

**Spec:** `docs/superpowers/specs/2026-11-29-versioning-design.md`

## Global Constraints

- The version lives in exactly one place, the git tag. Add no version constant and no `-ldflags` script.
- Output format stays `tasker <version>\n` on stdout.
- No new dependencies. `go.mod`/`go.sum` stay unchanged.
- Tags: `v0.1.0` → `1def538`, `v0.2.0` → `2a8fb62`. Both tagged commits are dated 2026-11-29.
- Path handling in anything the skill runs must work on Windows as well as Linux. Use git and go commands only, and no shell-specific tooling such as `sed -i`.

## Review Focus

1. A tagged build stamped `v0.2.0+dirty` (tagged commit, uncommitted edits) should print `0.2.0+dirty`, not `dev`.
2. A pre-release tag such as `v0.3.0-rc.1` should print `0.3.0-rc.1`.
3. `(devel)`, as produced by `go run` and `go test`, should print `dev`. If `ReadBuildInfo` returns `ok == false`, that should print `dev` too, without panicking.
4. An empty stamped string should print `dev`, not an empty version (`tasker \n`).
5. A string with no leading `v` should be printed unchanged, not have its first character cut off.

All five are rows in Task 1's table test.

---

### Task 1: `--version` reads the build stamp

**Files:**
- Create: `internal/cli/version.go`
- Create: `internal/cli/version_test.go` (internal test, `package cli`)
- Modify: `internal/cli/root.go:15-17` (remove `const version`), `:131-132` (use `buildVersion()`)
- Modify: `internal/cli/root_test.go` (add an end-to-end test)

**Interfaces:**
- Produces: `func displayVersion(stamped string) string`, which is pure, and `func buildVersion() string`, which calls `debug.ReadBuildInfo()` and returns `displayVersion(info.Main.Version)`, or `"dev"` when `ok` is false.

- [ ] **Step 1: Write the failing table test** `TestDisplayVersion` in `version_test.go`:

```go
cases := []struct{ in, want string }{
	{"v0.2.0", "0.2.0"},
	{"v0.2.1-0.20261129210407-f63d96ac7b80", "0.2.1-0.20261129210407-f63d96ac7b80"},
	{"v0.2.0+dirty", "0.2.0+dirty"},
	{"v0.3.0-rc.1", "0.3.0-rc.1"},
	{"(devel)", "dev"},
	{"", "dev"},
	{"0.2.0", "0.2.0"},
}
// for each: if got := displayVersion(c.in); got != c.want { t.Errorf(...) }
```

- [ ] **Step 2: Write the failing end-to-end test** `TestVersionFlag` in `root_test.go`. It runs `cli.Run([]string{"--version"}, &out, &errOut, testrepo.New(t))` and expects exit 0 and stdout exactly `"tasker dev\n"`, because test binaries are stamped `(devel)`. The comment on the test should say so.

- [ ] **Step 3: Run the tests and confirm they fail**

Run: `go test ./internal/cli -run 'TestDisplayVersion|TestVersionFlag'`
Expected: a build failure (`undefined: displayVersion`).

- [ ] **Step 4: Implement** `displayVersion` and `buildVersion` in `version.go`. `""` and `"(devel)"` map to `"dev"`, and everything else goes through `strings.TrimPrefix(s, "v")`. Write a doc comment explaining that Go stamps the version from git tags, which is why there is no version constant. In `root.go`, delete the `version` const and its comment, and print `buildVersion()`.

- [ ] **Step 5: Run the whole suite**

Run: `go vet ./... && go test ./...`
Expected: all PASS.

- [ ] **Step 6: Check against a real build**

Run: `go build -o <scratch>/tasker ./cmd/tasker && <scratch>/tasker --version`
Expected: `tasker 0.2.1-0.<timestamp>-<hash>` (HEAD is past `v0.2.0`), possibly with `+dirty`, but not `tasker dev`.

- [ ] **Step 7: Commit** `feat: tasker --version reports the version stamped from git tags`

---

### Task 2: `CHANGELOG.md` for 0.1.0 and 0.2.0

**Files:**
- Create: `CHANGELOG.md`
- Modify: `README.md` (one link line, near `## Installing`)

**Interfaces:**
- Produces: the house style that the skill in Task 3 calibrates from. Section heading: `## X.Y.Z — YYYY-MM-DD` (em dash), newest first, under a top `# Changelog` heading.

- [ ] **Step 1: Read the history.** Use `git log --no-merges --format='%h %s%n%b' v0.1.0` for 0.1.0, and `git log --no-merges --format='%h %s%n%b' v0.1.0..v0.2.0` for 0.2.0. Run `git show --stat` on anything vague.

- [ ] **Step 2: Write `CHANGELOG.md`.** Use a flat bullet list per release, phrased for users, with no commit subjects copied verbatim. Collapse related commits, and drop plan, spec and sandbox churn. End each section with one `Bug fixes:` bullet, comma-separated, but only when its fixes are user-visible (for 0.1.0 they were mostly folded into features that were never released on their own, so drop them). Order: features → improvements → docs → bug fixes.
  - **0.1.0** (2026-11-29) is the first release, so it describes the surface: tasks stored as git-bug entities, the three-level hierarchy and categories, the five statuses and auto-close/reopen cascades, aliases and id-prefix refs, `list`, `view`, `new`, `add`, `edit`, `cat`, status commands, `--color`.
  - **0.2.0** (2026-11-29) covers sibling ordering, `tasker move`, `tasker order`, board repairs reported by `view` and applied before any write, and the mcp-tasker migration guide in the README.
  - Check each command name against `tasker --help` output, so the notes don't name a command that doesn't exist.

- [ ] **Step 3: Add the README link.** Add one line under `## Installing`, such as `What changed in each release is in [CHANGELOG.md](CHANGELOG.md).`

- [ ] **Step 4: Commit** `docs: change log for 0.1.0 and 0.2.0`

---

### Task 3: `prepare-release` skill

**Files:**
- Create: `.claude/skills/prepare-release/SKILL.md`

**Interfaces:**
- Consumes: the CHANGELOG format from Task 2, and tags in the form `vX.Y.Z`.

Model it on `references/mcp-tasker/.claude/skills/prepare-release/SKILL.md`: the same section layout, stop-condition table and "never does" list. Rewrite it for Go and for tag-as-version. Its content is fixed by the spec's "prepare-release skill" section, steps 1–9 and the re-run rule, and needs these specifics:

- [ ] **Step 1: Frontmatter.** Set `name: prepare-release`. The description should cover "prepare a release", "cut a release", "bump the version" and `/prepare-release`, and mention that it writes CHANGELOG.md and prints the tag command.

- [ ] **Step 2: Version and baseline sections.**
  - **Current version** is the highest stable tag, matching `^v\d+\.\d+\.\d+$`. Use `git tag --list 'v*'` and pick the highest by semver, not by string sort, since `v0.10.0` > `v0.9.0`.
  - **Bump rules on 0.x:** breaking changes or new user-visible features (`feat:`, new commands or flags, changed output, changed stored labels) → minor; fixes and internal-only work → patch; `major` only when the user asks for it.
  - **Hidden breaking changes to watch for:** changes to the `t:` label vocabulary, removed flags, and output that agents parse.
  - **Validation:** refuse an explicit version that isn't greater than the baseline or already exists as a tag. A pre-release `X.Y.Z-rc.N` is allowed and still gets a CHANGELOG section.

- [ ] **Step 3: Drafting and drift sections.**
  - **Calibrate from the two newest CHANGELOG sections.** The heading is `## X.Y.Z — <today, YYYY-MM-DD>`, inserted directly under `# Changelog`.
  - **README drift:** compare the README's `## Commands` section and the `## A session` transcript with the actual cobra commands in `internal/cli/*.go`, and the root `--help`. Fix only what this release's commits changed.

- [ ] **Step 4: Checks, re-run detection and final report sections.**
  - **Checks:** run `go vet ./...` then `go test ./...`. Retry once if the failure was caused by the skill's own edits.
  - **Re-run detection:** if `CHANGELOG.md`'s newest section is newer than the highest tag, announce that and jump to the checks.
  - **Final report block:** the commits since the baseline, the version and the reasoning, the section that was written, the README edits, the changed files and the check result. It ends with the commands to run:

```
git add CHANGELOG.md README.md
git commit -m "chore: release vX.Y.Z"
git tag vX.Y.Z
git push && git push --tags
```

  - Add a reminder that the tag must be on the release commit, so that builds of it print `X.Y.Z`.
  - **Never does:** runs mutating git commands, edits `go.mod`/`go.sum`, touches CI, or edits files other than `CHANGELOG.md` and `README.md`.

- [ ] **Step 5: Dry-run it in your head against the current repo.** The baseline would be `v0.2.0`. The commits since it are `chore: update agent sandbox` plus this plan's commits. Confirm that the skill's rules would pick patch, would turn the sandbox churn into no bullet, and would treat `--version` as a user-visible fix (`dev` → the real version).

- [ ] **Step 6: Commit** `chore: prepare-release skill for tasker`
