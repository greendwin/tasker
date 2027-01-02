package tui

import (
	"cmp"
	"iter"
	"maps"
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

// wordAt is the word the cursor at pos is in or right after, empty between two
// spaces. Any Unicode space ends a word, as in the matcher.
func wordAt(text []rune, pos int) (from, to int) {
	from, to = pos, pos
	for from > 0 && !unicode.IsSpace(text[from-1]) {
		from--
	}
	for to < len(text) && !unicode.IsSpace(text[to]) {
		to++
	}
	return from, to
}

// tagAt is the tag the cursor at pos is in or right after: the runes after its
// "#", which a "!" may precede. The cursor before the "#" is in no tag.
func tagAt(text []rune, pos int) (from, to int, ok bool) {
	from, to = wordAt(text, pos)
	if from < pos && text[from] == '!' {
		from++
	}
	if from == pos || text[from] != '#' {
		return 0, 0, false
	}
	return from + 1, to, true
}

// tagOffer completes the tag at pos of a filter's text under view: the labels
// of the tasks that the rest of the filter shows, the most used first.
func (m *Model) tagOffer(view filterView, text []rune, pos int) offer {
	from, to, ok := tagAt(text, pos)
	if !ok {
		return offer{}
	}
	// A "!" before the tag stays in the rest, where alone it does nothing.
	rest := string(text[:from-1]) + string(text[to:])
	spelled := strings.Fields(strings.ToLower(rest))

	b := m.src.Board()
	shown := render.Matches(b, m.visibility(filter{text: rest, view: view}.match(b)))
	names := labelsLike(string(text[from:to]), slices.Values(shown), func(l string) bool {
		return slices.Contains(spelled, "#"+strings.ToLower(l))
	})
	return offer{from: from, to: to, names: names}
}

// wordOffer completes the word at pos of a list of labels: the labels of all the
// board's tasks, closed ones too, but those that are in the list already.
func (m *Model) wordOffer(text []rune, pos int) offer {
	from, to := wordAt(text, pos)
	listed := append(strings.Fields(string(text[:from])), strings.Fields(string(text[to:]))...)
	names := labelsLike(string(text[from:to]), maps.Values(m.src.Board().Tasks), func(l string) bool {
		return slices.Contains(listed, l)
	})
	return offer{from: from, to: to, names: names}
}

// labelsLike is the labels of tasks that start with typed, in any case, without
// those skip accepts, the most used first.
func labelsLike(typed string, tasks iter.Seq[*task.Task], skip func(label string) bool) []string {
	typed = strings.ToLower(typed)
	uses := map[string]int{}
	for t := range tasks {
		for _, l := range t.Labels {
			// A label ValidateLabel refuses may not be one word.
			if strings.HasPrefix(strings.ToLower(l), typed) && !skip(l) && task.ValidateLabel(l) == nil {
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
	return names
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
