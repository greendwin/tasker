// This file is the journal: what each board commit changed. The commits come
// from git log, and the operations a commit added are joined by id to those
// git-bug loaded, so git-bug alone interprets them.
package gitbug

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/entities/bug"
	"github.com/greendwin/tasker/internal/gitbug/engine/entities/common"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity/dag"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

	"github.com/greendwin/tasker/internal/task"
)

// journalCommit is one board commit and the operation packs it added.
type journalCommit struct {
	hash    string
	at      time.Time
	author  string
	subject string
	packs   []journalPack
}

// journalPack is the ops blob of one node of a task.
type journalPack struct{ id, blob string }

// imports reports whether the commit is one of tasker upgrade's.
func (c *journalCommit) imports() bool {
	return strings.HasPrefix(c.subject, "tasker upgrade: ") || strings.HasPrefix(c.subject, "tasker: upgrade ")
}

// partialMerge reports whether subject is that of keepPartial's commit, a
// merge with one parent.
func partialMerge(subject string) bool {
	return strings.HasPrefix(subject, "Merge ") && strings.HasSuffix(subject, "'s board (partial)")
}

// Journal is what changed on the board, newest first, as q selects it. Merge
// commits are left out, as the commits they bring are listed themselves (those
// of a partial merge once the whole one lands), and so are those that only
// record an author. An import is one entry with its task count, unless q names tasks:
// then each imported write of theirs is an entry, at its own time. An
// operation that cannot be explained, as of a deleted task, gives no change.
func (r *Repo) Journal(q task.JournalQuery) ([]task.JournalEntry, error) {
	ctx := context.Background()
	tip, _, err := r.board.ref.tip(ctx)
	if err != nil || tip == "" {
		return nil, err
	}
	commits, err := r.journalCommits(tip, q.IDs)
	if err != nil {
		return nil, fmt.Errorf("tasker: reading the journal: %w", err)
	}
	// What an import brought is older than the import, so an import dropped
	// here holds nothing q wants.
	commits = slices.DeleteFunc(commits, func(c *journalCommit) bool { return c.at.Before(q.Since) })
	sort.SliceStable(commits, func(i, j int) bool { return commits[i].at.After(commits[j].at) })
	if q.Count > 0 {
		// Unfolded imports still compete with these; the rest cannot win.
		kept, plain := commits[:0], 0
		for _, c := range commits {
			if q.IDs == nil || !c.imports() {
				if plain++; plain > q.Count {
					continue
				}
			}
			kept = append(kept, c)
		}
		commits = kept
	}
	if err := r.journalPacks(commits); err != nil {
		return nil, fmt.Errorf("tasker: reading the journal: %w", err)
	}

	j, err := r.newJournalReader(ctx)
	if err != nil {
		return nil, err
	}
	var entries []task.JournalEntry
	var imported []journalPack
	for _, c := range commits {
		switch {
		case !c.imports():
			entries = append(entries, task.JournalEntry{At: c.at, Author: c.author, Subject: c.subject, Changes: j.changes(c.packs)})
		case q.IDs == nil:
			ids := map[string]bool{}
			for _, p := range c.packs {
				ids[p.id] = true
			}
			entries = append(entries, task.JournalEntry{At: c.at, Author: c.author, Subject: c.subject, Imported: len(ids)})
		default:
			imported = append(imported, c.packs...)
		}
	}
	entries = append(entries, j.unfold(imported, q)...)
	sort.SliceStable(entries, func(i, k int) bool { return entries[i].At.After(entries[k].At) })
	if q.Count > 0 && len(entries) > q.Count {
		entries = entries[:q.Count]
	}
	return entries, nil
}

// journalLog is git log with the options that shield its output from the
// user's git config, and args.
func (r *Repo) journalLog(stdin string, args ...string) (string, error) {
	return gitRun(r.board.ref.gitDir, stdin, append([]string{"log", "--stdin", "--no-merges", "--root",
		"--no-color", "--no-renames", "--no-follow", "--no-show-signature", "--encoding=UTF-8"}, args...)...)
}

