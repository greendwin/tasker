package render

import (
	"hash/fnv"
	"slices"
	"strconv"

	"github.com/fatih/color"
	"github.com/greendwin/tasker/internal/task"
)

// maxLabelTags is how many labels a row shows before the rest collapse into
// a "+N" count.
const maxLabelTags = 3

// labelTags returns the visible tags of a row, in plain text: "#label" for
// the first maxLabelTags labels, then "+N" for the N left over. The todo
// labels come first, so that other labels do not push them into the N. Labels
// are stored text, so they are filtered like any other; a label with nothing
// left after filtering is skipped.
func labelTags(labels []string) []string {
	var tags []string
	hidden := 0
	labels = slices.Clone(labels)
	slices.SortStableFunc(labels, func(a, b string) int { return todoRank(a) - todoRank(b) })
	for _, l := range labels {
		l = StripControl(l)
		if l == "" {
			continue
		}
		if len(tags) == maxLabelTags {
			hidden++
			continue
		}
		tags = append(tags, "#"+l)
	}
	if hidden > 0 {
		tags = append(tags, "+"+strconv.Itoa(hidden))
	}
	return tags
}

// todoRank puts the todo labels before the others.
func todoRank(label string) int {
	if task.IsTodo(label) {
		return 0
	}
	return 1
}

// labelPalette is what a label's colour is picked from: no green, which
// belongs to done, and no blue, which belongs to refs and progress.
var labelPalette = []color.Attribute{
	color.FgMagenta, color.FgCyan, color.FgHiMagenta, color.FgHiCyan,
	color.FgRed, color.FgHiRed,
}

// labelAttr is the colour of a label: yellow for todo and todo/*, else one
// of the palette, picked by a stable hash so a label looks the same on every
// row and every run.
func labelAttr(label string) color.Attribute {
	if task.IsTodo(label) {
		return color.FgYellow
	}
	h := fnv.New32a()
	h.Write([]byte(label))
	return labelPalette[h.Sum32()%uint32(len(labelPalette))]
}
