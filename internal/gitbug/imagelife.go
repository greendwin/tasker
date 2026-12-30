// This file decides which files are still needed. What it calls dead is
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

// duringFileLives, when set, is called once FileLives has read the board and
// before it checks that the board did not move. Tests only.
var duringFileLives func()

// FileLives is what the board says of each of hashes at the time now. An
// file is live while a task that is not closed names it, and for
// task.FileKept after its last use; when no task on the board names it by
// then, it is spare instead. So is a file that only a task this tasker cannot
// read names: a tasker that reads it sends the file. It is unknown when no
// board commit ever named it, as another clone may be about to send the one
// that does. While the board has a task this tasker cannot read, which may name
// any file, or when the board moved meanwhile, unknown stands for dead too.
func (r *Repo) FileLives(hashes []string, now time.Time) (map[string]task.FileLife, error) {
	return r.fileLives(hashes, now, false)
}

// FileLivesToShow is FileLives for a view, which cannot wait for a search of
// the board's history: a file whose tasks were all closed longer than
// task.FileKept ago, and which was put on them before that, is dead by that
// alone. It misses that another task named the file since, so nothing may be
// deleted by it.
func (r *Repo) FileLivesToShow(hashes []string, now time.Time) (map[string]task.FileLife, error) {
	return r.fileLives(hashes, now, true)
}

func (r *Repo) fileLives(hashes []string, now time.Time, toShow bool) (map[string]task.FileLife, error) {
	ctx := context.Background()
	lives := make(map[string]task.FileLife, len(hashes))
	for _, h := range hashes {
		lives[h] = task.FileUnknown
	}
	tip, _, err := r.board.ref.tip(ctx)
	if err != nil || tip == "" || len(hashes) == 0 {
		return lives, err
	}
	snaps, unreadable, err := r.Snapshots()
	if err != nil {
		return nil, err
	}
	closedOn := map[string][]string{} // the closed tasks that name a file
	recent := map[string]bool{}       // files with a record there that is not old for sure
	for _, s := range snaps {
		for h := range lives {
			switch {
			case !isFullHash(h) || !namesFile(s.Labels, h):
			case s.Closed:
				closedOn[h] = append(closedOn[h], s.ID)
				recent[h] = recent[h] || !addedLongAgo(s.Labels, h, now)
			default:
				lives[h] = task.FileLive
			}
		}
	}
	j, err := r.newJournalReader(ctx)
	if err != nil {
		return nil, err
	}
	var dead []string
	for h, life := range lives {
		if life == task.FileLive || !isFullHash(h) {
			continue
		}
		used, known, err := r.lastFileUse(j, tip, h, closedOn[h], now, toShow && !recent[h])
		switch {
		case err != nil:
			return nil, err
		case !known:
		case now.Sub(used) > task.FileKept:
			dead = append(dead, h)
		case len(closedOn[h]) == 0:
			lives[h] = task.FileSpare
		default:
			lives[h] = task.FileLive
		}
	}
	if duringFileLives != nil {
		duringFileLives()
	}
	after, _, err := r.board.ref.tip(ctx)
	if err != nil {
		return nil, err
	}
	if len(unreadable) == 0 && after == tip {
		for _, h := range dead {
			lives[h] = task.FileDead
		}
	}
	return lives, nil
}

// namesFile reports whether a file record among labels holds hash, one that
// does not parse included: a newer tasker may read it.
func namesFile(labels []string, hash string) bool {
	for _, l := range labels {
		if strings.HasPrefix(l, task.FilePrefix) && strings.Contains(l, hash) {
			return true
		}
	}
	return false
}

// addedLongAgo reports whether every record among labels that holds hash can be
// read and is older than task.FileKept.
func addedLongAgo(labels []string, hash string, now time.Time) bool {
	for _, l := range labels {
		if !namesFile([]string{l}, hash) {
			continue
		}
		if im, ok := task.ParseFile(l); !ok || now.Sub(im.Added) <= task.FileKept {
			return false
		}
	}
	return true
}

// lastFileUse is the last moment a file no open task names was in use: the
// later of the last board commit that added or removed its name, a deleted
// task's included, and the last closing or reopening of each task of closedOn,
// which name it. known is false when no commit named it or a closing cannot be
// told. A closing recent enough to keep the file is the answer by itself: the
// search of the board's history takes long, and sync asks about every file.
// With closingsOnly an older one is too.
func (r *Repo) lastFileUse(j *journalReader, tip repository.Hash, hash string, closedOn []string, now time.Time, closingsOnly bool) (used time.Time, known bool, err error) {
	for _, id := range closedOn {
		at, ok := j.task(id).lastStatusChange()
		if !ok {
			return time.Time{}, false, nil
		}
		if at.After(used) {
			used = at
		}
	}
	if len(closedOn) > 0 && (closingsOnly || now.Sub(used) <= task.FileKept) {
		return used, true, nil
	}
	named, known, err := r.fileNamedAt(tip, hash)
	if err != nil || !known {
		return time.Time{}, false, err
	}
	if named.After(used) {
		used = named
	}
	return used, true, nil
}

// fileNamedAt is the time of the latest commit below tip that added hash to
// the board's files or took it off; ok is false when none did. All of them are
// compared, as the clocks of the machines that wrote them may disagree with
// the order git log lists them in.
func (r *Repo) fileNamedAt(tip repository.Hash, hash string) (at time.Time, ok bool, err error) {
	// The options shield the answer from the user's git config; -m shows a
	// merge against each parent.
	code, out, stderr, err := gitExit(r.board.ref.gitDir, "-c", "log.diffMerges=separate", "log", "-m", "--root",
		"--no-color", "--no-renames", "--no-follow", "--no-textconv", "--no-show-signature",
		"--format=%ct", "-S"+hash, tip.String(), "--")
	if err != nil {
		return time.Time{}, false, fmt.Errorf("tasker: searching the board for a file: %w", err)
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
