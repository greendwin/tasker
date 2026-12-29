package app

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/greendwin/tasker/internal/task"
)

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
	// ErrCategoryOnChild reports a category given to something that is not a
	// root story. Categories group stories; a subtask is grouped by its
	// parent.
	ErrCategoryOnChild = errors.New("tasker: only a story can have a category")
	// ErrCategoryTwice reports a category named both as the parent and with
	// --cat: one of them would be ignored, so neither is guessed at.
	ErrCategoryTwice = errors.New("tasker: give the category once: as the parent or with --cat")
)

// Creation is what one Create did: the task it made, and — when every
// two-character alias was already held — the closed task whose alias the new
// one took over. Both are read off the board as it stands after the write, so
// ReclaimedFrom is the task as it now is, without the alias it lost. When the
// board cannot be read back it is the pre-write copy with the alias cleared.
type Creation struct {
	Task          *task.Task
	ReclaimedFrom *task.Task
	// Pulled is the ancestors the new task pulled back, nearest first: an
	// ancestor ahead of open work drops to in-progress, or to in-review under
	// a task made in review.
	Pulled []*task.Task
}

// Create adds a task to the board and returns it.
//
// With parentRef empty the task is a root story, and cat may name the
// category to group it under; with parentRef naming a task, the new task is
// its child and cat is refused — only a story carries a category. A parentRef
// that names no task but names a category makes a root story there; naming
// the category both ways is ErrCategoryTwice.
//
// The new task gets an alias, an order key placing it after its siblings, and
// the parent or category link, all written with it in one commit. A parent
// ahead of the new open task, and the chain above it, drop back to in-progress
// as their own writes, made before the task is, and returned as
// Creation.Pulled. If the pull-back or the creation after it fails, the
// ancestors that landed stay pulled back, which is a valid board, and are
// returned with the error in a Creation whose Task is nil; with none landed
// the Creation is nil. A task that landed but cannot be read back, or is
// missing from the board read back, is returned as written with an
// ErrReadBack error.
func (a *App) Create(title, parentRef, description, cat string) (*Creation, error) {
	title, err := checkTitle(title)
	if err != nil {
		return nil, err
	}
	description, err = checkDescription(description)
	if err != nil {
		return nil, err
	}
	if _, err := a.Heal(); err != nil {
		return nil, err
	}

	cat = strings.TrimSpace(cat)
	var parent *task.Task
	var catID string
	if parentRef != "" {
		p, c, err := a.resolveDestination(parentRef)
		if err != nil {
			return nil, err
		}
		switch {
		case p != nil && cat != "":
			// Refused for where the category was given, not for what it says.
			return nil, ErrCategoryOnChild
		case c != nil && cat != "":
			return nil, ErrCategoryTwice
		case c != nil:
			catID = c.ID
		default:
			parent = p
		}
	}
	if cat != "" {
		c, err := a.board.ResolveCategory(cat)
		if err != nil {
			return nil, err
		}
		catID = c.ID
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
	ord := ordAfter(a.board, parent)
	labels = append(labels, task.OrdPrefix+ord)
	if parent != nil {
		labels = append(labels, task.ParentPrefix+parent.ID)
	}
	if catID != "" {
		labels = append(labels, task.CatPrefix+catID)
	}

	// New open work beneath a task that is ahead of it pulls that task, and
	// the chain above it, back, exactly as moving open work there would. The
	// task does not exist yet, so the walk is made for a pending one; the
	// pull-back goes first so that no state has the new task beneath a parent
	// that is ahead of it. If creation then fails, the parent stays pulled
	// back, which is a valid board.
	var pulled []*task.Task
	// failed is a failure after the pull-back: the ancestors that landed are
	// still reported, in a Creation with no Task, so the caller can show them.
	failed := func(err error) (*Creation, error) {
		if len(pulled) == 0 {
			return nil, err
		}
		return &Creation{Pulled: pulled}, err
	}
	if parent != nil {
		var perr error
		if pulled, perr = a.pullBackUnder(parent.ID, []*task.Task{{Status: task.StatusPending}}); perr != nil {
			return failed(perr)
		}
	}

	// The alias is freed before it is claimed, so that a failure between the
	// two writes leaves an alias held by nobody rather than by two tasks.
	if reclaimed != nil {
		if err := a.repo.SetLabels(reclaimed.ID, nil, []string{task.AliasPrefix + alias}); err != nil {
			return failed(err)
		}
	}

	var id string
	err = a.place("", func() error {
		var cerr error
		id, cerr = a.repo.Create(title, description, labels)
		return cerr
	})
	if err != nil {
		return failed(releasedAliasError(err, alias, reclaimed))
	}
	// asWritten reports the task as it was written, without the alias's
	// previous holder, when the board read back cannot say how it reads.
	asWritten := func(err error) (*Creation, error) {
		out := &Creation{Task: &task.Task{
			ID: id, Alias: alias, Title: title, Description: description,
			ParentID: parentID(parent), Ord: ord, Cat: catID, CatID: catID, Status: task.StatusPending,
		}, Pulled: pulled}
		if reclaimed != nil {
			// The alias was taken all the same: the pre-write copy of its
			// holder, without the alias it lost, is all there is to name.
			from := *reclaimed
			from.Alias = ""
			out.ReclaimedFrom = &from
		}
		return out, err
	}
	if err := a.reloadAfterWrite(); err != nil {
		return asWritten(err)
	}

	created, ok := a.board.Tasks[id]
	if !ok {
		// The write landed all the same: a failed read-back, so that the
		// caller reports the task rather than writing it again.
		return asWritten(fmt.Errorf("%w: the new task %s is not in the repository it was written to",
			ErrReadBack, shortID(id)))
	}

	out := &Creation{Task: created, Pulled: a.reread(pulled)}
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

// safeOneLine reports whether s is one line of printable text: no newline, no
// control or format character, nothing that could carry an escape sequence
// into a label or onto the screen.
//
// git-bug refuses such a label too, so this check is not what keeps the
// repository clean — it is what lets tasker refuse in its own words, naming
// the flag that was wrong, before a write is attempted.
//
// Private-use code points are accepted although unicode.IsPrint is not: git-bug
// accepts them, terminal glyph fonts (Nerd Font, powerline) draw their icons
// there, so pasted shell prompts carry them, and they cannot carry a control
// sequence. So are the joiners inside emoji and words (see task.Unjoined).
func safeOneLine(s string) bool {
	for _, r := range task.Unjoined(s) {
		if !unicode.IsPrint(r) && !unicode.Is(unicode.Co, r) {
			return false
		}
	}
	return true
}

// safeMultiline is safeOneLine for text written across lines: the line
// endings and the tab it is laid out with are allowed, and nothing else that
// cannot be printed is, private-use glyphs and joiners excepted as they are there.
func safeMultiline(s string) bool {
	for _, r := range task.Unjoined(s) {
		switch r {
		case '\n', '\r', '\t':
			continue
		}
		if !unicode.IsPrint(r) && !unicode.Is(unicode.Co, r) {
			return false
		}
	}
	return true
}

// ordAfter is the order key for a task appended to parent's children, or to
// the roots when parent is nil: one step past the greatest key its siblings
// hold.
//
// A sibling stored without a key has one here all the same: NewBoard gives it
// the last place, and Create writes that key before the new task's. Only the
// stub of an unreadable task, a root shown in a group of its own, stays without.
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

// parentID is the id of parent, "" for a root.
func parentID(parent *task.Task) string {
	if parent == nil {
		return ""
	}
	return parent.ID
}
