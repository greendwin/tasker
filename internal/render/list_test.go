package render_test

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// Entity ids are full-length in production; the fixtures use readable
// 40-character stand-ins whose 7-character prefixes are all distinct.
const (
	idAB1 = "1a1aaaa0000000000000000000000000000000ab"
	idAC3 = "2c3cccc0000000000000000000000000000000ac"
	idAD7 = "3d7dddd0000000000000000000000000000000ad"
	idAE2 = "4e2eeee0000000000000000000000000000000ae"
	idBH2 = "5b2bbbb0000000000000000000000000000000bh"
	idCF1 = "6cf1fff0000000000000000000000000000000cf"
	idCG8 = "7cg8ggg0000000000000000000000000000000cg"
)

// taskSpec is the test-side shorthand for one snapshot: the fields a row
// renders from, before they are flattened back into t: labels.
type taskSpec struct {
	id     string
	alias  string
	title  string
	parent string
	ord    string
	cat    string
	status task.Status
	// The fields below only reach the screen through render.View; a row
	// never shows them.
	desc     string
	labels   []string
	comments []task.Comment
}

// board builds a Board from specs the way internal/gitbug would, without a
// repository. It fails the test if the board needed repairs, so a typo in a
// fixture surfaces as a fixture error rather than a rendering difference.
func board(t *testing.T, specs ...taskSpec) *task.Board {
	t.Helper()
	snaps := make([]task.Snapshot, 0, len(specs))
	for _, s := range specs {
		closed, statusLabel := task.StatusLabel(s.status)
		var labels []string
		if s.alias != "" {
			labels = append(labels, task.AliasPrefix+s.alias)
		}
		if s.parent != "" {
			labels = append(labels, task.ParentPrefix+s.parent)
		}
		if s.ord != "" {
			labels = append(labels, task.OrdPrefix+s.ord)
		}
		if s.cat != "" {
			labels = append(labels, task.CatPrefix+s.cat)
		}
		if statusLabel != "" {
			labels = append(labels, task.StatusPrefix+statusLabel)
		}
		snaps = append(snaps, task.Snapshot{
			ID:          s.id,
			Title:       s.title,
			Closed:      closed,
			Labels:      append(labels, s.labels...),
			Description: s.desc,
			Comments:    s.comments,
		})
	}
	b := task.NewBoard(snaps)
	if len(b.Repairs) != 0 {
		t.Fatalf("fixture board needed repairs: %v", b.Repairs)
	}
	return b
}

// fixtureSpecs is the shared board: root ab1 (in-progress, t:cat:backend)
// with children ac3 (done) and ad7 (in-progress); ad7 has child ae2
// (in-review). Root bh2 (pending, no category) has two done children.
func fixtureSpecs() []taskSpec {
	return []taskSpec{
		{id: idAB1, alias: "ab1", title: "Build authentication", ord: "a", cat: "backend", status: task.StatusInProgress},
		{id: idAC3, alias: "ac3", title: "Design login flow", parent: idAB1, ord: "a", status: task.StatusDone},
		{id: idAD7, alias: "ad7", title: "Implement JWT tokens", parent: idAB1, ord: "b", status: task.StatusInProgress},
		{id: idAE2, alias: "ae2", title: "RS256 signing", parent: idAD7, ord: "a", status: task.StatusInReview},
		{id: idBH2, alias: "bh2", title: "Rate limiting", ord: "b", status: task.StatusPending},
		{id: idCF1, alias: "cf1", title: "Write the rate limit docs", parent: idBH2, ord: "a", status: task.StatusDone},
		{id: idCG8, alias: "cg8", title: "Shed the burst allowance", parent: idBH2, ord: "b", status: task.StatusDone},
	}
}

func fixtureBoard(t *testing.T) *task.Board {
	t.Helper()
	return board(t, fixtureSpecs()...)
}

// mustResolve is the test-local helper over (*task.Board).Resolve; the
// render test package cannot add methods to task.Board, and the production
// type deliberately has no panicking variant.
func mustResolve(t *testing.T, b *task.Board, ref string) *task.Task {
	t.Helper()
	tk, err := b.Resolve(ref)
	if err != nil {
		t.Fatalf("Resolve(%q): %v", ref, err)
	}
	return tk
}

// pad places annot in the annotation column; "" means no annotation and no
// trailing space. Never hand-count spaces in a golden string.
func pad(s, annot string) string {
	if annot == "" {
		return s
	}
	if n := utf8.RuneCountInString(s); n < 57 {
		s += strings.Repeat(" ", 57-n)
	} else {
		s += " "
	}
	return s + annot
}

