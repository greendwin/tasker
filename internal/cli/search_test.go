package cli_test

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

// searchSeed is story "Sync the board" in category bugs with the subtasks
// "Windows fails" (labels ui, slow) and "Write it down" (label ui, done), and
// story "Faster start", in review.
func searchSeed(t *testing.T) (dir, story string) {
	t.Helper()
	dir = testrepo.New(t)
	mustRun(t, dir, "cat", "new", "bugs")
	story = refOf(t, mustRun(t, dir, "new", "Sync the board", "--cat", "bugs"), "created")
	c1 := refOf(t, mustRun(t, dir, "add", story, "Windows fails", "-d", "a lock is held"), "added")
	c2 := refOf(t, mustRun(t, dir, "add", story, "Write it down"), "added")
	s2 := refOf(t, mustRun(t, dir, "new", "Faster start"), "created")
	mustRun(t, dir, "label", c1, "--add", "ui,slow")
	mustRun(t, dir, "label", c2, "--add", "ui")
	mustRun(t, dir, "done", c2)
	mustRun(t, dir, "review", s2)
	return dir, story
}

func TestSearchFilters(t *testing.T) {
	t.Parallel()

	dir, story := searchSeed(t)
	titles := []string{"Sync the board", "Windows fails", "Write it down", "Faster start"}
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"LOCK"}, []string{"Sync the board", "Windows fails"}},
		{[]string{"held", "windows"}, []string{"Sync the board", "Windows fails"}},
		{[]string{"held windows"}, []string{"Sync the board", "Windows fails"}},
		{[]string{"down", "--all"}, []string{"Sync the board", "Write it down"}},
		{[]string{"--status", "done"}, []string{"Sync the board", "Write it down"}},
		{[]string{"--status", "done,in-review"}, []string{"Sync the board", "Write it down", "Faster start"}},
		{[]string{"--status", "done", "--status", "in-review"}, []string{"Sync the board", "Write it down", "Faster start"}},
		{[]string{"--label", "ui"}, []string{"Sync the board", "Windows fails"}},
		{[]string{"--label", "ui", "--label", "slow", "--all"}, []string{"Sync the board", "Windows fails"}},
		{[]string{"#U"}, []string{"Sync the board", "Windows fails"}},
		{[]string{"#ui", "down", "--all"}, []string{"Sync the board", "Write it down"}},
		{[]string{"--cat", "bugs"}, []string{"Sync the board", "Windows fails"}},
		{[]string{"--parent", story}, []string{"Sync the board", "Windows fails"}},
		{[]string{"start", "--status", "in-review"}, []string{"Faster start"}},
	} {
		out := mustRun(t, dir, append([]string{"search"}, c.args...)...)
		var got []string
		for _, title := range titles {
			if strings.Contains(out, title) {
				got = append(got, title)
			}
		}
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("search %q: %q, want %q:\n%s", c.args, got, c.want, out)
		}
	}
}

func TestSearchAllMarksPending(t *testing.T) {
	t.Parallel()

	dir, _ := searchSeed(t)
	if out := mustRun(t, dir, "search", "windows"); strings.Contains(out, "[ ]") {
		t.Errorf("pending marked without --all:\n%s", out)
	}
	if out := mustRun(t, dir, "search", "windows", "--all"); !strings.Contains(out, "[ ] Windows fails") {
		t.Errorf("pending not marked with --all:\n%s", out)
	}
}

// Nothing found is an answer, not an error; a label no task has included.
func TestSearchNoMatch(t *testing.T) {
	t.Parallel()

	dir, _ := searchSeed(t)
	for _, args := range [][]string{{"nowhere"}, {"--label", "nosuch"}, {"down"}} {
		if out := mustRun(t, dir, append([]string{"search"}, args...)...); out != "No tasks match.\n" {
			t.Errorf("search %q = %q", args, out)
		}
	}
}

func TestSearchRefusals(t *testing.T) {
	t.Parallel()

	dir, _ := searchSeed(t)
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "tasker list"},
		{[]string{"--all"}, "tasker list"},
		{[]string{"  "}, "tasker list"},
		{[]string{"--status", "open"}, `"open"`},
		{[]string{"--status", "open"}, "in-progress"},
		{[]string{"--parent", "zz9"}, `"zz9"`},
		{[]string{"--parent", ""}, `""`},
		{[]string{"--cat", "nosuch"}, `"nosuch"`},
		{[]string{"held", "--label", ""}, "--label is empty"},
		{[]string{"held", "--label", "ui", "--label", " "}, "--label is empty"},
		{[]string{"held", "--status", ""}, "--status is empty"},
		{[]string{"--status", "done,"}, "--status is empty"},
	} {
		out, stderr, code := run(t, dir, append([]string{"search"}, c.args...)...)
		if code != 1 || out != "" || !strings.HasPrefix(stderr, "tasker: ") || !strings.Contains(stderr, c.want) {
			t.Errorf("search %q: exit %d, stdout %q, stderr %q", c.args, code, out, stderr)
		}
	}
}
