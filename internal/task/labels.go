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
	KindPrefix   = "t:kind:"
	// FromPrefix marks a task imported from mcp-tasker's .tasker/ tree; its
	// value is the old id. tasker upgrade reads it to tell a rerun.
	FromPrefix = "t:from:"
)

// KindCategory is the t:kind: value that marks a bug as a category.
const KindCategory = "category"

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
	Kind   string
	From   string
	Labels []string
	// Files are the file records that parse, in label order. One that does
	// not parse is hidden and kept, never an error.
	Files []File
	// Cleaned are the marks of cleaned up files that parse, as Files.
	Cleaned []CleanedMark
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
//
// A bare reserved label — `t:parent:` with nothing after the prefix, which
// `git bug label new t:parent:` can write directly — carries an empty value
// and never displaces a real one: a healed board must not promote a task to
// root just because something elsewhere appended the bare label after the
// real `t:parent:X` one. The bare label is the thing reported as dropped in
// that case, not the value it failed to overwrite. And a field repeating its
// own surviving value — two identical labels, or a bare one arriving before
// any real value is seen — drops nothing at all: the value is unchanged, so
// there is no loser to report.
func ParseLabels(raw []string) Meta {
	var m Meta
	var labels []string

	set := func(field *string, prefix, value string) {
		if value == *field {
			// The same label seen again, or a bare `t:parent:` arriving after
			// a real value: either way the surviving value is unchanged, so
			// it must not be reported as a loser — a caller that removed it
			// as Dropped would delete the link the board relies on.
			return
		}
		if value == "" {
			// An empty value never displaces a real one: a bare reserved
			// label (`git bug label new t:parent:`, say) carries no value to
			// win with, and *field already holds whatever the real label, if
			// any, last set. The bare label itself is the thing wrong here,
			// so it is what gets dropped.
			if *field != "" {
				m.Dropped = append(m.Dropped, prefix)
			}
			return
		}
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
		case strings.HasPrefix(label, KindPrefix):
			set(&m.Kind, KindPrefix, strings.TrimPrefix(label, KindPrefix))
		case strings.HasPrefix(label, FromPrefix):
			set(&m.From, FromPrefix, strings.TrimPrefix(label, FromPrefix))
		case strings.HasPrefix(label, FilePrefix):
			// Every record counts, so none is Dropped; a broken one is hidden.
			if im, ok := ParseFile(label); ok {
				m.Files = append(m.Files, im)
			}
		case strings.HasPrefix(label, CleanedPrefix):
			if mark, ok := ParseCleaned(label); ok {
				m.Cleaned = append(m.Cleaned, mark)
			}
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
