package app

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/greendwin/tasker/internal/superpowers"
	"github.com/greendwin/tasker/internal/task"
)

// SuperpowersResult is what ImportSuperpowers did, read off the board
// after its writes.
type SuperpowersResult struct {
	Found    bool         // docs/superpowers/specs or plans exists
	Stories  []*task.Task // stories created, in file-name order
	Plans    []*task.Task // plan tasks created, in file-name order
	Labelled []*task.Task // existing tasks that gained spec or plan (created ones not listed)
	FromDone []string     // plan file names whose story was made from a done/ spec
	NoSpec   []string     // plan file names with no usable spec; their story came from the plan heading
	Cited    int          // unfinished specs and plans already cited, left alone
	Skipped  []string     // unfinished file names a citation cannot carry, sorted
}

// ImportSuperpowers imports root's unfinished, uncited superpowers specs
// and plans and labels open tasks that cite files. Call it inside Command:
// its writes are meant to be one commit.
//
// A file is cited when any readable task, open or closed, has a Spec: or
// Plan: line naming a path with its base name. An uncited spec becomes a
// root story; an uncited plan becomes a "plan: <slug>" task under the story
// that holds its spec, which is created when no open task cites the spec. Then
// every open task with a Spec: line that is a root or has subtasks gets the
// spec label, and every open task with a Plan: line the plan label. Stubs
// are never read or written; no file is changed. A file whose name a
// citation cannot carry (whitespace, anything unprintable) is skipped and
// listed in Skipped.
func (a *App) ImportSuperpowers(root string) (SuperpowersResult, error) {
	docs, err := superpowers.Read(root)
	if err != nil || !docs.Found {
		return SuperpowersResult{}, err
	}
	res := SuperpowersResult{Found: true}

	citedSpecs, citedPlans := map[string]bool{}, map[string]bool{}
	for _, t := range a.readableTasks() {
		specs, plans := superpowers.Citations(t.Description)
		for _, s := range specs {
			citedSpecs[s] = true
		}
		for _, p := range plans {
			citedPlans[p] = true
		}
	}

	created := map[string]bool{}
	var storyIDs, planIDs []string
	homes := map[string]string{} // spec name → id of a story created for it
	newStory := func(d superpowers.Doc) (string, error) {
		c, err := a.Create(superpowers.StoryTitle(d), "", "Spec: "+d.Name, "")
		if err != nil {
			return "", err
		}
		created[c.Task.ID] = true
		storyIDs = append(storyIDs, c.Task.ID)
		homes[d.Name] = c.Task.ID
		return c.Task.ID, nil
	}

	for _, d := range append(slices.Clone(docs.Specs), docs.Plans...) {
		if !d.Done && !superpowers.Citable(d.Name) {
			res.Skipped = append(res.Skipped, d.Name)
		}
	}
	slices.Sort(res.Skipped)

	for _, d := range docs.Specs {
		if d.Done || !superpowers.Citable(d.Name) {
			continue
		}
		if citedSpecs[d.Name] {
			res.Cited++
			continue
		}
		if _, err := newStory(d); err != nil {
			return res, err
		}
	}

	for _, d := range docs.Plans {
		if d.Done || !superpowers.Citable(d.Name) {
			continue
		}
		if citedPlans[d.Name] {
			res.Cited++
			continue
		}
		home := homes[d.Spec]
		if home == "" && d.Spec != "" {
			home = a.specHome(d.Spec)
		}
		if home == "" {
			if spec, ok := findDoc(docs.Specs, d.Spec); ok && superpowers.Citable(spec.Name) {
				// No open task holds the spec: it is in done/, or
				// only closed tasks cite it.
				if home, err = newStory(spec); err != nil {
					return res, err
				}
				if spec.Done {
					res.FromDone = append(res.FromDone, d.Name)
				}
			} else {
				c, err := a.Create(superpowers.PlanStoryTitle(d), "", "", "")
				if err != nil {
					return res, err
				}
				created[c.Task.ID] = true
				storyIDs = append(storyIDs, c.Task.ID)
				home = c.Task.ID
				res.NoSpec = append(res.NoSpec, d.Name)
			}
		}
		c, err := a.Create(superpowers.PlanTitle(d), home, "Plan: "+d.Name, "")
		if err != nil {
			return res, err
		}
		created[c.Task.ID] = true
		planIDs = append(planIDs, c.Task.ID)
	}

	var labelled []string
	for _, t := range a.readableTasks() {
		if t.Status.Closed() {
			continue
		}
		specs, plans := superpowers.Citations(t.Description)
		var add []string
		if len(specs) > 0 && (t.ParentID == "" || len(a.board.Children[t.ID]) > 0) && !slices.Contains(t.Labels, "spec") {
			add = append(add, "spec")
		}
		if len(plans) > 0 && !slices.Contains(t.Labels, "plan") {
			add = append(add, "plan")
		}
		if len(add) == 0 {
			continue
		}
		if _, err := a.SetLabels(t.ID, add, nil); err != nil {
			return res, err
		}
		if !created[t.ID] {
			labelled = append(labelled, t.ID)
		}
	}

	res.Stories = tasksByID(a.board, storyIDs)
	res.Plans = tasksByID(a.board, planIDs)
	res.Labelled = tasksByID(a.board, labelled)
	return res, nil
}

// readableTasks is every task on the board but stubs, in tree order.
func (a *App) readableTasks() []*task.Task {
	var out []*task.Task
	for _, r := range a.board.Roots {
		for _, t := range append([]*task.Task{r}, a.board.Descendants(r.ID)...) {
			if t.Unreadable == nil {
				out = append(out, t)
			}
		}
	}
	return out
}

// specHome is the id of the task a plan of spec goes under: an open
// story-shaped task (a root, or one with subtasks) citing it, else the
// topmost readable ancestor of an open task citing it; "" when no open task
// cites it. Closed tasks are never homes: a plan task under one would pull
// it back to in-progress.
func (a *App) specHome(spec string) string {
	var story, top string
	for _, t := range a.readableTasks() {
		if t.Status.Closed() {
			continue
		}
		specs, _ := superpowers.Citations(t.Description)
		if !slices.Contains(specs, spec) {
			continue
		}
		if story == "" && (t.ParentID == "" || len(a.board.Children[t.ID]) > 0) {
			story = t.ID
		}
		if top == "" {
			top = t.ID
			if chain := a.board.PullChain(t.ID); len(chain) > 0 {
				top = chain[len(chain)-1].ID
			}
		}
	}
	if story != "" {
		return story
	}
	return top
}

func findDoc(docs []superpowers.Doc, name string) (superpowers.Doc, bool) {
	for _, d := range docs {
		if d.Name == name {
			return d, true
		}
	}
	return superpowers.Doc{}, false
}

func tasksByID(b *task.Board, ids []string) []*task.Task {
	var out []*task.Task
	for _, id := range ids {
		if t := b.Tasks[id]; t != nil {
			out = append(out, t)
		}
	}
	return out
}

// RepoRoot is the top directory of the work tree containing dir
// (git rev-parse --show-toplevel), with the OS's separators.
func RepoRoot(dir string) (string, error) {
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return filepath.FromSlash(strings.TrimSpace(string(out))), nil
}
