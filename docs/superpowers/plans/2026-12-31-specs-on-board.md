# Specs and plans on the board Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Superpowers specs and plans are files on their tasks, not files in git, and this repository's 123 are moved.

**Architecture:** One new flag, `tasker attach --update`, makes attaching repeatable. The rest is text: the CLAUDE.md block, `model.md` and the three shipped skills. The last task runs the new migration on this repository.

**Tech Stack:** Go (cobra CLI, `internal/testrepo` for tests), Markdown skills checked by `skills/skills_test.go`.

**Spec:** docs/superpowers/specs/2026-12-31-specs-on-board-design.md

## Global Constraints

- The ticket holds the real spec or plan; a file in a checkout is a git-ignored working copy.
- No file leaves git or a checkout before its exact bytes are on a ticket.
- A stale working copy never replaces a newer file on the ticket.
- `tasker upgrade` does not change; it still reads `done/`.
- Run tasker as `go run ./cmd/tasker`, never the `tasker` on `PATH`. Never run `tasker done` or `tasker sync` (one exception for `done`, in Task 5).
- `tasker-block.md` has at most 30 lines and is copied byte for byte into this repository's CLAUDE.md. The two copies of `model.md` are identical.
- Skills link only inside their own folder. `setup-tasker/SKILL.md` must not contain `curl`, `wget`, `Invoke-WebRequest`, `releases/download`, `releases/latest` or `checksums.txt`.
- New tests call `t.Parallel()`.
- Every commit's subject ends with the `(alias/id)` of its task's heading, and its message with the `Co-Authored-By` line the session was given.
- `CHANGELOG.md` is written by `/prepare-release`, not here. The release with this work is 0.12.0 and follows the merge at once.

## Review Focus

- `--update` with content that `tasker cleanup` deleted from the ticket: the file is written anew, not reported as unchanged. (Task 1)
- `--update` of a file whose stored name differs from its own (`.env.example` is stored as `env.example`): a second run finds it, no duplicate. (Task 1)
- `--update` on a file renamed on the ticket: the old name is free, so the file is attached as a new one, and the renamed one stays. (Task 1)
- A second `/setup-tasker` run with ignored working copies in the folder: no question, no new task. (Tasks 3 and 4)
- An untracked spec on disk during migration: attached, never deleted. (Tasks 3 and 4)

---

### Task 1: `tasker attach --update` (x8/6c558e5)

**Files:**
- Modify: `internal/cli/attach.go`
- Modify: `README.md` (Files section, near line 433; command table, near line 720)
- Test: `internal/cli/attach_test.go`

**Interfaces:**
- Produces: `tasker attach <ref> <file> --update [--name <name>] [--original]`. Prints `file N attached`, `file N replaced` or `file N is already that`; exit 0 for all three.

- [ ] **Step 1: Write the failing tests** in `attach_test.go`, with the helpers there (`mustRun`, `refOf`, `writeFile`, `wantFiles`, `wantHeadline`, `wantRefused`, `boardSubjects`, `requireOneCommit`)

```go
func TestAttachUpdate(t *testing.T) {
	t.Parallel()

	dir, files := testrepo.New(t), t.TempDir()
	a := refOf(t, mustRun(t, dir, "new", "A"), "created")
	mustRun(t, dir, "attach", a, writeFile(t, []byte("log"), files, "other.log"))
	spec := writeFile(t, []byte("one"), files, "spec.md")

	wantHeadline(t, mustRun(t, dir, "attach", a, spec, "--update"), "Task "+a+" file 2 attached")

	before := boardSubjects(t, dir)
	if out := mustRun(t, dir, "attach", a, spec, "--update"); !strings.Contains(out, "file 2 is already that") {
		t.Errorf("the same content: %s", out)
	}
	if after := boardSubjects(t, dir); !slices.Equal(after, before) {
		t.Errorf("the same content wrote to the board: %q", after)
	}

	writeFile(t, []byte("two"), files, "spec.md")
	wantHeadline(t, mustRun(t, dir, "attach", a, spec, "--update"), "Task "+a+" file 2 replaced")
	requireOneCommit(t, dir, before, "tasker: attach "+headerRef(t, dir, a))
	wantFiles(t, dir, a, "1 other.log", "2 spec.md")

	mustRun(t, dir, "attach", a, spec, "--update", "--name", "other.log")
	wantFiles(t, dir, a, "1 other.log", "2 spec.md")
}
```

  Further tests:
  - `TestAttachUpdateStoredName`: `.env.example` attached twice with `--update` gives `1 env.example`; a JPEG `shot.jpg` whose stored name becomes `shot.png` attached twice gives one file. Make the JPEG with `image/jpeg` from the picture `pngBytes` draws, large enough to be stored as a PNG; assert the stored name first.
  - `TestAttachUpdateRefuses`: a task with two files `a.md` → refused with words `a.md`, `1, 2`, `--replace`, and nothing written; no file → `--update needs a file`; two files → `--update goes with one file`; with `--replace 1` → `--update and --replace do not go together`. Use `wantRefused`.
  - `TestAttachUpdateRenamed`: attach `a.md`, `files <ref> 1 --rename b.md`, attach `a.md --update` → `1 b.md`, `2 a.md`.
  - `TestAttachUpdateClosed`: after `done <ref>`, `--update` replaces the file and `view` still shows `[x]`.
  - `TestAttachUpdateCleaned`: attach `a.md`, `cleanup <hash> --yes`, `attach a.md --update` → `file 1 replaced`, and `files 1 --save` gives the content back.

