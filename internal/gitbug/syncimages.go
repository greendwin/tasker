// This file is the image steps of tasker sync. The images that tickets of the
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

// maxImageRefspecs is how many images one git command names. Windows bounds
// the length of a command line.
const maxImageRefspecs = 100

// imageStep runs one image step. A failure becomes a warning; the only error
// is ErrSyncInterrupted, when the context cut the images short.
func (s *syncer) imageStep(ctx context.Context, step func(context.Context) error) error {
	if s.imageLives == nil {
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
	s.warnImages(strings.TrimPrefix(err.Error(), "tasker: "))
	return nil
}

// warnImages adds a warning about images, once: the steps before and after the
// board can fail alike. The text may quote the remote.
func (s *syncer) warnImages(text string) {
	w := "images: " + render.StripControl(strings.ReplaceAll(text, "\n", " "))
	if !slices.Contains(s.res.Warnings, w) {
		s.add(SyncResult{Warnings: []string{w}})
	}
}

// sendImages sends the images the board names before the board goes.
func (s *syncer) sendImages(ctx context.Context) error {
	held, err := imageRefs(s.objs.gitDir)
	if err != nil || len(held) == 0 {
		return err
	}
	if s.remoteImages == nil {
		if _, err := s.listRemoteImages(ctx); err != nil {
			return err
		}
	}
	lacking := slices.DeleteFunc(slices.Sorted(maps.Keys(held)), func(h string) bool { return s.remoteImages[h] })
	if len(lacking) == 0 {
		return nil
	}
	lives, err := s.imageLives(lacking)
	if err != nil {
		return err
	}
	return s.pushImages(ctx, held, lives)
}

// finishImages runs the image steps that follow the board's last round.
func (s *syncer) finishImages(ctx context.Context) error {
	var held map[string]bool
	var lives map[string]task.ImageLife // nil, so that nothing moves, until it is known
	var current bool
	for _, step := range []func(context.Context) error{
		func(context.Context) (err error) {
			held, err = imageRefs(s.objs.gitDir)
			return err
		},
		func(ctx context.Context) (err error) {
			if current, err = s.listRemoteImages(ctx); err != nil {
				return err
			}
			all := maps.Clone(s.remoteImages)
			maps.Copy(all, held)
			if len(all) > 0 {
				lives, err = s.imageLives(slices.Sorted(maps.Keys(all)))
			}
			return err
		},
		// Again: another clone may have deleted some while the board went.
		func(ctx context.Context) error { return s.pushImages(ctx, held, lives) },
		func(ctx context.Context) error { return s.fetchImages(ctx, lives) },
		func(ctx context.Context) error {
			if !current {
				return nil
			}
			return s.deleteImages(ctx, held, lives)
		},
	} {
		if err := s.imageStep(ctx, step); err != nil {
			return err
		}
	}
	return nil
}

// listRemoteImages reads which images the remote holds into s.remoteImages.
// current is whether its board is still the one this sync left there: when it
// moved on, someone may use an old image again, and nothing may be deleted.
func (s *syncer) listRemoteImages(ctx context.Context) (current bool, err error) {
	s.remoteImages = nil
	out, err := gitNet(ctx, s.objs.gitDir, s.io, "ls-remote", "--quiet", "--end-of-options", s.remote,
		boardRefName, imageRefPrefix+"*")
	if err != nil {
		return false, netFailed(s.remote, err)
	}
	s.remoteImages = map[string]bool{}
	board := ""
	for line := range strings.Lines(out) {
		f := strings.Fields(line)
		switch {
		case len(f) != 2:
		case f[1] == boardRefName:
			board = f[0]
		case isFullHash(f[0]) && f[1] == imageRefPrefix+f[0]:
			s.remoteImages[f[0]] = true
		}
	}
	return board != "" && board == s.remoteBoard.String(), nil
}

// withLife is those of hashes that lives gives one of life, sorted.
func withLife(hashes map[string]bool, lives map[string]task.ImageLife, life ...task.ImageLife) []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(hashes)), func(h string) bool { return !slices.Contains(life, lives[h]) })
}

// stillDead asks again which of hashes are dead. It comes right before their
// deletion: a task may start to use an image again at any time.
func (s *syncer) stillDead(hashes []string) ([]string, error) {
	if len(hashes) == 0 {
		return nil, nil
	}
	lives, err := s.imageLives(hashes)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(hashes), func(h string) bool { return lives[h] != task.ImageDead }), nil
}

