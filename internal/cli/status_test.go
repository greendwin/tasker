package cli_test

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// Finishing the last open subtask leaves the task above it and the story above
// that where they were: a parent closes only when it is closed itself. Only the
// subtask is written, so only it is marked.
func TestDoneLastSubtaskPrintsNoParentChange(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, second := seedCommandTree(t, dir)

	mustRun(t, dir, "done", first)
	out := mustRun(t, dir, "done", second)

	if line, _, _ := strings.Cut(out, "\n"); line != "Task "+second+" finished" {
		t.Errorf("first line = %q, want the headline", line)
	}
	if n := strings.Count(out, "<<<"); n != 1 {
		t.Errorf("output carries %d highlights, want 1 — only the subtask:\n%s", n, out)
	}
	for _, title := range []string{"Implement JWT tokens", "Build authentication"} {
		if strings.Contains(rowOf(t, out, title), "<<<") {
			t.Errorf("the row for %q is marked, but it was not written:\n%s", title, out)
		}
	}

	b := boardOf(t, dir)
	for _, ref := range []string{first, second} {
		if got := resolveTask(t, b, ref).Status; got != task.StatusDone {
			t.Errorf("task %s = %v, want done", ref, got)
		}
	}
	for _, ref := range []string{story, parent} {
		if got := resolveTask(t, b, ref).Status; got != task.StatusPending {
			t.Errorf("task %s = %v, want pending", ref, got)
		}
	}
}

// Naming a parent and its child finishes both, whichever comes first.
func TestDoneParentAndChildInAnyOrder(t *testing.T) {
	t.Parallel()

	for _, parentFirst := range []bool{true, false} {
		dir := testrepo.New(t)
		p := refOf(t, mustRun(t, dir, "new", "P"), "created")
		c := refOf(t, mustRun(t, dir, "add", p, "C"), "added")

		args := []string{"done", p, c}
		if !parentFirst {
			args = []string{"done", c, p}
		}
		out, errOut, code := run(t, dir, args...)
		if code != 0 {
			t.Fatalf("%v: exit %d, stderr %q", args, code, errOut)
		}
		treeOnly(t, out, 2)
		b := boardOf(t, dir)
		for _, r := range []string{p, c} {
			if got := resolveTask(t, b, r).Status; got != task.StatusDone {
				t.Errorf("%v: %s is %v, want done", args, r, got)
			}
		}
	}
}

// Cancelling a story throws away everything under it, so it is refused until
// it is asked for twice. The refusal names the work in the way and writes
// nothing.
func TestCancelWithOpenDescendantsNeedsForce(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, second := seedCommandTree(t, dir)

	out, errOut, code := run(t, dir, "cancel", story)
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if out != "" {
		t.Errorf("stdout = %q, want empty: nothing was written", out)
	}
	for _, want := range []string{
		"Task " + story + " has unfinished subtasks",
		"Cancel its unfinished subtasks first, or use --force",
		"Unfinished subtasks:",
		"Implement JWT tokens", "RS256 signing", "Key rotation",
	} {
		if !strings.Contains(errOut, want) {
			t.Errorf("the refusal does not mention %q:\n%s", want, errOut)
		}
	}
	if strings.Contains(errOut, "<<<") {
		t.Errorf("the refusal marks a row, but no task was affected:\n%s", errOut)
	}
	b := boardOf(t, dir)
	for _, ref := range []string{story, parent, first, second} {
		if got := resolveTask(t, b, ref).Status; got != task.StatusPending {
			t.Errorf("task %s = %v after the refusal, want it untouched at pending", ref, got)
		}
	}

	out = mustRun(t, dir, "cancel", story, "--force")
	if line, _, _ := strings.Cut(out, "\n"); line != "Task "+story+" cancelled" {
		t.Errorf("first line = %q, want the headline", line)
	}
	b = boardOf(t, dir)
	for _, ref := range []string{story, parent, first, second} {
		if got := resolveTask(t, b, ref).Status; got != task.StatusCancelled {
			t.Errorf("task %s = %v, want cancelled", ref, got)
		}
	}
}

