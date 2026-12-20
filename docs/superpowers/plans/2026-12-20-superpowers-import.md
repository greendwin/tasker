# Superpowers Import Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `tasker upgrade` brings unfinished superpowers specs and plans that no task cites onto the board, and labels open tasks that cite files. A second run changes nothing.

**Architecture:** A new package, `internal/superpowers`, reads `docs/superpowers/` into plain values and parses `Spec:` / `Plan:` citations. It does no board access. `app.ImportSuperpowers` decides what to create and label and writes it through `Create` and `SetLabels`. The CLI runs that inside one `a.Command`, so the step is one board commit. `runUpgrade` becomes two steps: git-bug (unchanged), then superpowers.

**Tech Stack:** Go standard library (`os`, `path/filepath`, `regexp`, `strings`), cobra.

**Spec:** docs/superpowers/specs/2026-12-19-setup-tasker-design.md (§Slice 3 — Superpowers import; decisions in §Left to the builder)

## Global Constraints

- Only `docs/superpowers/specs/*.md` and `docs/superpowers/plans/*.md` count as unfinished. Files in `done/` are never imported, though a plan's spec may be found there (rule 3 below).
- No file is moved, edited or deleted.
- A file is cited when any task, open or closed, has a `Spec:` or `Plan:` line whose path has the same **base name**. Any directory part and any `§…` or `(…)` after the `.md` are ignored.
- New story: title from the spec's first `# ` heading, with a trailing ` — design` / ` – design` / ` - design` (any case) removed. The description is `Spec: <file>.md`. No category. Pending.
- New plan task: title `plan: <slug>`, where the slug is the file name minus a leading `YYYY-MM-DD-` and `.md`. The description is `Plan: <file>.md`. Pending, under the story that cites the spec its `**Spec:**` line names.
- A plan whose spec is in `done/` gets a story created from that done spec. A plan whose spec file is missing, or that has no `**Spec:**` line, gets a story titled from the plan heading minus ` Implementation Plan` (any case), with an empty description and no label.
- Labels, on open readable tasks only, and only when `docs/superpowers/specs` or `plans` exists: a task with a `Spec:` line that is a root task **or** has subtasks gets `spec`. A task with any `Plan:` line gets `plan`.
- The superpowers step asks nothing, runs whether or not there were git-bug tickets, and is one board commit. Stubs (tasks written by a newer tasker) are never read for citations or written.
- Run the suite with `go test ./...`.

## Review Focus

1. A second `tasker upgrade` right after one that imported: no task created, no label added, no board commit.
2. A spec cited only by a closed story, with the file still in `specs/`: not re-imported.
3. A plan whose spec is cited only by a leaf ticket (`Spec: x.md §Slice 2`): the plan task goes under that ticket's root story. No duplicate story is created.
4. A heading with Markdown or an odd dash (`# Foo – Design`, `#  Foo`), or no heading at all: the title is still a valid single printable line (`checkTitle` would otherwise refuse the whole step).
5. Windows-style citations (`Spec: docs\superpowers\specs\x.md`): matched by base name, the same as `/`.

---

### Task 1: `internal/superpowers` reads specs, plans and citations (e6/47dc511)

**Files:**
- Create: `internal/superpowers/superpowers.go`
- Test: `internal/superpowers/superpowers_test.go`

**Interfaces:**
- Produces:

```go
package superpowers

// Doc is one spec or plan file.
type Doc struct {
	Name    string // base file name, e.g. "2026-12-19-release-ci.md"
	Heading string // text of the first "# " line, trimmed; "" when none
	Done    bool   // the file is under done/
	Spec    string // plans only: base name the **Spec:** line names; "" when none
}

// Docs is what Read found. Found is false when neither
// docs/superpowers/specs nor docs/superpowers/plans exists.
type Docs struct {
	Found        bool
	Specs, Plans []Doc // each sorted by Name; unfinished and done together
}

// Read reads <root>/docs/superpowers/{specs,plans}[/done]/*.md.
// A missing directory is not an error.
func Read(root string) (Docs, error)

// Citations returns the base names that description's "Spec:" and "Plan:"
// lines cite, in order of appearance, without duplicates.
func Citations(description string) (specs, plans []string)

// Slug is name without a leading "YYYY-MM-DD-" and the ".md" suffix.
func Slug(name string) string

// StoryTitle is a spec's story title; PlanTitle a plan task's title;
// PlanStoryTitle the title of a story made from a plan alone.
func StoryTitle(d Doc) string     // Heading minus " — design" (any dash, any case); Slug(d.Name) when that is empty
func PlanTitle(d Doc) string      // "plan: " + Slug(d.Name)
func PlanStoryTitle(d Doc) string // Heading minus " Implementation Plan" (any case); Slug(d.Name) when empty
```

