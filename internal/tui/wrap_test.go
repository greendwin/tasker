package tui

import (
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/greendwin/tasker/internal/task"
)

// The title of a cancelled subtask that wraps in the panel is struck out on
// each of its lines, and nothing else on the screen is: not the padding, not
// the tree on the next row.
func TestPanelKeepsAStyleToTheWrappedText(t *testing.T) {
	const long = "strucka struckb struckc struckd strucke struckf struckg struckh"
	specs := standardSpecs()
	found := false
	for i := range specs {
		if specs[i].id == idAE2 {
			specs[i].title, specs[i].status, found = long, task.StatusCancelled, true
		}
		if specs[i].id == idAF9 { // closed too, or the tree shows ae2
			specs[i].status = task.StatusCancelled
		}
	}
	if !found {
		t.Fatal("no ae2 in the standard board")
	}

	const w, h = 100, 20
	m := sized(New(source(board(t, specs...)), Options{Color: true}), w, h)
	cursorTo(t, m, idAB1, "")
	send(m, "tab")

	buf := uv.NewScreenBuffer(w, h)
	uv.NewStyledString(m.screen()).Draw(buf, buf.Bounds())
	paneW, _ := m.layout()
	struckRows, words := 0, 0
	for y := range h {
		var row, struck strings.Builder
		for x := range w {
			c := buf.CellAt(x, y)
			if c == nil {
				continue
			}
			if x >= paneW {
				row.WriteString(c.Content)
			}
			if c.Style.Attrs&uv.AttrStrikethrough == 0 {
				continue
			}
			if x < paneW {
				t.Errorf("row %d column %d: the tree is struck out", y, x)
				break
			}
			struck.WriteString(c.Content)
		}
		s := struck.String()
		if s != strings.TrimRight(s, " ") {
			t.Errorf("row %d: the padding is struck out: %q", y, s)
		}
		if got, want := strings.Count(s, "struck"), strings.Count(row.String(), "struck"); got != want {
			t.Errorf("row %d: %d of %d title words struck out: %q", y, got, want, row.String())
		}
		if n := strings.Count(row.String(), "struck"); n > 0 {
			struckRows++
			words += n
		}
	}
	if struckRows < 2 || words != 8 {
		t.Errorf("title has %d words on %d rows, want 8 on several", words, struckRows)
	}
}