// diffLines reports the first differing line, which is far easier to read
// than a whole-tree %q dump.
func diffLines(t *testing.T, got, want string) {
	t.Helper()
	if got == want {
		return
	}
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var gl, wl string
		if i < len(g) {
			gl = g[i]
		}
		if i < len(w) {
			wl = w[i]
		}
		if gl != wl {
			t.Errorf("line %d:\n got %q\nwant %q", i+1, gl, wl)
			return
		}
	}
	t.Errorf("got %q, want %q", got, want)
}

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripANSI(s string) string { return ansiRE.ReplaceAllString(s, "") }

func TestListHidesClosedByDefault(t *testing.T) {
	got := render.List(fixtureBoard(t), render.Options{})
	want := pad("backend", "1 story") + "\n" +
		pad("  ab1: [~] Build authentication", "") + "\n" +
		pad("    ad7: [~] Implement JWT tokens", "") + "\n" +
		pad("      ae2: [~] **review** RS256 signing", "") + "\n" +
		"\n" +
		pad("(uncategorized)", "1 story") + "\n" +
		pad("  bh2: Rate limiting", "(+2 subtasks)") + "\n"
	diffLines(t, got, want)
}

func TestListAllShowsClosedAndPendingMarkers(t *testing.T) {
	got := render.ListAll(fixtureBoard(t), render.Options{})
	want := pad("backend", "1 story") + "\n" +
		pad("  ab1: [~] Build authentication", "") + "\n" +
		pad("    ac3: [x] Design login flow", "") + "\n" +
		pad("    ad7: [~] Implement JWT tokens", "") + "\n" +
		pad("      ae2: [~] **review** RS256 signing", "") + "\n" +
		"\n" +
		pad("(uncategorized)", "1 story") + "\n" +
		pad("  bh2: [ ] Rate limiting", "") + "\n" +
		pad("    cf1: [x] Write the rate limit docs", "") + "\n" +
		pad("    cg8: [x] Shed the burst allowance", "") + "\n"
	diffLines(t, got, want)
}

func TestListWithoutAnyCategoryHasNoHeadersAndStartsAtColumnZero(t *testing.T) {
	specs := fixtureSpecs()
	specs[0].cat = "" // ab1 loses its t:cat: label

	got := render.List(board(t, specs...), render.Options{})
	want := pad("ab1: [~] Build authentication", "") + "\n" +
		pad("  ad7: [~] Implement JWT tokens", "") + "\n" +
		pad("    ae2: [~] **review** RS256 signing", "") + "\n" +
		pad("bh2: Rate limiting", "(+2 subtasks)") + "\n"
	diffLines(t, got, want)
}

func TestListHighlightsAffectedRows(t *testing.T) {
	b := fixtureBoard(t)
	o := render.Options{Highlight: map[string]bool{mustResolve(t, b, "ad7").ID: true}}
	got := render.List(b, o)

	wantRow := pad("    ad7: [~] Implement JWT tokens", "<<<")
	if !strings.Contains(got, wantRow+"\n") {
		t.Errorf("highlighted row missing:\n got %q\nwant line %q", got, wantRow)
	}
	if n := strings.Count(got, "<<<"); n != 1 {
		t.Errorf("highlight count = %d, want 1 in:\n%s", n, got)
	}
}

func TestListHighlightFollowsASubtaskCount(t *testing.T) {
	b := fixtureBoard(t)
	o := render.Options{Highlight: map[string]bool{mustResolve(t, b, "bh2").ID: true}}
	got := render.List(b, o)

	wantRow := pad("  bh2: Rate limiting", "(+2 subtasks) <<<")
	if !strings.Contains(got, wantRow+"\n") {
		t.Errorf("row with count and highlight missing:\n got %q\nwant line %q", got, wantRow)
	}
}

func TestListRendersATaskWithNoAliasByIDPrefix(t *testing.T) {
	const orphan = "1f3c9ab0000000000000000000000000000000ff"
	b := board(t, taskSpec{id: orphan, title: "Lost alias", ord: "a", status: task.StatusDone})

	got := render.ListAll(b, render.Options{})
	want := pad("1f3c9ab: [x] Lost alias", "") + "\n"
	diffLines(t, got, want)
}

func TestListStripsControlCharactersFromTitles(t *testing.T) {
	b := board(t, taskSpec{
		id:     idAB1,
		alias:  "ab1",
		title:  "Red \x1b[31malert\tnow",
		ord:    "a",
		status: task.StatusPending,
	})

	got := render.List(b, render.Options{})
	if strings.ContainsAny(got, "\x1b\t") {
		t.Errorf("control character survived rendering: %q", got)
	}
	want := pad("ab1: Red [31malertnow", "") + "\n"
	diffLines(t, got, want)
}

