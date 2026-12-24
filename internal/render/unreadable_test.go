package render_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

const (
	stubS1 = "a1b2c3d4e5f60000000000000000000000000001"
	stubS2 = "b1b2c3d4e5f60000000000000000000000000002"
	stubS3 = "c1b2c3d4e5f60000000000000000000000000003"
	idK    = "8k1kkkk0000000000000000000000000000000k1"
	idF    = "9f1ffff0000000000000000000000000000000f1"
)

// unreadableBoard: a categorized story, an uncategorized one, newer stubs S1
// (child K) and S2 (story F filed under it) and damaged S3.
func unreadableBoard(t *testing.T, reason string) *task.Board {
	t.Helper()
	specs := []taskSpec{
		{id: idAB1, alias: "ab1", title: "Build authentication", ord: "a", cat: "backend", status: task.StatusInProgress},
		{id: idBH2, alias: "bh2", title: "Rate limiting", ord: "b", status: task.StatusPending},
		{id: idK, alias: "k1", title: "Kid", parent: stubS1, ord: "a", status: task.StatusPending},
		{id: idF, alias: "f1", title: "Filed", ord: "c", cat: stubS2, status: task.StatusPending},
	}
	snaps := make([]task.Snapshot, 0, len(specs))
	for _, s := range specs {
		var labels []string
		labels = append(labels, task.AliasPrefix+s.alias, task.OrdPrefix+s.ord)
		if s.parent != "" {
			labels = append(labels, task.ParentPrefix+s.parent)
		}
		if s.cat != "" {
			labels = append(labels, task.CatPrefix+s.cat)
		}
		snaps = append(snaps, task.Snapshot{ID: s.id, Title: s.title, Labels: labels})
	}
	return task.NewBoardWith(snaps, []task.Unreadable{
		{ID: stubS3, Reason: reason},
		{ID: stubS1, Newer: true},
		{ID: stubS2, Newer: true},
	})
}

func TestListDrawsTheUnreadableGroupLast(t *testing.T) {
	b := unreadableBoard(t, "")
	got := render.List(b, render.Options{})
	tail := pad("needs a newer tasker", "3 tasks") + "\n" +
		"  ?? " + stubS1[:7] + "\n" +
		"    k1: Kid\n" +
		"  ?? " + stubS2[:7] + "\n" +
		"    f1: Filed\n" +
		"  ?? " + stubS3[:7] + " cannot be read\n"
	if !strings.HasSuffix(got, "\n"+tail) {
		t.Fatalf("tail mismatch:\n%s", got)
	}
	if i := strings.Index(got, "(uncategorized)"); i < 0 || i > strings.Index(got, "needs a newer tasker") {
		t.Fatalf("group not after (uncategorized):\n%s", got)
	}
	if strings.Count(got, "f1: Filed") != 1 {
		t.Fatalf("filed story drawn more than once:\n%s", got)
	}
}

func TestUnreadableGroupInListAllAndLines(t *testing.T) {
	b := unreadableBoard(t, "")
	all := render.ListAll(b, render.Options{})
	if !strings.Contains(all, pad("needs a newer tasker", "3 tasks")+"\n  ?? "+stubS1[:7]+"\n") {
		t.Fatalf("ListAll:\n%s", all)
	}
	ls := render.Lines(b, render.Visibility{TUI: true, Folded: map[string]bool{}}, render.Options{})
	var n int
	for _, l := range ls {
		if l.Cat == task.UnreadableGroup {
			n++
		}
	}
	// header + 3 stubs + K + F
	if n != 6 {
		t.Fatalf("want 6 lines in the group, got %d: %+v", n, ls)
	}
	if ls[len(ls)-6].Text != "▾ needs a newer tasker" {
		t.Fatalf("header: %q", ls[len(ls)-6].Text)
	}
}

func TestNoUnreadableGroupWithoutStubs(t *testing.T) {
	if got := render.List(fixtureBoard(t), render.Options{}); strings.Contains(got, "needs a newer tasker") {
		t.Fatalf("group drawn without stubs:\n%s", got)
	}
}

func TestViewOfAStub(t *testing.T) {
	b := unreadableBoard(t, "boom")
	got := render.View(b, b.Tasks[stubS1], render.Options{})
	want := "?? " + stubS1[:7] + ": needs a newer tasker\n\nSubtasks:\n  k1: Kid\n"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if got := render.View(b, b.Tasks[stubS3], render.Options{}); got != "?? "+stubS3[:7]+": cannot be read: boom\n" {
		t.Fatalf("damaged: %q", got)
	}
	b = unreadableBoard(t, "")
	if got := render.View(b, b.Tasks[stubS3], render.Options{}); got != "?? "+stubS3[:7]+": cannot be read\n" {
		t.Fatalf("damaged no reason: %q", got)
	}
}

func TestUnreadableWarnings(t *testing.T) {
	mk := func(u ...task.Unreadable) *task.Board { return task.NewBoardWith(nil, u) }
	cases := []struct {
		b    *task.Board
		want []string
	}{
		{mk(task.Unreadable{ID: stubS1, Newer: true}, task.Unreadable{ID: stubS2, Newer: true}, task.Unreadable{ID: stubS3, Reason: "bad"}),
			[]string{"2 tasks need a newer tasker", "task " + stubS3[:7] + " cannot be read: bad"}},
		{mk(task.Unreadable{ID: stubS1, Newer: true}), []string{"1 task needs a newer tasker"}},
		{mk(task.Unreadable{ID: stubS3}), []string{"task " + stubS3[:7] + " cannot be read"}},
		{mk(), nil},
	}
	for _, c := range cases {
		if got := render.UnreadableWarnings(c.b); !reflect.DeepEqual(got, c.want) {
			t.Errorf("got %q want %q", got, c.want)
		}
	}
}

