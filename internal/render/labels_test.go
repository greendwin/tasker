package render_test

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

func labelRow(t *testing.T, s render.Styles, labels ...string) string {
	t.Helper()
	b := board(t, taskSpec{id: idAB1, alias: "ab1", title: "Title", ord: "a", labels: labels})
	return render.Row(mustResolve(t, b, "ab1"), 0, 0, false, nil, s)
}

func TestRowShowsLabels(t *testing.T) {
	got := labelRow(t, render.NewStyles(false), "spec", "todo")
	if want := "ab1: Title #todo #spec"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRowCapsLabels(t *testing.T) {
	got := labelRow(t, render.NewStyles(false), "a", "b", "c", "d", "e")
	if want := "ab1: Title #a #b #c +2"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRowLabelsStripControl(t *testing.T) {
	got := labelRow(t, render.NewStyles(false), "x\x1b[31m")
	if want := "ab1: Title #x[31m"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if strings.Contains(got, "\x1b") {
		t.Errorf("ESC in %q", got)
	}
}

// A label of invisible characters alone shows nothing and takes no place.
func TestRowSkipsLabelsWithNothingToShow(t *testing.T) {
	got := labelRow(t, render.NewStyles(false), "\u202e", "a", "b", "c")
	if want := "ab1: Title #a #b #c"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRowLabelColorsStable(t *testing.T) {
	s := render.NewStyles(true)
	if got := labelRow(t, s, "todo"); !strings.Contains(got, "\x1b[33m#todo") {
		t.Errorf("todo not yellow: %q", got)
	}
	if got := labelRow(t, s, "todo/x"); !strings.Contains(got, "\x1b[33m#todo/x") {
		t.Errorf("todo/x not yellow: %q", got)
	}
	for _, l := range []string{"spec", "ui", "plan", "bug", "x", "y", "z", "a1", "a2", "a3", "a4"} {
		a, b := labelRow(t, s, l), labelRow(t, s, l)
		if a != b {
			t.Errorf("%s unstable: %q vs %q", l, a, b)
		}
		i := strings.Index(a, "#"+l)
		if i < 0 {
			t.Fatalf("no tag in %q", a)
		}
		esc := a[strings.LastIndex(a[:i], "\x1b["):i]
		if esc == "\x1b[32m" || esc == "\x1b[34m" {
			t.Errorf("%s got forbidden colour %q", l, esc)
		}
	}
}

func TestRowCancelledDimsLabels(t *testing.T) {
	b := board(t, taskSpec{id: idAB1, alias: "ab1", title: "T", ord: "a", status: task.StatusCancelled, labels: []string{"todo"}})
	got := render.Row(mustResolve(t, b, "ab1"), 0, 0, false, nil, render.NewStyles(true))
	if strings.Contains(got, "\x1b[33m") {
		t.Errorf("cancelled tag kept its colour: %q", got)
	}
	if want := render.NewStyles(true).Cancelled("#todo"); !strings.Contains(got, want) {
		t.Errorf("cancelled tag not drawn dim: want %q in %q", want, got)
	}
}

func TestRowLabelsCountTowardAnnotationPadding(t *testing.T) {
	b := board(t, taskSpec{id: idAB1, alias: "ab1", title: "Title", ord: "a", labels: []string{"a"}})
	got := render.Row(mustResolve(t, b, "ab1"), 0, 0, false, []string{"N"}, render.NewStyles(false))
	if want := pad("ab1: Title #a", "N"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRowNoLabelsUnchanged(t *testing.T) {
	got := labelRow(t, render.NewStyles(false))
	if want := "ab1: Title"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Invisible format characters are dropped from what is drawn, but the joiners
// an emoji or a script is written with, and visible Arabic signs, stay.
func TestStripControlDropsInvisibleCharacters(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"a\u202eb\u2066c\u200bd\ufeffe\u00adf": "abcdef",
		"\U0001F468\u200d\U0001F4BB code":      "\U0001F468\u200d\U0001F4BB code",
		"\u0645\u06cc\u200c\u062e":             "\u0645\u06cc\u200c\u062e",
		"\u06dd1":                              "\u06dd1",
		"line\u2028separator\u2029s":           "lineseparators",
	} {
		if got := render.StripControl(in); got != want {
			t.Errorf("StripControl(%+q) = %+q, want %+q", in, got, want)
		}
		if got := render.StripControlMultiline("x\n\t" + in); got != "x\n\t"+want {
			t.Errorf("StripControlMultiline(%+q) = %+q, want %+q", in, got, want)
		}
	}
}

// Other labels do not push the todo labels out of a row.
func TestRowShowsTodoLabelsFirst(t *testing.T) {
	got := labelRow(t, render.NewStyles(false), "a", "b", "c", "todo", "todo/ui")
	if want := "ab1: Title #todo #todo/ui #a +2"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
