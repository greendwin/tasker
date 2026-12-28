package tui

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// offer is what can stand in place of the runes [from, to) of a prompt's text.
type offer struct {
	from, to int
	names    []string
}

// cycle is a completion under way: names[at] stands at from. It keeps the
// names of the first tab, whatever the text and the board become.
type cycle struct {
	from  int
	names []string
	at    int
}

// offerGap stands before the offered names and between them.
const offerGap = "  "

// minOfferWidth is the fewest cells the offered names are drawn in.
const minOfferWidth = 4

// tagAt is the tag the cursor at pos is in or right after: the runes after its
// "#". The cursor before the "#" is in no tag. Any Unicode space ends a word, as
// in the matcher.
func tagAt(text []rune, pos int) (from, to int, ok bool) {
	start := pos
	for start > 0 && !unicode.IsSpace(text[start-1]) {
		start--
	}
	if start == pos || text[start] != '#' {
		return 0, 0, false
	}
	end := pos
	for end < len(text) && !unicode.IsSpace(text[end]) {
		end++
	}
	return start + 1, end, true
}

// tagOffer completes the tag at pos of a filter's text under view: the labels
// of the tasks that the rest of the filter shows, the most used first.
func (m *Model) tagOffer(view filterView, text []rune, pos int) offer {
	from, to, ok := tagAt(text, pos)
	if !ok {
		return offer{}
	}
	typed := strings.ToLower(string(text[from:to]))
	rest := string(text[:from-1]) + string(text[to:])
	spelled := strings.Fields(strings.ToLower(rest))

	b := m.src.Board()
	uses := map[string]int{}
	for _, t := range render.Matches(b, m.visibility(filter{text: rest, view: view}.match(b))) {
		for _, l := range t.Labels {
			low := strings.ToLower(l)
			// A label ValidateLabel refuses may not be one word.
			if strings.HasPrefix(low, typed) && !slices.Contains(spelled, "#"+low) && task.ValidateLabel(l) == nil {
				uses[l]++
			}
		}
	}
	var names []string
	for l := range uses {
		names = append(names, l)
	}
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(cmp.Compare(uses[b], uses[a]), cmp.Compare(a, b))
	})
	return offer{from: from, to: to, names: names}
}

// tab puts the next (dir 1) or the previous (dir -1) offered name into the
// text. The first tab skips a name that is typed already, if there is another.
func (p *prompt) tab(dir int) {
	c := p.cycle
	var end int
	if c != nil {
		end = c.from + len([]rune(c.names[c.at]))
		c.at = (c.at + dir + len(c.names)) % len(c.names)
	} else {
		o := p.complete(p.line.text, p.line.pos)
		n := len(o.names)
		if n == 0 {
			return
		}
		c, end = &cycle{from: o.from, names: o.names}, o.to
		if dir < 0 {
			c.at = n - 1
		}
		if n > 1 && o.names[c.at] == string(p.line.text[o.from:o.to]) {
			c.at = (c.at + dir + n) % n
		}
		p.cycle = c
	}
	p.edit(func() {
		p.line.cut(c.from, end)
		p.line.insert(c.names[c.at])
	})
}

// offersView is the names on offer in at most w cells, "" when there are none
// or no room: dimmed, the picked one in reverse video. Names before the picked
// one give way to it.
func (p *prompt) offersView(st render.Styles, w int) string {
	if p.complete == nil || w < minOfferWidth {
		return ""
	}
	var names []string
	picked := -1
	if p.cycle != nil {
		names, picked = p.cycle.names, p.cycle.at
	} else {
		names = p.complete(p.line.text, p.line.pos).names
	}

	mark, first := "", 0
	for first < picked && ansi.StringWidth(mark+strings.Join(names[first:picked+1], offerGap)) > w {
		first++
		mark = cutMark
	}
	drawn := make([]string, 0, len(names))
	for i := first; i < len(names); i++ {
		if i == picked {
			drawn = append(drawn, reverseOn+names[i]+reverseOff)
		} else {
			drawn = append(drawn, st.Count(names[i]))
		}
	}
	return ansi.Truncate(mark+strings.Join(drawn, offerGap), w, cutMark)
}
