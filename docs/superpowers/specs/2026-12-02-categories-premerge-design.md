# Categories round: pre-merge fixes

Triage of the board before merging `categories-round` into main.

## Intent

Fix what anyone pulling main would hit: the breaking `cat` change has to be
documented, the one-time category conversion has to converge, and the small
gaps in the new feature get closed. Larger cleanup and TUI work wait.

## Goals (before merge)

1. **o5** CHANGELOG Unreleased section: `cat <ref> [<slug>]` is replaced by
   `cat new/rename/rm/list` and `move --cat/--no-cat`; a converted board shows
   category bugs as stray root tasks in tasker 0.3 and older, so upgrade every clone.
2. **v9** Test that a conversion interrupted partway (category bug created, only
   some stories repointed) converges on the next Heal with no extra category left.
   **a6** Fold case when grouping legacy slugs for conversion.
3. **p1** Show `N` (new category) in the TUI key-hints bar.
4. **c1** `resolveOrderTask` surfaces the ambiguous-prefix error instead of the
   "cannot mix categories and tasks" refusal.
5. **y7** Trim the superseded "category is an attribute" paragraph in the rework spec.
6. **h2** Close as decided: task-wins stays. Aliases always end with a digit, so only
   an all-hex id prefix can collide with a category name, which is rare enough.

Each code fix is test-first; `go vet` and `go test ./...` pass before merge.

## At merge

Close g3 with w4/t2/k0, and i9, b2, y9.

## Non-goals

e5, q0, o3, d7, a3 and the TUI tickets (p8, d9, h8, z3, n5, q6, ...) stay open.

## Approaches

- Everything before merge: pulls in o3 cleanup and n5 move mode, separate projects.
- CHANGELOG only: leaves the one-time conversion unverified on real boards.
- **Chosen:** the middle set above.
