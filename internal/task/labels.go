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
// A snapshot is a set of labels with no per-label Lamport clock attached, so
// when the same reserved field appears more than once (e.g. two
// t:parent: labels after a merge) there is no way to tell which write is
// newer from here. ParseLabels picks the lexicographically smallest value,
// which is deterministic across every machine that reads the snapshot.
// Slice 3's validator reads the operation log, applies the spec's "higher
// Lamport clock wins" rule, and writes a repair; until a repair lands,
// every reader of the raw snapshot agrees on this same smallest value.
func ParseLabels(raw []string) Meta {
	var m Meta
	var labels []string

	set := func(field *string, value string) {
		if *field == "" || value < *field {
			*field = value
		}
	}

	for _, label := range raw {
		switch {
		case strings.HasPrefix(label, ParentPrefix):
			set(&m.Parent, strings.TrimPrefix(label, ParentPrefix))
		case strings.HasPrefix(label, OrdPrefix):
			set(&m.Ord, strings.TrimPrefix(label, OrdPrefix))
		case strings.HasPrefix(label, StatusPrefix):
			set(&m.Status, strings.TrimPrefix(label, StatusPrefix))
		case strings.HasPrefix(label, CatPrefix):
			set(&m.Cat, strings.TrimPrefix(label, CatPrefix))
		case strings.HasPrefix(label, AliasPrefix):
			set(&m.Alias, strings.TrimPrefix(label, AliasPrefix))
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
