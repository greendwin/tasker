// This file is tasker sync: rounds of fetch, relate and then a fast-forward,
// a push or a merge (see merge.go) of the board against one remote.
package gitbug

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/task"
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
	// Progress shows a push's progress on Stderr; git cannot tell by itself
	// whether that is a terminal.
	Progress bool
	// NoPrompt makes git, its helpers and ssh fail where they would ask, and
	// gives each network command a minute. Stdin is ignored; an error says
	// what git said, so Stderr may be nil.
	NoPrompt bool
	// Context, when done, stops the sync: a running network git command is
	// killed and the sync returns ErrSyncInterrupted. nil never stops it.
	Context context.Context
	// AfterMerge, when set, runs after a merge of diverged boards lands and
	// before it is pushed; what it writes onto the board is pushed with the
	// merge. An error from it becomes a warning. It is not called for a merge
	// that failed, a fast-forward or a plain push.
	AfterMerge func() error
	// FileUses, when set, makes the sync carry files too, and says what the
	// board as it is when called makes of them: wanted ones are sent and
	// fetched, cleaned up ones deleted, if it is settled. It is only called when
	// there are files. nil skips the file steps.
	FileUses func() (task.FileUses, error)

	hooks syncHooks
}

// syncHooks are the points where a test acts in the middle of one sync; nil
// ones do nothing. Tests only.
type syncHooks struct {
	// round is called with the round's number after the fetch and the tracking
	// update, before the move or push.
	round func(round int)
	// pushed is called after git accepts a push and before the tracking ref
	// records it.
	pushed func()
	// merged is called after the entity merge and before the board moves.
	merged func()
	// partial is called once keepPartial's commit has landed, before it is
	// classified.
	partial func()
	// dropping is called right before the refs of cleaned up files here go.
	dropping func()
	// deleting is called right before each push of DeleteRemoteFiles.
	deleting func()
	// closeRepo replaces closing the sync's repository.
	closeRepo func(r repository.Repo) error
	// ps replaces the ps that lists what an interactive git started. Unix only.
	ps string
}

// SyncResult is what a sync did with which remote. The lists hold task ids,
// sorted, each id in one list only: Received the tasks this board took from
// the remote's, Sent the tasks the remote's took from this one, and Merged
// the tasks both sides had changed.
type SyncResult struct {
	Remote   string
	Received []string
	Sent     []string
	Merged   []string
	// FilesSent and FilesReceived count the files that moved.
	FilesSent, FilesReceived int
	// Landed is whether a push, a fast-forward or a merge moved a board, even
	// one that changed no task.
	Landed bool
	// Warnings are problems that did not stop the sync, without a "tasker:"
	// prefix.
	Warnings []string
}

// Moved reports whether the sync changed a board or carried a file.
func (r SyncResult) Moved() bool { return r.Landed || r.FilesSent+r.FilesReceived > 0 }

var (
	ErrRemoteNeedsNewer = errors.New("tasker: the remote's board needs a newer tasker")
	ErrSyncKeptChanging = errors.New("tasker: the board kept changing during sync")
	ErrSyncInterrupted  = errors.New("tasker: interrupted")
	ErrMergeFailed      = errors.New("tasker: some tasks could not be merged")
)

// MergeFailure is an entity a merge could not take from the remote's board:
// its id ("" for an error naming none), its namespace ("bugs" or
// "identities") and git-bug's reason.
type MergeFailure struct{ ID, Namespace, Reason string }

// MergeFailedError is a merge that left entities out: what merged was kept
// here as a commit whose only parent is the local board, and nothing was
// sent to Remote.
type MergeFailedError struct {
	Remote string
	// Failed is sorted by Namespace, then ID.
	Failed []MergeFailure
	// Merged is what the sync received, earlier rounds included; Landed when
	// it moved a board.
	Merged SyncResult
}

func (e *MergeFailedError) Error() string {
	return "tasker: " + e.Summary() + ", so nothing was sent"
}

// Summary says what failed, counted by kind with the singular for one:
// "2 tasks and 1 identity from origin could not be merged", with "and the
// merge itself failed" when an error named no entity, or "the merge from
// origin failed" when none did.
func (e *MergeFailedError) Summary() string {
	var tasks, identities, unnamed int
	for _, f := range e.Failed {
		switch {
		case f.ID == "":
			unnamed++
		case f.Namespace == "identities":
			identities++
		default:
			tasks++
		}
	}
	var kinds []string
	if tasks > 0 {
		kinds = append(kinds, counted(tasks, "task", "tasks"))
	}
	if identities > 0 {
		kinds = append(kinds, counted(identities, "identity", "identities"))
	}
	if len(kinds) == 0 {
		return fmt.Sprintf("the merge from %s failed", e.Remote)
	}
	s := fmt.Sprintf("%s from %s could not be merged", strings.Join(kinds, " and "), e.Remote)
	if unnamed > 0 {
		s += " and the merge itself failed"
	}
	return s
}

