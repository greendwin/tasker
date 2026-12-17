// This file is tasker sync: rounds of fetch, relate and then a fast-forward
// or a push of the board against one remote, refusing diverged boards.
package gitbug

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/git-bug/git-bug/repository"

	"github.com/greendwin/tasker/internal/interrupt"
)

// maxSyncRounds bounds the rounds a sync takes while the boards keep moving.
const maxSyncRounds = 3

// zeroHash is the old value update-ref takes for a ref that must not exist.
const zeroHash = "0000000000000000000000000000000000000000"

// SyncOptions are a sync's choices: the remote ("" picks one as chooseRemote
// does) and git's standard input and error, for prompts and messages.
type SyncOptions struct {
	Remote string
	Stdin  io.Reader
	Stderr io.Writer
	// Context, when done, stops the sync: a running network git command is
	// killed and the sync returns ErrSyncInterrupted. nil never stops it.
	Context context.Context
}

// SyncDirection is which way a sync moved the board.
type SyncDirection int

const (
	SyncUpToDate SyncDirection = iota // both boards were the same
	SyncReceived                      // the local board fast-forwarded
	SyncSent                          // the board was pushed
)

// SyncResult is what a sync did: with which remote, which way, and the tasks
// whose head differs between the old and the new tip, sorted.
type SyncResult struct {
	Remote    string
	Direction SyncDirection
	Changed   []string
	// Warnings are problems that did not stop the sync, without a "tasker:"
	// prefix.
	Warnings []string
}

var (
	ErrDiverged         = errors.New("tasker: the boards diverged")
	ErrRemoteNeedsNewer = errors.New("tasker: the remote's board needs a newer tasker")
	ErrSyncKeptChanging = errors.New("tasker: the board kept changing during sync")
	ErrSyncInterrupted  = errors.New("tasker: interrupted")
)

// DivergedError names the tasks each side of diverged boards changed.
type DivergedError struct {
	Remote               string
	HereOnly, RemoteOnly []string
}

func (e *DivergedError) Error() string {
	return fmt.Sprintf("tasker: this board and %s's have both changed since they last matched", e.Remote)
}

// Is lets errors.Is(err, ErrDiverged) recognise a *DivergedError.
func (e *DivergedError) Is(target error) bool { return target == ErrDiverged }

// PartialSyncError is a sync that failed after git accepted its push: Sent
// says what went out, and Err why the sync stopped.
type PartialSyncError struct {
	Sent SyncResult
	Err  error
}

func (e *PartialSyncError) Error() string { return e.Err.Error() }
func (e *PartialSyncError) Unwrap() error { return e.Err }

type remoteNeedsNewerError struct{ remote string }

func (e *remoteNeedsNewerError) Error() string {
	return fmt.Sprintf("tasker: %s's board needs a newer tasker; upgrade tasker and sync again", e.remote)
}

func (e *remoteNeedsNewerError) Is(target error) bool { return target == ErrRemoteNeedsNewer }

type syncKeptChangingError struct{ remote string }

func (e *syncKeptChangingError) Error() string {
	return fmt.Sprintf("tasker: the board kept changing on %s or here during sync; run tasker sync again", e.remote)
}

func (e *syncKeptChangingError) Is(target error) bool { return target == ErrSyncKeptChanging }

// duringSyncRound, when set, is called with the round's number after the
// fetch and the tracking update, before the move or push. Tests only.
var duringSyncRound func(round int)

// Sync brings the board and remote's into line: it pushes when the remote's
// is behind, fast-forwards when this one is, and refuses diverged boards.
func Sync(dir string, o SyncOptions) (res SyncResult, err error) {
	objs, err := openObjects(dir, boardNamespace)
	if err != nil {
		return SyncResult{}, err
	}
	defer func() {
		if cerr := objs.repo.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("tasker: closing %s: %w", objs.gitDir, cerr)
		}
	}()
	cfg, err := loadConfig(objs.dir)
	if err != nil {
		return SyncResult{}, err
	}
	remote, err := chooseRemote(cfg, o.Remote)
	if err != nil {
		return SyncResult{}, err
	}
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return SyncResult{}, fmt.Errorf("tasker: choosing scratch refs: %w", err)
	}
	s := &syncer{objs: objs, remote: remote, io: netIO{Stdin: o.Stdin, Stderr: o.Stderr},
		scratch: "tasker/sync/" + hex.EncodeToString(nonce[:])}
	ctx := o.Context
	if ctx == nil {
		ctx = context.Background()
	}
	res, err = s.rounds(ctx)
	var p *PartialSyncError
	if err != nil && s.sent != nil && !errors.As(err, &p) {
		// Whatever stopped the sync, git accepted an earlier push of it.
		err = &PartialSyncError{Sent: s.sentResult(), Err: err}
	}
	return res, err
}

