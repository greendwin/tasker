package cli_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestEditTitleAndDescription(t *testing.T) {
	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication", "--desc", "JWT, RS256."), "created")

	mustRun(t, dir, "edit", story, "--title", "Build authorization")
	edited := resolveTask(t, boardOf(t, dir), story)
	if edited.Title != "Build authorization" {
		t.Errorf("Title = %q, want %q", edited.Title, "Build authorization")
	}
	if edited.Description != "JWT, RS256." {
		t.Errorf("Description = %q, want the one --title left alone", edited.Description)
	}

	mustRun(t, dir, "edit", story, "--desc", "Ed25519 instead.")
	edited = resolveTask(t, boardOf(t, dir), story)
	if edited.Description != "Ed25519 instead." {
		t.Errorf("Description = %q, want %q", edited.Description, "Ed25519 instead.")
	}
	if edited.Title != "Build authorization" {
		t.Errorf("Title = %q, want the one --desc left alone", edited.Title)
	}
	// The description is the create operation's message, not a reply to it.
	if n := len(edited.Comments); n != 0 {
		t.Errorf("the task carries %d comments, want 0: a description is not a comment", n)
	}
}

func TestEditPrintsTheContextTreeWithTheTaskMarked(t *testing.T) {
	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	child := refOf(t, mustRun(t, dir, "add", story, "Session storage"), "added")

	out := mustRun(t, dir, "edit", child, "--title", "Session store")
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if want := "Task " + child + " updated"; lines[0] != want {
		t.Errorf("first line = %q, want %q", lines[0], want)
	}
	if n := strings.Count(out, "<<<"); n != 1 {
		t.Errorf("output carries %d highlights, want 1:\n%s", n, out)
	}
	for _, line := range lines {
		if strings.Contains(line, "<<<") && !strings.Contains(line, "Session store") {
			t.Errorf("the highlight is on %q, want it on the edited task's row", line)
		}
	}
	if !strings.Contains(out, "Build authentication") {
		t.Errorf("output does not show the parent story:\n%s", out)
	}
}

