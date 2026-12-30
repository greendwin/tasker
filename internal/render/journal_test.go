package render_test

import (
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

func state(alias, title string, st task.Status) task.JournalState {
	return task.JournalState{Alias: alias, Title: title, Status: st}
}

func journalBoard() *task.Board {
	return task.NewBoard([]task.Snapshot{
		{ID: "aaaaaaa1111", Title: "Story", Labels: []string{"t:alias:a1"}},
		{ID: "ccccccc1111", Title: "bugs", Labels: []string{"t:kind:category"}},
	})
}

func TestJournalLayout(t *testing.T) {
	t.Parallel()

	at := func(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 5, 0, 0, time.Local) }
	todo := task.TaskChange{ID: "ddddddd1111", Before: state("d1", "One", task.StatusPending),
		After: state("d1", "One", task.StatusPending), LabelsAdded: []string{"todo"}}
	parent := task.TaskChange{ID: "aaaaaaa1111", Before: state("a1", "Story", task.StatusInProgress), After: state("a1", "Story", task.StatusInReview)}
	child := task.TaskChange{ID: "eeeeeee1111", Before: state("e1", "Child", task.StatusPending), After: state("e1", "Child", task.StatusInReview)}
	entries := []task.JournalEntry{
		{At: at(27, 10), Author: "Me", Subject: "tasker: todo d1/ddddddd", Changes: []task.TaskChange{todo}},
		{At: at(27, 9), Author: "Me", Subject: "tasker: review e1/eeeeeee", Changes: []task.TaskChange{parent, child}},
		{At: at(26, 9), Author: "Me", Subject: "tasker: delete f1/fffffff"},
	}
	want := `2026-12-27
  10:05  todo d1/ddddddd
           One · +todo
  09:05  review e1/eeeeeee
           e1/eeeeeee  Child · pending → in-review
           a1/aaaaaaa  Story · in-progress → in-review

2026-12-26
  09:05  delete f1/fffffff
`
	if got := render.Journal(journalBoard(), entries, false, render.Options{}); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := render.Journal(journalBoard(), entries, true, render.Options{}); !strings.Contains(got, "           d1/ddddddd  One · +todo\n") {
		t.Errorf("with refs, got\n%s", got)
	}
	entries[1].Author = "You"
	if got := render.Journal(journalBoard(), entries, false, render.Options{}); !strings.Contains(got, "todo d1/ddddddd  (Me)\n") || !strings.Contains(got, "review e1/eeeeeee  (You)\n") {
		t.Errorf("with two authors, got\n%s", got)
	}
	if got := render.Journal(journalBoard(), nil, false, render.Options{}); got != "No journal entries.\n" {
		t.Errorf("empty = %q", got)
	}
}

func TestJournalChanges(t *testing.T) {
	t.Parallel()

	base := state("d1", "One", task.StatusPending)
	with := func(f func(*task.JournalState)) task.JournalState { s := base; f(&s); return s }
	change := func(after task.JournalState) task.TaskChange {
		return task.TaskChange{ID: "ddddddd1111", Before: base, After: after}
	}
	created := change(with(func(s *task.JournalState) { s.ParentID = "aaaaaaa1111"; s.Description = "text"; s.Ord = "m" }))
	created.Created, created.Before = true, task.JournalState{}
	many := change(base)
	many.LabelsAdded, many.LabelsRemoved, many.Comments = []string{"x", "y"}, []string{"z"}, 2
	category := task.TaskChange{ID: "ccccccc1111", Before: task.JournalState{Title: "bugs", Category: true},
		After: task.JournalState{Title: "bugs", Category: true, Status: task.StatusDone}}
	long := strings.Repeat("long ", 30)

	for name, tc := range map[string]struct {
		c    task.TaskChange
		want string
	}{
		"rename":        {change(with(func(s *task.JournalState) { s.Title = "Two" })), `Two · was "One"`},
		"alias alone":   {change(with(func(s *task.JournalState) { s.Alias = "" })), "One · alias d1 → none"},
		"parent":        {change(with(func(s *task.JournalState) { s.ParentID = "aaaaaaa1111" })), "One · parent none → a1/aaaaaaa"},
		"parent gone":   {change(with(func(s *task.JournalState) { s.ParentID = "9999999999" })), "One · parent none → 9999999"},
		"category":      {change(with(func(s *task.JournalState) { s.Cat = "ccccccc1111" })), "One · category none → bugs"},
		"description":   {change(with(func(s *task.JournalState) { s.Description = "secret" })), "One · description edited"},
		"order":         {change(with(func(s *task.JournalState) { s.Ord = "m" })), "One · reordered"},
		"order besides": {change(with(func(s *task.JournalState) { s.Ord = "m"; s.Status = task.StatusDone })), "One · pending → done"},
		"created":       {created, "One · created · parent a1/aaaaaaa"},
		"labels":        {many, "One · +x · +y · -z · 2 comments added"},
		"deleted cat":   {category, "category bugs · deleted"},
		"control":       {change(with(func(s *task.JournalState) { s.Title = "T\x1b[31m\nwo" })), `T[31m wo · was "One"`},
		"long":          {change(with(func(s *task.JournalState) { s.Title = long })), long[:51] + `… · was "One"`},
	} {
		got := render.Journal(journalBoard(), []task.JournalEntry{{At: time.Now(), Subject: "tasker: x ddddddd",
			Changes: []task.TaskChange{tc.c}}}, false, render.Options{})
		lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
		if len(lines) != 3 || strings.TrimLeft(lines[2], " ") != tc.want {
			t.Errorf("%s: got\n%s\nwant %q", name, got, tc.want)
		}
	}
}