func TestUnreadableStatus(t *testing.T) {
	mk := func(u ...task.Unreadable) *task.Board { return task.NewBoardWith(nil, u) }
	n := func(id string) task.Unreadable { return task.Unreadable{ID: id, Newer: true} }
	cases := []struct {
		b    *task.Board
		want string
	}{
		{mk(n(stubS1), n(stubS2), task.Unreadable{ID: stubS3}), "2 tasks need a newer tasker; 1 cannot be read"},
		{mk(n(stubS1)), "1 task needs a newer tasker"},
		{mk(), ""},
	}
	for _, c := range cases {
		if got := render.UnreadableStatus(c.b); got != c.want {
			t.Errorf("got %q want %q", got, c.want)
		}
	}
}

func TestContextShowsAStoryFiledUnderAStub(t *testing.T) {
	b := unreadableBoard(t, "")
	got := render.Context(b, []*task.Task{b.Tasks[idF]}, render.Options{})
	for _, w := range []string{"needs a newer tasker", "?? " + stubS2[:7], "f1: Filed"} {
		if !strings.Contains(got, w) {
			t.Fatalf("missing %q:\n%s", w, got)
		}
	}
}

func TestStubAnnotationCountsFiledStories(t *testing.T) {
	b := unreadableBoard(t, "")
	got := render.ListAll(b, render.Options{})
	if !strings.Contains(got, "?? "+stubS1[:7]) {
		t.Fatal(got)
	}
	// all drawn: no "(+N subtasks)" on S2, whose only content is the filed story
	if strings.Contains(got, "(+") {
		t.Fatalf("unexpected annotation:\n%s", got)
	}
	got = render.List(b, render.Options{})
	if strings.Contains(got, "(+") {
		t.Fatalf("unexpected annotation:\n%s", got)
	}
}

// filedReviewBoard: story F filed under newer stub S2, with subtask K in
// review.
func filedReviewBoard() *task.Board {
	snaps := []task.Snapshot{
		{ID: idF, Title: "Filed", Labels: []string{task.AliasPrefix + "f1", task.OrdPrefix + "a", task.CatPrefix + stubS2}},
		{ID: idK, Title: "Kid", Labels: []string{task.AliasPrefix + "k1", task.OrdPrefix + "a",
			task.ParentPrefix + idF, task.StatusPrefix + "in-review"}},
	}
	return task.NewBoardWith(snaps, []task.Unreadable{{ID: stubS2, Newer: true}})
}

func TestReviewSetShowsAStoryFiledUnderAStub(t *testing.T) {
	b := filedReviewBoard()
	if b.Tasks[idK].Status != task.StatusInReview {
		t.Fatalf("fixture: K = %v", b.Tasks[idK].Status)
	}
	set := render.ReviewSet(b)
	got := render.Subset(b, set, func(t *task.Task) bool { return set[t.ID] }, false, render.Options{})
	for _, w := range []string{"?? " + stubS2[:7], "f1: Filed", "**review** Kid"} {
		if !strings.Contains(got, w) {
			t.Fatalf("missing %q:\n%s", w, got)
		}
	}
}

func TestSubtreeSetShowsAStoryFiledUnderAStub(t *testing.T) {
	b := filedReviewBoard()
	for name, root := range map[string]string{"story": idF, "stub": stubS2} {
		got := render.Subset(b, render.SubtreeSet(b, []*task.Task{b.Tasks[root]}, false), render.FilterFor(false), false, render.Options{})
		for _, w := range []string{"?? " + stubS2[:7], "f1: Filed", "**review** Kid"} {
			if !strings.Contains(got, w) {
				t.Errorf("%s: missing %q:\n%s", name, w, got)
			}
		}
	}
}

func TestContextOfASubtaskOfAFiledStory(t *testing.T) {
	b := filedReviewBoard()
	got := render.Context(b, []*task.Task{b.Tasks[idK]}, render.Options{})
	want := "\n" +
		pad("needs a newer tasker", "1 task") + "\n" +
		pad("  ?? "+stubS2[:7], "") + "\n" +
		pad("    f1: Filed", "") + "\n" +
		pad("      k1: [~] **review** Kid", "") + "\n"
	diffLines(t, got, want)
}

func TestStubRowDimmedInColor(t *testing.T) {
	b := unreadableBoard(t, "")
	label := "?? " + stubS1[:7]
	dim := render.NewStyles(true).Done(label)
	if dim == label {
		t.Fatal("the done style adds no escape sequence")
	}
	got := render.ListAll(b, render.Options{Color: true})
	if !strings.Contains(got, dim) {
		t.Errorf("the stub row is not drawn in the done style %q:\n%q", dim, got)
	}
	plain := render.ListAll(b, render.Options{})
	if strings.Contains(plain, "\x1b") {
		t.Errorf("plain output carries escapes: %q", plain)
	}
}
