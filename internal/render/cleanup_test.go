package render_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// mb is about tenths/10 MB, a little under so that it reads as that.
func mb(tenths int64) int64 { return tenths * (1 << 20) / 10 }

func ticket(alias, id string, status task.Status) *task.Task {
	return &task.Task{Alias: alias, ID: id, Status: status}
}

// specCleanup is the report of the cleanup spec's example: 48 files in three
// types, of which the two largest are the ones the example lists.
func specCleanup() task.CleanupReport {
	var files []task.CleanupFile
	hex := func(n int) string { return fmt.Sprintf("%02x", n) + strings.Repeat("0", 38) }
	add := func(typ string, n int, closed bool, totalKB int64) {
		for i := 0; i < n; i++ {
			kb := totalKB / int64(n)
			if i == n-1 {
				kb = totalKB - kb*int64(n-1)
			}
			st := task.StatusPending
			if closed {
				st = task.StatusDone
			}
			files = append(files, task.CleanupFile{
				Hash: hex(len(files) + 0x10), Name: fmt.Sprintf("f%d.%s", len(files), typ), Type: typ,
				Size: kb << 10, Here: true, Closed: closed, Tickets: []*task.Task{ticket("a1", "aaaaaaa1", st)},
			})
		}
	}
	add("png", 27, true, 4300)
	add("png", 3, false, 300)
	add("log", 2, true, 199)
	add("md", 12, true, 307)
	add("md", 2, false, 102)
	files = append(files,
		task.CleanupFile{Hash: "9523e52" + strings.Repeat("0", 33), Name: "crash.log", Type: "log", Size: 620 << 10, Here: true, Closed: true,
			Tickets: []*task.Task{ticket("y1", "527a4fb0000", task.StatusDone)}},
		task.CleanupFile{Hash: "0877c26" + strings.Repeat("0", 33), Name: "login-overlap.png", Type: "png", Size: 410 << 10, Here: true,
			Tickets: []*task.Task{ticket("d9", "ee243580000", task.StatusInProgress)}},
	)
	// Largest first.
	for i := 0; i < len(files); i++ {
		for j := i + 1; j < len(files); j++ {
			if files[j].Size > files[i].Size {
				files[i], files[j] = files[j], files[i]
			}
		}
	}
	return task.CleanupReport{
		History: mb(43),
		Files:   files,
		Unused: []task.CleanupFile{
			{Hash: hex(1), Size: 100 << 10, Here: true}, {Hash: hex(2), Size: 100 << 10, Here: true}, {Hash: hex(3), Size: 100 << 10, Here: true},
			{Hash: hex(4), Size: 50 << 10, Here: true}, {Hash: hex(5), Size: 50 << 10, Here: true},
		},
	}
}

func TestCleanupReport(t *testing.T) {
	t.Parallel()

	got := render.CleanupReport(specCleanup(), render.Options{})
	head, rest, _ := strings.Cut(got, "Largest\n")
	// The example lists two files; the report lists the ten largest.
	wantHead := `Board history   4.3 MB   cannot be freed
Files           6.1 MB   48 files

  type  files     size   on closed tasks
  png      31   4.9 MB   27 files, 4.2 MB
  log       3   0.8 MB   3 files, 0.8 MB
  md       14   0.4 MB   12 files, 0.3 MB

On no task   5 files, 0.4 MB   tasker cleanup --unused

`
	if head != wantHead {
		t.Errorf("report head:\n%s\nwant:\n%s", head, wantHead)
	}
	lines := strings.Split(strings.TrimRight(rest, "\n"), "\n")
	if len(lines) != 10 {
		t.Errorf("%d files listed, want the ten largest:\n%s", len(lines), rest)
	}
	for i, want := range []string{
		"  9523e52  crash.log          620 KB  y1/527a4fb  done",
		"  0877c26  login-overlap.png  410 KB  d9/ee24358  open",
	} {
		if i < len(lines) && lines[i] != want {
			t.Errorf("largest line %d = %q, want %q", i, lines[i], want)
		}
	}
}

func cleanupFile(hash, name string, size int64, tickets ...*task.Task) task.CleanupFile {
	f := task.CleanupFile{Hash: hash, Name: name, Type: "log", Size: size, Here: true, Tickets: tickets, Closed: true}
	for _, t := range tickets {
		f.Closed = f.Closed && t.Status.Closed()
	}
	return f
}

