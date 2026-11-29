package app

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/greendwin/tasker/internal/task"
)

// maxDepth is the hierarchy cap: a story, a task beneath it, a subtask
// beneath that, and no deeper. The model tolerates a deeper tree, because a
// tree read from the repository has to be rendered whatever it holds; this is
// where tasker refuses to make one.
const maxDepth = 3

var (
	// ErrEmptyTitle reports a title that is empty or only whitespace.
	ErrEmptyTitle = errors.New("tasker: a task title cannot be empty")
	// ErrMultilineTitle reports a title spanning more than one line. A title
	// is one line by definition: it is the row a task is read as.
	ErrMultilineTitle = errors.New("tasker: a task title must be a single line")
	// ErrUnsafeTitle reports a title carrying something other than printable
	// text — a tab, a control character, an escape sequence. A title is the
	// row a task is read as, and a row is printable text.
	ErrUnsafeTitle = errors.New("tasker: a task title must be printable text")
	// ErrUnsafeDescription reports a description carrying a control character
	// other than the newline and tab it lays itself out with.
	ErrUnsafeDescription = errors.New("tasker: --desc must be printable text")
	// ErrTooDeep reports a creation that would nest past maxDepth.
	ErrTooDeep = errors.New("tasker: tasks nest three levels deep at most (story, task, subtask)")
	// ErrCategoryOnChild reports a category given to something that is not a
	// root story. Categories group stories; a subtask is grouped by its
	// parent.
	ErrCategoryOnChild = errors.New("tasker: only a story can have a category")
	// ErrReservedCategory reports a category inside tasker's own label
	// namespace. A category is written as "t:cat:<slug>", so a slug beginning
	// "t:" would read back as a label tasker reserves for itself.
	ErrReservedCategory = errors.New(`tasker: --cat cannot begin with "t:", which tasker reserves for its own labels`)
	// ErrUnsafeCategory reports a category that is not one line of printable
	// text. A category is a label and a header on screen; a control character
	// in it belongs to neither.
	ErrUnsafeCategory = errors.New("tasker: --cat must be a single line of printable text")
)

// Creation is what one Create did: the task it made, and — when every
// two-character alias was already held — the closed task whose alias the new
// one took over. Both are read off the board as it stands after the write, so
// ReclaimedFrom is the task as it now is, without the alias it lost.
type Creation struct {
	Task          *task.Task
	ReclaimedFrom *task.Task
}

// Create adds a task to the board and returns it.
//
// With parentRef empty the task is a root story, and cat may name the
// category to group it under; with parentRef naming a task, the new task is
// its child and cat is refused — only a story carries a category. The new
// task gets an alias, an order key placing it after its siblings, and the
// parent or category link, all written with it in one commit.
func (a *App) Create(title, parentRef, description, cat string) (*Creation, error) {
	title, err := checkTitle(title)
	if err != nil {
		return nil, err
	}
	description, err = checkDescription(description)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cat) != "" && parentRef != "" {
		// Refused before the category itself is judged: what is wrong with it
		// is where it was given, not what it says.
		return nil, ErrCategoryOnChild
	}
	cat, err = checkCategory(cat)
	if err != nil {
		return nil, err
	}

	if _, err := a.Heal(); err != nil {
		return nil, err
	}

	var parent *task.Task
	if parentRef != "" {
		p, err := a.board.Resolve(parentRef)
		if err != nil {
			return nil, err
		}
		if a.board.Depth(p.ID) >= maxDepth {
			return nil, ErrTooDeep
		}
		parent = p
	}

	// A board with all 7020 aliases held by open tasks has none to give. The
	// task is still made: a task with no alias is addressed by its id prefix,
	// which is what a reclaimed-from task falls back to as well, and refusing
	// to record work because the short names ran out would be the worse
	// answer of the two.
	alias, reclaimed, err := a.board.AllocateAlias(a.rand)
	if err != nil && !errors.Is(err, task.ErrAliasSpaceExhausted) {
		return nil, err
	}

	var labels []string
	if alias != "" {
		labels = append(labels, task.AliasPrefix+alias)
	}
	labels = append(labels, task.OrdPrefix+ordAfter(a.board, parent))
	if parent != nil {
		labels = append(labels, task.ParentPrefix+parent.ID)
	}
	if cat != "" {
		labels = append(labels, task.CatPrefix+cat)
	}

	// The alias is freed before it is claimed, so that a failure between the
	// two writes leaves an alias held by nobody rather than by two tasks.
	if reclaimed != nil {
		if err := a.repo.SetLabels(reclaimed.ID, nil, []string{task.AliasPrefix + alias}); err != nil {
			return nil, err
		}
	}

	id, err := a.repo.Create(title, description, labels)
	if err != nil {
		return nil, releasedAliasError(err, alias, reclaimed)
	}
	if err := a.Reload(); err != nil {
		return nil, err
	}

	created, ok := a.board.Tasks[id]
	if !ok {
		return nil, fmt.Errorf("tasker: the new task %s is not in the repository it was written to", id)
	}

	out := &Creation{Task: created}
	if reclaimed != nil {
		out.ReclaimedFrom = a.board.Tasks[reclaimed.ID]
	}
	return out, nil
}