- [ ] **Step 1: Write the failing tests** (table tests, temp directories made with `t.TempDir()` and `os.WriteFile`)

```go
func TestCitations(t *testing.T) {
	// "Spec: 2026-12-19-x-design.md §Slice 2"                       → specs [2026-12-19-x-design.md]
	// "Spec: docs/superpowers/specs/2026-11-27-a.md §Migration"      → specs [2026-11-27-a.md]
	// `Spec: docs\superpowers\specs\b.md`                            → specs [b.md]
	// "Plan: p.md §Task 3"                                           → plans [p.md]
	// "**Spec:** docs/superpowers/specs/s.md (§Slice 1 — Release CI)" → specs [s.md]
	// "Inputs: 2026-12-04-c.md §Sync" (not at line start)            → nothing
	// two Spec: lines naming the same file                           → once
	// "Spec: notes" (no .md)                                         → nothing
}

func TestRead(t *testing.T) {
	// layout: specs/a-design.md ("# A — design"), specs/done/old.md,
	//         plans/2026-12-20-p.md ("# P Implementation Plan\n\n**Spec:** docs/superpowers/specs/a-design.md (§1)"),
	//         plans/done/q.md, specs/notes.txt (ignored)
	// want Found, Specs [{a-design.md,"A — design",false,""},{old.md,…,true,""}],
	//      Plans [{2026-12-20-p.md,"P Implementation Plan",false,"a-design.md"},{q.md,…,true,…}]
}

func TestReadWithoutSuperpowersIsNotFound(t *testing.T) // empty root → Docs{Found:false}, nil

func TestTitles(t *testing.T) {
	// StoryTitle: "Pre-release CI wave — design" → "Pre-release CI wave"; "Foo – Design" → "Foo";
	//             "Foo - design" → "Foo"; "Sync round 2" → unchanged; "" with Name "2026-12-04-board-design.md" → "board-design"
	// PlanTitle: "2026-12-19-release-ci.md" → "plan: release-ci"; "notes.md" → "plan: notes"
	// PlanStoryTitle: "Release CI Implementation Plan" → "Release CI"; "Foo plan implementation" → unchanged
}
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/superpowers -v`
Expected: FAIL. The package doesn't exist yet.

- [ ] **Step 3: Implement `superpowers.go`**

A citation line is a line that, after trimming spaces, starts with `Spec:`, `Plan:`, `**Spec:**` or `**Plan:**`. Its value is the text up to and including the first `.md`, and the base name is what follows the last `/` or `\`. `Read` uses `Citations` on each plan's text to fill `Doc.Spec` (the first spec it cites). The heading is the first line whose text starts with `# `, with the marker and surrounding spaces trimmed. Package doc: what it reads, and that it never writes.

- [ ] **Step 4: Run them**

Run: `go test ./internal/superpowers -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/superpowers
git commit -m "superpowers: read specs, plans and their citations (e6/47dc511)"
```

### Task 2: `app.ImportSuperpowers` creates and labels (e6/47dc511)

**Files:**
- Create: `internal/app/superpowers.go`
- Test: `internal/app/superpowers_test.go`

**Interfaces:**
- Consumes: Task 1's `superpowers.Read`, `Citations`, `StoryTitle`, `PlanTitle`, `PlanStoryTitle`. The existing `a.Create(title, parentRef, description, cat)` and `a.SetLabels(ref, add, remove)`.
- Produces:

```go
// SuperpowersResult is what ImportSuperpowers did, read off the board
// after its writes.
type SuperpowersResult struct {
	Found     bool         // docs/superpowers/specs or plans exists
	Stories   []*task.Task // stories created, in file-name order
	Plans     []*task.Task // plan tasks created, in file-name order
	Labelled  []*task.Task // existing tasks that gained spec or plan (created ones not listed)
	FromDone  []string     // plan file names whose story was made from a done/ spec
	NoSpec    []string     // plan file names with no usable spec; their story came from the plan heading
	Cited     int          // unfinished specs and plans already cited, left alone
}

// ImportSuperpowers imports root's unfinished, uncited superpowers specs
// and plans and labels open tasks that cite files. Call it inside Command:
// its writes are meant to be one commit.
func (a *App) ImportSuperpowers(root string) (SuperpowersResult, error)

// RepoRoot is the top directory of the work tree containing dir
// (git rev-parse --show-toplevel), with the OS's separators.
func RepoRoot(dir string) (string, error)
```

- [ ] **Step 1: Write the failing tests** (seed files with `os.WriteFile` under the `testrepo.New(t)` directory, use `withApp`/`mustCreate`/`boardOf` from `status_test.go`, and run the import inside `a.Command` so the commit count can be checked):