func TestAnnotationColumnSurvivesNonASCIITitles(t *testing.T) {
	// Both titles are 14 runes long, so their annotations must land on the
	// same rune offset even though one of them is wider in bytes.
	offset := func(title string) int {
		root := taskSpec{id: idAB1, alias: "ab1", title: title, ord: "a", status: task.StatusPending}
		kids := []taskSpec{
			{id: idAC3, alias: "ac3", title: "one", parent: idAB1, ord: "a", status: task.StatusDone},
			{id: idAD7, alias: "ad7", title: "two", parent: idAB1, ord: "b", status: task.StatusDone},
		}
		out := render.List(board(t, append([]taskSpec{root}, kids...)...), render.Options{})
		i := strings.Index(out, "(+2 subtasks)")
		if i < 0 {
			t.Fatalf("no subtask count in %q", out)
		}
		return utf8.RuneCountInString(out[:i])
	}

	const ascii = "Abcdefghijklmn"
	const unicode = "Déjà vu — café"
	if utf8.RuneCountInString(ascii) != utf8.RuneCountInString(unicode) {
		t.Fatalf("fixture titles differ in rune length")
	}
	if got, want := offset(unicode), offset(ascii); got != want {
		t.Errorf("annotation rune offset = %d, want %d", got, want)
	}
}

func TestListWithoutColorHasNoEscapes(t *testing.T) {
	out := render.ListAll(fixtureBoard(t), render.Options{Color: false})
	if strings.ContainsRune(out, '\x1b') {
		t.Errorf("escape sequence in plain output: %q", out)
	}
}

func TestListWithColorStylesIDsAndStaysAligned(t *testing.T) {
	b := fixtureBoard(t)
	plain := render.ListAll(b, render.Options{Color: false})
	colored := render.ListAll(b, render.Options{Color: true})

	if !strings.Contains(colored, "\x1b[") {
		t.Error("no styling emitted")
	}
	if got := stripANSI(colored); got != plain {
		diffLines(t, got, plain)
	}
}

// TestListColorsEachElement pins every colour the mockup's <style> block
// names. Only the opening escape is asserted: fatih/color chooses the
// matching reset itself, and the stripped-output test above already proves
// the escapes never shift a visible column.
func TestListColorsEachElement(t *testing.T) {
	specs := append(fixtureSpecs(), taskSpec{
		id: idCG8[:39] + "x", alias: "dz4", title: "Abandoned work", ord: "c", status: task.StatusCancelled,
	})
	b := board(t, specs...)
	o := render.Options{Color: true, Highlight: map[string]bool{mustResolve(t, b, "ab1").ID: true}}
	outAll := render.ListAll(b, o)
	outOpen := render.List(b, o)

	for _, tc := range []struct {
		name string
		all  bool // read from ListAll rather than List
		want string
	}{
		{"alias letters blue", true, "\x1b[34mab"},
		{"alias digit steel blue", true, "\x1b[38;5;68m1"},
		{"subtask ref the same", true, "\x1b[34mae"},
		{"in-progress marker bright blue", true, "\x1b[94m[~]"},
		{"done marker green", true, "\x1b[32m[x]"},
		{"done title green", true, "\x1b[32mDesign login flow"},
		{"pending marker and title unstyled", true, "[ ] Rate limiting"},
		{"review bold cyan", true, "\x1b[1;36m**review**"},
		{"cancelled ref dim and struck", true, "\x1b[2;9mdz4"},
		{"cancelled marker dim and struck", true, "\x1b[2;9m[x]"},
		{"cancelled title dim and struck", true, "\x1b[2;9mAbandoned work"},
		{"story count dim", true, "\x1b[2m1 story"},
		{"category header bright yellow", true, "\x1b[93mbackend"},
		{"uncategorized header bright yellow", true, "\x1b[93m(uncategorized)"},
		{"subtask count dim", false, "\x1b[2m(+2 subtasks)"},
		{"highlight bright yellow", false, "\x1b[93m<<<"},
	} {
		out := outOpen
		if tc.all {
			out = outAll
		}
		if !strings.Contains(out, tc.want) {
			t.Errorf("%s: %q not found in:\n%s", tc.name, tc.want, out)
		}
	}
}

// TestListHidesAClosedRootAndItsCategoryGroup pins F12: headers and story
// counts key off the roots that are actually rendered, so a closed root
// takes its whole category group with it. With backend's only story gone,
// no rendered root carries a category, and the uncategorized group is
// printed bare at column 0 rather than under a lone "(uncategorized)".
func TestListHidesAClosedRootAndItsCategoryGroup(t *testing.T) {
	b := board(t,
		taskSpec{id: idAB1, alias: "ab1", title: "Build authentication", ord: "a", cat: "backend", status: task.StatusDone},
		taskSpec{id: idBH2, alias: "bh2", title: "Rate limiting", ord: "b", status: task.StatusPending},
	)

	got := render.List(b, render.Options{})
	want := pad("bh2: Rate limiting", "") + "\n"
	diffLines(t, got, want)

	// --all brings the root back, and with it the headers and the extra
	// indent level — proving the headers follow visibility, not the raw
	// set of roots.
	all := render.ListAll(b, render.Options{})
	wantAll := pad("backend", "1 story") + "\n" +
		pad("  ab1: [x] Build authentication", "") + "\n" +
		"\n" +
		pad("(uncategorized)", "1 story") + "\n" +
		pad("  bh2: [ ] Rate limiting", "") + "\n"
	diffLines(t, all, wantAll)
}

