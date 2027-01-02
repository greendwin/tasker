package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// tagPrompt is a model over tagSpecs, zz1 with the labels more besides, whose
// filter prompt holds text.
func tagPrompt(t *testing.T, text string, more ...string) *Model {
	t.Helper()
	specs := tagSpecs()
	specs[6].labels = append(specs[6].labels, more...)
	m := filterModel(t, board(t, specs...))
	send(m, "/")
	typed(m, text)
	return m
}

func wantText(t *testing.T, m *Model, want string) {
	t.Helper()
	if m.prompt == nil {
		t.Fatalf("no prompt, want text %q", want)
	}
	if got := m.prompt.line.String(); got != want {
		t.Errorf("text %q, want %q", got, want)
	}
}

func TestTagAt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		text     string
		pos      int
		from, to int
		ok       bool
	}{
		{"#pl", 3, 1, 3, true},
		{"#pl", 1, 1, 3, true},
		{"#pl", 0, 0, 0, false},
		{"a #pl b", 4, 3, 5, true},
		{"a #pl b", 5, 3, 5, true},
		{"a #pl b", 6, 0, 0, false},
		{"a#b", 3, 0, 0, false},
		{"", 0, 0, 0, false},
		{"#", 1, 1, 1, true},
		{"!#pl", 4, 2, 4, true},
		{"!#pl", 2, 2, 4, true},
		{"!#pl", 1, 0, 0, false},
		{"!#pl", 0, 0, 0, false},
		{"a !#", 4, 4, 4, true},
		{"!pl", 3, 0, 0, false},
		{"!", 1, 0, 0, false},
		{"a\u3000#pl", 5, 3, 5, true},
		{"#pl\u3000b", 3, 1, 3, true},
		{"#pl\u00a0b", 3, 1, 3, true},
	} {
		from, to, ok := tagAt([]rune(c.text), c.pos)
		if ok != c.ok || ok && (from != c.from || to != c.to) {
			t.Errorf("%q at %d: %d, %d, %v", c.text, c.pos, from, to, ok)
		}
	}
}

func TestTagOffers(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		view  filterView
		all   bool
		more  []string
		text  string
		names []string
	}{
		{"most used first", viewAll, false, nil, "#p", []string{"plan", "prepare"}},
		{"any case", viewAll, false, nil, "#P", []string{"plan", "prepare"}},
		{"lone #", viewAll, false, nil, "#", []string{"plan", "prepare", "todo/ui", "ui"}},
		{"the other words narrow", viewAll, false, nil, "logout #", []string{"plan", "ui"}},
		{"spelled already", viewAll, false, nil, "#plan #", []string{"ui"}},
		{"negated", viewAll, false, nil, "!#p", []string{"plan", "prepare"}},
		{"negated, the other words narrow", viewAll, false, nil, "logout !#", []string{"plan", "ui"}},
		{"negated, spelled already", viewAll, false, nil, "#plan !#", []string{"ui"}},
		{"the view narrows", viewTodo, false, nil, "#", []string{"todo/ui"}},
		{"no such label", viewAll, false, nil, "#zz", nil},
		{"no tag", viewAll, false, nil, "p", nil},
		{"closed with A", viewAll, true, nil, "#p", []string{"plan", "past", "prepare"}},
		{"label with a space", viewAll, false, []string{"needs review"}, "#n", nil},
		{"label on one more", viewAll, false, []string{"pair"}, "#pa", []string{"pair"}},
	} {
		specs := tagSpecs()
		specs[6].labels = append(specs[6].labels, c.more...)
		m := filterModel(t, board(t, specs...))
		if c.all {
			send(m, "A")
		}
		text := []rune(c.text)
		if got := m.tagOffer(c.view, text, len(text)).names; !slices.Equal(got, c.names) {
			t.Errorf("%s: %q offers %q, want %q", c.name, c.text, got, c.names)
		}
	}
}

