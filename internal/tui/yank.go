package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/render"
)

// yank copies the refs of the marked tasks, which it unmarks, or that of the
// cursor's task: in full, since an alias alone is reused, and separated by
// spaces, as commands take them. The terminal copies them and does not tell
// whether it did.
func (m *Model) yank() tea.Cmd {
	targets := m.targets()
	if len(targets) == 0 {
		return nil
	}
	refs := make([]string, len(targets))
	for i, t := range targets {
		refs[i] = render.HeaderRef(t)
	}
	clear(m.marked)
	said := refs[0]
	if len(refs) > 1 {
		said = fmt.Sprintf("%d refs", len(refs))
	}
	m.setStatus("copied "+said, false)
	return tea.SetClipboard(strings.Join(refs, " "))
}
