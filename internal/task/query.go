package task

import (
	"fmt"
	"slices"
	"strings"
)

// Query is a search over the board. Its filters narrow each other; an empty
// one lets every task through.
type Query struct {
	// Text is split into words at whitespace. Each word must be found, in any
	// case, in the task's title, alias or description, or name the task as
	// alias/id. A word #tag must instead start one of the task's labels, in
	// any case; a lone # is any label. A word after a ! must not be found, and
	// a lone ! does nothing.
	Text string
	// Statuses are alternatives. Asking for a closed one needs no All.
	Statuses []Status
	// Labels must all be on the task, spelled exactly so.
	Labels []string
	// Cat is the id of the category the task's story is in.
	Cat string
	// Parent is the id of a task above, at any depth.
	Parent string
	// All lets closed tasks through. It is no filter by itself.
	All bool
}

// Empty reports whether q filters nothing out but closed tasks.
func (q Query) Empty() bool {
	return len(textWords(q.Text)) == 0 && len(q.Statuses) == 0 && len(q.Labels) == 0 &&
		q.Cat == "" && q.Parent == ""
}

// Matcher is q as a test of one task of b. An unreadable task never passes.
func (q Query) Matcher(b *Board) func(*Task) bool {
	words := queryWords(b, q.Text)
	return func(t *Task) bool {
		return !t.isStub() && q.matchStatus(t) && q.matchLabels(t) && q.matchPlace(b, t) && matchWords(words, t)
	}
}

func (q Query) matchStatus(t *Task) bool {
	if len(q.Statuses) > 0 {
		return slices.Contains(q.Statuses, t.Status)
	}
	return q.All || !t.Status.Closed()
}

func (q Query) matchLabels(t *Task) bool {
	for _, l := range q.Labels {
		if !slices.Contains(t.Labels, l) {
			return false
		}
	}
	return true
}

// matchPlace is the category and the parent: both are read off the chain
// above t, whose last task is the story that carries the category.
func (q Query) matchPlace(b *Board, t *Task) bool {
	if q.Cat == "" && q.Parent == "" {
		return true
	}
	above := b.Ancestors(t.ID)
	story := t
	if len(above) > 0 {
		story = above[len(above)-1]
	}
	if q.Cat != "" && story.CatID != q.Cat {
		return false
	}
	return q.Parent == "" || slices.ContainsFunc(above, func(a *Task) bool { return a.ID == q.Parent })
}

// queryWord is one word of the text in lower case, and the id of the task it
// names when it is an alias/id. A tag's text is without its "#", and that of a
// word that must not be found without its "!".
type queryWord struct {
	text, id string
	tag, not bool
}

// textWords is the words of a query's text that narrow it: all but a lone "!".
func textWords(text string) []string {
	return slices.DeleteFunc(strings.Fields(text), func(w string) bool { return w == "!" })
}

func queryWords(b *Board, text string) []queryWord {
	var out []queryWord
	for _, w := range textWords(strings.ToLower(text)) {
		w, not := strings.CutPrefix(w, "!")
		if tag, ok := strings.CutPrefix(w, "#"); ok {
			out = append(out, queryWord{text: tag, tag: true, not: not})
			continue
		}
		word := queryWord{text: w, not: not}
		if alias, id, ok := strings.Cut(w, "/"); ok && IsAlias(alias) {
			if t, err := b.lookupID(id); err == nil {
				word.id = t.ID
			}
		}
		out = append(out, word)
	}
	return out
}

func matchWords(words []queryWord, t *Task) bool {
	if len(words) == 0 {
		return true
	}
	fields := []string{strings.ToLower(t.Title), strings.ToLower(t.Alias), strings.ToLower(t.Description)}
	return !slices.ContainsFunc(words, func(w queryWord) bool { return w.in(t, fields) == w.not })
}

// in reports whether w is found in t, whose texts are fields in lower case.
func (w queryWord) in(t *Task, fields []string) bool {
	if w.tag {
		return hasLabelPrefix(t, w.text)
	}
	return w.id == t.ID || slices.ContainsFunc(fields, func(f string) bool { return strings.Contains(f, w.text) })
}

// hasLabelPrefix reports whether a label of t starts with the lower-case prefix.
func hasLabelPrefix(t *Task, prefix string) bool {
	return slices.ContainsFunc(t.Labels, func(l string) bool { return strings.HasPrefix(strings.ToLower(l), prefix) })
}

// ParseStatuses parses the spec's spellings of statuses. Its error names the
// one it does not know and every one there is.
func ParseStatuses(names []string) ([]Status, error) {
	var out []Status
	for _, n := range names {
		s, err := ParseStatus(n)
		if err != nil {
			return nil, fmt.Errorf("unknown status %q: it is one of %s", n, statusNames())
		}
		out = append(out, s)
	}
	return out, nil
}

func statusNames() string {
	var names []string
	for s := StatusPending; s <= StatusCancelled; s++ {
		names = append(names, s.String())
	}
	return strings.Join(names, ", ")
}
