package cli_test

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/testrepo"
)

// TestViewResolvesIDAndPrefix pins that the three ways of naming a task are
// one lookup: the same task prints the same bytes however it was addressed.
//
// The task seeded here carries no alias — it was written without labels — so
// its ref is an id prefix, which is also what the view opens with.
func TestViewResolvesIDAndPrefix(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedTasks(t, dir)

	id := taskIDs(t, dir)[0]

	byID := viewOf(t, dir, id)
	byPrefix := viewOf(t, dir, id[:7])

	if byID != byPrefix {
		t.Errorf("view %s =\n%q\nview %s =\n%q", id, byID, id[:7], byPrefix)
	}
	if !strings.Contains(byID, id[:7]+": ") {
		t.Errorf("view %s does not open with the task's ref:\n%q", id, byID)
	}
}

// TestViewResolvesAlias is the third leg: a task created through `tasker new`
// holds a t:alias: label, and naming it by that alias has to reach the same
// task as naming it by its id.
func TestViewResolvesAlias(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	alias := refOf(t, mustRun(t, dir, "new", "Build authentication"), "created")
	id := taskIDs(t, dir)[0]

	byAlias := viewOf(t, dir, alias)
	byID := viewOf(t, dir, id)

	if byAlias != byID {
		t.Errorf("view %s =\n%q\nview %s =\n%q", alias, byAlias, id, byID)
	}
	if want := alias + "/" + id[:7] + ": "; !strings.HasPrefix(byAlias, want) {
		t.Errorf("view %s does not open with %q:\n%q", alias, want, byAlias)
	}
}

func TestViewUnknownRefFails(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	seedTasks(t, dir)

	var out, errBuf bytes.Buffer
	code := cli.Run([]string{"view", "zz9"}, &out, &errBuf, dir)

	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty", out.String())
	}
	want := "tasker: no task matching \"zz9\"\n"
	if got := errBuf.String(); got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

func TestViewAmbiguousPrefixListsCandidates(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	prefix, matches := seedUntilPrefixCollision(t, dir)

	var out, errBuf bytes.Buffer
	code := cli.Run([]string{"view", prefix}, &out, &errBuf, dir)

	if code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty", out.String())
	}
	// The message has to say what to type instead, so every candidate is
	// named by its full id and its title.
	msg := errBuf.String()
	if !strings.HasPrefix(msg, fmt.Sprintf("tasker: %q matches ", prefix)) {
		t.Errorf("stderr = %q, want it to open by naming the ambiguous ref", msg)
	}
	for id, title := range matches {
		if !strings.Contains(msg, id) {
			t.Errorf("stderr = %q, want it to name candidate %s", msg, id)
		}
		if !strings.Contains(msg, title) {
			t.Errorf("stderr = %q, want it to name candidate title %q", msg, title)
		}
	}
}

// viewOf runs `tasker view ref` and returns its stdout, failing the test on a
// non-zero exit.
func viewOf(t *testing.T, dir, ref string) string {
	t.Helper()

	var out, errBuf bytes.Buffer
	if code := cli.Run([]string{"view", ref}, &out, &errBuf, dir); code != 0 {
		t.Fatalf("view %s: exit %d\n%s", ref, code, errBuf.String())
	}
	return out.String()
}

// taskIDs returns the ids of every task in dir, sorted, so a test can address
// a task the way a user reads one off `tasker list`.
func taskIDs(t *testing.T, dir string) []string {
	t.Helper()

	a, err := app.Open(dir)
	if err != nil {
		t.Fatalf("app.Open: %v", err)
	}
	defer func() {
		if err := a.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}()

	ids := make([]string, 0, len(a.Board().Tasks))
	for id := range a.Board().Tasks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// seedUntilPrefixCollision creates tasks until two of them share a
// one-character id prefix, and returns that prefix with the colliding tasks
// as id -> title. Entity ids are content hashes, so a collision cannot be
// arranged in advance — but over a 16-value first character it arrives in a
// handful of tasks.
func seedUntilPrefixCollision(t *testing.T, dir string) (string, map[string]string) {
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

	const limit = 40
	byPrefix := make(map[string]map[string]string)
	for i := 0; i < limit; i++ {
		title := fmt.Sprintf("Task number %d", i)
		id, err := r.Create(title, "", nil)
		if err != nil {
			t.Fatalf("Create(%q): %v", title, err)
		}
		prefix := id[:1]
		if byPrefix[prefix] == nil {
			byPrefix[prefix] = make(map[string]string)
		}
		byPrefix[prefix][id] = title
		if len(byPrefix[prefix]) > 1 {
			return prefix, byPrefix[prefix]
		}
	}
	t.Fatalf("no two of %d tasks shared a one-character id prefix", limit)
	return "", nil
}