// journalCommits lists the commits below tip, without their packs: those that
// touched one of ids, or all of them when it is nil.
func (r *Repo) journalCommits(tip repository.Hash, ids []string) ([]*journalCommit, error) {
	stdin := string(tip) + "\n"
	if ids != nil {
		stdin += "--\n"
		for _, id := range ids {
			path, err := entityPath(bugsNamespace, id)
			if err != nil {
				return nil, err
			}
			stdin += path + "\n"
		}
	}
	out, err := r.journalLog(stdin, "--date-order", "--full-history", "--no-patch", "--format=%H%x00%ct%x00%an%x00%s")
	if err != nil {
		return nil, err
	}
	var commits []*journalCommit
	for line := range strings.Lines(out) {
		f := strings.SplitN(strings.TrimSuffix(line, "\n"), "\x00", 4)
		if len(f) != 4 {
			return nil, fmt.Errorf("unexpected git log line %q", line)
		}
		if strings.HasPrefix(f[3], boardMessagePrefix+"identities ") {
			continue // an author was recorded: nothing changed on the board
		}
		if partialMerge(f[3]) {
			continue
		}
		secs, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("unexpected git log line %q", line)
		}
		commits = append(commits, &journalCommit{hash: f[0], at: time.Unix(secs, 0), author: f[2], subject: f[3]})
	}
	return commits, nil
}

// journalPacks fills in the packs of commits.
func (r *Repo) journalPacks(commits []*journalCommit) error {
	if len(commits) == 0 {
		return nil // git log would start at HEAD
	}
	var stdin strings.Builder
	byHash := make(map[string]*journalCommit, len(commits))
	for _, c := range commits {
		stdin.WriteString(c.hash + "\n")
		byHash[c.hash] = c
	}
	out, err := r.journalLog(stdin.String(), "--no-walk=unsorted", "--raw", "--no-abbrev", "--format=%x00%H")
	if err != nil {
		return err
	}
	var c *journalCommit
	for line := range strings.Lines(out) {
		line = strings.TrimSuffix(line, "\n")
		if hash, ok := strings.CutPrefix(line, "\x00"); ok {
			c = byHash[hash]
			continue
		}
		// :<mode> <mode> <hash> <hash> A<tab>bugs/<shard>/<id>/nodes/<node>/data/ops
		info, path, ok := strings.Cut(line, "\t")
		f, p := strings.Fields(info), strings.Split(path, "/")
		if !ok || c == nil || len(f) != 5 || f[4] != "A" ||
			len(p) != 7 || p[0] != bugsNamespace || p[5] != "data" || p[6] != "ops" {
			continue
		}
		c.packs = append(c.packs, journalPack{id: p[2], blob: f[3]})
	}
	return nil
}

// journalReader explains packs, keeping the tasks it has replayed.
type journalReader struct {
	r     *Repo
	ctx   context.Context
	heads map[string]repository.Hash // of the tasks this tasker can read
	tasks map[string]*replayedTask
}

func (r *Repo) newJournalReader(ctx context.Context) (*journalReader, error) {
	heads, err := r.board.ListRefs(ctx, bugsNamespace)
	if err != nil {
		return nil, fmt.Errorf("tasker: listing tasks: %w", err)
	}
	return &journalReader{r: r, ctx: ctx, heads: heads, tasks: map[string]*replayedTask{}}, nil
}

// replayedTask is a task's operations with the state around each of them.
type replayedTask struct {
	ops   []dag.Operation
	index map[entity.Id]int
	// states[i] is the state before ops[i], states[i+1] the one after it.
	states []task.JournalState
	// labels[i] is what ops[i] did to the labels held: 1 added, -1 removed.
	labels []map[string]int
}

// task is the replayed task id, nil when it cannot be read.
func (j *journalReader) task(id string) *replayedTask {
	t, ok := j.tasks[id]
	if ok {
		return t
	}
	if head, ok := j.heads[id]; ok {
		if snap, _, err := j.r.taskAt(j.ctx, entity.Id(id), head); err == nil {
			t = replay(snap)
		}
	}
	j.tasks[id] = t
	return t
}

