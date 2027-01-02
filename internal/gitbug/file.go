// This file stores the data of files beside the board: each is a git blob
// held by a ref of its own, refs/tasker/files/<blob hash>. The ref points at
// the blob and at no commit, so git log --all and a plain clone skip it.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/greendwin/tasker/internal/gitbug/engine/entities/bug"

	"github.com/greendwin/tasker/internal/task"
)

// fileRefPrefix starts the name of every file ref.
const fileRefPrefix = "refs/" + boardRefNamespace + "/files/"

// StoreFile stores data as a file and returns its hash. Storing the same
// data again is no error.
func (r *Repo) StoreFile(data []byte) (hash string, err error) {
	h, err := r.git.StoreData(context.Background(), data)
	if err != nil {
		return "", fmt.Errorf("tasker: storing a file: %w", err)
	}
	return h.String(), r.HoldFile(h.String())
}

// HoldFile makes the ref that keeps the file, whose data is here already. A
// ref of that name that is no file's is left as it is, and is an error.
func (r *Repo) HoldFile(hash string) error {
	if !isFullHash(hash) {
		return badFileHash(hash)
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
		return fmt.Errorf("tasker: %s is a %s, not a file", hash, kind)
	}
	ref := fileRefPrefix + hash
	code, _, stderr, err = gitExit(gitDir, "update-ref", ref, hash, strings.Repeat("0", len(hash)))
	if err != nil {
		return fmt.Errorf("tasker: %w", err)
	}
	if code == 0 {
		return nil
	}
	// It may be there already.
	if held, _, err := fileRefs(gitDir); err != nil || held[hash] {
		return err
	}
	return gitFailed("update-ref "+ref, code, stderr)
}

// ErrFileTooLarge is ReadFileData's refusal of a file larger than its limit:
// what a sync fetched was not measured before.
var ErrFileTooLarge = errors.New("tasker: the file is too large")

// ReadFileData is the data of a file of at most limit bytes. The git binary reads it: another
// process may have packed or fetched it since this Repo was opened. It reads any
// blob of the repository, held by a file ref or not. A hash can come from
// someone else's ticket, so before showing or sending the data a caller checks
// that FileRefs has it.
func (r *Repo) ReadFileData(hash string, limit int64) ([]byte, error) {
	if !isFullHash(hash) {
		return nil, badFileHash(hash)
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
		return nil, fmt.Errorf("tasker: the size of a file: %w", err)
	}
	if size > limit {
		return nil, ErrFileTooLarge
	}
	if out, err = read("blob"); err != nil {
		return nil, err
	}
	return []byte(out), nil
}

// FileRefs is the files held here: the size in bytes of each, by its hash.
// One whose data git does not find is not among them.
func (r *Repo) FileRefs() (map[string]int64, error) {
	held, _, err := fileRefSizes(r.board.ref.gitDir)
	return held, err
}

// DropFiles deletes the refs of the files, those that are held here. git
// frees the space itself, at a later gc. board is the commit of the board by
// which the caller chose them; it is ErrBoardMoved, and all stay, when the
// board is elsewhere by now, as an attach may have landed.
func (r *Repo) DropFiles(hashes []string, board string) error {
	if len(hashes) == 0 {
		return nil
	}
	if board == "" {
		return errors.New("tasker: deleting files needs the board they were chosen by")
	}
	err := dropFileRefs(r.board.ref.gitDir, hashes, board)
	if err != nil {
		if tip, tipErr := r.BoardTip(); tipErr == nil && tip != board {
			return ErrBoardMoved
		}
	}
	return err
}

