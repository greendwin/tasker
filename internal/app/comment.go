package app

import (
	"errors"

	"github.com/greendwin/tasker/internal/editor"
)

// ErrEmptyComment reports a comment with nothing in it.
var ErrEmptyComment = errors.New("tasker: empty comment, nothing written")

// AddComment appends a comment to a task. The body is cleaned the way an
// edited text is (trailing whitespace trimmed, line endings normalised); one
// left empty is refused before anything is written. The board is reloaded
// before AddComment returns.
func (a *App) AddComment(ref, body string) error {
	body = editor.Clean(body)
	if body == "" {
		return ErrEmptyComment
	}
	if _, err := a.Heal(); err != nil {
		return err
	}
	t, err := a.board.Resolve(ref)
	if err != nil {
		return err
	}
	if err := a.repo.AddComment(t.ID, body); err != nil {
		return err
	}
	return a.reloadAfterWrite()
}
