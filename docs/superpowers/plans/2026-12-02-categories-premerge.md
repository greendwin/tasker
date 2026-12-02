# Categories Round Pre-merge Fixes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Close the gaps found on the board that anyone pulling main would hit, before `categories-round` merges.

**Architecture:** Small, independent fixes. Conversion of legacy `t:cat:<slug>` labels lives in `internal/task/category.go` (in memory) and `internal/app/heal.go` (writes). The `order` refusal logic is in `internal/cli/order.go`, and the TUI hint bar is in `internal/tui/tree.go`.

**Tech Stack:** Go, git-bug entities, cobra, bubbletea.

**Spec:** `docs/superpowers/specs/2026-12-02-categories-premerge-design.md`

## Global Constraints

- Run the build from this checkout: `go run ./cmd/tasker <command>`, not the `tasker` on PATH.
- Each code fix is test-first; `go vet ./...` and `go test ./...` pass at the end.
- Path handling must stay Windows-safe (nothing here touches paths).

## Review Focus

1. A conversion interrupted after the category bug was created but before any story was repointed: the next write must reuse that bug, not create a second one (Task 1).
2. A conversion interrupted after some stories were repointed: the rest join the same category (Task 1).
3. Legacy slugs `Bugs` and `bugs` on different stories: one category, both stories in it, and each story's own slug label removed (Task 2).
4. `order <cat> <ambiguous-task-prefix>`: reports the task ambiguity, not the mix refusal (Task 3).
5. `order <task> <ambiguous-category-prefix>`: reports the category ambiguity, not "no task matching" (Task 3).

---

### Task 1: Interrupted conversion converges (v9)

This checks behaviour that should already hold: pass 1 of `healCategories` repoints a slug to a live category with the same name. If the tests pass right away, commit them as they are. If they fail, fix `healCategories` until they pass.

**Files:**
- Test: `internal/app/category_test.go` (add after `TestHealConvertsLegacySlugs`)

**Interfaces:**
- Consumes: `createRaw`, `opCount`, `categoryNames`, `withApp` (existing test helpers in `internal/app`).

- [ ] **Step 1: Write the tests**

To simulate the crash, write the half-done state directly with `createRaw`: a category bug `createRaw(t, dir, "backend", task.KindPrefix+task.KindCategory, task.OrdPrefix+"a")`, and stories `s1`, `s2`.

- `TestHealFinishesConversionInterruptedAfterCreate`: both stories still carry `task.CatPrefix+"backend"`.
- `TestHealFinishesConversionInterruptedMidRepoint`: `s1` carries `task.CatPrefix+<category id>`, and `s2` still carries `task.CatPrefix+"backend"`.

Assertions for both, after one `a.Heal()`:
- `categoryNames(b.Categories)` equals `[]string{"backend"}`.
- `b.Tasks[s1].Cat` and `b.Tasks[s2].Cat` both equal the category bug's id.
- `len(b.Conversions) == 0`.
- A second `Heal` in a new `withApp` returns `nil, nil`.

- [ ] **Step 2: Run** `go test ./internal/app -run 'TestHealFinishesConversion' -v`. Expected: PASS. If either test fails, fix `healCategories` in `internal/task/category.go` and run again.

- [ ] **Step 3: Commit** `test: interrupted category conversion converges on the next heal`

### Task 2: Legacy slugs that differ only in case convert to one category (a6)

**Files:**
- Modify: `internal/task/category.go` (`Conversion`, `addLegacyCategories`)
- Modify: `internal/app/heal.go` (`convert`)
- Test: `internal/task/category_heal_test.go`, `internal/app/category_test.go`

**Interfaces:**
- Produces: the new `Conversion` shape below. It replaces `Slug string; StoryIDs []string`, so update every use of the old fields, including the existing tests `TestLegacySlugWithoutMatchNeedsConversion` and `TestConversionsChainKeysInSlugOrder`.

```go
// StorySlug is one story under a legacy slug, with the slug spelled as it
// carries it.
type StorySlug struct{ ID, Slug string }

type Conversion struct {
	Name, Ord string
	Stories   []StorySlug
}
```

- [ ] **Step 1: Write the failing tests**

In `internal/task/category_heal_test.go`, add `TestLegacySlugsDifferingInCaseConvertTogether`. Build a board from `{ID:"s1", Labels:{"t:ord:a","t:cat:bugs"}}` and `{ID:"s2", Labels:{"t:ord:b","t:cat:Bugs"}}`. The expected conversions are:

```go
[]Conversion{{Name: "Bugs", Ord: KeyAfter(""), Stories: []StorySlug{{"s1", "bugs"}, {"s2", "Bugs"}}}}
```

Also assert that `b.Tasks["s1"].CatID == b.Tasks["s2"].CatID` and that there is exactly one `Legacy` category.

In `internal/app/category_test.go`, add `TestHealConvertsCaseVariantSlugsToOneCategory`: create the same two stories with `createRaw`, then run `Heal`. Expect `categoryNames` to equal `[]string{"Bugs"}`, both stories' `Cat` to equal that category's id, and `rawLabels` of each story to contain no `t:cat:bugs` or `t:cat:Bugs`. (`rawLabels` is in `heal_test.go`, in the same package.)

- [ ] **Step 2: Run** `go test ./internal/task ./internal/app -run 'CaseVariant|DifferingInCase' -v`. Expected: compile failure on `StorySlug`.

- [ ] **Step 3: Implement**

In `addLegacyCategories`, group stories by `strings.ToLower(slug)`. Each group gets the legacy id `legacyPrefix + lowercased slug`. The name is the smallest spelling under `sort.Strings`, so the uppercase spelling wins. That's my call: it's deterministic, and capitals are usually what a person meant. Sort groups by their lowercased key, so the order-key chain stays in slug order. `Stories` keep root order, each with its own spelling.