// counted is n with the singular or the plural noun.
func counted(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func (e *MergeFailedError) Is(target error) bool { return target == ErrMergeFailed }

// PartialSyncError is a sync that failed after it moved something: Result says
// what landed, and Err why the sync stopped.
type PartialSyncError struct {
	Result SyncResult
	Err    error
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

// Sync brings the board and remote's into line: it pushes when the remote's
// is behind, fast-forwards when this one is, and merges diverged boards.
func Sync(dir string, o SyncOptions) (res SyncResult, err error) {
	objs, err := openObjects(dir, boardNamespace)
	if err != nil {
		return SyncResult{}, err
	}
	closeRepo := repository.Repo.Close
	if o.hooks.closeRepo != nil {
		closeRepo = o.hooks.closeRepo
	}
	var s *syncer
	defer func() {
		if cerr := closeRepo(objs.repo); cerr != nil && err == nil {
			err = fmt.Errorf("tasker: closing %s: %w", objs.gitDir, cerr)
		}
		var p *PartialSyncError
		var m *MergeFailedError
		if err != nil && s != nil && s.res.Moved() && !errors.As(err, &p) && !errors.As(err, &m) {
			// Whatever stopped the sync, something it did had landed. A
			// failed merge says what landed itself.
			err = &PartialSyncError{Result: s.res, Err: err}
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
	s = &syncer{objs: objs, remote: remote, afterMerge: o.AfterMerge, fileUses: o.FileUses, io: o.netIO(objs.gitDir), progress: o.Progress, hooks: o.hooks,
		scratch: "tasker/sync/" + hex.EncodeToString(nonce[:]), res: SyncResult{Remote: remote}, unsentFiles: map[string]bool{}}
	return s.rounds(o.context())
}

// netIO is how the git commands of o reach a remote from gitDir.
func (o SyncOptions) netIO(gitDir string) netIO {
	io := netIO{Stdin: o.Stdin, Stderr: o.Stderr, NoPrompt: o.NoPrompt, ps: o.hooks.ps}
	if o.NoPrompt {
		io.SSHCommand = noPromptSSH(os.Getenv, func(key string) string { return gitConfigValue(gitDir, key) })
	}
	return io
}

func (o SyncOptions) context() context.Context {
	if o.Context == nil {
		return context.Background()
	}
	return o.Context
}

// interrupted is the error of a sync the context stopped: ErrSyncInterrupted,
// joined with the merge failure err holds so its failed tasks are not lost.
func interrupted(err error) error {
	var m *MergeFailedError
	if errors.As(err, &m) {
		return errors.Join(ErrSyncInterrupted, m)
	}
	return ErrSyncInterrupted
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
			return SyncResult{}, interrupted(err)
		}
		if err != nil {
			return res, s.withMended(err)
		}
		if done {
			if err := s.finishFiles(ctx); err != nil {
				return SyncResult{}, err
			}
			return s.res, nil
		}
	}
	return SyncResult{}, &syncKeptChangingError{remote: s.remote}
}

// withMended is err with what became of file refs before it: only a sync that
// ends well shows its warnings, and one whose merge failed.
func (s *syncer) withMended(err error) error {
	if _, ok := errors.AsType[*MergeFailedError](err); ok || len(s.mended) == 0 {
		return err
	}
	return &MendedError{Err: err, Mended: s.mended}
}

// MendedError is a sync that failed after it mended file refs. The files come
// first: they are often why git failed, and its text is long.
type MendedError struct {
	Err error
	// Mended is the warnings about the files.
	Mended []string
}

func (e *MendedError) Error() string {
	sep, text := "; ", strings.TrimPrefix(e.Err.Error(), "tasker: ")
	if strings.Contains(text, "\n") {
		sep = "\n"
	}
	return "tasker: " + strings.Join(e.Mended, "; ") + sep + text
}

func (e *MendedError) Unwrap() error { return e.Err }

// syncer is one sync against one remote.
type syncer struct {
	objs   repoObjects
	remote string
	io     netIO
	// progress is SyncOptions.Progress.
	progress bool
	// scratch is this sync's own scratch namespace, without the refs/ prefix.
	scratch string
	// mended is the warnings of mendFiles.
	mended []string
	// res is what the sync's rounds have done so far.
	res SyncResult
	// afterMerge is SyncOptions.AfterMerge.
	afterMerge func() error
	// fileUses is SyncOptions.FileUses.
	fileUses func() (task.FileUses, error)
	// remoteBoard is the remote's board as last fetched or pushed.
	remoteBoard repository.Hash
	// remoteFiles is the files the remote holds, nil when not known.
	remoteFiles map[string]bool
	// unsentFiles is the files offered to the remote that did not land.
	unsentFiles map[string]bool
	// outOfReach is whether mendFiles left refs whose data git cannot reach.
	outOfReach bool
	// hooks is SyncOptions.hooks.
	hooks syncHooks
}

// add records what one step of the sync did in s.res. An id already in
// another list moves to Merged: both sides changed it during the sync.
func (s *syncer) add(r SyncResult) {
	s.res.Landed = s.res.Landed || r.Landed
	s.res.Warnings = append(s.res.Warnings, r.Warnings...)
	s.res.FilesSent += r.FilesSent
	s.res.FilesReceived += r.FilesReceived
	for _, id := range r.Merged {
		s.res.Received = slices.DeleteFunc(s.res.Received, func(x string) bool { return x == id })
		s.res.Sent = slices.DeleteFunc(s.res.Sent, func(x string) bool { return x == id })
		s.res.Merged = append(s.res.Merged, id)
	}
	into := func(list *[]string, other []string, ids []string) {
		for _, id := range ids {
			switch {
			case slices.Contains(s.res.Merged, id), slices.Contains(*list, id):
			case slices.Contains(other, id):
				s.res.Merged = append(s.res.Merged, id)
			default:
				*list = append(*list, id)
			}
		}
	}
	into(&s.res.Received, s.res.Sent, r.Received)
	into(&s.res.Sent, s.res.Received, r.Sent)
	s.res.Received = slices.DeleteFunc(s.res.Received, func(x string) bool { return slices.Contains(s.res.Merged, x) })
	s.res.Sent = slices.DeleteFunc(s.res.Sent, func(x string) bool { return slices.Contains(s.res.Merged, x) })
	for _, l := range []*[]string{&s.res.Received, &s.res.Sent, &s.res.Merged} {
		slices.Sort(*l)
		*l = slices.Compact(*l)
	}
}

// trackingNS is the namespace of the tracking board for remote, without the
// refs/ prefix.
func trackingNS(remote string) string { return boardRefNamespace + "/remotes/" + remote }

func (s *syncer) scratchPrefix() string { return "refs/" + s.scratch + "/" }
func (s *syncer) trackingNS() string    { return trackingNS(s.remote) }
func (s *syncer) trackingName() string  { return "refs/" + s.trackingNS() + "/" + boardRefKey }

// round runs one round; done is false when the boards moved under it and
// another round should start.
func (s *syncer) round(ctx context.Context, round int) (res SyncResult, done bool, err error) {
	defer func() {
		cerr := s.clearScratch()
		switch {
		case cerr == nil || err != nil:
		case done:
			// The sync landed; a leftover scratch ref costs only space.
			s.res.Warnings = append(s.res.Warnings,
				"could not remove scratch refs: "+strings.TrimPrefix(cerr.Error(), "tasker: "))
			res = s.res
		default:
			res, done, err = SyncResult{}, false, cerr
		}
	}()
	tracking, err := optionalRef(ctx, s.objs.objects, s.objs.gitDir, s.trackingNS(), boardRefKey)
	if err != nil {
		return SyncResult{}, false, err
	}
	if err := s.fetchBoard(ctx); err != nil {
		return SyncResult{}, false, netFailed(s.remote, err)
	}
	remoteTip, err := optionalRef(ctx, s.objs.objects, s.objs.gitDir, s.scratch, boardRefKey)
	if err != nil {
		return SyncResult{}, false, err
	}
	s.remoteBoard = remoteTip
	if remoteTip != "" {
		ok, err := s.setTracking(remoteTip, tracking)
		if err != nil || !ok {
			return SyncResult{}, false, err
		}
		tracking = remoteTip
	}
	local, err := optionalRef(ctx, s.objs.objects, s.objs.gitDir, boardRefNamespace, boardRefKey)
	if err != nil {
		return SyncResult{}, false, err
	}
	if remoteTip == "" {
		if err := s.checkOldTickets(ctx, local); err != nil {
			return SyncResult{}, false, err
		}
	}
	if s.hooks.round != nil {
		s.hooks.round(round)
	}
	rel, err := relate(s.objs.gitDir, local, remoteTip)
	if err != nil {
		return SyncResult{}, false, err
	}
	switch rel {
	case relEqual:
		return s.res, true, nil
	case relBehind:
		return s.fastForward(ctx, local, remoteTip)
	case relAhead:
		return s.push(ctx, local, remoteTip, tracking)
	}
	return s.merge(ctx, local, remoteTip)
}

// fetchBoard fetches the remote's board into the scratch namespace. A file
// ref whose object git cannot read makes it refuse, so after a failure of no
// known kind the file refs are mended and the fetch tried once more.
func (s *syncer) fetchBoard(ctx context.Context) error {
	fetch := func(io netIO, options ...string) error {
		args := append([]string{"fetch", "--quiet", "--no-write-fetch-head", "--no-tags",
			"--no-recurse-submodules", "--refmap="}, options...)
		_, err := gitNet(ctx, s.objs.gitDir, io, append(args, "--end-of-options", s.remote,
			"+"+boardRefName+"*:refs/"+s.scratch+"/"+boardRefKey+"*")...)
		return err
	}
	err := fetch(s.io)
	var ne *netError
	if !errors.As(err, &ne) || ne.failure.kind != failNone || ctx.Err() != nil || s.fileUses == nil {
		return err
	}
	mended, outOfReach, mendErr := s.mendFiles()
	switch {
	case mendErr != nil || !mended && !outOfReach:
		return err // git's own reason tells more
	case outOfReach:
		io := s.io
		io.SkipBrokenRefs = true
		return fetch(io, "--no-auto-gc")
	}
	return fetch(s.io)
}

// fastForward moves the board from local to the fetched remoteTip, refusing a
// board this build could not open.
func (s *syncer) fastForward(ctx context.Context, local, remoteTip repository.Hash) (SyncResult, bool, error) {
	scratch := newBoardStorage(s.objs.objects, openBoardRefAt(s.objs.objects, s.objs.gitDir, s.objs.dir, s.scratch, boardRefKey))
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
	err = openBoardRef(s.objs.objects, s.objs.gitDir, s.objs.dir).moveShared(ctx, local, remoteTip)
	if errors.Is(err, repository.ErrRefChanged) {
		return SyncResult{}, false, nil
	}
	if err != nil {
		return SyncResult{}, false, fmt.Errorf("tasker: moving %s: %w", boardRefName, err)
	}
	s.add(SyncResult{Received: changed, Landed: true})
	return s.res, true, nil
}

// push sends local to the remote, whose board is remoteTip, and then sets the
// tracking ref from tracking to local.
func (s *syncer) push(ctx context.Context, local, remoteTip, tracking repository.Hash) (SyncResult, bool, error) {
	changed, err := changedHeads(ctx, s.objs.objects, local, remoteTip)
	if err != nil {
		return SyncResult{}, false, err
	}
	return s.send(ctx, local, tracking, SyncResult{Sent: changed, Landed: true})
}

// send pushes the files the board names and then local to the remote, records sent in
// the sync's result once git accepts it, and then sets the tracking ref from
// tracking to local.
func (s *syncer) send(ctx context.Context, local, tracking repository.Hash, sent SyncResult) (SyncResult, bool, error) {
	if err := s.fileStep(ctx, s.sendFiles); err != nil {
		return SyncResult{}, false, err
	}
	args := []string{"push", "--porcelain", "--no-verify"}
	if s.progress {
		args = append(args, "--progress")
	}
	args = append(args, "--end-of-options", s.remote, local.String()+":"+boardRefName)
	out, err := gitNet(ctx, s.objs.gitDir, s.io, args...)
	if pushLost(out) {
		return SyncResult{}, false, nil
	}
	if err != nil {
		if lines := pushRefusals(out); lines != "" {
			return SyncResult{}, false, fmt.Errorf("%w\n%s", netFailed(s.remote, err), lines)
		}
		return SyncResult{}, false, netFailed(s.remote, err)
	}
	s.remoteBoard = local
	s.add(sent)
	if s.hooks.pushed != nil {
		s.hooks.pushed()
	}
	ok, err := s.setTracking(local, tracking)
	if err != nil {
		return SyncResult{}, false, &PartialSyncError{Result: s.res, Err: fmt.Errorf(
			"tasker: could not record what was sent to %s: %s; run tasker sync again",
			s.remote, strings.TrimPrefix(err.Error(), "tasker: "))}
	}
	if !ok {
		return SyncResult{}, false, nil
	}
	return s.res, true, nil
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
	now, err := optionalRef(context.Background(), s.objs.objects, s.objs.gitDir, s.trackingNS(), boardRefKey)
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
