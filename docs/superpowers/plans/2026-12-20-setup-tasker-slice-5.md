# Setup-tasker Slice 5 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** This repository adopts what Slice 4 ships. Its CLAUDE.md carries the tasker block (checked byte for byte against the skill's copy), the README documents release installs, `npx skills add` with `/setup-tasker`, and the move from mcp-tasker, and this machine's hand-made skills give way to the shipped ones.

**Architecture:** The repo-specific rules stay at the top of CLAUDE.md. Rules the block now states move out of them, and the block goes last. `skills/skills_test.go` gains one test comparing this repository's block with `skills/setup-tasker/tasker-block.md`. The README edits are prose. The switch in `~/.claude/skills` happens outside the repository, after a yes.

**Tech Stack:** Markdown; Go `testing`.

**Spec:** docs/superpowers/specs/2026-12-19-setup-tasker-design.md (§Slice 5 — This repository adopts it; §Constraints)

## Global Constraints

- Repo-specific rules stay above the block: the `go run ./cmd/tasker` line, milestone categories, area stories and where follow-ups go. Rules the block now states are removed from above it.
- g1/7cdc779's rule ("plans never change a ticket's status in a commit step; executed tickets go to review through finalize-plan") is overturned by the per-commit review trigger, and removed.
- The block is `skills/setup-tasker/tasker-block.md` word for word. Change the wording there, never in CLAUDE.md.
- /setup-tasker never touches skills it didn't install. Switching `~/.claude/skills` is done by hand, shown first, and needs a yes.
- The install command is `npx skills add greendwin/tasker`. /setup-tasker needs tasker 0.6.0, the stable release cut after this wave.
- Commit subjects name the ticket as `alias/id`. Run the suite with `go test ./...`.

## Review Focus

1. A rule that the block and the repo section now both state (alias/id naming, labels, spec ↔ story ↔ plan, never `tasker done`): it is stated once, in the block.
2. The follow-up rule: the block says "under the story they came from, unless this file's own rules say otherwise", and the repo section must still say "under the matching area story" so the exception holds.
3. A reader with `.tasker/` data: `.tasker/` isn't imported yet (r7/e6f8123), so the README still gives a working way to read it.
4. A Windows reader of the install section: the folder, the archive format (`.zip`) and the checksum command are their own.
5. A reader who never installs the skills: the README still shows the plain `go install` / download path and `tasker mcp install`.

---

### Task 1: This CLAUDE.md carries the block (p9/a28e4c7)

**Files:**
- Modify: `skills/skills_test.go`
- Modify: `CLAUDE.md`

**Interfaces:**
- Consumes: `read(t, rel string) string` and `blockOf(text string) (string, bool)` from Slice 4's `skills/skills_test.go`.

- [ ] **Step 1: Write the failing test** in `skills/skills_test.go`:

```go
// This repository teaches what it ships: its CLAUDE.md block is the skill's
// block, byte for byte (Slice 5).
func TestThisRepositoryCarriesTheBlock(t *testing.T)
// got, ok := blockOf(read(t, "../CLAUDE.md"))
// want: ok
// want: got == strings.TrimSuffix(read(t, "setup-tasker/tasker-block.md"), "\n")
```

- [ ] **Step 2: Run it to verify it fails**

Run: `go test ./skills/ -run TestThisRepositoryCarriesTheBlock`
Expected: FAIL, with `ok` false (CLAUDE.md has no markers).

- [ ] **Step 3: Rewrite `CLAUDE.md`.**
  - **Keep:** `# tasker`; `## Task board` with the `go run ./cmd/tasker` paragraph; `### Board layout` as it is; from `### Tasks created from specs and plans`, only these rules:
    - open stories for unbuilt specs go in the milestone category their work belongs to;
    - closed history stories for finished work get no category;
    - don't copy the full spec text in;
    
    and `## Testing`.
  - **Remove:** `### Naming tasks` and `### Labels`, which the block states; the "spec is a story / plan is a subtask" and "description ends with Spec:/Plan:" bullets; and the g1/7cdc779 bullet.
  - **Add last:** the contents of `skills/setup-tasker/tasker-block.md`, after a blank line.

