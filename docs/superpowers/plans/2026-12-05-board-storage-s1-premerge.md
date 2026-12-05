# Board storage S1 pre-merge wave Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Before S1 merges: refuse unknown `tasker.storage` values, write fsck-valid board commits, give the old-refs refusal accurate advice, align the spec with the code, and re-file the remaining review tickets.

**Architecture:** All code changes are in `internal/gitbug`: `open.go` (storage selection, refusal) and `boardref.go` (commit building). The rest is docs and `tasker` board commands.

**Tech Stack:** Go, go-git `object.Signature`, `github.com/git-bug/gitconfig` v0.2.0 (`Config.Get`, `Entry.Implicit`, `Entry.Origin.File`).

**Spec:** `docs/superpowers/specs/2026-12-05-board-storage-s1-premerge-design.md`

## Global Constraints

- Run the suite under both storages: `go test ./... && TASKER_TEST_STORAGE=board go test ./...`.
- Errors start with `tasker: `, in the style of the existing sentinels in `open.go`.
- No change to the old storage's behaviour when `tasker.storage` is unset.
- Use `go run ./cmd/tasker`, not `tasker` on PATH.
- Commits end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Do not run `tasker done` on tickets in commit steps; Task 5 handles the board.

## Review Focus

- `tasker.storage` set in the global config, not the repo's: the unknown-value error must name that file → Task 1 test `TestOpenRefusesUnknownStorage/global`.
- A hostile name whose only content is stripped characters (`<>`): falls back to `tasker`, not an empty name → Task 3 `TestSanitizeIdentity`.
- A name with internal spaces (`Ada  Lovelace`): only the ends are trimmed; inner text is kept → Task 3 `TestSanitizeIdentity`.
- Remote-tracking old refs in the refusal: listed by full name (`refs/remotes/gone/identities/<id>`) so `git update-ref -d` works when pasted → Task 2 test.
- `errors.Is(err, ErrOldRefsOnBoard)` keeps working after the message gains the ref list (existing tests pin it).

---

### Task 1: Refuse unknown `tasker.storage` values (x1)

**Files:**
- Modify: `internal/gitbug/open.go` (`usesBoard`, the `var` block, `open`)
- Modify: `CHANGELOG.md` (Unreleased bullet)
- Test: `internal/gitbug/open_test.go`

**Interfaces:**
- Produces: `var ErrUnknownStorage = errors.New("tasker: unknown tasker.storage value")`; `func usesBoard(cfg *gitconfig.Config) (bool, error)`.

- [ ] **Step 1: Write the failing test** `TestOpenRefusesUnknownStorage`, table-driven. Each case uses `newRepo(t, "")` and calls `expectOpenError(t, dir, gitbug.ErrUnknownStorage)`. Also assert that `err.Error()` contains the value in quotes, the config file path, and `board`, and that `refs/tasker/data` and `refs/bugs` are absent afterwards.
  - `typo`: `git config tasker.storage borad`; message contains `"borad"` and `.git/config`.
  - `case`: `git config tasker.storage Board`.
  - `empty`: `git config tasker.storage ""`.
  - `bare key`: append `"[tasker]\n\tstorage\n"` to `<dir>/.git/config`; message says the key has no value.
  - `global`: set `HOME` (and `XDG_CONFIG_HOME`) to `t.TempDir()` with `t.Setenv`, write `[tasker]\n\tstorage = legacy\n` to `$HOME/.gitconfig`, open a fresh repo with no local setting; message contains that `.gitconfig` path.

  Add a positive check that `TestBoardStorageIsOptIn` still covers unset (old storage) and `board`. It already does, so leave it unchanged.

- [ ] **Step 2: Run it to verify it fails**

  Run: `go test ./internal/gitbug -run TestOpenRefusesUnknownStorage -v`
  Expected: FAIL (`undefined: gitbug.ErrUnknownStorage`).

