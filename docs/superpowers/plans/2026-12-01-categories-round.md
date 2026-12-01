# Categories Round Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Categories become stored entities (a git-bug bug marked `t:kind:category`) with a name, their own order and a stable id; stories point at them by id; every category argument resolves by name prefix; old `t:cat:<slug>` boards convert on the next write.

**Architecture:** `internal/task` splits category bugs out of the snapshot set in `NewBoard`, resolves each story's `t:cat:` value to a category, and records conversion and healing work. `internal/app` writes it (`Heal`) and adds category verbs and category-aware create/move/order. `render`, `cli` and `tui` switch from slugs to categories.

**Tech Stack:** Go 1.26, git-bug v0.12.0 (only through `internal/gitbug`), cobra, bubbletea v2.

**Spec:** `docs/superpowers/specs/2026-12-01-categories-round-design.md`

## Global Constraints

- Only `internal/gitbug` imports git-bug; `internal/task` imports only the standard library.
- A category bug: label `t:kind:category`, title = name, one `t:ord:<key>`; deleted = git-bug closed. Stories: `t:cat:<full category id>`, root stories only.
- Name: trimmed, non-empty, single line of printable text (reuse `safeOneLine`), unique case-insensitively among live categories.
- Category ref resolution, case-insensitive: exact live id → `legacy:<slug>` (in-memory legacy id, see Task 1) → exact name (any length) → unique name prefix of ≥ 3 runes. Unknown: `no category "<ref>" (create it with: tasker cat new <name>)`. Ambiguous: `"<ref>" matches more than one category: <Name>, <Name>`.
- Where an argument may be a task or a category (`add <parent>`, `move --parent`, `order` anchor/refs, TUI `m`), a task ref wins; a category is tried only on `task.ErrNotFound`.
- "Id-shaped" = exactly 64 lowercase hex characters.
- Every command that writes calls `a.Heal()` first, as today.
- Commits end with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Test command for every task: `go vet ./... && go test ./...`.

## Review Focus

- **Two clones convert the same legacy slug, then sync.** Expect one surviving category (the older), every story under it, the other closed — Task 2 `TestDuplicateCategoryNamesMergeIntoOldest`.
- **A story whose category bug has not been fetched yet (id-shaped, unknown).** Expect it drawn uncategorized and no write of any kind touching its `t:cat:` — Task 2 `TestUnknownIDShapedCategoryIsLeftAlone`, Task 3 `TestHealDoesNotTouchUnknownCategoryReference`.
- **A category name that is also a task alias prefix** (e.g. category "f3 notes", alias `f3`). Expect `move x --parent f3` to go under the task, `move x --cat f3` to go to the category — Task 4 `TestMoveParentPrefersTask`.
- **`cat rm` on a category whose only stories are closed.** Expect a refusal naming the count; closed stories would otherwise dangle — Task 3 `TestRemoveCategoryRefusesClosedStories`.
- **TUI `c` on a legacy (unconverted) header.** The write heals first and the legacy id disappears; expect the story created in the converted category — Task 4 `TestCreateInLegacyCategoryAfterConversion`.

---

### Task 1: Category model, board split and resolution

**Files:**
- Create: `internal/task/category.go`, `internal/task/category_test.go`
- Modify: `internal/task/labels.go` (add `KindPrefix = "t:kind:"`, `KindCategory = "category"`, `Meta.Kind`), `internal/task/task.go` (add `CatID`), `internal/task/board.go` (split categories in `NewBoard`; remove the `Categories()` method), `internal/task/snapshot.go` (no change unless needed)

**Interfaces:**
- Produces:
  - `type Category struct { ID, Name, Ord string; CreatedAt time.Time; Legacy bool }` — `Legacy` marks an in-memory category for an unconverted slug; its `ID` is `"legacy:" + slug`, its `Name` the slug.
  - `Task.CatID string` — the effective category id the story is drawn under ("" = uncategorized). `Task.Cat` stays the raw `t:cat:` value (what writes remove).
  - `Board.Categories []*Category` — live categories in order: real ones by `(Ord, ID)`, then legacy ones by slug.
  - `Board.CategoryByID map[string]*Category` (live and legacy), `Board.ClosedCategories map[string]bool`.
  - `func (b *Board) ResolveCategory(ref string) (*Category, error)` — errors `*CategoryNotFoundError{Ref string}` (message as in Global Constraints) and `*AmbiguousCategoryError{Ref string; Matches []*Category}` (message as in Global Constraints, names in board order).
  - `func (b *Board) StoriesIn(catID string) []*Task` — root stories with that `CatID`, open and closed, in root order.
  - `func IsIDShaped(v string) bool`.