// rounds runs the sync's rounds until one finishes, fails or the context
// stops them.
func (s *syncer) rounds(ctx context.Context) (SyncResult, error) {
	for round := 1; round <= maxSyncRounds; round++ {
		if ctx.Err() != nil {
			return SyncResult{}, ErrSyncInterrupted
		}
		res, done, err := s.round(ctx, round)
		if err != nil && ctx.Err() != nil {
			return SyncResult{}, ErrSyncInterrupted
		}
		if err != nil || done {
			return res, err
		}
	}
	return SyncResult{}, &syncKeptChangingError{remote: s.remote}
}

// syncer is one sync against one remote.
type syncer struct {
	objs   repoObjects
	remote string
	io     netIO
	// scratch is this sync's own scratch namespace, without the refs/ prefix.
	scratch string
	// sent is the tasks a push of this sync moved; nil until git accepts one.
	sent []string
}

// sentResult is the result of a sync whose pushes moved s.sent.
func (s *syncer) sentResult() SyncResult {
	return SyncResult{Remote: s.remote, Direction: SyncSent, Changed: s.sent}
}

func (s *syncer) scratchPrefix() string { return "refs/" + s.scratch + "/" }
func (s *syncer) trackingNS() string    { return boardRefNamespace + "/remotes/" + s.remote }
func (s *syncer) trackingName() string  { return "refs/" + s.trackingNS() + "/" + boardRefKey }

// round runs one round; done is false when the boards moved under it and
// another round should start.
func (s *syncer) round(ctx context.Context, round int) (res SyncResult, done bool, err error) {
	if err := s.clearScratch(); err != nil {
		return SyncResult{}, false, err
	}
	defer func() {
		cerr := s.clearScratch()
		switch {
		case cerr == nil || err != nil:
		case done:
			// The sync landed; a leftover scratch ref costs only space.
			res.Warnings = append(res.Warnings,
				"could not remove scratch refs: "+strings.TrimPrefix(cerr.Error(), "tasker: "))
		default:
			res, done, err = SyncResult{}, false, cerr
		}
	}()
	tracking, err := optionalRef(ctx, s.objs.objects, s.trackingNS(), boardRefKey)
	if err != nil {
		return SyncResult{}, false, err
	}
	scratchNS := s.scratch
	if _, err := gitNet(ctx, s.objs.gitDir, s.io, "fetch", "--quiet", "--no-write-fetch-head", "--no-tags",
		"--no-recurse-submodules", "--refmap=", "--end-of-options", s.remote,
		"+"+boardRefName+"*:refs/"+scratchNS+"/"+boardRefKey+"*"); err != nil {
		return SyncResult{}, false, netFailed(s.remote, err)
	}
	remoteTip, err := optionalRef(ctx, s.objs.objects, scratchNS, boardRefKey)
	if err != nil {
		return SyncResult{}, false, err
	}
	if remoteTip != "" {
		ok, err := s.setTracking(remoteTip, tracking)
		if err != nil || !ok {
			return SyncResult{}, false, err
		}
		tracking = remoteTip
	}
	local, err := optionalRef(ctx, s.objs.objects, boardRefNamespace, boardRefKey)
	if err != nil {
		return SyncResult{}, false, err
	}
	if duringSyncRound != nil {
		duringSyncRound(round)
	}
	rel, err := relate(s.objs.gitDir, local, remoteTip)
	if err != nil {
		return SyncResult{}, false, err
	}
	switch rel {
	case relEqual:
		if s.sent != nil {
			return s.sentResult(), true, nil
		}
		return SyncResult{Remote: s.remote, Direction: SyncUpToDate, Changed: []string{}}, true, nil
	case relBehind:
		return s.fastForward(ctx, scratchNS, local, remoteTip)
	case relAhead:
		return s.push(ctx, local, remoteTip, tracking)
	}
	hereOnly, remoteOnly, err := divergedSides(ctx, s.objs.objects, s.objs.gitDir, local, remoteTip)
	if err != nil {
		return SyncResult{}, false, err
	}
	return SyncResult{}, false, &DivergedError{Remote: s.remote, HereOnly: hereOnly, RemoteOnly: remoteOnly}
}

// fastForward moves the board from local to the fetched remoteTip, refusing a
// board this build could not open.
func (s *syncer) fastForward(ctx context.Context, scratchNS string, local, remoteTip repository.Hash) (SyncResult, bool, error) {
	scratch := newBoardStorage(s.objs.objects, openBoardRefAt(s.objs.objects, s.objs.gitDir, s.objs.dir, scratchNS, boardRefKey))
	if _, err := scratch.ListRefs(ctx, "identities"); err != nil {
		return SyncResult{}, false, fmt.Errorf("tasker: listing the identities of %s's board: %w", s.remote, err)
	}
	if len(scratch.hidden("identities")) > 0 {
		return SyncResult{}, false, &remoteNeedsNewerError{remote: s.remote}
	}
	changed, err := changedHeads(ctx, s.objs.objects, remoteTip, local)
	if err != nil {
		return SyncResult{}, false, err
	}
	err = openBoardRef(s.objs.objects, s.objs.gitDir, s.objs.dir).move(ctx, local, remoteTip)
	if errors.Is(err, repository.ErrRefChanged) {
		return SyncResult{}, false, nil
	}
	if err != nil {
		return SyncResult{}, false, fmt.Errorf("tasker: moving %s: %w", boardRefName, err)
	}
	return SyncResult{Remote: s.remote, Direction: SyncReceived, Changed: changed}, true, nil
}