```go
func TestImportSuperpowersCreatesStoriesAndPlanTasks(t *testing.T) {
	// files: specs/2026-12-20-a-design.md "# A — design"; plans/2026-12-20-a.md with **Spec:** …/2026-12-20-a-design.md
	// want: one root story "A", desc "Spec: 2026-12-20-a-design.md", labels [spec], no Cat, pending
	//       one child "plan: a", desc "Plan: 2026-12-20-a.md", labels [plan], pending
	//       exactly one board commit for the Command
}

func TestImportSuperpowersTwiceChangesNothing(t *testing.T)            // second run: no Stories/Plans/Labelled, board tip unchanged
func TestImportSuperpowersSkipsDoneFiles(t *testing.T)                 // specs/done/x.md and plans/done/y.md → nothing created
func TestImportSuperpowersMatchesCitationsByBaseName(t *testing.T)    // a closed story with "Spec: docs/superpowers/specs/a-design.md §M" → a-design.md not imported; Cited == 1
func TestImportSuperpowersPutsAPlanUnderTheCitingStory(t *testing.T)   // existing story S "Spec: a-design.md" → plan task created under S; no new story
func TestImportSuperpowersPlanUnderALeafCitationGoesToItsRootStory(t *testing.T) // spec cited only by leaf L ("Spec: a-design.md §2") under root R → plan under R
func TestImportSuperpowersPlanWithADoneSpec(t *testing.T)              // spec only in specs/done/ → story made from it (title, Spec:, #spec); FromDone lists the plan
func TestImportSuperpowersPlanWithNoSpec(t *testing.T)                 // no **Spec:** line → story "P" from "# P Implementation Plan", empty desc, no label; NoSpec lists the plan
func TestImportSuperpowersLabelsOpenCitingTasks(t *testing.T) {
	// open root R "Spec: a.md §M" → spec; open nested story N with a subtask, "Spec: b.md" → spec;
	// open leaf L "Spec: a.md §2" → nothing; open task "Plan: p.md §Task 1" → plan;
	// closed root with "Spec: c.md" → nothing. Labelled == [R, N, the plan-citing task]
}
func TestImportSuperpowersWithoutSuperpowersDoesNothing(t *testing.T)  // Found false, no writes, labels untouched even on citing tasks
func TestImportSuperpowersNeverReadsOrWritesAStub(t *testing.T)        // stubFixture: P made newer; files cite nothing; the stub's folder byte for byte unchanged
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/app -run ImportSuperpowers -v`
Expected: FAIL. `ImportSuperpowers` is undefined.

- [ ] **Step 3: Implement `ImportSuperpowers` and `RepoRoot`**