// Finishing has the same gate, and its own wording: open subtasks are to be
// finished, not cancelled.
func TestDoneWithOpenDescendantsNeedsForce(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, second := seedCommandTree(t, dir)

	out, errOut, code := run(t, dir, "done", story)
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if out != "" {
		t.Errorf("stdout = %q, want empty: nothing was written", out)
	}
	for _, want := range []string{
		"Task " + story + " has unfinished subtasks",
		"Finish its unfinished subtasks first, or use --force",
	} {
		if !strings.Contains(errOut, want) {
			t.Errorf("the refusal does not mention %q:\n%s", want, errOut)
		}
	}

	mustRun(t, dir, "done", story, "--force")
	b := boardOf(t, dir)
	for _, ref := range []string{story, parent, first, second} {
		if got := resolveTask(t, b, ref).Status; got != task.StatusDone {
			t.Errorf("task %s = %v, want done", ref, got)
		}
	}
}

// treeOnly checks that a command on several tasks printed its tree, n rows of
// it marked, and nothing above it.
func treeOnly(t *testing.T, out string, n int) {
	t.Helper()
	if strings.Contains(out, "Task ") || strings.HasPrefix(out, "\n") || strings.Contains(out, "\n\n") {
		t.Errorf("want one tree and no headline or blank line:\n%s", out)
	}
	if got := strings.Count(out, "<<<"); got != n {
		t.Errorf("%d rows marked, want %d:\n%s", got, n, out)
	}
}

// Among several tasks only the ones the tree cannot speak for keep a line.
func TestStatusOfSeveralNamesOnlyTheExceptions(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	was := refOf(t, mustRun(t, dir, "new", "Was"), "created")
	now := refOf(t, mustRun(t, dir, "new", "Now"), "created")
	mustRun(t, dir, "done", was)

	out := mustRun(t, dir, "done", was, now)
	if !strings.HasPrefix(out, "Task "+was+" was already finished\n\n") || strings.Count(out, "Task ") != 1 {
		t.Errorf("want a line for %s only, then the tree:\n%s", was, out)
	}
	out = mustRun(t, dir, "start", was, now)
	for _, r := range []string{was, now} {
		if !strings.Contains(out, "Task "+r+" restarted\n") {
			t.Errorf("%s was reopened without a word:\n%s", r, out)
		}
	}
	// The same task twice is one task, and keeps its line.
	out = mustRun(t, dir, "done", now, now)
	if !strings.HasPrefix(out, "Task "+now+" finished\n\n") {
		t.Errorf("a single task lost its headline:\n%s", out)
	}
}

func TestStatusAcceptsSeveralRefs(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	one := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	two := refOf(t, mustRun(t, dir, "new", "Ship the installer"), "created")

	out := mustRun(t, dir, "start", one, two)

	treeOnly(t, out, 2)

	b := boardOf(t, dir)
	for _, ref := range []string{one, two} {
		if got := resolveTask(t, b, ref).Status; got != task.StatusInProgress {
			t.Errorf("task %s = %v, want in-progress", ref, got)
		}
	}
}

// Every named ref is checked before the first write, so a refusal over the
// second one cannot leave the first already changed.
func TestARefusalOverOneRefWritesNothingForTheOthers(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	plain := refOf(t, mustRun(t, dir, "new", "Ship the installer"), "created")
	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	mustRun(t, dir, "add", story, "Implement JWT tokens")

	_, errOut, code := run(t, dir, "done", plain, story)
	if code != 1 {
		t.Fatalf("exit %d, want 1\n%s", code, errOut)
	}
	if got := resolveTask(t, boardOf(t, dir), plain).Status; got != task.StatusPending {
		t.Errorf("the first task = %v, want it untouched at pending: the run was refused", got)
	}
}

// The action words are the user-facing half of this command set: each verb has
// one for the change it made and one for finding the task already there.
func TestActionWordsForEveryVerb(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ref := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")

	steps := []struct {
		args   []string
		action string
	}{
		{[]string{"start"}, "started"},
		{[]string{"start"}, "was already started"},
		{[]string{"review"}, "marked for review"},
		{[]string{"review"}, "was already in review"},
		{[]string{"done"}, "finished"},
		{[]string{"done"}, "was already finished"},
		{[]string{"start"}, "restarted"},
		{[]string{"cancel"}, "cancelled"},
		{[]string{"cancel"}, "was already cancelled"},
		{[]string{"reset"}, "reset to pending"},
		{[]string{"reset"}, "was already pending"},
	}

	for _, s := range steps {
		out := mustRun(t, dir, append(s.args, ref)...)
		want := "Task " + ref + " " + s.action
		if line, _, _ := strings.Cut(out, "\n"); line != want {
			t.Errorf("tasker %s: first line = %q, want %q", s.args[0], line, want)
		}
	}
}

