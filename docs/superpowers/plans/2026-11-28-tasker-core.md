# tasker Core (Read Path + Write Path) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A working `tasker` CLI in Go that stores tasks as git-bug entities and can list, view, create, edit and move tasks through all five statuses, with parent auto-close.

**Architecture:** Four layers, each testable without the one above it. `internal/task` is the pure model — label vocabulary, status derivation, hierarchy, ordering, aliases, ref resolution — and imports nothing. `internal/gitbug` is the only package that imports git-bug; it opens a repository, reads snapshots into `task.Snapshot` values, and applies writes. `internal/render` turns a `*task.Board` into terminal text. `internal/app` composes the three for the cobra commands in `internal/cli`.

**Tech Stack:** Go, [git-bug](https://github.com/git-bug/git-bug) as a pinned library dependency, [cobra](https://github.com/spf13/cobra) for the CLI, [fatih/color](https://github.com/fatih/color) for terminal styling, standard `testing` with table tests and golden strings.

**Spec:** `docs/superpowers/specs/2026-11-27-tasker-go-rework-design.md`

**Approved layout:** `.superpowers/brainstorm/1433-1795818764/content/tui-layout.html`, mockup **A**, published at <https://claude.ai/artifact/2qzixGoCr7BMscvZTRfFwB>. It is a TUI mockup, but **CLI output matches it** — same indentation, same marker column, same category headers, same annotation column, same colours. Where it and the Python tool disagree, the mockup wins; the differences section below lists every place they do. Open the HTML and read the `<span class="...">` classes next to the `.id/.done/.rev/.prog/.canc/.dim/.hdr/.mark` rules in its `<style>` block — that is where the colours in Task 5 come from.

**Reference implementation:** `references/mcp-tasker/` is a clone of the Python tool being rebuilt. Where the spec says a behaviour is "preserved verbatim", that tree is the authority — read it rather than guessing. The rendering this plan pins was read out of `references/mcp-tasker/src/tasker/cli/_print_utils.py` (`format_task_list_item`, `print_task`) and `src/tasker/cli/_view_commands.py`. Its test suite under `references/mcp-tasker/tests/` is the best description of the edge cases, especially `test_order_display.py`, `test_view_commands.py` and `test_done_commands.py`.

**Scope:** This plan covers slices 1 and 2 of the spec's suggested slicing — the read path and the write path. Out of scope here, each getting its own plan later: `move`/reorder/renormalisation and the self-healing *writer* (slice 3), the TUI (4–5), sync and journal (6), MCP (7), search (8), migration (9), polish (10).

## Global Constraints

- **Go** with `go 1.23` in `go.mod`.
- **Windows, Linux and macOS are all supported.** Every path goes through `path/filepath`; nothing assumes a POSIX shell, `/` separators, or a TTY.
- **git-bug is a dependency, not a fork.** `go.mod` pins an exact released tag (no `latest`, no pseudo-version). `internal/gitbug` is the only package in the tree permitted to import any `github.com/git-bug/...` package — Task 1 adds a test that enforces this.
- **The five statuses are exactly** `pending`, `in-progress`, `in-review`, `done`, `cancelled`, derived from git-bug open/closed plus an optional `t:status:` label per the spec's table.
- **Reserved label prefixes, verbatim:** `t:parent:`, `t:ord:`, `t:status:`, `t:cat:`, `t:alias:`. Any label beginning `t:` is reserved and never appears in a user-facing label list.
- **Hierarchy is capped at three levels** — story → task → subtask. The model permits deeper nesting; creation refuses it.
- **Fractional index alphabet:** `0123456789abcdefghijklmnopqrstuvwxyz`, whose character order matches ASCII byte order, so keys compare with plain `<`.
- **Alias space:** `<letter><digit>` (260 slots), then `<letter><letter><digit>` (6760 more). **Digits run 1–9 then 0**, so the space is `a1`…`a9`, `a0`, `b1`…`b9`, `b0`, … `z0`, then `aa1`, …, `zz0`.
- **Aliases are allocated at random, not in sequence** — `a2 c3 x8` reads better and is less confusable than `a1 a2 a3`.
- **A closed task can lose its alias.** When the 260 two-character slots are all taken, the next allocation reclaims one from a closed (done or cancelled) task, oldest first. Only when every one of the 260 is held by an *open* task does allocation move into the three-character space.
- **Siblings sort by `(t:ord:` key`, entity id)` ascending.** A task with no `t:ord:` key sorts after every task that has one.
- **The annotation column is 58** — every right-hand annotation (`(+N subtasks)`, `<<<`, a category's story count) starts at display column 58, from the mockup. Rows are not wrapped and the terminal width is never queried, so output is identical whatever the window size.
- **No network access on any code path in this plan.**
- **Configuration lives in git config under the `tasker.` prefix**, read with normal local/global/system precedence.

### Deliberate differences from `references/mcp-tasker`

Everything else in the rendering is a faithful port of `format_task_list_item`. These are not. Each one is either the spec or the approved mockup asking for it, and Task 5 pins all of them:

- **Rows nest by indentation alone — no `- ` bullet.** `format_task_list_item` prefixes every non-root row with `"  "*indent + "- "`. The mockup has no bullets at any depth.
- **A pending row pads the marker column instead of dropping it.** The Python tool appends nothing at all for a pending task without `--all`, so its titles start at different columns on neighbouring rows. The mockup aligns them: `ag4:     Session storage` sits under `ac3: [x] Design login flow`. The marker field is three columns wide and blank when the marker is suppressed.
- **Annotations sit in a fixed column**, where the Python tool appends them directly after the title. The mockup aligns `(+6 subtasks)` and `<<<` down the right.
- **Category headers**, which the Python tool has no concept of — the mockup's amber `backend` / `tooling` lines with their dim story counts.
- **Closed tasks are hidden at every level, including root stories.** The Python tool always lists closed roots and relied on `archive` to get them out of the way; the spec drops `archive` precisely because listings now hide closed work by default.
- **Cancelled rows render dim *and* struck through** (`.canc` is `text-decoration: line-through`). `format_task_list_item` only dims them.
- **Done rows render the title green as well as the marker** (`<span class="done">[x]</span> <span class="done">Design login flow</span>`). The Python tool greens only the `[x]`.
- **Id colour follows depth, not id length.** `format_task_list_item` splits an id into a blue prefix and a `slate_blue3` two-character suffix when the id exceeds three characters — unreachable with aliases. The mockup instead dims the ids of the deepest level (`ae2`, `af9`) and leaves stories and tasks blue.
- **`(+N subtasks)` appears in `list` too.** In the Python tool it appears only in `view`'s subtask block. Task 5's rule reproduces those counts exactly and also serves `list`.

**The `<<<` marker is kept**, in the mockup's amber, on every task a command affected — see Task 8. Dropped, per the spec: the `(q)`/`(p)` recency markers and the `(a)`–`(z)` todo letters.

The mockup's own chrome does not cross to the CLI: no `▾` disclosure triangles (nothing collapses in a one-shot command, and the glyph is not safe on every Windows console), no selection highlight, no key bar, no `⇅ unsynced` counter.

### Known deviations from the spec

**Aliases are not permanent.** The spec says "aliases are never recycled, not even when a task is closed — an alias in an old agent transcript should still resolve". They are now reclaimable from closed tasks once the 260-slot space fills, so in a long-lived repository an alias in an old transcript can come to name a different task. This is a deliberate, later decision: three-character aliases for everyday work were judged the worse trade. A closed task that loses its alias still resolves by id or id prefix, and renders by its 7-character id prefix. `alias compact` (a later slice) is unaffected.

**Allocation is random rather than lowest-free**, so the alias of a new task is not predictable from the ones already in use.

**Creation is two git-bug operations, not one.** The spec says a task's alias is written "in the same operation that creates the task". git-bug's public create API (`NewBugRaw`) takes title, message, files and *operation* metadata — it has no label argument, and operation metadata is immutable by design (the spec's own finding). Creation is therefore **two operations on one entity**: the create op, then one `LabelChangeOperation` carrying parent, ord, alias and category together. If the pinned git-bug version exposes a way to stage both ops into a single commit, prefer it; two operations is acceptable and changes no observable behaviour. Record whichever was used in a comment at the top of `internal/gitbug/write.go`.

## Review Focus

Five things the spec implies, that a person will hit, and that no task's happy path exercises. Each has its test in the task that owns the code.

1. **A parent chain with a cycle**, written by hand or by a bad merge, must not hang the reader. Board building breaks it deterministically rather than recursing forever. — Task 3.
2. **Two tasks claiming one alias** after concurrent creation in two worktrees. Reads must stay deterministic on every machine before slice 3's repair writer exists. — Task 4.
3. **A repository with no `user.email` configured.** The first write must fail with git's own advice, not a nil-pointer panic from the identity layer. — Task 1.
4. **Output that is not going to a terminal** — piped to a file, captured by an agent, or `NO_COLOR=1`. It must contain no escape sequences at all. — Task 5.
5. **Invocation from a subdirectory or a linked worktree.** `tasker list` must find the repository and see the same task state from `repo/`, `repo/deep/nested/dir/` and a `git worktree add` checkout. — Task 6.

---

### Task 1: Repository wrapper and identity

**Files:**
- Create: `go.mod`, `cmd/tasker/main.go`, `internal/cli/root.go`
- Create: `internal/task/snapshot.go`
- Create: `internal/gitbug/repo.go`, `internal/gitbug/identity.go`
- Create: `internal/testrepo/testrepo.go`
- Test: `internal/gitbug/repo_test.go`, `internal/gitbug/identity_test.go`, `internal/gitbug/isolation_test.go`

**Interfaces:**
- Consumes: nothing.
- Produces:
  - `task.Snapshot{ID, Title string; Closed bool; Labels []string; Description string; Comments []task.Comment; CreatedAt time.Time}` and `task.Comment{Author, Body string; At time.Time}` — the git-bug-free shape every later package reads. `Description` is the create operation's message; `Comments` excludes it.
  - `gitbug.Open(dir string) (*gitbug.Repo, error)` — discovers the repository from `dir` upward, opens git-bug's cache, and returns a handle. `gitbug.ErrLocked` when another process holds the cache lock.
  - `(*Repo).Close() error`, `(*Repo).Snapshots() ([]task.Snapshot, error)`, `(*Repo).Identity() (string, error)`, `(*Repo).Create(title, message string) (string, error)` returning the new entity id.
  - `gitbug.ErrNoIdentity` — git config has no `user.name`/`user.email`.
  - `testrepo.New(t *testing.T) (dir string)` — a temp git repository with `user.name`/`user.email` set, cleaned up by `t.Cleanup`. `testrepo.NewBare(t)` is the same without the identity config.

- [ ] **Step 1: Initialise the module and pin git-bug**

Run `go mod init github.com/greendwin/tasker`, then add git-bug at its newest released tag (check `git ls-remote --tags https://github.com/git-bug/git-bug`), cobra, and fatih/color. `go.mod` must name an exact tag for git-bug.

- [ ] **Step 2: Write the failing wrapper test**

```go
func TestSnapshotsRoundTrip(t *testing.T) {
	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil { t.Fatal(err) }
	defer r.Close()

	if snaps, err := r.Snapshots(); err != nil || len(snaps) != 0 {
		t.Fatalf("empty repo: got %d snapshots, err %v", len(snaps), err)
	}

	id, err := r.Create("Build authentication", "JWT, RS256.")
	if err != nil { t.Fatal(err) }

	snaps, err := r.Snapshots()
	if err != nil { t.Fatal(err) }
	if len(snaps) != 1 { t.Fatalf("got %d snapshots, want 1", len(snaps)) }
	if snaps[0].ID != id { t.Errorf("id = %q, want %q", snaps[0].ID, id) }
	if snaps[0].Title != "Build authentication" { t.Errorf("title = %q", snaps[0].Title) }
	if snaps[0].Description != "JWT, RS256." { t.Errorf("description = %q", snaps[0].Description) }
	if snaps[0].Closed { t.Error("new bug should be open") }
	if len(snaps[0].Comments) != 0 { t.Errorf("create message must not appear as a comment: %v", snaps[0].Comments) }
}
```

- [ ] **Step 3: Run it and watch it fail**

Run: `go test ./internal/gitbug/ -run TestSnapshotsRoundTrip -v`
Expected: FAIL — package does not compile.

- [ ] **Step 4: Implement `internal/task/snapshot.go` and `internal/gitbug/repo.go`**

`Open` resolves the git directory from `dir` upward using git-bug's repository opener, then builds its `RepoCache`. If the cache lock is held, return `ErrLocked` immediately rather than waiting — an agent and a TUI run side by side, and a fast clear failure beats a hang. `Snapshots` reads every cached bug's snapshot and maps it to `task.Snapshot`; the first comment is the description and is dropped from `Comments`.

- [ ] **Step 5: Run it and watch it pass**

Run: `go test ./internal/gitbug/ -run TestSnapshotsRoundTrip -v`
Expected: PASS

- [ ] **Step 6: Write the identity tests (Review Focus 3)**

```go
func TestIdentityCreatedFromGitConfig(t *testing.T) {
	dir := testrepo.New(t) // sets user.name "Test User", user.email "test@example.com"
	r, _ := gitbug.Open(dir); defer r.Close()

	first, err := r.Identity()
	if err != nil { t.Fatal(err) }
	second, err := r.Identity()
	if err != nil { t.Fatal(err) }
	if first != second { t.Errorf("identity not reused: %q then %q", first, second) }
}

func TestIdentityWithoutGitConfigFails(t *testing.T) {
	dir := testrepo.NewBare(t) // no user.name, no user.email
	r, _ := gitbug.Open(dir); defer r.Close()

	_, err := r.Identity()
	if !errors.Is(err, gitbug.ErrNoIdentity) {
		t.Fatalf("err = %v, want ErrNoIdentity", err)
	}
	if !strings.Contains(err.Error(), `git config user.email`) {
		t.Errorf("error must point at the fix, got: %v", err)
	}
}
```

The test must set `HOME`/`XDG_CONFIG_HOME` (and `USERPROFILE` on Windows) to the temp dir so a developer's global git config cannot satisfy `NewBare`.

- [ ] **Step 7: Implement `internal/gitbug/identity.go`**

`Identity()` returns the cached user identity if one is set, otherwise reads `user.name` and `user.email` from git config and creates one, setting it as the repository's user identity. Missing or empty email yields `ErrNoIdentity` wrapped with the message:

```
tasker: unable to auto-detect email address (got '')
Run

  git config --global user.email "you@example.com"

to set your account's default identity.
```

`Create` calls `Identity()` first, so no command ever asks the user about identity.

- [ ] **Step 8: Write the import-isolation test**

```go
func TestOnlyGitbugPackageImportsGitBug(t *testing.T) {
	// go list -deps-free check: walk ./... with go/packages or `go list -f`,
	// fail if any package outside internal/gitbug imports a github.com/git-bug/ path.
}
```

Implement it with `go list -json ./...` parsed from `exec.Command`; skip the test if `go` is not on `PATH`.

- [ ] **Step 9: Add the cobra root and a version command**

`cmd/tasker/main.go` calls `cli.Execute()`. `internal/cli/root.go` defines the `tasker` root command with a persistent `--color=auto|always|never` flag (default `auto`) and a `--version` flag.

- [ ] **Step 10: Run the full suite and commit**

Run: `go test ./... && go vet ./...`
Expected: PASS

```bash
git add go.mod go.sum cmd internal
git commit -m "feat: git-bug repository wrapper, identity and CLI skeleton"
```

---

### Task 2: Label vocabulary and status derivation

**Files:**
- Create: `internal/task/labels.go`, `internal/task/status.go`
- Test: `internal/task/labels_test.go`, `internal/task/status_test.go`

**Interfaces:**
- Consumes: nothing (pure).
- Produces:
  - `task.Status` (`int`) with constants `StatusPending`, `StatusInProgress`, `StatusInReview`, `StatusDone`, `StatusCancelled`; `(Status).String() string` returning the spec's spellings; `task.ParseStatus(string) (Status, error)`; `(Status).Closed() bool`.
  - `task.DeriveStatus(closed bool, statusLabel string) Status` — the spec's table; an unrecognised `t:status:` value is ignored, so it degrades to `pending`/`done`.
  - `task.StatusLabel(Status) (closed bool, label string)` — the inverse; `label` is `""` for pending and done.
  - `task.Meta{Parent, Ord, Status, Cat, Alias string; Labels []string}` and `task.ParseLabels([]string) Meta`. `Labels` holds the user labels, reserved ones stripped, sorted.
  - `task.IsReserved(label string) bool`, and the prefix constants `task.ParentPrefix` … `task.AliasPrefix`.

- [ ] **Step 1: Write the failing status table test**

```go
func TestDeriveStatus(t *testing.T) {
	cases := []struct{ closed bool; label string; want Status }{
		{false, "", StatusPending},
		{false, "in-progress", StatusInProgress},
		{false, "in-review", StatusInReview},
		{true, "", StatusDone},
		{true, "cancelled", StatusCancelled},
		{true, "in-progress", StatusDone},   // closed wins; stale label ignored
		{false, "nonsense", StatusPending},  // unknown label ignored
	}
	// assert DeriveStatus(c.closed, c.label) == c.want
	// and, for the five canonical rows, that StatusLabel round-trips
}
```

- [ ] **Step 2: Write the failing label-parsing test**

```go
func TestParseLabels(t *testing.T) {
	m := ParseLabels([]string{
		"security", "t:ord:m", "t:parent:abcdef0123", "crypto",
		"t:status:in-review", "t:alias:ad7", "t:cat:backend", "todo",
	})
	// Parent == "abcdef0123", Ord == "m", Status == "in-review",
	// Alias == "ad7", Cat == "backend"
	// Labels == []string{"crypto", "security", "todo"}  (sorted, no t: entries)
}

func TestParseLabelsDuplicateReservedIsDeterministic(t *testing.T) {
	m := ParseLabels([]string{"t:parent:bbb", "t:parent:aaa"})
	if m.Parent != "aaa" { t.Errorf("Parent = %q, want the lexicographically smallest", m.Parent) }
}

func TestParseLabelsIgnoresUnknownReserved(t *testing.T) {
	m := ParseLabels([]string{"t:future:thing", "ok"})
	if len(m.Labels) != 1 || m.Labels[0] != "ok" {
		t.Errorf("unknown t: label must be hidden, not shown: %v", m.Labels)
	}
}
```

The duplicate rule is deliberate and deterministic across machines: a snapshot is a *set* of labels with no per-label Lamport clock, so the spec's "higher Lamport clock wins" cannot be evaluated here. Slice 3's validator reads the operation log, applies the Lamport rule and writes the repair; until then every reader agrees on the smallest value. Note this in a comment above `ParseLabels`.

- [ ] **Step 3: Run both tests to verify they fail**

Run: `go test ./internal/task/ -v`
Expected: FAIL — undefined symbols.

- [ ] **Step 4: Implement `status.go` and `labels.go`**

- [ ] **Step 5: Run the tests to verify they pass**

Run: `go test ./internal/task/ -v`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add internal/task
git commit -m "feat: t: label vocabulary and status derivation"
```

---

### Task 3: Task model, hierarchy and sibling order

**Files:**
- Create: `internal/task/task.go`, `internal/task/board.go`
- Test: `internal/task/board_test.go`

**Interfaces:**
- Consumes: `task.Snapshot` (Task 1), `task.ParseLabels`, `task.DeriveStatus` (Task 2).
- Produces:
  - `task.Task{ID, Alias, Title, Description string; Status Status; ParentID, Ord, Cat string; Labels []string; Comments []Comment; CreatedAt time.Time}`.
  - `task.NewBoard(snaps []Snapshot) *Board`.
  - `task.Board` with `Tasks map[string]*Task`, `Roots []*Task`, `Children map[string][]*Task`, `Repairs []string`.
  - `(*Board).Depth(id string) int` — 1 for a root story, 2 for a task, 3 for a subtask.
  - `(*Board).Ancestors(id string) []*Task` — nearest first, root last.
  - `(*Board).Descendants(id string) []*Task` — pre-order, the task itself excluded.
  - `(*Board).Categories() []string` — sorted distinct `Cat` values across roots, `""` excluded.

`Roots` and every `Children` slice are sorted by `(Ord, ID)` ascending, with an empty `Ord` sorting after any non-empty one.

- [ ] **Step 1: Write the failing hierarchy and ordering tests**

```go
func TestBoardOrdersSiblingsByKeyThenID(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "ccc", Title: "third",  Labels: []string{"t:ord:z"}},
		{ID: "aaa", Title: "second", Labels: []string{"t:ord:m"}},
		{ID: "bbb", Title: "first",  Labels: []string{"t:ord:m"}}, // tie with aaa, loses on id
		{ID: "ddd", Title: "last",   Labels: nil},                 // no ord key
	})
	// titles of b.Roots == ["second", "first", "third", "last"]
	// i.e. ids aaa, bbb, ccc, ddd
}

