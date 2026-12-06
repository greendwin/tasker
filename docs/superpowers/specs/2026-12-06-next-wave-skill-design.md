# next-wave skill — design

Date: 2026-12-06. Status: approved. Size: small change.

## Intent

A brainstorming session that starts from the tasker board, not from a request. The skill
reads the board, proposes the next wave of work, and the user picks one. The rest is
ordinary brainstorming on that wave. The goals are to avoid building a feature on top
of bugs that would breed more bugs, and to keep backlog noise down by closing easy
fixes in batches.

## Goals

- **Survey.** `list --all` and `view` on any ambiguous task, plus the specs and plans
  that open stories cite. Each open item is sorted by what it is: bug, open question
  (`decide:` titles), test gap, cleanup, or feature. **Category names are not used:**
  review follow-ups are filed in whatever category the source story had.
- **Next feature.**
  1. If any story or task is in progress, finishing it is the feature wave. Its open
     subtasks are split into those that block it from closing and those that are noise
     and can be moved out.
  2. If nothing is in progress, offer up to three open stories whose description cites a
     spec that is not in `done/` yet. The design behind them is settled.
- **Blocking bugs come first.** A bug or `decide:` question is *blocking* when the next
  feature will build on the code or behaviour it lives in, so that new code would
  inherit it or make it worse. The check: the packages and functions the feature's
  spec and plan touch, compared with the code each bug names (grep its identifiers).
  If any blocker exists, the bugfix wave is the recommendation and is listed first.
- **Easy fixes are batched.** Easy means a clear fix and no design question. Easy fixes
  join the bugfix wave as one short design and one plan, not one per ticket (as in
  `2026-12-02-prototype-quick-wave-design.md`).
- **Proposal.** At most three waves. Each has its tickets as `alias/id`, a line on why,
  and the blockers it clears. One wave is recommended. The user picks a wave, merges
  waves (for example, the blockers looped into the feature wave), or names their own.
- **Hand-off.** Invoke `superpowers:brainstorming` with the chosen wave and the survey as
  its starting context. It continues as usual: questions, approaches, design doc,
  approval, `writing-plans`, then `prepare-plan`.

## Non-goals

- No board changes while surveying: no cancel, move, recategorize or status change. Any
  cleanup the survey suggests is part of a proposed wave.
- No product code; the brainstorming gate still applies.

## Constraints

- Run tasker as the repo's CLAUDE.md says (`go run ./cmd/tasker`, `--color never`), and
  follow its naming and spec/plan conventions.
- Commands that are portable across Linux and Windows (git, go, own file reads), the same
  as `prepare-release`.

## Approaches

- **Thin skill that hands off to brainstorming (chosen).** It does the survey and the
  proposal, then invokes `superpowers:brainstorming`. Plugin updates to brainstorming
  still apply.
- **Copy of brainstorming with the survey built in.** Rejected: it would drift from the
  plugin with every update.

## Decided

- It lives at `~/.claude/skills/next-wave/SKILL.md`, next to `prepare-plan` and
  `finalize-plan`, whose tasker model it shares. It has
  `disable-model-invocation: true`, so it runs only on `/next-wave`.
- An optional argument is a hint (a story alias, "bugs", "feature") that narrows the
  survey.

## Left to the builder

- The exact wording and layout of the proposal message.
- How deep to grep when matching bugs to the feature's code.
