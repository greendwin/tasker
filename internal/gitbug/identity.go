package gitbug

import (
	"context"
	"errors"
	"fmt"

	gbidentity "github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"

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
// git config git-bug.identity is shared with git-bug, so in a git-bug
// repository it names git-bug's own identity under refs/identities, which the
// board does not have yet: that one identity is carried onto the board,
// converted as an import would, and the config is left as git-bug set it. Only
// when the config is unset, names an identity found nowhere, or names one
// whose history is signed (which the board cannot keep) is a new identity
// created from git config and set in git-bug.identity.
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
	if carried, ok, err := r.carryConfiguredIdentity(ctx); err != nil || ok {
		return carried, err
	}
	created, err := r.cache.Identities().NewFromGitUser(ctx)
	if err != nil {
		return "", fmt.Errorf("tasker: creating identity: %w", err)
	}
	if err := r.cache.SetUserIdentity(ctx, created); err != nil {
		return "", fmt.Errorf("tasker: adopting identity: %w", err)
	}
	return created.Id().String(), nil
}

// carryConfiguredIdentity copies the identity git-bug.identity names from
// refs/identities onto the board and returns its id. It reports false, and
// writes nothing, when the config is unset, there is no such ref, or its
// history is signed.
func (r *Repo) carryConfiguredIdentity(ctx context.Context) (string, bool, error) {
	id, err := gbidentity.GetUserIdentityId(r.git)
	if errors.Is(err, gbidentity.ErrNoIdentitySet) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("tasker: reading git-bug.identity: %w", err)
	}
	key := id.String()
	head, err := optionalRef(ctx, r.board.objects, "identities", key)
	if err != nil || head == "" {
		return "", false, err
	}
	nodes := map[repository.Hash]repository.Hash{}
	heads := oldHeads{"identities": {key: head}}
	var signed *SignedError
	if err := convertNodes(ctx, r.board.objects, r.board.ref.gitDir, heads, nodes); errors.As(err, &signed) {
		return "", false, nil
	} else if err != nil {
		return "", false, err
	}
	if err := r.board.UpdateRef(ctx, "identities", key, "", nodes[head]); err != nil {
		return "", false, fmt.Errorf("tasker: carrying identity %s onto the board: %w", key, err)
	}
	carried, err := r.cache.GetUserIdentity(ctx)
	if err != nil {
		return "", false, fmt.Errorf("tasker: adopting identity %s: %w", key, err)
	}
	return carried.Id().String(), true, nil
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