// TestListKeepsAClosedAncestorOfAnOpenTask pins the one exception to
// "closed tasks are hidden at every level": a closed task that still holds
// an open descendant keeps its row, because the descendant would otherwise
// have nothing to nest under and would silently change depth. The task is
// retained as scaffolding, not shown as open — its marker is still "[x]".
func TestListKeepsAClosedAncestorOfAnOpenTask(t *testing.T) {
	// NewBoard heals a closed parent over open work, so the closed ancestor is
	// set after the fact: the renderer still has to cope with one.
	b := board(t,
		taskSpec{id: idAB1, alias: "ab1", title: "Build authentication", ord: "a", cat: "backend", status: task.StatusInProgress},
		taskSpec{id: idAD7, alias: "ad7", title: "Implement JWT tokens", parent: idAB1, ord: "a", status: task.StatusInProgress},
	)
	b.Tasks[idAB1].Status = task.StatusDone

	got := render.List(b, render.Options{})
	want := pad("backend", "1 story") + "\n" +
		pad("  ab1: [x] Build authentication", "") + "\n" +
		pad("    ad7: [~] Implement JWT tokens", "") + "\n"
	diffLines(t, got, want)
}

// TestListHidesAClosedAncestorWithNoOpenDescendant is the other half of the
// rule: once nothing underneath is open, the closed ancestor is scaffolding
// for nobody and disappears along with its subtree.
func TestListHidesAClosedAncestorWithNoOpenDescendant(t *testing.T) {
	b := board(t,
		taskSpec{id: idAB1, alias: "ab1", title: "Build authentication", ord: "a", cat: "backend", status: task.StatusDone},
		taskSpec{id: idAD7, alias: "ad7", title: "Implement JWT tokens", parent: idAB1, ord: "a", status: task.StatusCancelled},
		taskSpec{id: idBH2, alias: "bh2", title: "Rate limiting", ord: "b", status: task.StatusPending},
	)

	got := render.List(b, render.Options{})
	want := pad("bh2: Rate limiting", "") + "\n"
	diffLines(t, got, want)
}

func TestListPluralisesStoryCounts(t *testing.T) {
	specs := append(fixtureSpecs(), taskSpec{
		id: idCG8[:39] + "x", alias: "dz4", title: "Second backend story", ord: "c", cat: "backend",
		status: task.StatusPending,
	})

	out := render.List(board(t, specs...), render.Options{})
	if !strings.Contains(out, pad("backend", "2 stories")+"\n") {
		t.Errorf("plural story count missing:\n%s", out)
	}
	if !strings.Contains(out, pad("(uncategorized)", "1 story")+"\n") {
		t.Errorf("singular story count missing:\n%s", out)
	}
}

func TestRowIsSharedWithViewAndContext(t *testing.T) {
	b := fixtureBoard(t)
	st := render.NewStyles(false)
	ad7 := mustResolve(t, b, "ad7")

	// view's header line sits at level 0 even though ad7 is at depth 2.
	if got, want := render.Row(ad7, 0, 0, true, nil, st),
		"ad7: [~] Implement JWT tokens"; got != want {
		t.Errorf("Row(level 0) = %q, want %q", got, want)
	}
	ae2 := mustResolve(t, b, "ae2")
	if got, want := render.Row(ae2, 1, 0, false, []string{"<<<"}, st),
		pad("  ae2: [~] **review** RS256 signing", "<<<"); got != want {
		t.Errorf("Row(level 1) = %q, want %q", got, want)
	}
}

// A title is not the only stored text on a row: the ref comes from a
// t:alias: label and the header from a t:cat: one, and a label tasker did not
// write is a label nobody validated. Every one of them is filtered, in a row,
// in a headline and in a header — and the filter covers the C1 range too,
// where U+009B is a single-byte CSI some terminals act on.
func TestEveryStoredFieldOnARowIsFilteredOfControlCharacters(t *testing.T) {
	b := task.NewBoard([]task.Snapshot{{
		ID:    idAB1,
		Title: "Build auth31mentication",
		Labels: []string{
			task.AliasPrefix + "a\x1bb1",
			task.CatPrefix + "back31mend",
		},
	}})
	ab1 := b.Roots[0]

	for name, out := range map[string]string{
		"List":     render.List(b, render.Options{}),
		"Headline": render.Headline(b, ab1, "created", render.Options{}),
		"Context":  render.Context(b, []*task.Task{ab1}, render.Options{}),
		"View":     render.View(b, ab1, render.Options{}),
	} {
		if strings.ContainsAny(out, "\x1b") {
			t.Errorf("%s carries a control character:\n%q", name, out)
		}
	}

	// The visible text is what is left once they are gone, and the
	// annotation column still counts from it.
	list := render.List(b, render.Options{})
	if !strings.Contains(list, pad("back31mend", "1 story")+"\n") {
		t.Errorf("header is not the filtered category:\n%q", list)
	}
	if !strings.Contains(list, "  ab1: Build auth31mentication\n") {
		t.Errorf("row is not the filtered ref and title:\n%q", list)
	}
}

