# tasker

## Task board

Run the Go build from this checkout — `go run ./cmd/tasker <command>` — not the `tasker` on
`PATH`, which may still be the old Python mcp-tasker.

### Board layout

- Categories are milestones or kinds. While a milestone category is open it takes the
  stories its work needs, and a story whose work straddles its line is split in two.
  Every other story goes in a kind category: `features`, `bugs`, or `maintenance`
  (tests, cleanups, CI, release, workflow skills). An area story goes by its main kind.
- Every open task sits under a story; the root level holds only stories.
- Area stories (`sync`, `TUI`, `code health`, ...) are long-lived
  stories that group follow-ups by feature area. They never go to review as a whole.
  Follow-ups go under the matching area story, whoever files them (finalize-plan or an
  agent mid-work), never under the spec story they came from: an open subtask keeps a
  spec story out of review.

### Tasks created from specs and plans

- Open stories for unbuilt specs go in the category their work belongs to, by the rule
  above; closed history stories for finished work get no category.
- Do not copy the full spec text into a description; the file on the ticket is the source of
  truth.

## Testing

Run the suite: `go test -count=1 -timeout 30m ./...`. On Windows the largest packages can
pass the default limit of 10 minutes.

Tests run in parallel within each package (`t.Parallel()`), unless they change what
the whole process shares: a package-level variable, env, the working directory, the
signals (`interrupt.*ForTest`). A hook held by an object of the test's own (`App`'s
`Set*ForTest`, a field of `env` or `SyncOptions`) leaves the test parallel; give a new
seam that shape. Every package whose tests make repositories has a `TestMain` calling `testrepo.Main`.

`internal/gitbug/engine` is git-bug v0.12.0's code, now tasker's own (see its
NOTICE). The format it stores is frozen: a change to what it writes, or to how ids
and merge order come out, breaks existing boards. Its tests keep git-bug's style:
the `testrepo.Main` and `t.Parallel()` rules do not apply, and they import no
tasker package outside the engine.

### Running the suite on Windows from WSL

The Windows code (`*_windows.go`) needs the suite run by the Windows Go, from a clone on
`C:`, since tests read files of the source tree. Commit first; run it in the background,
it takes 8 to 16 minutes.

- One suite at a time: two at once slow each other until tests fail on their time limits.
  First check that no other session runs one; this must print nothing:
  `/mnt/c/Windows/System32/tasklist.exe | grep -i '\.test\.exe\|^go\.exe'`.
- Never stop it with `timeout` or by killing the WSL side: the Windows processes run on.
  Limit it with `-timeout` (`-test.timeout` for a test binary).

```sh
W=/mnt/c/Users/<you>/AppData/Local/Temp/tasker-wintests
git clone -q --no-hardlinks --single-branch --branch "$(git branch --show-current)" \
  "$(git rev-parse --path-format=absolute --git-common-dir)" "$W"
(cd "$W" && "/mnt/c/Program Files/Go/bin/go.exe" test -count=1 -timeout 30m ./...)
rm -rf "$W"
```

### Profiling the tests

- Per package and per test: `go test -count=1 -timeout 30m -json ./... > t.json`, then sum
  the `Elapsed` of `pass`/`fail` events. A package's event without `Test` is its
  wall time; tests with a `pause` event ran in parallel, the rest serially.
  Serial time adds up; a package's floor is its serial sum plus its longest
  parallel test.
- Where the time goes: `go test -c -o x.test.exe ./internal/<pkg>`, run it from
  the package directory with `-test.run '<Test>$' -test.cpuprofile cpu.prof`,
  then `go tool pprof -top -cum x.test.exe cpu.prof`. On Windows, expect
  `runtime.cgocall` (syscalls), mostly `CreateFile` on loose git objects.

<!-- tasker:begin -->
## Tasks (tasker)

This repository's tasks are on its board, `refs/tasker/data`: use the `tasker` CLI or MCP tools.

- Name a task as `alias/id`, the way `tasker view` prints it (`y1/527a4fb`). Aliases are
  reused; every command resolves `alias/id` by the id.
- A spec is a story; each of its plans is a subtask `plan: <slug>` under it, except that a
  plan implementing exactly one leaf subtask uses that subtask. They are written in
  `docs/superpowers/{specs,plans}/`, unless this file names other folders. Descriptions end
  with `Spec: <file>.md §<section>` or `Plan: <file>.md`, by file name only.
- The spec or plan is a file on that task; `docs/superpowers` is git-ignored and holds working
  copies: never commit them. Once the user approves one, and after every change, run
  `tasker attach <alias/id> <path> --update`. Before using one, take the task's copy:
  `tasker files <alias/id> <number> --save <folder>/`.
- Labels: `spec`, the design is settled and the story is ready to plan; `plan`, the task
  carries an implementation plan and is ready to execute; none, brainstorm it first.
- Follow-ups found while working go under the story they came from, unless this file's
  own rules say otherwise. Label each: `tasker label <alias/id> --add followup`.
- Never run `tasker done`: the user marks tasks done after the merge.

When to update the board:

- After a plan is saved (by superpowers:writing-plans or otherwise), run `/prepare-plan` on it.
- End a commit's subject with its ticket, `(y1/527a4fb)`. When a plan task's commit lands,
  `tasker review` the tickets named in its heading.
- When a story's last open subtask goes to review, `tasker review` the story too, but only
  if all of its work is finished; tasker never does it for you. Otherwise leave it in progress.
- Before finishing a branch (superpowers:finishing-a-development-branch), run `/finalize-plan`.
<!-- tasker:end -->
