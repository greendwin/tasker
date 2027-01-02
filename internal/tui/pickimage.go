package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// pick is the window that asks which of several images to open.
type pick struct {
	// of is how the title names their task.
	of     string
	images []task.FileContent
	cursor int
}

var pickHints = []hint{{"enter", "open"}, {"a", "all"}, {"esc", "close"}}

// pickImage opens the window over the images of the task of, with the cursor
// on the newest.
func (m *Model) pickImage(of string, images []task.FileContent) {
	p := &pick{of: of, images: images}
	for i, f := range images {
		if !f.File.Added.Before(images[p.cursor].File.Added) {
			p.cursor = i
		}
	}
	m.mode, m.pick = modeOpen, p
}

func (m *Model) pickKey(k string) tea.Cmd {
	p := m.pick
	last := len(p.images) - 1
	opened := p.images
	switch k {
	case "up", "k":
		p.cursor = max(p.cursor-1, 0)
		return nil
	case "down", "j":
		p.cursor = min(p.cursor+1, last)
		return nil
	case "home", "g":
		p.cursor = 0
		return nil
	case "end", "G":
		p.cursor = last
		return nil
	case "ctrl+c":
		return m.quit()
	case "esc", "q":
		opened = nil
	case "enter", "o":
		opened = opened[p.cursor : p.cursor+1]
	case "a":
	default:
		return nil
	}
	m.mode, m.pick, m.leaving = modeNormal, nil, ""
	return m.viewImages(opened)
}

// viewImages starts the viewer on images, if there are any.
func (m *Model) viewImages(images []task.FileContent) tea.Cmd {
	if len(images) == 0 {
		return nil
	}
	open := m.opts.OpenImages
	m.files.opening = len(images)
	return func() tea.Msg { return openedMsg{open(images)} }
}

// pickBoxed reports whether the window has its box, and in it the keys, in h
// lines.
func pickBoxed(h int) bool { return h >= 4 }

// pickLines is the window: a box with a row for each image, in at most w cells
// and h lines. The rows around the cursor are kept, and the box goes when there
// is no room for a row in it.
func (m *Model) pickLines(w, h int) []string {
	st := m.styles()
	rows := m.pickRows(max(w-4, 0))
	boxed := pickBoxed(h)
	room := h
	if boxed {
		room = h - 3
	}
	if room <= 0 {
		return nil
	}
	top := clamp(m.pick.cursor-room/2, 0, max(len(rows)-room, 0))
	hints := hintLine(st, pickHints)
	title := "─ open an image of " + m.pick.of + " "
	inner := max(ansi.StringWidth(hints), ansi.StringWidth(title))
	for _, row := range rows {
		inner = max(inner, ansi.StringWidth(row))
	}
	inner = clamp(inner, 0, max(w-4, 0))

	var body []string
	for i := top; i < min(top+room, len(rows)); i++ {
		row := pad(ansi.Truncate(rows[i], inner, "…"), inner)
		if i == m.pick.cursor {
			row = reverseOn + row + reverseOff
		}
		body = append(body, row)
	}
	if boxed {
		body = append(body, pad(ansi.Truncate(hints, inner, "…"), inner))
		for i, l := range body {
			body[i] = "│ " + l + " │"
		}
		title = ansi.Truncate(title, inner+2, "")
		head := "┌" + title + strings.Repeat("─", inner+2-ansi.StringWidth(title)) + "┐"
		body = append([]string{head}, body...)
		body = append(body, "└"+strings.Repeat("─", inner+2)+"┘")
	}
	for i, l := range body {
		body[i] = ansi.Truncate(l, w, "")
	}
	return body
}

// pickRows is a line for each image, in w cells if it can: long names are cut
// to leave room for the size and the date.
func (m *Model) pickRows(w int) []string {
	t := &task.Task{}
	longest := 0
	for _, f := range m.pick.images {
		f.File.Name = render.StripControl(f.File.Name)
		t.Files = append(t.Files, f.File)
		longest = max(longest, ansi.StringWidth(f.File.Name))
	}
	rows := render.FileLines(t, nil, render.NewStyles(false))
	widest := 0
	for _, row := range rows {
		widest = max(widest, ansi.StringWidth(row))
	}
	const shortest = 4 // less of a name says nothing
	if widest <= w || longest <= shortest {
		return rows
	}
	for i := range t.Files {
		t.Files[i].Name = ansi.Truncate(t.Files[i].Name, max(longest-(widest-w), shortest), "…")
	}
	return render.FileLines(t, nil, render.NewStyles(false))
}
