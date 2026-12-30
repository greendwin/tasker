// This file is the image steps of tasker sync. The images in use that the
// remote lacks go before the board; once the board is in line, those missing
// here are fetched, and those no longer in use are deleted on the remote and
// here. A step that fails is a warning, and the next sync tries again.
package gitbug

import (
	"context"
	"fmt"
	"maps"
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
	// The text may quote the remote.
	text := strings.ReplaceAll(strings.TrimPrefix(err.Error(), "tasker: "), "\n", " ")
	w := "images: " + render.StripControl(text)
	if !slices.Contains(s.res.Warnings, w) { // the steps before and after the board can fail alike
		s.add(SyncResult{Warnings: []string{w}})
	}
	return nil
}

// sendImages sends the images in use before the board that names them goes.
func (s *syncer) sendImages(ctx context.Context) error {
	s.triedImages = true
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
		func(ctx context.Context) error {
			if s.triedImages {
				return nil
			}
			return s.pushImages(ctx, held, lives)
		},
		func(ctx context.Context) error { return s.fetchImages(ctx, lives) },
		func(ctx context.Context) error {
			if !current {
				return nil
			}
			return s.deleteRemoteImages(ctx, withLife(s.remoteImages, lives, task.ImageDead))
		},
		func(context.Context) error {
			if !current {
				return nil
			}
			dead, err := s.stillDead(withLife(held, lives, task.ImageDead))
			if err != nil {
				return err
			}
			return dropImageRefs(s.objs.gitDir, dead)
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
	return board == s.remoteBoard.String(), nil
}

// withLife is those of hashes that lives gives life, sorted.
func withLife(hashes map[string]bool, lives map[string]task.ImageLife, life task.ImageLife) []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(hashes)), func(h string) bool { return lives[h] != life })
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

// pushImages sends the live ones of held that the remote lacks.
func (s *syncer) pushImages(ctx context.Context, held map[string]bool, lives map[string]task.ImageLife) error {
	if s.remoteImages == nil {
		return nil // not known: the failure to list them is said already
	}
	send := slices.DeleteFunc(withLife(held, lives, task.ImageLive), func(h string) bool { return s.remoteImages[h] })
	var refused refusals
	for hashes := range slices.Chunk(send, maxImageRefspecs) {
		var refspecs []string
		for _, h := range hashes {
			// Without force git leaves a ref there that is something else.
			refspecs = append(refspecs, h+":"+imageRefPrefix+h)
		}
		out, err := s.pushRefs(ctx, nil, refspecs, &refused)
		sent := 0
		for line := range strings.Lines(out) {
			if isNew := strings.HasPrefix(line, "*"); isNew || strings.HasPrefix(line, "=") {
				hash, _, _ := strings.Cut(line[1:], ":")
				s.remoteImages[strings.TrimSpace(hash)] = true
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

// deleteRemoteImages deletes on the remote those of hashes that are still dead.
func (s *syncer) deleteRemoteImages(ctx context.Context, hashes []string) error {
	hashes, err := s.withoutOthers(hashes)
	if err != nil {
		return err
	}
	var refused refusals
	for chunk := range slices.Chunk(hashes, maxImageRefspecs) {
		dead, err := s.stillDead(chunk)
		if err != nil {
			return err
		}
		if len(dead) == 0 {
			continue
		}
		var leases, refspecs []string
		for _, h := range dead {
			// The lease keeps a ref that no longer points at the image.
			leases = append(leases, "--force-with-lease="+imageRefPrefix+h+":"+h)
			refspecs = append(refspecs, ":"+imageRefPrefix+h)
		}
		if _, err := s.pushRefs(ctx, leases, refspecs, &refused); err != nil {
			return err
		}
	}
	return refused.err(s.remote + " refused to delete ")
}

// pushRefs pushes image refspecs and returns git's porcelain output. Refs the
// remote refused are added to refused and are no error: the others landed.
func (s *syncer) pushRefs(ctx context.Context, options, refspecs []string, refused *refusals) (string, error) {
	args := []string{"push", "--porcelain", "--no-verify"}
	if s.progress {
		args = append(args, "--progress")
	}
	args = append(append(args, options...), "--end-of-options", s.remote)
	out, err := gitNet(ctx, s.objs.gitDir, s.io, append(args, refspecs...)...)
	if err == nil {
		return out, nil
	}
	if lines := pushRefusals(out); lines != "" {
		refused.add(lines)
		return out, nil
	}
	return out, netFailed(s.remote, err)
}

// refusals is the refs a remote refused: how many, and the different reasons.
type refusals struct {
	n       int
	reasons []string
}

// add takes lines of pushRefusals: "!", the refspec and the reason, by tabs.
func (r *refusals) add(lines string) {
	for line := range strings.Lines(lines) {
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

// fetchImages fetches the live images of the remote that are missing here.
func (s *syncer) fetchImages(ctx context.Context, lives map[string]task.ImageLife) error {
	live := withLife(s.remoteImages, lives, task.ImageLive)
	if len(live) == 0 {
		return nil
	}
	// git fetch overwrites a ref at a blob even without force, so any ref of
	// that name, an image or not, is left out.
	taken, err := imageRefNames(s.objs.gitDir)
	if err != nil {
		return err
	}
	missing, err := s.withoutOthers(slices.DeleteFunc(live, func(h string) bool { return taken[h] }))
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
