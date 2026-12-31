// This file is the file steps of tasker sync. The files that tickets of the
// board name and the remote lacks go before the board; once the board is in
// line, those missing here are fetched, and those no longer in use are deleted
// on the remote and here. A step that fails is a warning, and the next sync
// tries again.
package gitbug

import (
	"bytes"
	"cmp"
	"compress/zlib"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// maxFileRefspecs is how many files one git command names. Windows bounds
// the length of a command line.
const maxFileRefspecs = 100

// fileStep runs one file step. A failure becomes a warning; the only error
// is ErrSyncInterrupted, when the context cut the files short.
func (s *syncer) fileStep(ctx context.Context, step func(context.Context) error) error {
	if s.fileUses == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ErrSyncInterrupted
	}
	err := step(ctx)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ErrSyncInterrupted
	}
	s.warnFiles(strings.TrimPrefix(err.Error(), "tasker: "))
	return nil
}

// warnFiles adds a warning about files, once: the steps before and after the
// board can fail alike. The text may quote the remote.
func (s *syncer) warnFiles(text string) {
	w := "files: " + render.StripControl(strings.ReplaceAll(text, "\n", " "))
	if !slices.Contains(s.res.Warnings, w) {
		s.add(SyncResult{Warnings: []string{w}})
	}
}

// sendFiles sends the files the board names before the board goes.
func (s *syncer) sendFiles(ctx context.Context) error {
	held, err := s.heldFiles()
	if err != nil || len(held) == 0 {
		return err
	}
	if s.remoteFiles == nil {
		if _, err := s.listRemoteFiles(ctx); err != nil {
			return err
		}
	}
	lacking := slices.DeleteFunc(slices.Sorted(maps.Keys(held)), func(h string) bool { return s.remoteFiles[h] })
	if len(lacking) == 0 {
		return nil
	}
	uses, err := s.fileUses()
	if err != nil {
		return err
	}
	return s.pushFiles(ctx, held, uses)
}

// heldFiles is the files held here. Refs without their data are seen to first,
// and the warnings tell of them; those files are not in the list.
func (s *syncer) heldFiles() (map[string]bool, error) {
	held, broken, err := fileRefs(s.objs.gitDir)
	if err != nil || !broken {
		return held, err
	}
	_, _, err = s.mendFiles()
	return held, err
}

// finishFiles runs the file steps that follow the board's last round.
func (s *syncer) finishFiles(ctx context.Context) error {
	var held map[string]bool
	var uses task.FileUses // empty, so that nothing moves, until it is known
	var current bool
	for _, step := range []func(context.Context) error{
		func(context.Context) (err error) {
			held, err = s.heldFiles()
			return err
		},
		func(ctx context.Context) (err error) {
			if current, err = s.listRemoteFiles(ctx); err != nil {
				return err
			}
			if len(held)+len(s.remoteFiles) > 0 {
				uses, err = s.fileUses()
			}
			return err
		},
		// Again: another clone may have deleted some while the board went.
		func(ctx context.Context) error { return s.pushFiles(ctx, held, uses) },
		func(ctx context.Context) error { return s.fetchFiles(ctx, uses) },
		func(ctx context.Context) error {
			if !current {
				return nil
			}
			return s.deleteFiles(ctx, held, uses)
		},
	} {
		if err := s.fileStep(ctx, step); err != nil {
			return err
		}
	}
	return nil
}

// listRemoteFiles reads which files the remote holds into s.remoteFiles.
// current is whether its board is still the one this sync left there: when it
// moved on, someone may use an old file again, and nothing may be deleted.
func (s *syncer) listRemoteFiles(ctx context.Context) (current bool, err error) {
	board, err := s.readRemoteFiles(ctx)
	return err == nil && board != "" && board == s.remoteBoard.String(), err
}

// readRemoteFiles is listRemoteFiles that returns the commit of the remote's
// board, "" for none.
func (s *syncer) readRemoteFiles(ctx context.Context) (board string, err error) {
	s.remoteFiles = nil
	out, err := gitNet(ctx, s.objs.gitDir, s.io, "ls-remote", "--quiet", "--end-of-options", s.remote,
		boardRefName, fileRefPrefix+"*")
	if err != nil {
		return "", netFailed(s.remote, err)
	}
	s.remoteFiles = map[string]bool{}
	for line := range strings.Lines(out) {
		f := strings.Fields(line)
		switch {
		case len(f) != 2:
		case f[1] == boardRefName:
			board = f[0]
		case isFullHash(f[0]) && f[1] == fileRefPrefix+f[0]:
			s.remoteFiles[f[0]] = true
		}
	}
	return board, nil
}