func TestCleanupReportDetails(t *testing.T) {
	t.Parallel()

	h := func(prefix string) string { return prefix + strings.Repeat("0", 40-len(prefix)) }
	done, open := ticket("y1", "527a4fb0000", task.StatusDone), ticket("d9", "ee243580000", task.StatusPending)
	r := task.CleanupReport{
		History: mb(10),
		Files: []task.CleanupFile{
			cleanupFile(h("abcdef0123"), "tab\x1b[31m\tred.log", 300<<10, done, open, done),
			cleanupFile(h("abcdef0124"), "b.log", 200<<10, done),
			cleanupFile(h("1111111"), strings.Repeat("long", 40)+".log", 100<<10, open),
			{Hash: h("2222222"), Name: "away.log", Type: "log", Size: -1, Tickets: []*task.Task{open}},
			{Hash: h("3333333"), Name: "away2.log", Type: "log", Size: -1, Tickets: []*task.Task{open}},
			{Hash: h("4444444"), Name: "away3.log", Type: "log", Size: -1, Tickets: []*task.Task{open}},
		},
	}
	got := render.CleanupReport(r, render.Options{})
	for _, want := range []string{
		"  abcdef0123  tab[31mred.log ", // control characters stripped
		"  abcdef0124  b.log ",          // the two alike get longer hashes; the others keep 7
		"  1111111  ",
		"  y1/527a4fb +2  open", // one ticket open; two more tickets
		"Files           0.6 MB   3 files\n",
		"\n3 files are not on this machine\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "On no task") || strings.Contains(got, "\x1b") || strings.Contains(got, "away.log") {
		t.Errorf("report has what it should not:\n%s", got)
	}
	for line := range strings.Lines(got) {
		if w := len([]rune(strings.TrimRight(line, "\n"))); w > 100 {
			t.Errorf("a line of %d characters wrecks the table: %q", w, line)
		}
	}

	r.Files, r.HasRemote = r.Files[:1], true
	r.Unused = []task.CleanupFile{{Hash: h("5"), Size: 1 << 20, Here: true}}
	r.Leftover, r.Unreadable = 2, 1
	got = render.CleanupReport(r, render.Options{})
	for _, want := range []string{
		"On no task   1 file, 1.0 MB   tasker cleanup --unused (on this machine)\n",
		"1 task this tasker cannot read might name them",
		"2 files cleaned up are still here; the next cleanup or sync frees them",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q:\n%s", want, got)
		}
	}
}

// Colour changes no character of the report, so its columns stay aligned.
func TestCleanupReportColour(t *testing.T) {
	t.Parallel()

	r := specCleanup()
	r.Files[2].Name = "日本.png" // wide characters
	r.HasRemote, r.Leftover, r.Unreadable = true, 1, 1
	r.Files = append(r.Files, task.CleanupFile{Hash: strings.Repeat("e", 40), Name: "away.log", Type: "log", Size: -1})
	plain, got := render.CleanupReport(r, render.Options{}), render.CleanupReport(r, render.Options{Color: true})
	if ansi.Strip(got) != plain {
		t.Errorf("without its colours it is\n%s\nwant\n%s", ansi.Strip(got), plain)
	}
	st := render.NewStyles(true)
	for _, want := range []string{
		st.Section("Board history"), st.Section("Largest"), st.Count("cannot be freed"),
		st.Command("tasker cleanup --unused"), st.Ref("y") + st.RefDigit("1") + st.RefRest("/527a4fb"),
		st.Done("done"),
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q:\n%q", want, got)
		}
	}

	p := task.CleanupPlan{Files: r.Files, Unused: r.Unused, Remote: "origin"}
	plain, got = render.CleanupPlan(p, render.Options{}), render.CleanupPlan(p, render.Options{Color: true})
	if ansi.Strip(got) != plain || !strings.Contains(got, st.Warn("This cannot be undone.")) {
		t.Errorf("the plan in colour is\n%q\nwant\n%s", got, plain)
	}
}

func TestCleanupReportEmptyBoard(t *testing.T) {
	t.Parallel()

	got := render.CleanupReport(task.CleanupReport{History: mb(43)}, render.Options{})
	want := "Board history   4.3 MB   cannot be freed\n\nNo files on the board.\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCleanupPlan(t *testing.T) {
	t.Parallel()

	done, open := ticket("y1", "527a4fb0000", task.StatusCancelled), ticket("d9", "ee243580000", task.StatusInReview)
	p := task.CleanupPlan{Files: []task.CleanupFile{
		{Hash: "9523e52" + strings.Repeat("0", 33), Name: "crash.log", Size: 620 << 10, Here: true, Tickets: []*task.Task{done, open}},
		{Hash: "0877c26" + strings.Repeat("0", 33), Name: "a\nb.png", Size: 41 << 10, Tickets: []*task.Task{done}},
	}}
	want := `  9523e52  crash.log  620 KB  y1/527a4fb, d9/ee24358 (open)
  0877c26  ab.png      41 KB  y1/527a4fb  not on this machine

2 files, 0.7 MB
1 file is not on this machine; its size is as it was attached
This cannot be undone.
`
	if got := render.CleanupPlan(p, render.Options{}); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := render.CleanupPlan(p, render.Options{Color: true}); !strings.Contains(got, render.NewStyles(true).Warn("(open)")) {
		t.Errorf("open is not painted: %q", got)
	}
}

