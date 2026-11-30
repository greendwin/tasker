# mcp-tasker Migration Guide Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A README section telling mcp-tasker users how to switch to the Go `tasker` and keep old `.tasker/` repositories usable.

**Architecture:** Documentation only — one new `##` section in `README.md`. No code changes.

**Tech Stack:** Markdown; commands for `uv`/`uvx`, `pipx`, `go`, `claude mcp`.

**Spec:** `docs/superpowers/specs/2026-11-29-mcp-tasker-migration-guide-design.md`

## Global Constraints

- Section title: `## Coming from mcp-tasker`, placed directly after `## Installing` (before `## Where the tasks live`).
- Pinned legacy version: `mcp-tasker==1.8.1` everywhere it appears.
- Every instruction must work on Windows too: give the Windows path / `.cmd` form beside the sh one.
- Say plainly that `tasker upgrade` is planned and not built; never imply an importer exists.
- Match the README's voice: plain declarative sentences, second person, bare ``` fences for shell (as in "Installing"), ```json for JSON.

## Review Focus

- `GOBIN` set: `go install` writes there, not `$(go env GOPATH)/bin` — the PATH sentence must mention `GOBIN` overriding it.
- User installed mcp-tasker with plain `pip` (its README offers that): give `pip uninstall mcp-tasker` as well.
- Stale shell hash: after uninstalling, an open shell may still run the old path — mention `hash -r` (or opening a new shell) and `command -v tasker` / `where tasker` to check which one runs.
- `.mcp.json` users must get the full JSON, not just the command line — they won't translate `uvx --from …` into `command`/`args` correctly by hand.
- `uv` missing on a machine: say `uvx` comes with `uv`, link https://docs.astral.sh/uv/.

---

### Task 1: Write the "Coming from mcp-tasker" section

**Files:**
- Modify: `README.md` (insert after line 16, the end of "Installing")

**Interfaces:** none.

- [ ] **Step 1: Verify the legacy command works as documented**

Run: `uvx --from mcp-tasker==1.8.1 tasker --help`
Expected: mcp-tasker's help, listing an `mcp` command. If it fails, stop and report — the guide rests on it.

- [ ] **Step 2: Write the section**

Four parts, in this order, each a short paragraph plus its code block:

1. **One `tasker` on PATH.** Both tools install `tasker`; the first on `PATH` hides the other. Uninstall the old one with whichever installed it:
   ```
   uv tool uninstall mcp-tasker
   pipx uninstall mcp-tasker
   pip uninstall mcp-tasker
   ```
   Then put Go's bin directory on `PATH`: `$(go env GOPATH)/bin` (`%USERPROFILE%\go\bin` on Windows), or `GOBIN` if set. Check with `command -v tasker` (`where tasker` on Windows); in an open shell run `hash -r` or start a new one.
2. **Repositories that still have `.tasker/`.** The Go tool does not read them. Run the old tool on demand (`uvx` ships with [uv](https://docs.astral.sh/uv/)):
   ```
   uvx --from mcp-tasker==1.8.1 tasker list
   ```
   Optional wrapper named `tasker-legacy` somewhere on `PATH` — sh:
   ```
   #!/bin/sh
   exec uvx --from mcp-tasker==1.8.1 tasker "$@"
   ```
   and Windows `tasker-legacy.cmd`:
   ```
   @uvx --from mcp-tasker==1.8.1 tasker %*
   ```
3. **Agents.** The Go tool has no MCP server yet; any config that runs `tasker mcp` must call the old tool:
   ```
   claude mcp add tasker -- uvx --from mcp-tasker==1.8.1 tasker mcp
   ```
   ```json
   {
     "mcpServers": {
       "tasker": {
         "command": "uvx",
         "args": ["--from", "mcp-tasker==1.8.1", "tasker", "mcp"]
       }
     }
   }
   ```
4. **Importing.** `tasker upgrade` will import a `.tasker/` tree into git-bug and print a table from old ids to new aliases; it is not built yet. Until then nothing is converted, and `.tasker/` stays as it is.

- [ ] **Step 3: Verify**

Run: `grep -n '^## ' README.md`
Expected: `## Coming from mcp-tasker` immediately after `## Installing`.

Run: `grep -c 'mcp-tasker==1.8.1' README.md`
Expected: 5 (uvx example, sh wrapper, cmd wrapper, claude mcp add, .mcp.json).

Run the sh wrapper from a scratch file: `sh <wrapper> --help` prints mcp-tasker's help.

- [ ] **Step 4: Commit**

```bash
git add README.md
git commit -m "docs: guide for moving over from mcp-tasker"
```