// filesIn is those of hashes that set has, sorted.
func filesIn(hashes, set map[string]bool) []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(hashes)), func(h string) bool { return !set[h] })
}

// stillCleaned reads the board again and gives those of hashes that may be
// deleted. It comes right before their deletion: a task may start to use a
// file again at any time. While the board here is not the one the remote has,
// that is none: what changed since the push is not published, and the remote's
// board may still want the file. The next sync decides then.
func (s *syncer) stillCleaned(ctx context.Context, hashes []string) ([]string, error) {
	if len(hashes) == 0 {
		return nil, nil
	}
	// Looked at on both sides of the read, so that it is this board that was read.
	if published, err := s.boardPublished(ctx); err != nil || !published {
		return nil, err
	}
	uses, err := s.fileUses()
	if err != nil || !uses.Settled {
		return nil, err
	}
	if published, err := s.boardPublished(ctx); err != nil || !published {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(hashes), func(h string) bool { return !uses.Cleaned[h] }), nil
}

// boardPublished reports whether the board here is the one this sync left on the
// remote.
func (s *syncer) boardPublished(ctx context.Context) (bool, error) {
	tip, err := optionalRef(ctx, s.objs.objects, s.objs.gitDir, boardRefNamespace, boardRefKey)
	return tip != "" && tip == s.remoteBoard, err
}

// pushFiles sends the wanted ones of held that the remote lacks. One that no
// ticket names is not sent: whoever took it off its ticket before a sync did not
// publish it. One that did not land is not offered again in this sync. One that
// cannot be read here fails all that go with it, so the others go once more
// without it.
func (s *syncer) pushFiles(ctx context.Context, held map[string]bool, uses task.FileUses) error {
	if s.remoteFiles == nil {
		return nil // not known: the failure to list them is said already
	}
	send := slices.DeleteFunc(filesIn(held, uses.Wanted), func(h string) bool { return s.remoteFiles[h] || s.unsentFiles[h] })
	var refused refusals
	for hashes := range slices.Chunk(send, maxFileRefspecs) {
		lines, err := s.pushChunk(ctx, hashes)
		if ctx.Err() == nil && (err == nil && len(lines) > 0 || failedHere(err)) {
			good, badErr := s.withoutDamaged(slices.DeleteFunc(slices.Clone(hashes), func(h string) bool { return s.remoteFiles[h] }), uses)
			if badErr != nil {
				return badErr
			}
			if good != nil {
				lines, err = s.pushChunk(ctx, good)
			}
		}
		refused.add(lines)
		if err != nil {
			return err
		}
	}
	return refused.err(s.remote + " refused ")
}

// failedHere reports whether err may be git's failure to read what it sends:
// not one to reach the remote.
func failedHere(err error) bool {
	ne, ok := errors.AsType[*netError](err)
	return ok && ne.failure.kind == failNone
}

// pushChunk sends the files in one push and returns the lines of those the
// remote refused. A remote with several addresses to push to names a file once
// for each: it has landed only when none refused it.
func (s *syncer) pushChunk(ctx context.Context, hashes []string) (refused []string, err error) {
	if len(hashes) == 0 {
		return nil, nil
	}
	var refspecs []string
	for _, h := range hashes {
		// Without force git leaves a ref there that is something else.
		refspecs = append(refspecs, h+":"+fileRefPrefix+h)
		s.unsentFiles[h] = true // until it is known to be there
	}
	out, err := s.pushRefs(ctx, nil, refspecs)
	landed := map[string]bool{} // and whether it is new there
	for line := range strings.Lines(out) {
		if isNew := strings.HasPrefix(line, "*"); isNew || strings.HasPrefix(line, "=") {
			hash, _, _ := strings.Cut(line[1:], ":")
			hash = strings.TrimSpace(hash)
			landed[hash] = landed[hash] || isNew
		}
	}
	refused = slices.Collect(strings.Lines(pushRefusals(out)))
	for _, line := range refused {
		hash, _, _ := strings.Cut(line[1:], ":")
		delete(landed, strings.TrimSpace(hash))
	}
	sent := 0
	for hash, isNew := range landed {
		s.remoteFiles[hash] = true
		delete(s.unsentFiles, hash)
		if isNew {
			sent++
		}
	}
	s.add(SyncResult{FilesSent: sent})
	return refused, err
}

