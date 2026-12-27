package cli_test

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

func TestJournalCommand(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	if got := mustRun(t, dir, "journal"); got != "No journal entries.\n" {
		t.Errorf("without a board = %q", got)
	}
	story, _ := newTask(t, dir, "Story")
	sub := refOf(t, mustRun(t, dir, "add", story, "Sub"), "added")
	other, _ := newTask(t, dir, "Other")
	mustRun(t, dir, "start", sub)
	mustRun(t, dir, "done", other)

	all := mustRun(t, dir, "journal")
	if n := strings.Count(all, "\n  "); n < 9 || strings.Contains(all, "(") {
		t.Errorf("journal =\n%s\nwant 5 entries with their changes and no author", all)
	}
	if i, j := strings.Index(all, "done "+other), strings.Index(all, "start "); i < 0 || j < i {
		t.Errorf("journal =\n%s\nwant the newest first", all)
	}
	if !strings.Contains(all, "Sub · pending → in-progress") || !strings.Contains(all, "Sub · created · parent "+story) {
		t.Errorf("journal =\n%s\nlacks a change", all)
	}

	got := mustRun(t, dir, "journal", story)
	if strings.Contains(got, "Other") || !strings.Contains(got, "start ") || !strings.Contains(got, "Story · created") {
		t.Errorf("journal of the story =\n%s\nwant it and its subtask alone", got)
	}
	if got := mustRun(t, dir, "journal", "-n", "1"); !strings.Contains(got, "done ") || strings.Contains(got, "start ") {
		t.Errorf("-n 1 =\n%s", got)
	}
	if got := mustRun(t, dir, "journal", "--since", "1h"); got != all {
		t.Errorf("--since 1h =\n%s\nwant all\n%s", got, all)
	}
	if got := mustRun(t, dir, "journal", "--since", "2099-01-01"); got != "No journal entries.\n" {
		t.Errorf("--since the future = %q", got)
	}
}

// A command that changes several tasks is one entry naming each.
func TestJournalCascade(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	story, _ := newTask(t, dir, "Story")
	sub := refOf(t, mustRun(t, dir, "add", story, "Sub"), "added")
	mustRun(t, dir, "review", sub, story)
	mustRun(t, dir, "start", sub)
	got := mustRun(t, dir, "journal", "-n", "1")
	if !strings.Contains(got, "Sub · in-review → in-progress") || !strings.Contains(got, story+"  Story · in-review → in-progress") {
		t.Errorf("journal =\n%s\nwant the parent pulled back in the same entry", got)
	}
}

func TestJournalDefaultCount(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ref, _ := newTask(t, dir, "Task")
	for range 11 {
		mustRun(t, dir, "todo", ref)
		mustRun(t, dir, "untodo", ref)
	}
	if n := strings.Count(mustRun(t, dir, "journal"), "todo "+ref); n != 20 {
		t.Errorf("%d entries, want 20", n)
	}
	if n := strings.Count(mustRun(t, dir, "journal", "--since", "1d"), "todo "+ref); n != 22 {
		t.Errorf("--since gives %d entries, want 22", n)
	}
}

func TestJournalRefusals(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	newTask(t, dir, "Task")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--since", "yesterday"}, "30m, 12h, 3d or 2w"},
		{[]string{"--since", ""}, "2026-12-20"},
		{[]string{"-n", "0"}, "at least 1"},
		{[]string{"zz99"}, "zz99"},
	} {
		out, errOut, code := run(t, dir, append([]string{"journal"}, tc.args...)...)
		if code != 1 || out != "" || !strings.Contains(errOut, tc.want) {
			t.Errorf("journal %q: exit %d, out %q, err %q; want an error with %q", tc.args, code, out, errOut, tc.want)
		}
	}
}
