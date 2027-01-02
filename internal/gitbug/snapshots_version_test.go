package gitbug

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/entities/bug"
	"github.com/greendwin/tasker/internal/gitbug/engine/entities/identity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

	"github.com/greendwin/tasker/internal/task"
)

const raiseTheNumber = "a snapshots file an older build wrote is now read wrong: " +
	"raise the number in snapshotsFile (" + snapshotsFile + "), then change what this test expects"

// The same history must read the same as long as snapshotsFile keeps its
// number: the file of an older build is served as it is.
func TestSnapshotsFileNumberCoversWhatAHistoryReadsAs(t *testing.T) {
	t.Parallel()

	repo := repository.NewMockRepo()
	ann, err := identity.NewIdentity(repo, "Ann", "ann@example.com")
	ok(t, err)
	bob, err := identity.NewIdentityFull(repo, "Bob", "bob@example.com", "bobby", "", nil)
	ok(t, err)

	b, _, err := bug.Create(ann, 1000, "First title", "first text", nil, nil)
	ok(t, err)
	labels := func(at int64, add, remove []string) {
		t.Helper()
		_, err := bug.ForceChangeLabels(b, ann, at, add, remove, nil)
		ok(t, err)
	}
	labels(1010, []string{"z", "t:status:in-progress", "again"}, nil)
	_, _, err = bug.AddComment(b, bob, 1020, "one", nil, nil)
	ok(t, err)
	_, two, err := bug.AddComment(b, ann, 1030, "two\n\nmore", nil, nil)
	ok(t, err)
	labels(1040, []string{"a"}, []string{"again"})
	labels(1050, []string{"again"}, []string{"t:status:in-progress"})
	_, _, err = bug.EditCreateComment(b, ann, 1060, "second text", nil, nil)
	ok(t, err)
	_, _, err = bug.EditComment(b, ann, 1070, two.Id(), "two, edited", nil, nil)
	ok(t, err)
	_, err = bug.SetTitle(b, ann, 1080, "Second title", nil)
	ok(t, err)
	_, err = bug.Close(b, bob, 1090, nil)
	ok(t, err)

	want := task.Snapshot{
		ID:          b.Id().String(),
		Title:       "Second title",
		Closed:      true,
		Labels:      []string{"z", "a", "again"},
		Description: "second text",
		CreatedAt:   time.Unix(1000, 0),
		Comments: []task.Comment{
			{Author: "Bob (bobby)", Body: "one", At: time.Unix(1020, 0)},
			{Author: "Ann", Body: "two, edited", At: time.Unix(1030, 0)},
		},
	}
	if got := toTaskSnapshot(b.Compile()); !reflect.DeepEqual(got, want) {
		t.Errorf("%s\ngot  %+v\nwant %+v", raiseTheNumber, got, want)
	}
}

func TestSnapshotsFileNumberCoversItsFormat(t *testing.T) {
	t.Parallel()

	var got []string
	for _, of := range []any{keptSnapshots{}, keptSnapshot{}} {
		for _, f := range reflect.VisibleFields(reflect.TypeOf(of)) {
			got = append(got, fmt.Sprintf("%T.%s %s", of, f.Name, f.Type))
		}
	}
	want := []string{
		"gitbug.keptSnapshots.Authors string",
		"gitbug.keptSnapshots.Tasks []gitbug.keptSnapshot",
		"gitbug.keptSnapshot.Head string",
		"gitbug.keptSnapshot.ID string",
		"gitbug.keptSnapshot.Title string",
		"gitbug.keptSnapshot.Closed bool",
		"gitbug.keptSnapshot.Labels []string",
		"gitbug.keptSnapshot.Description string",
		"gitbug.keptSnapshot.CreatedAt int64",
		"gitbug.keptSnapshot.CommentAuthors []string",
		"gitbug.keptSnapshot.CommentBodies []string",
		"gitbug.keptSnapshot.CommentTimes []int64",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s\ngot  %q\nwant %q", raiseTheNumber, got, want)
	}
}