func TestCleanupSkipped(t *testing.T) {
	t.Parallel()

	want := `1 file stays: on an open task too, or under a name of another type
2 files stay: closed or attached too recently
3 files stay: when their tasks were closed is not known
1 file stays: also in a record this tasker cannot read
2 files stay: on no task, and their type is not known
`
	if got := render.CleanupSkipped(task.CleanupSkipped{Shared: 1, TooLate: 2, Unknown: 3, Unparsed: 1, Nameless: 2}); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got := render.CleanupSkipped(task.CleanupSkipped{}); got != "" {
		t.Errorf("nothing skipped: %q", got)
	}
}

// The same content can have another name on another ticket: a user who agrees
// to delete it sees them all.
func TestCleanupPlanNames(t *testing.T) {
	t.Parallel()

	hash := "9523e52" + strings.Repeat("0", 33)
	at := func(day int64) time.Time { return time.Unix(day*86400, 0) }
	one, two := ticket("y1", "527a4fb0000", task.StatusDone), ticket("d9", "ee243580000", task.StatusDone)
	one.Files = []task.File{
		{Number: 1, Hash: hash, Added: at(1), Name: "spec.md"},
		{Number: 2, Hash: strings.Repeat("1", 40), Added: at(1), Name: "unrelated.md"},
		{Number: 3, Hash: hash, Added: at(2), Name: "gone.md"},
	}
	one.Cleaned = []task.CleanedMark{{Hash: hash, Added: at(2), When: at(3)}}
	two.Files = []task.File{
		{Number: 1, Hash: hash, Added: at(1), Name: "no\x1btes.txt"},
		{Number: 2, Hash: hash, Added: at(4), Name: "spec.md"},
	}
	p := task.CleanupPlan{Files: []task.CleanupFile{{Hash: hash, Name: "spec.md", Size: 20 << 10, Here: true, Tickets: []*task.Task{one, two}}}}
	want := `  9523e52  spec.md  20 KB  y1/527a4fb, d9/ee24358
           also named notes.txt

1 file, `
	if got := render.CleanupPlan(p, render.Options{}); !strings.HasPrefix(got, want) {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestCleanupUnusedLists(t *testing.T) {
	t.Parallel()

	hex := func(start string) string { return start + strings.Repeat("0", 40-len(start)) }
	named, away, never := task.CleanupFile{Hash: hex("a1"), Name: "a\x1b.log", Type: "log", Size: 2 << 10, Here: true, Remote: true},
		task.CleanupFile{Hash: hex("b1"), Name: "b.png", Type: "png", Size: 1 << 10, Remote: true},
		task.CleanupFile{Hash: hex("c1"), Size: 3 << 10, Here: true}
	p := task.CleanupPlan{Remote: "up", Unused: []task.CleanupFile{never, named, away, {Hash: hex("d1"), Size: -1, Remote: true}}, Kept: []string{hex("c1"), hex("c2")}}
	want := `  c100000  (name unknown)     3 KB  on no task, here
  a100000  a.log              2 KB  on no task, here and on up
  b100000  b.png              1 KB  on no task, on up
  d100000  (name unknown)  unknown  on no task, on up

4 files, 0.1 MB
2 files are not on this machine; their sizes are as they were attached
This cannot be undone.
`
	if got := render.CleanupPlan(p, render.Options{}); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	want = `2 files stay on up: no commit of the board names them, and another clone may be about to send the one that does:
  c100000
  c200000
`
	if got := render.CleanupKept(p); got != want || render.CleanupKept(task.CleanupPlan{}) != "" {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	want = `Deleted 2 files on up
Deleted 1 file here, 0.1 MB
1 file stays here, on a task again meanwhile:
  a100000  a.log
The next tasker sync sends what is missing on up again
`
	if got := render.UnusedDone("up", []task.CleanupFile{named, away}, []task.CleanupFile{never}, []task.CleanupFile{named}); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
