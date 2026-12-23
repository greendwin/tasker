package gitbug

import (
	"context"
	"errors"
	"fmt"

	"github.com/git-bug/git-bug/cache"
	gbidentity "github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
	"github.com/git-bug/gitconfig"

	"github.com/greendwin/tasker/internal/interrupt"
)

// ErrNoIdentity reports that git config holds no usable user.email, so tasker
// cannot tell who is acting.
var ErrNoIdentity = errors.New("tasker: unable to auto-detect email address")

// ErrNoName reports that git config holds no usable user.name. git-bug needs
// both halves of the identity, so a name alone being missing is just as fatal
// as a missing email.
var ErrNoName = errors.New("tasker: unable to auto-detect name")

// identityKey is the git config key naming the identity tasker acts as. It
// is tasker's own: git-bug.identity is git-bug's, and a value there that only
// the board holds breaks git-bug.
const identityKey = "tasker.identity"

// gitBugIdentityKey is git-bug's own key for the identity it acts as.
const gitBugIdentityKey = "git-bug.identity"

// Identity returns the id of the identity tasker acts as, the author of every
// write; see author.
func (r *Repo) Identity() (string, error) {
	author, err := r.author()
	if err != nil {
		return "", err
	}
	return author.Id().String(), nil
}

// author is the identity every write is authored by, resolved once per Repo
// and reused afterwards, so no command ever has to ask the user about
// identity. tasker keeps its id in git config tasker.identity and resolves it
// itself, never through the cache's user identity, which git-bug keeps in
// git-bug.identity. In order:
//
//  1. tasker.identity (its last value, as git config --get reads it) names an
//     identity on the board: that one. A value the board lacks is as if unset.
//  2. git-bug.identity names git-bug's own identity under refs/identities: it
//     is carried onto the board if the board lacks it (see
//     carryConfiguredIdentity) and named in tasker.identity; git-bug.identity
//     is left as git-bug set it.
//  3. git-bug.identity names an identity found only on the board, which tasker
//     0.5 set there: it is named in tasker.identity and git-bug.identity is
//     unset, since it breaks git-bug.
//  4. Otherwise a new identity is created from git config user.name and
//     user.email and named in tasker.identity alone.
func (r *Repo) author() (*cache.IdentityCache, error) {
	r.authorMu.Lock()
	defer r.authorMu.Unlock()
	if r.self != nil {
		return r.self, nil
	}
	ctx := context.Background()

	configured, err := r.configuredIdentity(ctx)
	if err != nil || configured != nil {
		r.self = configured
		return configured, err
	}

	// Ctrl+C is held while the identity is written and adopted.
	defer interrupt.Hold()()
	self, gitBugOnly, err := r.gitBugIdentity(ctx)
	if err != nil {
		return nil, err
	}
	if self == nil {
		if err := r.requireGitUser(); err != nil {
			return nil, err
		}
		if self, err = r.cache.Identities().NewFromGitUser(ctx); err != nil {
			return nil, fmt.Errorf("tasker: creating identity: %w", err)
		}
	}
	err = r.git.Config().Update(func(f *gitconfig.File) error {
		if err := f.ReplaceAll(identityKey, self.Id().String()); err != nil {
			return err
		}
		if gitBugOnly {
			_, err := f.UnsetAll(gitBugIdentityKey)
			return err
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("tasker: setting %s: %w", identityKey, err)
	}
	r.self = self
	return self, nil
}

// configuredIdentity is the board identity the last value of tasker.identity
// names, nil when it is unset, not an id, or names an identity the board does
// not hold (the board deleted, or the config copied from another clone).
func (r *Repo) configuredIdentity(ctx context.Context) (*cache.IdentityCache, error) {
	cfg, err := r.git.Config().Read()
	if err != nil {
		return nil, fmt.Errorf("tasker: reading %s: %w", identityKey, err)
	}
	entries := cfg.GetAll(identityKey)
	if len(entries) == 0 {
		return nil, nil
	}
	id := entity.Id(entries[len(entries)-1].Value)
	if id.Validate() != nil {
		return nil, nil
	}
	return r.boardIdentity(ctx, id)
}

// boardIdentity is the identity id on the board, nil when the board lacks it.
func (r *Repo) boardIdentity(ctx context.Context, id entity.Id) (*cache.IdentityCache, error) {
	found, err := r.cache.Identities().Resolve(ctx, id)
	if entity.IsErrNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("tasker: reading identity %s: %w", id, err)
	}
	return found, nil
}

// gitBugIdentity is the board identity git-bug.identity names, carrying it
// from refs/identities onto the board when the board lacks it, and whether it
// is found only on the board (path 3 of author). It is nil when the config is
// unset, names an identity found nowhere, or one whose history is signed.
func (r *Repo) gitBugIdentity(ctx context.Context) (*cache.IdentityCache, bool, error) {
	id, err := gbidentity.GetUserIdentityId(r.git)
	if errors.Is(err, gbidentity.ErrNoIdentitySet) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("tasker: reading %s: %w", gitBugIdentityKey, err)
	}
	head, err := optionalRef(ctx, r.board.objects.GoGitRepo, "identities", id.String())
	if err != nil {
		return nil, false, err
	}
	onBoard, err := r.boardIdentity(ctx, id)
	if err != nil || onBoard != nil {
		return onBoard, head == "", err
	}
	if head == "" {
		return nil, false, nil
	}
	carried, err := r.carryConfiguredIdentity(ctx, id.String(), head)
	return carried, false, err
}

// carryConfiguredIdentity copies git-bug's identity key, whose head under
// refs/identities is head, onto the board, converted as an import would, and
// returns it. It returns nil, and writes nothing, when the history is signed,
// which the board cannot keep. git-bug.identity is left as git-bug set it.
func (r *Repo) carryConfiguredIdentity(ctx context.Context, key string, head repository.Hash) (*cache.IdentityCache, error) {
	nodes := map[repository.Hash]repository.Hash{}
	heads := oldHeads{"identities": {key: head}}
	var signed *SignedError
	if err := convertNodes(ctx, r.board.objects.GoGitRepo, r.board.ref.gitDir, heads, nodes); errors.As(err, &signed) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if err := r.board.UpdateRef(ctx, "identities", key, "", nodes[head]); err != nil {
		return nil, fmt.Errorf("tasker: carrying identity %s onto the board: %w", key, err)
	}
	carried, err := r.cache.Identities().Resolve(ctx, entity.Id(key))
	if err != nil {
		return nil, fmt.Errorf("tasker: adopting identity %s: %w", key, err)
	}
	return carried, nil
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
