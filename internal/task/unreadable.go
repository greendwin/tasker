package task

import (
	"errors"
	"sort"
)

// newerText and damagedText are the stub's one-phrase descriptions; they are
// said here and nowhere else (see Unreadable.Text).
const (
	newerText   = "needs a newer tasker"
	damagedText = "cannot be read"
)

// UnreadableGroup is the CatID and FiledUnder-group key of the virtual group
// holding stories filed under a stub. It cannot collide with a hex id.
const UnreadableGroup = newerText

// Unreadable describes an entity this build cannot read. Newer reports an
// entity written by a newer tasker; false means it is damaged. Reason is the
// load error text, "" when none.
type Unreadable struct {
	ID     string
	Newer  bool
	Reason string
}

// Text is the stub's one-phrase description: "needs a newer tasker" or
// "cannot be read".
func (u *Unreadable) Text() string {
	if u.Newer {
		return newerText
	}
	return damagedText
}

// ErrUnreadable is the errors.Is target for an *UnreadableError.
var ErrUnreadable = errors.New("task: unreadable")

// UnreadableError is the refusal to act on a stub.
type UnreadableError struct{ Task *Task }

// Error says what is wrong with the entity, naming it by its id prefix,
// behind "tasker: " like every error value.
func (e *UnreadableError) Error() string {
	if e.Task.Unreadable == nil {
		return "tasker: " + shortID(e.Task.ID) + " " + newerText
	}
	return "tasker: " + shortID(e.Task.ID) + " " + e.Task.Unreadable.Text()
}

// Is lets errors.Is(err, ErrUnreadable) recognise an *UnreadableError.
func (e *UnreadableError) Is(target error) bool { return target == ErrUnreadable }

func shortID(id string) string {
	if len(id) > 7 {
		return id[:7]
	}
	return id
}

// stubOf is the placeholder task for an unreadable entity: a pending root
// with no title, alias or order key.
func stubOf(u Unreadable) *Task {
	return &Task{ID: u.ID, Status: StatusPending, Unreadable: &u}
}

func (t *Task) isStub() bool { return t.Unreadable != nil }

// CatToWrite is the t:cat: value a write gives a task that joins root story
// t's group: its category id, or for a story filed under a stub the stub's
// id (CatID is then UnreadableGroup, which is no id), so the task joins the
// same stub.
func (t *Task) CatToWrite() string {
	if t.CatID == UnreadableGroup {
		return t.Cat
	}
	return t.CatID
}

// CatToCarry is CatToWrite of root story t for a task leaving its subtree for
// the root: it also names a category this clone has not fetched, which the
// board can only list as none. A deleted category is not carried.
func (b *Board) CatToCarry(t *Task) string {
	if cat := t.CatToWrite(); cat != "" {
		return cat
	}
	if IsIDShaped(t.Cat) && !b.ClosedCategories[t.Cat] {
		return t.Cat
	}
	return ""
}

// Stubs returns the unreadable entities' stub tasks in id order.
func (b *Board) Stubs() []*Task {
	var out []*Task
	for _, t := range b.Tasks {
		if t.isStub() {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// PullChain is Ancestors(id) cut before the first stub: the tasks a pull may
// touch.
func (b *Board) PullChain(id string) []*Task {
	chain := b.Ancestors(id)
	for i, t := range chain {
		if t.isStub() {
			return chain[:i]
		}
	}
	return chain
}

// fillFiledUnder groups readable root stories whose t:cat: names a stub and
// moves them into the virtual group.
func fillFiledUnder(b *Board) {
	for _, t := range b.Roots {
		if t.isStub() || t.Cat == "" {
			continue
		}
		if s, ok := b.Tasks[t.Cat]; ok && s.isStub() {
			if b.FiledUnder == nil {
				b.FiledUnder = make(map[string][]*Task)
			}
			b.FiledUnder[t.Cat] = append(b.FiledUnder[t.Cat], t)
			t.CatID = UnreadableGroup
		}
	}
}
