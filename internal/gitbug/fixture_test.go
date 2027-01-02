package gitbug

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// The tasks of the stored board (testdata/README.md).
const (
	fixtureSecond   = "12c18f70f4bcd934d5cab6989310c6f8fe64f61a143d591f341bb7b06ead2c0f"
	fixtureCategory = "6aa0ddf7020b13431aee7154e12084771e983ad52f92c2f49fc9c6bf63f3d915"
	fixtureStory    = "7947a9dff0fc744d80367a33c8e655c6689cf2e05b10d095f286c299d3da0968"
	fixtureFirst    = "aa2ef63b04b55bbed496ed05bdf9715e336a436e040fd75d557fa7ec202e4da8"
)

// fixtureSnapshots is how the stored board reads, by id. These values are
// what existing boards mean: fix the code, not them.
func fixtureSnapshots() []task.Snapshot {
	created := time.Unix(1798887394, 0).UTC()
	return []task.Snapshot{
		{
			ID: fixtureSecond, Title: "second subtask", Closed: true, CreatedAt: created,
			Labels: []string{"t:alias:h2", "t:ord:n", "t:parent:" + fixtureStory},
		},
		{
			ID: fixtureCategory, Title: "engine", CreatedAt: created,
			Labels: []string{"t:kind:category", "t:ord:m"},
		},
		{
			ID: fixtureStory, Title: "Keep the board", CreatedAt: created,
			Labels:      []string{"t:alias:d4", "t:cat:" + fixtureCategory, "t:ord:m"},
			Description: "The story's description.\n\nIt has two paragraphs.",
		},
		{
			ID: fixtureFirst, Title: "first subtask, renamed", CreatedAt: created,
			Labels:      []string{"t:alias:z4", "t:ord:m", "t:parent:" + fixtureStory, "keep", "t:status:in-progress", "by-one"},
			Description: "after the edit",
			Comments: []task.Comment{
				{Author: "Fixture One", Body: "a comment by One", At: created},
				{Author: "Fixture Two", Body: "a comment by Two", At: time.Unix(1798887396, 0).UTC()},
				{Author: "Fixture One", Body: "a second comment by One", At: time.Unix(1798887397, 0).UTC()},
			},
		},
	}
}

// loadFixture fetches the stored board into the repository at dir.
func loadFixture(t *testing.T, dir string) {
	t.Helper()
	bundle, err := filepath.Abs(filepath.Join("testdata", "board-git-bug-0.12.0.bundle"))
	if err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "fetch", "--quiet", bundle, boardRefName+":"+boardRefName)
}

// fixtureBoard is a new repository holding the stored board.
func fixtureBoard(t *testing.T) string {
	t.Helper()
	dir := testrepo.New(t)
	loadFixture(t, dir)
	return dir
}

// readSorted is readAll by id, its times in UTC and its empty lists nil.
func readSorted(t *testing.T, dir string) []task.Snapshot {
	t.Helper()
	snaps := slices.Clone(readAll(t, dir))
	for i := range snaps {
		s := &snaps[i]
		s.CreatedAt = s.CreatedAt.UTC()
		var comments []task.Comment
		for _, c := range s.Comments {
			c.At = c.At.UTC()
			comments = append(comments, c)
		}
		s.Comments = comments
	}
	slices.SortFunc(snaps, func(a, b task.Snapshot) int {
		if a.ID < b.ID {
			return -1
		}
		return 1
	})
	return snaps
}

// wantSnapshots compares task by task, so that a failure names the task.
func wantSnapshots(t *testing.T, got, want []task.Snapshot) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%d tasks, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("task %s reads\n  %+v\nwant\n  %+v", want[i].ID, got[i], want[i])
		}
	}
}

func commentOn(t *testing.T, dir, id, body string) {
	t.Helper()
	withRepo(t, dir, func(r *Repo) {
		if err := r.AddComment(id, body); err != nil {
			t.Fatal(err)
		}
	})
}

func TestFixtureBoardReads(t *testing.T) {
	t.Parallel()

	wantSnapshots(t, readSorted(t, fixtureBoard(t)), fixtureSnapshots())
}

// TestFixtureBoardKeepsItsIds writes on the stored board: nothing but the
// comment added may read differently after it.
func TestFixtureBoardKeepsItsIds(t *testing.T) {
	t.Parallel()

	dir := fixtureBoard(t)
	commentOn(t, dir, fixtureFirst, "a new comment")

	got := readSorted(t, dir)
	comments := got[3].Comments
	if len(comments) != 4 || comments[3].Body != "a new comment" || comments[3].Author != "Test User" {
		t.Fatalf("comments = %+v, want the new one last", comments)
	}
	got[3].Comments = comments[:3]
	wantSnapshots(t, got, fixtureSnapshots())
}

// TestFixtureBoardMerges changes one task on two copies of the stored board
// and syncs them: both must hold both comments, in one order.
func TestFixtureBoardMerges(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	loadFixture(t, a)
	loadFixture(t, b)
	commentOn(t, a, fixtureFirst, "from A")
	commentOn(t, b, fixtureFirst, "from B")
	syncOK(t, a)
	wantResult(t, syncOK(t, b), nil, nil, []string{fixtureFirst})
	syncOK(t, a)

	onA, onB := readSorted(t, a), readSorted(t, b)
	wantSnapshots(t, onA, onB)
	comments := onA[3].Comments
	var added []string
	for _, c := range comments[3:] {
		added = append(added, c.Body)
	}
	slices.Sort(added)
	if !slices.Equal(added, []string{"from A", "from B"}) {
		t.Errorf("added comments = %q, want both sides'", added)
	}
	onA[3].Comments = comments[:3]
	wantSnapshots(t, onA, fixtureSnapshots())
}

// fixtureOperations is every change to fixtureFirst, in the order they apply.
// The label by-one and the comment by Two were made at once, with equal clocks:
// their order comes from their ids alone.
var fixtureOperations = []string{
	"*bug.CreateOperation aa2ef63b04b5",
	"*bug.LabelChangeOperation 413431160c28",
	"*bug.AddCommentOperation 8e51b9435512",
	"*bug.LabelChangeOperation d28e0a3db530",
	"*bug.LabelChangeOperation 44ec35f770d7",
	"*bug.SetTitleOperation 985ec85f1b34",
	"*bug.EditCommentOperation ffd2166cd0d8",
	"*bug.LabelChangeOperation 23cd2cc9d5b1",
	"*bug.LabelChangeOperation 1c4c7b17a93b", // by-one
	"*bug.AddCommentOperation c720420fbd70",  // by Two
	"*bug.AddCommentOperation 4a13e110f86a",
}

func TestFixtureBoardKeepsTheMergeOrder(t *testing.T) {
	t.Parallel()

	withRepo(t, fixtureBoard(t), func(r *Repo) {
		cached, err := r.cache.Bugs().Resolve(t.Context(), entity.Id(fixtureFirst))
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, op := range cached.Snapshot().Operations {
			got = append(got, fmt.Sprintf("%T %.12s", op, op.Id()))
		}
		if !slices.Equal(got, fixtureOperations) {
			t.Errorf("operations =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(fixtureOperations, "\n"))
		}
	})
}
