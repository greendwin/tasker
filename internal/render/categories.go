package render

import (
	"fmt"
	"strings"

	"github.com/greendwin/tasker/internal/task"
)

// Categories renders one line per live category, in board order: the name at
// column 0 and "<open> open / <total> stories" in the annotation column, where
// a story is open while it is not done or cancelled. A board with no category
// reads "No categories."
func Categories(b *task.Board, o Options) string {
	if len(b.Categories) == 0 {
		return "No categories.\n"
	}

	st := NewStyles(o.Color)
	var out strings.Builder
	for _, c := range b.Categories {
		stories := b.StoriesIn(c.ID)
		open := 0
		for _, s := range stories {
			if !s.Status.Closed() {
				open++
			}
		}
		name := StripControl(c.Name)
		count := fmt.Sprintf("%d open / %s", open, storyCount(len(stories)))
		out.WriteString(annotate(name, st.Cat(name), []string{st.Count(count)}))
		out.WriteString("\n")
	}
	return out.String()
}
