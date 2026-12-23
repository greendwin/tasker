package app_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// writeDoc writes text to dir/docs/superpowers/<rel>.
func writeDoc(t *testing.T, dir, rel, text string) {
	t.Helper()
	p := filepath.Join(dir, "docs", "superpowers", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func boardCommits(t *testing.T, dir string) int {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-list", "--count", "refs/tasker/data").Output()
	if err != nil {
		t.Fatalf("rev-list: %v", err)
	}
	n := 0
	for _, c := range strings.TrimSpace(string(out)) {
		n = n*10 + int(c-'0')
	}
	return n
}

// importSuperpowers runs ImportSuperpowers inside one Command, the way
// tasker upgrade does, and returns its result.
func importSuperpowers(t *testing.T, dir string) app.SuperpowersResult {
	t.Helper()
	var res app.SuperpowersResult
	withApp(t, dir, func(a *app.App) {
		_, err := a.Command(func() (render.Summary, error) {
			var err error
			res, err = a.ImportSuperpowers(dir)
			if err != nil || len(res.Stories)+len(res.Plans)+len(res.Labelled) == 0 {
				return render.Summary{}, err
			}
			return render.Summary{Verb: "upgrade", Words: []string{"superpowers"}}, nil
		})
		if err != nil {
			t.Fatalf("ImportSuperpowers: %v", err)
		}
	})
	return res
}

func createDesc(t *testing.T, a *app.App, title, parent, desc string) string {
	t.Helper()
	c, err := a.Create(title, parent, desc, "")
	if err != nil {
		t.Fatalf("Create(%q): %v", title, err)
	}
	return c.Task.ID
}

const specA = "2026-12-20-a-design.md"

func seedSpecAndPlan(t *testing.T, dir string) {
	t.Helper()
	writeDoc(t, dir, "specs/"+specA, "# A — design\n\nText.\n")
	writeDoc(t, dir, "plans/2026-12-20-a.md", "# A Implementation Plan\n\n**Spec:** docs/superpowers/specs/"+specA+" (§1)\n")
}

func TestImportSuperpowersCreatesStoriesAndPlanTasks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedSpecAndPlan(t, dir)
	withApp(t, dir, func(a *app.App) { mustCreate(t, a, "Unrelated", "") })
	before := boardCommits(t, dir)

	res := importSuperpowers(t, dir)

	if len(res.Stories) != 1 || len(res.Plans) != 1 {
		t.Fatalf("Stories %v, Plans %v; want one of each", res.Stories, res.Plans)
	}
	b := boardOf(t, dir)
	s, p := b.Tasks[res.Stories[0].ID], b.Tasks[res.Plans[0].ID]
	if s.Title != "A" || s.Description != "Spec: "+specA || !slices.Equal(s.Labels, []string{"spec"}) ||
		s.Cat != "" || s.ParentID != "" || s.Status != task.StatusPending {
		t.Errorf("story = %+v", s)
	}
	if p.Title != "plan: a" || p.Description != "Plan: 2026-12-20-a.md" || !slices.Equal(p.Labels, []string{"plan"}) ||
		p.ParentID != s.ID || p.Status != task.StatusPending {
		t.Errorf("plan task = %+v", p)
	}
	if n := boardCommits(t, dir) - before; n != 1 {
		t.Errorf("%d board commits, want 1", n)
	}
	if len(res.Labelled) != 0 {
		t.Errorf("Labelled = %v, want the created tasks left out", res.Labelled)
	}
}

func TestImportSuperpowersTwiceChangesNothing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedSpecAndPlan(t, dir)
	importSuperpowers(t, dir)
	tip := boardTip(t, dir)

	res := importSuperpowers(t, dir)

	if len(res.Stories)+len(res.Plans)+len(res.Labelled) != 0 {
		t.Errorf("second run = %+v, want nothing", res)
	}
	if res.Cited != 2 {
		t.Errorf("Cited = %d, want 2", res.Cited)
	}
	if got := boardTip(t, dir); got != tip {
		t.Errorf("board moved on a second run")
	}
}

func TestImportSuperpowersSkipsDoneFiles(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	writeDoc(t, dir, "specs/done/x.md", "# X — design\n")
	writeDoc(t, dir, "plans/done/y.md", "# Y Implementation Plan\n")

	res := importSuperpowers(t, dir)

	if !res.Found || len(res.Stories)+len(res.Plans) != 0 {
		t.Errorf("result = %+v, want found and nothing created", res)
	}
}