// A task already in the asked-for status is reported, but it is not marked:
// "<<<" means this command changed that row. The tree is still printed, so the
// reader sees where the task sits.
func TestAlreadyInThatStateIsReportedWithoutAMark(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ref := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	mustRun(t, dir, "start", ref)

	out := mustRun(t, dir, "start", ref)

	if strings.Contains(out, "<<<") {
		t.Errorf("output marks a row, but nothing changed:\n%s", out)
	}
	if !strings.Contains(out, "Build authentication") {
		t.Errorf("output does not show the task in its tree:\n%s", out)
	}
}

// With every task closed, list has no rows to draw and prints its notice.
// Nothing could close a task when listText was first pinned; now `done` can, so
// the case is worth asserting through the command itself.
func TestListShowsTheEmptyNoticeWhenEveryTaskIsClosed(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ref := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	mustRun(t, dir, "done", ref)

	if got := mustRun(t, dir, "list"); got != "No tasks to show.\n" {
		t.Errorf("list = %q, want the empty notice", got)
	}
}

// A run whose first write fails changed nothing, so there is no tree to draw:
// printing one anyway put a lone blank line on stdout, which reads as output
// where there is none. The refusal belongs on stderr and nowhere else.
func TestAFailedStatusWritePrintsNothingToStdout(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")

	// A write has to be made to fail against a real repository, and the
	// repository itself is the only part of this that can be made to fail:
	// reading needs the objects that are already there, writing needs to add
	// one, so a read-only object store separates the two exactly.
	if runtime.GOOS == "windows" {
		t.Skip("a read-only directory does not stop a write on Windows")
	}
	objects := filepath.Join(dir, ".git", "objects")
	if err := os.Chmod(objects, 0o555); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(objects, 0o755) })

	out, errOut, code := run(t, dir, "done", story)
	if code != 1 {
		t.Fatalf("exit %d, want 1\n%s%s", code, out, errOut)
	}
	if out != "" {
		t.Errorf("stdout = %q, want nothing at all", out)
	}
	if errOut == "" {
		t.Errorf("stderr is empty, want the failure reported")
	}
}

// Once all 260 two-character aliases are held, a new task takes one back from
// the oldest closed task. Closing a task is what this slice finally makes
// possible, so this is the first run that can reach reclamation end to end.
func TestNewReclaimsAnAliasFromAClosedTask(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	a, err := app.OpenWithRand(dir, rand.New(rand.NewSource(1)))
	if err != nil {
		t.Fatalf("OpenWithRand: %v", err)
	}

	// One command scope for the whole seed: one board commit rather than 260.
	var closedID, closedAlias, closedTitle string
	if _, err := a.Command(func() (render.Summary, error) {
		for i := range task.AliasSpace2 {
			title := fmt.Sprintf("Story %d", i)
			c, err := a.Create(title, "", "", "")
			if err != nil {
				return render.Summary{}, fmt.Errorf("Create(%q): %w", title, err)
			}
			if c.ReclaimedFrom != nil {
				return render.Summary{}, fmt.Errorf("Create(%q) reclaimed an alias while the space still had room", title)
			}
			if i == 0 {
				closedID, closedAlias, closedTitle = c.Task.ID, c.Task.Alias, title
			}
		}
		return render.Summary{Verb: "new"}, nil
	}); err != nil {
		t.Fatalf("seeding the stories: %v", err)
	}
	if _, err := a.SetStatuses([]string{closedID}, task.StatusDone, false); err != nil {
		t.Fatalf("SetStatus: %v", err)
	}
	if err := a.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	out := mustRun(t, dir, "new", "The story after the last alias")

	if got := refOf(t, out, "created"); got != closedAlias {
		t.Errorf("the new story took alias %q, want %q from the closed task", got, closedAlias)
	}
	want := fmt.Sprintf("%s reclaimed from %s (%s)", closedAlias, closedID[:7], closedTitle)
	if !strings.Contains(out, want) {
		t.Errorf("output does not carry the reclaim notice %q:\n%s", want, out)
	}
	if got := boardOf(t, dir).Tasks[closedID].Alias; got != "" {
		t.Errorf("the closed task still holds alias %q, want it given up", got)
	}
}

// seedCommandTree builds the story > task > two subtasks tree the cascade rules
// are written about, through the commands, and returns their refs.
func seedCommandTree(t *testing.T, dir string) (story, parent, first, second string) {
	t.Helper()

	story = refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	parent = refOf(t, mustRun(t, dir, "add", story, "Implement JWT tokens"), "added")
	first = refOf(t, mustRun(t, dir, "add", parent, "RS256 signing"), "added")
	second = refOf(t, mustRun(t, dir, "add", parent, "Key rotation"), "added")
	return story, parent, first, second
}

