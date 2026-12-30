package gitbug

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// openJournal opens dir's board, closed when the test ends.
func openJournal(t *testing.T, dir string) *Repo {
	t.Helper()
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func journal(t *testing.T, r *Repo, q task.JournalQuery) []task.JournalEntry {
	t.Helper()
	entries, err := r.Journal(q)
	if err != nil {
		t.Fatalf("Journal: %v", err)
	}
	return entries
}

// scoped runs fn as one command committed as subject.
func scoped(t *testing.T, r *Repo, subject string, fn func()) {
	t.Helper()
	if err := r.Begin(); err != nil {
		t.Fatal(err)
	}
	fn()
	if warning, err := r.End(subject+"\n", true); warning != nil || err != nil {
		t.Fatalf("End: %v, %v", warning, err)
	}
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func create(t *testing.T, r *Repo, title string, labels ...string) string {
	t.Helper()
	id, err := r.Create(title, "", labels)
	ok(t, err)
	return id
}

func TestJournalNoBoard(t *testing.T) {
	t.Parallel()

	r := openJournal(t, testrepo.New(t))
	if got := journal(t, r, task.JournalQuery{}); len(got) != 0 {
		t.Errorf("entries = %+v, want none", got)
	}
}

func TestJournalOneCommandIsOneEntryOfNetChanges(t *testing.T) {
	t.Parallel()

	r := openJournal(t, testrepo.New(t))
	a := create(t, r, "Parent", "t:alias:a1")
	b := create(t, r, "Child", "t:alias:b1")
	same := create(t, r, "Untouched in the end")
	scoped(t, r, "tasker: many", func() {
		ok(t, r.SetLabels(b, []string{"t:status:in-progress", "x", "gone"}, nil))
		ok(t, r.SetLabels(b, []string{"t:status:in-review", "t:parent:" + a}, []string{"t:status:in-progress", "gone"}))
		ok(t, r.SetClosed(a, true))
		ok(t, r.SetTitle(same, "Another"))
		ok(t, r.SetTitle(same, "Untouched in the end"))
		ok(t, r.SetDescription(b, "text"))
		ok(t, r.AddComment(b, "one"))
	})

	entries := journal(t, r, task.JournalQuery{})
	if len(entries) != 4 {
		t.Fatalf("got %d entries, want 4: %+v", len(entries), entries)
	}
	e := entries[0]
	if e.Subject != "tasker: many" || e.Author == "" || time.Since(e.At) > time.Hour {
		t.Errorf("entry = %+v", e)
	}
	got := map[string]task.TaskChange{}
	for _, c := range e.Changes {
		got[c.ID] = c
	}
	if len(got) != 2 {
		t.Fatalf("changes = %+v, want those of the parent and the child", e.Changes)
	}
	if c := got[a]; c.Before.Status != task.StatusPending || c.After.Status != task.StatusDone || c.After.Alias != "a1" {
		t.Errorf("parent = %+v", c)
	}
	c := got[b]
	if c.Created || c.Before.Status != task.StatusPending || c.After.Status != task.StatusInReview ||
		c.Before.ParentID != "" || c.After.ParentID != a || c.Comments != 1 ||
		c.Before.Description != "" || c.After.Description != "text" || c.Before.Title != c.After.Title {
		t.Errorf("child = %+v", c)
	}
	if !slices.Equal(c.LabelsAdded, []string{"x"}) || len(c.LabelsRemoved) != 0 {
		t.Errorf("child labels = +%v -%v, want +x alone", c.LabelsAdded, c.LabelsRemoved)
	}

	first := entries[3]
	if len(first.Changes) != 1 || !first.Changes[0].Created || first.Changes[0].After.Title != "Parent" {
		t.Errorf("oldest entry = %+v, want the parent created", first)
	}
}

func TestJournalSelection(t *testing.T) {
	t.Parallel()

	r := openJournal(t, testrepo.New(t))
	a := create(t, r, "A")
	b := create(t, r, "B")
	scoped(t, r, "tasker: both", func() {
		ok(t, r.SetTitle(a, "A2"))
		ok(t, r.SetTitle(b, "B2"))
	})
	ok(t, r.SetTitle(b, "B3"))

	if got := journal(t, r, task.JournalQuery{Count: 2}); len(got) != 2 || got[1].Subject != "tasker: both" {
		t.Errorf("count 2 = %+v", got)
	}
	got := journal(t, r, task.JournalQuery{IDs: []string{a}})
	if len(got) != 2 || got[0].Subject != "tasker: both" || len(got[0].Changes) != 2 {
		t.Errorf("one task = %+v, want its two entries, the shared one whole", got)
	}
	if got := journal(t, r, task.JournalQuery{IDs: []string{a}, Count: 1}); len(got) != 1 || got[0].Subject != "tasker: both" {
		t.Errorf("one task, count 1 = %+v", got)
	}
	if got := journal(t, r, task.JournalQuery{Since: time.Now().Add(time.Hour)}); len(got) != 0 {
		t.Errorf("since later = %+v", got)
	}
	if got := journal(t, r, task.JournalQuery{Since: time.Now().Add(-time.Hour)}); len(got) != 4 {
		t.Errorf("since an hour = %d entries, want 4", len(got))
	}
}

func TestJournalKeepsTheEntriesOfADeletedTask(t *testing.T) {
	t.Parallel()

	r := openJournal(t, testrepo.New(t))
	a := create(t, r, "A")
	ok(t, r.Remove(a))
	got := journal(t, r, task.JournalQuery{})
	if len(got) != 2 {
		t.Fatalf("entries = %+v, want 2", got)
	}
	for _, e := range got {
		if e.Subject == "" || len(e.Changes) != 0 {
			t.Errorf("entry = %+v, want the commit's words alone", e)
		}
	}
}

func TestJournalIgnoresTheUsersGitConfig(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	a := create(t, r, "Naïve")
	ok(t, r.SetTitle(a, "Größer"))
	scoped(t, r, "tasker: größer", func() { ok(t, r.SetLabels(a, []string{"x"}, nil)) })
	want := journal(t, r, task.JournalQuery{})
	for _, kv := range []string{"color.ui=always", "log.showRoot=false", "log.follow=true", "log.showSignature=true",
		"log.decorate=full", "log.date=relative", "format.pretty=oneline", "diff.renames=copies",
		"i18n.logOutputEncoding=ISO-8859-1", "core.abbrev=5", "log.abbrevCommit=true", "diff.noprefix=true"} {
		k, v, _ := strings.Cut(kv, "=")
		runGit(t, dir, "config", k, v)
	}
	for _, q := range []task.JournalQuery{{}, {IDs: []string{a}}} {
		got := journal(t, r, q)
		if len(got) != 3 || len(want) != 3 {
			t.Fatalf("%+v: got %d entries, want %d of 3", q, len(got), len(want))
		}
		for i := range got {
			if got[i].Subject != want[i].Subject || len(got[i].Changes) != 1 || len(want[i].Changes) != 1 {
				t.Errorf("%+v: entry %d = %+v, want %+v", q, i, got[i], want[i])
			}
		}
	}
}

func TestJournalAfterAMergeOfTwoClones(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	x, y := newClone(t, remote), newClone(t, remote)
	id := writeTask(t, x, "Shared")
	sync := func(dir string) {
		t.Helper()
		if _, err := Sync(dir, SyncOptions{Stderr: &strings.Builder{}}); err != nil {
			t.Fatal(err)
		}
	}
	sync(x)
	sync(y)
	change := func(dir, label string) {
		t.Helper()
		r := openJournal(t, dir)
		scoped(t, r, "tasker: "+label, func() { ok(t, r.SetLabels(id, []string{label}, nil)) })
		ok(t, r.Close())
	}
	change(x, "fromx")
	change(y, "fromy")
	sync(x)
	sync(y)

	for _, q := range []task.JournalQuery{{}, {IDs: []string{id}}} {
		got := journal(t, openJournal(t, y), q)
		if len(got) != 3 {
			t.Fatalf("entries = %+v, want the creation and one per clone", got)
		}
		for _, e := range got[:2] {
			label := strings.TrimPrefix(e.Subject, "tasker: ")
			if len(e.Changes) != 1 || !slices.Equal(e.Changes[0].LabelsAdded, []string{label}) {
				t.Errorf("entry %q = %+v, want its own label alone", e.Subject, e.Changes)
			}
		}
	}
}

func TestJournalImportFoldsAndUnfolds(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := gitbugtest.Ticket(t, dir, "Old ticket", "")
	gitbugtest.Close(t, dir, a)
	gitbugtest.Ticket(t, dir, "Other", "")
	importCopy(t, dir)

	r := openJournal(t, dir)
	got := journal(t, r, task.JournalQuery{})
	if len(got) != 1 || got[0].Imported != 2 || len(got[0].Changes) != 0 || !strings.HasPrefix(got[0].Subject, "tasker upgrade: 2 tickets") {
		t.Fatalf("whole board = %+v, want one entry of 2 tasks", got)
	}
	got = journal(t, r, task.JournalQuery{IDs: []string{a}, Count: 20})
	if len(got) != 2 {
		t.Fatalf("one ticket = %+v, want its creation and its closing", got)
	}
	created, closed := false, false
	for _, e := range got {
		if e.Subject != "" || e.Author == "" || e.At.IsZero() || len(e.Changes) != 1 || e.Changes[0].ID != a {
			t.Fatalf("entry = %+v", e)
		}
		created = created || e.Changes[0].Created
		closed = closed || e.Changes[0].Before.Status != e.Changes[0].After.Status
	}
	if !created || !closed {
		t.Errorf("entries = %+v", got)
	}
}

// Two clones that each imported the same tickets bring the same writes twice;
// each is listed once, and those of one second in their own order.
func TestJournalUnfoldsATwiceImportedTaskOnce(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	x, y := newClone(t, remote), newClone(t, remote)
	id := gitbugtest.Ticket(t, x, "Old ticket", "")
	gitbugtest.Close(t, x, id)
	runGit(t, y, "fetch", "-q", x, "refs/bugs/*:refs/bugs/*", "refs/identities/*:refs/identities/*")
	importCopy(t, x)
	importCopy(t, y)
	syncOK(t, x)
	syncOK(t, y)

	got := journal(t, openJournal(t, y), task.JournalQuery{IDs: []string{id}})
	if len(got) != 2 || got[0].Changes[0].Created || !got[1].Changes[0].Created {
		t.Errorf("entries = %+v, want the closing and then the creation", got)
	}
	if got := journal(t, openJournal(t, y), task.JournalQuery{IDs: []string{id}, Count: 1}); len(got) != 1 || got[0].Changes[0].Created {
		t.Errorf("the newest = %+v, want the closing", got)
	}
}

// A partial merge has one parent, but it is no command either.
func TestJournalHidesAPartialMerge(t *testing.T) {
	t.Parallel()

	_, _, b, _, _, _ := failedMerge(t)
	for _, e := range journal(t, openJournal(t, b), task.JournalQuery{}) {
		if strings.HasPrefix(e.Subject, "Merge ") {
			t.Errorf("entry %+v", e)
		}
	}
}

// A command's change leaves out what another clone's write, ordered between
// its operations, did.
func TestNetSkipsForeignOperations(t *testing.T) {
	t.Parallel()

	r := openJournal(t, testrepo.New(t))
	id := create(t, r, "A")
	ok(t, r.SetLabels(id, []string{"mine"}, nil))
	ok(t, r.SetLabels(id, []string{"theirs", "t:status:in-progress"}, nil))
	ok(t, r.SetTitle(id, "B"))
	j, err := r.newJournalReader(t.Context())
	ok(t, err)
	last := len(j.task(id).ops) - 1
	c := j.task(id).net(id, []int{last, last - 2})
	if !slices.Equal(c.LabelsAdded, []string{"mine"}) || c.Before.Status != c.After.Status ||
		c.Before.Title != "A" || c.After.Title != "B" {
		t.Errorf("net = %+v, want the label mine and the title alone", c)
	}
}

func TestJournalFileLabels(t *testing.T) {
	t.Parallel()

	img := func(number int, hash, name string) string {
		return task.File{Number: number, Hash: strings.Repeat(hash, 40), Format: "png", Width: 3, Height: 2, Bytes: 9, Added: time.Unix(5, 0), Name: name}.Label()
	}
	r := openJournal(t, testrepo.New(t))
	id := create(t, r, "A", img(1, "a", ""))
	scoped(t, r, "tasker: files", func() {
		ok(t, r.SetLabels(id, []string{img(3, "c", ""), img(2, "b", "x.png"), img(4, "d", ""), "x"}, nil))
		ok(t, r.SetLabels(id, []string{img(2, "b", "y.png")}, []string{img(1, "a", ""), img(2, "b", "x.png"), img(4, "d", "")}))
	})
	ok(t, r.SetLabels(id, []string{"t:file:broken"}, nil))
	ok(t, r.SetLabels(id, nil, []string{img(3, "c", "")}))

	entries := journal(t, r, task.JournalQuery{})
	if len(entries) != 4 {
		t.Fatalf("got %d entries, want 4: %+v", len(entries), entries)
	}
	for i, want := range []struct{ labels, added, removed []string }{
		{removed: []string{img(3, "c", "")}},
		{}, // the broken record is hidden, as on the board
		{labels: []string{"x"}, added: []string{img(2, "b", "y.png"), img(3, "c", "")}, removed: []string{img(1, "a", "")}},
		{added: []string{img(1, "a", "")}},
	} {
		var c task.TaskChange
		if len(entries[i].Changes) > 0 {
			c = entries[i].Changes[0]
		}
		if !slices.Equal(c.FilesAdded, want.added) || !slices.Equal(c.FilesRemoved, want.removed) ||
			!slices.Equal(c.LabelsAdded, want.labels) || len(c.LabelsRemoved) != 0 {
			t.Errorf("entry %d = %+v, want files +%v -%v and labels +%v", i, c, want.added, want.removed, want.labels)
		}
		if (len(entries[i].Changes) == 0) != (i == 1) {
			t.Errorf("entry %d has %d changes", i, len(entries[i].Changes))
		}
	}
}

// A step that marks files says which by the numbers they had then; a mark that
// covers none is hidden.
func TestJournalCleanedFiles(t *testing.T) {
	t.Parallel()

	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	r := openJournal(t, testrepo.New(t))
	id := create(t, r, "A", fileLabel(1, a, 5, ""), fileLabel(2, b, 5, ""), fileLabel(3, a, 5, ""), fileLabel(4, a, 6, ""), fileLabel(5, a, 4, ""))
	ok(t, r.SetLabels(id, []string{markLabel(a, 5)}, nil))
	ok(t, r.SetLabels(id, []string{markLabel(b, 4)}, nil))
	ok(t, r.SetLabels(id, []string{fileLabel(7, a, 5, "")}, []string{fileLabel(1, a, 5, "")}))
	ok(t, r.SetLabels(id, nil, []string{markLabel(a, 5)}))

	entries := journal(t, r, task.JournalQuery{})
	if len(entries) != 5 {
		t.Fatalf("got %d entries, want 5: %+v", len(entries), entries)
	}
	for i, want := range [][]int{nil, nil, nil, {1, 3}, nil} {
		var got []int
		for _, c := range entries[i].Changes {
			got = append(got, c.FilesCleaned...)
			if len(c.LabelsAdded)+len(c.LabelsRemoved) != 0 {
				t.Errorf("entry %d shows labels: %+v", i, c)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("entry %d cleaned up %v, want %v", i, got, want)
		}
	}
}
