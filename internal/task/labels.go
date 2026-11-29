package task

import (
	"sort"
	"strings"
)

// Reserved label prefixes: a label starting with one of these belongs to
// tasker's own bookkeeping and is never shown to the user as a plain label.
const (
	ParentPrefix = "t:parent:"
	OrdPrefix    = "t:ord:"
	StatusPrefix = "t:status:"
	CatPrefix    = "t:cat:"
	AliasPrefix  = "t:alias:"
)

// reservedNamespace is the prefix shared by every reserved label, known or
// not. A label under this namespace that tasker doesn't recognise (e.g. one
// added by a future version) is still hidden rather than shown as a plain
// label.
const reservedNamespace = "t:"

// Meta is the parsed form of a task's labels: the reserved fields tasker
// stores as labels, plus the remaining user labels.
type Meta struct {
	Parent string
	Ord    string
	Status string
	Cat    string
	Alias  string
	Labels []string
	// Dropped are the whole reserved labels that lost when a field was set
	// more than once, in the order they appeared. They are whole labels, not
	// bare values, so a caller can remove exactly the labels that lost.
	Dropped []string
}

// IsReserved reports whether label falls in tasker's reserved "t:" label
// namespace, whether or not it is one of the prefixes tasker currently
// recognises.
func IsReserved(label string) bool {
	return strings.HasPrefix(label, reservedNamespace)
}

// ParseLabels splits raw into the reserved t: fields and the remaining user
// labels, which are sorted and deduplicated of reserved entries.
//
// When the same reserved field appears more than once — two t:parent: labels,
// say, left by two worktrees that both reparented the task and then merged —
// the last occurrence wins and every earlier one goes to Dropped, whole, for
// a caller to remove. Snapshot.Labels arrives in the order the task's
// operation log last added each label, an order the storage derives from the
// operations' Lamport clocks, so for a label set read from a repository "the
// last occurrence wins" is the spec's "higher Lamport clock wins": the value
// the newest write set is the one that survives. A hand-built
// snapshot has no operation log behind it, but loses nothing by it, because
// "the last occurrence of a repeated field wins" is a well-defined rule for
// any slice whatever produced it.
func ParseLabels(raw []string) Meta {
	var m Meta
	var labels []string

	set := func(field *string, prefix, value string) {
		if *field != "" {
			m.Dropped = append(m.Dropped, prefix+*field)
		}
		*field = value
	}

	for _, label := range raw {
		switch {
		case strings.HasPrefix(label, ParentPrefix):
			set(&m.Parent, ParentPrefix, strings.TrimPrefix(label, ParentPrefix))
		case strings.HasPrefix(label, OrdPrefix):
			set(&m.Ord, OrdPrefix, strings.TrimPrefix(label, OrdPrefix))
		case strings.HasPrefix(label, StatusPrefix):
			set(&m.Status, StatusPrefix, strings.TrimPrefix(label, StatusPrefix))
		case strings.HasPrefix(label, CatPrefix):
			set(&m.Cat, CatPrefix, strings.TrimPrefix(label, CatPrefix))
		case strings.HasPrefix(label, AliasPrefix):
			set(&m.Alias, AliasPrefix, strings.TrimPrefix(label, AliasPrefix))
		case IsReserved(label):
			// Unknown reserved label: hidden, not surfaced as a plain label.
		default:
			labels = append(labels, label)
		}
	}

	sort.Strings(labels)
	m.Labels = labels
	return m
}