// Review Focus 3: run by an agent or a script, with no terminal to hand an
// editor to, `edit` with no flags keeps refusing rather than hanging.
func TestEditWithNoFlagsNotInteractiveFails(t *testing.T) {
	dir := testrepo.New(t)
	cli.StubEditor(t, false, func(dir, text string) (string, error) {
		t.Fatal("the editor was started without a terminal")
		return "", nil
	})

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")

	out, errOut, code := run(t, dir, "edit", story)
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if out != "" {
		t.Errorf("stdout = %q, want empty", out)
	}
	if want := "tasker: nothing to edit: pass --title or --desc\n"; errOut != want {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
	if got := resolveTask(t, boardOf(t, dir), story).Title; got != "Build authentication" {
		t.Errorf("Title = %q, want the story untouched", got)
	}
}

// e9: with neither flag, the task opens in the editor like a commit message.
func TestEditWithNoFlagsOpensTheEditor(t *testing.T) {
	dir := testrepo.New(t)
	var got string
	cli.StubEditor(t, true, func(_, text string) (string, error) {
		got = text
		return "New title\n\nNew body", nil
	})

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	out := mustRun(t, dir, "edit", story)

	if want := "Build authentication\n\n"; got != want {
		t.Errorf("editor got %q, want %q", got, want)
	}
	if want := "Task " + story + " updated"; !strings.HasPrefix(out, want+"\n") {
		t.Errorf("first line of %q, want %q", out, want)
	}
	tk := resolveTask(t, boardOf(t, dir), story)
	if tk.Title != "New title" || tk.Description != "New body" {
		t.Errorf("Title, Description = %q, %q; want %q, %q", tk.Title, tk.Description, "New title", "New body")
	}
}

func TestEditWithNoFlagsUnchangedTextChangesNothing(t *testing.T) {
	dir := testrepo.New(t)
	cli.StubEditor(t, true, func(_, text string) (string, error) { return text, nil })

	story := refOf(t, mustRun(t, dir, "new", "Build authentication", "--desc", "Tokens expire."), "created")
	before := resolveTask(t, boardOf(t, dir), story)

	out := mustRun(t, dir, "edit", story)

	assertUnchanged(t, out, story, "Build authentication")
	after := resolveTask(t, boardOf(t, dir), story)
	if after.Title != before.Title || after.Description != before.Description {
		t.Errorf("task changed: %q/%q, was %q/%q", after.Title, after.Description, before.Title, before.Description)
	}
}

func TestEditWithNoFlagsEditorFailureChangesNothing(t *testing.T) {
	dir := testrepo.New(t)
	cli.StubEditor(t, true, func(_, _ string) (string, error) { return "", errors.New("tasker: boom") })

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")

	out, errOut, code := run(t, dir, "edit", story)
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if out != "" {
		t.Errorf("stdout = %q, want empty", out)
	}
	if want := "tasker: boom\n"; errOut != want {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
	if got := resolveTask(t, boardOf(t, dir), story).Title; got != "Build authentication" {
		t.Errorf("Title = %q, want the story untouched", got)
	}
}

func TestEditWithNoFlagsEmptyTitleIsRefused(t *testing.T) {
	dir := testrepo.New(t)
	cli.StubEditor(t, true, func(_, _ string) (string, error) { return "\n\nbody", nil })

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	_, wantErr, _ := run(t, dir, "new", "  ")

	_, errOut, code := run(t, dir, "edit", story)
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if errOut != wantErr {
		t.Errorf("stderr = %q, want new's %q", errOut, wantErr)
	}
	if tk := resolveTask(t, boardOf(t, dir), story); tk.Title != "Build authentication" || tk.Description != "" {
		t.Errorf("task changed: %q/%q", tk.Title, tk.Description)
	}
}

// A --title that is not a usable title is refused in tasker's own words —
// exactly the words `new` refuses one in, which is what pins the check as
// shared rather than copied — and before anything is written. git-bug refuses
// such a title too, so only comparing the wording tells the two apart.
func TestEditRejectsAnUnusableTitle(t *testing.T) {
	for name, title := range map[string]string{
		"empty":             "  ",
		"nothing at all":    "",
		"multiline":         "a\nb",
		"tab":               "a\tb",
		"control character": "a\x1b[31mb",
	} {
		t.Run(name, func(t *testing.T) {
			dir := testrepo.New(t)

			story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")

			_, want, code := run(t, dir, "new", title)
			if code != 1 {
				t.Fatalf("tasker new %q: exit %d, want 1", title, code)
			}

			out, errOut, code := run(t, dir, "edit", story, "--title", title)
			if code != 1 {
				t.Fatalf("exit %d, want 1", code)
			}
			if out != "" {
				t.Errorf("stdout = %q, want empty", out)
			}
			if errOut != want {
				t.Errorf("stderr = %q, want the words new refuses it in, %q", errOut, want)
			}
			if got := resolveTask(t, boardOf(t, dir), story).Title; got != "Build authentication" {
				t.Errorf("Title = %q, want the story untouched", got)
			}
		})
	}
}

// A description can be taken off again: a user who pasted the wrong text into
// --desc has to have a way back, and `--desc ""` is the way an editor empties
// a field. A flag that was given is a flag that was given, whatever it says.
func TestEditClearsTheDescription(t *testing.T) {
	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication", "--desc", "JWT, RS256."), "created")

	out := mustRun(t, dir, "edit", story, "--desc", "")
	if want := "Task " + story + " updated"; !strings.HasPrefix(out, want+"\n") {
		t.Errorf("first line of %q, want %q", out, want)
	}
	if n := strings.Count(out, "<<<"); n != 1 {
		t.Errorf("output carries %d highlights, want 1:\n%s", n, out)
	}

	edited := resolveTask(t, boardOf(t, dir), story)
	if edited.Description != "" {
		t.Errorf("Description = %q, want it cleared", edited.Description)
	}
	if edited.Title != "Build authentication" {
		t.Errorf("Title = %q, want the one --desc left alone", edited.Title)
	}
}

// Clearing a description that is already empty writes nothing, and says so in
// the words every other no-op edit says it in.
func TestEditClearingAnEmptyDescriptionIsANoOp(t *testing.T) {
	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")

	out := mustRun(t, dir, "edit", story, "--desc", "")
	assertUnchanged(t, out, story, "Build authentication")

	if got := resolveTask(t, boardOf(t, dir), story).Description; got != "" {
		t.Errorf("Description = %q, want it still empty", got)
	}
}

// A --desc tasker will not store is refused the way a --title is: in tasker's
// own words, naming the flag, and in exactly the words `new --desc` refuses
// one in. Without the check the refusal came back from git-bug underneath a
// failed write, in a vocabulary naming neither the flag nor the fix.
func TestEditRejectsAnUnsafeDescription(t *testing.T) {
	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")

	desc := "JWT, \x1b[31mRS256"
	_, want, code := run(t, dir, "new", "Build billing", "--desc", desc)
	if code != 1 {
		t.Fatalf("tasker new --desc %q: exit %d, want 1", desc, code)
	}
	if want != "tasker: --desc must be printable text\n" {
		t.Errorf("new refused it with %q, want a message naming --desc", want)
	}

	out, errOut, code := run(t, dir, "edit", story, "--desc", desc)
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if out != "" {
		t.Errorf("stdout = %q, want empty", out)
	}
	if errOut != want {
		t.Errorf("stderr = %q, want the words new refuses it in, %q", errOut, want)
	}
	if got := resolveTask(t, boardOf(t, dir), story).Description; got != "" {
		t.Errorf("Description = %q, want the story untouched", got)
	}
}

func TestCatSetsChangesAndClears(t *testing.T) {
	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")

	for _, want := range []string{"backend", "tooling", ""} {
		args := []string{"cat", story}
		if want != "" {
			args = append(args, want)
		}
		mustRun(t, dir, args...)

		got := resolveTask(t, boardOf(t, dir), story)
		if got.Cat != want {
			t.Errorf("Cat = %q, want %q", got.Cat, want)
		}

		// A story carries the category it was last given and no other: the
		// board reports one whatever the task holds, so only the raw labels
		// can say the previous one was taken off.
		wantLabels := 1
		if want == "" {
			wantLabels = 0
		}
		if n := countCatLabels(t, dir, got.ID); n != wantLabels {
			t.Errorf("the story carries %d t:cat: labels, want %d", n, wantLabels)
		}
	}
}

func TestCatOnNonRootFails(t *testing.T) {
	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	child := refOf(t, mustRun(t, dir, "add", story, "Session storage"), "added")

	out, errOut, code := run(t, dir, "cat", child, "backend")
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if out != "" {
		t.Errorf("stdout = %q, want empty", out)
	}
	if want := "tasker: only root stories have a category\n"; errOut != want {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
	if got := resolveTask(t, boardOf(t, dir), child).Cat; got != "" {
		t.Errorf("Cat = %q, want the task untouched", got)
	}
}

func TestCatMovesTheStoryUnderTheNewHeader(t *testing.T) {
	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication", "--cat", "backend"), "created")

	out := mustRun(t, dir, "cat", story, "tooling")
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if want := "Task " + story + " updated"; lines[0] != want {
		t.Errorf("first line = %q, want %q", lines[0], want)
	}
	if !hasHeader(lines, "tooling") {
		t.Errorf("the tree has no %q header:\n%s", "tooling", out)
	}
	if hasHeader(lines, "backend") {
		t.Errorf("the tree still has the old %q header:\n%s", "backend", out)
	}
	if n := strings.Count(out, "<<<"); n != 1 {
		t.Errorf("output carries %d highlights, want 1:\n%s", n, out)
	}
	for _, line := range lines {
		if strings.Contains(line, "<<<") && !strings.Contains(line, "Build authentication") {
			t.Errorf("the highlight is on %q, want it on the story's row", line)
		}
	}

	listed := strings.Split(strings.TrimSuffix(mustRun(t, dir, "list"), "\n"), "\n")
	if !hasHeader(listed, "tooling") {
		t.Errorf("list does not group the story under %q:\n%s", "tooling", strings.Join(listed, "\n"))
	}
}

// A story asked for the category it already has — including the story with no
// category asked for none — is not a change. It must keep the category it had,
// and it must be reported as what it is: a command that wrote nothing says so,
// and marks no row, because "<<<" says this command changed that row.
func TestCatToleratesTheCategoryItAlreadyHas(t *testing.T) {
	cases := map[string]struct {
		cat  string
		args []string
	}{
		"the category it has": {cat: "backend", args: []string{"backend"}},
		"no category at all":  {cat: "", args: nil},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := testrepo.New(t)

			args := []string{"new", "Build authentication"}
			if c.cat != "" {
				args = append(args, "--cat", c.cat)
			}
			story := refOf(t, mustRun(t, dir, args...), "created")

			out := mustRun(t, dir, append([]string{"cat", story}, c.args...)...)
			assertUnchanged(t, out, story, "Build authentication")

			b := boardOf(t, dir)
			got := ""
			if cat := b.CategoryByID[resolveTask(t, b, story).CatID]; cat != nil {
				got = cat.Name
			}
			if got != c.cat {
				t.Errorf("category = %q, want %q", got, c.cat)
			}
		})
	}
}

// Rewriting a field with the text it already holds is not a change either, and
// is reported the same way `cat` reports one.
func TestEditToleratesTheTextItAlreadyHas(t *testing.T) {
	dir := testrepo.New(t)

	story := refOf(t, mustRun(t, dir, "new", "Build authentication", "--desc", "JWT, RS256."), "created")

	for _, args := range [][]string{
		{"--title", "Build authentication"},
		{"--desc", "JWT, RS256."},
		{"--title", "Build authentication", "--desc", "JWT, RS256."},
	} {
		out := mustRun(t, dir, append([]string{"edit", story}, args...)...)
		assertUnchanged(t, out, story, "Build authentication")
	}

	edited := resolveTask(t, boardOf(t, dir), story)
	if edited.Title != "Build authentication" || edited.Description != "JWT, RS256." {
		t.Errorf("task = %q / %q, want it as it was", edited.Title, edited.Description)
	}
}

// assertUnchanged checks the report of a command that wrote nothing: it says so
// rather than claiming an update, it marks no row, and it still draws the task
// the reader asked about.
func assertUnchanged(t *testing.T, out, ref, title string) {
	t.Helper()

	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if want := "Task " + ref + " was already up to date"; lines[0] != want {
		t.Errorf("first line = %q, want %q", lines[0], want)
	}
	if strings.Contains(out, "<<<") {
		t.Errorf("output marks a row the command did not change:\n%s", out)
	}
	if !strings.Contains(out, title) {
		t.Errorf("output does not draw the task:\n%s", out)
	}
}

// A category tasker will not store is refused in tasker's own words — exactly
// the words `new --cat` refuses one in, which is what pins the check as shared
// rather than copied — and before anything is written.
//
// A category reaches a label and a group header, so the refusal has to name the
// flag the user typed rather than report a git-bug label error, and a value
// inside the reserved "t:" namespace must never become a "t:cat:t:status:done"
// label whose header reads back as one of tasker's own fields.
func TestCatRejectsAnInvalidCategory(t *testing.T) {
	cases := map[string]string{
		"control character": "back\x1b[31mend",
		"reserved prefix":   "t:status:done",
	}

	for name, cat := range cases {
		t.Run(name, func(t *testing.T) {
			dir := testrepo.New(t)

			story := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")

			_, want, code := run(t, dir, "new", "Build billing", "--cat", cat)
			if code != 1 {
				t.Fatalf("tasker new --cat %q: exit %d, want 1", cat, code)
			}

			out, errOut, code := run(t, dir, "cat", story, cat)
			if code != 1 {
				t.Fatalf("exit %d, want 1", code)
			}
			if out != "" {
				t.Errorf("stdout = %q, want empty", out)
			}
			if errOut != want {
				t.Errorf("stderr = %q, want the words new refuses it in, %q", errOut, want)
			}
			if got := resolveTask(t, boardOf(t, dir), story).Cat; got != "" {
				t.Errorf("Cat = %q, want the story untouched", got)
			}
		})
	}
}

// hasHeader reports whether the tree carries a category header for cat: a line
// at column 0, which is where only a header starts.
func hasHeader(lines []string, cat string) bool {
	for _, line := range lines {
		if name, _, _ := strings.Cut(line, " "); name == cat {
			return true
		}
	}
	return false
}

// countCatLabels is how many t:cat: labels one task carries. It reads the
// repository directly, below the board, because the board parses the labels
// down to a single Cat and cannot report a second one left behind.
func countCatLabels(t *testing.T, dir, id string) int {
	t.Helper()

	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatalf("gitbug.Open: %v", err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()

	snaps, err := r.Snapshots()
	if err != nil {
		t.Fatalf("Snapshots: %v", err)
	}
	for _, s := range snaps {
		if s.ID != id {
			continue
		}
		n := 0
		for _, label := range s.Labels {
			if strings.HasPrefix(label, task.CatPrefix) {
				n++
			}
		}
		return n
	}
	t.Fatalf("task %s is not in the repository", id)
	return 0
}