- Category bugs never enter `Tasks`, `Roots` or `Children`, and get no alias.

- [ ] **Step 1: Write the failing tests** in `internal/task/category_test.go` (build snapshots with helpers in the file; category snapshot = labels `t:kind:category`, `t:ord:<k>`):

```go
func TestCategoryBugsAreNotTasks(t *testing.T)            // b.Tasks has only the story; len(b.Categories)==1; b.Categories[0].Name=="Features"
func TestCategoriesSortByOrdThenLegacyBySlug(t *testing.T) // real "B"(ord a), "A"(ord b), legacy slugs "zeta","alpha" → names B, A, alpha, zeta
func TestStoryCatIDResolvesLiveCategory(t *testing.T)     // story t:cat:<catID> → CatID==catID, Cat==catID
func TestLegacySlugBecomesLegacyCategory(t *testing.T)    // story t:cat:backend → CatID=="legacy:backend"; category Legacy, Name "backend"
func TestClosedCategoryIsNotLive(t *testing.T)            // closed category bug absent from Categories; ClosedCategories[id]
func TestResolveCategory(t *testing.T) // table: "features"→Features (exact, case-insensitive); "fea"→Features; "fe"→NotFound;
                                       // "UI"→UI (exact, 2 chars); "pro" with Product+Profile→Ambiguous listing "Product, Profile";
                                       // full id→category; "legacy:backend"→legacy; "nope"→NotFound with Error()==`no category "nope" (create it with: tasker cat new <name>)`
func TestStoriesInIncludesClosed(t *testing.T)
func TestIsIDShaped(t *testing.T) // 64 lowercase hex → true; 63, uppercase, "features" → false
```

- [ ] **Step 2: Run** `go test ./internal/task/ -run 'Categor|IDShaped|StoriesIn'` — Expected: FAIL (undefined: `Category`, `ResolveCategory`…).
- [ ] **Step 3: Implement** in `category.go` and `NewBoard`. In `NewBoard`, partition snapshots on `Meta.Kind == KindCategory` before building tasks; resolve each root story's `CatID` *after* categories are known: live id → that id; closed id → "" (Task 2 adds the repair); id-shaped unknown → ""; otherwise legacy (Task 2 adds name-matching). Category order keys: sort live categories with the existing `sortSiblings` rule on `(Ord, ID)`.
- [ ] **Step 4: Fix callers of the removed `Board.Categories()` method** (`go build ./...` names them) and switch grouping in `internal/render/list.go` `groupRoots` to bucket by `CatID` temporarily keyed and ordered by `b.Categories` (header text = `Category.Name`). Existing list tests that use slugs keep passing because a slug becomes a legacy category named after itself, ordered by slug.
- [ ] **Step 5: Run** `go vet ./... && go test ./...` — Expected: PASS.
- [ ] **Step 6: Commit** `feat: categories are their own entities on the board`

### Task 2: Conversion and healing repairs

**Files:**
- Modify: `internal/task/board.go` (`Repair` gains `Close bool`; `Board` gains `Conversions []Conversion`), `internal/task/category.go`
- Test: `internal/task/category_heal_test.go`

**Interfaces:**
- Consumes: Task 1's `Category`, `CatID`, `IsIDShaped`.
- Produces:
  - `type Conversion struct { Slug, Name, Ord string; StoryIDs []string }` — one per legacy category still needing a bug; `Ord` = keys after the last live category, in slug order (`KeyAfter` chain).
  - `Repair.Close bool` — Heal closes `TaskID` (an entity id; may be a category). `Repair.TaskID` doc becomes "the entity repaired".
  - Board repairs, in this order after the existing passes: legacy slug matching a live name → story label repair (remove `t:cat:<slug>`, add `t:cat:<id>`) and `CatID` set to it, no Conversion; duplicate live names → winner = earliest `CreatedAt`, tie lowest id; losers' stories get a repoint repair, losers get `Repair{Close: true}`, losers are dropped from `Categories`; dangling (closed id) → remove `t:cat:<id>`; category with no `t:ord:` → add key (same `fillSiblingOrderKeys` behaviour over categories). Id-shaped unknown → nothing.

- [ ] **Step 1: Write the failing tests:**