// withoutDamaged reads each of hashes, files that did not land, and returns
// those that can be read, nil when all can. A damaged object is set aside and
// its ref goes, so that attaching the file again writes it anew. The rest stay
// as they are, and a warning names each file.
func (s *syncer) withoutDamaged(hashes []string, uses task.FileUses) (good []string, err error) {
	gitDir := s.objs.gitDir
	good = []string{}
	var drop strings.Builder
	for _, h := range hashes {
		aside := setDamagedAside(gitDir, h)
		// A pack may have it as well.
		code, _, complaint, err := gitExit(gitDir, "cat-file", "blob", h)
		if err != nil {
			return nil, fmt.Errorf("tasker: %w", err)
		}
		name := "file " + h
		if on := uses.On[h]; on != "" {
			name = on
		}
		switch {
		case code == 0:
			good = append(good, h)
		case aside:
			drop.WriteString("option no-deref\ndelete " + fileRefPrefix + h + " " + h + "\n")
			s.warnFiles(name + " is damaged here and was not sent: attach it again (" + h + ")")
		default:
			s.warnFiles(name + " cannot be read here and was not sent (" + h + "): " + strings.TrimSpace(complaint))
		}
	}
	if drop.Len() > 0 {
		if err := updateRefs(gitDir, drop.String()); err != nil {
			return nil, fmt.Errorf("tasker: deleting refs of damaged files: %w", err)
		}
	}
	if len(good) == len(hashes) {
		return nil, nil
	}
	return good, nil
}

// deleteFiles deletes the files that are still cleaned up, on the remote and
// then here. Another clone may start to use one at any time, and only the remote's
// board tells: each deletion follows a look at it, and none does once it has
// moved on. The next sync decides then. A push compares that board only with what
// the remote lists as it starts, so the copies here wait for one more look after
// the last push: they may be needed there again.
func (s *syncer) deleteFiles(ctx context.Context, held map[string]bool, uses task.FileUses) error {
	onRemote, err := s.withoutOthers(filesIn(s.remoteFiles, uses.Cleaned))
	if err != nil {
		return err
	}
	onlyHere := slices.DeleteFunc(filesIn(held, uses.Cleaned), func(h string) bool { return s.remoteFiles[h] })
	var refused refusals
	var pushed []string
	for chunk := range slices.Chunk(onRemote, maxFileRefspecs) {
		cleaned, err := s.stillCleaned(ctx, chunk)
		if err != nil {
			return err
		}
		if len(cleaned) == 0 {
			continue
		}
		moved, err := s.deletePastRefused(ctx, cleaned, &refused)
		if err != nil {
			return err
		}
		if moved {
			return refused.err(s.remote + " refused to delete ")
		}
		pushed = append(pushed, cleaned...)
	}
	here := append(slices.DeleteFunc(slices.Clone(pushed), func(h string) bool { return !held[h] }), onlyHere...)
	if len(here) > 0 {
		current, err := s.listRemoteFiles(ctx)
		if err != nil && (len(pushed) == 0 || ctx.Err() != nil) {
			return err
		}
		// Past a deletion there a failure only keeps the copies here.
		if current {
			if err := s.deleteHere(ctx, here); err != nil {
				return err
			}
		}
	}
	return refused.err(s.remote + " refused to delete ")
}

// maxDeletePushes bounds how often one batch of deletions is pushed again
// without what the remote refused. A remote may name one refused file at a time.
const maxDeletePushes = 10

// deletePastRefused is deleteOnRemote for files that need not go together: those
// the remote refuses are added to refused, and the others are pushed without them.
func (s *syncer) deletePastRefused(ctx context.Context, hashes []string, refused *refusals) (moved bool, err error) {
	for range maxDeletePushes {
		moved, own, others, err := s.deleteOnRemote(ctx, hashes)
		if err != nil || moved {
			return moved, err
		}
		if len(own) == 0 {
			own, others = others, nil // no telling which one it is
		}
		refused.add(own)
		if len(others) == 0 {
			return false, nil
		}
		hashes = slices.DeleteFunc(slices.Clone(hashes), func(h string) bool {
			return !slices.ContainsFunc(others, func(line string) bool { return strings.Contains(line, ":"+fileRefPrefix+h+"\t") })
		})
	}
	return false, nil
}