func replay(snap *bug.Snapshot) *replayedTask {
	t := &replayedTask{index: make(map[entity.Id]int, len(snap.Operations)), states: make([]task.JournalState, 1)}
	var labels []string // held, in addition order, as task.ParseLabels wants them
	var s task.JournalState
	closed := false
	for i, op := range snap.Operations {
		delta := map[string]int{}
		switch o := op.(type) {
		case *bug.CreateOperation:
			s.Title, s.Description = o.Title, o.Message
		case *bug.SetTitleOperation:
			s.Title = o.Title
		case *bug.SetStatusOperation:
			closed = o.Status == common.ClosedStatus
		case *bug.EditCommentOperation:
			// The create operation's comment is the description.
			if o.Target == snap.Operations[0].Id() {
				s.Description = o.Message
			}
		case *bug.LabelChangeOperation:
			drop := func(l string) {
				if i := slices.Index(labels, l); i >= 0 {
					labels = slices.Delete(labels, i, i+1)
					delta[l]--
				}
			}
			for _, l := range o.Removed {
				drop(l.String())
			}
			for _, l := range o.Added {
				drop(l.String()) // added again, it counts as the newest
				labels = append(labels, l.String())
				delta[l.String()]++
			}
		}
		m := task.ParseLabels(labels)
		s.Status = task.DeriveStatus(closed, m.Status)
		s.Alias, s.ParentID, s.Cat, s.Ord = m.Alias, m.Parent, m.Cat, m.Ord
		s.Category = m.Kind == task.KindCategory
		t.ops = append(t.ops, op)
		t.index[op.Id()] = i
		t.states = append(t.states, s)
		t.labels = append(t.labels, delta)
	}
	return t
}

// changes is the net change of each task packs touched, in the order they
// first appear; a task left as it was is not listed.
func (j *journalReader) changes(packs []journalPack) []task.TaskChange {
	at := map[string][]int{}
	var ids []string
	for _, p := range packs {
		if _, ok := at[p.id]; !ok {
			ids = append(ids, p.id)
		}
		at[p.id] = append(at[p.id], j.opsOf(p)...)
	}
	var out []task.TaskChange
	for _, id := range ids {
		if len(at[id]) == 0 {
			continue
		}
		if c := j.task(id).net(id, at[id]); !c.Empty() {
			out = append(out, c)
		}
	}
	return out
}

// opsOf is where p's operations stand in their task, none when the pack or the
// task cannot be read. An operation's id is the hash of its stored bytes.
func (j *journalReader) opsOf(p journalPack) []int {
	t := j.task(p.id)
	if t == nil {
		return nil
	}
	data, err := j.r.git.ReadData(j.ctx, repository.Hash(p.blob))
	if err != nil {
		return nil
	}
	defer func() { _ = data.Close() }()
	raw, err := io.ReadAll(data)
	if err != nil {
		return nil
	}
	var pack struct {
		Ops []json.RawMessage `json:"ops"`
	}
	if json.Unmarshal(raw, &pack) != nil {
		return nil
	}
	var at []int
	for _, op := range pack.Ops {
		if i, ok := t.index[entity.DeriveId(op)]; ok {
			at = append(at, i)
		}
	}
	return at
}

// unfold is an entry for each imported write of q's tasks, at the time and by
// the author of its operations, a task's newest first. Two clones that each
// ran the upgrade imported the same writes; those are listed once.
func (j *journalReader) unfold(packs []journalPack, q task.JournalQuery) []task.JournalEntry {
	wanted := make(map[string]bool, len(q.IDs))
	for _, id := range q.IDs {
		wanted[id] = true
	}
	type write struct {
		id string
		at []int
	}
	var writes []write
	seen := map[journalPack]bool{}
	for _, p := range packs {
		if !wanted[p.id] || seen[p] {
			continue
		}
		seen[p] = true
		if at := j.opsOf(p); len(at) > 0 {
			writes = append(writes, write{p.id, at})
		}
	}
	// Times are whole seconds, so the operations' own order breaks the ties.
	slices.SortStableFunc(writes, func(a, b write) int {
		return cmp.Or(strings.Compare(a.id, b.id), slices.Max(b.at)-slices.Max(a.at))
	})
	var out []task.JournalEntry
	for _, w := range writes {
		t := j.task(w.id)
		c, last := t.net(w.id, w.at), t.ops[slices.Max(w.at)]
		if c.Empty() || last.Time().Before(q.Since) {
			continue
		}
		out = append(out, task.JournalEntry{At: last.Time(), Author: displayName(last.Author()), Changes: []task.TaskChange{c}})
	}
	return out
}