```go
func TestLegacySlugMatchingLiveNameRepointsWithoutConversion(t *testing.T) // live "Features", story t:cat:features → CatID==liveID; Repair{Remove:[t:cat:features], Add:[t:cat:<liveID>]}; len(Conversions)==0
func TestLegacySlugWithoutMatchNeedsConversion(t *testing.T)               // Conversions==[{Slug:"backend", Name:"backend", Ord:<after last live>, StoryIDs:[s1,s2]}]
func TestDuplicateCategoryNamesMergeIntoOldest(t *testing.T)               // "Features"(older, higher id) and "features"(newer, lower id) → survivor older; newer gets Close repair; its story repointed
func TestDanglingCategoryReferenceIsRemoved(t *testing.T)                  // story t:cat:<closedID> → CatID==""; Repair{Remove:[t:cat:<closedID>]}
func TestUnknownIDShapedCategoryIsLeftAlone(t *testing.T)                  // story t:cat:<64 hex unknown> → CatID==""; no Repair mentions the story; no Conversion
func TestCategoryWithoutOrderKeyGetsOne(t *testing.T)
```

- [ ] **Step 2: Run** `go test ./internal/task/ -run 'Legacy|Duplicate|Dangling|Unknown|WithoutOrder'` — Expected: FAIL.
- [ ] **Step 3: Implement** the passes in `category.go`, called from `NewBoard` after `fillMissingOrderKeys`.
- [ ] **Step 4: Run** `go vet ./... && go test ./...` — Expected: PASS.
- [ ] **Step 5: Commit** `feat: legacy category labels convert and duplicate categories merge`

### Task 3: App — Heal writes conversions; category verbs

**Files:**
- Modify: `internal/app/heal.go`
- Create: `internal/app/category.go`, `internal/app/category_test.go`

**Interfaces:**
- Consumes: Task 2's `Conversions`, `Repair.Close`; `gitbug.Repo.Create(title, message string, labels []string) (string, error)`, `SetLabels`, `SetClosed`, `SetTitle`.
- Produces (all call `Heal` first and reload before returning):
  - `func (a *App) NewCategory(name string) (*task.Category, error)` — ordered last; errors `ErrEmptyCategoryName` ("tasker: a category name cannot be empty"), `ErrUnsafeCategoryName` ("tasker: a category name must be a single line of printable text"), `*DuplicateCategoryError{Name string; Existing *task.Category}` ("tasker: a category named \"<Existing.Name>\" already exists").
  - `func (a *App) RenameCategory(ref, name string) (changed bool, err error)` — same name checks; renaming to its own name in another case is allowed.
  - `func (a *App) RemoveCategory(ref string) error` — `*CategoryInUseError{Category *task.Category; Stories []*task.Task}`, message `tasker: category "<Name>" still has <n> stories (move them first: tasker move <refs> --no-cat or --cat <other>)` ("1 story" singular).
  - `func (a *App) OrderCategories(anchorRef string, refs []string) ([]*task.Category, error)` and `func (a *App) OrderCategoriesFront(refs []string) ([]*task.Category, error)` — one `t:ord:` swap per moved category; anchor among refs → reuse `AnchorIsMovingError` semantics with its own `ErrCategoryAnchorIsMoving`.
- Heal order: conversions (create bug with `t:kind:category`, `t:ord:<Ord>`, title `Name`, message ""; then repoint each story: remove `t:cat:<slug>`, add `t:cat:<newID>`), then label repairs (as today), then closes. Identity checked once before the first write, as today.

- [ ] **Step 1: Write the failing tests** (real repo via `testrepo.New`; seed legacy boards by `gitbug` writes with raw labels):

```go
func TestHealConvertsLegacySlugs(t *testing.T)               // two stories t:cat:backend, one t:cat:api → after Heal: Categories names [api backend]; stories' Cat == new ids; second Heal writes nothing (returns nil, nil)
func TestHealDoesNotTouchUnknownCategoryReference(t *testing.T) // OperationCount of the story unchanged after Heal
func TestNewCategoryOrderedLast(t *testing.T)
func TestNewCategoryRefusesDuplicateIgnoringCase(t *testing.T) // "Features" then "features" → *DuplicateCategoryError
func TestNewCategoryRefusesEmptyAndMultiline(t *testing.T)
func TestRenameCategoryKeepsStories(t *testing.T)           // story still under same id; Name changed; no story op added
func TestRemoveCategoryRefusesClosedStories(t *testing.T)   // only story closed → *CategoryInUseError, len(Stories)==1, Error() contains "still has 1 story"
func TestRemoveEmptyCategoryClosesIt(t *testing.T)          // absent from Categories, in ClosedCategories
func TestOrderCategories(t *testing.T)                      // A B C; OrderCategories("C", ["A"]) → B C A; OrderCategoriesFront(["C"]) → C B A
```