- [ ] **Step 2: Run them to see them fail**

Run: `go test ./internal/cli -run 'TestAttachUpdate' -count=1`
Expected: FAIL, `unknown flag: --update`

- [ ] **Step 3: Implement in `attach.go`**

  Add `update bool` to `attachFlags` and the flag `--update`, "put the file in place of the task's file with the same name, or attach it when there is none". Refuse the wrong combinations in `runAttach` before the repository is opened, so the clipboard is never read. Resolve the name inside `attachRun`, on the board the write uses, and compare exactly with the prepared file's `Name` (already cleaned, with the image's ending):

```go
// updateRun puts p in place of the file of its name, or attaches it.
func updateRun(e *env, a *app.App, named *task.Task, p attachment.Prepared) (render.Summary, error)
```

  No match goes the way of an ordinary attach, one match to `replaceRun`. Several: `tasker: <ref> has several files named a.md: 1, 2; name one with --replace`. Add a sentence on `--update` to the command's `Long`.

- [ ] **Step 4: Run the tests**

Run: `go test ./internal/cli -count=1`
Expected: PASS

- [ ] **Step 5: README.** In the example block add `tasker attach d9 spec.md --update         # replace the file of that name, or attach it`; in the list below it, one bullet with the rules (stored name, same content changes nothing, several of the name refused, one file given by path, not with `--replace`); in the command table add `[--update]` and its meaning.

- [ ] **Step 6: Commit** `feat: tasker attach --update replaces the file of the same name`

### Task 2: The block, the model, `/prepare-plan` and `/finalize-plan` (d3/fcecbc0)

**Files:**
- Modify: `skills/setup-tasker/tasker-block.md`, `CLAUDE.md`
- Modify: `skills/prepare-plan/model.md`, `skills/finalize-plan/model.md`
- Modify: `skills/prepare-plan/SKILL.md`, `skills/finalize-plan/SKILL.md`
- Modify: `README.md` (the paragraph on both skills, near line 73)
- Test: `skills/skills_test.go`

**Interfaces:**
- Consumes: `tasker attach <ref> <file> --update` from Task 1.
- Produces: `model.md`'s section **Files**, which Task 3 agrees with.

- [ ] **Step 1: Write the failing test**

```go
// Specs and plans are files on their tasks: no skill commits them or moves
// them to done/, and all name the command that puts them there.
func TestSpecsLiveOnTheBoard(t *testing.T) {
	for _, f := range []string{"prepare-plan/SKILL.md", "prepare-plan/model.md", "finalize-plan/SKILL.md", "setup-tasker/tasker-block.md"} {
		text := read(t, f)
		if !strings.Contains(text, "--update") {
			t.Errorf("%s does not name tasker attach --update", f)
		}
		for _, bad := range []string{"git mv", "to done/", "into `done/`", "[done/]", "docs: link", "docs: move", "git add"} {
			if strings.Contains(text, bad) {
				t.Errorf("%s still says %q", f, bad)
			}
		}
	}
}
```

- [ ] **Step 2: Run it.** `go test ./skills -run TestSpecsLiveOnTheBoard -count=1` → FAIL

- [ ] **Step 3: The block.** Replace `tasker-block.md` with exactly this, and CLAUDE.md's block with the same bytes:

````markdown
<!-- tasker:begin -->
## Tasks (tasker)

This repository's tasks are on its board, `refs/tasker/data`: use the `tasker` CLI or MCP tools.