func TestBoardNestsAndCapsDepth(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "s", Title: "story"},
		{ID: "t", Title: "task",    Labels: []string{"t:parent:s"}},
		{ID: "u", Title: "subtask", Labels: []string{"t:parent:t"}},
	})
	// Depth("s") == 1, Depth("t") == 2, Depth("u") == 3
	// Ancestors("u") ids == ["t", "s"]
	// Descendants("s") ids == ["t", "u"]
	// len(b.Roots) == 1
}

func TestBoardTreatsMissingParentAsRoot(t *testing.T) {
	b := NewBoard([]Snapshot{{ID: "t", Title: "orphan", Labels: []string{"t:parent:gone"}}})
	// len(b.Roots) == 1, b.Tasks["t"].ParentID == ""
	// b.Repairs mentions "t" and "gone"
}

func TestBoardBreaksParentCycle(t *testing.T) { // Review Focus 1
	b := NewBoard([]Snapshot{
		{ID: "aaa", Labels: []string{"t:parent:bbb"}},
		{ID: "bbb", Labels: []string{"t:parent:ccc"}},
		{ID: "ccc", Labels: []string{"t:parent:aaa"}},
	})
	// terminates; exactly one of the three is a root; every task is reachable
	// from Roots exactly once; len(b.Repairs) == 1
	// the cycle breaks at the task with the greatest id: ccc becomes a root
}
```

The last test must be able to fail by timing out; run it with `-timeout 30s`.

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/task/ -run TestBoard -v -timeout 30s`
Expected: FAIL — `NewBoard` undefined.

