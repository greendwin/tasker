package render

import (
	"hash/fnv"
	"strconv"
	"strings"

	"github.com/fatih/color"
)

// maxLabelTags is how many labels a row shows before the rest collapse into
// a "+N" count.
const maxLabelTags = 3

// labelTags returns the visible tags of a row, in plain text: "#label" for
// the first maxLabelTags labels, then "+N" for the N left over. Labels are
// stored text, so they are filtered like any other; a label with nothing
// left after filtering is skipped.
func labelTags(labels []string) []string {
	var tags []string
	hidden := 0
	for _, l := range labels {
		l = stripControl(l)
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
	if isTodoLabel(label) {
		return color.FgYellow
	}
	h := fnv.New32a()
	h.Write([]byte(label))
	return labelPalette[h.Sum32()%uint32(len(labelPalette))]
}

// isTodoLabel reports whether label is "todo" or a scoped "todo/...".
func isTodoLabel(label string) bool {
	return label == "todo" || strings.HasPrefix(label, "todo/")
}
