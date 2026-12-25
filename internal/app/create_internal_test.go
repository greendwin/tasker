package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

// Creating a task that reclaims an alias takes it off its old holder first, so
// that a failure between the two writes leaves the alias held by nobody rather
// than by two tasks. The failure is still a task the reader never named losing
// its alias, so the error has to say so: everywhere else on this branch a
// failed command leaves the repository as it was, and here it does not.
//
// This is a white-box test because the write it is about cannot be made to
// fail from outside: nothing between app and git-bug can be told to refuse,
// and a seam for that is a design change this wave does not make.
func TestReleasedAliasErrorNamesWhatTheFailureLeftBehind(t *testing.T) {
	t.Parallel()

	cause := errors.New("tasker: creating task: disk on fire")
	from := &task.Task{ID: "3d7dddd0000000000000000000000000000000ad"}

	err := releasedAliasError(cause, "a1", from)

	if !errors.Is(err, cause) {
		t.Errorf("errors.Is(err, cause) = false, want the creation failure still readable")
	}
	for _, want := range []string{cause.Error(), "a1", "3d7dddd", "now unassigned"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %q, want it to carry %q", err, want)
		}
	}
	// The full id is never printed where a ref belongs: the reader is being
	// told how to address the task from now on.
	if strings.Contains(err.Error(), from.ID) {
		t.Errorf("err = %q, want the id prefix rather than the whole id", err)
	}
}

// A creation that reclaimed nothing released nothing, so its failure reads
// exactly as it did: an aside about an alias would name a task that never lost
// one.
func TestReleasedAliasErrorLeavesAPlainFailureAlone(t *testing.T) {
	t.Parallel()

	cause := errors.New("tasker: creating task: disk on fire")

	if err := releasedAliasError(cause, "a1", nil); err != cause {
		t.Errorf("err = %v, want the creation failure unchanged", err)
	}
}

// A joined emoji is text like any other; a joiner anywhere else is refused.
func TestTextTakesJoinersOnlyInPlace(t *testing.T) {
	t.Parallel()
	const joined, stray = "Ship \U0001F469\u200d\U0001F4BB mode", "Ship\u200d it"
	if got, err := checkTitle(joined); err != nil || got != joined {
		t.Errorf("title = %q, %v", got, err)
	}
	if got, err := checkDescription(joined + "\n"); err != nil || got != joined+"\n" {
		t.Errorf("description = %q, %v", got, err)
	}
	if _, err := checkTitle(stray); !errors.Is(err, ErrUnsafeTitle) {
		t.Errorf("stray joiner in a title: %v", err)
	}
	if _, err := checkDescription(stray); !errors.Is(err, ErrUnsafeDescription) {
		t.Errorf("stray joiner in a description: %v", err)
	}
}