- [ ] **Step 3: Implement `task.go` and `board.go`**

Build in three passes: snapshots to `Task` values; resolve parent links, dropping links to unknown ids; detect cycles by walking each task's ancestor chain with a visited set, and break a found cycle by clearing `ParentID` on the member with the greatest id. Then sort. Every dropped or broken link appends a human-readable line to `Repairs` — slice 3's validator turns these into writes and slice 6 shows them in the journal; nothing in this plan acts on them beyond `tasker view`.

- [ ] **Step 4: Run them to verify they pass**

Run: `go test ./internal/task/ -v -timeout 30s`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/task
git commit -m "feat: board model with hierarchy, ordering and cycle breaking"
```

---

### Task 4: Aliases and reference resolution

**Files:**
- Create: `internal/task/alias.go`, `internal/task/resolve.go`
- Modify: `internal/task/board.go` (alias indexing during board build)
- Test: `internal/task/alias_test.go`, `internal/task/resolve_test.go`

**Interfaces:**
- Consumes: `task.Board` (Task 3).
- Produces:
  - `task.AliasSeq(i int) string` — `0` → `a1`, `8` → `a9`, `9` → `a0`, `10` → `b1`, `259` → `z0`, `260` → `aa1`, `7019` → `zz0`. Panics above the space. The digit is `(i%10 + 1) % 10`, so 0 sorts after 9 rather than before 1.
  - `task.IsAlias(s string) bool` — matches `^[a-z]{1,2}[0-9]$`.
  - `task.AliasSpace2`, `task.AliasSpace3` — `260` and `7020` (the exclusive end of each space).
  - `(*Board).AllocateAlias(r *rand.Rand) (alias string, reclaimedFrom *Task)` — picks uniformly at random from the free two-character slots. With none free, it reclaims from the closed task holding the oldest `CreatedAt` (ties broken by id) and returns that task as `reclaimedFrom`, so the caller can strip its `t:alias:` label. Only when no closed task holds a two-character alias does it pick at random from the free three-character slots. `r` is always supplied by the caller so tests are deterministic.
  - `(*Board).Resolve(ref string) (*Task, error)` — an alias, a full entity id, or an unambiguous id prefix, in that order. Returns `task.ErrNotFound` or `task.ErrAmbiguous` (whose message lists the matching ids and titles).

Board build assigns `Task.Alias` from `t:alias:`; when two or more tasks claim the same alias the lowest entity id keeps it and the others get `Alias == ""` plus a `Repairs` line. A task with no alias renders by its 7-character id prefix.

- [ ] **Step 1: Write the failing alias tests**

```go
func TestAliasSeq(t *testing.T) {
	cases := map[int]string{0: "a1", 8: "a9", 9: "a0", 10: "b1", 259: "z0", 260: "aa1", 268: "aa9", 269: "aa0", 270: "ab1", 7019: "zz0"}
	// assert AliasSeq(i) == want, and IsAlias(want) for each
	// assert AliasSeq is injective across the whole 0..7019 range
}

