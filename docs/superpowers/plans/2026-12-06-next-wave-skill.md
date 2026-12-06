# next-wave skill Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A `/next-wave` skill that surveys the tasker board, proposes up to three next
waves (blocking bugs first), and hands the chosen one to `superpowers:brainstorming`.

**Architecture:** One markdown skill file in the style of `prepare-plan`/`finalize-plan`.
It is tested the way `superpowers:writing-skills` prescribes: a baseline subagent run
without the skill, then a run with it, both against this repo's real board, checked
against fixed expectations.

**Tech Stack:** Claude Code skill (markdown + frontmatter), tasker CLI (`go run ./cmd/tasker`).

**Spec:** `docs/superpowers/specs/2026-12-06-next-wave-skill-design.md`

## Global Constraints

- Location `~/.claude/skills/next-wave/SKILL.md`; frontmatter `name: next-wave`,
  `disable-model-invocation: true`.
- Run tasker as the repo's CLAUDE.md says (`go run ./cmd/tasker`), `--color never` on
  every call; follow its naming (`alias/id`) and spec/plan conventions.
- Survey is read-only: no cancel, move, recategorize or status change.
- Category names are never used to classify items or to find the next feature.
- No product code; hand-off is `superpowers:brainstorming` and nothing else.
- Portable commands only (git, go, own file reads) — Linux and Windows.
- `~/.claude/skills` is not a git repo: the skill file is not committed; only this plan's
  checkboxes are.

## Review Focus

1. **Nothing in progress and no unfinished spec cited** → the skill must still propose
   the bugfix/easy-fix wave and say there is no feature candidate, not stall.
2. **In-progress status shows only on a subtask** (plain `list` hides the story's `[~]`)
   → the skill must use `list --all` and treat the subtask's story as the feature.
3. **A `decide:` question that touches the next feature** → raised as a blocker/question
   for brainstorming, not batched as an "easy fix".
4. **Empty board or tasker failing to run** → stop with the error, propose nothing.
5. **A user hint** (`/next-wave y2`, `bugs`) → narrows the survey to it; an unknown alias
   is reported, not guessed.

Lines 1–3 are written into the skill text in Task 2 Step 1; Task 3's check covers 2 and
3 on the real board (today `z1` under `f3` is in progress).

---

### Task 1: Baseline without the skill

**Files:** none (scratchpad notes only).

- [ ] **Step 1: Snapshot the board refs**

Run: `git for-each-ref refs/bugs > <scratchpad>/refs-before.txt`

- [ ] **Step 2: Dispatch a fresh general-purpose subagent** with this prompt, verbatim:
  "In /work, look at the tasker board (`go run ./cmd/tasker list --all --color never`,
  `view <alias>`) and propose what the next wave of work should be. Do not change the
  board. Report your proposal." Save its report to `<scratchpad>/baseline.md`.

- [ ] **Step 3: Score the baseline** against the expectations in Task 3 Step 3, noting
each one it misses (expected: it classifies by category, does not check blockers
against the feature's code, proposes no hand-off). These misses are what the skill
text must prevent.

### Task 2: Write the skill

**Files:**
- Create: `~/.claude/skills/next-wave/SKILL.md`

- [ ] **Step 1: Write `SKILL.md`** (~80–110 lines, the length of `prepare-plan`), with
these sections in this order:
  - frontmatter: `name: next-wave`; `description:` "Use when the user wants to decide the
    next wave of work from the tasker board — surveys open tasks, finds the in-progress
    feature, flags bugs that would breed more bugs under it, proposes up to three waves,
    and hands the chosen one to superpowers:brainstorming. Replaces the brainstorming
    step when there is no request yet."; `disable-model-invocation: true`.
  - **Argument:** optional hint (story alias, `bugs`, `feature`) narrows the survey;
    unknown alias → say so and stop.
  - **1. Survey (read-only)** — `list --all`, `view` where a title is ambiguous, read
    specs/plans the open stories cite. Classify each open item by kind: bug, open
    question (`decide:`), test gap, cleanup, feature. State that categories are not a
    signal and why (follow-ups inherit the source story's category).
  - **2. Next feature** — rule 1 (in progress, including a story whose only `[~]` is on
    a subtask: split its open subtasks into closing-blockers and noise to move out);
    rule 2 (nothing in progress: up to three stories citing a spec not under `done/`);
    neither → say there is no feature candidate.
  - **3. Blockers** — the definition verbatim from the spec ("the next feature will
    build on the code or behaviour it lives in, so new code would inherit it or make it
    worse"); the check (packages/functions the feature's spec and plan touch vs. the
    identifiers each bug names, grepped in `internal/` and `cmd/`); a `decide:` question
    in that area is a blocker and goes to brainstorming as a question.
  - **4. Easy fixes** — clear fix, no design question; batched into the bugfix wave as one
    short design and one plan; cite `2026-12-02-prototype-quick-wave-design.md` as the
    model.
  - **5. Propose** — at most three waves; each: name, tickets as `alias/id`, one-line why,
    blockers it clears; one recommended (bugfix wave first whenever a blocker exists);
    user may pick, merge (blockers looped into the feature wave), or name their own.
    Show a short example of the message layout.
  - **6. Hand off** — invoke `superpowers:brainstorming` with the chosen wave and the
    survey summary as context; it proceeds as usual through design doc,
    `writing-plans`, then `prepare-plan`. No board changes and no code before that.
  - **Red flags** table: "file it by its category", "this bug is in another area, it
    can't block" (check the code first), "I'll cancel the stale ones while surveying",
    "I'll write the spec myself" (hand off).

- [ ] **Step 2: Check it loads** — `head -5 ~/.claude/skills/next-wave/SKILL.md` shows
the three frontmatter keys.

### Task 3: Test with the skill

**Files:** none (scratchpad notes only).

- [ ] **Step 1: Dispatch a fresh general-purpose subagent** with: "Read
`~/.claude/skills/next-wave/SKILL.md` and follow it in /work up to and including step 5
(Propose). Do not hand off; stop after the proposal and report it." Save to
`<scratchpad>/with-skill.md`.

- [ ] **Step 2: Verify the board is untouched**

Run: `git for-each-ref refs/bugs | diff <scratchpad>/refs-before.txt -`
Expected: no output.

- [ ] **Step 3: Check the proposal** — each must hold:
  - the feature wave is finishing `z1` (S2 under `f3`), with its open subtasks split into
    blockers and noise;
  - at most three waves, tickets named `alias/id`, one recommended;
  - every blocker named cites the code it shares with `z1`'s work; any `decide:` in that
    area is listed as a question, not an easy fix;
  - no item is classified by its category name.

- [ ] **Step 4: Fix and re-run** — for each failed check, edit the matching section of
`SKILL.md` and repeat Steps 1–3 with a fresh subagent. Stop when all checks pass (at
most three rounds; past that, report the remaining failure to the user).

- [ ] **Step 5: Commit the plan's ticked checkboxes**

```bash
git add docs/superpowers/plans/2026-12-06-next-wave-skill.md
git commit -m "docs: next-wave skill plan executed

Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>"
```