func TestRowPushesAnnotationsPastALongTitle(t *testing.T) {
	long := strings.Repeat("x", 60)
	b := board(t, taskSpec{id: idAB1, alias: "ab1", title: long, ord: "a", status: task.StatusPending})
	row := render.Row(mustResolve(t, b, "ab1"), 0, 0, false, []string{"<<<"}, render.NewStyles(false))

	want := "ab1: " + long + " <<<"
	if row != want {
		t.Errorf("Row = %q, want %q", row, want)
	}
}

// linesBoard is the fixture board plus a second category, so the line tests
// see two headers and the uncategorised group.
func linesBoard(t *testing.T) *task.Board {
	t.Helper()
	return board(t, append(fixtureSpecs(),
		taskSpec{id: "8cj5jjj0000000000000000000000000000000cj", alias: "cj5", title: "Lint config", ord: "c", cat: "tooling"},
	)...)
}

// joinLines is what List prints for ls: one line each, with a blank line
// before every category header but the first.
func joinLines(ls []render.Line) string {
	var out strings.Builder
	for i, l := range ls {
		if i > 0 && l.TaskID == "" {
			out.WriteString("\n")
		}
		out.WriteString(l.Text + "\n")
	}
	return out.String()
}

func TestListIsTheLinesWithGroupsSpacedApart(t *testing.T) {
	b := linesBoard(t)
	for _, color := range []bool{false, true} {
		o := render.Options{Color: color}
		diffLines(t, render.List(b, o), joinLines(render.Lines(b, render.Visibility{}, o)))
		diffLines(t, render.ListAll(b, o), joinLines(render.Lines(b, render.Visibility{All: true}, o)))
	}
}

func TestLinesCarryTaskIDAndCategory(t *testing.T) {
	b := linesBoard(t)
	ls := render.Lines(b, render.Visibility{All: true}, render.Options{})
	if ls[0].TaskID != "" || ls[0].Cat != "legacy:backend" {
		t.Fatalf("line 0 = %+v, want the backend header", ls[0])
	}
	want := []string{idAB1, idAC3, idAD7, idAE2}
	for i, id := range want {
		l := ls[1+i]
		if l.TaskID != id || l.Cat != "legacy:backend" {
			t.Errorf("line %d = %+v, want TaskID %s Cat legacy:backend", 1+i, l, id)
		}
	}
	last := ls[len(ls)-1]
	if last.TaskID != idCG8 || last.Cat != "" {
		t.Errorf("last line = %+v, want cg8 uncategorised", last)
	}
}

func TestLinesWithoutFoldingHaveNoDisclosureGlyph(t *testing.T) {
	for _, l := range render.Lines(linesBoard(t), render.Visibility{All: true}, render.Options{}) {
		if strings.ContainsAny(l.Text, "▾▸") {
			t.Errorf("unexpected glyph in %q", l.Text)
		}
	}
}

func TestLinesFoldACategory(t *testing.T) {
	b := linesBoard(t)
	ls := render.Lines(b, render.Visibility{TUI: true, Folded: map[string]bool{"legacy:backend": true}}, render.Options{})
	text := joinLines(ls)
	if !strings.Contains(text, "▸ backend (1 story)") {
		t.Errorf("no folded backend header in:\n%s", text)
	}
	if !strings.Contains(text, "▾ tooling") || !strings.Contains(text, "cj5:") {
		t.Errorf("tooling should be open in:\n%s", text)
	}
	for _, l := range ls {
		if l.TaskID != "" && l.Cat == "legacy:backend" {
			t.Errorf("backend row %q shown while folded", l.Text)
		}
	}

	ls = render.Lines(b, render.Visibility{TUI: true, Folded: map[string]bool{"": true}}, render.Options{})
	text = joinLines(ls)
	if !strings.Contains(text, "▸ (uncategorized)") || strings.Contains(text, "bh2:") {
		t.Errorf("uncategorised group not folded in:\n%s", text)
	}
}

func TestListKeepsTheStoryCountInTheAnnotationColumn(t *testing.T) {
	h := strings.Split(render.List(linesBoard(t), render.Options{}), "\n")[0]
	if !strings.HasPrefix(h, "backend") {
		t.Fatalf("header = %q", h)
	}
	if i := strings.Index(h, "1 story"); utf8.RuneCountInString(h[:i]) != 57 {
		t.Errorf("story count at rune %d, want 57: %q", utf8.RuneCountInString(h[:i]), h)
	}
}

