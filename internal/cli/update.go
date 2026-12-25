package cli

import (
	"context"

	"github.com/greendwin/tasker/internal/tui"
	"github.com/greendwin/tasker/internal/update"
)

// newUpdateChecker makes the check for a newer tasker, its setting read in
// dir; a variable so tests can point it at a server of their own.
var newUpdateChecker = func(dir string) update.Checker {
	return update.Checker{Current: buildVersion(), Dir: dir}
}

// updateCheck is a check for a newer tasker that runs beside a sync.
type updateCheck struct {
	cancel context.CancelFunc
	found  chan string
}

func startUpdateCheck(ctx context.Context, dir string) *updateCheck {
	ctx, cancel := context.WithCancel(ctx)
	c := &updateCheck{cancel: cancel, found: make(chan string, 1)}
	checker := newUpdateChecker(dir)
	go func() { c.found <- checker.Check(ctx) }()
	return c
}

// wait returns the newer version, or "". A check takes 2 seconds at most,
// counted from its start.
func (c *updateCheck) wait() string {
	defer c.cancel()
	return <-c.found
}

// drop ends the check: nobody will see what it finds.
func (c *updateCheck) drop() {
	c.cancel()
	<-c.found
}

// howToUpdate is where a newer tasker comes from: a downloaded release, told
// by its link-time stamp, is replaced by another download.
func howToUpdate() string {
	if version != "" {
		return update.Latest
	}
	return goInstall
}

// tuiNewVersion is the newer version known without asking the network.
func tuiNewVersion(dir string) tui.NewVersion {
	v := newUpdateChecker(dir).Known()
	if v == "" {
		return tui.NewVersion{}
	}
	return tui.NewVersion{Version: v, Get: howToUpdate()}
}
