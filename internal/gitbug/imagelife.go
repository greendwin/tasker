// This file decides which images are still needed. What it calls dead is
// deleted here and on the remote, so every doubt ends in live or unknown.
package gitbug

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/git-bug/git-bug/entities/bug"
	"github.com/git-bug/git-bug/repository"

	"github.com/greendwin/tasker/internal/task"
)

// duringImageLives, when set, is called once ImageLives has read the board and
// before it checks that the board did not move. Tests only.
var duringImageLives func()

// ImageLives is what the board says of each of hashes at the time now. An
// image is live while a task that is not closed names it, and for
// task.ImageKept after its last use; when no task on the board names it by
// then, it is spare instead. So is an image that only a task this tasker cannot
// read names: a tasker that reads it sends the image. It is unknown when no
// board commit ever named it, as another clone may be about to send the one
// that does. While the board has a task this tasker cannot read, which may name
// any image, or when the board moved meanwhile, unknown stands for dead too.
func (r *Repo) ImageLives(hashes []string, now time.Time) (map[string]task.ImageLife, error) {
	return r.imageLives(hashes, now, false)
}

// ImageLivesToShow is ImageLives for a view, which cannot wait for a search of
// the board's history: an image whose tasks were all closed longer than
// task.ImageKept ago, and which was put on them before that, is dead by that
// alone. It misses that another task named the image since, so nothing may be
// deleted by it.
func (r *Repo) ImageLivesToShow(hashes []string, now time.Time) (map[string]task.ImageLife, error) {
	return r.imageLives(hashes, now, true)
}

func (r *Repo) imageLives(hashes []string, now time.Time, toShow bool) (map[string]task.ImageLife, error) {
	ctx := context.Background()
	lives := make(map[string]task.ImageLife, len(hashes))
	for _, h := range hashes {
		lives[h] = task.ImageUnknown
	}
	tip, _, err := r.board.ref.tip(ctx)
	if err != nil || tip == "" || len(hashes) == 0 {
		return lives, err
	}
	snaps, unreadable, err := r.Snapshots()
	if err != nil {
		return nil, err
	}
	closedOn := map[string][]string{} // the closed tasks that name an image
	recent := map[string]bool{}       // images with a record there that is not old for sure
	for _, s := range snaps {
		for h := range lives {
			switch {
			case !isFullHash(h) || !namesImage(s.Labels, h):
			case s.Closed:
				closedOn[h] = append(closedOn[h], s.ID)
				recent[h] = recent[h] || !addedLongAgo(s.Labels, h, now)
			default:
				lives[h] = task.ImageLive
			}
		}
	}
	j, err := r.newJournalReader(ctx)
	if err != nil {
		return nil, err
	}
	var dead []string
	for h, life := range lives {
		if life == task.ImageLive || !isFullHash(h) {
			continue
		}
		used, known, err := r.lastImageUse(j, tip, h, closedOn[h], now, toShow && !recent[h])
		switch {
		case err != nil:
			return nil, err
		case !known:
		case now.Sub(used) > task.ImageKept:
			dead = append(dead, h)
		case len(closedOn[h]) == 0:
			lives[h] = task.ImageSpare
		default:
			lives[h] = task.ImageLive
		}
	}
	if duringImageLives != nil {
		duringImageLives()
	}
	after, _, err := r.board.ref.tip(ctx)
	if err != nil {
		return nil, err
	}
	if len(unreadable) == 0 && after == tip {
		for _, h := range dead {
			lives[h] = task.ImageDead
		}
	}
	return lives, nil
}

// namesImage reports whether an image record among labels holds hash, one that
// does not parse included: a newer tasker may read it.
func namesImage(labels []string, hash string) bool {
	for _, l := range labels {
		if strings.HasPrefix(l, task.ImagePrefix) && strings.Contains(l, hash) {
			return true
		}
	}
	return false
}

// addedLongAgo reports whether every record among labels that holds hash can be
// read and is older than task.ImageKept.
func addedLongAgo(labels []string, hash string, now time.Time) bool {
	for _, l := range labels {
		if !namesImage([]string{l}, hash) {
			continue
		}
		if im, ok := task.ParseImage(l); !ok || now.Sub(im.Added) <= task.ImageKept {
			return false
		}
	}
	return true
}

// lastImageUse is the last moment an image no open task names was in use: the
// later of the last board commit that added or removed its name, a deleted
// task's included, and the last closing or reopening of each task of closedOn,
// which name it. known is false when no commit named it or a closing cannot be
// told. A closing recent enough to keep the image is the answer by itself: the
// search of the board's history takes long, and sync asks about every image.
// With closingsOnly an older one is too.
func (r *Repo) lastImageUse(j *journalReader, tip repository.Hash, hash string, closedOn []string, now time.Time, closingsOnly bool) (used time.Time, known bool, err error) {
	for _, id := range closedOn {
		at, ok := j.task(id).lastStatusChange()
		if !ok {
			return time.Time{}, false, nil
		}
		if at.After(used) {
			used = at
		}
	}
	if len(closedOn) > 0 && (closingsOnly || now.Sub(used) <= task.ImageKept) {
		return used, true, nil
	}
	named, known, err := r.imageNamedAt(tip, hash)
	if err != nil || !known {
		return time.Time{}, false, err
	}
	if named.After(used) {
		used = named
	}
	return used, true, nil
}

// imageNamedAt is the time of the latest commit below tip that added hash to
// the board's files or took it off; ok is false when none did. All of them are
// compared, as the clocks of the machines that wrote them may disagree with
// the order git log lists them in.
func (r *Repo) imageNamedAt(tip repository.Hash, hash string) (at time.Time, ok bool, err error) {
	// The options shield the answer from the user's git config; -m shows a
	// merge against each parent.
	code, out, stderr, err := gitExit(r.board.ref.gitDir, "-c", "log.diffMerges=separate", "log", "-m", "--root",
		"--no-color", "--no-renames", "--no-follow", "--no-textconv", "--no-show-signature",
		"--format=%ct", "-S"+hash, tip.String(), "--")
	if err != nil {
		return time.Time{}, false, fmt.Errorf("tasker: searching the board for an image: %w", err)
	}
	if code != 0 {
		return time.Time{}, false, gitFailed("log -S"+hash, code, stderr)
	}
	for line := range strings.Lines(out) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		secs, err := strconv.ParseInt(line, 10, 64)
		if err != nil {
			return time.Time{}, false, fmt.Errorf("tasker: unexpected git log line %q", line)
		}
		if t := time.Unix(secs, 0); !ok || t.After(at) {
			at, ok = t, true
		}
	}
	return at, ok, nil
}

// lastStatusChange is the latest time the task was closed or reopened. Every
// such operation counts, whatever the state before it: of two clones that each
// closed the task, the second closed a closed one once merged. ok is false when
// there is none, or t is nil: a task that cannot be read.
func (t *replayedTask) lastStatusChange() (at time.Time, ok bool) {
	if t == nil {
		return time.Time{}, false
	}
	for _, op := range t.ops {
		if _, status := op.(*bug.SetStatusOperation); !status {
			continue
		}
		if !ok || op.Time().After(at) {
			at, ok = op.Time(), true
		}
	}
	return at, ok
}