func TestJournalFiles(t *testing.T) {
	t.Parallel()

	img := func(number int, hash, name string) string {
		return task.File{Number: number, Hash: strings.Repeat(hash, 40), Format: "png", Width: 3, Height: 2, Bytes: 9, Added: time.Unix(5, 0), Name: name}.Label()
	}
	base := state("d1", "One", task.StatusPending)
	for name, tc := range map[string]struct {
		created        bool
		added, removed []string
		cleaned        []int
		want           string
	}{
		"cleaned up": {cleaned: []int{2, 10}, want: "One · file 2 cleaned up · file 10 cleaned up"},
		"renamed and cleaned up": {added: []string{img(1, "a", "y.png")}, removed: []string{img(1, "a", "x.png")},
			cleaned: []int{1}, want: "One · file 1 renamed · file 1 cleaned up"},
		"added":    {added: []string{img(1, "a", "")}, want: "One · file 1 added"},
		"removed":  {removed: []string{img(1, "a", "")}, want: "One · file 1 removed"},
		"replaced": {added: []string{img(1, "b", "x.png")}, removed: []string{img(1, "a", "x.png")}, want: "One · file 1 replaced"},
		"renamed":  {added: []string{img(1, "a", "y.png")}, removed: []string{img(1, "a", "x.png")}, want: "One · file 1 renamed"},
		"replaced by the same picture": {
			added:   []string{strings.Replace(img(1, "a", "x.png"), ":5:", ":6:", 1)}, // attached later
			removed: []string{img(1, "a", "x.png")},
			want:    "One · file 1 replaced",
		},
		"by number": {
			added:   []string{img(10, "a", ""), img(2, "b", ""), img(3, "c", "y.png")},
			removed: []string{img(1, "d", ""), img(2, "e", ""), img(3, "c", "")},
			want:    "One · file 1 removed · file 2 replaced · file 3 renamed · file 10 added",
		},
		"with a new task": {created: true, added: []string{img(1, "a", "")}, want: "One · created · file 1 added"},
		"broken record":   {added: []string{"t:file:9:\x1b[31m", img(1, "a", "")}, want: "One · file 1 added"},
	} {
		c := task.TaskChange{ID: "ddddddd1111", Created: tc.created, Before: base, After: base,
			FilesAdded: tc.added, FilesRemoved: tc.removed, FilesCleaned: tc.cleaned}
		if tc.created {
			c.Before = task.JournalState{}
		}
		got := render.Journal(journalBoard(), []task.JournalEntry{{At: time.Now(), Subject: "tasker: x ddddddd",
			Changes: []task.TaskChange{c}}}, false, render.Options{})
		lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
		if len(lines) != 3 || strings.TrimLeft(lines[2], " ") != tc.want {
			t.Errorf("%s: got\n%s\nwant %q", name, got, tc.want)
		}
	}
}

// A new task that took over an alias or made room in the order says nothing of
// the other tasks it touched but their number.
func TestJournalSideEffects(t *testing.T) {
	t.Parallel()

	made := task.TaskChange{ID: "ddddddd1111", Created: true, After: state("d1", "One", task.StatusPending)}
	lost := task.TaskChange{ID: "eeeeeee1111", Before: state("d1", "Old", task.StatusDone), After: state("", "Old", task.StatusDone)}
	moved := func(id string) task.TaskChange {
		c := task.TaskChange{ID: id, Before: state("", "M", task.StatusPending), After: state("", "M", task.StatusPending)}
		c.After.Ord = "m"
		return c
	}
	got := render.Journal(journalBoard(), []task.JournalEntry{{At: time.Now(), Subject: "tasker: new d1/ddddddd",
		Changes: []task.TaskChange{lost, moved("fffffff1111"), made, moved("9999999111")}}}, false, render.Options{})
	want := "\n           One · created\n           (2 tasks reordered)\n"
	if !strings.HasSuffix(got, "new d1/ddddddd"+want) {
		t.Errorf("got\n%s\nwant it to end in\n%s", got, want)
	}
}

func TestJournalHeadlines(t *testing.T) {
	t.Parallel()

	c := task.TaskChange{ID: "ddddddd1111", Before: state("d1", "One", task.StatusPending), After: state("d1", "One", task.StatusDone)}
	made := task.TaskChange{ID: "eeeeeee1111", Created: true, After: state("", "Two", task.StatusPending)}
	for _, tc := range []struct {
		e    task.JournalEntry
		want string
	}{
		{task.JournalEntry{Subject: "tasker: bugs ddddddd", Changes: []task.TaskChange{c}}, "change d1/ddddddd"},
		{task.JournalEntry{Subject: "tasker: bugs eeeeeee", Changes: []task.TaskChange{made}}, "new eeeeeee"},
		{task.JournalEntry{Changes: []task.TaskChange{c}}, "change d1/ddddddd"},
		{task.JournalEntry{Subject: "tasker: bugs ddddddd"}, "bugs ddddddd"},
		{task.JournalEntry{Subject: "tasker: 2 bugs", Changes: []task.TaskChange{c, made}}, "change d1/ddddddd eeeeeee"},
		{task.JournalEntry{Subject: "tasker: heal", Changes: []task.TaskChange{c}}, "heal"},
		{task.JournalEntry{Subject: "tasker upgrade: 279 tasks, 1 identities from the old storage", Imported: 279}, "upgrade: 279 tasks, 1 identities from the old storage"},
		{task.JournalEntry{Subject: "tasker: upgrade .tasker", Imported: 1}, "upgrade .tasker (1 task)"},
	} {
		tc.e.At = time.Now()
		got := render.Journal(journalBoard(), []task.JournalEntry{tc.e}, false, render.Options{})
		if line := strings.Split(got, "\n")[1]; line[9:] != tc.want {
			t.Errorf("%q: headline %q, want %q", tc.e.Subject, line[9:], tc.want)
		}
	}
}
