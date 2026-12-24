# Fixes after 0.6.1 — design

Date: 2026-12-24. Status: approved (lplan, three rounds). Size: small changes.

## Intent

A small-fixes wave after 0.6.1, released as 0.6.2: the user-visible bugs with a clear
fix, the `decide:` questions with an obvious answer, and short nit tickets. Features,
sync design (Y3/Y4, y6), performance (s1, h8) and larger refactors (s8's seams, a batch
Move for o2/w9) wait. The wave also replaces the milestone-only category rule with
milestones plus kinds.

## Goals

### Board layout (first step, before prepare-plan)

- CLAUDE.md's Board layout: categories are milestones or kinds. While a milestone
  category is open it takes the stories its work needs; every other story goes in a kind
  category: `features`, `bugs`, or `maintenance` (tests, cleanups, CI, release, workflow
  skills). This replaces "Categories are milestones" and the milestone wording in
  "Tasks created from specs and plans".
- `cat new features`, `cat new maintenance`; `after prototype` is removed once empty.
- Area stories go by their main kind:
  - features: p4 sync, u6 TUI, i4 CLI conveniences, a1 journal;
  - bugs: n7 storage and upgrade, t3 command reports, n4 move and order, r2 interrupts,
    k7 MCP;
  - maintenance: w3 code health, w0 workflow skills, y0 release and CI.
- p4 is renamed `sync`, k7 `MCP`.
- The wave's story `fixes after 0.6.1` (label `spec`) is filed in `bugs`; every ticket
  below moves under it. `bugs` stays as a category.

### TUI

- **f8** — in every text entry (the c/C prompt, inline `e` edit, category rename, `L`,
  the ref prompts), when the text differs from what it opened with, the first esc or
  ctrl+c keeps the text and the status bar reads `esc again to discard`; a second esc or
  ctrl+c closes. Any other key clears the pending discard. Unchanged text closes on the
  first esc, as today.
- **i8** — fixed in the app: for root stories, `Order` and `OrderFront` judge the movers
  against the roots of their own category (the anchor's for `Order`), not every root on
  the board. A placement that already holds within the category writes nothing, so TUI
  move mode ends with "nothing moved" and keeps the marks, and CLI `order` and MCP
  `order_tasks` write nothing either.

### CLI

- **s3** — `move` of several refs still stops at the first failed read-back; the error
  ends with `not tried: <refs>` naming the refs it did not reach.
- **b6** — `label`: on a read-back failure, headlines only for the tasks whose labels
  changed (SetLabels' result), then the error.
- **q5** — done/cancel refusals over unfinished work say "unfinished subtasks", in the
  CLI and in the TUI's question.
- **c4** — `CheckLabels` refuses adding `todo/all` everywhere: `label --add`, MCP
  `edit_task` labels and TUI `L`. Removing it stays allowed.
- **l1** — a create whose read-back fails still prints the reclaimed-alias notice.

### sync

- **l3** — when a MergeFailedError is present and the sync is interrupted, the failed
  tasks are printed to stderr before the interrupt status; the detail survives the
  gitbug defer.
- **r0** — a merge where every entity failed still reports mergedRoot's warnings and the
  round's remote-only top-level entries.
- **m0** — a comment at merge.go's identity-write rerun saying why it reruns.
- **i7** — the items its description lists.

### upgrade and editor

- **j4** — healAfterImport's error on the no-tickets path claims no import; the
  no-terminal refusal runs the heal before refusing.
- **ab1** — Git for Windows' vim fallback covers `argv[0] == "vim"` as well as `vi`.
- **w6** — boardRef.move returns `ctx.Err()` when cancelled during the rename retry.

### Code health and tests

- **k9** — the items its description lists.
- **i1** — a `!windows` test with `EDITOR=vi` and PATH holding only git, expecting the
  hint naming `vi`.
- **b4** — backup-path assertions compare paths after `filepath.EvalSymlinks`/`Clean`.
- **a5** — testrepo sets `core.longpaths=true`.
- **q7** — a test that stdout and stderr colour are decided apart, and the Long help
  line about user-scope servers outside a repository.
- **c3** — setup-tasker §3 treats only a non-zero exit with "No MCP server named" as not
  registered.
- **x3** — one `go test -race -timeout 30m ./internal/cli` run; a race found is fixed in
  this wave when small, else filed under w3.

### Settled without code

- **h6**, **a8** — keep today's behaviour; cancelled with a comment saying so.
- **j6** — the gap is accepted; cancelled with a comment.

### Follow-ups before merge (lplan, round after the final review)

The wave's own follow-ups with a known fix land on the branch before it merges:

- **e9** — `order` (CLI, MCP `order_tasks`, TUI move mode: all `app.Order`/`OrderFront`)
  given a root story from another category moves it into the anchor's category: its
  `t:cat:` label is replaced by the anchor's, or dropped when the anchor is
  uncategorised. No more false "Already after".
- **h6** — MCP `create_task`'s result gains `reclaimed` (alias/id of the closed task
  that lost its alias, omitted when none); on a read-back failure the error text ends
  with the reclaimed line.
- **b2** — once a partial merge has landed, sync classifies it with Ctrl+C held
  (`interrupt.Hold`, under `context.Background()`), so an interrupt cannot drop the
  failed list.
- **a8** — the cheap tidy-ups from its list (comments, tests, the f8 arm helper, the
  upgrade Join order and redundant sets, the README nuance); the CheckCategoryName
  export, OpenSubtasks' verb coupling, netFailed's guard, the 50ms timer and the go env
  file stay in a8.
- **x3** — run once gcc is installed.

## Non-goals

- o2/w9 (batch Move settling once), e5, o0, g2, i5, y6, h3, p3, f2, z6.
- The other `decide:` tickets, and the code-health nit lists o3, d7, a9, w2, g4, v1.
- TUI features: r9, s6, p2, i6, s0, aa3, m4.

## Process

- Branch `worktree-fixes`; subagent-driven; a failing test first for every code ticket;
  one commit per ticket, reviewed as it lands.
- After merge, prepare-release cuts 0.6.2.
