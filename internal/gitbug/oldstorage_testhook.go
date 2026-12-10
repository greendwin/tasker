package gitbug

import (
	"context"
	"fmt"

	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"
)

// AddCommentOnOldStorageForTest adds a comment to task id of the repository
// containing dir through git-bug's own cache over the old storage, whatever
// tasker.storage says, as an old git-bug client would. Tests only.
func AddCommentOnOldStorageForTest(dir, id, text string) error {
	gitDir, err := repository.FindGitDir(dir)
	if err != nil {
		return err
	}
	repo, err := repository.OpenDefault(gitDir, oldNamespace)
	if err != nil {
		return err
	}
	r, err := openCache(repo, gitDir, func(string) repository.ChangeSource { return nil })
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	ctx := context.Background()
	bug, err := r.cache.Bugs().Resolve(ctx, entity.Id(id))
	if err != nil {
		return fmt.Errorf("resolving %s: %w", id, err)
	}
	if _, _, err := bug.AddComment(ctx, text); err != nil {
		return err
	}
	return bug.Commit(ctx)
}
