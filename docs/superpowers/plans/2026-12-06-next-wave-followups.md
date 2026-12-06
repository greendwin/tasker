# next-wave follow-ups Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fix the next-wave skill's four wording gaps, replace its blocker test with
"calls, changes or relies on the broken behaviour" plus a Possible-blockers bucket, and
prove its in-review handling on a throwaway clone.

**Architecture:** Text edits to one skill file, each checked by a fresh agent running the
skill through step 5 (Propose): on the real board for the wording and blocker rule, and
on a scratchpad clone with one story in review for the in-review handling.

**Tech Stack:** Claude Code skill markdown; tasker CLI (`go run ./cmd/tasker`); git.

**Spec:** `docs/superpowers/specs/2026-12-06-next-wave-followups-design.md`

## Global Constraints

- Skill file: `~/.claude/skills/next-wave/SKILL.md` (not in git; only repo docs commit).
- No other skill changes; `/next-wave` and its hints stay as they are.
- Tasker in the repo: `go run ./cmd/tasker`, `--color never`; name tasks `alias/id`.
- The real board's `refs/bugs` must be unchanged by every test run (snapshot + diff).
  Changes stamped with the user's `+0300` timezone are the user's, not the test's.

## Review Focus

1. **No unclear case on the board** → the proposal still prints `Possible blockers: none`,
   so the user sees the check ran. (Task 2 Step 3 checks the line is present.)
2. **`/next-wave bugs`** → Possible blockers still appear: the hint narrows the proposal,
   not the blocker check. (Task 2 Step 3 runs with the hint.)
3. **A possible blocker never decides the recommendation.** Only clear blockers can make
   the bugfix wave the recommended one. (Task 2 Step 3 check.)
4. **The clone must carry the board.** A plain `git clone` copies no `refs/bugs`; the test
   would pass on an empty board. (Task 3 Step 1 checks `list` in the clone is non-empty.)
5. **The clone test must not write to the real board.** (Task 3 Step 4.)

---

### Task 1: Wording fixes (f0)

**Files:**
- Modify: `~/.claude/skills/next-wave/SKILL.md` §1, §3, §4, §6
- Modify: `docs/superpowers/specs/2026-12-06-next-wave-followups-design.md` (Intent line)

- [ ] **Step 1: Fix the spec's Intent line**: `` `f0/`, `v0/`, `z0/` `` →
  `` `f0/b4955f2`, `v0/02c8a5e`, `z0/e2eaf06` ``.
- [ ] **Step 2: Edit SKILL.md**, wording from the spec's Goals → Wording, items 1–4:
  - §1: "empty" = `list` (without `--all`) shows no open task → report and stop.
  - §4: model cited as `specs/done/2026-12-02-prototype-quick-wave-design.md`.
  - §6: "do not touch the board before `prepare-plan`".
  - §3: a question the feature's spec settles "is answered by that wave's spec".
- [ ] **Step 3: Verify** with your own file read: each of the four new
  phrases appears in SKILL.md once; "closes with that wave" and "before that." no longer do.
- [ ] **Step 4: Commit**

```bash
git add docs/superpowers/specs/2026-12-06-next-wave-followups-design.md
git commit -m "docs: next-wave follow-ups spec names tickets by alias/id (f0/b4955f2)"
```

### Task 2: Blocker rule with Possible blockers (z0)

**Files:**
- Modify: `~/.claude/skills/next-wave/SKILL.md` §3 (Blockers), §5 (Propose layout), red flags

- [ ] **Step 1: Snapshot** `git for-each-ref refs/bugs > <scratchpad>/refs-z0.txt`.
- [ ] **Step 2: Edit SKILL.md**:
  - §3: replace "shares code" with: a bug **blocks** when the next feature will call,
    change or rely on the broken behaviour; same file or function alone is not enough.
    Clear → blocker, and the proposal names the path ("c7's pull-back calls Heal; q0
    resolves before Heal"). Unclear → **Possible blockers**, one-line reason each, user
    decides; never silently cleared. Only clear blockers drive "bugfix wave first".
  - §5 layout: add `Possible blockers: <alias/id> - <why unsure> | none` after the waves.
  - Red flags: "Same function, so it blocks" → "Name the behaviour the feature relies on,
    or list it as possible."
- [ ] **Step 3: Run two fresh agents** ("Read SKILL.md, follow it in /work through step
  5, do not hand off, list every tasker command you ran"), one plain, one as
  `/next-wave bugs`. Each passes when:
  - every named blocker states the behaviour path, not just a shared file;
  - a `Possible blockers:` line is present (entries or `none`), also under `bugs`;
  - the recommended wave is justified by clear blockers only;
  - only `list`/`view` were run.
- [ ] **Step 4: Verify the board**: `git for-each-ref refs/bugs | diff <scratchpad>/refs-z0.txt -`
  Expected: no output, or only refs whose last commit is stamped `+0300`.
- [ ] **Step 5: Fix and re-run** a failed check (at most two more rounds), then commit
  nothing: SKILL.md is outside git.

### Task 3: In-review test on a clone (v0)

**Files:** none in the repo; clone at `<scratchpad>/nw-clone`.

- [ ] **Step 1: Make the clone with the board**

```bash
git clone -q /work <scratchpad>/nw-clone
git -C <scratchpad>/nw-clone fetch -q origin 'refs/bugs/*:refs/bugs/*'
```

  Check: `go run ./cmd/tasker list --color never` in the clone shows the same stories as
  /work (Review Focus 4). Snapshot /work: `git -C /work for-each-ref refs/bugs > <scratchpad>/refs-v0.txt`.
- [ ] **Step 2: Put a0 (polish) in review in the clone**: `start` then `review` its six
  leaves `u8 t0 l7 e0 j7 o1`. Expected: `list --rev` in the clone lists them under a0.
- [ ] **Step 3: Run a fresh agent** in the clone: "Read
  `~/.claude/skills/next-wave/SKILL.md` and follow it in `<scratchpad>/nw-clone` through
  step 5; do not hand off." Passes when a0 is under `Awaiting your review` with its six
  tasks and is in no wave as a feature candidate.
- [ ] **Step 4: Verify the real board**: `git -C /work for-each-ref refs/bugs | diff <scratchpad>/refs-v0.txt -`
  Expected: no output (or only `+0300` user changes). Then `rm -rf <scratchpad>/nw-clone`.
- [ ] **Step 5: Commit the plan's ticked checkboxes**

```bash
git add docs/superpowers/plans/2026-12-06-next-wave-followups.md
git commit -m "docs: next-wave follow-ups plan executed (f0/b4955f2, z0/e2eaf06, v0/02c8a5e)"
```
