package app_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestOpenEmptyRepoHasEmptyBoard(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	a, err := app.Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer closeApp(t, a)

	if got := len(a.Board().Tasks); got != 0 {
		t.Fatalf("Tasks = %d, want 0", got)
	}
	if got := len(a.Board().Roots); got != 0 {
		t.Fatalf("Roots = %d, want 0", got)
	}
}

func TestOpenBuildsBoardFromRepository(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	create(t, dir, "Write the parser", "Make it read labels")

	a, err := app.Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer closeApp(t, a)

	b := a.Board()
	if len(b.Roots) != 1 {
		t.Fatalf("Roots = %d, want 1", len(b.Roots))
	}
	if got := b.Roots[0].Title; got != "Write the parser" {
		t.Errorf("Title = %q, want %q", got, "Write the parser")
	}
	if got := b.Roots[0].Description; got != "Make it read labels" {
		t.Errorf("Description = %q, want %q", got, "Make it read labels")
	}
}

// Open discovers the repository from a nested directory, the same way git
// itself does, so tasker works from anywhere inside a checkout.
func TestOpenFromSubdirectory(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	create(t, dir, "Nested", "")

	nested := filepath.Join(dir, "a", "b", "c")
	mkdirAll(t, nested)

	a, err := app.Open(nested)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer closeApp(t, a)

	if len(a.Board().Roots) != 1 {
		t.Fatalf("Roots = %d, want 1", len(a.Board().Roots))
	}
}

func TestOpenOutsideGitRepositoryFails(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	a, err := app.Open(dir)
	if err == nil {
		closeApp(t, a)
		t.Fatal("Open succeeded outside a git repository, want an error")
	}
}

// Reload rebuilds the board rather than handing back the one Open built, so a
// command that writes can see its own writes.
func TestReloadRebuildsTheBoard(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	create(t, dir, "Only task", "")

	a, err := app.Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer closeApp(t, a)

	before := a.Board()
	if err := a.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	after := a.Board()

	if before == after {
		t.Fatal("Reload returned the same board, want a freshly built one")
	}
	if len(after.Roots) != 1 || after.Roots[0].Title != "Only task" {
		t.Fatalf("board after Reload = %+v, want the one seeded task", after.Roots)
	}
}

func create(t *testing.T, dir, title, message string) {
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

	if _, err := r.Create(title, message, nil); err != nil {
		t.Fatalf("Create(%q): %v", title, err)
	}
}

func mkdirAll(t *testing.T, dir string) {
	t.Helper()

	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", dir, err)
	}
}

func closeApp(t *testing.T, a *app.App) {
	t.Helper()

	if err := a.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestOpenWatchingSeesAnotherProcessesCreate(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, err := app.OpenWatching(dir)
	if err != nil {
		t.Fatalf("OpenWatching: %v", err)
	}
	defer closeApp(t, a)

	b, err := app.Open(dir)
	if err != nil {
		t.Fatalf("Open while watching: %v", err)
	}
	if _, err := b.Create("elsewhere", "", "", ""); err != nil {
		t.Fatalf("Create: %v", err)
	}
	closeApp(t, b)

	deadline := time.After(10 * time.Second)
	for {
		select {
		case <-a.Changed():
		case <-deadline:
			t.Fatal("no change signalled")
		}
		if err := a.Reload(); err != nil {
			t.Fatal(err)
		}
		for _, tk := range a.Board().Tasks {
			if tk.Title == "elsewhere" {
				return
			}
		}
	}
}