// pushImages sends the live ones of held that the remote lacks. A spare one is
// not sent: whoever took it off its ticket before a sync did not publish it. One
// that did not land is not offered again in this sync.
func (s *syncer) pushImages(ctx context.Context, held map[string]bool, lives map[string]task.ImageLife) error {
	if s.remoteImages == nil {
		return nil // not known: the failure to list them is said already
	}
	send := slices.DeleteFunc(withLife(held, lives, task.ImageLive), func(h string) bool { return s.remoteImages[h] || s.unsentImages[h] })
	var refused refusals
	for hashes := range slices.Chunk(send, maxImageRefspecs) {
		var refspecs []string
		for _, h := range hashes {
			// Without force git leaves a ref there that is something else.
			refspecs = append(refspecs, h+":"+imageRefPrefix+h)
			s.unsentImages[h] = true // until it is known to be there
		}
		out, err := s.pushRefs(ctx, nil, refspecs)
		refused.add(slices.Collect(strings.Lines(pushRefusals(out))))
		sent := 0
		for line := range strings.Lines(out) {
			if isNew := strings.HasPrefix(line, "*"); isNew || strings.HasPrefix(line, "=") {
				hash, _, _ := strings.Cut(line[1:], ":")
				hash = strings.TrimSpace(hash)
				s.remoteImages[hash] = true
				delete(s.unsentImages, hash)
				if isNew {
					sent++
				}
			}
		}
		s.add(SyncResult{ImagesSent: sent})
		if err != nil {
			return err
		}
	}
	return refused.err(s.remote + " refused ")
}

// deleteImages deletes the images that are still dead, on the remote and then
// here. Another clone may start to use one at any time, and only the remote's
// board tells: each deletion follows a look at it, and none does once it has
// moved on. The next sync decides then.
func (s *syncer) deleteImages(ctx context.Context, held map[string]bool, lives map[string]task.ImageLife) error {
	onRemote, err := s.withoutOthers(withLife(s.remoteImages, lives, task.ImageDead))
	if err != nil {
		return err
	}
	onlyHere := slices.DeleteFunc(withLife(held, lives, task.ImageDead), func(h string) bool { return s.remoteImages[h] })
	var refused refusals
	for chunk := range slices.Chunk(onRemote, maxImageRefspecs) {
		dead, err := s.stillDead(chunk)
		if err != nil {
			return err
		}
		if len(dead) == 0 {
			continue
		}
		moved, err := s.deleteOnRemote(ctx, dead, &refused)
		if err != nil {
			return err
		}
		if moved {
			return refused.err(s.remote + " refused to delete ")
		}
		if err := s.deleteHere(ctx, slices.DeleteFunc(dead, func(h string) bool { return !held[h] })); err != nil {
			return err
		}
	}
	if len(onlyHere) > 0 {
		current, err := s.listRemoteImages(ctx)
		if err != nil {
			return err
		}
		if current {
			if err := s.deleteHere(ctx, onlyHere); err != nil {
				return err
			}
		}
	}
	return refused.err(s.remote + " refused to delete ")
}

// deleteOnRemote deletes the images on the remote in one atomic push that also
// expects the remote's board where this sync left it; moved is whether it is
// elsewhere, and then nothing was deleted. The board itself cannot move by it:
// the push names the very commit it expects there.
func (s *syncer) deleteOnRemote(ctx context.Context, hashes []string, refused *refusals) (moved bool, err error) {
	board := s.remoteBoard.String()
	options := []string{"--atomic", "--force-with-lease=" + boardRefName + ":" + board}
	refspecs := []string{board + ":" + boardRefName}
	for _, h := range hashes {
		// The lease keeps a ref that no longer points at the image.
		options = append(options, "--force-with-lease="+imageRefPrefix+h+":"+h)
		refspecs = append(refspecs, ":"+imageRefPrefix+h)
	}
	out, err := s.pushRefs(ctx, options, refspecs)
	if err != nil {
		return false, err
	}
	var images []string
	for line := range strings.Lines(pushRefusals(out)) {
		if !strings.Contains(line, ":"+boardRefName+"\t") {
			images = append(images, line)
		} else if strings.Contains(line, "stale info") {
			return true, nil
		}
	}
	refused.add(images)
	return false, nil
}

// deleteHere deletes the refs here of those of hashes that are still dead.
func (s *syncer) deleteHere(ctx context.Context, hashes []string) error {
	dead, err := s.stillDead(hashes)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return dropImageRefs(s.objs.gitDir, dead)
}

// pushRefs pushes image refspecs and returns git's porcelain output. Refs the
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

// refusals is the refs a remote refused: how many, and the different reasons.
type refusals struct {
	n       int
	reasons []string
}

