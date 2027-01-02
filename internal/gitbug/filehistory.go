// This file reads from a ticket's history what cleaning up its files needs.
package gitbug

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/entities/bug"
	"github.com/greendwin/tasker/internal/gitbug/engine/entities/common"

	"github.com/greendwin/tasker/internal/task"
)

// ClosedAt is when the ticket was last made done or cancelled, by the clock of
// whoever did it; ok is false when it is open, or when no such change is found.
func (r *Repo) ClosedAt(id string) (at time.Time, ok bool, err error) {
	j, err := r.newJournalReader(context.Background())
	if err != nil {
		return time.Time{}, false, err
	}
	t := j.task(id)
	if t == nil {
		return time.Time{}, false, fmt.Errorf("tasker: the history of task %s cannot be read", id)
	}
	at, ok = t.closedAt()
	return at, ok, nil
}

// closedAt is ClosedAt. The latest time counts, whatever the order of the
// changes: clocks disagree, and too late a time only keeps a file longer. A
// closing or cancelling of a closed ticket counts too: two clones may each have
// done it.
func (t *replayedTask) closedAt() (at time.Time, ok bool) {
	if !t.states[len(t.states)-1].Status.Closed() {
		return time.Time{}, false
	}
	cancelled := task.StatusPrefix + task.StatusCancelled.String()
	for i, op := range t.ops {
		before, after := t.states[i].Status, t.states[i+1].Status
		again := false
		switch o := op.(type) {
		case *bug.SetStatusOperation:
			again = o.Status == common.ClosedStatus
		case *bug.LabelChangeOperation:
			again = slices.ContainsFunc(o.Added, func(l common.Label) bool { return l.String() == cancelled })
		}
		if !after.Closed() || before == after && !again {
			continue
		}
		if !ok || op.Time().After(at) {
			at, ok = op.Time(), true
		}
	}
	return at, ok
}

// FileHistory is the latest record of each of hashes that any commit of the
// board ever named, deleted tickets included. A file that only records this
// tasker cannot read name has only its Hash.
func (r *Repo) FileHistory(hashes []string) (map[string]task.File, error) {
	records := map[string]task.File{}
	tip, err := r.BoardTip()
	if err != nil || tip == "" || len(hashes) == 0 {
		return records, err
	}
	// One search for all. The options shield the answer from the user's git
	// config and attributes; -m shows a merge against each parent.
	code, out, stderr, err := gitExit(r.board.ref.gitDir, "--no-replace-objects", "-c", "log.diffMerges=separate",
		"log", "-m", "--root", "-p", "-U0", "--text", "--topo-order", "--no-color", "--no-renames", "--no-follow",
		"--no-relative", "--no-textconv", "--no-ext-diff", "--no-show-signature", "--no-notes", "--no-mailmap",
		"-O/dev/null", // git for Windows knows that name too
		"--format=%x00%P", "-G"+task.FilePrefix, tip, "--")
	if err != nil {
		return nil, fmt.Errorf("tasker: searching the board for files: %w", err)
	}
	if code != 0 {
		return nil, gitFailed("log -G"+task.FilePrefix, code, stderr)
	}
	wanted := map[string]bool{}
	for _, h := range hashes {
		wanted[h] = true
	}
	// The newest commit comes first, and its record counts. A merge shows what
	// other commits wrote, so it only counts for what none of them has.
	inMerges, inCommit := map[string]task.File{}, map[string]datedFile{}
	merge := false
	endCommit := func() {
		into := records
		if merge {
			into = inMerges
		}
		for h, f := range inCommit {
			if old, found := into[h]; !found || old.Added.IsZero() {
				into[h] = f.File
			}
		}
		clear(inCommit)
	}
	for line := range strings.Lines(out) {
		if parents, ok := strings.CutPrefix(line, "\x00"); ok {
			endCommit()
			merge = len(strings.Fields(parents)) > 1
			continue
		}
		// A pack of operations is one line of JSON, and is never changed.
		if pack, ok := strings.CutPrefix(line, "+{"); ok {
			readFileRecords("{"+pack, wanted, inCommit)
		}
	}
	endCommit()
	for h, f := range inMerges {
		if old, found := records[h]; !found || old.Added.IsZero() {
			records[h] = f
		}
	}
	return records, nil
}

// datedFile is a record, and when it was put on or taken off a ticket.
type datedFile struct {
	task.File
	at int64
}

// readFileRecords puts the records in a pack of operations that name a wanted
// hash into found, a later one over an earlier one.
func readFileRecords(pack string, wanted map[string]bool, found map[string]datedFile) {
	var ops struct {
		Ops []struct {
			Timestamp      int64
			Added, Removed []string
		}
	}
	if json.Unmarshal([]byte(pack), &ops) != nil {
		return
	}
	for _, op := range ops.Ops {
		// What an operation adds replaces what it removes.
		for _, l := range slices.Concat(op.Removed, op.Added) {
			f, ok := task.ParseFile(l)
			if !ok {
				if !strings.HasPrefix(l, task.FilePrefix) {
					continue
				}
				for h := range wanted {
					if _, named := found[h]; !named && strings.Contains(l, h) {
						found[h] = datedFile{File: task.File{Hash: h}}
					}
				}
				continue
			}
			if old, named := found[f.Hash]; wanted[f.Hash] && (!named || old.at <= op.Timestamp) {
				found[f.Hash] = datedFile{f, op.Timestamp}
			}
		}
	}
}