// deleteOnRemote deletes the files on the remote in one atomic push that also
// expects the remote's board where this sync left it; moved is whether it is
// elsewhere, and then nothing was deleted. The board itself cannot move by it:
// the push names the very commit it expects there. Nothing is deleted either when
// the remote refuses any: own is the lines of pushRefusals of the files refused
// for their own sake, others of those that only went along.
func (s *syncer) deleteOnRemote(ctx context.Context, hashes []string) (moved bool, own, others []string, err error) {
	board := s.remoteBoard.String()
	options := []string{"--atomic", "--force-with-lease=" + boardRefName + ":" + board}
	refspecs := []string{board + ":" + boardRefName}
	for _, h := range hashes {
		// The lease keeps a ref that no longer points at the file.
		options = append(options, "--force-with-lease="+fileRefPrefix+h+":"+h)
		refspecs = append(refspecs, ":"+fileRefPrefix+h)
	}
	out, err := s.pushRefs(ctx, options, refspecs)
	if err != nil {
		return false, nil, nil, err
	}
	for line := range strings.Lines(pushRefusals(out)) {
		switch {
		case strings.Contains(line, ":"+boardRefName+"\t"):
			if strings.Contains(line, staleRef) {
				return true, nil, nil, nil
			}
		case strings.Contains(line, "(atomic "): // atomic push failure, atomic transaction failed
			others = append(others, line)
		default:
			own = append(own, line)
		}
	}
	return false, own, others, nil
}

// deleteHere deletes the refs here of those of hashes that are still cleaned up.
// They all stay when the board moves meanwhile: an attach may have landed.
func (s *syncer) deleteHere(ctx context.Context, hashes []string) error {
	cleaned, err := s.stillCleaned(ctx, hashes)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if s.hooks.dropping != nil {
		s.hooks.dropping()
	}
	err = dropFileRefs(s.objs.gitDir, cleaned, s.remoteBoard.String())
	if err != nil {
		if published, tipErr := s.boardPublished(ctx); tipErr == nil && !published {
			return nil
		}
	}
	return err
}

// pushRefs pushes file refspecs and returns git's porcelain output. Refs the
// remote refused are no error, pushRefusals names them: the others landed.
func (s *syncer) pushRefs(ctx context.Context, options, refspecs []string) (string, error) {
	args := []string{"push", "--porcelain", "--no-verify"}
	if s.progress {
		args = append(args, "--progress")
	}
	args = append(append(args, options...), "--end-of-options", s.remote)
	out, err := gitNet(ctx, s.objs.gitDir, s.io, append(args, refspecs...)...)
	if err != nil && pushRefusals(out) == "" {
		return out, netFailed(s.remote, err)
	}
	return out, nil
}

// staleRef is git's reason for a ref that is not what a lease expects.
const staleRef = "stale info"

// refusals is the refs a remote refused: how many, and the different reasons.
type refusals struct {
	n       int
	reasons []string
	seen    map[string]bool // the refspecs
}

// add takes lines of pushRefusals: "!", the refspec and the reason, by tabs. A
// file refused at several addresses of a remote counts once.
func (r *refusals) add(lines []string) {
	for _, line := range lines {
		last := strings.LastIndexByte(line, '\t')
		if refspec := line[:last+1]; !r.seen[refspec] {
			if r.seen == nil {
				r.seen = map[string]bool{}
			}
			r.seen[refspec] = true
			r.n++
		}
		reason := strings.TrimSpace(line[last+1:])
		if !slices.Contains(r.reasons, reason) {
			r.reasons = append(r.reasons, reason)
		}
	}
}

// err is nil when nothing was refused; what leads its text.
func (r *refusals) err(what string) error {
	if r.n == 0 {
		return nil
	}
	return fmt.Errorf("tasker: %s%s: %s", what, counted(r.n, "file", "files"), strings.Join(r.reasons, "; "))
}