- [ ] **Step 3: Implement.** `usesBoard` reads `cfg.Get("tasker.storage")` (the last entry, by git's precedence):
  - absent → `false, nil`;
  - `Value == "board"` and not `Implicit` → `true, nil`;
  - otherwise → `fmt.Errorf("%w %q in %s; use \"board\" or unset it", ErrUnknownStorage, value, file)`.

  A bare key reads `has no value` in place of `%q`. `file` is `Entry.Origin.File`; when that is `""`, say `the command line`. `open` returns the error before any repository is opened, right after `checkRepoFormat`.

  Update the Unreleased CHANGELOG bullet with one sentence: any `tasker.storage` value other than `board` is refused.

- [ ] **Step 4: Run tests.** Run `go test ./internal/gitbug -run 'TestOpenRefusesUnknownStorage|TestBoardStorageIsOptIn' -v` and expect PASS. Then run the full suite under both storages and expect PASS.

- [ ] **Step 5: Commit** `fix(gitbug): refuse an unknown tasker.storage value (x1)` with `open.go`, `open_test.go`, `CHANGELOG.md`.

### Task 2: The old-refs refusal lists the refs and stops advising a blind unset (e7)

**Files:**
- Modify: `internal/gitbug/open.go` (`ErrOldRefsOnBoard`, `hasOldRefs` → `oldRefs`, `open`)
- Test: `internal/gitbug/open_test.go` (`TestOpenRefusesBoardWithOldRefs`)

**Interfaces:**
- Produces: `func oldRefs(ctx context.Context, git *repository.GoGitRepo) ([]string, error)`. It returns full ref names (`refs/bugs/<id>`, `refs/identities/<id>`, `refs/remotes/<r>/{bugs,identities}/<id>`), sorted; empty means none.

- [ ] **Step 1: Write the failing test.** In each of the three existing subtests of `TestOpenRefusesBoardWithOldRefs`, keep the `errors.Is` check and add a check that `err.Error()` contains:
  - the full name of one ref the subtest created: `refs/bugs/<id>` for local, `refs/remotes/origin/bugs/<id>` and `refs/remotes/gone/identities/<id>` for the tracking cases;
  - `git update-ref -d`;
  - `unset tasker.storage`.

  Add subtest `many refs`: create 7 old tasks, which with the identity makes at least 8 refs. Assert that exactly 5 lines start with `  refs/` and that the message contains `and 3 more` (compute the expected count from `git for-each-ref refs/bugs refs/identities | wc -l` minus 5).

- [ ] **Step 2: Run it to verify it fails**

  Run: `go test ./internal/gitbug -run TestOpenRefusesBoardWithOldRefs -v`
  Expected: FAIL (message lacks the ref names).

- [ ] **Step 3: Implement.** Reword the sentinel to `tasker: tasker.storage=board is set, but this repository has tasks in the old storage`. `open` wraps it, ending with no trailing newline:

  ```
  <sentinel>:
    <ref 1>
    ...
    <ref 5>
    and N more
  If these are leftovers beside a board in refs/tasker/data, delete them with
  git update-ref -d <ref> and the board opens. If they hold this repository's tasks,
  unset tasker.storage to keep using them until migration is available.
  ```

  The `and N more` line appears only when there are more than 5 refs. `oldRefs` replaces `hasOldRefs`, using the same namespaces and remote rule but collecting names instead of stopping at the first.

- [ ] **Step 4: Run tests.** Run the test above and expect PASS. Then run the full suite under both storages and expect PASS.

- [ ] **Step 5: Commit** `fix(gitbug): the old-refs refusal names the refs and both ways out (e7)`.

### Task 3: Board commits are fsck-valid (n9 items 1 and 2)

**Files:**
- Modify: `internal/gitbug/boardref.go` (new `sanitizeIdentity`, `boardMessage`)
- Modify: `internal/gitbug/open.go` (build `who` through `sanitizeIdentity`)
- Test: `internal/gitbug/boardref_test.go`

**Interfaces:**
- Produces: `func sanitizeIdentity(who commitIdentity) commitIdentity`. Trims spaces at both ends, removes every `<`, `>`, `\r` and `\n`, trims again, and falls back to `Name: "tasker"` and `Email: "tasker@localhost"` for whichever part is empty.
- `boardMessage(ns, key string) string` now ends in `"\n"`.

- [ ] **Step 1: Write the failing tests** in `boardref_test.go`.
  - `TestSanitizeIdentity`, table of input → want:
    - `{"Ada Lovelace","ada@x.org"}` → unchanged
    - `{"  Ada  Lovelace ","ada@x.org"}` → `{"Ada  Lovelace","ada@x.org"}`
    - `{"Ev<il> \nUser","<e@x>"}` → `{"Evil User","e@x"}`
    - `{"",""}` → `{"tasker","tasker@localhost"}`
    - `{"<>","\r\n"}` → `{"tasker","tasker@localhost"}`
  - `TestBoardMessageEndsInNewline`: `boardMessage("bugs","0123456789")` == `"tasker: bugs 0123456\n"`.
  - `TestHostileIdentityPassesFsck`: build a boardRef with `openBoardRef(git, gitDir, sanitizeIdentity(commitIdentity{"Ev<il>\nUser", "a>b@x\r"}))` using `newBoardRef`'s repo setup. Commit the empty tree (`git mktree </dev/null`) as a root commit with `boardMessage("bugs","abc")`, move the ref, then run `git fsck --strict` in the dir and require exit 0. Also check that `git cat-file -p refs/tasker/data` ends in `"\n"`.

- [ ] **Step 2: Run them to verify they fail**

  Run: `go test ./internal/gitbug -run 'TestSanitizeIdentity|TestBoardMessageEndsInNewline|TestHostileIdentityPassesFsck' -v`
  Expected: FAIL (`undefined: sanitizeIdentity`).

- [ ] **Step 3: Implement** `sanitizeIdentity` and the newline in `boardref.go`. In `open.go`, set `who := sanitizeIdentity(commitIdentity{Name: cfg.Value("user.name", ""), Email: cfg.Value("user.email", "")})`. The fallback now lives in one place.

- [ ] **Step 4: Run tests.** Run the tests above and expect PASS. Then run the full suite under both storages and expect PASS. `TestBoardCommitsAreOneChain` reads `%s`, so the newline does not affect it.

- [ ] **Step 5: Commit** `fix(gitbug): sanitize board commit identities; end messages in a newline (n9)`.

### Task 4: Spec and doc hygiene (e7, x1, h4, u5, w1 items 1–3)

**Files:**
- Modify: `docs/superpowers/specs/2026-12-04-board-storage-design.md`
- Modify: `docs/superpowers/specs/2026-11-27-tasker-go-rework-design.md` (§Sync)
- Move: `docs/superpowers/specs/2026-12-01-board-backfill-design.md` → `specs/done/`
- Move: `docs/superpowers/plans/2026-12-01-board-backfill.md` → `plans/done/`
- Move: `docs/superpowers/plans/2026-12-04-board-storage-adapter.md` → `plans/done/`, with a first line under the title: `Superseded by 2026-12-04-board-storage-s1.md; not executed.`

- [ ] **Step 1: §Which storage a repository uses.** Replace the three bullets about old refs, new storage and both. State the rule that holds until Y5:
  - unset → old storage;
  - `board` → board, refused while any old ref (local or `refs/remotes/*/{bugs,identities}`) exists, with the message listing them;
  - any other value, an empty one or a bare key → refused, naming the value and file.

  Keep the existing paragraph on what happens when sync ships and after S4, and say it replaces this rule then.

- [ ] **Step 2: §The storage layer, change watching.** After the sentence about fsnotify with git-bug's periodic source as backstop, add: `S1 ships fsnotify (with polling only where fsnotify is unavailable); the periodic backstop lands in S2 (h4).`

- [ ] **Step 3: §Testing.** Change the concurrency bullet to `Concurrency (goroutines in S1; two processes in S2, u5): ...`.

- [ ] **Step 4: Shallow clones.** In the section listing repositories refused up front, add: `Shallow clones are not refused: refs/tasker/data is its own commit chain, so S1–S3 work in them; sync must fetch refs/tasker/data unshallowed.` If the section is titled differently, use the one that lists partial clone, reftable and SHA-256.

- [ ] **Step 5: Rework spec §Sync.** Add one line at the top of `2026-11-27-tasker-go-rework-design.md` §Sync: `Outdated: sync is now designed in 2026-12-04-board-storage-design.md (stories f3 and y2).`

- [ ] **Step 6: Move the files** with `git mv` and add the superseded line to the adapter plan.

- [ ] **Step 7: Check.** Run `grep -rn "board-backfill\|board-storage-adapter" docs/ CLAUDE.md README.md`. Every hit must point at a path that exists, either a bare file name or one under `done/`.

- [ ] **Step 8: Commit** `docs: board spec matches S1's storage rule; defer backstop and two-process test to S2; doc hygiene (e7, x1, h4, u5, w1)`.

### Task 5: Board housekeeping

No code. Run from this checkout, after the user approves the merge-ready branch (not in a commit step).

- [ ] **Step 0: Record the wave.** Run `go run ./cmd/tasker add p3 "S1 pre-merge wave"` with the description `Refuse unknown tasker.storage; fsck-valid board commits; old-refs refusal lists refs; spec aligned. Plan: 2026-12-05-board-storage-s1-premerge.md`. Then mark it review.
- [ ] **Step 1: Close the decided tickets.** Run `go run ./cmd/tasker done x1 e7`.
- [ ] **Step 2: Trim n9.** Run `go run ./cmd/tasker edit n9`. Retitle it `board commits keep the author read at Open` and keep only item 3 plus the optional commit-time clamp, with the `Found by:` line.
- [ ] **Step 3: Re-file the tickets.**
  - `go run ./cmd/tasker move n9 h4 z6 g5 s1 u5 q7 g8 z1`
  - `go run ./cmd/tasker move h0 k7`
  - `go run ./cmd/tasker move z9 h9`
  - `go run ./cmd/tasker move c5 w1 v1`
- [ ] **Step 4: Trim w1.** Edit w1's description down to item (4), the README and help text on Y5.
- [ ] **Step 5: Verify.** Run `go run ./cmd/tasker list` and check:
  - none of those tickets remain as root stories;
  - z1, k7, h9 and v1 show their new subtasks;
  - p3 is still in review.

  If a `move` refuses a ref because the target is closed or the move is wrong, stop and report it rather than forcing it.