// releasedAliasError is what a failed creation reports when it had already
// taken the reclaimed alias off its previous holder.
//
// The release is a commit of its own against another entity; the failure that
// follows it cannot be rolled into it, and re-adding the label would be a
// third write that can fail in turn. The order is still the right one — a
// release that is never claimed leaves an alias held by nobody, where the
// reverse order would leave one held by two tasks — so what is left is to say
// so, because the task that lost its alias is one the reader never named.
//
// With nothing reclaimed the error is the creation's own, unchanged.
func releasedAliasError(err error, alias string, from *task.Task) error {
	if from == nil {
		return err
	}
	return fmt.Errorf("%w (alias %s was released from %s and is now unassigned)",
		err, alias, shortID(from.ID))
}

// shortID is how a task is addressed once it has no alias left: the first
// seven characters of its id, which is both what a row prints for it and a
// reference that resolves back to it.
func shortID(id string) string {
	if len(id) > 7 {
		return id[:7]
	}
	return id
}

// checkTitle is title as it will be stored — trimmed of surrounding space — or
// the refusal it earns. A title is the row a task is read as, so it has to be
// one line of printable text with something on it.
//
// Create and Edit share it so that `tasker edit --title` refuses in the same
// words `tasker new` does. The printability check is what keeps the refusal
// tasker's: git-bug refuses such a title too, but only from underneath a
// failed write and in its own vocabulary, which names neither the flag nor
// what to do about it.
func checkTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	switch {
	case title == "":
		return "", ErrEmptyTitle
	case strings.ContainsAny(title, "\n\r"):
		return "", ErrMultilineTitle
	case !safeOneLine(title):
		return "", ErrUnsafeTitle
	}
	return title, nil
}

// checkDescription is description as it will be stored, or the refusal it
// earns. Unlike a title it is written across lines, so the newline and the tab
// it lays itself out with are what it is made of; everything else that cannot
// be printed is refused here rather than by git-bug afterwards.
//
// Create and Edit share it for the reason they share checkTitle.
func checkDescription(description string) (string, error) {
	if !safeMultiline(description) {
		return "", ErrUnsafeDescription
	}
	return description, nil
}

// checkCategory is cat as it will be stored, or the refusal it earns. An empty
// cat is no category at all, which is always allowed: it is how a story is left
// ungrouped, and how SetCategory clears one.
//
// Create and SetCategory share it so that a category is refused in the same
// words wherever it is given.
func checkCategory(cat string) (string, error) {
	cat = strings.TrimSpace(cat)
	switch {
	case cat == "":
		return "", nil
	case task.IsReserved(cat):
		return "", ErrReservedCategory
	case !safeOneLine(cat):
		return "", ErrUnsafeCategory
	}
	return cat, nil
}

// safeOneLine reports whether s is one line of printable text: no newline, no
// control or format character, nothing that could carry an escape sequence
// into a label or onto the screen.
//
// git-bug refuses such a label too, so this check is not what keeps the
// repository clean — it is what lets tasker refuse in its own words, naming
// the flag that was wrong, before a write is attempted.
func safeOneLine(s string) bool {
	for _, r := range s {
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

// safeMultiline is safeOneLine for text written across lines: the line
// endings and the tab it is laid out with are allowed, and nothing else that
// cannot be printed is.
func safeMultiline(s string) bool {
	for _, r := range s {
		switch r {
		case '\n', '\r', '\t':
			continue
		}
		if !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

// ordAfter is the order key for a task appended to parent's children, or to
// the roots when parent is nil: one step past the greatest key its siblings
// hold.
//
// A sibling with no key at all — a task made by plain `git bug` — already
// sorts after every keyed task, and no key can be written that sorts after
// it. Appending after the keyed siblings is the closest a new task gets.
func ordAfter(b *task.Board, parent *task.Task) string {
	siblings := b.Roots
	if parent != nil {
		siblings = b.Children[parent.ID]
	}

	last := ""
	for _, s := range siblings {
		if s.Ord > last {
			last = s.Ord
		}
	}
	return task.KeyAfter(last)
}