// net is what the operations at the given places changed together. Operations
// of another command that a merge put between them are not part of it.
func (t *replayedTask) net(id string, at []int) task.TaskChange {
	at = slices.Clone(at)
	slices.Sort(at)
	last := t.states[at[len(at)-1]+1]
	c := task.TaskChange{ID: id, Before: last, After: last}

	netField(t, at, &c, func(s *task.JournalState) *string { return &s.Title })
	netField(t, at, &c, func(s *task.JournalState) *string { return &s.Description })
	netField(t, at, &c, func(s *task.JournalState) *task.Status { return &s.Status })
	netField(t, at, &c, func(s *task.JournalState) *string { return &s.Alias })
	netField(t, at, &c, func(s *task.JournalState) *string { return &s.ParentID })
	netField(t, at, &c, func(s *task.JournalState) *string { return &s.Cat })
	netField(t, at, &c, func(s *task.JournalState) *string { return &s.Ord })
	netField(t, at, &c, func(s *task.JournalState) *bool { return &s.Category })

	labels := map[string]int{}
	for _, i := range at {
		switch t.ops[i].(type) {
		case *bug.CreateOperation:
			c.Created = true
		case *bug.AddCommentOperation:
			c.Comments++
		}
		for l, n := range t.labels[i] {
			labels[l] += n
		}
	}
	if c.Created {
		c.Before = task.JournalState{}
	}
	var marks []task.CleanedMark
	for l, n := range labels {
		_, file := task.ParseFile(l)
		mark, cleaned := task.ParseCleaned(l)
		switch {
		case n == 0:
		case file && n > 0:
			c.FilesAdded = append(c.FilesAdded, l)
		case file:
			c.FilesRemoved = append(c.FilesRemoved, l)
		case cleaned && n > 0:
			marks = append(marks, mark)
		case task.IsReserved(l):
		case n > 0:
			c.LabelsAdded = append(c.LabelsAdded, l)
		default:
			c.LabelsRemoved = append(c.LabelsRemoved, l)
		}
	}
	slices.Sort(c.LabelsAdded)
	slices.Sort(c.LabelsRemoved)
	slices.Sort(c.FilesAdded)
	slices.Sort(c.FilesRemoved)
	if len(marks) > 0 {
		c.FilesCleaned = t.covered(at[len(at)-1], marks)
	}
	return c
}

// covered is the numbers of the files the task had after ops[last] that one of
// marks covers, sorted.
func (t *replayedTask) covered(last int, marks []task.CleanedMark) []int {
	held := map[string]int{}
	for _, delta := range t.labels[:last+1] {
		for l, n := range delta {
			held[l] += n
		}
	}
	var numbers []int
	for l, n := range held {
		f, ok := task.ParseFile(l)
		if ok && n > 0 && !slices.Contains(numbers, f.Number) &&
			slices.ContainsFunc(marks, func(m task.CleanedMark) bool { return m.Covers(f) }) {
			numbers = append(numbers, f.Number)
		}
	}
	slices.Sort(numbers)
	return numbers
}

// netField sets one field of c.Before and c.After: its value before the first
// operation of at that changed it and after the last one that did.
func netField[T comparable](t *replayedTask, at []int, c *task.TaskChange, field func(*task.JournalState) *T) {
	touched := false
	for _, i := range at {
		before, after := *field(&t.states[i]), *field(&t.states[i+1])
		if before == after {
			continue
		}
		if !touched {
			*field(&c.Before) = before
			touched = true
		}
		*field(&c.After) = after
	}
}
