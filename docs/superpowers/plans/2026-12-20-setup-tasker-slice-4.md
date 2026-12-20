# Setup-tasker Slice 4 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Ship `prepare-plan`, `finalize-plan` and `setup-tasker` from this repository's `skills/` folder, so that `npx skills add greendwin/tasker` installs all three. A Go test keeps their shared pieces from drifting.

**Architecture:** Each skill is a folder `skills/<name>/` holding a `SKILL.md`, which `npx skills add` installs on its own. prepare-plan and finalize-plan each carry an identical `model.md`. setup-tasker carries `tasker-block.md`, the CLAUDE.md block it inserts word for word. `skills/skills_test.go` (package `skills`, test-only) runs under `go test ./...` and checks frontmatter, links, the identical model copies, the block file, and that the download names match `.goreleaser.yaml`.

**Tech Stack:** Markdown skills; Go `testing` for the drift checks.

**Spec:** docs/superpowers/specs/2026-12-19-setup-tasker-design.md (§Slice 4 — Skills shipped from this repository; §Constraints; §Left to the builder)

## Global Constraints

- Layout: `skills/<name>/SKILL.md` at the repository root. `.claude/skills/prepare-release` stays where it is.
- The install command is `npx skills add greendwin/tasker` (the spec's `install` is a slip; Task 2 fixes the spec).
- A skill links only to files inside its own folder: no `../` links, because `npx skills add --skill <name>` installs one folder alone.
- The skills run `tasker`, unless the repository's CLAUDE.md names another command.
- The skills have no branches for older taskers (bare aliases, a missing `label`, full paths in old descriptions). /setup-tasker guarantees tasker 0.6.0 or later. A `tasker dev` build counts as current.
- Release archives are the only download source, and the skill verifies the checksum before installing. Names: `tasker_<version>_<os>_<arch>.tar.gz` (`.zip` on Windows) and `checksums.txt`, under `https://github.com/greendwin/tasker/releases/download/v<version>/`.
- Anything the skill changes outside the repository (installing, uninstalling, MCP registration) is shown first and needs a yes. Never `sudo`, never edit shell profiles or the Windows registry.
- Commit subjects name the ticket as `alias/id`. No plan step changes a ticket's status: g1/7cdc779 still holds until Slice 5 removes it.
- Run the suite with `go test ./...`.

## Review Focus

1. A re-run of /setup-tasker on a CLAUDE.md whose block was edited by hand inside the markers: the block is replaced, never duplicated, and text outside the markers is untouched.
2. A repository with AGENTS.md and no CLAUDE.md: the block goes into AGENTS.md. With both files, it goes into CLAUDE.md. With neither, CLAUDE.md is created.
3. `tasker` on PATH is mcp-tasker (`tasker tui --help` exits non-zero) and the user declines the uninstall: the skill stops and reports, with nothing else changed.
4. The install folder is not on PATH: the skill prints the exact line for the user's shell (or the PowerShell command on Windows) and edits nothing.
5. finalize-plan meets tickets that the per-commit trigger already moved to review: it accepts them, reviews only what execution missed, and the story goes to review only when every work section of its spec is covered.

Items 1–5 are agent behaviour, which no Go test can reach. Task 3's walkthroughs exercise each one by name.

---

### Task 1: prepare-plan and finalize-plan, simplified, with a shared model (m2/46c03d0)

**Files:**
- Create: `skills/skills_test.go`
- Create: `skills/prepare-plan/SKILL.md`, `skills/prepare-plan/model.md`
- Create: `skills/finalize-plan/SKILL.md`, `skills/finalize-plan/model.md`

**Interfaces:**
- Produces: in `skills/skills_test.go`, the helpers `skillDirs(t) []string` (every folder directly under `skills/`) and `read(t, rel string) string` (a file relative to `skills/`). Task 2 adds tests that use them.

- [ ] **Step 1: Write the failing tests** in `skills/skills_test.go`, package `skills`:

```go
// Every skill folder has a SKILL.md whose frontmatter names the folder and
// gives a description.
func TestSkillFrontmatter(t *testing.T)
// want: skillDirs(t) contains "prepare-plan" and "finalize-plan"
// want, for each dir: SKILL.md starts with "---\n"; the block up to the next "---" line has
//   "name: <dir>" and a non-empty "description: " line

// A skill links only inside its own folder: npx skills add --skill installs
// one folder alone (decision 4).
func TestSkillLinksStayInTheirFolder(t *testing.T)
// for each Markdown link target in every .md file of a skill folder, except http(s): and #anchors:
// want: no ".." path element, and the file exists in that folder (strip any #anchor first)

// prepare-plan and finalize-plan share one model, kept as identical copies.
func TestModelCopiesMatch(t *testing.T)
// want: read(t, "prepare-plan/model.md") == read(t, "finalize-plan/model.md"), and not empty
// want: both SKILL.md files link to "model.md"
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./skills/`
Expected: FAIL. `prepare-plan` and `finalize-plan` are missing, and model.md can't be read.

- [ ] **Step 3: Write `model.md`** (both copies byte-identical, about 30 lines). It contains:
  - the table spec ↔ story ↔ `Spec: <name>.md [§sections]`, plan ↔ plan task ↔ `Plan: <name>.md`, plan heading `### Task N: … (alias/id, …)` ↔ the tickets, whose description ends `Plan: <name>.md §Task N`;
  - which task is the plan task (one leaf subtask → that subtask; several → a `plan: <slug>` task under the story), taken from today's prepare-plan;
  - naming tasks as `alias/id`, and that commands accept it;
  - files cited by name only, so moving one into `done/` changes no task, and `Spec:`/`Plan:` lines are always a description's last lines;
  - the labels: `spec` on the story, `plan` on the plan task and on linked tickets.

- [ ] **Step 4: Write `skills/prepare-plan/SKILL.md`**, starting from `~/.claude/skills/prepare-plan/SKILL.md` with these changes, and nothing else:
  - Frontmatter `name: prepare-plan`, with today's description.
  - "Run tasker" becomes: run `tasker`, or the command the repository's CLAUDE.md names.
  - "The model" section becomes one line linking `[model.md](model.md)`, plus the rule that the model is read before step 1.
  - Step 2 checks coverage **by section**: every spec section that describes work is cited by some task's `Spec:` line, or named as belonging to another story. The bullet-by-bullet walk and its "Not work" list go, except the sentence that facts, rejected approaches, anti-goals and wording are not work.
  - Step 4 drops "if tasker has a label command… otherwise skip".
  - Step 5 starts only the plan task and its linked tickets. `tasker start` raises pending ancestors itself, so the "each pending ancestor" bullet and the "starting only the leaves" common mistake go.
  - The `alias/id`-or-alias fallback for older taskers goes.

- [ ] **Step 5: Write `skills/finalize-plan/SKILL.md`**, starting from `~/.claude/skills/finalize-plan/SKILL.md` with these changes, and nothing else:
  - Frontmatter `name: finalize-plan`, with today's description.
  - The same "Run tasker" line, the same model link, and the alias fallback removed.
  - Step 3: tickets already in review are accepted as they are, and only what execution missed is reviewed. The story goes to review when every work section of its spec is covered by tasks in review or done (the same section-level check as prepare-plan).
  - Step 4: follow-ups go where the repository's CLAUDE.md says (for example, area stories). Without such a rule, they go under the source story as today.
  - Step 5 (the sweep) becomes: move only this plan into `done/`, and this plan's spec when its story went to review in step 3. The rest of the "every file still directly in plans/ or specs/" sweep goes.
  - Steps 6–8, the "never `tasker done`" rule and the hand-over to finishing-a-development-branch stay.

- [ ] **Step 6: Run the tests to verify they pass**

Run: `go test ./skills/ && go vet ./...`
Expected: PASS, with no vet output.

- [ ] **Step 7: Commit**

```bash
git add skills/
git commit -m "skills: ship simplified prepare-plan and finalize-plan with a shared model (m2/46c03d0)"
```

### Task 2: /setup-tasker and its CLAUDE.md block (s2/0052f92)

**Files:**
- Create: `skills/setup-tasker/SKILL.md`, `skills/setup-tasker/tasker-block.md`
- Modify: `skills/skills_test.go`
- Modify: `docs/superpowers/specs/2026-12-19-setup-tasker-design.md` (Intent and Goals: `npx skills install` → `npx skills add`)

**Interfaces:**
- Consumes: `skillDirs`, `read` from Task 1.
- Produces: `func blockOf(text string) (string, bool)` in `skills/skills_test.go`. It returns the text from the line `<!-- tasker:begin -->` through the line `<!-- tasker:end -->`, both included, and false unless each marker appears exactly once with begin first. Slice 5's test of this repository's CLAUDE.md uses it, together with the file name `setup-tasker/tasker-block.md`.

- [ ] **Step 1: Write the failing tests**, added to `skills/skills_test.go`:

```go
// The block file is exactly one block: begin on its first line, end on its
// last, and the three triggers in between.
func TestTaskerBlockFile(t *testing.T)
// text := read(t, "setup-tasker/tasker-block.md")
// want: blockOf(text) returns (strings.TrimSuffix(text, "\n"), true)
// want: text contains "/prepare-plan", "tasker review", "/finalize-plan",
//       "superpowers:writing-plans", "superpowers:finishing-a-development-branch", "alias/id"
// want: strings.Count(text, "\n") <= 30   // short enough for every session (anti-goal)

func TestBlockOf(t *testing.T)
// cases: no markers → false; end before begin → false; two begins → false;
//        "intro\n<!-- tasker:begin -->\nx\n<!-- tasker:end -->\nafter\n" → "<!-- tasker:begin -->\nx\n<!-- tasker:end -->", true

// setup-tasker builds download URLs from GoReleaser's names; they change only
// together.
func TestDownloadNamesMatchGoreleaser(t *testing.T)
// skill := read(t, "setup-tasker/SKILL.md"); cfg := read(t, "../.goreleaser.yaml")
// want: cfg contains `project_name: tasker`,
//       `name_template: "{{ .ProjectName }}_{{ .Version }}_{{ .Os }}_{{ .Arch }}"`,
//       `name_template: checksums.txt`, `formats: [tar.gz]`, `formats: [zip]`
// want: skill contains "tasker_<version>_<os>_<arch>.tar.gz", "checksums.txt",
//       "https://github.com/greendwin/tasker/releases/download/v<version>/"
```

`TestSkillFrontmatter` also comes to require `setup-tasker` in `skillDirs`.

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./skills/`
Expected: FAIL: `blockOf` is undefined (a build failure). Once a stub returning `"", false` is in place, it fails because setup-tasker files are missing.

- [ ] **Step 3: Implement `blockOf`**, and write `skills/setup-tasker/tasker-block.md` with exactly this copy (decision 5: it's inserted word for word):

```markdown
<!-- tasker:begin -->
## Tasks (tasker)

This repository's tasks are on its tasker board (`refs/tasker/data`); use the `tasker` CLI
or its MCP tools.

- Name a task as `alias/id`, the way `tasker view` prints it (`y1/527a4fb`). Aliases are
  reused; every command resolves `alias/id` by the id.
- A spec (`docs/superpowers/specs/<file>.md`) is a story; each of its plans
  (`docs/superpowers/plans/<file>.md`) is a subtask `plan: <slug>` under it. Descriptions
  end with `Spec: <file>.md §<section>` or `Plan: <file>.md`, by file name only.
- Labels: `spec`, the design is settled and the story is ready to plan; `plan`, the task
  carries an implementation plan and is ready to execute; none, brainstorm it first.
- Follow-ups found while working go under the story they came from, unless this file's
  own rules say otherwise.
- Never run `tasker done`: the user marks tasks done after the merge.

When to update the board:

- After superpowers:writing-plans saves a plan, run `/prepare-plan` on it.
- When a plan task's commit lands, `tasker review` the tickets named in its heading.
- Before superpowers:finishing-a-development-branch, run `/finalize-plan`.
<!-- tasker:end -->
```

- [ ] **Step 4: Write `skills/setup-tasker/SKILL.md`.** Its frontmatter description says when to use it: setting tasker up in a repository, or after `npx skills add greendwin/tasker`. It has one section per step, each ending in found / changed / needs-you, with these decisions:
  1. **tasker binary.**
     - `command -v tasker` (`where.exe tasker` on Windows).
     - mcp-tasker is the `tasker` for which `tasker tui --help` exits non-zero. If it's mcp-tasker, pick the uninstall command by checking `uv tool list`, then `pipx list`, else `pip uninstall mcp-tasker`; show it and run it only on a yes. If the user declines, stop and report.
     - Version: `tasker --version` prints `tasker <version>`. `dev` counts as current. Otherwise compare with the latest release: the tag at the end of the `Location` header of `https://github.com/greendwin/tasker/releases/latest` (`curl -sI`, or `(Invoke-WebRequest -Method Head -MaximumRedirection 0 …)` on Windows). Below 0.6.0, or older than the latest release → install.
     - Install: with `go` on PATH, `go install github.com/greendwin/tasker/cmd/tasker@latest`. Otherwise download the archive and `checksums.txt` for this OS (`linux`, `darwin`, `windows`) and arch (`x86_64`→`amd64`, `aarch64`/`arm64`→`arm64`) from the URLs in Global Constraints, check the archive's line in `checksums.txt` with `sha256sum -c`, `shasum -a 256` or `Get-FileHash`, and stop on a mismatch. Then extract `tasker` into `~/.local/bin`, or `tasker.exe` into `%LOCALAPPDATA%\Programs\tasker`. Every install command is shown first and needs a yes.
     - Not on PATH: print the exact line for the user's shell (`export PATH="$HOME/.local/bin:$PATH"` for bash/zsh, `fish_add_path ~/.local/bin`, or the PowerShell `[Environment]::SetEnvironmentVariable('Path', …, 'User')` command) for them to run, and edit nothing.
  2. **Old data.** `refs/bugs/*` (`git for-each-ref refs/bugs --count=1`), `docs/superpowers/specs` or `plans`, `.tasker/`. Say what `tasker upgrade` does for each. For git-bug, ask copy or move and pass `--copy` / `--move`, then run `tasker upgrade` and show its report. For `.tasker/`: not imported yet (r7/e6f8123). Say so, and point to the README's mcp-tasker section.
  3. **MCP server.** `claude mcp get tasker`. If it isn't registered, or its command isn't `tasker mcp` (for example, mcp-tasker's server), show `tasker mcp install`'s commands and run the one the user picks, after `claude mcp remove tasker` in the old scope when replacing.
  4. **CLAUDE.md block.** The target is CLAUDE.md, else AGENTS.md when only that exists, else a new CLAUDE.md. Replace the text from the begin marker through the end marker with `tasker-block.md`'s content, or append it after a blank line when there is no block. Leave every other byte alone. A file with only one marker, or with two blocks, is reported and not written. Re-running when the block is already identical changes nothing and says "in place".
  5. **Report**: found, changed, needs-you, one line each, ending with what the user still has to do (for example, the PATH line, or filing new stories in a category).

- [ ] **Step 5: Fix the spec's wording**: in §Intent and §Goals of `2026-12-19-setup-tasker-design.md`, replace `npx skills install greendwin/tasker` with `npx skills add greendwin/tasker`.

- [ ] **Step 6: Run the tests to verify they pass**

Run: `go test ./skills/ && go vet ./...`
Expected: PASS, with no vet output.

- [ ] **Step 7: Commit**

```bash
git add skills/ docs/superpowers/specs/2026-12-19-setup-tasker-design.md
git commit -m "skills: /setup-tasker installs tasker, upgrades, registers MCP and writes the CLAUDE.md block (s2/0052f92)"
```

### Task 3: Walk each skill once in a scratch repository (m2/46c03d0, s2/0052f92)

This task has no new Go test: it checks that a fresh agent can follow each skill. Fix whatever a walkthrough trips on, in that skill's text, and commit the fixes.

**Files:**
- Modify (only if a walkthrough finds a gap): `skills/*/SKILL.md`, `skills/*/model.md`, `skills/setup-tasker/tasker-block.md`

- [ ] **Step 1: Build the scratch repository.** Under the session scratchpad, create `walk/repo`: `git init`, a local `user.name`/`user.email` (the walk runs with a scratch HOME), a commit, and a `tk` built from this checkout (`go build -o walk/bin/tasker ./cmd/tasker`). Add `docs/superpowers/specs/2026-12-20-demo-design.md` (two work sections), `docs/superpowers/plans/2026-12-20-demo.md` (`**Spec:**` line, two `### Task` headings), two git-bug tickets made with `git bug bug new` when `git bug` is on PATH (otherwise skip the tickets and note it in the ledger), and an AGENTS.md with one line of text.

- [ ] **Step 2: Walk setup-tasker.** Dispatch a fresh general-purpose subagent with `PATH=walk/bin:$PATH` and `HOME=walk/home`, and point it at `skills/setup-tasker/SKILL.md` in `walk/repo`. As the user: answer **no** to every install, uninstall and MCP command; choose **copy** for git-bug.
Expected: tasker is reported current (`dev`); upgrade runs, imports the spec and plan, and copies the tickets; the block goes into AGENTS.md (Review Focus 2); the MCP step shows commands and changes nothing. A second walk reports everything as in place, and the block is still there exactly once (Review Focus 1, after hand-editing a line inside the markers before the second walk).

- [ ] **Step 3: Walk prepare-plan and finalize-plan.** In the same repository, with a CLAUDE.md naming `walk/bin/tasker` as the command, a fresh subagent runs prepare-plan on `2026-12-20-demo.md`. You then make one commit per plan task naming its ticket and `tasker review` the first task's ticket (the per-commit trigger), and a fresh subagent runs finalize-plan, stopping before the branch menu.
Expected: prepare-plan links both headings and starts the plan task and tickets, and `view` shows the story in progress without starting it by hand. finalize-plan accepts the already-reviewed ticket, reviews the other ticket, the plan task and the story (both spec sections covered), and moves the plan and the spec into `done/` (Review Focus 5).

- [ ] **Step 4: Fix, re-run the step that failed, and commit** any skill text changes:

```bash
git add skills/
git commit -m "skills: fixes from the walkthroughs (m2/46c03d0, s2/0052f92)"
```

No changes → no commit. Record in the ledger what each walk showed.

Review Focus 3 (declined uninstall) and 4 (folder not on PATH) can't be walked without mcp-tasker installed or an install actually happening. The final reviewer checks them against SKILL.md's text.