// rowOf returns the one line of out that carries title, failing the test when
// there is not exactly one.
func rowOf(t *testing.T, out, title string) string {
	t.Helper()

	var found []string
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, title) {
			found = append(found, line)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%q appears on %d lines, want 1:\n%s", title, len(found), out)
	}
	return found[0]
}

// p7: reset is the verb; reopen still works but is not listed.
func TestResetIsTheVerbAndReopenStillWorks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ref := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")

	for _, verb := range []string{"reset", "reopen"} {
		mustRun(t, dir, "start", ref)
		out := mustRun(t, dir, verb, ref)
		if line, _, _ := strings.Cut(out, "\n"); line != "Task "+ref+" reset to pending" {
			t.Errorf("tasker %s: first line = %q", verb, line)
		}
	}
	help := mustRun(t, dir, "--help")
	if !strings.Contains(help, "\n  reset ") || strings.Contains(help, "\n  reopen ") {
		t.Errorf("help should list reset and not reopen:\n%s", help)
	}
}

func TestResetForceResetsSubtasks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "S"), "created")
	c := refOf(t, mustRun(t, dir, "add", s, "C"), "added")
	mustRun(t, dir, "done", c)
	mustRun(t, dir, "reset", "--force", s)
	if got := resolveTask(t, boardOf(t, dir), c).Status; got != task.StatusPending {
		t.Errorf("subtask is %v, want pending", got)
	}
}

// o8: done --rev finishes every task awaiting review.
func TestDoneRevFinishesEveryTaskInReview(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "S"), "created")
	a := refOf(t, mustRun(t, dir, "add", s, "A"), "added")
	b := refOf(t, mustRun(t, dir, "add", s, "B"), "added")
	c := refOf(t, mustRun(t, dir, "add", s, "C"), "added")
	mustRun(t, dir, "review", a, b)
	mustRun(t, dir, "start", c)

	out := mustRun(t, dir, "done", "--rev")

	treeOnly(t, out, 2)
	bd := boardOf(t, dir)
	if got := resolveTask(t, bd, c).Status; got != task.StatusInProgress {
		t.Errorf("C is %v, want in progress", got)
	}
	for _, r := range []string{a, b} {
		if got := resolveTask(t, bd, r).Status; got != task.StatusDone {
			t.Errorf("%s is %v, want done", r, got)
		}
	}
}

func TestDoneRevWithRefsFinishesBoth(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "S"), "created")
	a := refOf(t, mustRun(t, dir, "add", s, "A"), "added")
	b := refOf(t, mustRun(t, dir, "add", s, "B"), "added")
	c := refOf(t, mustRun(t, dir, "add", s, "C"), "added")
	mustRun(t, dir, "review", a)

	out := mustRun(t, dir, "done", "--rev", b, a)

	treeOnly(t, out, 2)
	if got := resolveTask(t, boardOf(t, dir), c).Status; got != task.StatusPending {
		t.Errorf("C is %v, want pending", got)
	}
}

// Review Focus 1.
func TestDoneRevWithNothingInReview(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "S"), "created")

	out, errOut, code := run(t, dir, "done", "--rev")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if out != "No tasks awaiting review.\n" {
		t.Errorf("stdout = %q", out)
	}
	if got := resolveTask(t, boardOf(t, dir), s).Status; got != task.StatusPending {
		t.Errorf("S is %v, want pending", got)
	}
}

func TestDoneWithoutRefsOrRevFails(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	if _, _, code := run(t, dir, "done"); code == 0 {
		t.Error("done with no refs succeeded")
	}
}

// A story that is in review is finished by done --rev together with its tasks:
// the story, a task and a subtask all overlap, and each is drawn once.
func TestDoneRevClosesAStoryInReviewWithItsTasks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "S"), "created")
	a := refOf(t, mustRun(t, dir, "add", s, "A"), "added")
	b := refOf(t, mustRun(t, dir, "add", a, "B"), "added")
	mustRun(t, dir, "review", b)
	setInReview(t, dir, s, a)

	out := mustRun(t, dir, "done", "--rev", s)

	bd := boardOf(t, dir)
	for _, r := range []string{s, a, b} {
		if got := resolveTask(t, bd, r).Status; got != task.StatusDone {
			t.Errorf("%s is %v, want done", r, got)
		}
	}
	treeOnly(t, out, 3)
}

