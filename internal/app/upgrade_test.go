package app_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// gitConfigGet is the value of key in dir's git config.
func gitConfigGet(t *testing.T, dir, key string) string {
	t.Helper()
	cmd := exec.Command("git", "config", key)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git config %s: %v", key, err)
	}
	return strings.TrimSpace(string(out))
}

// Review Focus 2: an imported ticket whose t:alias: clashes with a task on
// the board leaves both reachable by id, and the board's duplicate-alias
// repair settles the alias on the lowest id (task.resolveAliasDuplicates).
func TestImportedAliasClashIsRepaired(t *testing.T) {
	if !testrepo.BoardStorage() {
		t.Skip("board only until the storage switch goes")
	}
	dir := testrepo.New(t)
	ticket := gitbugtest.Ticket(t, dir, "From git-bug", "")
	gitBugIdentity := gitConfigGet(t, dir, "git-bug.identity")

	var onBoard, alias string
	withApp(t, dir, func(a *app.App) {
		onBoard = mustCreate(t, a, "On the board", "")
		alias = a.Board().Tasks[onBoard].Alias
	})
	if alias == "" {
		t.Fatal("the board task has no alias")
	}
	// The board's first write gave it an identity of its own and pointed
	// git-bug.identity at it; git-bug needs its own back to label the ticket.
	gitConfig(t, dir, "git-bug.identity", gitBugIdentity)
	gitbugtest.Label(t, dir, ticket, task.AliasPrefix+alias)

	if _, err := app.Import(dir, gitbug.ImportCopy); err != nil {
		t.Fatalf("Import: %v", err)
	}

	withApp(t, dir, func(a *app.App) {
		if _, err := a.Heal(); err != nil {
			t.Fatalf("Heal: %v", err)
		}
		b := a.Board()
		for _, id := range []string{onBoard, ticket} {
			if got, err := b.Resolve(id); err != nil || got.ID != id {
				t.Errorf("Resolve(%s) = %v, %v; want the task itself", id, got, err)
			}
		}
		lower, higher := min(onBoard, ticket), max(onBoard, ticket)
		if got := b.Tasks[lower].Alias; got != alias {
			t.Errorf("lower id %s holds alias %q, want %q", lower, got, alias)
		}
		if got := b.Tasks[higher].Alias; got != "" {
			t.Errorf("higher id %s holds alias %q, want none", higher, got)
		}
		if got, err := b.Resolve(alias); err != nil || got.ID != lower {
			t.Errorf("Resolve(%s) = %v, %v; want %s", alias, got, err, lower)
		}
	})
}