func TestAllocateAliasNeverCollidesAndSpreadsOut(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	b := NewBoard(nil)
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		a, reclaimed := b.AllocateAlias(r)
		if reclaimed != nil { t.Fatalf("nothing to reclaim yet, got %v", reclaimed) }
		if seen[a] { t.Fatalf("allocated %q twice", a) }
		seen[a] = true
		b = boardWithAliases(seen) // rebuild with the aliases now claimed
	}
	// not sequential: the 50 allocations must use more than 10 distinct first letters
}

func TestAllocateAliasReclaimsFromTheOldestClosedTask(t *testing.T) {
	// board with all 260 two-character aliases taken; three of the holders are closed,
	// with CreatedAt 2026-01-01 (done), 2026-02-01 (cancelled) and 2026-03-01 (done).
	alias, reclaimed := b.AllocateAlias(rand.New(rand.NewSource(1)))
	// reclaimed is the 2026-01-01 task; alias == that task's old alias
	// calling again (with the board rebuilt) reclaims the 2026-02-01 one
}

func TestAllocateAliasFallsBackToThreeCharactersWhenAllHoldersAreOpen(t *testing.T) {
	// all 260 taken, every holder open
	alias, reclaimed := b.AllocateAlias(rand.New(rand.NewSource(1)))
	// reclaimed == nil, len(alias) == 3, IsAlias(alias)
}

func TestDuplicateAliasLowestIDKeepsIt(t *testing.T) { // Review Focus 2
	b := NewBoard([]Snapshot{
		{ID: "bbb", Labels: []string{"t:alias:c4"}},
		{ID: "aaa", Labels: []string{"t:alias:c4"}},
	})
	// b.Tasks["aaa"].Alias == "c4"; b.Tasks["bbb"].Alias == ""
	// b.Resolve("c4") returns aaa
	// len(b.Repairs) == 1 and the line names bbb
	// c4 counts as taken, so AllocateAlias never returns it
}
```

- [ ] **Step 2: Write the failing resolution tests**

```go
func TestResolve(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "abc123def", Title: "one", Labels: []string{"t:alias:a1"}},
		{ID: "abc999fff", Title: "two", Labels: []string{"t:alias:a2"}},
		{ID: "ffffffff0", Title: "three"},
	})
	// Resolve("a2")        -> abc999fff
	// Resolve("abc123def") -> abc123def      (full id)
	// Resolve("abc1")      -> abc123def      (unambiguous prefix)
	// Resolve("abc")       -> ErrAmbiguous, message contains both titles
	// Resolve("zz")        -> ErrNotFound
	// Resolve("")          -> ErrNotFound
}

func TestResolvePrefersAliasOverIDPrefix(t *testing.T) {
	b := NewBoard([]Snapshot{
		{ID: "a10000000", Title: "by id"},
		{ID: "bbbbbbbbb", Title: "by alias", Labels: []string{"t:alias:a1"}},
	})
	// Resolve("a1") -> bbbbbbbbb, because an alias shape is an alias first
}
```

- [ ] **Step 3: Run them to verify they fail**

Run: `go test ./internal/task/ -run 'TestAlias|TestResolve|TestDuplicate' -v`
Expected: FAIL — undefined symbols.

- [ ] **Step 4: Implement `alias.go`, `resolve.go`, and the alias pass in `board.go`**

`AllocateAlias` builds the free-slot list for the two-character space and indexes into it with `r.Intn`; the space is 260 entries, so building it per call is free. Reclaiming sorts the closed holders by `(CreatedAt, ID)` and takes the first.

- [ ] **Step 5: Run them to verify they pass**

Run: `go test ./internal/task/ -v`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add internal/task
git commit -m "feat: alias allocation and task reference resolution"
```

---

### Task 5: List rendering

**Files:**
- Create: `internal/render/color.go`, `internal/render/list.go`
- Test: `internal/render/list_test.go`

**Interfaces:**
- Consumes: `*task.Board`, `*task.Task` (Tasks 3–4).
- Produces:
  - `render.Options{Color bool; Highlight map[string]bool}` — `Highlight` is keyed by entity id and marks the rows that get `<<<`. A nil map highlights nothing.
  - `render.List(b *task.Board, o render.Options) string` — the whole tree, closed tasks hidden.
  - `render.ListAll(b *task.Board, o render.Options) string` — closed tasks included.
  - `render.Row(t *task.Task, level int, showPending bool, annots []string, s Styles) string` — one row, shared with `view` (Task 7) and `Context` (Task 8).
  - `render.Styles` built from `Options`; when `Color` is false every style function is the identity, so output is byte-for-byte plain.

**Format**, pinned from mockup A. Default `list`, with `·` standing for a space so the columns are countable here (the real output has spaces):

```
backend·································································1·story
··ab1:·[~]·Build·authentication···························(+3·subtasks)
····ad7:·[~]·**review**·Implement·JWT·tokens
······ae2:·····RS256·signing
(uncategorized)···········································1·story
··bh2:·····Rate·limiting··································(+2·subtasks)
```

