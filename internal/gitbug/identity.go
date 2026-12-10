package gitbug

import (
	"context"
	"errors"
	"fmt"

	gbidentity "github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"

	"github.com/greendwin/tasker/internal/interrupt"
)

// ErrNoIdentity reports that git config holds no usable user.email, so tasker
// cannot tell who is acting.
var ErrNoIdentity = errors.New("tasker: unable to auto-detect email address")

// ErrNoName reports that git config holds no usable user.name. git-bug needs
// both halves of the identity, so a name alone being missing is just as fatal
// as a missing email.
var ErrNoName = errors.New("tasker: unable to auto-detect name")

// Identity returns the id of the identity tasker acts as, creating it from git
// config the first time and reusing it afterwards. Every write goes through
// here, so no command ever has to ask the user about identity.
//
// git config git-bug.identity is shared by both storages, so after
// tasker.storage changes it can name an identity the current storage does not
// have; that is treated like no identity at all, and the new one replaces it.
func (r *Repo) Identity() (string, error) {
	ctx := context.Background()

	cached, err := r.cache.GetUserIdentity(ctx)
	if err == nil {
		return cached.Id().String(), nil
	}
	if !errors.Is(err, gbidentity.ErrNoIdentitySet) && !entity.IsErrNotFound(err) {
		return "", err
	}

	if err := r.requireGitUser(); err != nil {
		return "", err
	}

	// Ctrl+C is held while the identity is written and adopted.
	defer interrupt.Hold()()
	created, err := r.cache.Identities().NewFromGitUser(ctx)
	if err != nil {
		return "", fmt.Errorf("tasker: creating identity: %w", err)
	}
	if err := r.cache.SetUserIdentity(ctx, created); err != nil {
		return "", fmt.Errorf("tasker: adopting identity: %w", err)
	}
	return created.Id().String(), nil
}

// requireGitUser checks that git config can answer who the user is, so that a
// missing name or email produces advice rather than a git-bug internal error.
func (r *Repo) requireGitUser() error {
	email, err := r.cache.GetUserEmail()
	if err != nil {
		return err
	}
	if email == "" {
		return fmt.Errorf("%w (got '%s') from git config user.email\n"+
			"Run\n"+
			"\n"+
			"  git config --global user.email \"you@example.com\"\n"+
			"\n"+
			"to set your account's default identity.", ErrNoIdentity, email)
	}

	name, err := r.cache.GetUserName()
	if err != nil {
		return err
	}
	if name == "" {
		return fmt.Errorf("%w (got '%s') from git config user.name\n"+
			"Run\n"+
			"\n"+
			"  git config --global user.name \"Your Name\"\n"+
			"\n"+
			"to set your account's default identity.", ErrNoName, name)
	}
	return nil
}
