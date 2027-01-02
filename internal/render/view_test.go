package render_test

import (
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// Three more readable stand-in ids, with 7-character prefixes distinct from
// the ones the list fixture uses.
const (
	idAF9 = "8f9ffff0000000000000000000000000000000af"
	idAG4 = "9g4gggg0000000000000000000000000000000ag"
	idAH5 = "af5hhhh0000000000000000000000000000000ah"
)

// commentAt is the fixture comment's timestamp. It is held in UTC and always
// formatted through the local zone, both here and in the renderer, so the
// expectation is the same text in every time zone.
var commentAt = time.Date(2026, 11, 20, 14, 2, 0, 0, time.UTC)

// localTime is how a comment's timestamp reaches the screen.
func localTime(at time.Time) string { return at.Local().Format("2006-01-02 15:04") }

// viewSpecs is the list fixture with ad7 fleshed out into the task the
// pinned view block describes: a description, two user labels, one comment,
// a second child af9, and two grandchildren below ae2 so that ae2 carries a
// subtask count.
func viewSpecs() []taskSpec {
	specs := append(fixtureSpecs(),
		taskSpec{id: idAF9, alias: "af9", title: "Refresh token rotation", parent: idAD7, ord: "b", status: task.StatusDone},
		taskSpec{id: idAG4, alias: "ag4", title: "Pick the key size", parent: idAE2, ord: "a", status: task.StatusPending},
		taskSpec{id: idAH5, alias: "ah5", title: "Document the rotation", parent: idAG4, ord: "a", status: task.StatusPending},
	)
	for i := range specs {
		if specs[i].id == idAE2 {
			specs[i].status = task.StatusPending // a parent here: never in review
		}
		if specs[i].id != idAD7 {
			continue
		}
		specs[i].desc = "Use RS256 signing, keys from the vault."
		// Deliberately unsorted: ParseLabels sorts them.
		specs[i].labels = []string{"security", "crypto"}
		specs[i].comments = []task.Comment{{
			Author: "claude",
			Body:   "Vault path confirmed, see infra/vault.tf",
			At:     commentAt,
		}}
	}
	return specs
}

func TestViewFullTask(t *testing.T) {
	b := board(t, viewSpecs()...)

	got := render.View(b, mustResolve(t, b, "ad7"), render.Options{})

	want := "ad7/3d7dddd: [~] Implement JWT tokens\n" +
		"\n" +
		"Use RS256 signing, keys from the vault.\n" +
		"\n" +
		"Labels: crypto, security\n" +
		"\n" +
		"Subtasks:\n" +
		// ae2 has one direct subtask, ag4.
		pad("  ae2: RS256 signing", "(+1 subtask)") + "\n" +
		pad("  af9: [x] Refresh token rotation", "") + "\n" +
		"\n" +
		"Comments:\n" +
		"  claude · " + localTime(commentAt) + "\n" +
		"    Vault path confirmed, see infra/vault.tf\n"
	diffLines(t, got, want)
}

func TestViewMinimalTaskOmitsEmptySections(t *testing.T) {
	b := board(t, taskSpec{id: idBH2, alias: "bh2", title: "Rate limiting", ord: "a", status: task.StatusPending})

	got := render.View(b, mustResolve(t, b, "bh2"), render.Options{})

	// The pending marker is shown: on a single-task view there is no column
	// of rows to keep quiet, and "[ ]" is the task's state.
	want := "bh2/5b2bbbb: [ ] Rate limiting\n"
	diffLines(t, got, want)
}

// A task with children that are themselves leaves gets no "(+N subtasks)"
// hint on any row: every child is listed, so nothing is hidden to hint at.
func TestViewListsEveryChildIncludingClosedOnes(t *testing.T) {
	b := board(t, fixtureSpecs()...)

	got := render.View(b, mustResolve(t, b, "bh2"), render.Options{})

	want := "bh2/5b2bbbb: [ ] Rate limiting\n" +
		"\n" +
		"Subtasks:\n" +
		pad("  cf1: [x] Write the rate limit docs", "") + "\n" +
		pad("  cg8: [x] Shed the burst allowance", "") + "\n"
	diffLines(t, got, want)
}

func TestViewSeparatesCommentsAndIndentsEveryBodyLine(t *testing.T) {
	later := commentAt.Add(90 * time.Minute)
	b := board(t, taskSpec{
		id: idBH2, alias: "bh2", title: "Rate limiting", ord: "a", status: task.StatusPending,
		comments: []task.Comment{
			{Author: "claude", Body: "First line\nsecond line", At: commentAt},
			{Author: "Test User", Body: "A reply", At: later},
		},
	})

	got := render.View(b, mustResolve(t, b, "bh2"), render.Options{})

	want := "bh2/5b2bbbb: [ ] Rate limiting\n" +
		"\n" +
		"Comments:\n" +
		"  claude · " + localTime(commentAt) + "\n" +
		"    First line\n" +
		"    second line\n" +
		"\n" +
		"  Test User · " + localTime(later) + "\n" +
		"    A reply\n"
	diffLines(t, got, want)
}

// Reserved labels are tasker's bookkeeping and never reach a label list,
// including one from a namespace this version does not know.
func TestViewHidesReservedLabels(t *testing.T) {
	b := board(t, taskSpec{
		id: idBH2, alias: "bh2", title: "Rate limiting", ord: "a", status: task.StatusPending,
		labels: []string{"t:future:thing", "ops"},
	})

	got := render.View(b, mustResolve(t, b, "bh2"), render.Options{})

	want := "bh2/5b2bbbb: [ ] Rate limiting\n" +
		"\n" +
		"Labels: ops\n"
	diffLines(t, got, want)
}

// Stored text must never be able to drive the terminal: an escape sequence in
// a description, a label, an author or a comment body is removed the way a
// title's is. Newlines and tabs survive, because a body is written across
// lines on purpose.
func TestViewStripsControlCharactersFromStoredText(t *testing.T) {
	b := board(t, taskSpec{
		id: idBH2, alias: "bh2", title: "Rate limiting", ord: "a", status: task.StatusPending,
		desc:   "Burst\x1b[2J budget\nis 20/s",
		labels: []string{"o\x1b[31mps"},
		comments: []task.Comment{{
			Author: "cl\x1b[1maude",
			Body:   "First\x1b[2J line\nsecond\tline",
			At:     commentAt,
		}},
	})

	got := render.View(b, mustResolve(t, b, "bh2"), render.Options{})

	want := "bh2/5b2bbbb: [ ] Rate limiting\n" +
		"\n" +
		"Burst[2J budget\n" +
		"is 20/s\n" +
		"\n" +
		"Labels: o[31mps\n" +
		"\n" +
		"Comments:\n" +
		"  cl[1maude · " + localTime(commentAt) + "\n" +
		"    First[2J line\n" +
		"    second\tline\n"
	diffLines(t, got, want)
	if strings.Contains(got, "\x1b") {
		t.Errorf("view carries an escape character:\n%q", got)
	}
}

// Colour only adds escape sequences: the visible text, and therefore every
// column, is the same with it on and off.
func TestViewColoredOutputStripsBackToThePlainOne(t *testing.T) {
	b := board(t, viewSpecs()...)
	ad7 := mustResolve(t, b, "ad7")

	colored := render.View(b, ad7, render.Options{Color: true})
	plain := render.View(b, ad7, render.Options{})

	if !strings.Contains(colored, "\x1b") {
		t.Fatalf("coloured view carries no escape sequence:\n%q", colored)
	}
	diffLines(t, stripANSI(colored), plain)
}

// missingID is an id no fixture task has, so a t:parent: pointing at it is a
// dangling link the board has to repair.
const missingID = "0000000000000000000000000000000000000000"

// A board tasker had to repair to display is a board that does not read back
// the way it is stored: a dangling t:parent: silently promotes a subtask to a
// story. The reader is told, rather than shown a different tree and left to
// believe it is what the repository holds.
func TestViewReportsTheRepairsTheBoardNeeded(t *testing.T) {
	b := task.NewBoard([]task.Snapshot{
		{ID: idAB1, Title: "Build authentication", Labels: []string{
			task.AliasPrefix + "ab1", task.OrdPrefix + "a"}},
		{ID: idAC3, Title: "Design login flow", Labels: []string{
			task.AliasPrefix + "ac3", task.ParentPrefix + missingID, task.OrdPrefix + "a"}},
	})
	if len(b.Repairs) != 1 {
		t.Fatalf("fixture produced %d repairs, want 1: %v", len(b.Repairs), b.Repairs)
	}

	got := render.View(b, mustResolve(t, b, "ab1"), render.Options{})

	want := "ab1/1a1aaaa: [ ] Build authentication\n" +
		"\n" +
		"1 inconsistency repaired for display:\n" +
		"  " + b.Repairs[0].Message + "\n"
	diffLines(t, got, want)
}

// The count reads as a count: one repair is an inconsistency, several are
// inconsistencies, and every one of them is named.
func TestViewCountsAndNamesSeveralRepairs(t *testing.T) {
	b := task.NewBoard([]task.Snapshot{
		{ID: idAB1, Title: "Build authentication", Labels: []string{
			task.AliasPrefix + "ab1", task.ParentPrefix + missingID, task.OrdPrefix + "a"}},
		{ID: idAC3, Title: "Design login flow", Labels: []string{
			task.AliasPrefix + "ab1", task.ParentPrefix + missingID, task.OrdPrefix + "a"}},
	})
	// A dropped parent each, the cleared duplicate alias, and the fresh alias
	// its loser is given.
	if len(b.Repairs) != 4 {
		t.Fatalf("fixture produced %d repairs, want 4: %v", len(b.Repairs), b.Repairs)
	}

	got := render.View(b, mustResolve(t, b, "ab1"), render.Options{})

	if !strings.Contains(got, "\n4 inconsistencies repaired for display:\n") {
		t.Errorf("view does not count the repairs:\n%s", got)
	}
	for _, repair := range b.Repairs {
		if !strings.Contains(got, "\n  "+repair.Message+"\n") {
			t.Errorf("view does not carry the repair %q:\n%s", repair.Message, got)
		}
	}
}

// The aside is dimmed, like every other aside tasker prints, and the tree
// renderings say nothing: a repair notice belongs where a task is read in
// full, not on every row of every command.
func TestViewRepairsAreDimmedAndTheTreeSaysNothing(t *testing.T) {
	b := task.NewBoard([]task.Snapshot{
		{ID: idAB1, Title: "Build authentication", Labels: []string{
			task.AliasPrefix + "ab1", task.ParentPrefix + missingID, task.OrdPrefix + "a"}},
	})

	colored := render.View(b, mustResolve(t, b, "ab1"), render.Options{Color: true})
	if !strings.Contains(colored, "\x1b[2m1 inconsistency repaired for display:\x1b[22m") {
		t.Errorf("the repair heading is not dimmed:\n%q", colored)
	}

	for name, out := range map[string]string{
		"List":    render.List(b, render.Options{}),
		"ListAll": render.ListAll(b, render.Options{}),
		"Context": render.Context(b, []*task.Task{mustResolve(t, b, "ab1")}, render.Options{}),
	} {
		if strings.Contains(out, "repaired for display") {
			t.Errorf("%s carries the repair aside:\n%s", name, out)
		}
	}
}

// A board that needed no repair says nothing at all: the aside is a report of
// something that happened, not a permanent footer.
func TestViewOnAHealthyBoardHasNoRepairAside(t *testing.T) {
	b := board(t, fixtureSpecs()...)

	got := render.View(b, mustResolve(t, b, "ab1"), render.Options{})

	if strings.Contains(got, "repaired for display") {
		t.Errorf("view carries a repair aside for a board with no repairs:\n%s", got)
	}
}

func TestDetailIsViewWithoutTheRepairs(t *testing.T) {
	b := task.NewBoard([]task.Snapshot{
		{ID: idAB1, Title: "Build authentication", Labels: []string{
			task.AliasPrefix + "ab1", task.OrdPrefix + "a"}},
		{ID: idAC3, Title: "Design login flow", Labels: []string{
			task.AliasPrefix + "ac3", task.ParentPrefix + missingID, task.OrdPrefix + "a"}},
	})
	x := mustResolve(t, b, "ab1")
	o := render.Options{}
	d := render.Detail(b, x, o)
	if strings.Contains(d, "repaired") {
		t.Errorf("Detail mentions repairs:\n%s", d)
	}
	want := d + "\n1 inconsistency repaired for display:\n  " + b.Repairs[0].Message + "\n"
	diffLines(t, render.View(b, x, o), want)

	healthy := fixtureBoard(t)
	y := mustResolve(t, healthy, "ad7")
	diffLines(t, render.View(healthy, y, o), render.Detail(healthy, y, o))
}

func TestViewHeaderShowsAliasAndShortID(t *testing.T) {
	b := board(t, viewSpecs()...)

	got := render.View(b, mustResolve(t, b, "ad7"), render.Options{})

	if want := "ad7/" + idAD7[:7] + ": "; !strings.HasPrefix(got, want) {
		t.Fatalf("header = %q, want prefix %q", firstLine(got), want)
	}
}

func TestViewHeaderWithoutAliasShowsShortIDOnce(t *testing.T) {
	b := board(t, taskSpec{id: idBH2, title: "Rate limiting", ord: "a", status: task.StatusDone})

	got := firstLine(render.View(b, b.Tasks[idBH2], render.Options{}))

	if want := idBH2[:7] + ": "; !strings.HasPrefix(got, want) {
		t.Fatalf("header = %q, want prefix %q", got, want)
	}
	if strings.Contains(got, "/") {
		t.Fatalf("header = %q, want no slash on a task without an alias", got)
	}
}

func TestListRowsKeepTheBareAlias(t *testing.T) {
	b := board(t, viewSpecs()...)

	got := render.List(b, render.Options{})

	for _, line := range strings.Split(got, "\n") {
		if strings.Contains(line, "Implement JWT tokens") {
			if !strings.HasPrefix(strings.TrimLeft(line, " "), "ad7: ") {
				t.Fatalf("list row = %q, want the bare alias", line)
			}
			return
		}
	}
	t.Fatalf("no ad7 row in list:\n%s", got)
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

func TestViewHeaderRefColorsLettersDigitAndHash(t *testing.T) {
	st := render.NewStyles(true)
	for _, tc := range []struct{ name, alias, row, header string }{
		{"tasker's alias", "ab1", "\x1b[34mab\x1b[0m\x1b[38;5;68m1\x1b[0;25;0m: ", "\x1b[34mab\x1b[0m\x1b[38;5;68m1\x1b[0;25;0m\x1b[34;2m/1a1aaaa\x1b[0;22m: "},
		// Another client may write an alias without a digit.
		{"foreign alias", "foo", st.Ref("foo") + ": ", st.Ref("foo") + st.RefRest("/1a1aaaa") + ": "},
	} {
		b := board(t, taskSpec{id: idAB1, alias: tc.alias, title: "Story", ord: "a", status: task.StatusPending})
		tk := mustResolve(t, b, idAB1)
		if got := render.View(b, tk, render.Options{Color: true}); !strings.HasPrefix(got, tc.header) {
			t.Errorf("%s: view = %q, want prefix %q", tc.name, got, tc.header)
		}
		if got := render.Row(tk, 0, 0, false, nil, st); !strings.HasPrefix(got, tc.row) {
			t.Errorf("%s: row = %q, want prefix %q", tc.name, got, tc.row)
		}
	}
}

func TestViewDimsTheTimeOfAComment(t *testing.T) {
	t.Parallel()
	b := board(t, taskSpec{
		id: idBH2, alias: "bh2", title: "Rate limiting", ord: "a", status: task.StatusPending,
		comments: []task.Comment{{Author: "claude", Body: "A reply", At: commentAt}},
	})

	got := render.View(b, mustResolve(t, b, "bh2"), render.Options{Color: true})

	want := "\n  claude " + render.NewStyles(true).Count("· "+localTime(commentAt)) + "\n    A reply\n"
	if !strings.HasSuffix(got, want) {
		t.Errorf("got %q, want it to end with %q", got, want)
	}
}