- **A leading blank line** before the tree, as `print_parents_only` emits.
- **Row shape:** `<indent><ref>: <marker><space>[<review> ]<title>`, then the annotation column. Indent is two spaces per level, offset by two more when category headers are being printed (see below). There is no bullet at any depth.
- **`<ref>`** is the alias, or the task's 7-character id prefix when it has none.
- **The marker field is exactly three columns**, followed by one space: `[ ]` pending, `[~]` in-progress and in-review, `[x]` done and cancelled. **A pending marker renders as three spaces** unless `--all` was given, which is the spec's "omitting the marker for pending tasks" — the column is held open either way so titles line up.
- **`**review**` and one space** after the marker, for in-review only.
- **Annotations** start at column 58 (Global Constraints), separated from each other by one space, in this order: `(+N subtasks)`, then `<<<`. A row with no annotation has **no trailing whitespace**. A row whose text already reaches column 58 gets a single space before its first annotation instead.
- **`(+N subtasks)`** where N is this task's **total** descendant count at every depth — `_count_subtasks` in the Python tool — rendered **only when at least one of those descendants is not shown in this output**. So a collapsed `bh2` shows `(+2 subtasks)`, a fully-expanded `ad7` shows nothing, and a task with one hidden closed child out of three shows `(+3 subtasks)`. In `view`'s subtask block no grandchild is ever rendered, so this reproduces the Python tool's counts there exactly.
- **`<<<`** when `Options.Highlight[t.ID]` is set. Nothing in `list` sets it; Tasks 8–10 do.
- **Categories:** when at least one root has a category, each group gets a header line at column 0 — the slug, then `N stories` (`1 story` singular) in the annotation column — groups sorted by slug with category-less roots last under the literal header `(uncategorized)`, and the whole tree indented one extra level so stories sit at column 2. When **no** root has a category, no headers are printed and stories sit at column 0. Categories do not exist in the Python tool — this is the one part of the rendering with no reference to port.
- **Colour**, from the mockup's `<style>` block: ref blue (`.id`), but dim slate (`.idlo`) for the deepest level, level 2; `[ ]` default, `[~]` bright blue, `[x]` green on a done row; a done row's title green too; a cancelled row — ref, marker and title — dim and struck through (`\x1b[9m`, `color.CrossedOut`); `**review**` bold cyan; `(+N subtasks)` and a header's story count dim; a category header and `<<<` bright yellow.
- **Padding counts runes, not bytes** (`utf8.RuneCountInString`), so a title with non-ASCII characters does not shift the annotation column. Double-width characters are not handled and are not expected to be.
- Titles are printed literally. The Python tool escapes `[tag]` sequences because `rich` would eat them; Go has no such markup, so nothing is escaped, but a title containing an escape character must not be able to emit it — strip C0 control characters from titles at render time.

- [ ] **Step 1: Write the failing golden test**

```go
// fixtureBoard: root ab1 in-progress with children ac3 (done) and ad7 (in-review);
// ad7 has child ae2 (pending). Root bh2 pending with two done children, cf1 and cg8.
// ab1 carries t:cat:backend; bh2 has no category.

// pad places annot in the annotation column; "" means no annotation and no
// trailing space. Never hand-count spaces in a golden string.
func pad(s, annot string) string {
	if annot == "" {
		return s
	}
	if n := utf8.RuneCountInString(s); n < 57 {
		s += strings.Repeat(" ", 57-n)
	} else {
		s += " "
	}
	return s + annot
}

func TestListHidesClosedByDefault(t *testing.T) {
	got := render.List(fixtureBoard(t), render.Options{})
	want := "\n" +
		pad("backend", "1 story") + "\n" +
		pad("  ab1: [~] Build authentication", "(+3 subtasks)") + "\n" +
		pad("    ad7: [~] **review** Implement JWT tokens", "") + "\n" +
		pad("      ae2:     RS256 signing", "") + "\n" +
		pad("(uncategorized)", "1 story") + "\n" +
		pad("  bh2:     Rate limiting", "(+2 subtasks)") + "\n"
	// assert got == want, diffed line by line.
	// ab1 counts all three descendants because ac3 is hidden; ad7 counts none
	// because its only descendant is on screen.
}

func TestListAllShowsClosedAndPendingMarkers(t *testing.T) {
	got := render.ListAll(fixtureBoard(t), render.Options{})
	want := "\n" +
		pad("backend", "1 story") + "\n" +
		pad("  ab1: [~] Build authentication", "") + "\n" +
		pad("    ac3: [x] Design login flow", "") + "\n" +
		pad("    ad7: [~] **review** Implement JWT tokens", "") + "\n" +
		pad("      ae2: [ ] RS256 signing", "") + "\n" +
		pad("(uncategorized)", "1 story") + "\n" +
		pad("  bh2: [ ] Rate limiting", "") + "\n" +
		pad("    cf1: [x] Write the rate limit docs", "") + "\n" +
		pad("    cg8: [x] Shed the burst allowance", "") + "\n"
	// nothing is hidden, so no row carries a "(+N subtasks)" annotation
}

func TestListWithoutAnyCategoryHasNoHeadersAndStartsAtColumnZero(t *testing.T) {
	// fixtureBoard with ab1's t:cat: label removed:
	// want == "\n" + pad("ab1: [~] Build authentication", "(+3 subtasks)") + "\n" +
	//         pad("  ad7: [~] **review** Implement JWT tokens", "") + "\n" + ...
}

func TestListHighlightsAffectedRows(t *testing.T) {
	b := fixtureBoard(t)
	o := render.Options{Highlight: map[string]bool{b.MustResolve("ad7").ID: true}}
	got := render.List(b, o)
	// the ad7 row is pad("    ad7: [~] **review** Implement JWT tokens", "<<<"),
	// exactly one line in got contains "<<<", and a highlighted row that also
	// has a count renders both: pad(..., "(+3 subtasks) <<<")
}

func TestListRendersATaskWithNoAliasByIDPrefix(t *testing.T) {
	// a root whose t:alias: was lost to reclamation renders as "1f3c9ab: ..."
}

func TestListStripsControlCharactersFromTitles(t *testing.T) {
	// a title containing "\x1b[31m" and "\t" renders with neither in the output
}

func TestAnnotationColumnSurvivesNonASCIITitles(t *testing.T) {
	// a title of "Déjà vu — café" puts its "(+2 subtasks)" at the same rune
	// offset as an ASCII title of the same rune length
}
```

Write `fixtureBoard` in the test file from `task.Snapshot` literals — no repository, no git. `MustResolve` is a test helper over `(*Board).Resolve` from Task 4.

- [ ] **Step 2: Write the failing no-colour test (Review Focus 4)**

```go
func TestListWithoutColorHasNoEscapes(t *testing.T) {
	out := render.ListAll(fixtureBoard(t), render.Options{Color: false})
	if strings.ContainsRune(out, '\x1b') { t.Errorf("escape sequence in plain output: %q", out) }
}

func TestListWithColorStylesIDsAndStaysAligned(t *testing.T) {
	out := render.ListAll(fixtureBoard(t), render.Options{Color: true})
	if !strings.Contains(out, "\x1b[") { t.Error("no styling emitted") }
	// stripANSI(out) must equal the Color:false rendering exactly —
	// styling must not change a single visible column
}
```

- [ ] **Step 3: Run them to verify they fail**

Run: `go test ./internal/render/ -v`
Expected: FAIL — package does not exist.

- [ ] **Step 4: Implement `color.go` then `list.go`**

`color.go` wraps `fatih/color` behind `type Styles struct { Ref, RefDeep, Pending, Progress, Done, Cancelled, Review, Count, Cat, Mark func(string) string }` and a `NewStyles(enabled bool) Styles`; disabled styles return their argument unchanged. `Cancelled` combines dim with `color.CrossedOut`. `list.go` decides visibility first — a task is rendered when it is open, or when `--all` was given, or when it is an ancestor of a rendered task — then groups roots by category, then walks each tree emitting rows through the exported `Row`. `Row` takes the annotations already assembled so `view` and `Context` can pass their own.

