# Prototype ids follow-ups — design

Date: 2026-12-06. Status: approved. Size: small change.

## Intent

Close the four follow-ups the final review of `2026-12-06-prototype-decisions-and-ids-design.md`
left on the board, rather than carry them forward (quality over speed).

## Goals

- **s2/d5a7cae.** `2026-12-04-task-storage-and-sync-design.md` §Intent gets one line pointing
  at the decision that the remote board is the hidden ref `refs/tasker/data`
  (`2026-12-04-board-storage-design.md` §S4); the §Goals bullet naming the `tasker/board`
  branch is marked superseded the same way. The old text stays as the record.
- **p9/f8a1f25.** A TUI test with a narrow window (panel at full window width) pins that the
  detail header's `alias/shortid:` token is not split by the wrap.
- **p2/52e6688.** One CLI end-to-end test runs `view` and `done` with `alias/<id>` and checks
  each acts on the task the id names.
- **m2/851e711 → n6/8014e66.** Keep the pasted output as it is; add one line above it saying
  the aliases in it are quoted command output, not task refs. Then close m2/851e711.

## Non-goals

- Rewriting the superseded sync spec text.
- Changing how the panel wraps.

## Approaches

- n6/8014e66: **(a) keep the paste plus a note**, chosen by the user; (b) rewrite the aliases
  to `alias/id`, rejected because it falsifies the quote; (c) trim the paste, rejected because
  the length is the evidence of the noise.
- The other three have one sensible way each.

## Left to the builder

Test names, the exact window width (narrower than the tree-beside-panel threshold, wider than
the header token), and the note's wording.

## Testing

`go test ./... && TASKER_TEST_STORAGE=board go test ./...`.
