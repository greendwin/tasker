# Filter by `#tag` Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `#tag` in a search text matches labels by prefix, and `Tab` completes it in the TUI's filter prompt.

**Architecture:** `queryWords`/`matchWords` in `internal/task/query.go` learn tags, so the CLI, MCP and TUI get them at once. The TUI's `prompt` gains an optional `complete` hook and a cycle state in a new `complete.go`; `filter.go` supplies the labels through a new `render.Matches`.

**Tech Stack:** Go, Bubble Tea v2, `charmbracelet/x/ansi`.

**Spec:** `docs/superpowers/specs/2026-12-28-filter-by-tag-design.md`

## Global Constraints

- No new dependency.
- `Query.Labels`, `--label` and the MCP argument `label` stay exact and keep case.
- Prompts without a `complete` hook behave as today: `Tab` does nothing in them.
- Tests call `t.Parallel()` unless they set env or swap a package-level seam.
- Commit messages end with `Co-Authored-By: Claude Code <noreply@anthropic.com>`.

## Review Focus

- A terminal that reports a bare Shift key sends it before `shift+tab`: the cycle goes on. Task 2, `TestTabCycles`.
- A label another client wrote with a space in it is never offered, since it would split into two words. Task 2, `TestTagOffers`.
- The cursor in the middle of a text: `Tab` replaces its own word and leaves the words after it. Task 2, `TestTabInTheMiddle`.
- A window too narrow for the list: the row never gets wider than the window, and the input stays. Task 2, `TestOffersFit`.
- The board reloads during a cycle and the labels change: the next `Tab` neither panics nor garbles the text. Task 2, `TestReloadDuringACycle`.

---

### Task 1: `#tag` matches labels (o1/5fe91dd)

**Files:**
- Modify: `internal/task/query.go` (`Query.Text` comment, `queryWord`, `queryWords`, `matchWords`)
- Modify: `internal/cli/search.go` (`Long`), `internal/mcpserver/read.go` (`Text` schema), `internal/tui/keys.go` (`/` help)
- Modify: `README.md` (the `tasker search` row, the `/` paragraph), `CHANGELOG.md` (Unreleased)
- Test: `internal/task/query_test.go`, `internal/cli/search_test.go`, `internal/tui/filter_test.go`

**Interfaces:**
- Produces: `Query{Text: "#pl auth"}` handles tags; no signature changes.

- [ ] **Step 1: Write the failing tests**

Add to the table of `TestQueryMatches` (qSub has labels `ui` and `todo/ui`, qGrand has `ui`):

```go
"tag":                        {Query{Text: "#ui"}, []string{qSub, qGrand}},
"tag by prefix":              {Query{Text: "#tod"}, []string{qSub}},
"tag ignores case":           {Query{Text: "#UI"}, []string{qSub, qGrand}},
"tag is no substring":        {Query{Text: "#i"}, nil},
"tag with a slash":           {Query{Text: "#todo/u"}, []string{qSub}},
"every tag is needed":        {Query{Text: "#ui #todo"}, []string{qSub}},
"tag and text in any order":  {Query{Text: "down #ui"}, []string{qGrand}},
"lone # is any label":        {Query{Text: "#"}, []string{qSub, qGrand}},
"tag does not look in texts": {Query{Text: "#sync"}, nil},
"tag sees no t: labels":      {Query{Text: "#t:"}, nil},
```

Add `TestHashInTextIsNoTag`: on a board with one task titled `Port C# to #go`, the texts `c#` and `go` match and `#go` does not.

Add to `TestSearchFilters`:

```go
{[]string{"#U"}, []string{"Sync the board", "Windows fails"}},
{[]string{"#ui", "down", "--all"}, []string{"Sync the board", "Write it down"}},
```

Add to `filter_test.go`:

```go
// tagSpecs is standardSpecs with labels: ae2 plan, af9 plan and ui,
// cj5 prepare, zz1 todo/ui, and past on ac3, which is done.
func tagSpecs() []taskSpec

func TestTagNarrows(t *testing.T) {
	t.Parallel()
	m := filterModel(t, board(t, tagSpecs()...))
	send(m, "/")
	typed(m, "#")
	wantRows(t, m, idAB1, idAE2, idAF9, idCJ5, idZZ1)
	typed(m, "pl")
	wantRows(t, m, idAB1, idAE2, idAF9)
	typed(m, " logout")
	wantRows(t, m, idAB1, idAE2, idAF9) // ae2 is now only af9's dimmed ancestor
	send(m, "enter")
	wantBadge(t, m, "[FILTER #pl logout]")
	if m.cursorLine().TaskID != idAF9 {
		t.Errorf("cursor on %+v", m.cursorLine())
	}
}
```

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/task ./internal/cli ./internal/tui -run 'TestQueryMatches|TestHashInText|TestSearchFilters|TestTagNarrows'`
Expected: FAIL in the tag cases; the rest of the tables pass.

- [ ] **Step 3: Implement tags in `query.go`**

`queryWord` gains `tag bool`; for a tag, `text` is what follows the `#`, lower-cased. `queryWords` sets it for a word starting with `#`, which then skips the alias/id lookup. `matchWords` tests a tag with `strings.HasPrefix(strings.ToLower(l), w.text)` over `t.Labels` only.