- Name a task as `alias/id`, the way `tasker view` prints it (`y1/527a4fb`). Aliases are
  reused; every command resolves `alias/id` by the id.
- A spec (`docs/superpowers/specs/<file>.md`) is a story; each of its plans
  (`docs/superpowers/plans/<file>.md`) is a subtask `plan: <slug>` under it, except that a
  plan implementing exactly one leaf subtask uses that subtask. Descriptions end with
  `Spec: <file>.md §<section>` or `Plan: <file>.md`, by file name only.
- The spec or plan is a file on that task; `docs/superpowers` is git-ignored and holds working
  copies: never commit them. Once the user approves one, and after every change, run
  `tasker attach <alias/id> <path> --update`. Before using one, take the task's copy:
  `tasker files <alias/id> <number> --save <folder>/`.
- Labels: `spec`, the design is settled and the story is ready to plan; `plan`, the task
  carries an implementation plan and is ready to execute; none, brainstorm it first.
- Follow-ups found while working go under the story they came from, unless this file's
  own rules say otherwise.
- Never run `tasker done`: the user marks tasks done after the merge.

When to update the board:

- After superpowers:writing-plans saves a plan, run `/prepare-plan` on it.
- End a commit's subject with its ticket, `(y1/527a4fb)`. When a plan task's commit lands,
  `tasker review` the tickets named in its heading.
- When a story's last open subtask goes to review, `tasker review` the story too, but only
  if all of its work is finished; tasker never does it for you. Otherwise leave it in progress.
- Before superpowers:finishing-a-development-branch, run `/finalize-plan`.
<!-- tasker:end -->
````

  In CLAUDE.md's own rules, replace "Do not copy the full spec text in; the file stays the source of truth." with "Do not copy the full spec text into a description; the file on the ticket is the source of truth."

- [ ] **Step 4: `model.md`, both copies.** Drop `[done/]` from the table and "so moving a file into `done/` changes no task" from **Citations**. Add a section **Files** that says:
  - the spec is a file on its story, the plan on its plan task; one file on one task. From another ticket, look at the nearest parent that has a file of that name;
  - several stories with one spec: one holds it, the others' lines name it, `Spec: <name>.md §S2 (on k2/1a2b3c4)`; in old descriptions without that, `tasker search --all <name>` lists the tasks that cite it, and one has the file;
  - put there with `tasker attach <alias/id> <path> --update`, on approval and after every change;
  - before reading or editing: `tasker files <alias/id>` for the number, then `--save docs/superpowers/specs/` (or `plans/`). When a local copy exists, save the ticket's to a temporary folder and compare. Same: go on. Different: edits made in this session are attached; otherwise the ticket's copy wins, saved with `--force`; unclear whose edits they are: ask the user;
  - never commit them, and never force them past the ignore rule; nothing moves when the work is finished, the task's status says it;
  - the files reach other machines with `tasker sync`, which the user runs. In a public repository they are then public.

- [ ] **Step 5: `/prepare-plan`.** Change:
  - step 1: get the spec from the story by the model's rule; if the story lacks it, attach it. The plan is the local file writing-plans just saved;
  - step 3: after the headings are final, attach the plan to the plan task with `--update`, also when no heading changed;
  - new in step 3: the plan's Global Constraints must say that every commit's subject ends with the `(alias/id)` of the ticket in its task's heading, or of the plan task when the heading has none; add the line when it is missing, before attaching;
  - step 7 (commit) goes; renumber. The report names the files attached, no commit sha, and ends with a line to run `tasker sync` to share the board;
  - in the frontmatter and intro, nothing speaks of commits.

- [ ] **Step 6: `/finalize-plan`.** Change:
  - frontmatter: "and fully implemented plans and specs … moving to done/" becomes that the spec and plan on the tickets need to be current;
  - step 2: find commits by ticket, with no range: for the plan task and each ticket of the plan, `git log --reverse --format='%h %s' --fixed-strings --grep '<id>'` over `HEAD`, keeping those whose subject has the id. Then list the commits of `<main branch>..HEAD` (on the main branch, `@{upstream}..HEAD`) whose subject names no ticket, each with the ticket it seems to belong to, and ask the user to confirm before they count;
  - steps 5 and 6 become one step, **Refresh the files**: compare the working copies of the spec and the plan with the tickets' by the model's rule, and attach what this session changed. No commit;
  - "Without a plan file": step numbers follow; there is no file to refresh;
  - report: "Files refreshed on their tickets" replaces moved files and files left in place; what is still open in the plan or spec is still said. Add the line to run `tasker sync`;
  - step 8 no longer waits for a commit; the common mistakes on moving files, full paths after a move, and committed moves go. Add: attaching a stale working copy over the ticket's newer one.