// setInReview marks tasks in review the way older data left them, whatever
// the state of the work beneath them.
func setInReview(t *testing.T, dir string, refs ...string) {
	t.Helper()
	bd := boardOf(t, dir)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range refs {
		if err := r.SetLabels(resolveTask(t, bd, ref).ID, []string{task.StatusPrefix + "in-review"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
}

// One open subtask outside review keeps the story open.
func TestDoneRevLeavesAStoryWithAnOpenSubtaskOpen(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "S"), "created")
	a := refOf(t, mustRun(t, dir, "add", s, "A"), "added")
	mustRun(t, dir, "add", s, "B")
	mustRun(t, dir, "review", a)

	mustRun(t, dir, "done", "--rev")
	bd := boardOf(t, dir)
	if got := resolveTask(t, bd, a).Status; got != task.StatusDone {
		t.Errorf("A is %v, want done", got)
	}
	if got := resolveTask(t, bd, s).Status; got.Closed() {
		t.Errorf("S is %v, want open", got)
	}
}

// p4: review on a parent refuses the run, and --force reviews the parent
// together with its open subtasks.
func TestReviewForceOnAParent(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "S"), "created")
	a := refOf(t, mustRun(t, dir, "add", s, "A"), "added")

	_, errOut, code := run(t, dir, "review", s)
	if code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if want := "Review its open subtasks first, or use --force"; !strings.Contains(errOut, want) {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
	if got := resolveTask(t, boardOf(t, dir), a).Status; got != task.StatusPending {
		t.Errorf("A is %v, want pending", got)
	}

	mustRun(t, dir, "review", "--force", s)
	bd := boardOf(t, dir)
	for _, r := range []string{s, a} {
		if got := resolveTask(t, bd, r).Status; got != task.StatusInReview {
			t.Errorf("%s is %v, want in review", r, got)
		}
	}
}

// p5: a forced reset of a pending task whose subtasks it reset says so.
func TestResetForceOnAPendingTaskStillSaysSubtasksReset(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "S"), "created")
	a := refOf(t, mustRun(t, dir, "add", s, "A"), "added")
	mustRun(t, dir, "add", s, "B")
	mustRun(t, dir, "done", a)

	out := mustRun(t, dir, "reset", "--force", s)
	if line, _, _ := strings.Cut(out, "\n"); line != "Task "+s+" subtasks reset to pending" {
		t.Errorf("first line = %q", line)
	}
}

// d6: with --rev, <ref> is optional, and done's usage line says so.
func TestDoneUsageShowsRefsOptional(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	if help := mustRun(t, dir, "done", "--help"); !strings.Contains(help, "done [<ref>...] [--rev]") {
		t.Errorf("done --help:\n%s", help)
	}
	if help := mustRun(t, dir, "review", "--help"); !strings.Contains(help, "review <ref>...") {
		t.Errorf("review --help:\n%s", help)
	}
}

// Review Focus 5: a story left in review by older data, over leaves in
// review, is finished by done --rev with them.
func TestDoneRevFinishesARawStoryInReview(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	g := refOf(t, mustRun(t, dir, "new", "G"), "created")
	s := refOf(t, mustRun(t, dir, "add", g, "S"), "added")
	a := refOf(t, mustRun(t, dir, "add", s, "A"), "added")
	mustRun(t, dir, "review", a)
	setInReview(t, dir, g, s)

	mustRun(t, dir, "done", "--rev")

	bd := boardOf(t, dir)
	for _, ref := range []string{g, s, a} {
		if got := resolveTask(t, bd, ref).Status; got != task.StatusDone {
			t.Errorf("%s is %v, want done", ref, got)
		}
	}
}

// TestCommandsResolveAliasSlashIDByTheID runs a read and a write command end
// to end with alias/id where the alias names a different task: both act on
// the task the id names, so the form reaches Board.Resolve unchanged.
func TestCommandsResolveAliasSlashIDByTheID(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "Alpha"), "created")
	mustRun(t, dir, "new", "Beta")

	var idB string
	for _, id := range taskIDs(t, dir) {
		if strings.Contains(viewOf(t, dir, id), "Beta") {
			idB = id
		}
	}
	if idB == "" {
		t.Fatal("no task id views as Beta")
	}
	ref := a + "/" + idB[:7]

	if got, want := viewOf(t, dir, ref), viewOf(t, dir, idB); got != want {
		t.Errorf("view %s =\n%q\nwant Beta's view\n%q", ref, got, want)
	}

	mustRun(t, dir, "done", ref)
	bd := boardOf(t, dir)
	if got := resolveTask(t, bd, idB).Status; got != task.StatusDone {
		t.Errorf("Beta is %v, want done", got)
	}
	if got := resolveTask(t, bd, a).Status; got != task.StatusPending {
		t.Errorf("Alpha is %v, want pending", got)
	}
}