func TestListHasNoLeadingBlankLine(t *testing.T) {
	if got := render.List(fixtureBoard(t), render.Options{}); strings.HasPrefix(got, "\n") {
		t.Errorf("List starts with a blank line: %q", got)
	}
}

func TestListSeparatesCategoryGroupsWithOneBlankLine(t *testing.T) {
	b := board(t,
		taskSpec{id: idAB1, alias: "ab1", title: "Alpha", ord: "a", cat: "a"},
		taskSpec{id: idBH2, alias: "bh2", title: "Beta", ord: "b", cat: "b"},
	)
	want := pad("a", "1 story") + "\n" +
		pad("  ab1: Alpha", "") + "\n" +
		"\n" +
		pad("b", "1 story") + "\n" +
		pad("  bh2: Beta", "") + "\n"
	diffLines(t, render.List(b, render.Options{}), want)
}

func TestContextKeepsItsLeadingBlankLine(t *testing.T) {
	b := fixtureBoard(t)
	got := render.Context(b, []*task.Task{mustResolve(t, b, "ae2")}, render.Options{})
	if !strings.HasPrefix(got, "\n") {
		t.Errorf("Context lost its leading blank line: %q", got)
	}
}

func TestLinesHasNoBlankLines(t *testing.T) {
	for i, l := range render.Lines(linesBoard(t), render.Visibility{}, render.Options{}) {
		if l.Text == "" {
			t.Errorf("line %d is blank", i)
		}
	}
}

// rowOf renders a lone root task x5 with status s as Row would.
func rowOf(t *testing.T, s task.Status, showPending bool, annots []string) string {
	t.Helper()
	b := board(t, taskSpec{id: idAB1, alias: "x5", title: "title", ord: "a", status: s})
	return render.Row(mustResolve(t, b, "x5"), 0, 0, showPending, annots, render.NewStyles(false))
}

func TestPendingRowHasNoMarkerGap(t *testing.T) {
	if got, want := rowOf(t, task.StatusPending, false, nil), "x5: title"; got != want {
		t.Errorf("row = %q, want %q", got, want)
	}
}

func TestPendingRowWithAllKeepsMarker(t *testing.T) {
	if got, want := rowOf(t, task.StatusPending, true, nil), "x5: [ ] title"; got != want {
		t.Errorf("row = %q, want %q", got, want)
	}
}

func TestInProgressRowUnchanged(t *testing.T) {
	if got, want := rowOf(t, task.StatusInProgress, false, nil), "x5: [~] title"; got != want {
		t.Errorf("row = %q, want %q", got, want)
	}
	if got, want := rowOf(t, task.StatusInReview, false, nil), "x5: [~] **review** title"; got != want {
		t.Errorf("row = %q, want %q", got, want)
	}
}

func TestPendingRowAnnotationStillAtColumn58(t *testing.T) {
	got := rowOf(t, task.StatusPending, false, []string{"(+2 subtasks)"})
	if i := strings.Index(got, "(+2"); utf8.RuneCountInString(got[:i]) != 57 {
		t.Errorf("annotation at rune %d, want 57: %q", utf8.RuneCountInString(got[:i]), got)
	}
}

// catID is a 64-hex stand-in for a category bug id.
func catID(c string) string { return strings.Repeat(c, 64) }

// catSpec is a live category bug.
func catSpec(id, name, ord string) taskSpec {
	return taskSpec{id: id, title: name, ord: ord, labels: []string{task.KindPrefix + task.KindCategory}}
}

func TestListOrdersGroupsByCategoryOrder(t *testing.T) {
	zeta, alpha := catID("a"), catID("b")
	b := board(t,
		catSpec(alpha, "Alpha", "b"), catSpec(zeta, "Zeta", "a"),
		taskSpec{id: idAB1, alias: "ab1", title: "One", ord: "a", cat: alpha},
		taskSpec{id: idBH2, alias: "bh2", title: "Two", ord: "b", cat: zeta},
	)
	out := render.List(b, render.Options{})
	if !strings.Contains(out, "Zeta") || strings.Index(out, "Zeta") > strings.Index(out, "Alpha") {
		t.Fatalf("want Zeta before Alpha:\n%s", out)
	}
}

func TestListHidesEmptyCategory(t *testing.T) {
	e, f := catID("a"), catID("b")
	b := board(t, catSpec(e, "Empty", "a"), catSpec(f, "Full", "b"),
		taskSpec{id: idAB1, alias: "ab1", title: "One", ord: "a", cat: f})
	if out := render.List(b, render.Options{}); strings.Contains(out, "Empty") {
		t.Fatalf("empty category shown:\n%s", out)
	}
}

func TestListAllShowsEmptyCategoryHeader(t *testing.T) {
	e, f := catID("a"), catID("b")
	b := board(t, catSpec(e, "Empty", "a"), catSpec(f, "Full", "b"),
		taskSpec{id: idAB1, alias: "ab1", title: "One", ord: "a", cat: f})
	out := render.ListAll(b, render.Options{})
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if lines[0] != "Empty" {
		t.Fatalf("want bare Empty header first, got:\n%s", out)
	}
	if lines[1] != "" || !strings.HasPrefix(lines[2], "Full") {
		t.Fatalf("want blank then Full header:\n%s", out)
	}
}