func TestTabCycles(t *testing.T) {
	t.Parallel()
	m := tagPrompt(t, "#p")
	if got := statusRow(m); got != "[FILTER] #p   plan  prepare" {
		t.Errorf("status row %q", got)
	}
	send(m, "tab")
	wantText(t, m, "#plan")
	wantRows(t, m, idAB1, idAE2, idAF9)
	send(m, "tab")
	wantText(t, m, "#prepare")
	wantRows(t, m, idCJ5)
	send(m, "tab")
	wantText(t, m, "#plan")
	send(m, "shift+tab")
	wantText(t, m, "#prepare")
	shiftDown(m) // as a terminal that reports Shift alone sends it
	send(m, "shift+tab")
	wantText(t, m, "#plan")
	send(m, "x")
	wantText(t, m, "#planx")
	if m.prompt.cycle != nil {
		t.Errorf("cycle %+v goes on after a typed key", m.prompt.cycle)
	}
}

func TestTabCompletesANegatedTag(t *testing.T) {
	t.Parallel()
	m := tagPrompt(t, "!#p")
	send(m, "tab")
	wantText(t, m, "!#plan")
	for _, l := range m.lines {
		if l.Dim || l.TaskID == "" {
			continue
		}
		if slices.Contains(m.src.Board().Tasks[l.TaskID].Labels, "plan") {
			t.Errorf("%q has the label", l.Text)
		}
	}
}

func TestTabStartsWhereItHelps(t *testing.T) {
	t.Parallel()
	m := tagPrompt(t, "#p")
	send(m, "shift+tab")
	wantText(t, m, "#prepare")

	m = tagPrompt(t, "#plan", "planning")
	send(m, "tab")
	wantText(t, m, "#planning")

	m = tagPrompt(t, "#prepare")
	send(m, "tab")
	wantText(t, m, "#prepare")
	wantRows(t, m, idCJ5)
}

func TestEnterAndEscAfterTab(t *testing.T) {
	t.Parallel()
	m := tagPrompt(t, "#p")
	send(m, "tab", "enter")
	wantBadge(t, m, "[FILTER #plan]")

	m = tagPrompt(t, "#p")
	send(m, "tab", "esc")
	wantBadge(t, m, "")
}

func TestTabDoesNothingElsewhere(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"revo", "#zz"} {
		m := tagPrompt(t, text)
		send(m, "tab", "shift+tab")
		wantText(t, m, text)
		if m.detail {
			t.Errorf("%q: tab opened the details", text)
		}
	}
	m := filterModel(t, board(t, tagSpecs()...))
	cursorTo(t, m, idAF9, "")
	send(m, "L", "tab")
	wantText(t, m, "plan ui")
}

func TestTabInTheMiddle(t *testing.T) {
	t.Parallel()
	m := tagPrompt(t, "#p logout")
	send(m, "home", "right", "right", "tab")
	wantText(t, m, "#plan logout")
	if m.prompt.line.pos != 5 {
		t.Errorf("cursor at %d", m.prompt.line.pos)
	}
	send(m, "tab")
	wantText(t, m, "#plan logout")
}

func TestTabAfterAFullWidthSpace(t *testing.T) {
	t.Parallel()
	m := tagPrompt(t, "logout\u3000#p")
	send(m, "tab")
	wantText(t, m, "logout\u3000#plan")
	wantRows(t, m, idAB1, idAE2, idAF9)
}

func TestPasteEndsTheCycle(t *testing.T) {
	t.Parallel()
	m := tagPrompt(t, "#p")
	send(m, "tab")
	m.Update(tea.PasteMsg{Content: " logout"})
	wantText(t, m, "#plan logout")
	if m.prompt.cycle != nil {
		t.Errorf("cycle %+v goes on after a paste", m.prompt.cycle)
	}
}

func TestReloadDuringACycle(t *testing.T) {
	t.Parallel()
	m := filterModel(t, board(t, tagSpecs()...), standardBoard(t))
	send(m, "/")
	typed(m, "#p")
	send(m, "tab")
	m.Update(changedMsg{})
	send(m, "tab")
	wantText(t, m, "#prepare")
	wantRows(t, m)
}

