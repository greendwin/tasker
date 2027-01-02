// This file keeps a first sync from putting a board beside git-bug tickets
// nobody has imported: whoever imported them later would find a board already
// there without them.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
)

// ErrOldTickets reports a remote that has no board but has git-bug tickets
// this board lacks. The concrete error is an *OldTicketsError.
var ErrOldTickets = errors.New("tasker: the remote has git-bug tickets that are not on this board")

// OldTicketsError says how many of Remote's git-bug tickets this board lacks,
// and how to import them. Nothing was sent.
type OldTicketsError struct {
	Remote  string
	Missing int
}

// The quotes are double because cmd.exe hands single ones to git. It is
// --move because --copy skips tickets that were only fetched.
func (e *OldTicketsError) Error() string {
	have, them := "git-bug tickets that are", "them"
	if e.Missing == 1 {
		have, them = "git-bug ticket that is", "it"
	}
	return fmt.Sprintf(`tasker: %[1]s has %[2]d %[3]s not on this board, so nothing was sent.

To import %[4]s:
    git fetch %[1]s "+refs/bugs/*:refs/remotes/%[1]s/bugs/*" "+refs/identities/*:refs/remotes/%[1]s/identities/*"
    tasker upgrade --move

Then sync again. --move also deletes this clone's git-bug refs, after a backup; %[1]s's are not touched.`,
		e.Remote, e.Missing, have, them)
}

// Is lets errors.Is(err, ErrOldTickets) recognise an *OldTicketsError.
func (e *OldTicketsError) Is(target error) bool { return target == ErrOldTickets }

// checkOldTickets asks a remote without a board for its git-bug tickets, and
// fails with an *OldTicketsError when the board commit local lacks any. An
// imported ticket keeps its id, so ids are all it compares.
func (s *syncer) checkOldTickets(ctx context.Context, local repository.Hash) error {
	out, err := gitNet(ctx, s.objs.gitDir, s.io, "ls-remote", "--refs", "--end-of-options", s.remote,
		"refs/"+bugsNamespace+"/*")
	if err != nil {
		return netFailed(s.remote, err)
	}
	var old []string
	for _, line := range strings.Split(out, "\n") {
		_, name, _ := strings.Cut(strings.TrimRight(line, "\r"), "\t")
		// The pattern also matches the tail of longer names.
		if remote, ns, id, ok := parseOldRef(name); ok && remote == "" && ns == bugsNamespace {
			old = append(old, id)
		}
	}
	if len(old) == 0 {
		return nil
	}
	heads, err := commitHeads(ctx, s.objs.objects, local)
	if err != nil {
		return err
	}
	missing := 0
	for _, id := range old {
		if _, ok := heads[id]; !ok {
			missing++
		}
	}
	if missing > 0 {
		return &OldTicketsError{Remote: s.remote, Missing: missing}
	}
	return nil
}