func TestImportSuperpowersMatchesCitationsByBaseName(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	writeDoc(t, dir, "specs/"+specA, "# A — design\n")
	withApp(t, dir, func(a *app.App) {
		s := createDesc(t, a, "Old story", "", "Summary.\n\nSpec: docs/superpowers/specs/"+specA+" §Migration")
		if _, err := a.SetStatuses([]string{s}, task.StatusDone, false); err != nil {
			t.Fatal(err)
		}
	})

	res := importSuperpowers(t, dir)

	if len(res.Stories) != 0 || res.Cited != 1 {
		t.Errorf("Stories %v, Cited %d; want none and 1", res.Stories, res.Cited)
	}
}

func TestImportSuperpowersPutsAPlanUnderTheCitingStory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedSpecAndPlan(t, dir)
	var s string
	withApp(t, dir, func(a *app.App) { s = createDesc(t, a, "Story", "", "Spec: "+specA) })

	res := importSuperpowers(t, dir)

	if len(res.Stories) != 0 || len(res.Plans) != 1 || res.Plans[0].ParentID != s {
		t.Errorf("Stories %v, Plans %+v; want the plan under %s", res.Stories, res.Plans, s)
	}
}

func TestImportSuperpowersPlanUnderALeafCitationGoesToItsRootStory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedSpecAndPlan(t, dir)
	var r string
	withApp(t, dir, func(a *app.App) {
		r = mustCreate(t, a, "Root", "")
		createDesc(t, a, "Leaf", r, "Spec: "+specA+" §2")
	})

	res := importSuperpowers(t, dir)

	if len(res.Stories) != 0 || len(res.Plans) != 1 || res.Plans[0].ParentID != r {
		t.Errorf("Stories %v, Plans %+v; want the plan under the root %s", res.Stories, res.Plans, r)
	}
}

func TestImportSuperpowersPlanWithADoneSpec(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	writeDoc(t, dir, "specs/done/"+specA, "# A — design\n")
	writeDoc(t, dir, "plans/2026-12-20-a.md", "# A Implementation Plan\n\n**Spec:** docs/superpowers/specs/"+specA+"\n")

	res := importSuperpowers(t, dir)

	if len(res.Stories) != 1 || len(res.Plans) != 1 {
		t.Fatalf("Stories %v, Plans %v; want one of each", res.Stories, res.Plans)
	}
	s := boardOf(t, dir).Tasks[res.Stories[0].ID]
	if s.Title != "A" || s.Description != "Spec: "+specA || !slices.Equal(s.Labels, []string{"spec"}) {
		t.Errorf("story = %+v", s)
	}
	if res.Plans[0].ParentID != s.ID || !slices.Equal(res.FromDone, []string{"2026-12-20-a.md"}) {
		t.Errorf("Plans %+v, FromDone %v", res.Plans, res.FromDone)
	}
}

func TestImportSuperpowersPlanWithNoSpec(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	writeDoc(t, dir, "plans/2026-12-20-p.md", "# P Implementation Plan\n\nNo spec.\n")

	res := importSuperpowers(t, dir)

	if len(res.Stories) != 1 || len(res.Plans) != 1 {
		t.Fatalf("Stories %v, Plans %v; want one of each", res.Stories, res.Plans)
	}
	s := boardOf(t, dir).Tasks[res.Stories[0].ID]
	if s.Title != "P" || s.Description != "" || len(s.Labels) != 0 {
		t.Errorf("story = %+v", s)
	}
	if res.Plans[0].ParentID != s.ID || !slices.Equal(res.NoSpec, []string{"2026-12-20-p.md"}) {
		t.Errorf("Plans %+v, NoSpec %v", res.Plans, res.NoSpec)
	}
}

func TestImportSuperpowersLabelsOpenCitingTasks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	writeDoc(t, dir, "specs/a.md", "# A\n")
	writeDoc(t, dir, "specs/b.md", "# B\n")
	writeDoc(t, dir, "specs/c.md", "# C\n")
	writeDoc(t, dir, "plans/p.md", "# P\n\n**Spec:** a.md\n")
	var r, n, l, pl, closed string
	withApp(t, dir, func(a *app.App) {
		r = createDesc(t, a, "R", "", "Spec: a.md §M")
		holder := mustCreate(t, a, "Holder", "")
		n = createDesc(t, a, "N", holder, "Spec: b.md")
		mustCreate(t, a, "N child", n)
		l = createDesc(t, a, "L", r, "Spec: a.md §2")
		pl = createDesc(t, a, "Plan task", r, "Plan: p.md")
		closed = createDesc(t, a, "Closed", "", "Spec: c.md")
		if _, err := a.SetStatuses([]string{closed}, task.StatusDone, false); err != nil {
			t.Fatal(err)
		}
	})

	res := importSuperpowers(t, dir)

	b := boardOf(t, dir)
	want := map[string][]string{r: {"spec"}, n: {"spec"}, l: nil, pl: {"plan"}, closed: nil}
	for id, labels := range want {
		if got := b.Tasks[id].Labels; !slices.Equal(got, labels) {
			t.Errorf("%s labels = %v, want %v", b.Tasks[id].Title, got, labels)
		}
	}
	got := idsOf(res.Labelled)
	slices.Sort(got)
	wantIDs := []string{r, n, pl}
	slices.Sort(wantIDs)
	if !slices.Equal(got, wantIDs) {
		t.Errorf("Labelled = %v, want %v", got, wantIDs)
	}
	if len(res.Stories)+len(res.Plans) != 0 {
		t.Errorf("created %v %v, want nothing: every file is cited", res.Stories, res.Plans)
	}
}