func TestListAllPutsUncategorizedAfterEmptyCategories(t *testing.T) {
	b := board(t, catSpec(catID("a"), "Empty", "a"), catSpec(catID("b"), "Void", "b"),
		taskSpec{id: idAB1, alias: "ab1", title: "One", ord: "a"})
	want := "Empty\n\nVoid\n\n" + pad("(uncategorized)", "1 story") + "\n" + pad("  ab1: [ ] One", "") + "\n"
	diffLines(t, render.ListAll(b, render.Options{}), want)
}

func TestLinesShowEmptyCategoryMarked(t *testing.T) {
	e := catID("a")
	b := board(t, catSpec(e, "Empty", "a"))
	ls := render.Lines(b, render.Visibility{TUI: true, Folded: map[string]bool{}}, render.Options{})
	if len(ls) != 1 || !strings.Contains(ls[0].Text, "Empty") || !strings.Contains(ls[0].Text, "empty") {
		t.Fatalf("lines = %+v", ls)
	}
}

func TestLinesOpenHeaderHasNoCount(t *testing.T) {
	f := catID("a")
	b := board(t, catSpec(f, "Features", "a"),
		taskSpec{id: idAB1, alias: "ab1", title: "One", ord: "a", cat: f})
	ls := render.Lines(b, render.Visibility{TUI: true, Folded: map[string]bool{}}, render.Options{})
	if strings.Contains(ls[0].Text, "stor") {
		t.Fatalf("open header = %q", ls[0].Text)
	}
}

func TestLinesFoldedHeaderShowsCount(t *testing.T) {
	f := catID("a")
	b := board(t, catSpec(f, "Features", "a"),
		taskSpec{id: idAB1, alias: "ab1", title: "One", ord: "a", cat: f},
		taskSpec{id: idBH2, alias: "bh2", title: "Two", ord: "b", cat: f})
	ls := render.Lines(b, render.Visibility{TUI: true, Folded: map[string]bool{f: true}}, render.Options{})
	if len(ls) != 1 || ls[0].Text != "▸ Features (2 stories)" {
		t.Fatalf("lines = %+v", ls)
	}
	b = board(t, catSpec(f, "Features", "a"),
		taskSpec{id: idAB1, alias: "ab1", title: "One", ord: "a", cat: f})
	ls = render.Lines(b, render.Visibility{TUI: true, Folded: map[string]bool{f: true}}, render.Options{})
	if ls[0].Text != "▸ Features (1 story)" {
		t.Fatalf("lines = %+v", ls)
	}
}

func TestLineCatIsCategoryID(t *testing.T) {
	f := catID("a")
	b := board(t, catSpec(f, "Features", "a"),
		taskSpec{id: idAB1, alias: "ab1", title: "One", ord: "a", cat: f},
		taskSpec{id: idBH2, alias: "bh2", title: "Loose", ord: "b"})
	ls := render.Lines(b, render.Visibility{}, render.Options{})
	for _, l := range ls {
		if l.TaskID == idAB1 && l.Cat != f {
			t.Errorf("story Cat = %q", l.Cat)
		}
		if l.TaskID == idBH2 && l.Cat != "" {
			t.Errorf("loose Cat = %q", l.Cat)
		}
	}
	if ls[0].Cat != f {
		t.Errorf("header Cat = %q", ls[0].Cat)
	}
}

// lineWith is the first line of out that contains ref, or "".
func lineWith(out, ref string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, ref) {
			return l
		}
	}
	return ""
}

// m7: the count is the row's direct subtasks an expand would show.
func TestCountIsDirectSubtasksAnExpandWouldShow(t *testing.T) {
	b := fixtureBoard(t)
	out := render.List(b, render.Options{})
	// ab1's only open subtask, ad7, is drawn; ad7's ae2 is drawn.
	for _, ref := range []string{"ab1:", "ad7:"} {
		if l := lineWith(out, ref); strings.Contains(l, "subtask") {
			t.Errorf("%s carries a count: %q", ref, l)
		}
	}
	// bh2's subtasks are all closed: none passes, none drawn → the total.
	if l := lineWith(out, "bh2:"); !strings.Contains(l, "(+2 subtasks)") {
		t.Errorf("bh2 = %q, want (+2 subtasks)", l)
	}
}

