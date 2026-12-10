package cli_test

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

const newerLine = "tasker: warning: 1 task needs a newer tasker"

// newerRepo is a repo with story P and its subtask K, P made newer. It
// returns the full id of P and the ref of K.
func newerRepo(t *testing.T) (dir, pID, k string) {
	t.Helper()
	if !testrepo.BoardStorage() {
		t.Skip("newer entities exist on the board storage only")
	}
	dir = testrepo.New(t)
	p := refOf(t, mustRun(t, dir, "new", "Story P"), "created")
	k = refOf(t, mustRun(t, dir, "add", p, "Task K"), "added")
	pID = resolveTask(t, boardOf(t, dir), p).ID
	testrepo.MakeNewer(t, dir, pID)
	return dir, pID, k
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return lines[len(lines)-1]
}

func TestListWarnsAboutNewerTasks(t *testing.T) {
	dir, _, _ := newerRepo(t)
	out, errOut, code := run(t, dir, "list")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, errOut)
	}
	if !strings.Contains(out, "needs a newer tasker") {
		t.Errorf("stdout lacks the group:\n%s", out)
	}
	if lastLine(errOut) != newerLine {
		t.Errorf("stderr = %q, want last line %q", errOut, newerLine)
	}
}

func TestEveryCommandWarnsOnce(t *testing.T) {
	dir, pID, k := newerRepo(t)
	for _, c := range []struct {
		args []string
		want string // a line of the command's own output
	}{
		{[]string{"view", k}, "Task K"},
		{[]string{"done", k}, "Task " + k + " finished"},
		{[]string{"list"}, "(+1 subtask)"},
		{[]string{"cat", "list"}, "No categories."},
	} {
		args := c.args
		out, errOut, _ := run(t, dir, args...)
		if n := strings.Count(errOut, newerLine); n != 1 {
			t.Errorf("%v: warned %d times:\n%s", args, n, errOut)
		}
		if lastLine(errOut) != newerLine {
			t.Errorf("%v: warning is not last on stderr: %q", args, errOut)
		}
		if n := strings.Count(out, c.want); n != 1 {
			t.Errorf("%v: the command's own output %q appears %d times, want once:\n%s", args, c.want, n, out)
		}
	}

	_, errOut, code := run(t, dir, "done", pID[:7])
	if code == 0 {
		t.Error("done on a stub exited 0")
	}
	want := "tasker: " + pID[:7] + " needs a newer tasker\n" + newerLine + "\n"
	if errOut != want {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
}

func TestDamagedTaskWarnsByName(t *testing.T) {
	dir := testrepo.New(t)
	a := refOf(t, mustRun(t, dir, "new", "Story A"), "created")
	id := resolveTask(t, boardOf(t, dir), a).ID
	testrepo.Damage(t, dir, id)

	_, errOut, code := run(t, dir, "list")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, errOut)
	}
	reason := boardOf(t, dir).Tasks[id].Unreadable.Reason
	if reason == "" {
		t.Fatal("the damaged task carries no load error")
	}
	want := "tasker: warning: task " + id[:7] + " cannot be read: " + reason + "\n"
	if errOut != want {
		t.Errorf("stderr = %q, want %q", errOut, want)
	}
	if strings.Contains(errOut, "needs a newer tasker") {
		t.Errorf("stderr has a count line:\n%s", errOut)
	}
}

func TestViewOfAStubShowsIt(t *testing.T) {
	dir, pID, _ := newerRepo(t)
	out, errOut, code := run(t, dir, "view", pID[:7])
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, errOut)
	}
	if first, _, _ := strings.Cut(out, "\n"); first != "?? "+pID[:7]+": needs a newer tasker" {
		t.Errorf("first line = %q", first)
	}
	if !strings.Contains(out, "Task K") {
		t.Errorf("view lacks the readable child:\n%s", out)
	}
}

func TestListOfAStubShowsIt(t *testing.T) {
	dir, pID, _ := newerRepo(t)
	out, errOut, code := run(t, dir, "list", pID[:7])
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, errOut)
	}
	if !strings.Contains(out, "?? "+pID[:7]) || !strings.Contains(out, "Task K") {
		t.Errorf("list lacks the stub or its child:\n%s", out)
	}
}

// Readable siblings under a stub can be ordered among themselves: nothing is
// written to the stub.
func TestOrderSiblingsUnderAStub(t *testing.T) {
	if !testrepo.BoardStorage() {
		t.Skip("newer entities exist on the board storage only")
	}
	dir := testrepo.New(t)
	p := refOf(t, mustRun(t, dir, "new", "Story P"), "created")
	k := refOf(t, mustRun(t, dir, "add", p, "Task K"), "added")
	k2 := refOf(t, mustRun(t, dir, "add", p, "Task K2"), "added")
	pID := resolveTask(t, boardOf(t, dir), p).ID
	testrepo.MakeNewer(t, dir, pID)
	kID, k2ID := resolveTask(t, boardOf(t, dir), k).ID, resolveTask(t, boardOf(t, dir), k2).ID
	before := testrepo.BoardFolder(t, dir, pID)
	wantKids := func(step string, want ...string) {
		t.Helper()
		var got []string
		for _, c := range boardOf(t, dir).Children[pID] {
			got = append(got, c.ID)
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("after %s children = %v, want %v", step, got, want)
		}
	}
	wantKids("setup", kID, k2ID)

	mustRun(t, dir, "order", k2, k)
	wantKids("order K2 K", k2ID, kID)
	mustRun(t, dir, "order", "--front", k, k2)
	wantKids("order --front K K2", kID, k2ID)
	if got := testrepo.BoardFolder(t, dir, pID); got != before {
		t.Errorf("the stub's folder changed")
	}
}