- [ ] **Step 4: Run the tests of Step 2 and see them pass**

- [ ] **Step 5: Update the texts**

- `Query.Text` comment: a word `#tag` must start one of the task's labels instead.
- `search --help`, after the sentence on words: `A word '#tag' finds the tasks with a label that starts with tag; quote it, since # starts a comment in the shell.`
- MCP `text`: append `; #tag is a label that starts with tag`.
- `/` in the key table: `filter by text or #label`.
- README: the `tasker search` row says `'#tag'` finds labels by prefix; the `/` paragraph says `#tag` narrows to labels starting with it, a lone `#` to labelled tasks, and that several words must all match.
- CHANGELOG, Unreleased: `- A word #tag in the TUI's filter, in tasker search and in the text of the MCP tool list_tasks finds the tasks with a label that starts with it, in any case; with other words, all must match. It used to be searched as plain text.` (code spans as in the other entries).

- [ ] **Step 6: Run the suite**

Run: `go vet ./... && go test ./...`
Expected: PASS. A key-window test that pins the `/` help or the window's width gets the new text.

- [ ] **Step 7: Commit**

`search: #tag matches labels by prefix (o1/5fe91dd)`

---

### Task 2: Tab completes the tag in `/` (o1/5fe91dd)

**Files:**
- Create: `internal/tui/complete.go`
- Modify: `internal/tui/prompt.go` (`prompt`, `promptKey`, `promptBar`), `internal/tui/filter.go` (`filterMatch`, `startFilter`), `internal/tui/model.go` (`rebuild`; the paste case), `internal/render/list.go` (`Matches`)
- Modify: `README.md`, `CHANGELOG.md`
- Test: `internal/tui/complete_test.go`, `internal/render/filter_test.go`

**Interfaces:**
- Consumes: `tagSpecs`, `filterModel`, `typed`, `wantRows`, `statusRow` from the package's tests.
- Produces:
  - `func Matches(b *task.Board, v Visibility) []*task.Task` in `render`: the tasks `Lines(b, v)` draws undimmed when `v.Match` is set; order unspecified.
  - `func (f filter) match(b *task.Board) func(*task.Task) bool`: text and view, without `kept`. `filterMatch` uses it and adds `kept`.
  - `func (m *Model) visibility(match func(*task.Task) bool) render.Visibility`: the value `rebuild` builds today, with `Match` as given.
  - In `complete.go`:

```go
// offer is what can stand in place of the runes [from, to) of a prompt's text.
type offer struct {
	from, to int
	names    []string
}

// cycle is a completion under way: names[at] stands at from.
type cycle struct {
	from  int
	names []string
	at    int
}

// tagAt is the tag the cursor at pos is in or right after: the runes after its
// "#". The cursor before the "#" is in no tag.
func tagAt(text []rune, pos int) (from, to int, ok bool)

// tagOffer is the completion hook of the filter prompt, under view.
func (m *Model) tagOffer(view filterView, text []rune, pos int) offer

// tab picks the next (dir 1) or previous (dir -1) name.
func (p *prompt) tab(dir int)

// offersView is the list as drawn in at most w cells, "" when there is none.
func (p *prompt) offersView(st render.Styles, w int) string
```

  - `prompt` gains `complete func(text []rune, pos int) offer` and `cycle *cycle`.

- [ ] **Step 1: Write the failing tests**

`render/filter_test.go`, `TestMatches`: with a `Match` accepting one open and one closed task, `Matches` returns only the open one; with `All` both; with the closed one in `Kept` both.

`complete_test.go`, all on `board(t, tagSpecs()...)` unless said otherwise:

```go
// TestTagAt: text, pos -> from, to, ok
// "#pl", 3 -> 1, 3, true       "#pl", 1 -> 1, 3, true      "#pl", 0 -> false
// "a #pl b", 4 -> 3, 5, true   "a #pl b", 5 -> 3, 5, true  "a #pl b", 6 -> false
// "a#b", 3 -> false            "", 0 -> false              "#", 1 -> 1, 1, true

// TestTagOffers: view, text with the cursor at its end -> names
// all  "#p"         -> plan prepare            (plan is on two tasks; past is closed)
// all  "#P"         -> plan prepare
// all  "#"          -> plan prepare todo/ui ui
// all  "logout #"   -> plan ui
// all  "#plan #"    -> ui                      (plan is spelled already)
// todo "#"          -> todo/ui
// all  "#zz", "p"   -> none
// after "A": "#p"   -> plan past prepare
// with "needs review" and "pair" on zz1: "#n" -> none, "#pa" -> pair

func TestTabCycles(t *testing.T) {
	// "/", "#p":        statusRow "[FILTER] #p   plan  prepare"
	// tab:              text "#plan",    rows ab1 ae2 af9
	// tab:              text "#prepare", rows cj5
	// tab:              text "#plan"     (wraps)
	// shift+tab:        text "#prepare"
	// a bare tea.KeyPressMsg{Code: tea.KeyLeftShift}, then shift+tab: text "#plan"
	// "x":              text "#planx", m.prompt.cycle == nil
	// anew, "#p", shift+tab: text "#prepare"
	// anew, "#plan" with a label "planning" on zz1, tab: text "#planning"
	// anew, "#prepare", tab: text "#prepare", rows cj5
	// anew, "#p", tab, enter: badge "[FILTER #plan]"; "#p", tab, esc: no filter
}

func TestTabDoesNothingElsewhere(t *testing.T) {
	// "/", "revo", tab: text "revo", m.detail unchanged; "#zz", tab: text "#zz"
	// in the labels prompt ("L"), tab changes nothing
}

func TestTabInTheMiddle(t *testing.T) {
	// "#p logout" with the cursor moved to after "#p" (home, right, right), tab:
	// text "#plan logout", m.prompt.line.pos == 5; tab again: text "#plan logout"
}

func TestPasteEndsTheCycle(t *testing.T) {
	// "#p", tab, paste " logout": text "#plan logout", cycle nil
}

func TestReloadDuringACycle(t *testing.T) {
	// boards: tagSpecs, then standardSpecs (no labels). "#p", tab, changedMsg, tab:
	// text "#prepare", rows none
}

func TestOffersFit(t *testing.T) {
	// "#p" at every width from 1 to 40, before and after two tabs: the status row's
	// ansi.StringWidth <= width
	// width 22, "#p": statusRow "[FILTER] #p   plan  p…"
	// width 28, "#p", tab, tab: the row contains reverseOn + "prepare" + reverseOff
	//   and "…" and not "plan"
}
```

- [ ] **Step 2: Run them and see them fail**

Run: `go test ./internal/render ./internal/tui -run 'TestMatches|TestTagAt|TestTagOffers|TestTab|TestPasteEnds|TestReloadDuring|TestOffersFit'`
Expected: FAIL to build, `Matches`, `tagAt` and `tagOffer` undefined.

- [ ] **Step 3: Extract `render.Matches`, `filter.match` and `Model.visibility`**

`Lines` keeps its output; the existing tests of both packages pass unchanged.

- [ ] **Step 4: Implement `tagAt` and `tagOffer`**

`tagOffer` counts, over `render.Matches(b, m.visibility(filter{text: rest, view: view}.match(b)))`, the labels with the typed prefix in any case; `rest` is the text without the whole tag. It leaves out what `task.ValidateLabel` refuses and what another tag of `rest` equals in any case. Sort by count descending, then by name.

- [ ] **Step 5: Implement `tab`, the keys and `startFilter`'s hook**

- With no cycle, `tab` asks `complete` and starts one at the first name (for `dir` -1 the last) that differs from the typed text; if none differs, at that one name. With no names it does nothing. With a cycle it steps `at`, wrapping, and replaces the name at `from`.
- It edits through `p.edit`, so `change` narrows the tree.
- `promptKey` handles `tab` and `shift+tab` when `p.complete != nil`; every other key sets `p.cycle = nil` first, as does a paste.

- [ ] **Step 6: Draw the list in `promptBar`**

The input is drawn as today; then, in the cells that are left, two spaces and `offersView`. It shows the cycle's names, else those of `complete` at the cursor. Names are joined with two spaces and dimmed with `st.Count`; the picked one is in `reverseOn`/`reverseOff`. While the picked name does not fit whole, drop names from the start and put `…` before the rest; then cut the end with `ansi.Truncate(…, "…")`. With fewer than 4 cells left draw nothing.

- [ ] **Step 7: Run the tests of Step 2 and see them pass**

- [ ] **Step 8: Update the texts**

- README, the `/` paragraph: `Tab` completes a `#tag` with the labels listed after the text, again for the next one, `shift+tab` for the previous.
- CHANGELOG: extend Task 1's entry: `In the TUI's filter Tab completes it, and the labels to choose from are listed beside the text.`

- [ ] **Step 9: Run the suite, and look at it**

Run: `go vet ./... && go test ./...`
Expected: PASS. Then run `go run ./cmd/tasker` on this board in a terminal and type `/#`, `Tab`, `Tab`, `esc`: the list is readable next to the input in colour.

- [ ] **Step 10: Commit**

`tui: Tab completes a #tag in the filter (o1/5fe91dd)`

- [ ] **Step 11: File the follow-up**

`go run ./cmd/tasker add u6 "Tab completes labels in the L prompt" -d "The prompt's complete hook (internal/tui/complete.go) serves only the filter. In L the words have no #, and every label is offered but those already typed."`