- [ ] **Step 4: Run the suite**

Run: `go test ./... && go vet ./...`
Expected: every package ok, with no vet output.

- [ ] **Step 5: Commit**

```bash
git add CLAUDE.md skills/skills_test.go
git commit -m "claude.md: carry the shipped tasker block; drop g1/7cdc779's rule (p9/a28e4c7)"
```

### Task 2: README: install, /setup-tasker, coming from mcp-tasker (p9/a28e4c7)

**Files:**
- Modify: `README.md` (`## Installing`, `## Coming from mcp-tasker` and its `### Repositories that still have .tasker/`)

- [ ] **Step 1: Rewrite `## Installing`** with three short parts:
  - **`go install`:** as today.
  - **Release binary:** for each OS, the archive name (`tasker_<version>_<os>_<arch>.tar.gz`, `.zip` on Windows), the check (`sha256sum -c --ignore-missing checksums.txt`, `shasum -a 256 -c --ignore-missing checksums.txt` on macOS, `Get-FileHash` on Windows, compared with the archive's line), and where the binary goes (`~/.local/bin`, `%LOCALAPPDATA%\Programs\tasker`), with no sudo.
  - **Setting up a repository:** `npx skills add greendwin/tasker` installs `setup-tasker`, `prepare-plan` and `finalize-plan`. `/setup-tasker` in Claude Code installs or updates tasker, runs `tasker upgrade`, registers the MCP server and writes the `<!-- tasker:begin -->` block to CLAUDE.md, asking before anything outside the repository. Re-running it changes nothing. One sentence each on what prepare-plan and finalize-plan do and when the block triggers them. It needs tasker 0.6.0 or later.
  
  The identity paragraph and the CHANGELOG line stay.

- [ ] **Step 2: Rewrite `## Coming from mcp-tasker`** around `/setup-tasker` and `tasker upgrade`. First, `/setup-tasker` does it all: it spots mcp-tasker, offers its uninstall, replaces its MCP registration, and runs `tasker upgrade` (git-bug tickets, uncited superpowers files). Then the same by hand: the uninstall commands and the PATH paragraph, both kept, and the pointer to `### tasker upgrade`.
  - `### Repositories that still have .tasker/` keeps its `uvx` / `tasker-legacy` way of reading the files, and gains a lead sentence: `tasker upgrade` will import `.tasker/` (r7/e6f8123), and until then this is how to read it. **Ruling:** the spec asks for this section rewritten around `tasker upgrade` instead of the wrappers, but the `.tasker/` import isn't built. Dropping the wrappers now would leave those readers with nothing (Review Focus 3). Removing them is r7's job, and finalize files the reminder as a follow-up.
  - `### Agents` stays.

- [ ] **Step 3: Check the README**

Run: `go test ./... && grep -n 'npx skills' README.md`
Expected: suite ok. Every `npx skills` line says `add greendwin/tasker`, never `install`.

- [ ] **Step 4: Commit**

```bash
git add README.md
git commit -m "readme: release installs, npx skills add + /setup-tasker, mcp-tasker via setup (p9/a28e4c7)"
```

### Task 3: This machine uses the shipped skills (p9/a28e4c7)

Outside the repository, so there's no commit, and it needs the user's yes (decision 8).

- [ ] **Step 1: Show the commands** and ask:

```bash
mv ~/.claude/skills/prepare-plan ~/.claude/skills/prepare-plan.bak
mv ~/.claude/skills/finalize-plan ~/.claude/skills/finalize-plan.bak
ln -s /work/skills/prepare-plan ~/.claude/skills/prepare-plan
ln -s /work/skills/finalize-plan ~/.claude/skills/finalize-plan
ln -s /work/skills/setup-tasker ~/.claude/skills/setup-tasker
```

- [ ] **Step 2: On a yes, run them and check**

Run: `ls -l ~/.claude/skills/ | grep -E 'prepare-plan|finalize-plan|setup-tasker'`
Expected: three links into `/work/skills/`, and two `.bak` folders.
On a no: record it in the ledger, and add to the final message that the switch is left to the user, with these commands.

After a push, `npx skills add greendwin/tasker -g` can replace the links. Say so in the final message.