- [ ] **Step 2: Run** `go test ./internal/app/ -run 'Heal|Category|Categories'` — Expected: FAIL.
- [ ] **Step 3: Implement** `category.go` and the Heal changes. Category placement may reuse `task.PlaceAfter`/`PlaceFront` through `{ID, Ord}` stand-in `*task.Task` values; that is an internal choice.
- [ ] **Step 4: Run** `go vet ./... && go test ./...` — Expected: PASS.
- [ ] **Step 5: Commit** `feat: create, rename, remove and order categories`

### Task 4: App — stories into categories (create, move, order)

**Files:**
- Modify: `internal/app/create.go`, `internal/app/move.go`, `internal/app/edit.go` (remove `SetCategory`), `internal/app/order.go`
- Test: `internal/app/create_test.go`, `internal/app/move_test.go`, `internal/app/order_test.go`

**Interfaces:**
- Consumes: Task 1 `ResolveCategory`; Task 3 heal.
- Produces:
  - `Create(title, parentRef, description, catRef string)` — unchanged signature; `catRef` now resolves with `ResolveCategory` (unknown → `*task.CategoryNotFoundError`); `parentRef` that is `task.ErrNotFound` but resolves as a category creates a root story there (t2); both a category parent and `catRef` → `ErrCategoryTwice` ("tasker: give the category once: as the parent or with --cat").
  - `func (a *App) MoveToCategory(ref, catRef string) (bool, error)` — task becomes a root story in that category; `catRef == ""` = uncategorized root. Writes in one `SetLabels`: parent/ord/cat swaps; ord = after the last root (`ordAfter(b, nil)`) unless it is already a root (then ord unchanged).
  - `Move(ref, parentRef)` — `parentRef` that is `task.ErrNotFound` but resolves as a category → `MoveToCategory`. `CheckMove` mirrors it.
  - `Order`/`OrderFront` stay task-only. Choosing between tasks and categories is the caller's: the CLI (Task 6) and TUI (Task 7) call `OrderCategories`/`OrderCategoriesFront` directly.
  - `SetCategory` is removed; the TUI uses `MoveToCategory` (Task 7).

- [ ] **Step 1: Write the failing tests:**

```go
func TestCreateWithCategoryPrefix(t *testing.T)            // NewCategory("Features"); Create("x","","","feat") → story Cat==catID
func TestCreateUnknownCategoryRefused(t *testing.T)        // errors.As *task.CategoryNotFoundError; no task written
func TestCreateUnderCategoryParent(t *testing.T)           // Create("x","feat","","") → root, Cat==catID
func TestCreateCategoryTwiceRefused(t *testing.T)          // ErrCategoryTwice
func TestCreateInLegacyCategoryAfterConversion(t *testing.T) // legacy story t:cat:backend; Create("x","","","legacy:backend") → Heal converts, story lands in the new "backend" category
func TestMoveToCategoryFromNested(t *testing.T)            // subtask → root, Cat==catID, no t:parent:
func TestMoveToCategoryEmptyUngroups(t *testing.T)
func TestMoveParentPrefersTask(t *testing.T)               // category named exactly like task p's alias: Move(x, p.Alias) → under p; MoveToCategory(x, p.Alias) → root in that category
func TestMoveParentFallsBackToCategory(t *testing.T)       // Move(x,"feat") → root in Features
```

- [ ] **Step 2: Run** `go test ./internal/app/ -run 'Create|Move'` — Expected: FAIL.
- [ ] **Step 3: Implement**; delete `checkCategory`, `ErrReservedCategory`, `ErrUnsafeCategory`, `ErrNotRoot` if unused.
- [ ] **Step 4: Run** `go vet ./... && go test ./...` — Expected: PASS (update TUI/CLI call sites of `SetCategory` minimally to compile: `internal/cli/tuisource.go` and `tui.Source` rename to `MoveToCategory(ref, catRef string) (bool, error)`; `tui/fixtures_test.go` fake follows).
- [ ] **Step 5: Commit** `feat: stories move into categories by prefix`

### Task 5: Rendering — category order, empties, folded counts

**Files:**
- Modify: `internal/render/list.go`
- Test: `internal/render/list_test.go`

