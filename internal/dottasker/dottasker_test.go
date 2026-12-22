package dottasker

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const fixture = "testdata/board"

// flatten renders a tree as ID:status:depth strings in Walk order.
func flatten(tree Tree) []string {
	var out []string
	for _, r := range tree.Roots {
		r.Walk(func(t *Task, depth int) {
			out = append(out, t.ID+":"+t.Status.String()+":"+string(rune('0'+depth)))
		})
	}
	return out
}

// find returns the task with the given id, failing the test when absent.
func find(t *testing.T, tree Tree, id string) *Task {
	t.Helper()
	var got *Task
	for _, r := range tree.Roots {
		r.Walk(func(n *Task, _ int) {
			if n.ID == id {
				got = n
			}
		})
	}
	if got == nil {
		t.Fatalf("task %s not found", id)
	}
	return got
}

// write creates dir/name with content, making parent directories.
func write(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// eq fails the test when got and want differ.
func eq(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %#v, want %#v", what, got, want)
	}
}

const wantOrder = "s02:pending:0 s02t01:done:1 s02t02:pending:1 s02t0201:pending:2 s02t03:pending:1 " +
	"s01:in-progress:0 s01t01:pending:1 s01t02:in-review:1 s01t03:cancelled:1 s01t04:done:1 " +
	"s03:done:0 s03t01:pending:1 s10:pending:0"

func TestReadMissingDir(t *testing.T) {
	tree, err := Read(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "tree", tree, Tree{Found: false})
}

func TestReadFixture(t *testing.T) {
	tree, err := Read(fixture)
	if err != nil {
		t.Fatal(err)
	}

	eq(t, "Found", tree.Found, true)
	eq(t, "order", flatten(tree), strings.Fields(wantOrder))
	eq(t, "Todo", tree.Todo, []string{"s01t01", "s99"})

	s01 := find(t, tree, "s01")
	eq(t, "s01 title", s01.Title, "Basic story")
	eq(t, "s01 description", s01.Description,
		"Lead text.\n\n## Notes\n\nPlain notes kept as written.\nSecond notes line.")
	eq(t, "s01 archived", s01.Archived, false)
	eq(t, "s01 path", s01.Path, ".tasker/s01-basic.md")
	eq(t, "s01t01 path", find(t, tree, "s01t01").Path, ".tasker/s01-basic.md")
	eq(t, "s01t02 title", find(t, tree, "s01t02").Title, "Inline review")
	eq(t, "s01t03 title", find(t, tree, "s01t03").Title, "Inline cancelled")
	eq(t, "s01t01 description", find(t, tree, "s01t01").Description, "")

	eq(t, "s02 title", find(t, tree, "s02").Title, "Extended story")
	eq(t, "s02 description", find(t, tree, "s02").Description, "")
	eq(t, "s02t01 title", find(t, tree, "s02t01").Title, "Child")
	eq(t, "s02 path", find(t, tree, "s02").Path, ".tasker/s02-extended/README.md")
	eq(t, "s02t01 path", find(t, tree, "s02t01").Path, ".tasker/s02-extended/s02t01-child.md")
	eq(t, "s02t0201 path", find(t, tree, "s02t0201").Path, ".tasker/s02-extended/s02t02-nested/README.md")

	eq(t, "s03 archived", find(t, tree, "s03").Archived, true)
	eq(t, "s03t01 archived", find(t, tree, "s03t01").Archived, true)
	eq(t, "s03 path", find(t, tree, "s03").Path, ".tasker/archive/s03-old.md")
}

// TestReadCRLF checks a Windows checkout parses exactly like an LF one.
func TestReadCRLF(t *testing.T) {
	lf, err := Read(fixture)
	if err != nil {
		t.Fatal(err)
	}

	dst := t.TempDir()
	err = filepath.WalkDir(fixture, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(fixture, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		// A Windows checkout (core.autocrlf) may already have CRLF fixtures;
		// normalise to LF first so the conversion never yields "\r\r\n".
		norm := strings.ReplaceAll(string(data), "\r\n", "\n")
		crlf := strings.ReplaceAll(norm, "\n", "\r\n")
		return os.WriteFile(filepath.Join(dst, rel), []byte(crlf), 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}

	crlf, err := Read(dst)
	if err != nil {
		t.Fatal(err)
	}

	eq(t, "order", flatten(crlf), flatten(lf))
	eq(t, "Todo", crlf.Todo, lf.Todo)
	for _, id := range []string{"s01", "s02", "s02t01", "s01t02", "s03"} {
		a, b := find(t, lf, id), find(t, crlf, id)
		eq(t, id+" description", b.Description, a.Description)
		eq(t, id+" title", b.Title, a.Title)
	}
}

func TestReadCollectsEveryProblem(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, ".tasker/s01-a.md", "# No front matter\n")
	write(t, dir, ".tasker/s02-b.md", "---\nid: s02\nstatus: bogus\n---\n\n# B\n")
	write(t, dir, ".tasker/s03-c/README.md",
		"---\nid: s03\n---\n\n# C\n\n## Subtasks\n\n- [ ] [s03t01](s03t01-x.md): X\n")

	_, err := Read(dir)
	var pe *ProblemsError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v, want *ProblemsError", err)
	}
	if len(pe.Problems) != 3 {
		t.Fatalf("problems = %q, want 3", pe.Problems)
	}
	for i, prefix := range []string{
		".tasker/s01-a.md: ", ".tasker/s02-b.md: ", ".tasker/s03-c/README.md: ",
	} {
		if !strings.HasPrefix(pe.Problems[i], prefix) {
			t.Errorf("problem %d = %q, want prefix %q", i, pe.Problems[i], prefix)
		}
	}
	want := "tasker: .tasker/ cannot be imported:\n  " + strings.Join(pe.Problems, "\n  ")
	eq(t, "Error()", err.Error(), want)
}

func TestReadDuplicateID(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, ".tasker/s01-a.md", "---\nid: s01\n---\n\n# A\n")
	write(t, dir, ".tasker/archive/s01-b.md", "---\nid: s01\n---\n\n# B\n")

	_, err := Read(dir)
	var pe *ProblemsError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v, want *ProblemsError", err)
	}
	if len(pe.Problems) != 1 || !strings.Contains(pe.Problems[0], "s01") {
		t.Fatalf("problems = %q, want one naming s01", pe.Problems)
	}
}