// push sends local to the remote, whose board is remoteTip, and then sets the
// tracking ref from tracking to local.
func (s *syncer) push(ctx context.Context, local, remoteTip, tracking repository.Hash) (SyncResult, bool, error) {
	changed, err := changedHeads(ctx, s.objs.objects, local, remoteTip)
	if err != nil {
		return SyncResult{}, false, err
	}
	out, err := gitNet(ctx, s.objs.gitDir, s.io, "push", "--porcelain", "--no-verify",
		"--end-of-options", s.remote, local.String()+":"+boardRefName)
	if pushLost(out) {
		return SyncResult{}, false, nil
	}
	if err != nil {
		if lines := pushRefusals(out); lines != "" {
			return SyncResult{}, false, fmt.Errorf("%w\n%s", netFailed(s.remote, err), lines)
		}
		return SyncResult{}, false, netFailed(s.remote, err)
	}
	s.sent = mergeSent(s.sent, changed)
	ok, err := s.setTracking(local, tracking)
	if err != nil {
		return SyncResult{}, false, &PartialSyncError{Sent: s.sentResult(), Err: fmt.Errorf(
			"tasker: could not record what was sent to %s: %s; run tasker sync again",
			s.remote, strings.TrimPrefix(err.Error(), "tasker: "))}
	}
	if !ok {
		return SyncResult{}, false, nil
	}
	return s.sentResult(), true, nil
}

// mergeSent is the entities in sent or changed, sorted and without duplicates:
// what every push of one sync moved. It is never nil.
func mergeSent(sent, changed []string) []string {
	all := append(slices.Clone(sent), changed...)
	slices.Sort(all)
	return append([]string{}, slices.Compact(all)...)
}

// pushRefusals is the lines of git push --porcelain output that name a
// refused ref, git's reason included.
func pushRefusals(porcelain string) string {
	var lines []string
	for _, line := range strings.Split(porcelain, "\n") {
		if strings.HasPrefix(line, "!") {
			lines = append(lines, strings.TrimRight(line, "\r"))
		}
	}
	return strings.Join(lines, "\n")
}

// pushLost reports whether git push --porcelain says the remote refused the
// board because it moved: a fast-forward is still possible after a fetch.
func pushLost(porcelain string) bool {
	for _, line := range strings.Split(porcelain, "\n") {
		if !strings.HasPrefix(line, "!") {
			continue
		}
		rejected := strings.Contains(line, "[rejected]") || strings.Contains(line, "[remote rejected]")
		moved := strings.Contains(line, "non-fast-forward") || strings.Contains(line, "fetch first")
		if rejected && moved {
			return true
		}
	}
	return false
}

// setTracking moves the tracking ref from old ("" for absent) to next under
// an interrupt hold. ok is false when another process moved it first.
func (s *syncer) setTracking(next, old repository.Hash) (ok bool, err error) {
	defer interrupt.Hold()()
	want := zeroHash
	if old != "" {
		want = old.String()
	}
	code, _, stderr, err := gitExit(s.objs.gitDir, "update-ref", s.trackingName(), next.String(), want)
	if err != nil {
		return false, fmt.Errorf("tasker: %w", err)
	}
	if code == 0 {
		return true, nil
	}
	now, err := optionalRef(context.Background(), s.objs.objects, s.trackingNS(), boardRefKey)
	if err != nil {
		return false, err
	}
	if now != old {
		return false, nil
	}
	return false, gitFailed("update-ref "+s.trackingName(), code, stderr)
}

// clearScratch deletes every ref under this sync's scratch prefix.
func (s *syncer) clearScratch() error {
	code, out, stderr, err := gitExit(s.objs.gitDir, "for-each-ref", "--format=%(refname)", s.scratchPrefix())
	if err != nil {
		return fmt.Errorf("tasker: %w", err)
	}
	if code != 0 {
		return gitFailed("for-each-ref "+s.scratchPrefix(), code, stderr)
	}
	for _, ref := range strings.Fields(out) {
		code, _, stderr, err := gitExit(s.objs.gitDir, "update-ref", "-d", ref)
		if err != nil {
			return fmt.Errorf("tasker: %w", err)
		}
		if code != 0 {
			return gitFailed("update-ref -d "+ref, code, stderr)
		}
	}
	return nil
}