- [ ] **Step 7: README.** The paragraph on `/prepare-plan` and `/finalize-plan`: the first attaches the spec and plan to their tasks, the second checks that those are current; nothing moves to `done/`.

- [ ] **Step 8: Run** `go test ./skills -count=1` → PASS. Read both skills top to bottom once: step numbers they mention exist, and nothing contradicts `model.md`.

- [ ] **Step 9: Commit** `feat: skills keep specs and plans on their tickets`

### Task 3: `/setup-tasker` ignores the folder and migrates (k3/71da86c)

**Files:**
- Modify: `skills/setup-tasker/SKILL.md`
- Modify: `README.md` (the `/setup-tasker` paragraphs, near line 60, with its "needs tasker 0.6.0")
- Test: `skills/skills_test.go`

**Interfaces:**
- Consumes: `attach --update`; the placement rules of `model.md` (restated here, since a skill links only inside its folder).
- Produces: the section `### Superpowers specs and plans`, which Tasks 4 and 5 follow.

- [ ] **Step 1: Write the failing test**

```go
// setup-tasker takes specs and plans out of git only once their bytes are on
// the board, and only on a yes.
func TestSpecMigrationRules(t *testing.T) {
	skill := read(t, "setup-tasker/SKILL.md")
	for _, want := range []string{"### Superpowers specs and plans", "Move nothing without a yes",
		"byte for byte", "Never delete an untracked file", "git check-ignore", "git rm --cached",
		"--update", "below 0.12.0"} {
		if !strings.Contains(skill, want) {
			t.Errorf("setup-tasker/SKILL.md does not say %q", want)
		}
	}
	if strings.Contains(skill, "0.6.0") {
		t.Error("setup-tasker/SKILL.md still names 0.6.0 as the oldest tasker")
	}
}
```

- [ ] **Step 2: Run it.** `go test ./skills -run TestSpecMigrationRules -count=1` → FAIL

- [ ] **Step 3: Write the section** in step 2 "Old data", after `tasker upgrade` and before "Hand-written task lists". It says:
  - **Ignore.** `git check-ignore -q --no-index docs/superpowers/specs/x.md` succeeds → in place; else append `docs/superpowers/` to the root `.gitignore`, ending its last line first and keeping its line endings. Also without the folder, and also on a no below.
  - **Find.** Every `.md` file in `docs/superpowers/{specs,plans}` and their `done/`, tracked, untracked or ignored. One that git does not track and whose task holds the same bytes is in place. None left: say "in place", ask nothing.
  - **Match**, in this order: the task with the bare line `Spec: <name>.md` or `Plan: <name>.md`; of several, an open one before a closed one, then the oldest; only section citations: the story above the citing tasks, several by the same order; no citation: a story on the same topic, a plan with its spec; else one new story "early specs and plans". A file no task cites also gets its `Spec:`/`Plan:` line as the last line of that task's description, or the next `tasker upgrade` makes a second task for it. No other description changes.
  - **Ask.** Show the list file → task, uncertain matches marked, and the new lines and story. Say that the files leave git, and that `tasker sync` sends them to the remote, where a public repository shows them. Move nothing without a yes; the user may change matches.
  - **Attach** each with `tasker attach <alias/id> <path> --update`. First look at `tasker files <alias/id>`: a file of that name with other content is not attached but reported, as the ticket's may be newer. The file goes as it is on disk, uncommitted changes included.
  - **Check** each: save the ticket's file to a temporary folder outside the repository and compare it byte for byte. One that differs stays in git and is reported.
  - **Take out of git**, only what passed the check: tracked files under `done/` or on a closed task with `git rm -f` (the bytes on the ticket are those on disk); other tracked ones with `git rm --cached`, which leaves the working copy. Never delete an untracked file: name it in the report.
  - **After.** The user commits `.gitignore` and the removals. An "early specs and plans" story is finished: put its `tasker done` command under needs-you.
  - **On a no,** the old files stay in git and where they are; new ones go to the board all the same.

- [ ] **Step 4: Fit the rest of the skill.** Frontmatter description and "What it changes" name `.gitignore` and the files moved to the board. In step 1, 0.6.0 becomes 0.12.0 in both bullets ("Missing, mcp-tasker, or below 0.12.0"), and "Shell completion" loses its condition on 0.10.0, which is now always met. The bullet on superpowers files points to the new section. The report in step 6 lists committing `.gitignore` and the removals.