func TestImportSuperpowersWithoutSuperpowersDoesNothing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	var r string
	withApp(t, dir, func(a *app.App) { r = createDesc(t, a, "R", "", "Spec: a.md") })
	tip := boardTip(t, dir)

	res := importSuperpowers(t, dir)

	if res.Found || len(res.Labelled) != 0 {
		t.Errorf("result = %+v, want not found", res)
	}
	if len(boardOf(t, dir).Tasks[r].Labels) != 0 || boardTip(t, dir) != tip {
		t.Errorf("the board changed without docs/superpowers")
	}
}

func TestImportSuperpowersNeverReadsOrWritesAStub(t *testing.T) {
	t.Parallel()

	dir, p, _, _ := stubFixture(t)
	writeDoc(t, dir, "specs/s.md", "# S\n")
	before := testrepo.BoardFolder(t, dir, p)

	res := importSuperpowers(t, dir)

	if len(res.Stories) != 1 {
		t.Errorf("Stories = %v, want the uncited spec imported", res.Stories)
	}
	if testrepo.BoardFolder(t, dir, p) != before {
		t.Errorf("the stub's folder changed")
	}
}

func TestRepoRootIsTheWorkTreeTop(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := app.RepoRoot(sub)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(dir)
	if g, _ := filepath.EvalSymlinks(got); g != want {
		t.Errorf("RepoRoot = %q, want %q", got, dir)
	}
}

// A plan whose spec is cited only by a closed story gets a story of its own
// made from the spec: the import never reopens finished work (final review).
func TestImportSuperpowersPlanOfASpecCitedOnlyByAClosedStory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedSpecAndPlan(t, dir)
	var closed string
	withApp(t, dir, func(a *app.App) {
		closed = createDesc(t, a, "Old", "", "Spec: "+specA)
		if _, err := a.SetStatuses([]string{closed}, task.StatusDone, false); err != nil {
			t.Fatal(err)
		}
	})

	res := importSuperpowers(t, dir)

	b := boardOf(t, dir)
	if got := b.Tasks[closed].Status; got != task.StatusDone {
		t.Errorf("the closed story = %v, want it left done", got)
	}
	if len(res.Stories) != 1 || len(res.Plans) != 1 || res.Plans[0].ParentID != res.Stories[0].ID {
		t.Fatalf("Stories %v, Plans %+v; want a new story holding the plan", res.Stories, res.Plans)
	}
	if s := b.Tasks[res.Stories[0].ID]; s.Title != "A" || s.Description != "Spec: "+specA {
		t.Errorf("story = %+v", s)
	}
}

// A file whose name a citation cannot carry is skipped and listed, on every
// run, and nothing is written for it (z0/c1969d8, n2/df3b1b9).
func TestImportSuperpowersSkipsUncitableFileNames(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	writeDoc(t, dir, "specs/my spec.md", "# Mine\n")
	writeDoc(t, dir, "plans/2026-12-20-p​.md", "# P\n")
	writeDoc(t, dir, "plans/2026-12-20-q.md", "# Q\n\n**Spec:** done.md\n")
	writeDoc(t, dir, "specs/done/d one.md", "# D\n")

	res := importSuperpowers(t, dir)

	want := []string{"2026-12-20-p​.md", "my spec.md"}
	if !slices.Equal(res.Skipped, want) {
		t.Errorf("Skipped = %q, want %q", res.Skipped, want)
	}
	if len(res.Stories) != 1 || len(res.Plans) != 1 {
		t.Fatalf("Stories %v, Plans %v; want only q imported", res.Stories, res.Plans)
	}
	tip := boardTip(t, dir)
	again := importSuperpowers(t, dir)
	if !slices.Equal(again.Skipped, want) || boardTip(t, dir) != tip {
		t.Errorf("second run: Skipped %q, board moved %v", again.Skipped, boardTip(t, dir) != tip)
	}
}