- [ ] **Step 5: Run them to verify they pass**

Run: `go test ./internal/render/ -v`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add internal/render
git commit -m "feat: list rendering with category grouping and status markers"
```

---

### Task 6: `tasker list`

**Files:**
- Create: `internal/app/app.go`, `internal/cli/list.go`
- Modify: `internal/cli/root.go` (register `list`, wire `--color`)
- Test: `internal/app/app_test.go`, `internal/cli/list_test.go`

**Interfaces:**
- Consumes: `gitbug.Open` (Task 1), `task.NewBoard` (Task 3), `render.List` (Task 5).
- Produces:
  - `app.Open(dir string) (*app.App, error)`, `(*App).Close() error`.
  - `(*App).Board() *task.Board`, `(*App).Reload() error`.
  - `app.App` holds the open `*gitbug.Repo` and the current board.
  - `cli.Execute()` runs the root command; `cli.Run(args []string, stdout, stderr io.Writer, dir string) int` is the testable entry point every command test calls.

`tasker list [--all]`. Colour is on when stdout is a terminal and `NO_COLOR` is unset, forced by `--color=always`, suppressed by `--color=never`.

- [ ] **Step 1: Write the failing end-to-end test**

```go
func TestListShowsCreatedTasks(t *testing.T) {
	dir := testrepo.New(t)
	seedTasks(t, dir) // via gitbug.Repo.Create + SetLabels is not available yet;
	                  // use gitbug.Repo.Create for titles and accept default ordering
	var out bytes.Buffer
	if code := cli.Run([]string{"list"}, &out, io.Discard, dir); code != 0 {
		t.Fatalf("exit %d", code)
	}
	// out contains each seeded title exactly once, in creation order,
	// and contains no escape sequences (stdout is not a terminal in tests)
}

func TestListOnRepoWithNoTasks(t *testing.T) {
	dir := testrepo.New(t)
	var out bytes.Buffer
	code := cli.Run([]string{"list"}, &out, io.Discard, dir)
	// code == 0 and out == "No tasks to show.\n"  (as the Python tool prints, dimmed)
}
```

- [ ] **Step 2: Write the failing discovery test (Review Focus 5)**

```go
func TestListFromSubdirectoryAndWorktree(t *testing.T) {
	dir := testrepo.New(t)
	seedTasks(t, dir)

	nested := filepath.Join(dir, "a", "b", "c")
	os.MkdirAll(nested, 0o755)
	// cli.Run([]string{"list"}, &out, io.Discard, nested) prints the same bytes as from dir

	wt := filepath.Join(t.TempDir(), "wt")
	// git -C dir worktree add wt  (skip the subtest if git is not on PATH)
	// cli.Run([]string{"list"}, &out, io.Discard, wt) prints the same bytes as from dir
}
```

- [ ] **Step 3: Run them to verify they fail**

Run: `go test ./internal/cli/ -v`
Expected: FAIL — `cli.Run` undefined.

- [ ] **Step 4: Implement `app.go` and `list.go`**

`cli.Run` builds the root command with its output streams and working directory injected, so no test touches process globals. Errors print as `tasker: <message>` to stderr and exit 1; `gitbug.ErrLocked` prints `tasker: another tasker process is using this repository` and exits 1.

- [ ] **Step 5: Run them to verify they pass**

Run: `go test ./... -v`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add internal/app internal/cli
git commit -m "feat: tasker list"
```

---

### Task 7: `tasker view`

**Files:**
- Create: `internal/render/view.go`, `internal/cli/view.go`
- Modify: `internal/cli/root.go` (register `view`)
- Test: `internal/render/view_test.go`, `internal/cli/view_test.go`

**Interfaces:**
- Consumes: `(*Board).Resolve` (Task 4), `render.Options`, `render.Styles` (Task 5).
- Produces: `render.View(b *task.Board, t *task.Task, o render.Options) string`.

`tasker view <ref>` where `<ref>` is an alias, an id or an id prefix. Format, pinned — a port of `print_task` in `references/mcp-tasker/src/tasker/cli/_print_utils.py`, with two sections added:

```
ad7: [~] **review** Implement JWT tokens

Use RS256 signing, keys from the vault.

Labels: crypto, security

Subtasks:
  ae2:     RS256 signing                                  (+2 subtasks)
  af9: [x] Refresh token rotation

Comments:
  claude · 2026-11-20 14:02
    Vault path confirmed, see infra/vault.tf
```

- The first line is the row renderer from Task 5 at level 0 with pending markers shown, so `view` on a pending task prints `a1: [ ] Rate limiting`. (The Python tool passes `show_pending_marker=preview`, i.e. False here, so a pending task shows no marker; showing it is the better behaviour on a single-task view and is the one place this plan improves on the port. Note it in the differences section if you disagree after reading `print_task`.)
- A blank line, then the description, only when there is one.
- `Labels:` in bold, then the user labels comma-separated, only when there are any. New section; `t:` labels never appear.
- `Subtasks:` in bold after a blank line, only when the task has children. Every child is listed, closed ones included, at level 1 with pending markers hidden. No grandchild is rendered, so every child with descendants carries `(+N subtasks)` in the annotation column — which is `print_task`'s count, verbatim.
- `Comments:` in bold after a blank line, only when there are comments. Each comment is `  <author> · <local time>` then its body indented four spaces. New section; the description is the create comment and never appears here.

Omit a section entirely when it is empty: no `Labels:` line without user labels, no blank description paragraph, no `Subtasks:` block for a leaf, no `Comments:` block without comments. No category header and no leading blank line — `view` is a single task, not a tree. Comment timestamps render in local time.

- [ ] **Step 1: Write the failing rendering tests**

```go
func TestViewFullTask(t *testing.T) {
	// fixture task with category, parent, labels, description, 2 children, 1 comment
	// assert render.View(...) == the pinned block above, byte for byte
}

func TestViewMinimalTaskOmitsEmptySections(t *testing.T) {
	// a root story, pending, no labels, no description, no children, no comments
	// want == "a1: [ ] Rate limiting\n" — and nothing else, no trailing blank line
}
```

- [ ] **Step 2: Write the failing command tests**

```go
func TestViewResolvesAliasAndPrefix(t *testing.T) {
	// seeded repo; `view <alias>` and `view <id-prefix>` print identical bytes
}

func TestViewUnknownRefFails(t *testing.T) {
	// `view zz9` exits 1 and stderr is "tasker: no task matching \"zz9\"\n"
}

func TestViewAmbiguousPrefixListsCandidates(t *testing.T) {
	// exits 1; stderr names both candidate ids and titles
}
```

- [ ] **Step 3: Run them to verify they fail**

Run: `go test ./internal/render/ ./internal/cli/ -run View -v`
Expected: FAIL — `render.View` undefined.

- [ ] **Step 4: Implement `view.go` in both packages**

- [ ] **Step 5: Run them to verify they pass**

Run: `go test ./... `
Expected: PASS

- [ ] **Step 6: Commit — slice 1 is complete**

```bash
git add internal/render internal/cli
git commit -m "feat: tasker view"
```

---

### Task 8: Creation — `tasker new` and `tasker add`

**Files:**
- Create: `internal/task/order.go`, `internal/gitbug/write.go`, `internal/app/create.go`, `internal/cli/new.go`
- Modify: `internal/render/list.go` (add `render.Context`), `internal/cli/root.go` (register `new`, `add`)
- Test: `internal/task/order_test.go`, `internal/gitbug/write_test.go`, `internal/render/context_test.go`, `internal/cli/new_test.go`

