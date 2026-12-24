package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// ErrNotFound is returned by Resolve when ref matches no alias, full id,
// or id prefix.
var ErrNotFound = errors.New("task: not found")

// ErrAmbiguous is the errors.Is target for the error returned by Resolve
// when ref prefix-matches more than one task; the concrete error is an
// *AmbiguousError.
var ErrAmbiguous = errors.New("task: ambiguous reference")

// AmbiguousError reports that a reference matched more than one task's id
// prefix.
type AmbiguousError struct {
	Matches []*Task
}

// Error lists every matching task's id and title.
func (e *AmbiguousError) Error() string {
	return fmt.Sprintf("task: ambiguous reference, matches %s", e.Candidates())
}

// Candidates names every task the reference matched, by the full id that
// would have named it unambiguously and the title that identifies it. It is
// how a caller says what to type instead, and the one place that list is
// formatted.
func (e *AmbiguousError) Candidates() string {
	parts := make([]string, len(e.Matches))
	for i, t := range e.Matches {
		title := t.Title
		if t.Unreadable != nil {
			title = t.Unreadable.Text()
		}
		parts[i] = fmt.Sprintf("%s (%s)", t.ID, title)
	}
	return strings.Join(parts, ", ")
}

// Is lets errors.Is(err, ErrAmbiguous) recognise an *AmbiguousError.
func (e *AmbiguousError) Is(target error) bool {
	return target == ErrAmbiguous
}

// Resolve looks up ref as, in order: alias/id, an alias, a full entity id,
// or an unambiguous id prefix. An empty ref never matches.
//
// A ref of the form alias/id, as view prints it, is resolved by its id part
// alone: aliases are reused, so the alias part may by now name another task,
// and the id is what the writer meant. An empty id part matches nothing. Only
// an alias-shaped part (or none) before the slash makes the form: a category
// name such as "ops/db" must stay a miss here, so callers that fall back to
// categories still reach it.
//
// A ref that lands on a stub is refused with an *UnreadableError: Resolve is
// how every write finds its task. Lookup is the read-only variant.
func (b *Board) Resolve(ref string) (*Task, error) {
	t, err := b.Lookup(ref)
	if err != nil {
		return nil, err
	}
	return refuseStub(t)
}

// Lookup is Resolve for a reader: a ref that lands on a stub returns the
// stub instead of refusing it, so view and list can show what is known.
func (b *Board) Lookup(ref string) (*Task, error) {
	if alias, id, ok := strings.Cut(ref, "/"); ok && (alias == "" || IsAlias(alias)) {
		return b.lookupID(id)
	}
	if ref == "" {
		return nil, ErrNotFound
	}

	for _, t := range b.Tasks {
		if t.Alias == ref {
			return t, nil
		}
	}
	return b.lookupID(ref)
}

// lookupID looks up ref as a full entity id or an unambiguous id prefix.
func (b *Board) lookupID(ref string) (*Task, error) {
	if ref == "" {
		return nil, ErrNotFound
	}
	if t, ok := b.Tasks[ref]; ok {
		return t, nil
	}

	ids := make([]string, 0, len(b.Tasks))
	for id := range b.Tasks {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	var matches []*Task
	for _, id := range ids {
		if strings.HasPrefix(id, ref) {
			matches = append(matches, b.Tasks[id])
		}
	}

	switch len(matches) {
	case 0:
		return nil, ErrNotFound
	case 1:
		return matches[0], nil
	default:
		return nil, &AmbiguousError{Matches: matches}
	}
}

// uniqueStartMax is the longest start UniqueStarts reports: the length of an
// id as tasks without an alias are shown.
const uniqueStartMax = 7

// UniqueStarts is, for every task by id, the length of the shortest prefix of
// its id that Lookup resolves to that very task. A task whose first seven
// characters are not enough has no entry. The ids are sorted once for the
// whole board, so a caller that draws many tasks asks once.
func (b *Board) UniqueStarts() map[string]int {
	ids := make([]string, 0, len(b.Tasks))
	holder := make(map[string]string, len(b.Tasks)) // alias to its task
	for id, t := range b.Tasks {
		ids = append(ids, id)
		if t.Alias != "" {
			holder[t.Alias] = id
		}
	}
	sort.Strings(ids)

	starts := make(map[string]int, len(ids))
	for i, id := range ids {
		n := 1
		if i > 0 {
			n = max(n, commonPrefix(ids[i-1], id)+1)
		}
		if i+1 < len(ids) {
			n = max(n, commonPrefix(id, ids[i+1])+1)
		}
		// Lookup tries aliases first, so a prefix that is one names its holder.
		for n <= min(uniqueStartMax, len(id)) {
			if other, ok := holder[id[:n]]; !ok || other == id {
				break
			}
			n++
		}
		if n <= min(uniqueStartMax, len(id)) {
			starts[id] = n
		}
	}
	return starts
}

// commonPrefix is the length of the longest prefix a and b share.
func commonPrefix(a, b string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

// refuseStub returns t, or an *UnreadableError when t is a stub.
func refuseStub(t *Task) (*Task, error) {
	if t.Unreadable != nil {
		return nil, &UnreadableError{Task: t}
	}
	return t, nil
}

// RefError words a failed Resolve or Lookup of ref for the reader: the
// candidates of an ambiguous prefix, or that nothing matched. The model
// reports what went wrong but not what was typed, and a reference failure is
// only actionable when it quotes the reference back. Every front end (the CLI,
// the MCP server) words a refused ref through it, so they read the same.
func RefError(ref string, err error) error {
	var ambiguous *AmbiguousError
	switch {
	case errors.As(err, &ambiguous):
		return fmt.Errorf("%q matches more than one task: %s", ref, ambiguous.Candidates())
	case errors.Is(err, ErrNotFound):
		return fmt.Errorf("no task matching %q", ref)
	default:
		return err
	}
}