**Interfaces:**
- Consumes: `Board.Categories`, `Task.CatID`, `Board.StoriesIn`.
- Produces: `Line.Cat` = category id ("" uncategorized) — the TUI's fold key. `List` hides categories with no visible stories; `ListAll` shows every live category, an empty one as a bare header; `Lines` (TUI) shows every live category always, an empty header annotated `empty`, an open header with the name only, a folded header `Name (N stories)` (`1 story`; N counts visible stories). `List`/`ListAll`/`Context` headers keep `N stories` in the annotation column.

- [ ] **Step 1: Write the failing tests:**

```go
func TestListOrdersGroupsByCategoryOrder(t *testing.T)    // categories Zeta(ord a), Alpha(ord b) → Zeta header before Alpha
func TestListHidesEmptyCategory(t *testing.T)
func TestListAllShowsEmptyCategoryHeader(t *testing.T)    // "Empty" header line present, no rows under it
func TestLinesShowEmptyCategoryMarked(t *testing.T)       // header text contains "empty"
func TestLinesOpenHeaderHasNoCount(t *testing.T)          // folded map non-nil, not folded → no "stories"
func TestLinesFoldedHeaderShowsCount(t *testing.T)        // folded → "Features (2 stories)"
func TestLineCatIsCategoryID(t *testing.T)
```

- [ ] **Step 2: Run** `go test ./internal/render/` — Expected: FAIL.
- [ ] **Step 3: Implement** in `groupRoots`/`lines`/`header`.
- [ ] **Step 4: Run** `go vet ./... && go test ./...` — Expected: PASS.
- [ ] **Step 5: Commit** `feat: list and tui headers follow category order and show empty categories`

### Task 6: CLI — `cat` group, `move --cat/--no-cat`, `new --cat`, `add <cat>`, `order` categories

**Files:**
- Create: `internal/cli/cat.go`, `internal/cli/cat_test.go`
- Modify: `internal/cli/edit.go` (remove old `newCatCmd`/`runCat`), `internal/cli/move.go`, `internal/cli/new.go`, `internal/cli/order.go`, `internal/cli/refs.go` (add `resolveCategory(b, ref)` passthrough; `resolve` unchanged)
- Test: `internal/cli/move_test.go`, `internal/cli/new_test.go`, `internal/cli/order_test.go`

**Interfaces:**
- Consumes: Tasks 3–4 app methods.
- Produces commands (output: headline line, then `render.ListAll`-style category list for `cat list`):
  - `tasker cat new <name>` → `Category <Name> created`
  - `tasker cat rename <cat> <name>` → `Category <Old> renamed to <New>`
  - `tasker cat rm <cat>` → `Category <Name> removed`
  - `tasker cat list` → one line per live category in order: name, then `<open> open / <total> stories` in the annotation column; `No categories.` when none.
  - `move <ref>... (--parent <ref> | --root | --cat <cat> | --no-cat)` — exactly one, else `tasker: give exactly one of --parent, --root, --cat or --no-cat`; batch validated before the first write (as today).
  - `new --cat <cat>`; `add <parent-or-cat> <title>` (`add` resolves a task first, then a category; help text says so).
  - `order <anchor> <ref>...` / `order --front <ref>...`: when the anchor (front: first ref) resolves to no task but to a category, every ref must be a category (else `tasker: order takes tasks or categories, not both`, checked before any write) → `OrderCategories(Front)`; output headline `Categories reordered` followed by `cat list`'s lines.
  - Bare `tasker cat` prints help; `tasker cat <x> <y>` (old form) errors `unknown command`.

- [ ] **Step 1: Write the failing tests** (CLI tests run `cli.Run` against `testrepo.New`, as the existing ones do):

```go
func TestCatNewListRenameRemove(t *testing.T)    // golden outputs for each headline; list shows order and counts
func TestCatRmInUseRefuses(t *testing.T)          // stderr contains "still has 1 story"; exit non-zero
func TestNewCatUnknownRefuses(t *testing.T)       // `no category "nope" (create it with: tasker cat new <name>)`
func TestAddToCategory(t *testing.T)              // add feat "x" → story under Features header in context output
func TestMoveCatSeveralRefs(t *testing.T)         // move a b --cat feat → both under Features (b2)
func TestMoveNoCat(t *testing.T)
func TestMoveFlagsExclusive(t *testing.T)
func TestOrderCategories(t *testing.T)            // order bugs feat → Features after Bugs in `cat list`
func TestOrderMixRefused(t *testing.T)            // "tasker: order takes tasks or categories, not both"
```

