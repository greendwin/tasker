# Search in the CLI and over MCP — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `tasker search` and filtered `list_tasks`, over one matcher the TUI will reuse.

**Architecture:** `task.Query` decides whether one task matches; `render.MatchSet` turns any
predicate into a set with ancestors, which the existing `render.Subset` (CLI) and the MCP
tree draw. `ReviewSet` and `TodoSet` become callers of `MatchSet`.

**Tech Stack:** Go, cobra, the MCP go-sdk.

**Spec:** `docs/superpowers/specs/2026-12-26-search-design.md`

## Global Constraints

- Matching rules, wording and flags as the spec's §Matching, §CLI and §MCP give them.
- `list`, `list --todo`, `list --rev` and `list_tasks` without the new arguments print
  exactly what they print now.
- New tests call `t.Parallel()`.

## Review Focus

- Text of only spaces: no filter, so `search "  "` is refused like a bare `search` (Task 2).
- A match under a closed or non-matching parent still shows its ancestors (Task 1).
- `--status done` without `--all` shows done tasks (Tasks 1, 2).
- Non-ASCII text in another case (`ПОИСК` finds `поиск`) (Task 1).
- `--label` with a label no task has: `No tasks match.`, exit 0, not an error (Task 2).

---

### Task 1: the matcher (c2/37c3ec2)

**Files:** Create `internal/task/query.go`, `internal/task/query_test.go`. Modify
`internal/render/subset.go`, `internal/render/subset_test.go`.

**Interfaces — produces:**

```go
// package task
type Query struct {
	Text     string
	Statuses []Status // any of
	Labels   []string // all of
	Cat      string   // category id; "" for any
	Parent   string   // task id; "" for any
	All      bool     // closed tasks too
}
func (q Query) Empty() bool                      // no filter; All is none
func (q Query) Matcher(b *Board) func(*Task) bool // splits the text once
func ParseStatuses(names []string) ([]Status, error)
// package render
func MatchSet(b *task.Board, match func(*task.Task) bool) map[string]bool
```

- [ ] **Step 1: failing tests.** `TestQueryMatches`, a table over one hand-built board (story
  `Sync the board` in category `bugs`, its subtask `Windows: SYNC fails` with description
  `поиск падает`, labels `ui`, `todo/ui`; a grandchild; a done task; an in-review task; a
  stub), each row naming the matching ids: two words in either order; words from different
  fields; `ПОИСК`; alias; `alias/id`; an alias/id with a stale alias; one and two statuses;
  a closed status without All; two labels; `todo` not matching `todo/ui`; Cat for a subtask;
  Parent at depth two, without the parent; text and status together; stub never matching.
  `TestQueryEmpty`: zero, spaces only and All only are empty.
  `TestParseStatuses`: an unknown name's error holds it and all five names.
  In render: `TestMatchSetAddsAncestors`; `TestTodoSetClosed`: a done todo task is out,
  and in with all.
- [ ] **Step 2:** `go test ./internal/task ./internal/render` fails to compile on the new names.
- [ ] **Step 3:** implement; rewrite `ReviewSet` and `TodoSet` over `MatchSet`, computing
  `TodoScope` once.
- [ ] **Step 4:** the same command passes.
- [ ] **Step 5:** commit `search: one matcher for text, status, label, category and parent (c2/37c3ec2)`.

### Task 2: `tasker search` (c2/37c3ec2)

**Files:** Create `internal/cli/search.go`, `internal/cli/search_test.go`. Modify
`internal/cli/root.go` (register after `list`), `README.md` (command table).

**Interfaces — consumes:** Task 1; `subsetText`, `resolve`, `resolveCategory` in `internal/cli`.

- [ ] **Step 1: failing tests**, running the CLI over a seeded repository: text finds a
  subtask and prints its story; two arguments act as one text; `--status done` shows a done
  task; `--status pending,in-review` and the flag twice agree; `--label` twice needs both;
  `--cat` and `--parent`; `--all` opens `[ ]`; no match prints `No tasks match.\n`, exit 0;
  a bare `search`, `search --all` and `search "  "` exit non-zero with `tasker list` in
  stderr; an unknown status, parent and category are refused by name.
- [ ] **Step 2:** `go test ./internal/cli -run TestSearch` fails: unknown command.
- [ ] **Step 3:** implement `newSearchCmd(e *env) *cobra.Command`; add the README row.
- [ ] **Step 4:** the same command passes, and `go test ./internal/cli`.
- [ ] **Step 5:** commit `cli: tasker search (c2/37c3ec2)`.

### Task 3: `list_tasks` filters (c2/37c3ec2)

**Files:** Modify `internal/mcpserver/read.go`, `internal/mcpserver/render.go`, their tests,
`README.md` (MCP table).

**Interfaces — consumes:** Task 1. `todoText` becomes
`treeText(b *task.Board, match func(*task.Task) bool, empty string) string`.

- [ ] **Step 1: failing tests** through the server: `text` returns the match under its
  ancestors; `status: ["done"]` shows a done task; `label`, `category`, `parent`; `todo`
  with `text` narrows; `todo` with `all` shows a done todo task; `all` alone lists a done
  story and no subtasks; no match is `No tasks match`; a bad status is a tool error naming
  the five.
- [ ] **Step 2:** `go test ./internal/mcpserver` fails on the new arguments.
- [ ] **Step 3:** implement; describe the arguments in the tool's description; README row.
- [ ] **Step 4:** `go vet ./... && go test ./...` passes.
- [ ] **Step 5:** commit `mcp: list_tasks filters by text, status, label, category and parent (c2/37c3ec2)`.