In `convert`, remove each story's own slug: `SetLabels(s.ID, {CatPrefix+id}, {CatPrefix+s.Slug})`. Update the `Legacy` field comment: the id is `"legacy:" + lowercased slug`.

- [ ] **Step 4: Run** `go test ./internal/task ./internal/app`. Expected: PASS, including the updated older tests.

- [ ] **Step 5: Commit** `fix: legacy category slugs that differ only in case convert to one category`

### Task 3: `order` reports ambiguity, not the mix refusal (c1)

The original bug (an ambiguous task prefix in the task path) was fixed in 42b5737. Two gaps remain:
- `runOrderCategories` refuses any ref where `Resolve` does not return `ErrNotFound`, so an ambiguous task prefix also gets the mix refusal.
- `resolveOrderTask` drops the error from `namesCategory`, so an ambiguous category prefix gets "no task matching".

**Files:**
- Modify: `internal/cli/order.go`
- Test: `internal/cli/order_internal_test.go` (new, `package cli`). Tests here build boards directly, since a real repo can't produce two task ids that share a chosen prefix.

**Interfaces:**
- Produces: `checkCategoryRefs(b *task.Board, refs []string) error`, taken out of the loop in `runOrderCategories`. Empty refs are skipped, as now. For each ref:
  - `b.Resolve` succeeds: `errOrderMix`.
  - `*task.AmbiguousError`: the error `resolve(b, ref)` returns.
  - `ErrNotFound`: the `resolveCategory` error, if any.

- [ ] **Step 1: Write the failing tests**

Build the board with `task.NewBoard`. Use two task snapshots with ids `"ab" + strings.Repeat("1", 62)` and `"ab" + strings.Repeat("2", 62)`, both with labels `t:ord:a`/`t:ord:b`. Add categories `{ID: strings.Repeat("c",64), Title: "Abacus", Labels: {"t:kind:category","t:ord:a"}}` and `{ID: strings.Repeat("d",64), Title: "Abbey", Labels: {"t:kind:category","t:ord:b"}}`, plus a third category titled `"ab"`.

- `TestCheckCategoryRefsReportsTaskAmbiguity`: `checkCategoryRefs(b, []string{"abacus", "ab"})`. The error contains `matches more than one task` and is not `errOrderMix`.
- `TestResolveOrderTaskReportsCategoryAmbiguity`: on a board without the `"ab"` category, `resolveOrderTask(b, "abb")` (no task, and the category prefix `abb` matches only Abbey) returns `errOrderMix`. Then `resolveOrderTask(b, "aba")`, after adding a category `"Abalone"`, returns an error containing `matches more than one category`.

- [ ] **Step 2: Run** `go test ./internal/cli -run 'CheckCategoryRefs|ResolveOrderTask' -v`. Expected: FAIL. The first test gets `errOrderMix`; the second gets `no task matching`.

- [ ] **Step 3: Implement** `checkCategoryRefs` and call it from `runOrderCategories`. In `resolveOrderTask`, return a non-nil error from `namesCategory` when there is one.

- [ ] **Step 4: Run** `go test ./internal/cli`. Expected: PASS, including `TestOrderMixRefused` and `TestOrderMixWithTaskFirstRefused`.

- [ ] **Step 5: Commit** `fix: order reports an ambiguous ref instead of the mix refusal`

### Task 4: TUI hint bar shows `N` (p1)

**Files:**
- Modify: `internal/tui/tree.go:13`
- Test: `internal/tui/tree_test.go:15`

- [ ] **Step 1:** Change the test constant `treeHints` so `c C new` becomes `c C N new`.
- [ ] **Step 2: Run** `go test ./internal/tui -run TestTreeShowsTheListRowsAndAStatusBar`. Expected: FAIL.
- [ ] **Step 3:** Make the same change to `hints` in `tree.go`.
- [ ] **Step 4: Run** `go test ./internal/tui`. Expected: PASS. If other golden screens include the hint bar, update them.
- [ ] **Step 5: Commit** `fix: tui hint bar lists N for a new category`

### Task 5: Docs: CHANGELOG and rework spec (o5, y7)

**Files:**
- Modify: `CHANGELOG.md` (new `## Unreleased` section above `## 0.3.0`)
- Modify: `docs/superpowers/specs/2026-11-27-tasker-go-rework-design.md` §Hierarchy

- [ ] **Step 1:** Write `## Unreleased`, following the style of the existing entries. Bullets:
  - Categories are their own entities, with `tasker cat new/rename/rm/list`, and are ordered with `tasker order`.
  - **Breaking:** `tasker cat <ref> [<slug>]` is removed. Use `tasker move <ref>... --cat <cat>` / `--no-cat`.
  - `add <category> <title>` creates a story in that category. The TUI creates a category with `N` and reorders categories with `J`/`K`.
  - Old `t:cat:<slug>` labels convert to categories on the first command that writes. tasker 0.3 and older show a converted board's categories as stray root tasks, so upgrade every clone that shares the board.

  Check each claim against `README.md` before writing it.
- [ ] **Step 2:** In the rework spec, delete the `**Category is an attribute, not a node.**` paragraph under §Hierarchy. The superseded note above it stays.
- [ ] **Step 3: Commit** `docs: changelog for the categories round; trim superseded hierarchy paragraph`

### Task 6: Verify and update the board

- [ ] **Step 1: Run** `go vet ./... && go test ./...`. Expected: no output from vet, and every package `ok`.
- [ ] **Step 2:** `go run ./cmd/tasker done v9 a6 c1 p1 o5 y7`. Leave g3 and its review-state tickets for merge time.