- [ ] **Step 2: Run** `go test ./internal/cli/` — Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go vet ./... && go test ./...` — Expected: PASS.
- [ ] **Step 5: Commit** with a breaking marker: `feat!: tasker cat manages categories; move --cat assigns them`

### Task 7: TUI — category keys, header reorder, blank lines

**Files:**
- Modify: `internal/tui/model.go` (keys, `Source`), `internal/tui/move.go` (`#`, `m`), `internal/tui/order.go` (header `J`/`K`), `internal/tui/edit.go` (`e` on header), `internal/tui/create.go` (`c` on header passes `Line.Cat`), `internal/tui/tree.go` (blank rows), `internal/cli/tuisource.go`, `internal/tui/fixtures_test.go`
- Test: `internal/tui/categories_test.go` (new)

**Interfaces:**
- Consumes: Task 5 `Line.Cat` = category id; Tasks 3–4 app methods.
- Produces: `Source` gains
  `NewCategory(name string) (*task.Category, error)`, `RenameCategory(ref, name string) (bool, error)`, `OrderCategories(anchorRef string, refs []string) ([]*task.Category, error)`, `OrderCategoriesFront(refs []string) ([]*task.Category, error)`, and `MoveToCategory(ref, catRef string) (bool, error)` replacing `SetCategory`.
- Keys:
  - `N`: prompt `new category: `; creates it; cursor lands on its header.
  - `e` on a header: prompt `rename category: ` prefilled with the name.
  - `J`/`K` on a header: swaps with the next/previous shown category (uncategorized group never moves and is never passed); at an edge nothing happens.
  - `#`: prompt prefilled with the story's category *name*; submit resolves through `MoveToCategory` on each root target (nested targets still refused with `only root stories have a category`); an unknown ref shows the CLI's message in the status bar, red.
  - `m`: unchanged prompt; a ref that is no task but a category goes through `Move` (app already falls back).
- Display: one blank row before every header except the first, drawn by `treeLines`; never a cursor stop. `m.top` counts display rows; `scroll` keeps the cursor's display row visible.
- README key table gains `N`; `e`, `J`/`K` rows mention headers.

- [ ] **Step 1: Write the failing tests** (against `fakeSource`, extended to record calls):

```go
func TestNewCategoryKey(t *testing.T)            // N, type "Ops", enter → fake.NewCategory("Ops"); cursor on its header
func TestRenameCategoryOnHeader(t *testing.T)    // e on Features header → prompt prefilled "Features"
func TestReorderCategoryWithJ(t *testing.T)      // J on first header → OrderCategories(second, [first])
func TestReorderSkipsUncategorized(t *testing.T) // J on last real header with (uncategorized) after it → no call
func TestHashUnknownCategoryShowsError(t *testing.T)
func TestBlankRowBetweenGroupsIsNotACursorStop(t *testing.T) // screen has "" row between groups; j from last row of group 1 lands on header 2
func TestEmptyCategoryAlwaysShown(t *testing.T)  // with all=false
```

- [ ] **Step 2: Run** `go test ./internal/tui/` — Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go vet ./... && go test ./...` — Expected: PASS.
- [ ] **Step 5: Commit** `feat: tui creates, renames and reorders categories`

### Task 8: Documentation

**Files:**
- Modify: `README.md` (labels table: `t:kind:`, `t:cat:<category id>`; hierarchy paragraph; command table: `cat new/rename/rm/list`, `move --cat/--no-cat`, `add <cat>`, `order` categories; TUI keys; an "Upgrading to first-class categories" note: legacy labels convert on the first write, upgrade every clone, tasker ≤ 0.3 shows categories as stray tasks), `docs/superpowers/specs/2026-11-27-tasker-go-rework-design.md` (§Hierarchy: one line — "Superseded for categories by `2026-12-01-categories-round-design.md`: a category is now an entity.")

- [ ] **Step 1: Edit both files.**
- [ ] **Step 2: Verify** `grep -n 't:kind:' README.md` finds the labels row; `grep -n 'categories-round-design' docs/superpowers/specs/2026-11-27-tasker-go-rework-design.md` finds the note; `go run ./cmd/tasker cat --help` lists `new rename rm list`.
- [ ] **Step 3: Commit** `docs: first-class categories in README and rework spec`

CHANGELOG is written by the prepare-release skill from commits; Task 6's `feat!:` carries the breaking change into it.
