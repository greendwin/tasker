package gitbug_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug"
)

const boardData = "refs/tasker/data"

func boardCount(t *testing.T, dir string) int {
	t.Helper()
	n, err := strconv.Atoi(gitOut(t, dir, "rev-list", "--count", boardData))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// boardSubjects lists the subjects of the board commits after since, oldest
// first.
func boardSubjects(t *testing.T, dir, since string) []string {
	t.Helper()
	out := gitOut(t, dir, "log", "--reverse", "--format=%s", since+".."+boardData)
	if out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

func begin(t *testing.T, r *gitbug.Repo) {
	t.Helper()
	if err := r.Begin(); err != nil {
		t.Fatalf("Begin: %v", err)
	}
}

func end(t *testing.T, r *gitbug.Repo, message string, ok bool) {
	t.Helper()
	warning, err := r.End(message, ok)
	if err != nil {
		t.Fatalf("End: %v", err)
	}
	if warning != nil {
		t.Fatalf("End warning: %v", warning)
	}
}

func setLabels(t *testing.T, r *gitbug.Repo, id string, add ...string) {
	t.Helper()
	if err := r.SetLabels(id, add, nil); err != nil {
		t.Fatalf("SetLabels: %v", err)
	}
}

func TestScopeSquashesACommandIntoOneCommit(t *testing.T) {
	dir := newRepo(t, "board")
	r := openRepo(t, dir)
	defer closeRepo(t, r)

	begin(t, r)
	id, err := r.Create("x", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	setLabels(t, r, id, "urgent")
	if err := r.SetClosed(id, true); err != nil {
		t.Fatal(err)
	}
	end(t, r, "tasker: done x\n", true)

	if got := boardCount(t, dir); got != 1 {
		t.Errorf("board has %d commits, want 1", got)
	}
	if got := gitOut(t, dir, "log", "-1", "--format=%B", boardData); got+"\n" != "tasker: done x\n" {
		t.Errorf("message = %q, want %q", got, "tasker: done x")
	}
	raw := gitRaw(t, dir, "cat-file", "commit", boardData)
	if !strings.HasSuffix(raw, "\n\ntasker: done x\n") || strings.HasSuffix(raw, "\n\n") {
		t.Errorf("commit = %q", raw)
	}
	gitOut(t, dir, "fsck", "--strict")
	if !snapshotOf(t, r, id).Closed {
		t.Error("the task is not closed")
	}
}

func TestScopeSingleWriteTakesTheMessage(t *testing.T) {
	dir := newRepo(t, "board")
	r := openRepo(t, dir)
	defer closeRepo(t, r)
	id, err := r.Create("y", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c := boardCount(t, dir)

	begin(t, r)
	setLabels(t, r, id, "urgent")
	end(t, r, "tasker: edit y\n", true)

	if got := boardCount(t, dir); got != c+1 {
		t.Errorf("board has %d commits, want %d", got, c+1)
	}
	if got := gitOut(t, dir, "log", "-1", "--format=%s", boardData); got != "tasker: edit y" {
		t.Errorf("subject = %q", got)
	}
}

func TestEndWithoutWritesWritesNothing(t *testing.T) {
	dir := newRepo(t, "board")
	r := openRepo(t, dir)
	defer closeRepo(t, r)
	if _, err := r.Create("x", "", nil); err != nil {
		t.Fatal(err)
	}
	tip := gitOut(t, dir, "rev-parse", boardData)

	begin(t, r)
	end(t, r, "tasker: x\n", true)

	if got := gitOut(t, dir, "rev-parse", boardData); got != tip {
		t.Errorf("tip moved from %s to %s", tip, got)
	}
}

func TestEndNotOkKeepsSeparateCommits(t *testing.T) {
	dir := newRepo(t, "board")
	r := openRepo(t, dir)
	defer closeRepo(t, r)
	id, err := r.Create("x", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	tip := gitOut(t, dir, "rev-parse", boardData)

	begin(t, r)
	setLabels(t, r, id, "a")
	setLabels(t, r, id, "b")
	end(t, r, "tasker: msg\n", false)

	subjects := boardSubjects(t, dir, tip)
	if len(subjects) != 2 {
		t.Fatalf("new commits = %q, want 2", subjects)
	}
	for _, s := range subjects {
		if s == "tasker: msg" {
			t.Errorf("a commit took the scope's message: %q", subjects)
		}
	}
}

func TestUnsquashableKeepsSeparateCommits(t *testing.T) {
	dir := newRepo(t, "board")
	r := openRepo(t, dir)
	defer closeRepo(t, r)
	id, err := r.Create("x", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	tip := gitOut(t, dir, "rev-parse", boardData)

	begin(t, r)
	setLabels(t, r, id, "a")
	r.Unsquashable()
	setLabels(t, r, id, "b")
	end(t, r, "tasker: msg\n", true)

	subjects := boardSubjects(t, dir, tip)
	if len(subjects) != 2 {
		t.Fatalf("new commits = %q, want 2", subjects)
	}
	for _, s := range subjects {
		if s == "tasker: msg" {
			t.Errorf("a commit took the scope's message: %q", subjects)
		}
	}
}

// TestInterleavedWriterKeepsSeparateCommits is g8/8797cc3: squashing over
// another writer's commit would drop it from the history.
func TestInterleavedWriterKeepsSeparateCommits(t *testing.T) {
	dir := newRepo(t, "board")
	a := create(t, dir, "a")
	b := create(t, dir, "b")
	c0 := gitOut(t, dir, "rev-parse", boardData)

	r1 := openRepo(t, dir)
	defer closeRepo(t, r1)
	r2 := openRepo(t, dir)
	defer closeRepo(t, r2)

	begin(t, r1)
	setLabels(t, r1, a, "a1")
	a1 := gitOut(t, dir, "rev-parse", boardData)
	setLabels(t, r2, b, "b1")
	b1 := gitOut(t, dir, "rev-parse", boardData)
	setLabels(t, r1, a, "a2")
	a2 := gitOut(t, dir, "rev-parse", boardData)
	end(t, r1, "tasker: msg\n", true)

	want := strings.Join([]string{a2, b1, a1}, "\n")
	if got := gitOut(t, dir, "rev-list", c0+".."+boardData); got != want {
		t.Errorf("chain = %q, want %q", got, want)
	}
	for _, s := range boardSubjects(t, dir, c0) {
		if s == "tasker: msg" {
			t.Errorf("a commit took the scope's message")
		}
	}
	r3 := openRepo(t, dir)
	defer closeRepo(t, r3)
	if got := labelsOf(t, r3, b); !sameLabels(got, []string{"b1"}) {
		t.Errorf("labels of b = %v, want [b1]", got)
	}
}

func TestScopeSquashesOnTheFirstWritesParent(t *testing.T) {
	dir := newRepo(t, "board")
	a := create(t, dir, "a")
	b := create(t, dir, "b")

	r1 := openRepo(t, dir)
	defer closeRepo(t, r1)
	r2 := openRepo(t, dir)
	defer closeRepo(t, r2)

	begin(t, r1)
	setLabels(t, r2, b, "b1")
	b1 := gitOut(t, dir, "rev-parse", boardData)
	setLabels(t, r1, a, "a1")
	setLabels(t, r1, a, "a2")
	end(t, r1, "tasker: msg\n", true)

	if got := gitOut(t, dir, "rev-parse", boardData+"^"); got != b1 {
		t.Errorf("tip's parent = %s, want B1 %s", got, b1)
	}
	if got := gitOut(t, dir, "log", "-1", "--format=%s", boardData); got != "tasker: msg" {
		t.Errorf("tip subject = %q", got)
	}
	r3 := openRepo(t, dir)
	defer closeRepo(t, r3)
	if got := labelsOf(t, r3, a); !sameLabels(got, []string{"a1", "a2"}) {
		t.Errorf("labels of a = %v", got)
	}
	if got := labelsOf(t, r3, b); !sameLabels(got, []string{"b1"}) {
		t.Errorf("labels of b = %v", got)
	}
}

func TestBeginRereadsTheAuthor(t *testing.T) {
	dir := newRepo(t, "board")
	r := openRepo(t, dir)
	defer closeRepo(t, r)
	id, err := r.Create("x", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	begin(t, r)
	setLabels(t, r, id, "a")
	end(t, r, "tasker: a\n", true)

	git(t, dir, "config", "user.email", "new@example.com")
	begin(t, r)
	setLabels(t, r, id, "b")
	end(t, r, "tasker: b\n", true)
	if got := gitOut(t, dir, "log", "-1", "--format=%ae", boardData); got != "new@example.com" {
		t.Errorf("author email = %q, want new@example.com", got)
	}

	git(t, dir, "config", "user.email", "newer@example.com")
	setLabels(t, r, id, "c")
	if got := gitOut(t, dir, "log", "-1", "--format=%ae", boardData); got != "newer@example.com" {
		t.Errorf("unscoped author email = %q, want newer@example.com", got)
	}
}

func TestBeginTwiceFails(t *testing.T) {
	dir := newRepo(t, "board")
	r := openRepo(t, dir)
	defer closeRepo(t, r)

	begin(t, r)
	if err := r.Begin(); !errors.Is(err, gitbug.ErrScopeOpen) {
		t.Fatalf("second Begin = %v, want ErrScopeOpen", err)
	}
	end(t, r, "tasker: x\n", true)
	begin(t, r)
	end(t, r, "tasker: x\n", true)
}

func TestScopeIsANoOpOnTheOldStorage(t *testing.T) {
	dir := newRepo(t, "")
	r := openRepo(t, dir)
	defer closeRepo(t, r)

	if err := r.Begin(); err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if _, err := r.Create("x", "", nil); err != nil {
		t.Fatal(err)
	}
	r.Unsquashable()
	warning, err := r.End("tasker: x\n", true)
	if warning != nil || err != nil {
		t.Fatalf("End = %v, %v", warning, err)
	}
	if refExists(t, dir, boardData) {
		t.Error("refs/tasker/data exists on the old storage")
	}
}
