# Board Backfill Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The tasker board carries one open story per unfinished slice of the rework spec, closed history stories (with plan subtasks) for finished work, and `CLAUDE.md` records the spec/plan label convention.

**Architecture:** No product code. Board data is written with this repo's own Go `tasker` (`new`, `add`, `done`); the convention lands in a new root `CLAUDE.md`.

**Tech Stack:** Go tasker built from `./cmd/tasker`, git-bug refs under `refs/bugs/`.

**Spec:** `docs/superpowers/specs/done/2026-12-01-board-backfill-design.md`

## Global Constraints

- Run tasker as `$T`, built with `go build -o "$T" ./cmd/tasker` where `T=<scratchpad>/tasker`. The `tasker` on `PATH` is the old Python mcp-tasker and must not be used.
- Every story description: a 3–6 line summary of the spec's decisions, then a final line `Spec: <path> §<section>[, §<section>]`.
- Plan subtask descriptions: one line, `Plan: <path>`.
- Open stories use `--cat features`. History stories get no category.
- Do not apply labels (no `git bug ... label`). Do not touch g3, w4, t2, j3, v3, n5, q6, y4, f6, b5, q4, or the quick-round tickets.
- Multi-line descriptions are passed with `--desc "$(cat <<'EOF' ... EOF)"` so the shell keeps newlines and backticks literal.

## Review Focus

- **Re-running a task duplicates stories.** Before each create, `$T list --all` and skip any title already present.
- **`done` on a story with an open subtask is refused.** Close the plan subtask; auto-close finishes the story. Verify the story shows `[x]`.
- **Wrong binary.** `$T --version` must print a Go version string, not a Python traceback.
- **Summary drift from spec.** Every `§` section named must exist as a `##` or `###` heading in the spec file (`grep -nE '^#{2,3} <section>$' <spec>`).
- **Polish's label subtask must stay open** while its story stays open; it is the hook that applies the convention later.

---

### Task 1: CLAUDE.md label convention

**Files:**
- Create: `CLAUDE.md`

- [ ] **Step 1: Write `CLAUDE.md`** with a `## Task board` section stating:
  - The board is tasker in this repo; run the Go build (`go run ./cmd/tasker`), not the `tasker` on `PATH`.
  - Labels (applied once tasker has a `label` command): `spec` — design settled, ready to plan; `plan` — carries an implementation plan, ready to execute; no label — placeholder or user ticket, brainstorm first.
  - Agents creating tasks from specs/plans: description = short summary + `Spec:`/`Plan:` path line; a spec is a story, its plans are subtasks.
- [ ] **Step 2: Verify** `grep -c -E '`spec`|`plan`' CLAUDE.md` ≥ 2.
- [ ] **Step 3: Commit** `git add CLAUDE.md && git commit -m "docs: CLAUDE.md records the task board's spec/plan convention"`

### Task 2: Open stories for unfinished slices

Spec for all: `docs/superpowers/specs/2026-11-27-tasker-go-rework-design.md`.

| Title | Sections | Summary must cover |
|---|---|---|
| `sync and journal` | §Sync, §Journal, §Configuration | `init` configures bugs/identities refspecs; `tasker sync` fetch/merge/push with retry; TUI unsynced count, `F5`, `tasker.sync.interval` timer, failures in status bar; config in git config `tasker.*`; `tasker journal` read-only op log, wall-clock + Lamport order, repairs included |
| `MCP server` | §MCP | `tasker mcp`, same tool names/shapes as mcp-tasker; added `move_task`, `comment_task`, `label_task`; terse status signs; `{id, status, affected?}`; never syncs |
| `search` | §Search | CLI/MCP filters `--status --label --cat --parent` + free text over title/alias/description; `--all` covers closed; TUI `/` incremental filter keeping ancestors, `n`/`N`, `esc` |
| `migration: tasker upgrade` | §Migration | imports `.tasker/` (title, description, status, parent, order, fresh alias); archived → closed; prints old id → alias table; never deletes `.tasker/`; idempotent re-run |
| `polish` | §CLI, §Suggested slicing | `alias compact`, alias shell completion, `comment`, `label`, `todo`/`untodo`; labels and comments across CLI, TUI, MCP |