// w3, t6: one subtask is singular; a drawn subtask does not count; under
// --all an undrawn closed sibling does.
func TestCountSingularAndUndrawnClosedSiblings(t *testing.T) {
	b := fixtureBoard(t)
	// Context of ab1 alone draws only ab1: its one open subtask, ad7, is
	// not drawn.
	ctx := render.Context(b, []*task.Task{mustResolve(t, b, "ab1")}, render.Options{})
	if l := lineWith(ctx, "ab1:"); !strings.Contains(l, "(+1 subtask)") || strings.Contains(l, "subtasks") {
		t.Errorf("ab1 in context = %q, want (+1 subtask)", l)
	}
	// list ad7 --all: ab1's subtasks ac3 (done) and ad7 both pass Every,
	// ac3 is not drawn.
	vis := render.SubtreeSet(b, []*task.Task{mustResolve(t, b, "ad7")}, true)
	out := render.Subset(b, vis, render.Every, true, render.Options{})
	if l := lineWith(out, "ab1:"); !strings.Contains(l, "(+1 subtask)") {
		t.Errorf("ab1 = %q, want (+1 subtask)", l)
	}
}

func TestCountUnderListRefShowsUndrawnOpenSiblings(t *testing.T) {
	const idAF1 = "8af1aaa0000000000000000000000000000000af"
	specs := append(fixtureSpecs(), taskSpec{id: idAF1, alias: "af1", title: "Refresh tokens", parent: idAB1, ord: "c", status: task.StatusPending})
	b := board(t, specs...)
	vis := render.SubtreeSet(b, []*task.Task{mustResolve(t, b, "ad7")}, false)
	out := render.Subset(b, vis, render.Open, false, render.Options{})
	if l := lineWith(out, "ab1:"); !strings.Contains(l, "(+1 subtask)") {
		t.Errorf("ab1 = %q, want (+1 subtask)", l)
	}
	if l := lineWith(out, "ad7:"); strings.Contains(l, "subtask") {
		t.Errorf("ad7 carries a count: %q", l)
	}
}

func TestCountIsQuietWhenADrawnClosedChildIsTheOnlyOneShown(t *testing.T) {
	b := fixtureBoard(t)
	out := render.Context(b, []*task.Task{mustResolve(t, b, "cf1")}, render.Options{})
	if l := lineWith(out, "bh2:"); l == "" || strings.Contains(l, "subtask") {
		t.Errorf("bh2 = %q, want drawn with no count", l)
	}
}

func TestListAllCountsNothingWhenAllIsDrawn(t *testing.T) {
	if out := render.ListAll(fixtureBoard(t), render.Options{}); strings.Contains(out, "subtask") {
		t.Errorf("ListAll carries a count:\n%s", out)
	}
}

func TestFilterForPicksEveryOrOpen(t *testing.T) {
	done := &task.Task{Status: task.StatusDone}
	pending := &task.Task{Status: task.StatusPending}
	if !render.FilterFor(true)(done) {
		t.Error("FilterFor(true) dropped a done task")
	}
	if render.FilterFor(false)(done) {
		t.Error("FilterFor(false) kept a done task")
	}
	if !render.FilterFor(false)(pending) {
		t.Error("FilterFor(false) dropped a pending task")
	}
}

// idOrphan shares its first character with idAB1. Only a closed task can be
// without an alias: the board gives an open one a new alias.
const idOrphan = "1f3c9ab0000000000000000000000000000000ff"

func TestRefWithoutAnAliasShowsItsUniqueStart(t *testing.T) {
	specs := func(s task.Status) []taskSpec {
		return []taskSpec{
			{id: idAB1, alias: "ab1", title: "Story", ord: "a", status: task.StatusPending},
			{id: idOrphan, title: "Lost alias", ord: "b", parent: idAB1, status: s},
		}
	}
	st := render.NewStyles(true)
	o := render.Options{Color: true}
	b := board(t, specs(task.StatusDone)...)
	twoTone := st.Ref("1f") + st.RefRest("3c9ab") + ": "

	if got := render.ListAll(b, o); !strings.Contains(got, twoTone) {
		t.Errorf("list: %q not found in %q", twoTone, got)
	}
	if got := render.View(b, mustResolve(t, b, idAB1), o); !strings.Contains(got, twoTone) {
		t.Errorf("view's subtasks: %q not found in %q", twoTone, got)
	}
	if got := render.OpenSubtasks(b, mustResolve(t, b, idAB1), []*task.Task{mustResolve(t, b, idOrphan)}, render.Refusal{Do: "Finish", Open: "unfinished"}, o); !strings.Contains(got, twoTone) {
		t.Errorf("open subtasks: %q not found in %q", twoTone, got)
	}
	// No unique start known: one colour.
	if got, want := render.Row(mustResolve(t, b, idOrphan), 0, 0, false, nil, st), st.Ref("1f3c9ab")+": "; !strings.HasPrefix(got, want) {
		t.Errorf("Row = %q, want prefix %q", got, want)
	}
	if got, want := render.ListAll(board(t, specs(task.StatusCancelled)...), o), st.Cancelled("1f3c9ab"); !strings.Contains(got, want) {
		t.Errorf("cancelled: %q not found in %q", want, got)
	}
}
