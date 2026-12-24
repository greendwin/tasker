package gitbug

import (
	"context"
	"errors"
	"testing"

	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
)

// SetDuringMoveForTest makes every board ref move call f while it is held,
// until the test ends.
func SetDuringMoveForTest(t testing.TB, f func()) {
	duringMove = f
	t.Cleanup(func() { duringMove = nil })
}

// SetAfterPartialForTest makes a sync call f once a partial merge has landed,
// until the test ends.
func SetAfterPartialForTest(t testing.TB, f func()) {
	afterPartial = f
	t.Cleanup(func() { afterPartial = nil })
}

// SetBeforeSquashForTest makes End call f just before it writes the squash
// commit, until the test ends.
func SetBeforeSquashForTest(t testing.TB, f func()) {
	beforeSquash = f
	t.Cleanup(func() { beforeSquash = nil })
}

// SetImportStepForTest makes Import call f after each named step ("import",
// "backup"), stopping there on an error, until the test ends.
func SetImportStepForTest(t testing.TB, f func(step string) error) {
	prev := importStep
	importStep = f
	t.Cleanup(func() { importStep = prev })
}

// AuthorForTest is the id of the identity that created task id.
func (r *Repo) AuthorForTest(id string) (string, error) {
	cached, err := r.cache.Bugs().Resolve(context.Background(), entity.Id(id))
	if err != nil {
		return "", err
	}
	return cached.Snapshot().Author.Id().String(), nil
}

// BoardHeadForTest is the head the board holds for ns/key, "" when it has none.
func (r *Repo) BoardHeadForTest(ns, key string) (string, error) {
	h, err := r.board.ResolveRef(context.Background(), ns, key)
	if errors.Is(err, repository.ErrNotFound) {
		return "", nil
	}
	return h.String(), err
}

// ConvertedHeadForTest is the board node that the old commit head of ns/key
// converts to.
func (r *Repo) ConvertedHeadForTest(ns, key, head string) (string, error) {
	nodes := map[repository.Hash]repository.Hash{}
	heads := oldHeads{ns: {key: repository.Hash(head)}}
	if err := convertNodes(context.Background(), r.board.objects, r.board.ref.gitDir, heads, nodes); err != nil {
		return "", err
	}
	return nodes[repository.Hash(head)].String(), nil
}

// IdentityCountForTest is how many identities the board holds.
func (r *Repo) IdentityCountForTest() int {
	return len(r.cache.Identities().AllIds())
}