**Interfaces:**
- Consumes: `(*Board).AllocateAlias`, `(*Board).Resolve`, `(*Board).Depth`, `(*Repo).Create` (Tasks 1, 3, 4).
- Produces:
  - `render.Context(b *task.Board, affected []*task.Task, o render.Options) string` — see the output shape below. Every later command prints it.
  - `task.KeyAfter(prev string) string` — a key strictly greater than `prev` over the alphabet, and `"m"` when `prev` is `""`. Slice 3 adds `KeyBetween`; this is the append-last case only.
  - `(*Repo).SetLabels(id string, add, remove []string) error` — one `LabelChangeOperation` carrying both sides. Adding a label already present, or removing an absent one, is not an error.
  - `(*App).Create(title, parentRef, description, cat string) (*task.Task, error)` — allocates the alias, computes the ord key after the last existing sibling, writes `t:alias:`, `t:ord:`, and `t:parent:`/`t:cat:` when applicable, then reloads the board. `cat` is only accepted when `parentRef` is empty. When allocation reclaims an alias from a closed task, `Create` also writes a label removal on that task and mentions it on stdout: `a4 reclaimed from 1f3c9ab (Design login flow)`.
  - `app.App` carries a `*rand.Rand`, seeded from the clock in `app.Open` and overridable in tests via `app.OpenWithRand(dir string, r *rand.Rand)`.
  - `app.ErrTooDeep`, `app.ErrEmptyTitle`.

`tasker new <title> [--cat <slug>] [--desc <text>]` creates a root story. `tasker add <parent-ref> <title> [--desc <text>]` creates a child.

**Output shape**, ported from `cmd_create_task`/`cmd_add_task` in `references/mcp-tasker/src/tasker/cli/_create_commands.py`: one green line, `Task <ref> created` or `Task <ref> added` with the ref in blue, then the context tree. When allocation reclaimed an alias, a dim line goes between them: `a4 reclaimed from 1f3c9ab (Design login flow)`.

**The context tree** is `print_parents_with_opened`, and **every command that changes anything prints it** — `new`, `add`, the five status verbs, `edit` and `cat`. It is one more renderer on top of Task 5:

- `render.Context(b *task.Board, affected []*task.Task, o render.Options) string`, added to `internal/render/list.go`.
- Leading blank line, then, for each affected task, that task plus every ancestor up to its root and each of those ancestors' **open** children — the union over all affected tasks, rendered once, in board order, with category headers exactly as `List` draws them.
- **Every affected task carries `<<<`**, and nothing else does. The caller builds `Options.Highlight` from the ids the write returned, which includes tasks changed by a cascade or by parent auto-close — if the command changed it, it is marked. This is the Python tool's `highlight=True` path, applied to every verb rather than only to `reset`/`cancel`/`done`.
- Closed tasks are hidden as in `List`, except that an affected task is always shown even when the write just closed it.

- [ ] **Step 1: Write the failing key tests**

```go
func TestKeyAfter(t *testing.T) {
	cases := map[string]string{"": "m", "m": "n", "a": "b", "az": "b", "a9z": "aa", "z": "zm", "zz": "zzm"}
	for prev, want := range cases {
		got := KeyAfter(prev)
		if got != want { t.Errorf("KeyAfter(%q) = %q, want %q", prev, got, want) }
		if prev != "" && got <= prev { t.Errorf("KeyAfter(%q) = %q is not greater", prev, got) }
	}
}

func TestKeyAfterStaysOrderedOverManyInserts(t *testing.T) {
	keys := []string{}
	prev := ""
	for i := 0; i < 1000; i++ { prev = KeyAfter(prev); keys = append(keys, prev) }
	// keys is strictly increasing under plain string comparison,
	// and len(keys[999]) <= 6 — the key must not grow linearly
}
```

- [ ] **Step 2: Write the failing creation tests**

```go
func TestNewCreatesRootStoryWithAliasAndOrder(t *testing.T) {
	dir := testrepo.New(t)
	// `new "Build authentication" --cat backend --desc "JWT, RS256."` exits 0
	// and prints "<alias>  Build authentication\n" where IsAlias(alias)
	// reopening the board: one root, that Alias, Cat "backend",
	// Description "JWT, RS256.", Status pending, Ord non-empty
}

func TestAddCreatesChildrenInOrder(t *testing.T) {
	// new story, then add two children; `list --all` shows them in creation order
	// second child's Ord > first child's Ord; the three aliases are all distinct
	// (do not assert the alias values — allocation is random)
}

func TestAddRefusesAFourthLevel(t *testing.T) {
	// story -> task -> subtask created; adding under the subtask exits 1 with
	// "tasker: tasks nest three levels deep at most (story, task, subtask)"
}

func TestNewRejectsEmptyAndMultilineTitle(t *testing.T) {
	// `new ""` and `new "a\nb"` both exit 1 with a message naming the title
}

func TestContextShowsAncestorsAndMarksAffected(t *testing.T) {
	b := fixtureBoard(t) // the Task 5 fixture
	got := render.Context(b, []*task.Task{b.MustResolve("ae2")}, render.Options{})
	// ae2's chain only, siblings of ancestors not included:
	//   "\n" + pad("backend", "1 story") + "\n" +
	//   pad("  ab1: [~] Build authentication", "(+3 subtasks)") + "\n" +
	//   pad("    ad7: [~] **review** Implement JWT tokens", "") + "\n" +
	//   pad("      ae2:     RS256 signing", "<<<") + "\n"
	// bh2 does not appear; ac3 is closed and does not appear
}

func TestAddPrintsTheContextTreeWithTheNewTaskMarked(t *testing.T) {
	// `add <story> "Session storage"` prints "Task <alias> added", then a tree
	// whose only "<<<" is on the new task's row
}
```

- [ ] **Step 3: Run them to verify they fail**

Run: `go test ./internal/task/ ./internal/cli/ -run 'Key|New|Add' -v`
Expected: FAIL — undefined symbols.

- [ ] **Step 4: Implement `order.go`**

`KeyAfter` finds the last index whose character is below the alphabet's last character, increments it and truncates there; when every character is the last one it appends the alphabet's midpoint. That keeps keys short under repeated appends.

- [ ] **Step 5: Implement `render.Context`, `write.go`, `create.go` and `new.go`**

`Context` collects the visible set — each affected task, its ancestors, and those ancestors' open children — into a set of ids, then reuses `List`'s walk restricted to that set, with `Highlight` set from the affected ids by the caller in `cli`.

`Create` validates the title (non-empty, single line, trimmed) and the depth before writing anything. It calls `(*Repo).Create` and then `SetLabels` with every label in one call — see the known deviation in Global Constraints.

- [ ] **Step 6: Run them to verify they pass**

Run: `go test ./...`
Expected: PASS

- [ ] **Step 7: Commit**

```bash
git add internal/task internal/gitbug internal/app internal/cli
git commit -m "feat: tasker new and tasker add"
```

---

### Task 9: Status transitions and cascades

**Files:**
- Create: `internal/app/status.go`, `internal/cli/status.go`
- Modify: `internal/gitbug/write.go` (add `SetClosed`), `internal/cli/root.go` (register the five verbs)
- Test: `internal/app/status_test.go`, `internal/cli/status_test.go`

**Interfaces:**
- Consumes: `(*App).Board`, `(*Board).Resolve`, `(*Board).Ancestors`, `(*Board).Descendants`, `(*Repo).SetLabels` (Tasks 3, 4, 8).
- Produces:
  - `(*Repo).SetClosed(id string, closed bool) error`.
  - `(*App).SetStatus(ref string, s task.Status, force bool) ([]*task.Task, error)` — returns every task it changed, the named one first, in the order written. `app.ErrNeedsForce` carries the open descendants that blocked it.

Commands: `tasker start|review|done|cancel|reopen <ref>...`, accepting several refs. `done` and `cancel` take `--force`.