// done --force on a parent carries its open subtasks: the parent and each
// carried subtask is written, so each is marked.
func TestDoneForceMarksTheParentAndTheCarriedSubtasks(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	_, parent, first, second := seedCommandTree(t, dir)

	out := mustRun(t, dir, "done", "--force", parent)

	if n := strings.Count(out, "<<<"); n != 3 {
		t.Errorf("output carries %d highlights, want 3 — the parent and both subtasks:\n%s", n, out)
	}
	b := boardOf(t, dir)
	for _, ref := range []string{parent, first, second} {
		if got := resolveTask(t, b, ref).Status; got != task.StatusDone {
			t.Errorf("task %s = %v, want done", ref, got)
		}
	}
}

// Starting work beneath a closed chain pulls the ancestors back: they are
// written, so they are marked, and they are drawn in the tree.
func TestStartUnderADoneChainMarksThePulledBackAncestors(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, _ := seedCommandTree(t, dir)
	mustRun(t, dir, "done", "--force", story)

	out := mustRun(t, dir, "start", first)

	// The subtask itself and its two ancestors.
	if n := strings.Count(out, "<<<"); n != 3 {
		t.Errorf("output carries %d highlights, want 3:\n%s", n, out)
	}
	for _, title := range []string{"Build authentication", "Implement JWT tokens"} {
		if !strings.Contains(rowOf(t, out, title), "<<<") {
			t.Errorf("the row for %q is not marked:\n%s", title, out)
		}
	}
	b := boardOf(t, dir)
	for _, ref := range []string{story, parent, first} {
		if got := resolveTask(t, b, ref).Status; got != task.StatusInProgress {
			t.Errorf("task %s = %v, want in progress", ref, got)
		}
	}
}

// v3: starting a task under a pending story starts the story and the parent
// too, marks them, and names them in the board commit's body.
func TestStartRaisesAPendingStoryAndSaysSo(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, _ := seedCommandTree(t, dir)

	out := mustRun(t, dir, "start", first)

	for _, title := range []string{"Build authentication", "Implement JWT tokens"} {
		if !strings.Contains(rowOf(t, out, title), "<<<") {
			t.Errorf("the row for %q is not marked:\n%s", title, out)
		}
	}
	b := boardOf(t, dir)
	cmd := exec.Command("git", "log", "-1", "--format=%b", "refs/tasker/data")
	cmd.Dir = dir
	body, err := cmd.Output()
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	for _, ref := range []string{story, parent} {
		tk := resolveTask(t, b, ref)
		if tk.Status != task.StatusInProgress {
			t.Errorf("task %s = %v, want in progress", ref, tk.Status)
		}
		if want := "also started: " + render.TaskLine(tk); !strings.Contains(string(body), want) {
			t.Errorf("commit body lacks %q:\n%s", want, body)
		}
	}
}

// k0: closing the last rework under a reviewed story returns the story and
// the parent to review, marks them, and says so in the board commit's body
// without calling them finished.
func TestDoneReturnsAReviewedStoryAndSaysSo(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, parent, first, _ := seedCommandTree(t, dir)
	mustRun(t, dir, "review", "--force", story)
	mustRun(t, dir, "start", first)

	out := mustRun(t, dir, "done", first)

	b := boardOf(t, dir)
	cmd := exec.Command("git", "log", "-1", "--format=%b", "refs/tasker/data")
	cmd.Dir = dir
	body, err := cmd.Output()
	if err != nil {
		t.Fatalf("git log: %v", err)
	}
	for _, ref := range []string{story, parent} {
		tk := resolveTask(t, b, ref)
		if tk.Status != task.StatusInReview {
			t.Errorf("task %s = %v, want in review", ref, tk.Status)
		}
		if !strings.Contains(rowOf(t, out, tk.Title), "<<<") {
			t.Errorf("the row for %q is not marked:\n%s", tk.Title, out)
		}
		if want := "back in review: " + render.TaskLine(tk); !strings.Contains(string(body), want) {
			t.Errorf("commit body lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(string(body), "also ") {
		t.Errorf("commit body calls a returned parent closed:\n%s", body)
	}
}