- [ ] **Step 5: README.** `/setup-tasker` moves specs and plans onto their tasks on a yes and ignores the folder; it needs tasker 0.12.0.

- [ ] **Step 6: Run** `go test ./skills -count=1` → PASS

- [ ] **Step 7: Commit** `feat: setup-tasker moves superpowers specs and plans onto the board`

### Task 4: Try the skills on a throwaway repository (o6/93ccb7c)

**Files:**
- Modify: whichever skill the trial shows to be unclear.

- [ ] **Step 1: Build the trial.** `go build` tasker into a temporary folder. Make a git repository there with one commit holding: `specs/2026-01-01-a-design.md` with an open story citing it; `plans/2026-01-01-a.md`, cited by an open plan task; `specs/done/2026-01-02-b-design.md` cited by a closed story; `specs/done/2026-01-03-c-design.md` cited by nothing. Add `specs/2026-01-04-d-design.md` untracked. Keep a copy of all five aside.

- [ ] **Step 2: Migrate.** Follow this checkout's `setup-tasker/SKILL.md`, steps 2 and 4 only, as written, with that binary; the trial's answer to its question is yes. Never run it on the real repository here. Expected:
  - `a` and its plan on their open tasks, gone from `git ls-files`, still on disk;
  - `b` on its closed story, still closed, and gone from disk;
  - `c` on a story that now cites it, gone from disk;
  - `d` on the story `tasker upgrade` made, still on disk;
  - each saved copy equals the one kept aside (`cmp`);
  - `git status --short` shows only `.gitignore`, `CLAUDE.md` and the removals.

- [ ] **Step 3: Run the same steps again.** Expected: no question, `tasker list --all` and `git status --short` unchanged.

- [ ] **Step 4: Prepare and finalize.** In the trial, follow `prepare-plan/SKILL.md` for plan `a`; make one commit naming its ticket and one naming none; change the plan's working copy; follow `finalize-plan/SKILL.md` up to its report, without step "Hand over the branch". Expected: one file per name on each task, the plan on the ticket equal to the changed copy, the nameless commit asked about, nothing committed by the skills. Then put other content on the ticket, leave the working copy stale, and check that the model's rule keeps the ticket's.

- [ ] **Step 5: Fix what was unclear,** repeat the failing step, run `go test ./skills -count=1`, commit `fix: skills for specs on the board, after a trial`. Nothing to fix: no commit, and say so.

### Task 5: Move this repository's specs and plans (q2/b152733)

**Files:**
- Modify: `.gitignore`
- Delete from git: `docs/superpowers/**`

Run this in the main session, not a subagent: it needs the user's yes. The board is shared by all worktrees, so attaching shows everywhere at once.

- [ ] **Step 1: Copy** `docs/superpowers` to the scratchpad and write down its number of files: 123 old ones, this spec and this plan.

- [ ] **Step 2: Match** by the section `### Superpowers specs and plans` of this checkout's `setup-tasker/SKILL.md`. Read every task of `list --all`, those shown by id alone too: 120 of the 123 are cited. The three that are not: `2026-12-01-board-backfill-design.md`, `2026-12-01-board-backfill.md`, `2026-12-04-board-storage-adapter.md`.

- [ ] **Step 3: Ask the user** with the whole list, uncertain matches first. If the "early specs and plans" story is needed, say that the yes also covers closing it with `tasker done`. Wait for the answer.

- [ ] **Step 4: Attach and check.** `attach --update` each, then save each from its ticket to the scratchpad and `cmp` it with the copy of step 1. Expected: 125 equal, 0 different, and no task changed its status.

- [ ] **Step 5: Take out of git.** Add `docs/superpowers/` to `.gitignore`; then as the section says. The three specs outside `done/`, this spec and this plan stay on disk unless their task is closed. Expected: `git ls-files docs/superpowers` prints nothing.

- [ ] **Step 6: Run** `go vet ./... && go test ./... -count=1` → PASS (no test reads `docs/superpowers`), and `go run ./cmd/tasker upgrade` → no new story or plan task.

- [ ] **Step 7: Commit** `docs: specs and plans move from git to the board`

- [ ] **Step 8:** finish with the skills of this checkout (`skills/finalize-plan/SKILL.md`), not the installed ones, which would look for `done/`. Remind the user that the files are on this machine only until `tasker sync`, that a branch editing one of them gets a conflict, to be settled by attaching its version, and that release 0.12.0 follows the merge.