// FileUses is what the board makes of the files its tickets name. When the
// board moved meanwhile it is not settled: a ticket may use a file again.
func (r *Repo) FileUses() (task.FileUses, error) {
	ctx := context.Background()
	tip, _, err := r.board.ref.tip(ctx)
	if err != nil {
		return task.FileUses{}, err
	}
	snaps, unreadable, err := r.Snapshots()
	if err != nil {
		return task.FileUses{}, err
	}
	if r.duringFileUses != nil {
		r.duringFileUses()
	}
	after, _, err := r.board.ref.tip(ctx)
	if err != nil {
		return task.FileUses{}, err
	}
	uses := task.UsesOf(snaps, len(unreadable))
	uses.Settled = uses.Settled && after == tip
	return uses, nil
}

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
	return len(remotesWithURL(cfg)) > 0, nil
}

// fileRefs is the hashes of the files held in gitDir. broken is whether there
// are refs besides whose object git does not find: those files are left out.
func fileRefs(gitDir string) (held map[string]bool, broken bool, err error) {
	sizes, broken, err := fileRefSizes(gitDir)
	if err != nil {
		return nil, false, err
	}
	held = make(map[string]bool, len(sizes))
	for h := range sizes {
		held[h] = true
	}
	return held, broken, nil
}

// fileRefSizes is the size of each file held in gitDir. A ref not named by the
// blob it points at is not tasker's and is left out. broken is as in fileRefs.
// The refs are listed before their objects are asked for: git lists none at all
// with their sizes when it does not find one.
func fileRefSizes(gitDir string) (held map[string]int64, broken bool, err error) {
	named, err := lenientFileRefs(gitDir)
	if err != nil || len(named) == 0 {
		return nil, false, err
	}
	out, err := gitRun(gitDir, strings.Join(named, "\n")+"\n", "cat-file", "--batch-check=%(objectname) %(objecttype) %(objectsize)")
	if err != nil {
		return nil, false, fmt.Errorf("tasker: %w", err)
	}
	held = map[string]int64{}
	for line := range strings.Lines(out) {
		f := strings.Fields(line)
		switch {
		case len(f) == 2 && f[1] == "missing":
			broken = true
		case len(f) == 3 && f[1] == "blob":
			if held[f[0]], err = strconv.ParseInt(f[2], 10, 64); err != nil {
				return nil, false, fmt.Errorf("tasker: the size of a file: %w", err)
			}
		}
	}
	return held, broken, nil
}

// dropFileRefs deletes the refs of hashes that fileRefs lists, all or none, and
// those whose object is lost, which fileRefs leaves out. It fails, and deletes
// none, when the board is not at the commit board by then.
func dropFileRefs(gitDir string, hashes []string, board string) error {
	if len(hashes) == 0 {
		return nil
	}
	refs, err := lenientFileRefs(gitDir)
	if err != nil {
		return err
	}
	held := map[string]bool{}
	for _, h := range refs {
		if slices.Contains(hashes, h) {
			held[h] = true
		}
	}
	if len(held) == 0 {
		return nil
	}
	err = objectSizes(gitDir, nil, func(w io.Writer) error {
		for _, h := range refs {
			if _, err := io.WriteString(w, h+"\n"); err != nil {
				return err
			}
		}
		return nil
	}, func(hash, kind string, _ int64) {
		if kind != "blob" {
			delete(held, hash) // no file's
		}
	})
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
		cmds.WriteString("option no-deref\ndelete " + fileRefPrefix + h + " " + h + "\n")
	}
	if cmds.Len() == 0 {
		return nil
	}
	cmds.WriteString("verify " + boardRefName + " " + board + "\n")
	if err := updateRefs(gitDir, cmds.String()); err != nil {
		return fmt.Errorf("tasker: deleting file refs: %w", err)
	}
	return nil
}

// isFullHash accepts a whole lower-case hash of either git hash size. Hashes
// come from other people's boards and go on git command lines.
func isFullHash(s string) bool {
	return (len(s) == 40 || len(s) == 64) && strings.Trim(s, "0123456789abcdef") == ""
}

func badFileHash(hash string) error {
	return fmt.Errorf("tasker: not a file hash: %q", hash)
}