// fetchFiles fetches the wanted files of the remote that are missing here.
func (s *syncer) fetchFiles(ctx context.Context, uses task.FileUses) error {
	wanted := filesIn(s.remoteFiles, uses.Wanted)
	if len(wanted) == 0 {
		return nil
	}
	// git fetch overwrites a ref at a blob even without force, so any ref of
	// that name, a file or not, is left out.
	taken, err := fileRefNames(s.objs.gitDir)
	if err != nil {
		return err
	}
	missing, err := s.withoutOthers(slices.DeleteFunc(wanted, func(h string) bool { return taken[h] }))
	if err != nil {
		return err
	}
	io := s.io
	var past []string
	if s.outOfReach {
		// As in fetching the board: git fetches nothing past a ref it cannot
		// follow, and a gc might take what it does not find for garbage.
		io.SkipBrokenRefs = true
		past = []string{"--no-auto-gc"}
	}
	for hashes := range slices.Chunk(missing, maxFileRefspecs) {
		args := []string{"fetch", "--quiet", "--no-write-fetch-head", "--no-tags",
			"--no-recurse-submodules", "--refmap="}
		args = append(append(args, past...), "--end-of-options", s.remote)
		for _, h := range hashes {
			args = append(args, fileRefPrefix+h+":"+fileRefPrefix+h)
		}
		_, fetchErr := gitNet(ctx, s.objs.gitDir, io, args...)
		// A fetch that failed may have landed some.
		received, err := s.keepFetched(hashes)
		s.add(SyncResult{FilesReceived: received})
		if fetchErr != nil {
			return netFailed(s.remote, fetchErr)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// keepFetched counts the files among hashes just fetched, and drops the refs
// that turned out not to be at a blob.
func (s *syncer) keepFetched(hashes []string) (files int, err error) {
	names, err := fileRefNames(s.objs.gitDir)
	if err != nil {
		return 0, err
	}
	kinds, err := objectKinds(s.objs.gitDir, hashes)
	if err != nil {
		return 0, err
	}
	var drop strings.Builder
	for _, h := range hashes {
		switch {
		case !names[h]:
		case kinds[h] == "blob":
			files++
		default:
			drop.WriteString("option no-deref\ndelete " + fileRefPrefix + h + " " + h + "\n")
		}
	}
	if drop.Len() > 0 {
		if err := updateRefs(s.objs.gitDir, drop.String()); err != nil {
			return files, fmt.Errorf("tasker: deleting refs that are no files: %w", err)
		}
	}
	return files, nil
}

// withoutOthers is hashes without those known here as another kind of object:
// a ref at one is no file, whatever a ticket says of it.
func (s *syncer) withoutOthers(hashes []string) ([]string, error) {
	kinds, err := objectKinds(s.objs.gitDir, hashes)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(hashes), func(h string) bool {
		kind, here := kinds[h]
		return here && kind != "blob"
	}), nil
}

// objectKinds is the git type of each of hashes that is in gitDir.
func objectKinds(gitDir string, hashes []string) (map[string]string, error) {
	if len(hashes) == 0 {
		return nil, nil
	}
	out, err := gitRun(gitDir, strings.Join(hashes, "\n")+"\n", "cat-file", "--batch-check=%(objectname) %(objecttype)")
	if err != nil {
		return nil, fmt.Errorf("tasker: %w", err)
	}
	kinds := map[string]string{}
	for line := range strings.Lines(out) {
		if f := strings.Fields(line); len(f) == 2 && f[1] != "missing" {
			kinds[f[0]] = f[1]
		}
	}
	return kinds, nil
}

// mendFiles deletes the file refs whose object is gone, as git fetches
// nothing while one exists; mended is whether there were any. Such a ref holds
// nothing, and a file still in use is fetched again later in the sync.
//
// A damaged object is set aside first, and is gone then. One that git cannot
// reach may be the only copy of a file, so its ref stays, and outOfReach is
// set. git says missing of both: an object counts as gone only when every
// place it could be in can be read.
func (s *syncer) mendFiles() (mended, outOfReach bool, err error) {
	gitDir := s.objs.gitDir
	code, out, stderr, err := gitExit(gitDir, "for-each-ref", "--format=%(objectname) %(refname)", fileRefPrefix)
	if err != nil {
		return false, false, fmt.Errorf("tasker: %w", err)
	}
	if code != 0 {
		return false, false, gitFailed("for-each-ref "+fileRefPrefix, code, stderr)
	}
	var named []string
	for line := range strings.Lines(out) {
		if f := strings.Fields(line); len(f) == 2 && isFullHash(f[0]) && f[1] == fileRefPrefix+f[0] {
			named = append(named, f[0])
		}
	}
	kinds, err := objectKinds(gitDir, named)
	if err != nil {
		return false, false, err
	}
	var stores []string
	var hidden error // why an object that git calls missing may be here
	if len(kinds) < len(named) {
		stores, hidden = objectStores(gitDir)
	}
	var drop strings.Builder
	var damaged, unread []string
	var why string // of the first unread
	lost := 0
	for _, h := range named {
		if _, here := kinds[h]; here {
			continue
		}
		here, complaint, err := askObject(gitDir, h)
		if err != nil {
			return false, false, err
		}
		aside := complaint != "" && setDamagedAside(gitDir, h)
		if aside {
			damaged = append(damaged, h)
			// A pack may have it as well.
			if here, complaint, err = askObject(gitDir, h); err != nil {
				return false, false, err
			}
		}
		if !here && complaint == "" {
			if err := cmp.Or(hidden, looseGone(stores, h)); err != nil {
				complaint = err.Error()
			}
		}
		switch {
		case here:
		case complaint != "":
			if unread = append(unread, h); why == "" {
				why = complaint
			}
		default:
			if !aside {
				lost++
			}
			drop.WriteString("option no-deref\ndelete " + fileRefPrefix + h + " " + h + "\n")
		}
	}
	if drop.Len() > 0 {
		if err := updateRefs(gitDir, drop.String()); err != nil {
			return false, false, fmt.Errorf("tasker: deleting refs of lost files: %w", err)
		}
	}
	s.outOfReach = len(unread) > 0
	said := len(s.res.Warnings)
	defer func() { s.mended = append(s.mended, s.res.Warnings[said:]...) }()
	again := "; sync fetches what is still in use and on " + s.remote
	if lost > 0 {
		s.warnFiles("the data of " + counted(lost, "file was", "files were") + " missing here" + again)
	}
	if len(damaged) > 0 {
		s.warnFiles("the data of " + namedHashes(damaged) + " damaged here" + again)
	}
	if len(unread) > 0 {
		s.warnFiles("the data of " + namedHashes(unread) + " out of reach: " + strings.TrimSpace(why))
	}
	return lost+len(damaged) > 0, len(unread) > 0, nil
}

// askObject reports whether git has the object, and what it complains of: an
// object it finds and cannot read counts as missing.
func askObject(gitDir, hash string) (here bool, complaint string, err error) {
	out, complaint, err := gitRunLoud(gitDir, hash+"\n", "cat-file", "--batch-check=%(objecttype)")
	if err != nil {
		return false, "", fmt.Errorf("tasker: %w", err)
	}
	return !strings.HasSuffix(strings.TrimSpace(out), " missing"), strings.TrimSpace(complaint), nil
}

// objectStores is the folders git looks for the objects of gitDir in: its own
// and its alternates, and theirs in turn. The error is why an object may be in
// one of them that git does not see: git says nothing of a pack it cannot open.
func objectStores(gitDir string) ([]string, error) {
	if os.Getenv("GIT_OBJECT_DIRECTORY") != "" {
		return nil, errors.New("GIT_OBJECT_DIRECTORY names another place for objects")
	}
	queue := []string{filepath.Join(gitDir, "objects")}
	if env := os.Getenv("GIT_ALTERNATE_OBJECT_DIRECTORIES"); env != "" {
		for dir := range strings.SplitSeq(env, string(os.PathListSeparator)) {
			if dir != "" {
				queue = append(queue, dir)
			}
		}
	}
	var stores []string
	for ; len(queue) > 0; queue = queue[1:] {
		// Without symlinks a folder has one name, and a cycle ends.
		dir, err := filepath.EvalSymlinks(queue[0])
		if err != nil {
			return nil, err
		}
		if slices.Contains(stores, dir) {
			continue
		}
		stores = append(stores, dir)
		if err := packsReadable(filepath.Join(dir, "pack")); err != nil {
			return nil, err
		}
		others, err := alternatesOf(dir)
		if err != nil {
			return nil, err
		}
		queue = append(queue, others...)
	}
	return stores, nil
}

// alternatesOf reads which other folders the object folder dir borrows from. A
// path that git quotes is taken as it stands, and then is not found.
func alternatesOf(dir string) ([]string, error) {
	info := filepath.Join(dir, "info")
	file := filepath.Join(info, "alternates")
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, cmp.Or(noLink(info), noLink(file))
	}
	if err != nil {
		return nil, err
	}
	var others []string
	for line := range strings.SplitSeq(string(data), "\n") {
		switch {
		case line == "" || line[0] == '#':
		case filepath.IsAbs(line):
			others = append(others, line)
		default:
			others = append(others, filepath.Join(dir, line))
		}
	}
	return others, nil
}

// packsReadable is an error when git may not see all that the packs in dir
// hold: one cannot be read, or lacks its index.
func packsReadable(dir string) error {
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return noLink(dir)
	}
	if err != nil {
		return err
	}
	for _, f := range files {
		name, isPack := strings.CutSuffix(f.Name(), ".pack")
		if !isPack && !strings.HasSuffix(name, ".idx") {
			continue
		}
		if err := readable(filepath.Join(dir, f.Name())); err != nil {
			return err
		}
		if isPack {
			err := readable(filepath.Join(dir, name+".idx"))
			if errors.Is(err, os.ErrNotExist) {
				return errors.New(filepath.Join(dir, f.Name()) + " has no index; git index-pack makes it")
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// noLink is an error when path is a link that leads nowhere: what it leads to
// may only be away, such as on a disk that is not mounted.
func noLink(path string) error {
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := os.Lstat(path); err == nil {
		return errors.New(path + " is a link that leads nowhere")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// readable is an error when the file cannot be opened and read, or is empty.
func readable(file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Read(make([]byte, 1)); err != nil {
		return fmt.Errorf("read %s: %w", file, err)
	}
	return nil
}

// looseGone is an error unless each of stores surely has no file of the object.
func looseGone(stores []string, hash string) error {
	for _, dir := range stores {
		folder := filepath.Join(dir, hash[:2])
		file := filepath.Join(folder, hash[2:])
		if _, err := os.Lstat(file); err == nil {
			return errors.New(file + " is there, but git does not find it")
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := noLink(folder); err != nil {
			return err
		}
	}
	return nil
}

// setDamagedAside renames the file of an object whose content is not that of
// the object, and reports whether it did. Nobody can use it, git writes the
// object anew only without it, and a later gc deletes files of the new
// name. Any doubt, such as a file that cannot be read, leaves it alone.
func setDamagedAside(gitDir, hash string) bool {
	dir := filepath.Join(gitDir, "objects", hash[:2])
	file := filepath.Join(dir, hash[2:])
	packed, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	sum := sha1.New()
	if len(hash) == 2*sha256.Size {
		sum = sha256.New()
	}
	// The content is in memory, so what fails here is the content's fault.
	if z, err := zlib.NewReader(bytes.NewReader(packed)); err == nil {
		if _, err := io.Copy(sum, z); err == nil && hex.EncodeToString(sum.Sum(nil)) == hash {
			return false
		}
	}
	return os.Rename(file, filepath.Join(dir, "tmp_obj_damaged_"+hash[2:])) == nil
}

// namedHashes names up to three files by their hashes, with the verb.
func namedHashes(hashes []string) string {
	const most = 3
	if len(hashes) == 1 {
		return "file " + hashes[0] + " is"
	}
	if n := len(hashes) - most; n > 0 {
		return fmt.Sprintf("files %s and %d more are", strings.Join(hashes[:most], ", "), n)
	}
	return "files " + strings.Join(hashes, ", ") + " are"
}

// fileRefNames is what follows fileRefPrefix in the refs of gitDir, files
// or not.
func fileRefNames(gitDir string) (map[string]bool, error) {
	code, out, stderr, err := gitExit(gitDir, "for-each-ref", "--format=%(refname)", fileRefPrefix)
	if err != nil {
		return nil, fmt.Errorf("tasker: %w", err)
	}
	if code != 0 {
		return nil, gitFailed("for-each-ref "+fileRefPrefix, code, stderr)
	}
	names := map[string]bool{}
	for _, ref := range strings.Fields(out) {
		names[strings.TrimPrefix(ref, fileRefPrefix)] = true
	}
	return names, nil
}
