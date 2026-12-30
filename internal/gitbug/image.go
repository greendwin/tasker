// This file stores the data of images beside the board: each is a git blob
// held by a ref of its own, refs/tasker/images/<blob hash>. The ref points at
// the blob and at no commit, so git log --all and a plain clone skip it.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/git-bug/git-bug/entities/bug"

	"github.com/greendwin/tasker/internal/picture"
)

// imageRefPrefix starts the name of every image ref.
const imageRefPrefix = "refs/" + boardRefNamespace + "/images/"

// StoreImage stores data as an image and returns its hash. Storing the same
// data again is no error.
func (r *Repo) StoreImage(data []byte) (hash string, err error) {
	h, err := r.git.StoreData(context.Background(), data)
	if err != nil {
		return "", fmt.Errorf("tasker: storing an image: %w", err)
	}
	return h.String(), r.HoldImage(h.String())
}

// HoldImage makes the ref that keeps the image, whose data is here already. A
// ref of that name that is no image's is left as it is, and is an error.
func (r *Repo) HoldImage(hash string) error {
	if !isFullHash(hash) {
		return badImageHash(hash)
	}
	gitDir := r.board.ref.gitDir
	code, kind, stderr, err := gitExit(gitDir, "cat-file", "-t", hash)
	if err != nil {
		return fmt.Errorf("tasker: %w", err)
	}
	if code != 0 {
		return gitFailed("cat-file -t "+hash, code, stderr)
	}
	if kind = strings.TrimSpace(kind); kind != "blob" {
		return fmt.Errorf("tasker: %s is a %s, not an image", hash, kind)
	}
	ref := imageRefPrefix + hash
	code, _, stderr, err = gitExit(gitDir, "update-ref", ref, hash, strings.Repeat("0", len(hash)))
	if err != nil {
		return fmt.Errorf("tasker: %w", err)
	}
	if code == 0 {
		return nil
	}
	// It may be there already.
	if held, err := imageRefs(gitDir); err != nil || held[hash] {
		return err
	}
	return gitFailed("update-ref "+ref, code, stderr)
}

// ErrImageTooLarge is ReadImageData's refusal of an image larger than
// picture.MaxStored: what a sync fetched was not measured before.
var ErrImageTooLarge = errors.New("tasker: the image is too large")

// ReadImageData is the data of an image. The git binary reads it: another
// process may have packed or fetched it since this Repo was opened. It reads any
// blob of the repository, held by an image ref or not. A hash can come from
// someone else's ticket, so before showing or sending the data a caller checks
// that ImageRefs has it.
func (r *Repo) ReadImageData(hash string) ([]byte, error) {
	if !isFullHash(hash) {
		return nil, badImageHash(hash)
	}
	read := func(what string) (string, error) {
		code, out, stderr, err := gitExit(r.board.ref.gitDir, "cat-file", what, hash)
		if err != nil {
			return "", fmt.Errorf("tasker: %w", err)
		}
		if code != 0 {
			return "", gitFailed("cat-file "+what+" "+hash, code, stderr)
		}
		return out, nil
	}
	out, err := read("-s")
	if err != nil {
		return nil, err
	}
	size, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("tasker: the size of an image: %w", err)
	}
	if size > picture.MaxStored {
		return nil, ErrImageTooLarge
	}
	if out, err = read("blob"); err != nil {
		return nil, err
	}
	return []byte(out), nil
}

// ImageRefs is the hashes of the images held here.
func (r *Repo) ImageRefs() (map[string]bool, error) { return imageRefs(r.board.ref.gitDir) }

// DropImages deletes the refs of the images, those that are held here. git
// frees the space itself, at a later gc.
func (r *Repo) DropImages(hashes []string) error { return dropImageRefs(r.board.ref.gitDir, hashes) }

// LabelsEver is every label starting with prefix that the task's history ever
// added, held now or not, in the order they were first added.
func (r *Repo) LabelsEver(id, prefix string) ([]string, error) {
	_, now, err := r.toWrite(context.Background(), id)
	if err != nil {
		return nil, err
	}
	var labels []string
	for _, op := range now.Operations {
		change, ok := op.(*bug.LabelChangeOperation)
		if !ok {
			continue
		}
		for _, l := range change.Added {
			if s := l.String(); strings.HasPrefix(s, prefix) && !slices.Contains(labels, s) {
				labels = append(labels, s)
			}
		}
	}
	return labels, nil
}

// HasRemote reports whether the repository has any remote to sync with.
func (r *Repo) HasRemote() (bool, error) {
	cfg, err := loadConfig(r.board.ref.configDir)
	if err != nil {
		return false, err
	}
	return len(cfg.Subsections("remote")) > 0, nil
}

// imageRefs is the hashes of the images held in gitDir. A ref not named by the
// blob it points at is not tasker's and is left out.
func imageRefs(gitDir string) (map[string]bool, error) {
	code, out, stderr, err := gitExit(gitDir, "for-each-ref", "--format=%(objectname) %(objecttype) %(refname)", imageRefPrefix)
	if err != nil {
		return nil, fmt.Errorf("tasker: %w", err)
	}
	if code != 0 {
		return nil, gitFailed("for-each-ref "+imageRefPrefix, code, stderr)
	}
	held := map[string]bool{}
	for line := range strings.Lines(out) {
		f := strings.Fields(line)
		if len(f) == 3 && f[1] == "blob" && isFullHash(f[0]) && f[2] == imageRefPrefix+f[0] {
			held[f[0]] = true
		}
	}
	return held, nil
}

// dropImageRefs deletes the refs of hashes that imageRefs lists, all or none.
func dropImageRefs(gitDir string, hashes []string) error {
	if len(hashes) == 0 {
		return nil
	}
	held, err := imageRefs(gitDir)
	if err != nil {
		return err
	}
	var cmds strings.Builder
	for _, h := range hashes {
		if !held[h] {
			continue
		}
		delete(held, h) // git refuses the same ref twice
		// no-deref: a symbolic ref goes itself, not the ref it names.
		cmds.WriteString("option no-deref\ndelete " + imageRefPrefix + h + " " + h + "\n")
	}
	if cmds.Len() == 0 {
		return nil
	}
	if err := updateRefs(gitDir, cmds.String()); err != nil {
		return fmt.Errorf("tasker: deleting image refs: %w", err)
	}
	return nil
}

// isFullHash accepts a whole lower-case hash of either git hash size. Hashes
// come from other people's boards and go on git command lines.
func isFullHash(s string) bool {
	return (len(s) == 40 || len(s) == 64) && strings.Trim(s, "0123456789abcdef") == ""
}

func badImageHash(hash string) error {
	return fmt.Errorf("tasker: not an image hash: %q", hash)
}
