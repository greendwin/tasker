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

// problems reads dir and returns the problems found, failing when there are
// none.
func problems(t *testing.T, dir string) []string {
	t.Helper()
	_, err := Read(dir)
	var pe *ProblemsError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v, want *ProblemsError", err)
	}
	return pe.Problems
}

// A "## " line inside a closed code fence is text, not a section.
func TestReadKeepsFencedHeadings(t *testing.T) {
	for _, fence := range []string{"```", "~~~"} {
		t.Run(fence, func(t *testing.T) {
			dir := t.TempDir()
			desc := "Format:\n\n" + fence + "md\n## Notes\n\n\n## Subtasks\n\n- [ ] not a subtask\n" + fence
			write(t, dir, ".tasker/s01-a.md",
				"---\nid: s01\n---\n\n# A\n\n"+desc+"\n\n## Subtasks\n\n- [x] s01t01: Real\n")

			tree, err := Read(dir)
			if err != nil {
				t.Fatal(err)
			}
			eq(t, "order", flatten(tree), []string{"s01:pending:0", "s01t01:done:1"})
			eq(t, "description", find(t, tree, "s01").Description, desc)
		})
	}
}

// A fence that never closes hides nothing: the subtasks after it are read.
func TestReadUnclosedFenceStillSplits(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, ".tasker/s01-a.md",
		"---\nid: s01\n---\n\n# A\n\n~~~\nx\n~~~\n\n```\nnever closed\n\n## Subtasks\n\n- [x] s01t01: Real\n")

	tree, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "order", flatten(tree), []string{"s01:pending:0", "s01t01:done:1"})
	eq(t, "description", find(t, tree, "s01").Description, "~~~\nx\n~~~\n\n```\nnever closed")
}

// Problems parse.py let pass are refused, each naming its file.
func TestReadRefusesStricterProblems(t *testing.T) {
	const child = "---\nid: s01t01\n---\n\n# Child\n"
	readme := func(line string) string { return "---\nid: s01\n---\n\n# A\n\n## Subtasks\n\n" + line + "\n" }
	for _, c := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"unknown front-matter key",
			map[string]string{"s01-a.md": "---\nid: s01\nowner: me\n---\n\n# A\n"},
			`.tasker/s01-a.md: unknown front matter key "owner"`},
		{"id differs from the file name",
			map[string]string{"s01-a.md": "---\nid: s02\n---\n\n# A\n"},
			`.tasker/s01-a.md: front matter id "s02" differs from the file name's id s01`},
		{"unknown checkbox",
			map[string]string{"s01-a.md": readme("- [?] s01t01: X")},
			`.tasker/s01-a.md: unknown checkbox [?] in '## Subtasks': "- [?] s01t01: X"`},
		{"link out of the directory",
			map[string]string{"s01-a/README.md": readme("- [ ] [s01t01](../s01t01-x.md): X")},
			`.tasker/s01-a/README.md: subtask s01t01 links ../s01t01-x.md outside the task directory`},
		{"link from a basic file",
			map[string]string{"s01-a.md": readme("- [ ] [s01t01](s01t01-x.md): X")},
			`.tasker/s01-a.md: subtask s01t01 links s01t01-x.md, but only an extended task can link`},
		{"listed child of another parent",
			map[string]string{"s01-a.md": readme("- [ ] s02t01: X")},
			`.tasker/s01-a.md: subtask s02t01 does not extend s01`},
		{"unlisted child of another parent",
			map[string]string{"s01-a/README.md": "---\nid: s01\n---\n\n# A\n",
				"s01-a/s02t01-x.md": strings.Replace(child, "s01t01", "s02t01", 1)},
			`.tasker/s01-a/s02t01-x.md: id s02t01 does not extend its parent s01`},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range c.files {
				write(t, dir, ".tasker/"+name, content)
			}
			eq(t, "problems", problems(t, dir), []string{c.want})
		})
	}
}