func TestOffersFit(t *testing.T) {
	t.Parallel()
	m := tagPrompt(t, "#p")
	fits := func() {
		for w := 1; w <= 40; w++ {
			sized(m, w, 20)
			if got := ansi.StringWidth(m.statusBar()); got > w {
				t.Errorf("row of %d cells in %d", got, w)
			}
		}
	}
	fits()
	sized(m, len(gutterPlain)+22, 20)
	if got := statusRow(m); got != "[FILTER] #p   plan  p…" {
		t.Errorf("status row %q", got)
	}
	send(m, "tab", "tab")
	fits()
	sized(m, len(gutterPlain)+28, 20)
	row := m.statusBar()
	if !strings.Contains(row, "…") || !strings.Contains(row, reverseOn+"prepare"+reverseOff) || strings.Contains(row, "plan") {
		t.Errorf("status row %q", row)
	}
}

func TestWideOffersFit(t *testing.T) {
	t.Parallel()
	m := tagPrompt(t, "#", "漢字ラベル", "cafe\u0301")
	for i := 0; i < 7; i++ {
		for w := 1; w <= 70; w++ {
			sized(m, w, 20)
			if got := ansi.StringWidth(m.statusBar()); got > w {
				t.Errorf("%q: row of %d cells in %d", m.prompt.line.String(), got, w)
			}
		}
		send(m, "tab")
	}
}

func TestWordOffers(t *testing.T) {
	t.Parallel()
	// ad7 and closed ac3 have plan, ac3 has past too.
	specs := standardSpecs()
	for id, ls := range map[string][]string{
		idAD7: {"plan", "ui"}, idAC3: {"plan", "past", "ui", "two words"}, idAE2: {"plan", "Pair"},
	} {
		for i := range specs {
			if specs[i].id == id {
				specs[i].labels = ls
			}
		}
	}
	m := filterModel(t, board(t, specs...))
	for _, c := range []struct {
		text     string
		pos      int
		from, to int
		names    []string
	}{
		{"", 0, 0, 0, []string{"plan", "ui", "Pair", "past"}},
		{"p", 1, 0, 1, []string{"plan", "Pair", "past"}},
		{"PA", 2, 0, 2, []string{"Pair", "past"}},
		{"plan ", 5, 5, 5, []string{"ui", "Pair", "past"}},
		{"plan p ui", 6, 5, 6, []string{"Pair", "past"}},
		{"new pa", 4, 4, 6, []string{"Pair", "past"}},
		{"pair p", 6, 5, 6, []string{"plan", "Pair", "past"}}, // another label than Pair
		{"#p", 2, 0, 2, nil},
		{"t", 1, 0, 1, nil}, // no label with a space
	} {
		got := m.wordOffer([]rune(c.text), c.pos)
		if got.from != c.from || got.to != c.to || !slices.Equal(got.names, c.names) {
			t.Errorf("%q at %d: %+v, want [%d, %d) %q", c.text, c.pos, got, c.from, c.to, c.names)
		}
	}
}

func TestLabelPromptCompletes(t *testing.T) {
	t.Parallel()
	src := source(board(t, labelBoardSpecs()...))
	m := sized(New(src, Options{}), 80, 14)
	cursorTo(t, m, idAF9, "")
	send(m, "L")
	typed(m, " s")
	if got := statusRow(m); got != "labels: y s   spec" {
		t.Errorf("status row %q", got)
	}
	send(m, "tab") // ac3, which has it, is closed and not on screen
	wantText(t, m, "y spec")
	typed(m, " ")
	send(m, "tab", "tab", "shift+tab")
	wantText(t, m, "y spec plan")
	send(m, "enter")
	wantCalls(t, src, "SetLabels "+idAF9+" add=[spec plan] remove=[]")
}