**Output shape**, ported from `references/mcp-tasker/src/tasker/cli/_status_commands.py`: one green `Task <ref> <action>` line per named task, with the ref in blue, then **one** `render.Context` tree (Task 8) covering every task the command touched, each of them marked `<<<`. The Python tool prints a bare `print_task` preview for `start` and `review` and the highlighted tree only for `reset`/`done`/`cancel`; here every verb prints the tree. The action words are the Python tool's, verbatim, including the already-in-that-state variants:

| command | changed | already there |
|---|---|---|
| `start` | `started`, or `restarted` from done | `was already started` |
| `review` | `marked for review` | `was already in review` |
| `reopen` | `reset to pending` | `was already pending` |
| `done` | `finished` | `was already finished` |
| `cancel` | `cancelled` | `was already cancelled` |

A refusal for want of `--force` follows the same tool's shape: a yellow `Task <ref> has open subtasks`, then `Finish its open subtasks first, or use --force` (`Cancel its open subtasks first, …` for `cancel`), then a blank line, `Open subtasks:`, and those subtasks as `render.Row` at level 1 with nothing highlighted — no task was affected. Exit code 1, nothing written.

**Transition rules**, pinned:

- `start` → in-progress, `review` → in-review, `reopen` → pending; all three reopen the entity and rewrite the `t:status:` label.
- `done` closes and removes any `t:status:` label. `cancel` closes and sets `t:status:cancelled`.
- **Auto-close upward** (always, no flag): after a change that leaves a task done or cancelled, walk its ancestors nearest-first; while every child of the ancestor is done or cancelled and the ancestor is pending, in-progress or in-review, close it as done and continue upward. Stop at the first ancestor that does not qualify.
- **Reopen upward** (always, no flag): after a change that leaves a task not closed, walk its ancestors nearest-first; while the ancestor is done or cancelled, set it to in-progress and continue. Stop at the first open ancestor. The spec's "as far up as the chain was auto-closed" is not recoverable from a snapshot, so the stop condition is "the first ancestor that is already open" — note this in a comment.
- **Cascade downward on `cancel`**: every open descendant becomes cancelled. Requires `--force`; without it the command fails, naming the open descendants, and writes nothing.
- **`done` with open descendants** requires `--force`; with it, every open descendant becomes done first, then the named task.
- One git-bug operation per affected task. A cascade that fails part-way leaves the writes it already made; report what was written before the error.

- [ ] **Step 1: Write the failing transition tests**

```go
func TestStartReviewDoneCancelReopen(t *testing.T) {
	// single task; each verb in turn; after each, reload and assert the status
	// and that the underlying labels match the spec's table
	// (e.g. done -> closed with no t:status label; cancel -> closed + t:status:cancelled)
}

func TestLastChildDoneClosesParentAndGrandparent(t *testing.T) {
	// story -> task -> two subtasks; `done` the first: nothing else changes.
	// `done` the second: the task closes as done, then the story closes as done.
	// the command reports all three changed tasks, and the printed tree carries
	// "<<<" on all three rows — the auto-closed ancestors were affected too
}

func TestParentWithACancelledChildStillAutoCloses(t *testing.T) {
	// one child done, one cancelled -> parent closes as done
}

func TestReopeningAChildReopensAncestorsAsInProgress(t *testing.T) {
	// from the fully-closed tree above, `start` on a subtask:
	// subtask in-progress, task in-progress, story in-progress
}
```

- [ ] **Step 2: Write the failing force tests**

```go
func TestCancelWithOpenDescendantsNeedsForce(t *testing.T) {
	// `cancel <story>` exits 1, names the 2 open descendants, changes nothing
	// `cancel <story> --force` cancels the story and both descendants,
	// leaving an already-done descendant untouched at done
}

func TestDoneWithOpenDescendantsNeedsForce(t *testing.T) {
	// same shape; --force finishes the descendants as done
}

func TestStatusAcceptsSeveralRefs(t *testing.T) {
	// `start c3 x8` changes both and prints two "Task <ref> started" lines
}
```

- [ ] **Step 3: Run them to verify they fail**

Run: `go test ./internal/app/ ./internal/cli/ -run 'Status|Done|Cancel|Reopen|Start' -v`
Expected: FAIL — `SetStatus` undefined.

- [ ] **Step 4: Implement `SetClosed`, `status.go` in `app`, and the five commands**

Compute the whole set of affected tasks against the in-memory board first, refuse early if `--force` is missing, then write; reload once at the end.

- [ ] **Step 5: Run them to verify they pass**

Run: `go test ./...`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add internal/gitbug internal/app internal/cli
git commit -m "feat: status transitions with parent auto-close and cascades"
```

---

### Task 10: `tasker edit` and `tasker cat`

**Files:**
- Create: `internal/app/edit.go`, `internal/cli/edit.go`
- Modify: `internal/gitbug/write.go` (add `SetTitle`, `SetDescription`), `internal/cli/root.go`
- Test: `internal/gitbug/write_test.go`, `internal/cli/edit_test.go`

**Interfaces:**
- Consumes: `(*Board).Resolve`, `(*Repo).SetLabels` (Tasks 4, 8).
- Produces:
  - `(*Repo).SetTitle(id, title string) error`.
  - `(*Repo).SetDescription(id, body string) error` — edits the **create operation's message**, git-bug's first-comment convention, so the description keeps its edit history and renders in any other git-bug client.
  - `(*App).Edit(ref, title, description string) error` — `""` means "leave unchanged"; passing neither is an error.
  - `(*App).SetCategory(ref, cat string) error` — an empty `cat` removes the category. Errors with `app.ErrNotRoot` on a non-root task, since category is only meaningful on root stories.

Commands: `tasker edit <ref> [--title <t>] [--desc <d>]`, `tasker cat <ref> [<slug>]` (no slug clears it).

Both print `Task <ref> updated` in green, then the `render.Context` tree with the edited task marked `<<<`, like every other mutating verb (Task 8).

- [ ] **Step 1: Write the failing tests**

```go
func TestEditTitleAndDescription(t *testing.T) {
	// edit --title then reload: Title changed, Description untouched
	// edit --desc then reload: Description changed, Title untouched,
	//   and the task still has zero Comments (the description is not a comment)
}

func TestEditWithNoFlagsFails(t *testing.T) {
	// exits 1 with "tasker: nothing to edit: pass --title or --desc"
}

func TestCatSetsChangesAndClears(t *testing.T) {
	// cat c3 backend -> Cat "backend"; cat c3 tooling -> "tooling" (old label gone,
	//   exactly one t:cat: label on the task); cat c3 -> Cat ""
}

func TestCatOnNonRootFails(t *testing.T) {
	// exits 1 with "tasker: only root stories have a category"
}

func TestCatMovesTheStoryUnderTheNewHeader(t *testing.T) {
	// `cat c3 tooling` prints a tree whose header line is "tooling", with the
	// story's row marked "<<<", and a following `list` groups it under tooling
}
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/cli/ -run 'Edit|Cat' -v`
Expected: FAIL

- [ ] **Step 3: Implement the write wrappers, `edit.go` in `app`, and the commands**

- [ ] **Step 4: Run the whole suite**

Run: `go test ./... && go vet ./...`
Expected: PASS

- [ ] **Step 5: Verify the CLI by hand on a scratch repository**

Create a repository, run `new`, `add`, `start`, `review`, `done`, `cancel`, `reopen`, `edit`, `cat`, `list`, `list --all`, `view`, and confirm `git bug ls` in the same repository shows the same tasks with their `t:` labels. Paste the output into the commit message body.

- [ ] **Step 6: Commit — slice 2 is complete**

```bash
git add internal/gitbug internal/app internal/cli
git commit -m "feat: tasker edit and tasker cat"
```
