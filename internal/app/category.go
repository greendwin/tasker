package app

import (
	"errors"
	"fmt"
	"strings"

	"github.com/greendwin/tasker/internal/task"
)

var (
	// ErrEmptyCategoryName reports a category name with nothing in it.
	ErrEmptyCategoryName = errors.New("tasker: a category name cannot be empty")

	// ErrUnsafeCategoryName reports a name that is not one printable line.
	ErrUnsafeCategoryName = errors.New("tasker: a category name must be a single line of printable text")

	// ErrCategoryAnchorIsMoving is the errors.Is target for an anchor that is
	// also one of the categories being placed after it.
	ErrCategoryAnchorIsMoving = errors.New("tasker: an anchor cannot be one of the categories grouped after it")
)

// DuplicateCategoryError reports a name a live category already has,
// compared case-insensitively.
type DuplicateCategoryError struct {
	Name     string
	Existing *task.Category
}

func (e *DuplicateCategoryError) Error() string {
	return fmt.Sprintf("tasker: a category named %q already exists", e.Existing.Name)
}

// CategoryInUseError reports a removal refused because stories, open or
// closed, are still drawn under the category.
type CategoryInUseError struct {
	Category *task.Category
	Stories  []*task.Task
}

func (e *CategoryInUseError) Error() string {
	noun := "stories"
	if len(e.Stories) == 1 {
		noun = "story"
	}
	return fmt.Sprintf(
		"tasker: category %q still has %d %s (move them first: tasker move <refs> --no-cat or --cat <other>)",
		e.Category.Name, len(e.Stories), noun)
}

// CategoryAnchorIsMovingError is AnchorIsMovingError for categories.
type CategoryAnchorIsMovingError struct {
	Anchor *task.Category
}

func (e *CategoryAnchorIsMovingError) Error() string {
	return fmt.Sprintf(
		"tasker: category %q is the anchor; name a different category to group it after, or use --front",
		e.Anchor.Name)
}

// Is lets errors.Is(err, ErrCategoryAnchorIsMoving) recognise the error.
func (e *CategoryAnchorIsMovingError) Is(target error) bool {
	return target == ErrCategoryAnchorIsMoving
}

// CheckCategoryName is name as it will be stored, or the refusal it earns. A
// caller that must name a category it could not read back uses it for the
// stored name.
func CheckCategoryName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", ErrEmptyCategoryName
	case !safeOneLine(name):
		return "", ErrUnsafeCategoryName
	}
	return name, nil
}

// liveCategoryNamed finds a live category other than except whose name
// equals name, ignoring case.
func (a *App) liveCategoryNamed(name string, except *task.Category) *task.Category {
	for _, c := range a.board.Categories {
		if c != except && strings.EqualFold(c.Name, name) {
			return c
		}
	}
	return nil
}

// NewCategory creates a category, ordered after every existing one. When the
// category landed but the board cannot be read back, it returns a stand-in
// carrying the stored id and name together with an ErrReadBack error.
func (a *App) NewCategory(name string) (*task.Category, error) {
	name, err := CheckCategoryName(name)
	if err != nil {
		return nil, err
	}
	if _, err := a.Heal(); err != nil {
		return nil, err
	}
	if existing := a.liveCategoryNamed(name, nil); existing != nil {
		return nil, &DuplicateCategoryError{Name: name, Existing: existing}
	}

	// The categories are in key order, and Heal left none without a key.
	last := ""
	if n := len(a.board.Categories); n > 0 {
		last = a.board.Categories[n-1].Ord
	}
	id, err := a.repo.Create(name, "", []string{
		task.KindPrefix + task.KindCategory,
		task.OrdPrefix + task.KeyAfter(last),
	})
	if err != nil {
		return nil, err
	}
	if err := a.reloadAfterWrite(); err != nil {
		// The category landed but cannot be read back: a stand-in with the
		// name as stored lets the caller name it.
		return &task.Category{ID: id, Name: name}, err
	}
	return a.board.CategoryByID[id], nil
}

// RenameCategory renames the category ref names. Stories point at the
// category by id, so none of them is touched. changed is false when the name
// is already exactly name.
func (a *App) RenameCategory(ref, name string) (changed bool, err error) {
	name, err = CheckCategoryName(name)
	if err != nil {
		return false, err
	}
	if _, err := a.Heal(); err != nil {
		return false, err
	}
	c, err := a.board.ResolveCategory(ref)
	if err != nil {
		return false, err
	}
	if existing := a.liveCategoryNamed(name, c); existing != nil {
		return false, &DuplicateCategoryError{Name: name, Existing: existing}
	}
	if c.Name == name {
		return false, nil
	}
	if err := a.repo.SetTitle(c.ID, name); err != nil {
		return false, err
	}
	if err := a.reloadAfterWrite(); err != nil {
		return false, err
	}
	return true, nil
}

