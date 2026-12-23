package cli_test

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/testrepo"
)

// h5: -d for --desc on new/add/edit, -t for --title on edit.
func TestShortDescFlag(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "S", "-d", "x"), "created")
	c := refOf(t, mustRun(t, dir, "add", s, "T", "-d", "y"), "added")

	b := boardOf(t, dir)
	if got := resolveTask(t, b, s).Description; got != "x" {
		t.Errorf("story description = %q, want x", got)
	}
	if got := resolveTask(t, b, c).Description; got != "y" {
		t.Errorf("task description = %q, want y", got)
	}

	mustRun(t, dir, "edit", c, "-t", "New", "-d", "z")
	tk := resolveTask(t, boardOf(t, dir), c)
	if tk.Title != "New" || tk.Description != "z" {
		t.Errorf("Title, Description = %q, %q; want New, z", tk.Title, tk.Description)
	}
}

func TestDetailsIsAnAliasOfDesc(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	s := refOf(t, mustRun(t, dir, "new", "S", "--details", "x"), "created")
	if got := resolveTask(t, boardOf(t, dir), s).Description; got != "x" {
		t.Errorf("description = %q, want x", got)
	}
	if help := mustRun(t, dir, "new", "--help"); strings.Contains(help, "details") {
		t.Errorf("help mentions details:\n%s", help)
	}
}

func TestNewWithEditorOpensTheTask(t *testing.T) {
	dir := testrepo.New(t)
	var got string
	cli.StubEditor(t, true, func(_, text string) (string, error) {
		got = text
		return "# S2\n\nBody", nil
	})

	out := mustRun(t, dir, "new", "S", "-e")
	s := refOf(t, out, "created")

	if got != "# S\n\n" {
		t.Errorf("editor got %q, want %q", got, "# S\n\n")
	}
	if want := "Task " + s + " created"; !strings.HasPrefix(out, want+"\n") {
		t.Errorf("first line of %q, want %q", out, want)
	}
	tk := resolveTask(t, boardOf(t, dir), s)
	if tk.Title != "S2" || tk.Description != "Body" {
		t.Errorf("Title, Description = %q, %q; want S2, Body", tk.Title, tk.Description)
	}
}

func TestAddWithEditorNotInteractiveCreatesNothing(t *testing.T) {
	dir := testrepo.New(t)
	cli.StubEditor(t, false, func(_, _ string) (string, error) {
		t.Fatal("the editor was started without a terminal")
		return "", nil
	})
	s := refOf(t, mustRun(t, dir, "new", "S"), "created")

	out, errOut, code := run(t, dir, "add", s, "T", "-e")
	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if out != "" {
		t.Errorf("stdout = %q, want empty", out)
	}
	if want := "tasker: -e needs a terminal to run the editor\n"; errOut != want {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
	for _, tk := range boardOf(t, dir).Tasks {
		if tk.Title == "T" {
			t.Errorf("task T was created")
		}
	}
}