// add takes lines of pushRefusals: "!", the refspec and the reason, by tabs.
func (r *refusals) add(lines []string) {
	for _, line := range lines {
		r.n++
		reason := strings.TrimSpace(line[strings.LastIndexByte(line, '\t')+1:])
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
	return fmt.Errorf("tasker: %s%s: %s", what, counted(r.n, "image", "images"), strings.Join(r.reasons, "; "))
}

// fetchImages fetches the images of the remote that are missing here and live,
// or spare: an undo here may want one.
func (s *syncer) fetchImages(ctx context.Context, lives map[string]task.ImageLife) error {
	kept := withLife(s.remoteImages, lives, task.ImageLive, task.ImageSpare)
	if len(kept) == 0 {
		return nil
	}
	// git fetch overwrites a ref at a blob even without force, so any ref of
	// that name, an image or not, is left out.
	taken, err := imageRefNames(s.objs.gitDir)
	if err != nil {
		return err
	}
	missing, err := s.withoutOthers(slices.DeleteFunc(kept, func(h string) bool { return taken[h] }))
	if err != nil {
		return err
	}
	for hashes := range slices.Chunk(missing, maxImageRefspecs) {
		args := []string{"fetch", "--quiet", "--no-write-fetch-head", "--no-tags",
			"--no-recurse-submodules", "--refmap=", "--end-of-options", s.remote}
		for _, h := range hashes {
			args = append(args, imageRefPrefix+h+":"+imageRefPrefix+h)
		}
		_, fetchErr := gitNet(ctx, s.objs.gitDir, s.io, args...)
		// A fetch that failed may have landed some.
		received, err := s.keepFetched(hashes)
		s.add(SyncResult{ImagesReceived: received})
		if fetchErr != nil {
			return netFailed(s.remote, fetchErr)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// keepFetched counts the images among hashes just fetched, and drops the refs
// that turned out not to be at a blob.
func (s *syncer) keepFetched(hashes []string) (images int, err error) {
	names, err := imageRefNames(s.objs.gitDir)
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
			images++
		default:
			drop.WriteString("option no-deref\ndelete " + imageRefPrefix + h + " " + h + "\n")
		}
	}
	if drop.Len() > 0 {
		if err := updateRefs(s.objs.gitDir, drop.String()); err != nil {
			return images, fmt.Errorf("tasker: deleting refs that are no images: %w", err)
		}
	}
	return images, nil
}

// withoutOthers is hashes without those known here as another kind of object:
// a ref at one is no image, whatever a ticket says of it.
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

// mendImages deletes the image refs whose object is gone, as git fetches
// nothing while one exists; mended is whether there were any. Such a ref holds
// nothing, and an image still in use is fetched again later in the sync.
//
// A damaged object is set aside first, and is gone then. One that git cannot
// reach may be the only copy of an image, so its ref stays, and outOfReach is
// set. git says missing of both: an object counts as gone only when every
// place it could be in can be read.
func (s *syncer) mendImages() (mended, outOfReach bool, err error) {
	gitDir := s.objs.gitDir
	code, out, stderr, err := gitExit(gitDir, "for-each-ref", "--format=%(objectname) %(refname)", imageRefPrefix)
	if err != nil {
		return false, false, fmt.Errorf("tasker: %w", err)
	}
	if code != 0 {
		return false, false, gitFailed("for-each-ref "+imageRefPrefix, code, stderr)
	}
	var named []string
	for line := range strings.Lines(out) {
		if f := strings.Fields(line); len(f) == 2 && isFullHash(f[0]) && f[1] == imageRefPrefix+f[0] {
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
			drop.WriteString("option no-deref\ndelete " + imageRefPrefix + h + " " + h + "\n")
		}
	}
	if drop.Len() > 0 {
		if err := updateRefs(gitDir, drop.String()); err != nil {
			return false, false, fmt.Errorf("tasker: deleting refs of lost images: %w", err)
		}
	}
	said := len(s.res.Warnings)
	defer func() { s.mended = append(s.mended, s.res.Warnings[said:]...) }()
	again := "; sync fetches what is still in use and on " + s.remote
	if lost > 0 {
		s.warnImages("the data of " + counted(lost, "image was", "images were") + " missing here" + again)
	}
	if len(damaged) > 0 {
		s.warnImages("the data of " + namedHashes(damaged) + " damaged here" + again)
	}
	if len(unread) > 0 {
		s.warnImages("the data of " + namedHashes(unread) + " out of reach: " + strings.TrimSpace(why))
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
	data, err := os.ReadFile(filepath.Join(dir, "info", "alternates"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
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
		return nil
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
			if err := readable(filepath.Join(dir, name+".idx")); err != nil {
				return err
			}
		}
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
		file := filepath.Join(dir, hash[:2], hash[2:])
		if _, err := os.Lstat(file); err == nil {
			return errors.New(file + " is there, but git does not find it")
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// setDamagedAside renames the file of an object whose content is not that of
// the object, and reports whether it did. Nobody can use it, git writes the
// object anew only without it, and a gc deletes files of the new name after
// two weeks. Any doubt, such as a file that cannot be read, leaves it alone.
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

// namedHashes names up to three images by their hashes, with the verb.
func namedHashes(hashes []string) string {
	const most = 3
	if len(hashes) == 1 {
		return "image " + hashes[0] + " is"
	}
	if n := len(hashes) - most; n > 0 {
		return fmt.Sprintf("images %s and %d more are", strings.Join(hashes[:most], ", "), n)
	}
	return "images " + strings.Join(hashes, ", ") + " are"
}

// imageRefNames is what follows imageRefPrefix in the refs of gitDir, images
// or not.
func imageRefNames(gitDir string) (map[string]bool, error) {
	code, out, stderr, err := gitExit(gitDir, "for-each-ref", "--format=%(refname)", imageRefPrefix)
	if err != nil {
		return nil, fmt.Errorf("tasker: %w", err)
	}
	if code != 0 {
		return nil, gitFailed("for-each-ref "+imageRefPrefix, code, stderr)
	}
	names := map[string]bool{}
	for _, ref := range strings.Fields(out) {
		names[strings.TrimPrefix(ref, imageRefPrefix)] = true
	}
	return names, nil
}