- [ ] **Step 1: Build `$T` and confirm** `$T --version` prints a version and `$T list --all` shows none of the titles above.
- [ ] **Step 2: Create each story** with `$T new "<title>" --cat features --desc "<summary + Spec: line>"`, in table order.
- [ ] **Step 3: Add the polish subtask** `$T add <polish-alias> "apply spec/plan labels to existing tasks" --desc "Once 'tasker label' exists, label every story created from a spec 'spec' and every plan subtask 'plan' (see CLAUDE.md)."`
- [ ] **Step 4: Verify** `$T list` shows the five stories under `features`, polish with `(+1 subtasks)` or its subtask; `$T view <alias>` for one story ends with its `Spec:` line.

### Task 3: Closed history stories

Each row: one story (`$T new "<title>" --desc ...`, no category), one subtask per plan (`$T add <story> "plan: <plan basename without date>" --desc "Plan: <path>"`), then `$T done <each subtask alias>`.

| Story title | Spec + sections | Plan(s) | Summary must cover |
|---|---|---|---|
| `read and write path` | rework §Data model, §CLI; Suggested slicing 1–2 | `plans/done/2026-11-28-tasker-core.md` | tasks as git-bug entities, `t:` labels, aliases, five statuses, auto-close, list/view/new/add/edit/status verbs (0.1.0) |
| `hierarchy and order` | rework §Hierarchy, §Ordering, §Self-healing; slice 3 | `plans/done/2026-11-29-tasker-hierarchy-and-order.md` | `move`, `order`, fractional keys + renormalisation, repairs written back (0.2.0) |
| `TUI read-only` | rework §TUI, §Sync (live refresh); slice 4 | `plans/done/2026-11-30-tasker-tui-read-only.md` | tree, folding categories, detail panel, live refresh from other processes (0.3.0) |
| `TUI interactive` | rework §TUI; slice 5 | `plans/done/2026-11-30-tasker-tui-interactive.md` | mark set, status keys, create/edit prompt, category, reparent, `J`/`K`, `$EDITOR` (0.3.0) |
| `versioning and changelog` | `specs/2026-11-29-versioning-design.md` | `plans/done/2026-11-30-versioning.md` | `--version` from tags, CHANGELOG.md, prepare-release skill (0.2.1) |
| `mcp-tasker migration guide` | `specs/2026-11-29-mcp-tasker-migration-guide-design.md` | `plans/done/2026-11-29-mcp-tasker-migration-guide.md` | README section: uninstall, PATH, `uvx` for old `.tasker/`, agent setup |
| `quick round` | `specs/2026-12-01-quick-round-design.md` | `plans/2026-12-01-quick-round.md` | list/command polish; tickets k2, i9, x5, e8, j6, e9, i5 (not moved); unreleased |

All paths are under `docs/superpowers/`; write them in full in the descriptions.

- [ ] **Step 1: Confirm** none of the titles exist in `$T list --all`.
- [ ] **Step 2: Create story, subtask, close subtask** for each row in order.
- [ ] **Step 3: Verify** `$T list` (no `--all`) shows none of these seven; `$T list --all` shows each as `[x]` with its plan subtask `[x]`.

### Task 4: Final check

- [ ] **Step 1:** `grep -nE '^#{2,3} ' docs/superpowers/specs/2026-11-27-tasker-go-rework-design.md` — every `§` name used in Tasks 2–3 appears.
- [ ] **Step 2:** `ls` each `Plan:` path — all exist.
- [ ] **Step 3:** `git status` clean apart from refs (board data lives in `refs/bugs/`, not the working tree); `git log -1` shows Task 1's commit.
