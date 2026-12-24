package render_test

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

func sumTask(alias, id, title string) *task.Task {
	return &task.Task{Alias: alias, ID: id, Title: title}
}

func TestSummarySubjectNamesTasksAsAliasID(t *testing.T) {
	s := render.Summary{Verb: "done", Named: []*task.Task{
		sumTask("y1", "527a4fb99", "A"), sumTask("z5", "1e2f3a4bb", "B"),
	}}
	if got, want := s.Message(), "tasker: done y1/527a4fb z5/1e2f3a4\n"; got != want {
		t.Errorf("Message = %q, want %q", got, want)
	}
}

func TestSummaryMoreThanThreeNamed(t *testing.T) {
	var named []*task.Task
	for _, a := range []string{"a1", "b2", "c3", "d4", "e5"} {
		named = append(named, sumTask(a, a+"00000000", "T "+a))
	}
	got := render.Summary{Verb: "done", Named: named}.Message()
	subject, body, _ := strings.Cut(got, "\n\n")
	if want := "tasker: done a1/a100000 b2/b200000 c3/c300000 (+2 more)"; subject != want {
		t.Errorf("subject = %q, want %q", subject, want)
	}
	want := "a1/a100000 T a1\nb2/b200000 T b2\nc3/c300000 T c3\nd4/d400000 T d4\ne5/e500000 T e5\n"
	if body != want {
		t.Errorf("body = %q, want %q", body, want)
	}
}

func TestSummaryTargetAndWords(t *testing.T) {
	m := render.Summary{Verb: "move", Named: []*task.Task{sumTask("y1", "527a4fb99", "A")}, Target: "under k5/77de310"}
	if got, want := m.Message(), "tasker: move y1/527a4fb under k5/77de310\n"; got != want {
		t.Errorf("Message = %q, want %q", got, want)
	}
	n := render.Summary{Verb: "new", Words: []string{`"TUI inline title edit"`}}
	if got, want := n.Message(), "tasker: new \"TUI inline title edit\"\n"; got != want {
		t.Errorf("Message = %q, want %q", got, want)
	}
}

func TestSummaryAlsoGroupsGoInTheBody(t *testing.T) {
	s := render.Summary{
		Verb:  "done",
		Named: []*task.Task{sumTask("z5", "1e2f3a4bb", "B")},
		Also:  []render.SummaryGroup{{Label: "also done", Tasks: []*task.Task{sumTask("y1", "527a4fb99", "Parent")}}, {Label: "removed"}},
	}
	if got, want := s.Message(), "tasker: done z5/1e2f3a4\n\nalso done: y1/527a4fb Parent\n"; got != want {
		t.Errorf("Message = %q, want %q", got, want)
	}
}

func TestSummaryTaskWithoutAliasUsesShortID(t *testing.T) {
	s := render.Summary{Verb: "done", Named: []*task.Task{sumTask("", "527a4fb99", "A")}}
	if got, want := s.Message(), "tasker: done 527a4fb\n"; got != want {
		t.Errorf("Message = %q, want %q", got, want)
	}
}

func TestEmptyVerbHasNoMessage(t *testing.T) {
	s := render.Summary{Named: []*task.Task{sumTask("y1", "527a4fb99", "A")}}
	if got := s.Message(); got != "" {
		t.Errorf("Message = %q, want empty", got)
	}
}

// A close that returned a parent to review must not list it as closed (k0);
// for review itself the two are the same thing.
func TestAlsoGroupsTellsReturnedParentsFromClosedOnes(t *testing.T) {
	sub := sumTask("a1", "a100000", "Sub")
	sub.Status = task.StatusDone
	parent := sumTask("b2", "b200000", "Parent")
	parent.Status = task.StatusInReview

	body := func(target task.Status, changed string, also ...*task.Task) string {
		m := render.Summary{Verb: "x", Also: render.AlsoGroups(target, changed, also)}.Message()
		_, body, _ := strings.Cut(m, "\n\n")
		return body
	}
	if got, want := body(task.StatusDone, "finished", sub, parent),
		"also finished: a1/a100000 Sub\nback in review: b2/b200000 Parent\n"; got != want {
		t.Errorf("done body = %q, want %q", got, want)
	}
	if got, want := body(task.StatusInReview, "sent to review", parent),
		"also sent to review: b2/b200000 Parent\n"; got != want {
		t.Errorf("review body = %q, want %q", got, want)
	}
	if got := render.AlsoGroups(task.StatusDone, "finished", nil); got != nil {
		t.Errorf("groups of nothing = %v, want none", got)
	}
}
