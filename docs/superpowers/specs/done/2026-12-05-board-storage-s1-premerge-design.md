# Board storage S1 — pre-merge wave — design

Date: 2026-12-05. Status: approved. Size: small changes.

## Intent

S1 (p3/315e551) is in review. Board storage is experimental and opt-in, and nobody keeps real
data in it before S4, so most review tickets can wait for the slice that touches their
code. Before merging, fix what is cheap and what makes the experiment misleading: a
mistyped setting must be refused loudly, board commits must be valid git objects, the
refusal over old refs must not give harmful advice, and the spec must match the code
that ships.

## Goals

- **x1/49aada6, refuse unknown `tasker.storage` values.** Unset means the old storage, and
  `board` means the board. Any other value is refused when the repository opens, with an
  error that names the value, where it was set, and the accepted values. That covers an
  empty value, a bare key and a different case such as `Board`.
- **n9/a5c367b (1)(2), valid board commits.** The name and email in a board commit's author and
  committer are trimmed, with `<`, `>`, `\r` and `\n` stripped. When either ends up empty,
  it falls back to `tasker` / `tasker@localhost`. That includes a key that is present but
  empty. The commit message ends with a newline. A test checks that `git fsck --strict`
  accepts a board written with a hostile `user.name`.
- **e7/ad406a3, keep the strict opt-in; fix the refusal message.** With `tasker.storage=board`
  set and old refs present, `ErrOldRefsOnBoard` still refuses, but its message:
  - lists the old refs it found (the first few, plus a count of the rest);
  - says that if those refs are leftovers next to a real board, deleting them
    (`git update-ref -d <ref>`) lets the board open;
  - says that if they hold the repository's tasks, unsetting `tasker.storage` goes
    back to them.
- **Spec, `2026-12-04-board-storage-design.md`:**
  - §Which storage a repository uses: drop the "uses new storage" bullets that contradict
    the opt-in. State the rule as it stands until Y5: unset means old storage, `board`
    means board (refused while old refs exist), anything else is refused (e7/ad406a3, x1/49aada6).
  - §The storage layer: note that the periodic backstop for change watching is deferred
    to S2 (h4/96a20e8).
  - §Testing: the two-process concurrency test moves to S2 (u5/a225176).
  - §Repositories refused up front: shallow clones work in S1–S3, because
    `refs/tasker/data` has its own chain, but sync must fetch it unshallowed (w1/64bdfaf item 1).
- **w1/64bdfaf (2)(3), doc hygiene:**
  - Point `2026-11-27-tasker-go-rework-design.md` §Sync at f3/y2.
  - Move `2026-12-01-board-backfill-design.md` and `2026-12-01-board-backfill.md` to
    `done/`.
  - Mark `2026-12-04-board-storage-adapter.md` as superseded and move it to `done/`.
- **Board housekeeping:**
  - Close x1/49aada6 and e7/ad406a3 with this wave.
  - Edit n9/a5c367b down to its item (3), the author fixed at Open, and move it under S2 (z1/8713cee).
  - Re-file the rest under the slice that touches their code:
    - h4/96a20e8, z6/978a86f, g5/25ee985, s1/865c399, u5/a225176 and q7/f6ddc3b under S2 (z1/8713cee);
    - h0/82c91d3 under S3 (k7/0c85d8f); g8/8797cc3 under S2 (z1/8713cee); z9/c5e15ca under S4 (h9/e1deb09);
    - c5/3ff66d7 and w1/64bdfaf's remaining item (4) under Y5 (v1/0581be4).

## Non-goals

- n9/a5c367b (3) and clamping commit times to the parent's; z6/978a86f, h4/96a20e8, g5/25ee985, s1/865c399, u5/a225176, q7/f6ddc3b, c5/3ff66d7 in code.
- Any change to the old storage's behaviour.
- g1/7cdc779, which is unrelated to this branch.

## Approaches

1. Merge as is, re-file the tickets. Leaves the spec contradicting the code.
2. Re-file, plus docs-only spec fixes. No code to re-test.
3. **Chosen by the user:** option 2 plus the cheap code fixes (x1/49aada6, n9/a5c367b (1)(2), the
   refusal message). The user's reason: a typo in the setting must be reported loudly.

## Left to the builder

- Exact wording of the two error messages, in the style of the existing `tasker:` errors.
- How many old refs to list before "and N more" (my call: 5).
- Where the sanitizing lives (my call: one helper in `boardref.go` used when a commit
  is built).

## Testing

`go test ./... && TASKER_TEST_STORAGE=board go test ./...`. New tests:
- the unknown-value refusal, including empty and bare-key values;
- sanitizing and the fallbacks, with an fsck check of the result;
- the trailing newline;
- the refusal message lists the refs.
