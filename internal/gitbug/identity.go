package gitbug

import (
	"context"
	"errors"
	"fmt"

	"github.com/git-bug/gitconfig"
	"github.com/greendwin/tasker/internal/gitbug/engine/cache"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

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
//  2. git-bug.identity (its last value too) names git-bug's own identity under refs/identities: it
//     is carried onto the board if the board lacks it (see
//     carryConfiguredIdentity) and named in tasker.identity; git-bug.identity
//     is left as git-bug set it.
//  3. git-bug.identity names an identity found only on the board, which tasker
//     0.5 set there: it is named in tasker.identity and git-bug.identity is
//     unset, since it breaks git-bug, unless it holds another value too.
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
	id, _, err := r.identityID(identityKey)
	if err != nil || id == "" {
		return nil, err
	}
	return r.boardIdentity(ctx, id)
}

// identityID is the last value of the git config key, as git config --get
// reads it, and whether it is the only one the key has. It is "" when the key
// is unset or that value is not an id.
func (r *Repo) identityID(key string) (id entity.Id, only bool, err error) {
	cfg, err := r.git.Config().Read()
	if err != nil {
		return "", false, fmt.Errorf("tasker: reading %s: %w", key, err)
	}
	entries := cfg.GetAll(key)
	if len(entries) == 0 {
		return "", false, nil
	}
	last := entries[len(entries)-1].Value
	if entity.Id(last).Validate() != nil {
		return "", false, nil
	}
	for _, e := range entries {
		if e.Value != last {
			return entity.Id(last), false, nil
		}
	}
	return entity.Id(last), true, nil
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
// from refs/identities onto the board when the board lacks it, and whether
// the config is to be unset: it names that identity alone, and only the board
// holds it (path 3 of author). It is nil when the config is unset, is not an
// id, names an identity found nowhere, or one the board cannot keep.
func (r *Repo) gitBugIdentity(ctx context.Context) (*cache.IdentityCache, bool, error) {
	id, only, err := r.identityID(gitBugIdentityKey)
	if err != nil || id == "" {
		return nil, false, err
	}
	head, err := optionalRef(ctx, r.board.objects, r.board.ref.gitDir, "identities", id.String())
	if err != nil {
		return nil, false, err
	}
	onBoard, err := r.boardIdentity(ctx, id)
	if err != nil || onBoard != nil {
		return onBoard, head == "" && only, err
	}
	if head == "" {
		return nil, false, nil
	}
	carried, err := r.carryConfiguredIdentity(ctx, id.String(), head)
	return carried, false, err
}

// carryConfiguredIdentity copies git-bug's identity key, whose head under
// refs/identities is head, onto the board, converted as an import would, and
// returns it. It returns nil, and writes nothing, when the history is signed or
// in another format version, which the board cannot keep. git-bug.identity is
// left as git-bug set it.
func (r *Repo) carryConfiguredIdentity(ctx context.Context, key string, head repository.Hash) (*cache.IdentityCache, error) {
	nodes := map[repository.Hash]repository.Hash{}
	heads := oldHeads{"identities": {key: head}}
	src := repoObjects{objects: r.board.objects, gitDir: r.board.ref.gitDir}
	if other, err := checkFormats(ctx, src, "", heads); err != nil || len(other) > 0 {
		return nil, err
	}
	var signed *SignedError
	if err := convertNodes(ctx, r.board.objects, r.board.ref.gitDir, heads, nodes); errors.As(err, &signed) {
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
			"\n"+
			"To set your account's default identity:\n"+
			"    git config --global user.email \"you@example.com\"", ErrNoIdentity, email)
	}

	name, err := r.cache.GetUserName()
	if err != nil {
		return err
	}
	if name == "" {
		return fmt.Errorf("%w (got '%s') from git config user.name\n"+
			"\n"+
			"To set your account's default identity:\n"+
			"    git config --global user.name \"Your Name\"", ErrNoName, name)
	}
	return nil
}
