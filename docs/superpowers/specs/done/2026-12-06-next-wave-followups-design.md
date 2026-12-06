# next-wave follow-ups — design

Date: 2026-12-06. Status: approved. Size: small change.

## Intent

Close the three follow-ups from the next-wave skill (`f0/b4955f2`, `v0/02c8a5e`, `z0/e2eaf06`): make its text
unambiguous, prove its in-review handling, and make blocker calls stable enough to trust.
The source spec is `2026-12-06-next-wave-skill-design.md`.

## Goals

- **Wording (f0).** In `~/.claude/skills/next-wave/SKILL.md`:
  1. §1: "empty" means no open task (`list` without `--all` shows nothing) → stop.
  2. §4: cite the quick-wave model as `specs/done/2026-12-02-prototype-quick-wave-design.md`.
  3. §6: "do not touch the board before `prepare-plan`".
  4. §3: a question the feature's spec settles "is answered by that wave's spec".
- **Blocker rule (z0).** "Blocks" means the next feature will **call, change or rely on
  the broken behaviour**. Being in the same file or function is not enough by itself.
  - Clear case → blocker. The proposal names the path ("c7's pull-back calls Heal; q0
    resolves before Heal").
  - Unclear case → a new **Possible blockers** line in the proposal, each with a one-line
    reason. The user decides. It never silently becomes "cleared".
  - Only clear blockers drive the "bugfix wave first" recommendation.
- **In-review test (v0).** Clone the repo into the scratchpad, `review` the leaf tasks
  of one story there, and run the skill on the clone through step 5. It passes when that
  story appears under "Awaiting your review" and not as a feature candidate, and your
  real board's refs are unchanged.

## Non-goals

- No other changes to the skill. Its interface (`/next-wave` and its hints) stays.

## Approaches (z0)

- Same code (the plan edits the same function): stable, but flags neighbours and misses
  bugs in code the feature only calls. Rejected.
- Same behaviour, judged: matches "bugs that breed more bugs", but varies between runs.
- **Same behaviour plus a "possible blockers" bucket (chosen):** clear calls stay
  automatic, and unclear ones go to the user instead of flipping between runs.

## Left to the builder

- Which story to put in review in the clone (any story with leaf tasks).
- Exact wording of the new rule and the proposal line.