Order of work, which the tests above pin:
1. `superpowers.Read(root)`. When not found, return `SuperpowersResult{}`.
2. Walk every readable task on the board, open or closed, skipping stubs. Collect cited spec and plan names from `superpowers.Citations`. Map each spec name to the story that holds it: prefer an open story-shaped citing task (root, or with subtasks), then any story-shaped one, then the root ancestor of any citing task.
3. For each unfinished spec not cited: `Create(StoryTitle, "", "Spec: "+name, "")` and record it as the story for that name.
4. For each unfinished plan not cited: find the story for `doc.Spec`. When there is none and the spec is a done Doc, create a story from it (step 3's form) and add the plan to `FromDone`. Otherwise create `Create(PlanStoryTitle(plan), "", "", "")` and add it to `NoSpec`. Then `Create(PlanTitle, storyID, "Plan: "+name, "")`.
5. Label pass over open readable tasks (created ones included): add `spec` / `plan` per the Global Constraints rule using `SetLabels`. Report in `Labelled` only those not created in steps 3–4.
6. Return everything re-read by id off the final board.

`RepoRoot` runs `git rev-parse --show-toplevel` in `dir` with `exec.Command` and returns `filepath.FromSlash` of the trimmed output.

- [ ] **Step 4: Run them**

Run: `go test ./internal/app -run ImportSuperpowers -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add internal/app/superpowers.go internal/app/superpowers_test.go
git commit -m "app: import uncited superpowers specs and plans, label citing tasks (e6/47dc511)"
```

### Task 3: `tasker upgrade` runs the superpowers step and reports it (e6/47dc511)

**Files:**
- Modify: `internal/cli/upgrade.go` (`runUpgrade`, `newUpgradeCmd`'s `Short`/`Long`)
- Test: `internal/cli/upgrade_test.go`
- Modify: `README.md` (`### Importing git-bug tickets` becomes `### tasker upgrade`, with a new paragraph; the command-table row for `tasker upgrade`)

**Interfaces:**
- Consumes: Task 2's `app.RepoRoot`, `a.ImportSuperpowers`, `SuperpowersResult`.
- Produces: `func runSuperpowers(e *env) error` in `internal/cli/upgrade.go`.

- [ ] **Step 1: Write the failing tests** in `internal/cli/upgrade_test.go` (use `run`/`mustRun` and write files under `testrepo.New(t)`):

```go
// The superpowers step runs with no git-bug tickets and reports what it made.
func TestUpgradeImportsSuperpowersFiles(t *testing.T) {
	// files: specs/2026-12-20-a-design.md, plans/2026-12-20-a.md citing it
	// out := mustRun(t, dir, "upgrade")   // no tickets: no prompt
	// want out contains "No git-bug tickets to import."
	// want out contains "Superpowers: created 1 story and 1 plan task."
	// want a line "  new story " + <story alias/id> + " A"  and "  new plan task " + <plan alias/id> + " plan: a under " + <story alias/id>
	// want out contains "File the new stories in a category: tasker move <ref> --cat <category>"
	// want boardSubjects(t, dir)[0] == "tasker: upgrade superpowers"
}

func TestUpgradeSuperpowersSecondRunSaysAlreadyOnTheBoard(t *testing.T) // second run: "Superpowers: nothing to import (2 files already on the board)." and no new commit
func TestUpgradeWithoutSuperpowersSaysSo(t *testing.T)                  // no docs/: "No superpowers specs or plans."
func TestUpgradeSuperpowersRunsAfterADeclinedGitBugPrompt(t *testing.T) // tickets present, prompt answered "n": "Nothing imported." then the superpowers lines still print
func TestUpgradeReportsLabelledAndUnlinkedPlans(t *testing.T)            // a labelled existing task prints "  labelled " + ref + " #spec"; FromDone/NoSpec print "Plans whose spec is in done/: …" / "Plans with no spec file: …"
```

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/cli -run 'TestUpgrade.*Superpowers|TestUpgradeWithoutSuperpowers|TestUpgradeReportsLabelled' -v`
Expected: FAIL

- [ ] **Step 3: Implement**

- `runUpgrade`: the existing body becomes the git-bug step and no longer ends the run. Its early `return nil`s (no tickets, "Nothing imported.") fall through to `runSuperpowers(e)`. An error from the git-bug step returns without running the superpowers step, and so does the non-terminal refusal.
- `runSuperpowers`: `root, err := app.RepoRoot(e.dir)`, then `e.open()`, then `e.command(a, fn)`. `fn` calls `a.ImportSuperpowers(root)` and returns `render.Summary{Verb: "upgrade", Words: []string{"superpowers"}, Also: []render.SummaryGroup{{Label: "created", …}, {Label: "labelled", …}}}` when anything was written, and `render.Summary{}` otherwise. Print the report after the command. Exact lines:

```
No superpowers specs or plans.
Superpowers: nothing to import (<N> files already on the board).
Superpowers: created <count(stories,"story","stories")> and <count(plans,"plan task")>[, labelled <count(labelled,"task")>].
  new story <ref> <title>
  new plan task <ref> <title> under <story ref>
  labelled <ref> #spec|#plan
Plans whose spec is in done/: <names, comma-separated>
Plans with no spec file: <names>
File the new stories in a category: tasker move <ref> --cat <category>
```

  `<ref>` is `render.Ref`. Print a line only when it applies. When only labels changed, the "created" sentence reads "Superpowers: labelled <n> tasks."
- `newUpgradeCmd`: `Short` becomes "Import git-bug tickets and superpowers files onto the board". `Long` gains a paragraph: unfinished `docs/superpowers` specs and plans no task cites become stories and plan tasks, open citing tasks get `spec`/`plan`, files are never changed, and `done/` is skipped.

- [ ] **Step 4: README**

Rename `### Importing git-bug tickets` to `### tasker upgrade`, and fix the anchor in the command table row (`(#tasker-upgrade)`). Keep the git-bug text as its first part. Add a paragraph that states the Global Constraints rules in user terms: which files, citation by file name, titles, where plan tasks go, labels, no category, nothing changed on a second run. Then a sentence that the import is the second step of every `tasker upgrade` and asks nothing. The table row becomes "import git-bug tickets and superpowers specs and plans onto the board".

- [ ] **Step 5: Run the suite**

Run: `go test ./...`
Expected: PASS

- [ ] **Step 6: Acceptance run on this repository**

Run: `go run ./cmd/tasker upgrade --copy --color never`
Expected: "No git-bug tickets to import." (or the git-bug result), then either "Superpowers: nothing to import (…)" or "Superpowers: labelled <n> tasks." with only `labelled` lines. **No `new story` or `new plan task` line.** One appearing means the citation match is wrong: fix it before committing. Then `go run ./cmd/tasker list --color never` shows no new stories.

- [ ] **Step 7: Commit**

```bash
git add internal/cli/upgrade.go internal/cli/upgrade_test.go README.md
git commit -m "upgrade: import uncited superpowers specs and plans as a second step (e6/47dc511)"
```
