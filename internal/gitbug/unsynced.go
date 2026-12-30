// This file says what this board has that the remote was not sent.
package gitbug

import (
	"context"
	"fmt"
)

// UnsyncedResult is what this board has that Remote's lacks, as far as the
// last sync saw: IDs are the tasks and categories, sorted. Never is whether
// this clone has not seen a board on Remote yet; IDs is then everything.
type UnsyncedResult struct {
	Remote string
	IDs    []string
	Never  bool
}

// Unsynced compares the board with what a sync last saw on remote, chosen as
// Sync does. It does not use the network.
func Unsynced(dir, remote string) (res UnsyncedResult, err error) {
	objs, err := openObjects(dir, boardNamespace)
	if err != nil {
		return UnsyncedResult{}, err
	}
	defer func() {
		if cerr := objs.repo.Close(); cerr != nil && err == nil {
			res, err = UnsyncedResult{}, fmt.Errorf("tasker: closing %s: %w", objs.gitDir, cerr)
		}
	}()
	cfg, err := loadConfig(objs.dir)
	if err != nil {
		return UnsyncedResult{}, err
	}
	if remote, err = chooseRemote(cfg, remote); err != nil {
		return UnsyncedResult{}, err
	}
	ctx := context.Background()
	local, err := optionalRef(ctx, objs.objects, objs.gitDir, boardRefNamespace, boardRefKey)
	if err != nil {
		return UnsyncedResult{}, err
	}
	tracking, err := optionalRef(ctx, objs.objects, objs.gitDir, trackingNS(remote), boardRefKey)
	if err != nil {
		return UnsyncedResult{}, err
	}
	ids, err := changedHeads(ctx, objs.objects, local, tracking)
	if err != nil {
		return UnsyncedResult{}, err
	}
	return UnsyncedResult{Remote: remote, IDs: ids, Never: tracking == ""}, nil
}