// RemoveCategory deletes (closes) an empty category.
func (a *App) RemoveCategory(ref string) error {
	if _, err := a.Heal(); err != nil {
		return err
	}
	c, err := a.board.ResolveCategory(ref)
	if err != nil {
		return err
	}
	if stories := a.board.StoriesIn(c.ID); len(stories) > 0 {
		return &CategoryInUseError{Category: c, Stories: stories}
	}
	if err := a.repo.SetClosed(c.ID, true); err != nil {
		return err
	}
	return a.reloadAfterWrite()
}

// OrderCategories groups refs, in the order given, directly after anchorRef.
// It returns the categories it wrote; an order that already holds writes
// nothing and returns nil, nil.
func (a *App) OrderCategories(anchorRef string, refs []string) ([]*task.Category, error) {
	if len(refs) == 0 {
		return nil, ErrNothingToOrder
	}
	if _, err := a.Heal(); err != nil {
		return nil, err
	}
	anchor, err := a.board.ResolveCategory(anchorRef)
	if err != nil {
		return nil, err
	}
	moving, err := a.resolveCategories(refs)
	if err != nil {
		return nil, err
	}
	for _, m := range moving {
		if m.ID == anchor.ID {
			return nil, &CategoryAnchorIsMovingError{Anchor: anchor}
		}
	}
	placements, err := task.PlaceAfter(a.categoryStandIns(), standIn(anchor), standIns(moving))
	if err != nil {
		return nil, err
	}
	return a.writeCategoryOrder(placements)
}

// OrderCategoriesFront places refs, in the order given, before every other
// category.
func (a *App) OrderCategoriesFront(refs []string) ([]*task.Category, error) {
	if len(refs) == 0 {
		return nil, ErrNothingToOrder
	}
	if _, err := a.Heal(); err != nil {
		return nil, err
	}
	moving, err := a.resolveCategories(refs)
	if err != nil {
		return nil, err
	}
	placements, err := task.PlaceFront(a.categoryStandIns(), standIns(moving))
	if err != nil {
		return nil, err
	}
	return a.writeCategoryOrder(placements)
}

// resolveCategories resolves every ref, dropping repeats of one category.
func (a *App) resolveCategories(refs []string) ([]*task.Category, error) {
	out := make([]*task.Category, 0, len(refs))
	seen := make(map[string]bool, len(refs))
	for _, ref := range refs {
		c, err := a.board.ResolveCategory(ref)
		if err != nil {
			return nil, err
		}
		if !seen[c.ID] {
			seen[c.ID] = true
			out = append(out, c)
		}
	}
	return out, nil
}

// A category is placed through task.PlaceAfter and PlaceFront as a stand-in
// *task.Task carrying only its id and order key.
func standIn(c *task.Category) *task.Task { return &task.Task{ID: c.ID, Ord: c.Ord} }

func standIns(cs []*task.Category) []*task.Task {
	out := make([]*task.Task, len(cs))
	for i, c := range cs {
		out[i] = standIn(c)
	}
	return out
}

func (a *App) categoryStandIns() []*task.Task { return standIns(a.board.Categories) }

// writeCategoryOrder swaps each placed category's t:ord: label, one
// operation per category, reloads, and returns the categories it wrote. On an
// error it returns what it wrote before failing too, so a caller can name what
// landed; after a failed reload those are read off the board as it stood
// before the write.
func (a *App) writeCategoryOrder(placements []task.Placement) ([]*task.Category, error) {
	if len(placements) == 0 {
		return nil, nil
	}
	var writeErr error
	var written []string
	for _, p := range placements {
		var remove []string
		if p.Task.Ord != "" {
			remove = []string{task.OrdPrefix + p.Task.Ord}
		}
		if err := a.place(p.Task.ID, func() error {
			return a.repo.SetLabels(p.Task.ID, []string{task.OrdPrefix + p.Ord}, remove)
		}); err != nil {
			writeErr = err
			break
		}
		written = append(written, p.Task.ID)
	}
	// Reload even after a partial write, so the board reflects what landed.
	reloadErr := a.reloadAfterWrite()
	out := make([]*task.Category, 0, len(written))
	for _, id := range written {
		if c := a.board.CategoryByID[id]; c != nil {
			out = append(out, c)
		}
	}
	switch {
	case reloadErr != nil:
		return out, errors.Join(writeErr, reloadErr)
	case writeErr != nil:
		return out, writeErr
	}
	return out, nil
}
